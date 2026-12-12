package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"golang.org/x/term"

	"github.com/halkn/hw/internal/picker"
)

// terminal is the picker's screen, or nil when there is none to draw on.
func (a *app) terminal() *os.File {
	tty, err := a.env.Terminal()
	if err != nil {
		return nil
	}
	return tty
}

// interactive runs a picker flow in a herdr popup, which closes as soon as
// its command ends and takes what was printed with it: a failure waits for a
// key first. A canceled picker is not a failure.
func (a *app) interactive(tty *os.File, flow func() error) error {
	defer func() { _ = tty.Close() }()
	err := flow()
	if err == nil || errors.Is(err, picker.ErrCanceled) {
		return nil
	}
	code := a.report(err)
	pause(tty)
	return &exitError{code: code}
}

// enterFocused makes the focused workspace's checkout the working directory,
// not the popup's cwd, so a pane cd'd elsewhere does not change the
// repository, and standing in it keeps rm from removing it.
func (a *app) enterFocused() error {
	dir, err := a.focused()
	if err != nil {
		return err
	}
	if !a.isDir(dir) {
		return failf("cannot enter %s", dir)
	}
	a.env.Dir = a.resolve(dir)
	return nil
}

func (a *app) pick(tty *os.File, rows []row, opts picker.Options) (picker.Result, error) {
	shown := make([]string, len(rows))
	for i, r := range rows {
		shown[i] = r.display
	}
	return picker.Run(a.ctx, tty, tty, shown, opts)
}

func (a *app) pickRepo(tty *os.File) error {
	return a.interactive(tty, func() error {
		if !a.env.Rpo.Installed() {
			return failf("rpo is not installed")
		}
		// Listed before the picker opens rather than from inside it, so a
		// failure is reported instead of showing an empty list.
		dirs, err := a.env.Rpo.List(a.env.Dir)
		if err != nil {
			return err
		}
		if len(dirs) == 0 {
			return failf("no clones under $REPO_ROOT")
		}
		rows := make([]row, len(dirs))
		for i, d := range dirs {
			rows[i] = row{display: d, arg: d}
		}
		res, err := a.pick(tty, rows, picker.Options{
			Label: "repo", Prompt: "repo> ",
			Preview: func(i int) string { return a.dirPreview(rows[i].arg) },
		})
		if err != nil || len(res.Rows) == 0 {
			return err
		}
		return a.cmdRepo([]string{rows[res.Rows[0]].arg})
	})
}

func (a *app) pickBranch(tty *os.File) error {
	return a.interactive(tty, func() error {
		if err := a.enterFocused(); err != nil {
			return err
		}
		rows, err := a.branchRows()
		if err != nil {
			return err
		}
		res, err := a.pick(tty, rows, picker.Options{
			Label: "branch", Prompt: "branch> ", Typed: true,
			Header:  "enter: open / no match: create the typed name / alt+enter: create it anyway",
			Preview: func(i int) string { return a.branchPreview(rows[i].arg) },
		})
		if err != nil {
			return err
		}
		name := res.Query
		if len(res.Rows) > 0 {
			name = rows[res.Rows[0]].arg
		}
		if name == "" {
			return nil
		}
		return a.cmdBranch([]string{name})
	})
}

func (a *app) pickPR(tty *os.File) error {
	return a.interactive(tty, func() error {
		if err := a.enterFocused(); err != nil {
			return err
		}
		rows, err := a.prRows()
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return failf("no open pull requests")
		}
		res, err := a.pick(tty, rows, picker.Options{Label: "pull request", Prompt: "pr> "})
		if err != nil || len(res.Rows) == 0 {
			return err
		}
		return a.cmdPR([]string{rows[res.Rows[0]].arg})
	})
}

// pickSpaces asks once before acting. A refused rm is offered once more with
// -f while the worktree is still there; nothing else is asked.
func (a *app) pickSpaces(tty *os.File) error {
	return a.interactive(tty, func() error {
		if err := a.enterFocused(); err != nil {
			return err
		}
		rows, err := a.spaceRows()
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return failf("no other workspaces")
		}
		res, err := a.pick(tty, rows, picker.Options{
			Label: "workspaces", Prompt: "clean up> ", Multi: true,
			Header:  "tab: select / enter: remove the worktrees, close the rest",
			Preview: func(i int) string { return a.dirPreview(rows[i].dir) },
		})
		if err != nil || len(res.Rows) == 0 {
			return err
		}
		chosen := make([]row, len(res.Rows))
		for i, n := range res.Rows {
			chosen[i] = rows[n]
			fmt.Fprintf(tty, "%s  %s\n", chosen[i].action, chosen[i].display)
		}
		if !confirm(tty, "go ahead?") {
			return nil
		}
		return a.cleanUp(tty, chosen)
	})
}

func (a *app) cleanUp(tty io.ReadWriter, chosen []row) error {
	failed := false
	for _, r := range chosen {
		// Each action may close workspaces the next one would read.
		a.forget()
		var err error
		if r.action == "rm" {
			err = a.rm(false, []string{r.arg})
		} else {
			err = a.cmdClose([]string{r.arg})
		}
		if err == nil {
			continue
		}
		if r.action == "rm" && a.isDir(r.arg) &&
			confirm(tty, "remove "+r.display+" anyway, discarding its changes and what runs in it?") {
			a.forget()
			if a.rm(true, []string{r.arg}) == nil {
				continue
			}
		}
		failed = true
	}
	if failed {
		return errSilent
	}
	return nil
}

// dirPreview is a checkout's status and log; a directory that is not one
// still gets a listing. Whatever git refuses is left out rather than failing.
func (a *app) dirPreview(dir string) string {
	if dir == "" {
		return ""
	}
	dir = a.resolve(dir)
	var b strings.Builder
	b.WriteString(dir + "\n")
	if !a.isDir(dir) {
		b.WriteString("missing\n")
		return b.String()
	}
	b.WriteString("\n")
	if a.gitOK(dir, "rev-parse", "--is-inside-work-tree") {
		status, _ := a.gitOut(dir, "-c", "color.ui=always", "status", "--short", "--branch")
		log, _ := a.gitOut(dir, "log", "--oneline", "--decorate", "--color=always", "-15")
		b.WriteString(status + "\n\n" + log + "\n")
		return b.String()
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries[:min(len(entries), 30)] {
		b.WriteString(e.Name() + "\n")
	}
	return b.String()
}

// branchPreview reads the local branch before origin's.
func (a *app) branchPreview(branch string) string {
	for _, ref := range []string{"refs/heads/" + branch, "refs/remotes/origin/" + branch} {
		if !a.gitOK(".", "rev-parse", "-q", "--verify", ref) {
			continue
		}
		log, _ := a.gitOut(".", "log", "--oneline", "--decorate", "--color=always", "-15", ref)
		return log
	}
	return "a new branch from HEAD"
}

// readKey reads one key press without waiting for enter.
func readKey(tty io.Reader) byte {
	if f, ok := tty.(*os.File); ok {
		if state, err := term.MakeRaw(int(f.Fd())); err == nil {
			defer func() { _ = term.Restore(int(f.Fd()), state) }()
		}
	}
	var b [1]byte
	_, _ = tty.Read(b[:])
	return b[0]
}

func pause(tty io.ReadWriter) {
	fmt.Fprint(tty, "press any key ")
	readKey(tty)
	fmt.Fprintln(tty)
}

func confirm(tty io.ReadWriter, question string) bool {
	fmt.Fprintf(tty, "%s [y/N] ", question)
	yes := slices.Contains([]byte("yY"), readKey(tty))
	fmt.Fprintln(tty)
	return yes
}
