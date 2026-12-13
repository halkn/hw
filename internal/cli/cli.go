package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/halkn/hw/internal/forge"
	"github.com/halkn/hw/internal/herdr"
)

const usage = `usage: hw [<branch|path> [<start-point>]]
       hw -d|-D [<branch|path>...]
       hw --pr [<number>]
       hw --repo [<spec|path>]

  hw <target>         switch to the worktree of a branch, making it under
                      <main checkout>/.wt when there is none: from the local
                      branch, else from origin's, else from <start-point>
                      (HEAD when left out). The last line of stdout is its path.
  hw -d <target>...   remove worktrees under .wt and close their workspaces;
                      git refuses one with changes and keeps an unmerged branch
  hw -D <target>...   remove them anyway, with their branches
  hw --pr <number>    switch to the head branch of a pull request (GitHub or
                      Azure DevOps, not from a fork)
  hw --repo <spec>    open a workspace on a clone (` + "`rpo get`" + ` first)

Inside herdr, the worktree is opened in a workspace, or focused when one is
open. With no target on a terminal, hw, -d, --pr and --repo open a picker; off
one, hw lists the worktrees as <path><TAB><branch>.
`

type Herdr interface {
	Installed() bool
	Workspaces() ([]herdr.Workspace, error)
	Panes(workspace string) ([]herdr.Pane, error)
	Foreground(pane string) (herdr.Foreground, error)
	OpenWorktree(main, path string) error
	CreateWorkspace(dir string) error
	FocusWorkspace(id string) error
	CloseWorkspace(id string) error
}

type GitHub interface {
	Installed() bool
	PRHead(dir, number string) (forge.Head, error)
	PRs(dir string) ([]forge.PR, error)
}

type Azure interface {
	Installed() bool
	PRSource(dir, number string) (string, error)
	PRs(dir string) ([]forge.PR, error)
}

type Rpo interface {
	Installed() bool
	Get(dir, spec string) (string, error)
	List(dir string) ([]string, error)
}

// Env is everything hw takes from the process, so tests can supply it.
type Env struct {
	Stdout, Stderr io.Writer
	Getenv         func(string) string
	Home           string
	// Dir is the working directory: the repository a target is looked up in,
	// where a start-point is resolved, and the worktree -d refuses to remove
	// from under the caller.
	Dir    string
	Herdr  Herdr
	GitHub GitHub
	Azure  Azure
	Rpo    Rpo
	// Terminal returns the terminal to draw a picker on, or nil when stdin
	// or stderr is not one.
	Terminal func() (*os.File, error)
}

type exitError struct {
	code int
}

func (e *exitError) Error() string { return fmt.Sprintf("exit status %d", e.code) }

var errSilent = &exitError{code: 1}

func failf(format string, a ...any) error {
	return fmt.Errorf(format, a...)
}

type app struct {
	ctx      context.Context
	env      Env
	ws       []herdr.Workspace
	wsLoaded bool
	panes    map[string][]herdr.Pane
}

func Run(ctx context.Context, args []string, env Env) int {
	a := &app{ctx: ctx, env: env, panes: map[string][]herdr.Pane{}}
	return a.report(a.dispatch(args))
}

// A tool that failed has already written its own reason; only its exit status
// is passed on.
func (a *app) report(err error) int {
	if err == nil {
		return 0
	}
	if ee, ok := errors.AsType[*exitError](err); ok {
		return ee.code
	}
	if xe, ok := errors.AsType[*exec.ExitError](err); ok {
		return xe.ExitCode()
	}
	fmt.Fprintln(a.env.Stderr, "hw: "+err.Error())
	return 1
}

type mode string

const (
	modeSwitch      mode = ""
	modeRemove      mode = "-d"
	modeForceRemove mode = "-D"
	modePR          mode = "--pr"
	modeRepo        mode = "--repo"
)

func (a *app) usageError() error {
	fmt.Fprint(a.env.Stderr, usage)
	return errSilent
}

// Every argument that is not a flag is a target, so no name is taken for a
// command.
func (a *app) dispatch(args []string) error {
	m := modeSwitch
	var targets []string
	flags := true
	for _, arg := range args {
		if !flags || arg == "-" || !strings.HasPrefix(arg, "-") {
			targets = append(targets, arg)
			continue
		}
		switch arg {
		case "--":
			flags = false
		case "-h", "--help":
			fmt.Fprint(a.env.Stdout, usage)
			return nil
		case string(modeRemove), string(modeForceRemove), string(modePR), string(modeRepo):
			if m != modeSwitch && m != mode(arg) {
				return failf("%s and %s do not go together", m, arg)
			}
			m = mode(arg)
		default:
			fmt.Fprintf(a.env.Stderr, "hw: unknown option: %s\n", arg)
			return a.usageError()
		}
	}

	if len(targets) == 0 {
		if tty := a.terminal(); tty != nil {
			return a.pick(tty, m)
		}
		if m == modeSwitch {
			return a.list()
		}
		return a.usageError()
	}
	switch m {
	case modeRemove, modeForceRemove:
		return a.remove(targets, m == modeForceRemove)
	case modePR:
		if len(targets) > 1 {
			return a.usageError()
		}
		return a.pr(strings.TrimLeft(targets[0], "#!"))
	case modeRepo:
		if len(targets) > 1 {
			return a.usageError()
		}
		return a.repo(targets[0])
	}
	if len(targets) > 2 {
		return a.usageError()
	}
	start := ""
	if len(targets) == 2 {
		start = targets[1]
	}
	return a.switchTo(targets[0], start)
}
