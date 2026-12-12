package cli

import (
	"bytes"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/halkn/hw/internal/forge"
	"github.com/halkn/hw/internal/herdr"
)

// fakeHerdr answers from its fields and logs every action as the herdr
// command line it stands for. fail names the calls that fail:
// workspace-list, panes-<ws>, close-<ws>, focus-<ws>. busy maps a pane to what
// it runs, "-" for a process herdr cannot name. RemoveWorktree removes with
// git, as herdr does.
type fakeHerdr struct {
	missing bool
	ws      []herdr.Workspace
	panes   map[string][]herdr.Pane
	busy    map[string]string
	fail    map[string]bool
	log     []string
}

func (h *fakeHerdr) record(args ...string) { h.log = append(h.log, strings.Join(args, " ")) }

func (h *fakeHerdr) Installed() bool { return !h.missing }

func (h *fakeHerdr) Workspaces() ([]herdr.Workspace, error) {
	if h.missing {
		return nil, herdr.ErrNotInstalled
	}
	if h.fail["workspace-list"] {
		return nil, errors.New("server not running")
	}
	return slices.Clone(h.ws), nil
}

func (h *fakeHerdr) Panes(ws string) ([]herdr.Pane, error) {
	if h.fail["panes-"+ws] {
		return nil, errors.New("no panes")
	}
	return h.panes[ws], nil
}

func (h *fakeHerdr) Foreground(pane string) (herdr.Foreground, error) {
	what, ok := h.busy[pane]
	if !ok {
		return herdr.Foreground{}, nil
	}
	if what == "-" {
		what = "process group 2"
	}
	return herdr.Foreground{Busy: true, What: what}, nil
}

func (h *fakeHerdr) OpenWorktree(main, path string) error {
	h.record("worktree", "open", "--cwd", main, "--path", path, "--focus")
	return nil
}

func (h *fakeHerdr) CreateWorkspace(dir string) error {
	h.record("workspace", "create", "--cwd", dir, "--focus")
	return nil
}

func (h *fakeHerdr) FocusWorkspace(id string) error {
	h.record("workspace", "focus", id)
	if h.fail["focus-"+id] {
		return errors.New("no such workspace")
	}
	return nil
}

func (h *fakeHerdr) RemoveWorktree(ws string, force bool) error {
	args := []string{"worktree", "remove", "--workspace", ws}
	if force {
		args = append(args, "--force")
	}
	h.record(args...)
	for _, w := range h.ws {
		if w.ID != ws {
			continue
		}
		gitArgs := []string{"-C", w.Path, "worktree", "remove"}
		if force {
			gitArgs = append(gitArgs, "--force")
		}
		if exec.Command("git", append(gitArgs, "--", w.Path)...).Run() != nil {
			return errors.New("contains modified or untracked files")
		}
	}
	return nil
}

func (h *fakeHerdr) CloseWorkspace(id string) error {
	h.record("workspace", "close", id)
	if h.fail["close-"+id] {
		return errors.New("close the group")
	}
	return nil
}

func (h *fakeHerdr) logged(line string) bool { return slices.Contains(h.log, line) }

func (h *fakeHerdr) loggedPrefix(prefix string) bool {
	return slices.ContainsFunc(h.log, func(l string) bool { return strings.HasPrefix(l, prefix) })
}

// fakeGitHub checks a pull request out the way gh does: a worktree on a new
// branch named after its head, or after local when set (a fork's head).
type fakeGitHub struct {
	missing bool
	head    string
	local   string
	prs     []forge.PR
	log     []string
}

func (g *fakeGitHub) Installed() bool { return !g.missing }

func (g *fakeGitHub) PRHead(_, number string) (string, error) {
	g.log = append(g.log, "pr view "+number)
	return g.head, nil
}

func (g *fakeGitHub) PRCheckout(dir, number, path string) error {
	g.log = append(g.log, "pr checkout "+number+" --worktree "+path)
	branch := g.local
	if branch == "" {
		branch = g.head
	}
	return exec.Command("git", "-C", dir, "worktree", "add", "-q", "-b", branch, "--", path).Run()
}

func (g *fakeGitHub) PRs(string) ([]forge.PR, error) { return g.prs, nil }

type fakeAzure struct {
	missing bool
	source  string
	prs     []forge.PR
	log     []string
}

func (z *fakeAzure) Installed() bool { return !z.missing }

func (z *fakeAzure) PRSource(_, number string) (string, error) {
	z.log = append(z.log, "pr show --id "+number)
	return z.source, nil
}

func (z *fakeAzure) PRs(string) ([]forge.PR, error) { return z.prs, nil }

type fakeRpo struct {
	clones map[string]string
}

func (r *fakeRpo) Installed() bool { return true }

func (r *fakeRpo) Get(_, spec string) (string, error) {
	if dir, ok := r.clones[spec]; ok {
		return dir, nil
	}
	return "", errors.New("rpo get: no such repository")
}

func (r *fakeRpo) List(string) ([]string, error) { return nil, nil }

// fixture is a clone of owner/proj whose origin is a bare repository on disk,
// reached through the GitHub URL hw reads the host from.
type fixture struct {
	t       *testing.T
	scratch string
	home    string
	origin  string
	main    string
	root    string
	wt      string
	env     map[string]string
	herdr   *fakeHerdr
	gh      *fakeGitHub
	az      *fakeAzure
	rpo     *fakeRpo
}

type result struct {
	stdout, stderr string
	code           int
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	scratch := resolveAbs(t.TempDir())
	f := &fixture{
		t:       t,
		scratch: scratch,
		home:    scratch + "/home",
		origin:  scratch + "/origin.git",
		main:    scratch + "/repos/github.com/owner/proj",
		root:    scratch + "/wt",
		wt:      scratch + "/wt/owner/proj",
		herdr:   &fakeHerdr{panes: map[string][]herdr.Pane{}, busy: map[string]string{}, fail: map[string]bool{}},
		gh:      &fakeGitHub{},
		az:      &fakeAzure{},
		rpo:     &fakeRpo{},
	}
	f.env = map[string]string{"WT_ROOT": f.root}
	if err := os.MkdirAll(f.home, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", f.home)
	t.Setenv("XDG_CONFIG_HOME", f.home+"/.config")
	t.Setenv("GIT_CONFIG_GLOBAL", f.home+"/.gitconfig")
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	f.git(scratch, "config", "--global", "user.name", "hw-test")
	f.git(scratch, "config", "--global", "user.email", "hw-test@example.invalid")
	f.git(scratch, "config", "--global", "init.defaultBranch", "main")

	f.git(scratch, "init", "-q", "--bare", f.origin)
	f.git(scratch, "init", "-q", f.main)
	f.git(f.main, "commit", "-q", "--allow-empty", "-m", "init")
	f.git(f.main, "remote", "add", "origin", f.origin)
	f.git(f.main, "push", "-q", "-u", "origin", "main")
	f.git(f.main, "remote", "set-head", "origin", "main")
	f.setOrigin("https://github.com/owner/proj.git")
	return f
}

// setOrigin points origin at url, which git rewrites to the bare repository.
func (f *fixture) setOrigin(url string) {
	f.git(f.main, "config", "url."+f.origin+".insteadOf", url)
	f.git(f.main, "remote", "set-url", "origin", url)
}

func (f *fixture) git(dir string, args ...string) string {
	f.t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		f.t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}

func (f *fixture) gitTry(dir string, args ...string) (string, bool) {
	out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
	return strings.TrimSpace(string(out)), err == nil
}

// remoteOnly makes a branch that exists only on origin, as a teammate's would.
func (f *fixture) remoteOnly(branch string) {
	f.git(f.main, "branch", branch)
	f.git(f.main, "push", "-q", "origin", branch)
	f.git(f.main, "branch", "-D", "-q", branch)
	f.git(f.main, "update-ref", "-d", "refs/remotes/origin/"+branch)
}

func (f *fixture) hasBranch(branch string) bool {
	_, ok := f.gitTry(f.main, "show-ref", "-q", "--verify", "refs/heads/"+branch)
	return ok
}

func (f *fixture) envFor(dir string, stdout, stderr io.Writer) Env {
	return Env{
		Stdout: stdout,
		Stderr: stderr,
		Getenv: func(k string) string { return f.env[k] },
		Home:   f.home,
		Dir:    dir,
		Herdr:  f.herdr,
		GitHub: f.gh,
		Azure:  f.az,
		Rpo:    f.rpo,
		Terminal: func() (*os.File, error) {
			return nil, nil
		},
	}
}

func (f *fixture) app(dir string, stderr io.Writer) *app {
	return &app{ctx: f.t.Context(), env: f.envFor(dir, io.Discard, stderr), panes: map[string][]herdr.Pane{}}
}

func (f *fixture) runIn(dir string, args ...string) result {
	f.t.Helper()
	var stdout, stderr bytes.Buffer
	code := Run(f.t.Context(), args, f.envFor(dir, &stdout, &stderr))
	return result{stdout: stdout.String(), stderr: stderr.String(), code: code}
}

// fakeTTY answers each question with the next key of in.
type fakeTTY struct {
	in  *strings.Reader
	out bytes.Buffer
}

func (t *fakeTTY) Read(p []byte) (int, error)  { return t.in.Read(p) }
func (t *fakeTTY) Write(p []byte) (int, error) { return t.out.Write(p) }

// run runs hw in the main checkout.
func (f *fixture) run(args ...string) result {
	f.t.Helper()
	return f.runIn(f.main, args...)
}

func (f *fixture) mustRun(args ...string) result {
	f.t.Helper()
	r := f.run(args...)
	if r.code != 0 {
		f.t.Fatalf("hw %s: exit %d\n%s", strings.Join(args, " "), r.code, r.stderr)
	}
	return r
}

func (f *fixture) workspace(w herdr.Workspace) { f.herdr.ws = append(f.herdr.ws, w) }

func (f *fixture) panes(ws string, panes ...herdr.Pane) { f.herdr.panes[ws] = panes }

func (f *fixture) write(path, content string) {
	f.t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		f.t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		f.t.Fatal(err)
	}
}

func isDir(p string) bool {
	fi, err := os.Stat(p)
	return err == nil && fi.IsDir()
}
