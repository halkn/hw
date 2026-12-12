package cli

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// target resolves an rm argument: a path; else a branch of the repository
// here that has a worktree under the root or exists at all; else an open
// workspace's id. A branch comes before an id, which is herdr's to number
// (w1, w2, ...).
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

// removable takes only a directory of the layout under the root, which keeps
// out the main checkout and Claude Code's .claude/worktrees (an agent may
// still be running there). The one thing git removes without complaint is
// the worktree the caller stands in, so that is refused here as well.
func (a *app) removable(wtPath string) error {
	root, resolved := a.resolve(a.root()), a.resolve(wtPath)
	if !inLayout(resolved, root) {
		return failf("not a worktree under %s: %s", root, wtPath)
	}
	if cwd := a.resolve(a.env.Dir); cwd == resolved || strings.HasPrefix(cwd, resolved+"/") {
		return failf("cannot remove the worktree you are standing in: %s", wtPath)
	}
	if !a.isDir(wtPath) {
		return failf("no such worktree: %s", wtPath)
	}
	return nil
}

// merged is whether origin's default branch contains the branch, or, what a
// squash merge leaves, merging it there changes nothing. Its upstream does
// not count: a pushed branch whose pull request is still open is not merged.
// git's own `branch -d` and `--merged` take a squash-merged branch as
// unmerged.
func (a *app) merged(main, branch string) bool {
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

// dropBranch deletes the branch once its worktree is gone, unless it is the
// default branch or not merged.
func (a *app) dropBranch(main, branch string) {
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
	if a.merged(main, branch) {
		_ = a.gitLoud(main, "branch", "-D", "-q", "--", branch)
		return
	}
	a.warnf("kept the branch %s, which is not merged into %s", branch, def)
}

// rmPlan is what removing a worktree means for the open workspaces.
type rmPlan struct {
	// carrier is the workspace whose checkout it is, which herdr's `worktree
	// remove` closes.
	carrier string
	// close is the workspaces with no checkout of their own whose panes are
	// all inside it, closed with it (not the focused one).
	close []string
	// stranded is the panes of any other workspace inside it, only named.
	stranded []string
	// check is every pane that would lose its directory.
	check []string
}

func (a *app) plan(wtPath string) (rmPlan, error) {
	var p rmPlan
	inside := func(dir string) bool {
		if dir == "" {
			return false
		}
		r := a.resolve(dir)
		return r == wtPath || strings.HasPrefix(r, wtPath+"/")
	}
	for _, w := range a.ws {
		panes, err := a.workspacePanes(w.ID)
		if err != nil {
			return p, err
		}
		if w.Path != "" && a.resolve(w.Path) == wtPath {
			p.carrier = w.ID
			for _, pane := range panes {
				p.check = append(p.check, pane.ID)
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
		p.check = append(p.check, here...)
		if w.Path == "" && outside == 0 && !a.isFocused(w) {
			p.close = append(p.close, w.ID)
		} else {
			p.stranded = append(p.stranded, here...)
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

// rmOne removes one worktree. herdr's `worktree remove` closes only the
// workspace that carries the checkout and removes regardless of what runs in
// it, so the rest is hw's (plan). Outside herdr there are no panes to check,
// and git alone removes it.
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
		if err := a.idle(wtPath, p.check); err != nil {
			return err
		}
	}

	if p.carrier != "" {
		if err := herdrRefused(a.env.Herdr.RemoveWorktree(p.carrier, force)); err != nil {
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

	var errs []error
	for _, ws := range p.close {
		if err := herdrRefused(a.env.Herdr.CloseWorkspace(ws)); err != nil {
			a.report(err)
			errs = append(errs, errSilent)
		}
	}
	for _, pane := range p.stranded {
		a.warnf("%s is left in the removed %s", pane, wtPath)
	}
	a.dropBranch(main, branch)
	return errors.Join(errs...)
}

// rm attempts every target, and fails with the last refusal's status.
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
	failed := false
	for _, id := range ids {
		if err := herdrRefused(a.env.Herdr.CloseWorkspace(id)); err != nil {
			a.report(err)
			failed = true
		}
	}
	if failed {
		return errSilent
	}
	return nil
}
