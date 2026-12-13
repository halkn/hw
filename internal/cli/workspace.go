package cli

import (
	"errors"
	"fmt"

	"github.com/halkn/hw/internal/herdr"
)

// herdr marks its panes with HERDR_ENV, and a custom command it runs with
// HERDR_ACTIVE_WORKSPACE_ID, which is what a popup is given.
func (a *app) insideHerdr() bool {
	return a.env.Getenv("HERDR_ENV") == "1" || a.env.Getenv("HERDR_ACTIVE_WORKSPACE_ID") != ""
}

func (a *app) requireHerdr() error {
	if !a.env.Herdr.Installed() {
		return failf("herdr is not installed")
	}
	return nil
}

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

func (a *app) forget() {
	a.ws, a.wsLoaded = nil, false
	clear(a.panes)
}

// herdr hands a custom command the workspace it ran over as
// HERDR_ACTIVE_WORKSPACE_ID.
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

func (a *app) afterHerdrAction(err error) error {
	a.forget()
	return err
}

func (a *app) warnf(format string, args ...any) {
	fmt.Fprintf(a.env.Stderr, "hw: "+format+"\n", args...)
}

// on reports whether the workspace w is open on the checkout at p.
func (a *app) on(w herdr.Workspace, p string) bool {
	return w.Path != "" && a.resolve(w.Path) == p
}
