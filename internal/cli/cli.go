// Package cli is hw's command line. The judgement stays with git, gh, az and
// herdr; what is hw's is where a worktree lands, how their arguments are put
// together, and the rows. Given its arguments, no subcommand asks anything;
// repo, branch, pr and rm open a picker only when given none on a terminal.
// The layout:
//
//	$WT_ROOT/<owner>/<repo>/<branch, with / folded to ->
package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"

	"github.com/halkn/hw/internal/forge"
	"github.com/halkn/hw/internal/herdr"
)

const usage = `usage: hw <command> [<args>]

  repo <spec|path>                open a workspace on the clone (` + "`rpo get`" + ` first)
  branch <name> [<base>]          create or reuse its worktree and open it
  pr <number>                     the same for a pull request (GitHub or Azure DevOps)
  rm [-f] <path|branch|id>...     remove worktrees, close their workspaces, delete merged branches
  close <id>...                   close workspaces only
  branches                        rows of the branches to open
  prs                             rows of the open pull requests
  spaces                          rows to clean up (workspaces, then idle worktrees)
  list                            rows of every worktree under $WT_ROOT
  focused                         the checkout of the focused workspace
  root                            print $WT_ROOT

Opening a workspace that is already open focuses it instead. rm refuses a
worktree with local changes or a running process in one of its panes; -f
removes it anyway. A branch is deleted when it is in origin's default branch,
squash merges included, and kept otherwise. Outside herdr, rm uses git alone.

With no arguments on a terminal, repo, branch, pr and rm open a picker: of the
clones, of the branches and pull requests of the focused workspace's
repository, and of the workspaces and worktrees to clean up.
`

type Herdr interface {
	Installed() bool
	Workspaces() ([]herdr.Workspace, error)
	Panes(workspace string) ([]herdr.Pane, error)
	Foreground(pane string) (herdr.Foreground, error)
	OpenWorktree(main, path string) error
	CreateWorkspace(dir string) error
	FocusWorkspace(id string) error
	RemoveWorktree(workspace string, force bool) error
	CloseWorkspace(id string) error
}

type GitHub interface {
	Installed() bool
	PRHead(dir, number string) (string, error)
	PRCheckout(dir, number, path string) error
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
	// Dir is the working directory: where git runs when no checkout is named,
	// and the worktree rm refuses to remove from under the caller.
	Dir    string
	Herdr  Herdr
	GitHub GitHub
	Azure  Azure
	Rpo    Rpo
	// Terminal returns the terminal to draw a picker on, or nil when stdin
	// or stderr is not one.
	Terminal func() (*os.File, error)
}

// exitError is a failure whose reason, if any, is already on stderr.
type exitError struct {
	code int
}

func (e *exitError) Error() string { return fmt.Sprintf("exit status %d", e.code) }

var errSilent = &exitError{code: 1}

func failf(format string, a ...any) error {
	return fmt.Errorf("hw: "+format, a...)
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

// report writes err's reason and returns the exit status it stands for. A
// tool that failed already wrote its own reason, and its status is passed on.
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
	fmt.Fprintln(a.env.Stderr, err)
	return 1
}

func (a *app) dispatch(args []string) error {
	if len(args) == 0 {
		fmt.Fprint(a.env.Stderr, usage)
		return errSilent
	}
	cmd, rest := args[0], args[1:]
	switch cmd {
	case "root":
		fmt.Fprintln(a.env.Stdout, a.root())
		return nil
	case "repo":
		return a.cmdRepo(rest)
	case "branch":
		return a.cmdBranch(rest)
	case "pr":
		return a.cmdPR(rest)
	case "rm":
		return a.cmdRm(rest)
	case "close":
		return a.cmdClose(rest)
	case "branches":
		return a.cmdBranches()
	case "prs":
		return a.cmdPRs()
	case "spaces":
		return a.cmdSpaces()
	case "list":
		return a.cmdList()
	case "focused":
		return a.cmdFocused()
	case "-h", "--help", "help":
		fmt.Fprint(a.env.Stdout, usage)
		return nil
	default:
		fmt.Fprintf(a.env.Stderr, "hw: unknown subcommand: %s\n", cmd)
		fmt.Fprint(a.env.Stderr, usage)
		return errSilent
	}
}

func usageError(line string) error {
	return errors.New("usage: " + line)
}

func (a *app) printUsage(line string) {
	fmt.Fprintln(a.env.Stdout, "usage: "+line)
}
