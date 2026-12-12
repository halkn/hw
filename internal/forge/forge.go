// Package forge asks gh and az about pull requests, and rpo about clones. Each
// runs in the directory it is given, which is how gh and az pick the
// repository. Their own stderr is passed through, and a failure carries their
// exit status as an *exec.ExitError.
package forge

import (
	"encoding/json"
	"fmt"
	"io"
	"os/exec"
	"strings"
)

type PR struct {
	Number int
	Title  string
	Author string
}

func installed(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func output(stderr io.Writer, dir, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...)
	cmd.Dir, cmd.Stderr = dir, stderr
	out, err := cmd.Output()
	return strings.TrimRight(string(out), "\n"), err
}

func decode(what, out string, v any) error {
	if err := json.Unmarshal([]byte(out), v); err != nil {
		return fmt.Errorf("%s: %w", what, err)
	}
	return nil
}

type GitHub struct{ Stderr io.Writer }

func (GitHub) Installed() bool { return installed("gh") }

// PRHead is the head branch's name, as `gh pr checkout` names the local
// branch it makes.
func (g GitHub) PRHead(dir, number string) (string, error) {
	return output(g.Stderr, dir, "gh", "pr", "view", number, "--json", "headRefName", "--jq", ".headRefName")
}

// PRCheckout is the only way that gets a fork's head right; gh adds the
// worktree at path and names its branch.
func (g GitHub) PRCheckout(dir, number, path string) error {
	cmd := exec.Command("gh", "pr", "checkout", number, "--worktree", path)
	cmd.Dir, cmd.Stdout, cmd.Stderr = dir, g.Stderr, g.Stderr
	return cmd.Run()
}

func (g GitHub) PRs(dir string) ([]PR, error) {
	out, err := output(g.Stderr, dir, "gh", "pr", "list", "--limit", "100", "--json", "number,title,author")
	if err != nil {
		return nil, err
	}
	var list []struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		Author struct {
			Login string `json:"login"`
		} `json:"author"`
	}
	if err := decode("gh pr list", out, &list); err != nil {
		return nil, err
	}
	prs := make([]PR, len(list))
	for i, p := range list {
		prs[i] = PR{Number: p.Number, Title: p.Title, Author: p.Author.Login}
	}
	return prs, nil
}

// Azure leaves the organization and project to az's detection from the git
// remote of dir.
type Azure struct{ Stderr io.Writer }

func (Azure) Installed() bool { return installed("az") }

// PRSource is the source branch as az returns it, refs/heads/<name>.
func (a Azure) PRSource(dir, number string) (string, error) {
	return output(a.Stderr, dir, "az", "repos", "pr", "show", "--id", number, "--query", "sourceRefName", "--output", "tsv")
}

func (a Azure) PRs(dir string) ([]PR, error) {
	out, err := output(a.Stderr, dir, "az", "repos", "pr", "list", "--status", "active", "--top", "100",
		"--query", "[].{number: pullRequestId, title: title, author: createdBy.displayName}", "--output", "json")
	if err != nil {
		return nil, err
	}
	var list []struct {
		Number int    `json:"number"`
		Title  string `json:"title"`
		Author string `json:"author"`
	}
	if err := decode("az repos pr list", out, &list); err != nil {
		return nil, err
	}
	prs := make([]PR, len(list))
	for i, p := range list {
		prs[i] = PR(p)
	}
	return prs, nil
}

type Rpo struct{ Stderr io.Writer }

func (Rpo) Installed() bool { return installed("rpo") }

// Get clones spec unless it is there already, and returns its directory.
func (r Rpo) Get(dir, spec string) (string, error) {
	return output(r.Stderr, dir, "rpo", "get", spec)
}

func (r Rpo) List(dir string) ([]string, error) {
	out, err := output(r.Stderr, dir, "rpo", "list", "--full-path")
	if err != nil || out == "" {
		return nil, err
	}
	return strings.Split(out, "\n"), nil
}
