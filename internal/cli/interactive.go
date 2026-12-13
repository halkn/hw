package cli

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"

	"golang.org/x/term"

	"github.com/halkn/hw/internal/picker"
)

func (a *app) terminal() *os.File {
	if a.env.Terminal == nil {
		return nil
	}
	tty, err := a.env.Terminal()
	if err != nil {
		return nil
	}
	return tty
}

func (a *app) pick(tty *os.File, m mode) error {
	switch m {
	case modeRemove, modeForceRemove:
		return a.interactive(tty, func() error { return a.pickRemove(tty, m == modeForceRemove) })
	case modePR:
		return a.interactive(tty, func() error { return a.pickPR(tty) })
	case modeRepo:
		return a.interactive(tty, func() error { return a.pickRepo(tty) })
	}
	return a.interactive(tty, func() error { return a.pickBranch(tty) })
}

// A herdr popup closes as soon as its command ends and takes what was printed
// with it, so a failure waits for a key first.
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

// Inside herdr, a picker works on the focused workspace's checkout, not on
// wherever the popup's pane has gone.
func (a *app) enterFocusedCheckout() error {
	if !a.insideHerdr() {
		return nil
	}
	dir, err := a.focusedCheckout()
	if err != nil {
		return err
	}
	if !a.isDir(dir) {
		return failf("cannot enter %s", dir)
	}
	a.env.Dir = a.resolve(dir)
	return nil
}

func (a *app) choose(tty *os.File, rows []row, opts picker.Options) (picker.Result, error) {
	shown := make([]string, len(rows))
	for i, r := range rows {
		shown[i] = r.display
	}
	return picker.Run(a.ctx, tty, tty, shown, opts)
}

func (a *app) pickRepo(tty *os.File) error {
	if !a.env.Rpo.Installed() {
		return failf("rpo is not installed")
	}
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
	res, err := a.choose(tty, rows, picker.Options{
		Label: "repo", Prompt: "repo> ",
		Preview: func(i int) string { return a.dirPreview(rows[i].arg) },
	})
	if err != nil || len(res.Rows) == 0 {
		return err
	}
	return a.repo(rows[res.Rows[0]].arg)
}

func (a *app) pickBranch(tty *os.File) error {
	if err := a.enterFocusedCheckout(); err != nil {
		return err
	}
	rows, err := a.branchRows()
	if err != nil {
		return err
	}
	res, err := a.choose(tty, rows, picker.Options{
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
	return a.switchTo(name, "")
}

func (a *app) pickPR(tty *os.File) error {
	if err := a.enterFocusedCheckout(); err != nil {
		return err
	}
	rows, err := a.prRows()
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return failf("no open pull requests")
	}
	res, err := a.choose(tty, rows, picker.Options{Label: "pull request", Prompt: "pr> "})
	if err != nil || len(res.Rows) == 0 {
		return err
	}
	return a.pr(rows[res.Rows[0]].arg)
}

func (a *app) pickRemove(tty *os.File, force bool) error {
	if err := a.enterFocusedCheckout(); err != nil {
		return err
	}
	rows, err := a.removalRows()
	if err != nil {
		return err
	}
	if len(rows) == 0 {
		return failf("no other worktrees under .wt")
	}
	res, err := a.choose(tty, rows, picker.Options{
		Label: "worktrees", Prompt: "remove> ", Multi: true,
		Header:  "tab: select / enter: remove the worktrees and close their workspaces",
		Preview: func(i int) string { return a.dirPreview(rows[i].arg) },
	})
	if err != nil || len(res.Rows) == 0 {
		return err
	}
	chosen := make([]row, len(res.Rows))
	for i, n := range res.Rows {
		chosen[i] = rows[n]
		fmt.Fprintln(tty, chosen[i].display)
	}
	verb := "remove these?"
	if force {
		verb = "remove these, discarding their changes and unmerged branches?"
	}
	if !confirm(tty, verb) {
		return nil
	}
	return a.removeChosen(tty, chosen, force)
}

// A refused -d is offered once more as -D; nothing else is asked.
func (a *app) removeChosen(tty io.ReadWriter, chosen []row, force bool) error {
	failed := false
	for _, r := range chosen {
		if a.remove([]string{r.arg}, force) == nil {
			continue
		}
		if !force && a.isDir(r.arg) &&
			confirm(tty, "remove "+r.display+" anyway, discarding its changes, its unmerged branch and what runs in it?") &&
			a.remove([]string{r.arg}, true) == nil {
			continue
		}
		failed = true
	}
	if failed {
		return errSilent
	}
	return nil
}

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
	if status, err := a.gitOut(dir, "-c", "color.ui=always", "status", "--short", "--branch"); err == nil {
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

func (a *app) branchPreview(branch string) string {
	for _, ref := range []string{"refs/heads/" + branch, "refs/remotes/origin/" + branch} {
		if log, err := a.gitOut(".", "log", "--oneline", "--decorate", "--color=always", "-15", ref, "--"); err == nil {
			return log
		}
	}
	return "a new branch from HEAD"
}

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
	k := readKey(tty)
	yes := k == 'y' || k == 'Y'
	fmt.Fprintln(tty)
	return yes
}
