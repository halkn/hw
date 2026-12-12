package picker

import (
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestEmptyQueryKeepsTheGivenOrder(t *testing.T) {
	s := NewState([]string{"worktree b", "local a", "origin c"})
	if got := s.Matches(); !slices.Equal(got, []int{0, 1, 2}) {
		t.Errorf("Matches = %v", got)
	}
}

func TestQueryFilters(t *testing.T) {
	s := NewState([]string{"github.com/h/dotfiles", "github.com/h/rpo", "github.com/h/git-fz"})
	s.SetQuery("dtf")
	if got := s.Matches(); !slices.Equal(got, []int{0}) {
		t.Errorf("Matches = %v", got)
	}
	s.SetQuery("zzz")
	if _, ok := s.Current(); ok || s.Chosen() != nil {
		t.Error("an empty match list must choose nothing")
	}
}

func TestChosenIsMarkedOrCurrent(t *testing.T) {
	s := NewState([]string{"same", "same", "other"})
	s.Move(1)
	if got := s.Chosen(); !slices.Equal(got, []int{1}) {
		t.Errorf("Chosen (cursor) = %v", got)
	}
	s.Move(1)
	s.Toggle()
	s.Move(-1)
	s.Toggle()
	s.Move(-5)
	if got := s.Chosen(); !slices.Equal(got, []int{1, 2}) {
		t.Errorf("Chosen (marked, in the given order) = %v", got)
	}
}

func TestMoveStaysInRange(t *testing.T) {
	s := NewState([]string{"a", "b"})
	s.Move(5)
	if s.Cursor() != 1 {
		t.Errorf("Cursor = %d", s.Cursor())
	}
	s.Move(-5)
	if s.Cursor() != 0 {
		t.Errorf("Cursor = %d", s.Cursor())
	}
}

func press(m *model, keys ...tea.KeyPressMsg) {
	for _, k := range keys {
		m.Update(k)
	}
}

func typeText(m *model, s string) {
	for _, r := range s {
		m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

var (
	enter    = tea.KeyPressMsg{Code: tea.KeyEnter}
	altEnter = tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt}
	tab      = tea.KeyPressMsg{Code: tea.KeyTab}
	esc      = tea.KeyPressMsg{Code: tea.KeyEscape}
)

func TestEnterChoosesTheRowUnderTheCursor(t *testing.T) {
	m := newModel([]string{"feature/a", "main"}, Options{Typed: true})
	typeText(m, "mai")
	press(m, enter)
	if !slices.Equal(m.result.Rows, []int{1}) || m.result.Query != "" {
		t.Errorf("result = %+v", m.result)
	}
}

func TestTypedQuery(t *testing.T) {
	// No row matches: enter takes the typed name.
	m := newModel([]string{"main"}, Options{Typed: true})
	typeText(m, "new-thing")
	press(m, enter)
	if len(m.result.Rows) != 0 || m.result.Query != "new-thing" {
		t.Errorf("no match: %+v", m.result)
	}

	// A row matches, and alt+enter takes the typed name anyway.
	m = newModel([]string{"feature/ab"}, Options{Typed: true})
	typeText(m, "feature/a")
	press(m, altEnter)
	if len(m.result.Rows) != 0 || m.result.Query != "feature/a" {
		t.Errorf("alt+enter: %+v", m.result)
	}
}

func TestWithoutTypedTheQueryIsNeverChosen(t *testing.T) {
	m := newModel([]string{"main"}, Options{})
	typeText(m, "zzz")
	press(m, enter, altEnter)
	if m.result.Rows != nil || m.result.Query != "" {
		t.Errorf("result = %+v", m.result)
	}
}

func TestTabMarksOnlyInMulti(t *testing.T) {
	m := newModel([]string{"a", "b", "c"}, Options{Multi: true})
	press(m, tab, tab, enter)
	if !slices.Equal(m.result.Rows, []int{0, 1}) {
		t.Errorf("multi: %+v", m.result)
	}
	m = newModel([]string{"a", "b", "c"}, Options{})
	press(m, tab, tab, enter)
	if !slices.Equal(m.result.Rows, []int{0}) {
		t.Errorf("single: %+v", m.result)
	}
}

func TestEscCancels(t *testing.T) {
	m := newModel([]string{"a"}, Options{})
	press(m, esc)
	if !m.canceled {
		t.Error("not canceled")
	}
}

func TestPreviewIsAskedOncePerRow(t *testing.T) {
	asked := map[int]int{}
	m := newModel([]string{"a", "b"}, Options{Preview: func(i int) string { asked[i]++; return "" }})
	run := func(cmd tea.Cmd) {
		if cmd != nil {
			if msg, ok := cmd().(previewMsg); ok {
				m.Update(msg)
			}
		}
	}
	run(m.previewCmd())
	for _, k := range []tea.KeyPressMsg{{Code: tea.KeyDown}, {Code: tea.KeyUp}, {Code: tea.KeyDown}} {
		_, cmd := m.Update(k)
		run(cmd)
	}
	if asked[0] != 1 || asked[1] != 1 {
		t.Errorf("asked = %v", asked)
	}
}
