package cli

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/halkn/hw/internal/worktree"
)

func (a *app) resolve(p string) string {
	if !filepath.IsAbs(p) {
		p = filepath.Join(a.env.Dir, p)
	}
	return worktree.Resolve(p)
}

func (a *app) isDir(p string) bool {
	fi, err := os.Stat(a.resolve(p))
	return err == nil && fi.IsDir()
}

func (a *app) repoHere() (*worktree.Repo, error) {
	return worktree.Open(a.env.Dir, a.env.Stderr)
}

// atPath is the worktree a target names as a path, of whichever repository.
func (a *app) atPath(target string) (*worktree.Repo, string, bool) {
	if !a.isDir(target) {
		return nil, "", false
	}
	p := a.resolve(target)
	repo, ok := worktree.At(p, a.env.Dir, a.env.Stderr)
	return repo, p, ok
}

func (a *app) switchTo(target, start string) error {
	if repo, p, ok := a.atPath(target); ok {
		if start != "" {
			return failf("%s is a worktree already, so <start-point> cannot apply", p)
		}
		return a.show(repo.Main, p)
	}
	repo, err := a.repoHere()
	if err != nil {
		return err
	}
	p, err := repo.Switch(target, start)
	if err != nil {
		return err
	}
	return a.show(repo.Main, p)
}

// show prints the path, the boundary between git's side and herdr's, and
// opens it when inside herdr.
func (a *app) show(main, p string) error {
	fmt.Fprintln(a.env.Stdout, p)
	if !a.insideHerdr() {
		return nil
	}
	if err := a.requireHerdr(); err != nil {
		return err
	}
	return a.open(main, p)
}

// herdr's `worktree open` focuses a workspace already open on the worktree.
func (a *app) open(main, p string) error {
	if p != main {
		return a.afterHerdrAction(a.env.Herdr.OpenWorktree(main, p))
	}
	ws, err := a.workspaces()
	if err != nil {
		return err
	}
	for _, w := range ws {
		if w.Path != "" && a.resolve(w.Path) == p {
			return a.afterHerdrAction(a.env.Herdr.FocusWorkspace(w.ID))
		}
	}
	return a.afterHerdrAction(a.env.Herdr.CreateWorkspace(p))
}

func (a *app) repo(spec string) error {
	dir := spec
	if _, err := os.Stat(filepath.Join(a.resolve(spec), ".git")); err != nil {
		if !a.env.Rpo.Installed() {
			return failf("rpo is not installed")
		}
		if dir, err = a.env.Rpo.Get(a.env.Dir, spec); err != nil {
			return err
		}
	}
	repo, err := worktree.Open(a.resolve(dir), a.env.Stderr)
	if err != nil {
		return err
	}
	return a.show(repo.Main, a.resolve(dir))
}

// Only a pull request from origin's own branches is taken, so that its head
// is tracked from origin like any other branch.
func (a *app) pr(number string) error {
	if number == "" {
		return a.usageError()
	}
	repo, err := a.repoHere()
	if err != nil {
		return err
	}
	host, err := a.host(repo.Main)
	if err != nil {
		return err
	}
	var branch string
	switch host {
	case "github":
		if !a.env.GitHub.Installed() {
			return failf("gh is not installed")
		}
		head, err := a.env.GitHub.PRHead(a.env.Dir, number)
		if err != nil {
			return err
		}
		if head.Fork {
			return failf("#%s comes from a fork, which hw does not take", number)
		}
		if branch = head.Branch; branch == "" {
			return failf("could not resolve the head branch of #%s", number)
		}
	case "azure":
		if !a.env.Azure.Installed() {
			return failf("az is not installed")
		}
		src, err := a.env.Azure.PRSource(a.env.Dir, number)
		if err != nil {
			return err
		}
		if branch = strings.TrimPrefix(src, "refs/heads/"); branch == "" {
			return failf("could not resolve the source branch of !%s", number)
		}
	}
	p, err := repo.Track(branch)
	if err != nil {
		return err
	}
	return a.show(repo.Main, p)
}

// origin's URL is read as configured, before any insteadOf rewrites it.
func (a *app) host(main string) (string, error) {
	out, err := exec.Command("git", "-C", main, "config", "--get", "remote.origin.url").Output()
	if err != nil {
		return "", failf("this repository has no origin")
	}
	url := strings.TrimSpace(string(out))
	has := func(s string) bool { return strings.Contains(url, s+":") || strings.Contains(url, s+"/") }
	switch {
	case has("github.com"):
		return "github", nil
	case has("dev.azure.com"), has(".visualstudio.com"):
		return "azure", nil
	}
	return "", failf("origin is neither GitHub nor Azure DevOps: %s", url)
}

func (a *app) list() error {
	repo, err := a.repoHere()
	if err != nil {
		return err
	}
	wts, err := repo.Worktrees()
	if err != nil {
		return err
	}
	for _, w := range wts {
		fmt.Fprintf(a.env.Stdout, "%s\t%s\n", w.Path, branchOrCommit(w))
	}
	return nil
}

func branchOrCommit(w worktree.Worktree) string {
	if w.Branch != "" {
		return w.Branch
	}
	return w.Head[:min(7, len(w.Head))]
}
