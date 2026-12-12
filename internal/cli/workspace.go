package cli

import (
	"errors"
	"fmt"

	"github.com/halkn/hw/internal/herdr"
)

func (a *app) requireHerdr() error {
	if !a.env.Herdr.Installed() {
		return failf("herdr is not installed")
	}
	return nil
}

// workspaces is read once per invocation, and again only after it failed.
func (a *app) workspaces() ([]herdr.Workspace, error) {
	if a.wsLoaded {
		return a.ws, nil
	}
	ws, err := a.env.Herdr.Workspaces()
	if errors.Is(err, herdr.ErrNotInstalled) {
		return nil, failf("herdr is not installed")
	}
	if err != nil {
		return nil, failf("herdr could not list the workspaces")
	}
	a.ws, a.wsLoaded = ws, true
	return ws, nil
}

// forget drops what was read from herdr, which an action may have changed.
func (a *app) forget() {
	a.ws, a.wsLoaded = nil, false
	clear(a.panes)
}

// isFocused is whether w is the workspace herdr ran the command over: the id
// it hands a custom command, else the one marked focused.
func (a *app) isFocused(w herdr.Workspace) bool {
	if id := a.env.Getenv("HERDR_ACTIVE_WORKSPACE_ID"); id != "" {
		return w.ID == id
	}
	return w.Focused
}

func (a *app) workspacePanes(ws string) ([]herdr.Pane, error) {
	if p, ok := a.panes[ws]; ok {
		return p, nil
	}
	p, err := a.env.Herdr.Panes(ws)
	if err != nil {
		return nil, failf("herdr could not list the panes of %s", ws)
	}
	a.panes[ws] = p
	return p, nil
}

// herdrDid takes the outcome of an action on herdr: what was read from herdr
// may no longer hold, and a refusal is reported in herdr's words.
func (a *app) herdrDid(err error) error {
	a.forget()
	if err == nil {
		return nil
	}
	return fmt.Errorf("hw: %w", err)
}

// open gives a clone a workspace of its own, focused when one is already open
// on it. A worktree goes to herdr's `worktree open`, which focuses a workspace
// already open on it.
func (a *app) open(dir string) error {
	dir = a.resolve(dir)
	main, err := a.mainCheckout(dir)
	if err != nil {
		return err
	}
	ws, err := a.workspaces()
	if err != nil {
		return err
	}
	if a.resolve(main) != dir {
		return a.herdrDid(a.env.Herdr.OpenWorktree(main, dir))
	}
	for _, w := range ws {
		if w.Path != "" && a.resolve(w.Path) == dir {
			return a.herdrDid(a.env.Herdr.FocusWorkspace(w.ID))
		}
	}
	return a.herdrDid(a.env.Herdr.CreateWorkspace(dir))
}
