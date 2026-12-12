package cli

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// fetch brings only the one branch into its remote-tracking ref, even when
// origin's history rewrote it.
func (a *app) fetch(main, branch string) bool {
	return a.gitOK(main, "fetch", "-q", "origin", "+refs/heads/"+branch+":refs/remotes/origin/"+branch)
}

// reuse checks that an existing directory holds the branch asked for: / folds
// to -, so another branch may be sitting there. With qualified, a branch
// qualified by an owner also counts, as gh names a fork's head that way.
func (a *app) reuse(wtPath, branch string, qualified bool) error {
	held, _ := a.gitOut(wtPath, "symbolic-ref", "--short", "-q", "HEAD")
	if held == branch || (qualified && strings.HasSuffix(held, "/"+branch)) {
		return nil
	}
	if held == "" {
		held = "a detached HEAD"
	}
	return failf("%s holds %s, not %s", wtPath, held, branch)
}

func (a *app) warnf(format string, args ...any) {
	fmt.Fprintf(a.env.Stderr, "hw: "+format+"\n", args...)
}

// forward brings a pull request's head up to origin when that only moves it
// forward: its head moves on after the worktree is made. A diverged or dirty
// one is left at its own tip, with a word. at is the worktree that has it
// checked out, if any.
func (a *app) forward(main, branch, at string) {
	local, remote := "refs/heads/"+branch, "refs/remotes/origin/"+branch
	if !a.gitOK(main, "merge-base", "--is-ancestor", local, remote) {
		if !a.gitOK(main, "merge-base", "--is-ancestor", remote, local) {
			a.warnf("%s has diverged from origin; left at its own tip", branch)
		}
		return
	}
	if at != "" {
		if a.gitLoud(at, "merge", "--ff-only", "-q", remote) != nil {
			a.warnf("could not bring %s up to origin/%s; left at its own tip", at, branch)
		}
		return
	}
	_ = a.gitLoud(main, "branch", "-f", "-q", "--", branch, remote)
}

// add returns the branch's worktree, making it when there is none. A branch
// already checked out somewhere, the main checkout included, is used where it
// is. Otherwise, with no base, it is picked up where it already is, locally
// and then on origin, so one that exists only on the remote is tracked rather
// than forked from HEAD, which herdr's own `worktree create` does. When origin
// cannot be reached, what the last fetch knew of it still counts. A base
// always means a new branch, resolved like a fresh one against the working
// directory. With fromOrigin, the branch has to come from origin and is
// brought up to it, as a pull request's head is.
func (a *app) add(main, branch, base string, fromOrigin bool) (string, error) {
	var start string
	var err error
	if base != "" {
		start, err = a.gitOut(".", "rev-parse", "-q", "--verify", base+"^{commit}")
		if err != nil {
			return "", failf("no such commit: %s", base)
		}
	} else if start, err = a.gitOut(".", "rev-parse", "HEAD"); err != nil {
		return "", failf("no commit to start %s from", branch)
	}
	if fromOrigin && !a.fetch(main, branch) {
		return "", failf("could not fetch %s from origin", branch)
	}

	if at, ok := a.checkedOut(main, branch); ok {
		if base != "" {
			return "", failf("%s is already checked out at %s, so <base> cannot apply", branch, at)
		}
		if fromOrigin {
			a.forward(main, branch, at)
		}
		return at, nil
	}

	wtPath := a.worktreePath(main, branch)
	switch {
	case a.isDir(wtPath):
		// Not checked out anywhere, so whatever sits here is another branch.
		if err := a.reuse(wtPath, branch, false); err != nil {
			return "", err
		}
		return "", failf("%s is not a worktree of %s", wtPath, branch)
	case base != "":
		err = a.gitLoud(main, "worktree", "add", "-b", branch, wtPath, start)
	case a.hasRef(main, "refs/heads/"+branch):
		if fromOrigin {
			a.forward(main, branch, "")
		}
		err = a.gitLoud(main, "worktree", "add", wtPath, branch)
	default:
		if !fromOrigin && !a.fetch(main, branch) {
			a.warnf("could not fetch %s from origin; using what is known of it", branch)
		}
		if a.hasRef(main, "refs/remotes/origin/"+branch) {
			err = a.gitLoud(main, "worktree", "add", "--track", "-b", branch, wtPath, "origin/"+branch)
		} else {
			err = a.gitLoud(main, "worktree", "add", "-b", branch, wtPath, start)
		}
	}
	if err != nil {
		return "", errSilent
	}
	return wtPath, nil
}

func (a *app) cmdRepo(args []string) error {
	if len(args) == 0 {
		if tty := a.terminal(); tty != nil {
			return a.pickRepo(tty)
		}
	}
	if len(args) == 0 || args[0] == "" {
		return usageError("hw repo <spec|path>")
	}
	spec := args[0]
	// Checked before a clone is made that could not be opened.
	if err := a.requireHerdr(); err != nil {
		return err
	}
	dir := spec
	if _, err := os.Stat(filepath.Join(a.resolve(spec), ".git")); err != nil {
		if !a.env.Rpo.Installed() {
			return failf("rpo is not installed")
		}
		if dir, err = a.env.Rpo.Get(a.env.Dir, spec); err != nil {
			return err
		}
	}
	return a.open(dir)
}

func (a *app) cmdBranch(args []string) error {
	if len(args) == 0 {
		if tty := a.terminal(); tty != nil {
			return a.pickBranch(tty)
		}
	}
	if len(args) == 0 || args[0] == "" {
		return usageError("hw branch <name> [<base>]")
	}
	branch, base := args[0], ""
	if len(args) > 1 {
		base = args[1]
	}
	// Checked before a worktree is made that could not be opened.
	if err := a.requireHerdr(); err != nil {
		return err
	}
	main, err := a.mainCheckout(".")
	if err != nil {
		return err
	}
	wtPath, err := a.add(main, branch, base, false)
	if err != nil {
		return err
	}
	return a.open(wtPath)
}

// cmdPR leaves a GitHub pull request to `gh pr checkout`, which qualifies the
// local branch by owner when a fork's head is its default branch. On Azure
// DevOps the head is fetched from origin, so a pull request from a fork is not
// reached.
func (a *app) cmdPR(args []string) error {
	if len(args) == 0 {
		if tty := a.terminal(); tty != nil {
			return a.pickPR(tty)
		}
	}
	number := ""
	if len(args) > 0 {
		number = strings.TrimPrefix(args[0], "#")
	}
	if number == "" {
		return usageError("hw pr <number>")
	}
	if err := a.requireHerdr(); err != nil {
		return err
	}
	main, err := a.mainCheckout(".")
	if err != nil {
		return err
	}
	host, err := a.host()
	if err != nil {
		return err
	}
	var wtPath string
	switch host {
	case "github":
		if wtPath, err = a.checkoutGitHub(main, number); err != nil {
			return err
		}
	case "azure":
		if !a.env.Azure.Installed() {
			return failf("az is not installed")
		}
		branch, err := a.env.Azure.PRSource(a.env.Dir, number)
		if err != nil {
			return err
		}
		branch = strings.TrimPrefix(branch, "refs/heads/")
		if branch == "" {
			return failf("could not resolve the source branch of !%s", number)
		}
		if wtPath, err = a.add(main, branch, "", true); err != nil {
			return err
		}
	}
	return a.open(wtPath)
}

func (a *app) checkoutGitHub(main, number string) (string, error) {
	if !a.env.GitHub.Installed() {
		return "", failf("gh is not installed")
	}
	branch, err := a.env.GitHub.PRHead(a.env.Dir, number)
	if err != nil {
		return "", err
	}
	if branch == "" {
		return "", failf("could not resolve the head branch of #%s", number)
	}
	if at, ok := a.checkedOut(main, branch); ok {
		return at, nil
	}
	wtPath := a.worktreePath(main, branch)
	if a.isDir(wtPath) {
		return wtPath, a.reuse(wtPath, branch, true)
	}
	if err := a.env.GitHub.PRCheckout(a.env.Dir, number, wtPath); err != nil {
		if a.isDir(wtPath) {
			_ = a.gitLoud(main, "worktree", "remove", "--force", "--", wtPath)
		}
		_ = os.Remove(filepath.Dir(wtPath))
		return "", errSilent
	}
	return wtPath, nil
}
