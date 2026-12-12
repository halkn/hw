package picker

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"

	"charm.land/bubbles/v2/textinput"
	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// ErrCanceled is returned when the picker is left without a choice.
var ErrCanceled = errors.New("canceled")

type Options struct {
	Label  string
	Prompt string
	Header string
	Multi  bool
	// Typed lets the query itself be the choice: enter when no row matches,
	// and alt+enter whatever matches.
	Typed bool
	// Preview is the text shown under the list for row i. It runs off the
	// screen's goroutine and once per row.
	Preview func(i int) string
}

type Result struct {
	// Rows is the chosen rows' indices; empty when the query was chosen.
	Rows  []int
	Query string
}

type previewMsg struct {
	row  int
	text string
}

type model struct {
	state    *State
	opts     Options
	input    textinput.Model
	width    int
	height   int
	previews map[int]string
	pending  map[int]bool
	result   Result
	canceled bool
}

var (
	faint  = lipgloss.NewStyle().Faint(true)
	bold   = lipgloss.NewStyle().Bold(true)
	marked = lipgloss.NewStyle().Foreground(lipgloss.Color("2"))
)

func newModel(rows []string, opts Options) *model {
	ti := textinput.New()
	ti.Prompt = opts.Prompt
	ti.Focus()
	return &model{
		state:    NewState(rows),
		opts:     opts,
		input:    ti,
		previews: map[int]string{},
		pending:  map[int]bool{},
	}
}

func (m *model) Init() tea.Cmd { return tea.Batch(textinput.Blink, m.previewCmd()) }

func (m *model) previewCmd() tea.Cmd {
	if m.opts.Preview == nil {
		return nil
	}
	i, ok := m.state.Current()
	if !ok {
		return nil
	}
	if _, done := m.previews[i]; done || m.pending[i] {
		return nil
	}
	m.pending[i] = true
	preview := m.opts.Preview
	return func() tea.Msg { return previewMsg{row: i, text: preview(i)} }
}

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.input.SetWidth(max(msg.Width-len(m.opts.Prompt)-2, 10))
		return m, nil
	case previewMsg:
		m.previews[msg.row] = msg.text
		delete(m.pending, msg.row)
		return m, nil
	case tea.KeyPressMsg:
		switch msg.String() {
		case "ctrl+c", "esc":
			m.canceled = true
			return m, tea.Quit
		case "enter":
			if rows := m.state.Chosen(); len(rows) > 0 {
				m.result = Result{Rows: rows}
				return m, tea.Quit
			}
			return m, m.chooseTyped()
		case "alt+enter":
			return m, m.chooseTyped()
		case "up", "ctrl+p", "ctrl+k":
			m.state.Move(-1)
			return m, m.previewCmd()
		case "down", "ctrl+n", "ctrl+j":
			m.state.Move(1)
			return m, m.previewCmd()
		case "tab":
			return m, m.mark(1)
		case "shift+tab":
			return m, m.mark(-1)
		}
	}
	var cmd tea.Cmd
	m.input, cmd = m.input.Update(msg)
	m.state.SetQuery(m.input.Value())
	return m, tea.Batch(cmd, m.previewCmd())
}

// chooseTyped makes the query the choice, when the picker allows it.
func (m *model) chooseTyped() tea.Cmd {
	if !m.opts.Typed {
		return nil
	}
	m.result = Result{Query: m.state.Query()}
	return tea.Quit
}

func (m *model) mark(step int) tea.Cmd {
	if m.opts.Multi {
		m.state.Toggle()
		m.state.Move(step)
	}
	return m.previewCmd()
}

func (m *model) View() tea.View {
	var b strings.Builder
	width := max(m.width, 20)
	line := func(s string) {
		b.WriteString(ansi.Truncate(s, width, "…"))
		b.WriteString("\n")
	}
	line(bold.Render(" " + m.opts.Label + " "))
	b.WriteString(m.input.View())
	b.WriteString("\n")
	status := fmt.Sprintf("%d/%d", len(m.state.Matches()), m.state.Total())
	if n := m.state.SelectedCount(); n > 0 {
		status += fmt.Sprintf(" (%d marked)", n)
	}
	line(faint.Render(status + "  " + m.opts.Header))

	previewRows := 0
	if m.opts.Preview != nil {
		previewRows = m.height * 60 / 100
	}
	rows := max(m.height-3-previewRows-1, 1)
	matches := m.state.Matches()
	start := max(m.state.Cursor()-rows+1, 0)
	for n := range rows {
		i := start + n
		if i >= len(matches) {
			b.WriteString("\n")
			continue
		}
		row := matches[i]
		mark := "  "
		if m.state.IsSelected(row) {
			mark = marked.Render("● ")
		}
		text := ansi.Truncate(m.state.Row(row), width-4, "…")
		if i == m.state.Cursor() {
			b.WriteString(bold.Render("> ") + mark + bold.Render(text) + "\n")
		} else {
			b.WriteString("  " + mark + text + "\n")
		}
	}

	if m.opts.Preview != nil {
		b.WriteString(faint.Render(strings.Repeat("─", width)))
		if i, ok := m.state.Current(); ok {
			text := ansi.Hardwrap(m.previews[i], width, true)
			for n, l := range strings.Split(text, "\n") {
				if n >= previewRows {
					break
				}
				// The preview carries git's colors; one left open would bleed
				// into the next line.
				b.WriteString("\n" + l + ansi.ResetStyle)
			}
		}
	}

	v := tea.NewView(b.String())
	v.AltScreen = true
	return v
}

// Run draws on tty rather than stdout, which stays free for a caller's output.
func Run(ctx context.Context, in io.Reader, out io.Writer, rows []string, opts Options) (Result, error) {
	m := newModel(rows, opts)
	p := tea.NewProgram(m, tea.WithInput(in), tea.WithOutput(out), tea.WithContext(ctx))
	if _, err := p.Run(); err != nil {
		return Result{}, err
	}
	if m.canceled {
		return Result{}, ErrCanceled
	}
	return m.result, nil
}
