package cli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/halkn/hw/internal/forge"
)

type row struct {
	display string
	action  string
	arg     string
	dir     string
}

// lstrip rather than short, which turns into heads/<name> when a tag shares
// the name.
func (a *app) branchRows() ([]row, error) {
	wts, err := a.worktrees(".")
	if err != nil {
		return nil, err
	}
	main := wts[0].path
	held := map[string]bool{}
	for _, w := range wts {
		if w.branch != "" {
			held[w.branch] = true
		}
	}
	refs := func(lstrip, prefix string) []string {
		out, _ := a.gitOut(main, "for-each-ref", "--sort=-committerdate", "--format=%(refname:lstrip="+lstrip+")", prefix)
		if out == "" {
			return nil
		}
		return strings.Split(out, "\n")
	}
	kind := func(k, b string) row { return row{display: fmt.Sprintf("%-8s %s", k, b), arg: b} }
	var worktrees, locals, origins []row
	seen := map[string]bool{}
	for _, b := range refs("2", "refs/heads") {
		seen[b] = true
		if held[b] {
			worktrees = append(worktrees, kind("worktree", b))
		} else {
			locals = append(locals, kind("local", b))
		}
	}
	for _, b := range refs("3", "refs/remotes/origin") {
		if b != "HEAD" && !seen[b] {
			origins = append(origins, kind("origin", b))
		}
	}
	return append(append(worktrees, locals...), origins...), nil
}

func (a *app) prRows() ([]row, error) {
	if _, err := a.mainCheckout("."); err != nil {
		return nil, err
	}
	host, err := a.host()
	if err != nil {
		return nil, err
	}
	// GitHub numbers a pull request #n, Azure DevOps !n.
	var installed bool
	var list func(string) ([]forge.PR, error)
	var tool, mark string
	switch host {
	case "github":
		installed, list, tool, mark = a.env.GitHub.Installed(), a.env.GitHub.PRs, "gh", "#"
	case "azure":
		installed, list, tool, mark = a.env.Azure.Installed(), a.env.Azure.PRs, "az", "!"
	}
	if !installed {
		return nil, failf("%s is not installed", tool)
	}
	prs, err := list(a.env.Dir)
	if err != nil {
		return nil, err
	}
	rows := make([]row, len(prs))
	for i, p := range prs {
		n := strconv.Itoa(p.Number)
		rows[i] = row{display: fmt.Sprintf("%s%s  %s  (%s)", mark, n, p.Title, p.Author), arg: n}
	}
	return rows, nil
}

func (a *app) cleanupRows() ([]row, error) {
	root := a.resolve(a.root())
	ws, err := a.workspaces()
	if err != nil {
		return nil, err
	}
	listed := map[string]bool{}
	// The focused worktree is left out whichever workspace stands on it.
	for _, w := range ws {
		if a.isFocused(w) && w.Path != "" {
			listed[a.resolve(w.Path)] = true
		}
	}
	var rows []row
	for _, w := range ws {
		if a.isFocused(w) {
			continue
		}
		dir := w.Path
		if dir != "" {
			dir = a.resolve(dir)
		}
		if inLayout(dir, root) {
			if listed[dir] {
				continue
			}
			listed[dir] = true
			rows = append(rows, row{display: fmt.Sprintf("[%d] %s", w.Number, label(dir, root)), action: "rm", arg: dir, dir: dir})
			continue
		}
		shown := w.Label
		if dir != "" {
			shown = dir
			if a.env.Home != "" && within(dir, a.env.Home) {
				shown = "~" + strings.TrimPrefix(dir, a.env.Home)
			}
		}
		rows = append(rows, row{display: fmt.Sprintf("[%d] %s", w.Number, shown), action: "close", arg: w.ID, dir: dir})
	}
	for _, dir := range layoutDirs(root) {
		if !listed[dir] {
			rows = append(rows, row{display: "[-] " + label(dir, root), action: "rm", arg: dir, dir: dir})
		}
	}
	return rows, nil
}

func (a *app) printRows(rows []row, err error) error {
	for _, r := range rows {
		fmt.Fprintf(a.env.Stdout, "%s\t%s\n", r.display, r.arg)
	}
	return err
}

func (a *app) cmdBranches() error { return a.printRows(a.branchRows()) }

func (a *app) cmdPRs() error { return a.printRows(a.prRows()) }

func (a *app) cmdSpaces() error {
	rows, err := a.cleanupRows()
	for _, r := range rows {
		fmt.Fprintf(a.env.Stdout, "%s\t%s\t%s\t%s\n", r.display, r.action, r.arg, r.dir)
	}
	return err
}

func (a *app) cmdList() error {
	root := a.resolve(a.root())
	for _, dir := range layoutDirs(root) {
		fmt.Fprintf(a.env.Stdout, "%s\t%s\n", label(dir, root), dir)
	}
	return nil
}

func (a *app) focusedCheckout() (string, error) {
	ws, err := a.workspaces()
	if err != nil {
		return "", err
	}
	for _, w := range ws {
		if !a.isFocused(w) {
			continue
		}
		if w.Path != "" {
			return w.Path, nil
		}
		break
	}
	if cwd := a.env.Getenv("HERDR_ACTIVE_PANE_CWD"); cwd != "" {
		return cwd, nil
	}
	return "", failf("the focused workspace has no checkout")
}

func (a *app) cmdFocused() error {
	dir, err := a.focusedCheckout()
	if err != nil {
		return err
	}
	fmt.Fprintln(a.env.Stdout, dir)
	return nil
}
