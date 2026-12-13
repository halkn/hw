package cli

import (
	"github.com/halkn/hw/internal/herdr"
	"github.com/halkn/hw/internal/worktree"
)

func (a *app) removalTarget(target string) (*worktree.Repo, string, error) {
	if repo, p, ok := a.atPath(target); ok {
		return repo, p, nil
	}
	repo, err := a.repoHere()
	if err != nil {
		return nil, "", err
	}
	p, err := repo.Find(target)
	return repo, p, err
}

type rmPlan struct {
	toClose      []string
	leftBehind   []string
	panesToCheck []string
}

// A workspace on the worktree is closed, and so is one with no checkout whose
// panes are all inside it, unless it is the focused one. Any other pane inside
// is only named.
func (a *app) plan(ws []herdr.Workspace, wtPath string) (rmPlan, error) {
	var p rmPlan
	for _, w := range ws {
		panes, err := a.workspacePanes(w.ID)
		if err != nil {
			return p, err
		}
		if a.on(w, wtPath) {
			p.toClose = append(p.toClose, w.ID)
			for _, pane := range panes {
				p.panesToCheck = append(p.panesToCheck, pane.ID)
			}
			continue
		}
		var here []string
		outside := 0
		for _, pane := range panes {
			if pane.Cwd != "" && worktree.Within(a.resolve(pane.Cwd), wtPath) {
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
			p.toClose = append(p.toClose, w.ID)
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
			return failf("%s is running %s; -D removes %s anyway", pane, fg.What, wtPath)
		}
	}
	return nil
}

// git removes before herdr closes anything, so a worktree git refuses keeps
// its workspaces.
func (a *app) removeOne(repo *worktree.Repo, wtPath string, force bool) error {
	branch := repo.BranchAt(wtPath)

	var p rmPlan
	if ws, err := a.workspaces(); err == nil {
		if p, err = a.plan(ws, wtPath); err != nil {
			return err
		}
	} else if a.insideHerdr() {
		return err
	}
	if !force {
		if err := a.idle(wtPath, p.panesToCheck); err != nil {
			return err
		}
	}

	if err := repo.Remove(wtPath, force); err != nil {
		return err
	}
	closeErr := a.closeAll(p.toClose)
	for _, pane := range p.leftBehind {
		a.warnf("%s is left in the removed %s", pane, wtPath)
	}
	if err := repo.DeleteBranch(branch, force); err != nil {
		return err
	}
	return closeErr
}

// Every target is tried; the exit status is the last failure's.
func (a *app) remove(targets []string, force bool) error {
	code := 0
	for _, target := range targets {
		repo, p, err := a.removalTarget(target)
		if err == nil {
			err = repo.Removable(p)
		}
		if err == nil {
			err = a.removeOne(repo, p, force)
		}
		if c := a.report(err); c != 0 {
			code = c
		}
	}
	if code != 0 {
		return &exitError{code: code}
	}
	return nil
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
