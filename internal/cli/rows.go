package cli

import (
	"fmt"
	"strings"
)

// A row is what a picker shows and the argument hw takes for it. The rows
// commands print them as `<display>\t<argument>...`.
type row struct {
	display string
	// action is the subcommand a cleanup row stands for: rm or close.
	action string
	arg    string
	// dir is the directory a cleanup row is about, empty for a workspace off
	// a checkout.
	dir string
}

// branchRows is the branches checked out in a worktree, then the other local
// ones, then those only origin has, each most recent first. lstrip rather
// than short, which turns into heads/<name> when a tag shares the name.
func (a *app) branchRows() ([]row, error) {
	main, err := a.mainCheckout(".")
	if err != nil {
		return nil, err
	}
	held := map[string]bool{}
	porcelain, _ := a.gitOut(main, "worktree", "list", "--porcelain")
	for line := range strings.SplitSeq(porcelain, "\n") {
		if b, ok := strings.CutPrefix(line, "branch refs/heads/"); ok {
			held[b] = true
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
	var rows []row
	switch host {
	case "github":
		if !a.env.GitHub.Installed() {
			return nil, failf("gh is not installed")
		}
		prs, err := a.env.GitHub.PRs(a.env.Dir)
		if err != nil {
			return nil, err
		}
		for _, p := range prs {
			rows = append(rows, row{display: fmt.Sprintf("#%d  %s  (%s)", p.Number, p.Title, p.Author), arg: fmt.Sprint(p.Number)})
		}
	case "azure":
		if !a.env.Azure.Installed() {
			return nil, failf("az is not installed")
		}
		prs, err := a.env.Azure.PRs(a.env.Dir)
		if err != nil {
			return nil, err
		}
		for _, p := range prs {
			rows = append(rows, row{display: fmt.Sprintf("!%d  %s  (%s)", p.Number, p.Title, p.Author), arg: fmt.Sprint(p.Number)})
		}
	}
	return rows, nil
}

// spaceRows is every open workspace other than the focused one, whose shells
// the picker was opened from, and every worktree under the root with no
// workspace. A worktree is removed by its path, once however many workspaces
// stand on it; any other workspace is only closed, so a clone is never
// deleted from here.
func (a *app) spaceRows() ([]row, error) {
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
			if rest, ok := strings.CutPrefix(dir, a.env.Home); ok && a.env.Home != "" {
				shown = "~" + rest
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

func (a *app) cmdBranches() error {
	rows, err := a.branchRows()
	for _, r := range rows {
		fmt.Fprintf(a.env.Stdout, "%s\t%s\n", r.display, r.arg)
	}
	return err
}

func (a *app) cmdPRs() error {
	rows, err := a.prRows()
	for _, r := range rows {
		fmt.Fprintf(a.env.Stdout, "%s\t%s\n", r.display, r.arg)
	}
	return err
}

func (a *app) cmdSpaces() error {
	rows, err := a.spaceRows()
	for _, r := range rows {
		fmt.Fprintf(a.env.Stdout, "%s\t%s\t%s\t%s\n", r.display, r.action, r.arg, r.dir)
	}
	return err
}

// cmdList reads the layout rather than herdr, so it works outside herdr too.
func (a *app) cmdList() error {
	root := a.resolve(a.root())
	for _, dir := range layoutDirs(root) {
		fmt.Fprintf(a.env.Stdout, "%s\t%s\n", label(dir, root), dir)
	}
	return nil
}

// focused is the focused workspace's checkout. The pane's cwd only stands in
// for a workspace off a checkout, as it moves with every cd in that pane.
func (a *app) focused() (string, error) {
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
	dir, err := a.focused()
	if err != nil {
		return err
	}
	fmt.Fprintln(a.env.Stdout, dir)
	return nil
}
