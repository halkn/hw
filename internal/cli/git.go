package cli

import (
	"bytes"
	"errors"
	"io"
	"os/exec"
	"strings"
)

func (a *app) gitCmd(dir string, args ...string) *exec.Cmd {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Dir = a.env.Dir
	return cmd
}

// gitOut is git's stdout without the final newline; git's stderr is dropped.
func (a *app) gitOut(dir string, args ...string) (string, error) {
	cmd := a.gitCmd(dir, args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, io.Discard
	err := cmd.Run()
	return strings.TrimSuffix(out.String(), "\n"), err
}

func (a *app) gitOK(dir string, args ...string) bool {
	_, err := a.gitOut(dir, args...)
	return err == nil
}

// gitLoud runs git with all its output on stderr: stdout carries only hw's
// own results. A failure passes git's exit status on, its reason already
// written.
func (a *app) gitLoud(dir string, args ...string) error {
	cmd := a.gitCmd(dir, args...)
	cmd.Stdout, cmd.Stderr = a.env.Stderr, a.env.Stderr
	err := cmd.Run()
	if xe, ok := errors.AsType[*exec.ExitError](err); ok {
		return &exitError{code: xe.ExitCode()}
	}
	return err
}

func (a *app) hasRef(dir, ref string) bool {
	return a.gitOK(dir, "show-ref", "--verify", "--quiet", ref)
}

type worktree struct {
	path string
	// branch is the name under refs/heads/, empty for a detached HEAD.
	branch string
}

// worktrees is every worktree of the repository at dir. `git worktree list`
// always names the main checkout first, whichever worktree git is asked from.
func (a *app) worktrees(dir string) ([]worktree, error) {
	out, err := a.gitOut(dir, "worktree", "list", "--porcelain")
	if err != nil || out == "" {
		return nil, failf("not inside a git repository")
	}
	var wts []worktree
	for line := range strings.SplitSeq(out, "\n") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			wts = append(wts, worktree{path: p})
		} else if b, ok := strings.CutPrefix(line, "branch refs/heads/"); ok && len(wts) > 0 {
			wts[len(wts)-1].branch = b
		}
	}
	return wts, nil
}

// mainCheckout is the checkout every worktree of the repository hangs off.
func (a *app) mainCheckout(dir string) (string, error) {
	wts, err := a.worktrees(dir)
	if err != nil {
		return "", err
	}
	return wts[0].path, nil
}

// checkedOut is the worktree, wherever it is, that has the branch checked out.
func (a *app) checkedOut(main, branch string) (string, bool) {
	wts, _ := a.worktrees(main)
	for _, w := range wts {
		if w.branch == branch {
			return w.path, true
		}
	}
	return "", false
}

// host is read off origin's URL as configured, before any insteadOf rewrites
// it.
func (a *app) host() (string, error) {
	url, err := a.gitOut(".", "config", "--get", "remote.origin.url")
	if err != nil {
		return "", failf("this repository has no origin")
	}
	has := func(s string) bool { return strings.Contains(url, s+":") || strings.Contains(url, s+"/") }
	switch {
	case has("github.com"):
		return "github", nil
	case has("dev.azure.com"), has(".visualstudio.com"):
		return "azure", nil
	}
	return "", failf("origin is neither GitHub nor Azure DevOps: %s", url)
}
