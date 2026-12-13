// Package worktree keeps a repository's worktrees under <main checkout>/.wt
// with git alone, and hands back their paths.
package worktree

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

const dirName = ".wt"

type Worktree struct {
	Path string
	// Branch is empty for a detached HEAD.
	Branch string
	Head   string
}

// Repo is a repository seen from the caller's directory, where a start-point
// and HEAD are resolved.
type Repo struct {
	Main   string
	dir    string
	stderr io.Writer
	wts    []Worktree
}

// Open finds the repository dir is in.
func Open(dir string, stderr io.Writer) (*Repo, error) {
	r := &Repo{dir: Resolve(dir), stderr: stderr}
	wts, err := r.Worktrees()
	if err != nil {
		return nil, err
	}
	r.Main = wts[0].Path
	return r, nil
}

// At opens the repository of the worktree whose top is p, if p is one, as
// seen from dir.
func At(p, dir string, stderr io.Writer) (*Repo, bool) {
	p = Resolve(p)
	r, err := Open(p, stderr)
	if err != nil || !r.isWorktree(p) {
		return nil, false
	}
	r.dir = Resolve(dir)
	return r, true
}

// Base is the directory every worktree hw makes is under.
func (r *Repo) Base() string { return r.Main + "/" + dirName }

func (r *Repo) git(args ...string) *exec.Cmd {
	cmd := exec.Command("git", args...)
	cmd.Dir = r.dir
	return cmd
}

func (r *Repo) out(args ...string) (string, error) {
	cmd := r.git(args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, io.Discard
	err := cmd.Run()
	return strings.TrimSuffix(out.String(), "\n"), err
}

func (r *Repo) ok(args ...string) bool {
	_, err := r.out(args...)
	return err == nil
}

// loud passes git's output on to stderr, so that stdout carries only paths.
func (r *Repo) loud(args ...string) error {
	cmd := r.git(args...)
	cmd.Stdout, cmd.Stderr = r.stderr, r.stderr
	return cmd.Run()
}

func (r *Repo) inMain(args ...string) []string { return append([]string{"-C", r.Main}, args...) }

func (r *Repo) warnf(format string, a ...any) {
	fmt.Fprintf(r.stderr, "hw: "+format+"\n", a...)
}

func (r *Repo) hasRef(ref string) bool {
	return r.ok(r.inMain("show-ref", "--verify", "--quiet", ref)...)
}

// Worktrees lists the main checkout first, as `git worktree list` always does.
func (r *Repo) Worktrees() ([]Worktree, error) {
	if r.wts != nil {
		return r.wts, nil
	}
	args := []string{"worktree", "list", "--porcelain"}
	if r.Main != "" {
		args = r.inMain(args...)
	}
	out, err := r.out(args...)
	if err != nil || out == "" {
		return nil, errors.New("not inside a git repository")
	}
	var wts []Worktree
	for line := range strings.SplitSeq(out, "\n") {
		if p, ok := strings.CutPrefix(line, "worktree "); ok {
			wts = append(wts, Worktree{Path: Resolve(p)})
		} else if len(wts) == 0 {
			continue
		} else if b, ok := strings.CutPrefix(line, "branch refs/heads/"); ok {
			wts[len(wts)-1].Branch = b
		} else if h, ok := strings.CutPrefix(line, "HEAD "); ok {
			wts[len(wts)-1].Head = h
		}
	}
	r.wts = wts
	return wts, nil
}

func (r *Repo) find(match func(Worktree) bool) (Worktree, bool) {
	wts, _ := r.Worktrees()
	for _, w := range wts {
		if match(w) {
			return w, true
		}
	}
	return Worktree{}, false
}

func (r *Repo) isWorktree(p string) bool {
	_, ok := r.find(func(w Worktree) bool { return w.Path == p })
	return ok
}

func (r *Repo) checkedOut(branch string) (string, bool) {
	w, ok := r.find(func(w Worktree) bool { return w.Branch == branch })
	return w.Path, ok
}

// BranchAt is the branch the worktree at p holds, empty when detached.
func (r *Repo) BranchAt(p string) string {
	w, _ := r.find(func(w Worktree) bool { return w.Path == p })
	return w.Branch
}

// byName is a worktree named relative to Base.
func (r *Repo) byName(name string) (string, bool) {
	p := Resolve(r.Base() + "/" + name)
	return p, Within(p, r.Base()) && r.isWorktree(p)
}

// Switch returns the worktree of target, a branch or a name under Base,
// making it when there is none: from the local branch, else from origin's,
// else as a new branch from start (HEAD when empty). A start always makes a
// new branch.
func (r *Repo) Switch(target, start string) (string, error) {
	var startRev string
	if start != "" {
		rev, err := r.out("rev-parse", "-q", "--verify", start+"^{commit}")
		if err != nil {
			return "", fmt.Errorf("no such commit: %s", start)
		}
		startRev = rev
	}
	if at, ok := r.checkedOut(target); ok {
		if start != "" {
			return "", fmt.Errorf("%s is already checked out at %s, so <start-point> cannot apply", target, at)
		}
		return at, nil
	}
	hasLocal := start == "" && r.hasRef("refs/heads/"+target)
	if start == "" && !hasLocal {
		if p, ok := r.byName(target); ok {
			return p, nil
		}
	}
	if err := r.validBranch(target); err != nil {
		return "", err
	}
	path, err := r.prepare(target)
	if err != nil {
		return "", err
	}

	switch {
	case start != "":
		return r.add(path, "-b", target, path, startRev)
	case hasLocal:
		return r.add(path, path, target)
	}
	if !r.fetch(target) {
		r.warnf("could not fetch %s from origin; using what is known of it", target)
	}
	if r.hasRef("refs/remotes/origin/" + target) {
		return r.add(path, "--track", "-b", target, path, "origin/"+target)
	}
	head, err := r.out("rev-parse", "-q", "--verify", "HEAD^{commit}")
	if err != nil {
		return "", fmt.Errorf("no commit to start %s from", target)
	}
	return r.add(path, "-b", target, path, head)
}

// Track returns the worktree of a branch on origin, fetched first and brought
// up to origin when only a fast-forward away.
func (r *Repo) Track(branch string) (string, error) {
	if err := r.validBranch(branch); err != nil {
		return "", err
	}
	if !r.fetch(branch) {
		return "", fmt.Errorf("could not fetch %s from origin", branch)
	}
	if at, ok := r.checkedOut(branch); ok {
		r.fastForward(branch, at)
		return at, nil
	}
	path, err := r.prepare(branch)
	if err != nil {
		return "", err
	}
	if r.hasRef("refs/heads/" + branch) {
		r.fastForward(branch, "")
		return r.add(path, path, branch)
	}
	return r.add(path, "--track", "-b", branch, path, "origin/"+branch)
}

func (r *Repo) validBranch(name string) error {
	if !r.ok("check-ref-format", "--branch", name) {
		return fmt.Errorf("not a valid branch name: %s", name)
	}
	return nil
}

// add runs `git worktree add args` for the worktree at path, and clears what
// prepare made for it when git fails.
func (r *Repo) add(path string, args ...string) (string, error) {
	r.wts = nil
	if err := r.loud(r.inMain(append([]string{"worktree", "add"}, args...)...)...); err != nil {
		r.prune(filepath.Dir(path))
		return "", err
	}
	return path, nil
}

// prepare makes Base, hidden from the main checkout's git by its own
// .gitignore, and returns where branch's worktree goes.
func (r *Repo) prepare(branch string) (string, error) {
	path := r.Base() + "/" + branch
	if _, err := os.Lstat(path); err == nil {
		return "", fmt.Errorf("%s is in the way of the worktree of %s", path, branch)
	}
	if err := os.MkdirAll(r.Base(), 0o755); err != nil {
		return "", err
	}
	ignore := r.Base() + "/.gitignore"
	if _, err := os.Lstat(ignore); errors.Is(err, os.ErrNotExist) {
		if err := os.WriteFile(ignore, []byte("*\n"), 0o644); err != nil {
			return "", err
		}
	}
	return path, nil
}

// The + refspec takes the branch even when origin's history rewrote it.
func (r *Repo) fetch(branch string) bool {
	return r.ok(r.inMain("fetch", "-q", "origin", "+refs/heads/"+branch+":refs/remotes/origin/"+branch)...)
}

func (r *Repo) fastForward(branch, at string) {
	local, remote := "refs/heads/"+branch, "refs/remotes/origin/"+branch
	if !r.ok(r.inMain("merge-base", "--is-ancestor", local, remote)...) {
		if !r.ok(r.inMain("merge-base", "--is-ancestor", remote, local)...) {
			r.warnf("%s has diverged from origin; left at its own tip", branch)
		}
		return
	}
	if at != "" {
		if r.loud("-C", at, "merge", "--ff-only", "-q", remote) != nil {
			r.warnf("could not bring %s up to origin/%s; left at its own tip", at, branch)
		}
		return
	}
	_ = r.loud(r.inMain("branch", "-f", "-q", "--", branch, remote)...)
}

// Find returns the worktree of target: a path to one, the branch one holds,
// or a name under Base.
func (r *Repo) Find(target string) (string, error) {
	p := target
	if !filepath.IsAbs(p) {
		p = filepath.Join(r.dir, p)
	}
	if p = Resolve(p); r.isWorktree(p) {
		return p, nil
	}
	if at, ok := r.checkedOut(target); ok {
		return at, nil
	}
	if p, ok := r.byName(target); ok {
		return p, nil
	}
	return "", fmt.Errorf("no worktree of %s", target)
}

// Removable refuses what hw did not make, and the worktree the caller stands
// in, which git would remove without a word.
func (r *Repo) Removable(p string) error {
	if !Within(p, r.Base()) || p == r.Base() || !r.isWorktree(p) {
		return fmt.Errorf("not a worktree under %s: %s", r.Base(), p)
	}
	if Within(r.dir, p) {
		return fmt.Errorf("cannot remove the worktree you are standing in: %s", p)
	}
	return nil
}

// Remove leaves it to git to refuse a worktree with changes, unless forced.
func (r *Repo) Remove(p string, force bool) error {
	r.wts = nil
	args := []string{"worktree", "remove"}
	if force {
		args = append(args, "--force")
	}
	if err := r.loud(r.inMain(append(args, "--", p)...)...); err != nil {
		return err
	}
	r.prune(filepath.Dir(p))
	return nil
}

// prune removes the directories a worktree of a branch with / left empty.
func (r *Repo) prune(dir string) {
	for Within(dir, r.Base()) && dir != r.Base() && os.Remove(dir) == nil {
		dir = filepath.Dir(dir)
	}
}

// DeleteBranch leaves it to git whether the branch is merged, unless forced,
// and keeps origin's default branch either way.
func (r *Repo) DeleteBranch(branch string, force bool) error {
	if branch == "" {
		return nil
	}
	def, known := r.defaultBranch()
	if !known {
		r.warnf("kept the branch %s; origin/HEAD is not set (git remote set-head origin --auto)", branch)
		return nil
	}
	if branch == def {
		return nil
	}
	if force {
		return r.loud(r.inMain("branch", "-D", "-q", "--", branch)...)
	}
	if !r.ok(r.inMain("branch", "-d", "-q", "--", branch)...) {
		r.warnf("kept the branch %s, which git does not take as merged; -D deletes it", branch)
	}
	return nil
}

func (r *Repo) defaultBranch() (string, bool) {
	def, err := r.out(r.inMain("symbolic-ref", "--short", "-q", "refs/remotes/origin/HEAD")...)
	return strings.TrimPrefix(def, "origin/"), err == nil
}

// Resolve makes p absolute with its symlinks resolved, as far as it exists,
// since git, herdr and the caller spell the same directory differently.
func Resolve(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	return resolveAbs(filepath.Clean(p))
}

func resolveAbs(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	parent := filepath.Dir(p)
	if parent == p {
		return p
	}
	return filepath.Join(resolveAbs(parent), filepath.Base(p))
}

// Within reports whether p is dir or under it.
func Within(p, dir string) bool {
	return p == dir || strings.HasPrefix(p, dir+"/")
}
