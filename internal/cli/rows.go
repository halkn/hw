package cli

import (
	"fmt"
	"os/exec"
	"strconv"
	"strings"

	"github.com/halkn/hw/internal/forge"
)

type row struct {
	display string
	arg     string
}

// lstrip rather than short, which turns into heads/<name> when a tag shares
// the name.
func (a *app) branchRows() ([]row, error) {
	repo, err := a.repoHere()
	if err != nil {
		return nil, err
	}
	wts, err := repo.Worktrees()
	if err != nil {
		return nil, err
	}
	held := map[string]bool{}
	for _, w := range wts {
		if w.Branch != "" {
			held[w.Branch] = true
		}
	}
	refs := func(lstrip, prefix string) []string {
		out, _ := a.gitOut(repo.Main, "for-each-ref", "--sort=-committerdate", "--format=%(refname:lstrip="+lstrip+")", prefix)
		if out == "" {
			return nil
		}
		return strings.Split(out, "\n")
	}
	kind := func(k, b string) row { return row{display: fmt.Sprintf("%-8s %s", k, b), arg: b} }
	var worktrees, locals, origins []row
	seen := map[string]bool{}
	for _, b := range refs("2", "refs/heads") {
		seen[b] = true
		if held[b] {
			worktrees = append(worktrees, kind("worktree", b))
		} else {
			locals = append(locals, kind("local", b))
		}
	}
	for _, b := range refs("3", "refs/remotes/origin") {
		if b != "HEAD" && !seen[b] {
			origins = append(origins, kind("origin", b))
		}
	}
	return append(append(worktrees, locals...), origins...), nil
}

func (a *app) prRows() ([]row, error) {
	repo, err := a.repoHere()
	if err != nil {
		return nil, err
	}
	host, err := a.host(repo.Main)
	if err != nil {
		return nil, err
	}
	// GitHub numbers a pull request #n, Azure DevOps !n.
	var installed bool
	var list func(string) ([]forge.PR, error)
	var tool, mark string
	switch host {
	case "github":
		installed, list, tool, mark = a.env.GitHub.Installed(), a.env.GitHub.PRs, "gh", "#"
	case "azure":
		installed, list, tool, mark = a.env.Azure.Installed(), a.env.Azure.PRs, "az", "!"
	}
	if !installed {
		return nil, failf("%s is not installed", tool)
	}
	prs, err := list(a.env.Dir)
	if err != nil {
		return nil, err
	}
	rows := make([]row, len(prs))
	for i, p := range prs {
		n := strconv.Itoa(p.Number)
		rows[i] = row{display: fmt.Sprintf("%s%s  %s  (%s)", mark, n, p.Title, p.Author), arg: n}
	}
	return rows, nil
}

// removalRows are the worktrees under .wt but the one the caller stands in,
// each with the numbers of the workspaces open on it.
func (a *app) removalRows() ([]row, error) {
	repo, err := a.repoHere()
	if err != nil {
		return nil, err
	}
	wts, err := repo.Worktrees()
	if err != nil {
		return nil, err
	}
	ws, _ := a.workspaces()
	here := a.resolve(a.env.Dir)
	var rows []row
	for _, w := range wts {
		if !strings.HasPrefix(w.Path, repo.Base()+"/") || within(here, w.Path) {
			continue
		}
		shown := strings.TrimPrefix(w.Path, repo.Base()+"/")
		if w.Branch != "" && w.Branch != shown {
			shown += " (" + w.Branch + ")"
		}
		for _, s := range ws {
			if s.Path != "" && a.resolve(s.Path) == w.Path {
				shown += fmt.Sprintf("  [%d]", s.Number)
			}
		}
		rows = append(rows, row{display: shown, arg: w.Path})
	}
	return rows, nil
}

func (a *app) focusedCheckout() (string, error) {
	ws, err := a.workspaces()
	if err != nil {
		return "", err
	}
	for _, w := range ws {
		if !a.isFocused(w) {
			continue
		}
		if w.Path != "" {
			return w.Path, nil
		}
		break
	}
	if cwd := a.env.Getenv("HERDR_ACTIVE_PANE_CWD"); cwd != "" {
		return cwd, nil
	}
	return "", failf("the focused workspace has no checkout")
}

// gitOut reads git for the rows and previews, which only show what git says.
func (a *app) gitOut(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Dir = a.env.Dir
	out, err := cmd.Output()
	return strings.TrimSuffix(string(out), "\n"), err
}
