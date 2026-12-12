package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// A workspace id (w1, w2, ...) is numbered by herdr, so a branch is tried
// before it.
func (a *app) target(arg string) (string, error) {
	if strings.Contains(arg, "/") && a.isDir(arg) {
		return a.resolve(arg), nil
	}
	main, mainErr := a.mainCheckout(".")
	var byBranch string
	if mainErr == nil {
		byBranch = a.worktreePath(main, arg)
		if a.isDir(byBranch) || a.hasRef(main, "refs/heads/"+arg) {
			return byBranch, nil
		}
	}
	if ws, err := a.workspaces(); err == nil {
		for _, w := range ws {
			if w.ID == arg && w.Path != "" {
				return a.resolve(w.Path), nil
			}
		}
	}
	if mainErr != nil {
		return "", failf("not a path, a workspace, or a branch of a repository here: %s", arg)
	}
	return byBranch, nil
}

// git removes the worktree the caller stands in without complaint.
func (a *app) removable(wtPath string) error {
	root, resolved := a.resolve(a.root()), a.resolve(wtPath)
	if !inLayout(resolved, root) {
		return failf("not a worktree under %s: %s", root, wtPath)
	}
	if within(a.resolve(a.env.Dir), resolved) {
		return failf("cannot remove the worktree you are standing in: %s", wtPath)
	}
	if !a.isDir(wtPath) {
		return failf("no such worktree: %s", wtPath)
	}
	return nil
}

// git's own `branch -d` and `--merged` take a squash-merged branch as
// unmerged.
func (a *app) mergedIntoDefault(main, branch string) bool {
	local := "refs/heads/" + branch
	if a.gitOK(main, "merge-base", "--is-ancestor", local, "refs/remotes/origin/HEAD") {
		return true
	}
	tree, err := a.gitOut(main, "merge-tree", "--write-tree", "refs/remotes/origin/HEAD", local)
	if err != nil {
		return false
	}
	base, err := a.gitOut(main, "rev-parse", "refs/remotes/origin/HEAD^{tree}")
	return err == nil && tree == base
}

func (a *app) dropIfMerged(main, branch string) {
	if branch == "" {
		return
	}
	def, err := a.gitOut(main, "symbolic-ref", "--short", "-q", "refs/remotes/origin/HEAD")
	if err != nil {
		a.warnf("kept the branch %s; origin/HEAD is not set (git remote set-head origin --auto)", branch)
		return
	}
	if branch == strings.TrimPrefix(def, "origin/") {
		return
	}
	if a.mergedIntoDefault(main, branch) {
		_ = a.gitLoud(main, "branch", "-D", "-q", "--", branch)
		return
	}
	a.warnf("kept the branch %s, which is not merged into %s", branch, def)
}

type rmPlan struct {
	// carrier is closed by herdr's `worktree remove`.
	carrier      string
	alsoClose    []string
	leftBehind   []string
	panesToCheck []string
}

func (a *app) plan(wtPath string) (rmPlan, error) {
	var p rmPlan
	inside := func(dir string) bool {
		if dir == "" {
			return false
		}
		return within(a.resolve(dir), wtPath)
	}
	for _, w := range a.ws {
		panes, err := a.workspacePanes(w.ID)
		if err != nil {
			return p, err
		}
		if w.Path != "" && a.resolve(w.Path) == wtPath {
			p.carrier = w.ID
			for _, pane := range panes {
				p.panesToCheck = append(p.panesToCheck, pane.ID)
			}
			continue
		}
		var here []string
		outside := 0
		for _, pane := range panes {
			if inside(pane.Cwd) {
				here = append(here, pane.ID)
			} else {
				outside++
			}
		}
		if len(here) == 0 {
			continue
		}
		p.panesToCheck = append(p.panesToCheck, here...)
		if w.Path == "" && outside == 0 && !a.isFocused(w) {
			p.alsoClose = append(p.alsoClose, w.ID)
		} else {
			p.leftBehind = append(p.leftBehind, here...)
		}
	}
	return p, nil
}

func (a *app) idle(wtPath string, panes []string) error {
	for _, pane := range panes {
		fg, err := a.env.Herdr.Foreground(pane)
		if err != nil {
			return failf("herdr could not tell what %s runs", pane)
		}
		if fg.Busy {
			return failf("%s is running %s; -f removes %s anyway", pane, fg.What, wtPath)
		}
	}
	return nil
}

// herdr's `worktree remove` closes only the workspace that carries the
// checkout and removes regardless of what runs in it.
func (a *app) rmOne(wtPath string, force bool) error {
	main, err := a.mainCheckout(wtPath)
	if err != nil {
		return err
	}
	branch, _ := a.gitOut(wtPath, "symbolic-ref", "--short", "-q", "HEAD")

	var p rmPlan
	if _, err := a.workspaces(); err == nil {
		if p, err = a.plan(wtPath); err != nil {
			return err
		}
	} else {
		a.report(err)
		if a.env.Getenv("HERDR_ENV") == "1" {
			return errSilent
		}
		a.warnf("not inside herdr; removing with git alone")
	}
	if !force {
		if err := a.idle(wtPath, p.panesToCheck); err != nil {
			return err
		}
	}

	if p.carrier != "" {
		if err := a.afterHerdrAction(a.env.Herdr.RemoveWorktree(p.carrier, force)); err != nil {
			return err
		}
	} else {
		args := []string{"worktree", "remove"}
		if force {
			args = append(args, "--force")
		}
		if err := a.gitLoud(main, append(args, "--", wtPath)...); err != nil {
			return err
		}
	}
	_ = os.Remove(filepath.Dir(wtPath))

	closeErr := a.closeAll(p.alsoClose)
	for _, pane := range p.leftBehind {
		a.warnf("%s is left in the removed %s", pane, wtPath)
	}
	a.dropIfMerged(main, branch)
	return closeErr
}

func (a *app) rm(force bool, targets []string) error {
	code := 0
	for _, arg := range targets {
		wtPath, err := a.target(arg)
		if err == nil {
			err = a.removable(wtPath)
		}
		if err != nil {
			a.report(err)
			code = 1
			continue
		}
		if c := a.report(a.rmOne(a.resolve(wtPath), force)); c != 0 {
			code = c
		}
	}
	if code != 0 {
		return &exitError{code: code}
	}
	return nil
}

func (a *app) cmdRm(args []string) error {
	const u = "hw rm [-f] <path|branch|id>..."
	if len(args) == 0 {
		if tty := a.terminal(); tty != nil {
			return a.pickSpaces(tty)
		}
	}
	force := false
	var targets []string
	for _, arg := range args {
		switch {
		case arg == "-f" || arg == "--force":
			force = true
		case arg == "-h" || arg == "--help":
			a.printUsage(u)
			return nil
		case strings.HasPrefix(arg, "-"):
			return errors.New("hw rm: unknown option: " + arg)
		default:
			targets = append(targets, arg)
		}
	}
	if len(targets) == 0 {
		return usageError(u)
	}
	return a.rm(force, targets)
}

func (a *app) cmdClose(ids []string) error {
	if len(ids) == 0 {
		return usageError("hw close <id>...")
	}
	if err := a.requireHerdr(); err != nil {
		return err
	}
	return a.closeAll(ids)
}

func (a *app) closeAll(ids []string) error {
	var err error
	for _, id := range ids {
		if a.report(a.afterHerdrAction(a.env.Herdr.CloseWorkspace(id))) != 0 {
			err = errSilent
		}
	}
	return err
}
