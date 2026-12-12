package cli

import (
	"bytes"
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/halkn/hw/internal/forge"
	"github.com/halkn/hw/internal/herdr"
)

func TestRoot(t *testing.T) {
	for _, tc := range []struct {
		name string
		env  map[string]string
		want string
	}{
		{"set", map[string]string{"WT_ROOT": "/w/wt"}, "/w/wt"},
		{"trailing slash", map[string]string{"WT_ROOT": "/w/wt/"}, "/w/wt"},
		{"tilde", map[string]string{"WT_ROOT": "~/wt"}, "/home/u/wt"},
		{"XDG_DATA_HOME", map[string]string{"XDG_DATA_HOME": "/data"}, "/data/worktrees"},
		// herdr's own `[worktrees] directory` as dotfiles sets it.
		{"unset", nil, "/home/u/.local/share/worktrees"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var out bytes.Buffer
			code := Run(t.Context(), []string{"root"}, Env{
				Stdout: &out, Stderr: &out, Home: "/home/u",
				Getenv: func(k string) string { return tc.env[k] },
			})
			if code != 0 || out.String() != tc.want+"\n" {
				t.Errorf("root = %q (exit %d), want %q", out.String(), code, tc.want)
			}
		})
	}
}

func TestBranchCreatesAndOpensWorktrees(t *testing.T) {
	f := newFixture(t)
	f.git(f.main, "branch", "local-only")
	f.remoteOnly("remote-only")

	f.mustRun("branch", "feature/a")
	if got, _ := f.gitTry(f.wt+"/feature-a", "branch", "--show-current"); got != "feature/a" {
		t.Errorf("fresh branch: %q", got)
	}
	if !f.herdr.logged("worktree open --cwd " + f.main + " --path " + f.wt + "/feature-a --focus") {
		t.Errorf("not opened with herdr worktree open: %q", f.herdr.log)
	}

	f.mustRun("branch", "local-only")
	if got, _ := f.gitTry(f.wt+"/local-only", "branch", "--show-current"); got != "local-only" {
		t.Errorf("local branch: %q", got)
	}

	f.mustRun("branch", "remote-only")
	if got, _ := f.gitTry(f.wt+"/remote-only", "rev-parse", "--abbrev-ref", "@{upstream}"); got != "origin/remote-only" {
		t.Errorf("remote-only branch tracks %q", got)
	}
}

func TestBranchBase(t *testing.T) {
	f := newFixture(t)
	f.mustRun("branch", "based", "main")
	if got, _ := f.gitTry(f.wt+"/based", "rev-parse", "HEAD"); got != f.git(f.main, "rev-parse", "main") {
		t.Errorf("based on main: %s", got)
	}
	if f.run("branch", "main", "main").code == 0 {
		t.Error("a base on a branch already there should fail")
	}
	if f.run("branch", "nowhere", "no-such-ref").code == 0 {
		t.Error("an unknown base should fail")
	}

	// A fresh branch and a base are both read in the checkout the caller
	// stands in.
	f.git(f.wt+"/based", "commit", "-q", "--allow-empty", "-m", "ahead")
	ahead := f.git(f.wt+"/based", "rev-parse", "HEAD")
	if r := f.runIn(f.wt+"/based", "branch", "from-here"); r.code != 0 {
		t.Fatal(r.stderr)
	}
	if r := f.runIn(f.wt+"/based", "branch", "spike", "HEAD"); r.code != 0 {
		t.Fatal(r.stderr)
	}
	for _, b := range []string{"from-here", "spike"} {
		if got, _ := f.gitTry(f.wt+"/"+b, "rev-parse", "HEAD"); got != ahead {
			t.Errorf("%s starts at %s, want %s", b, got, ahead)
		}
	}
}

func TestBranchReopens(t *testing.T) {
	f := newFixture(t)
	f.mustRun("branch", "feature/a")
	f.herdr.log = nil
	f.mustRun("branch", "feature/a")
	if !f.herdr.logged("worktree open --cwd " + f.main + " --path " + f.wt + "/feature-a --focus") {
		t.Errorf("existing worktree not opened again: %q", f.herdr.log)
	}
	if r := f.run("branch", "feature-a"); r.code == 0 || !strings.Contains(r.stderr, "holds feature/a, not feature-a") {
		t.Errorf("a directory holding another branch: exit %d, %q", r.code, r.stderr)
	}
	if r := f.run("branch"); r.code == 0 || !strings.Contains(r.stderr, "usage: hw branch") {
		t.Errorf("no name: exit %d, %q", r.code, r.stderr)
	}
}

func TestBranchCheckedOutInMainOpensTheClone(t *testing.T) {
	f := newFixture(t)
	f.mustRun("branch", "main")
	if !f.herdr.logged("workspace create --cwd " + f.main + " --focus") {
		t.Errorf("clone not opened: %q", f.herdr.log)
	}
	if isDir(f.wt + "/main") {
		t.Error("a worktree was added for the main checkout's branch")
	}

	// Already open, the clone's workspace is focused.
	f.workspace(herdr.Workspace{ID: "w1", Number: 1, Label: "proj", Path: f.main})
	f.herdr.log = nil
	f.mustRun("branch", "main")
	if !slices.Equal(f.herdr.log, []string{"workspace focus w1"}) {
		t.Errorf("open clone: %q", f.herdr.log)
	}
}

func TestBranchNeedsHerdr(t *testing.T) {
	f := newFixture(t)
	f.herdr.missing = true
	r := f.run("branch", "x")
	if r.code == 0 || r.stderr != "hw: herdr is not installed\n" {
		t.Errorf("exit %d, %q", r.code, r.stderr)
	}
	if isDir(f.wt + "/x") {
		t.Error("a worktree was made that could not be opened")
	}
}

func TestRepo(t *testing.T) {
	f := newFixture(t)
	f.mustRun("branch", "feature/a")
	f.herdr.log = nil
	f.mustRun("repo", f.wt+"/feature-a")
	if !f.herdr.logged("worktree open --cwd " + f.main + " --path " + f.wt + "/feature-a --focus") {
		t.Errorf("worktree path not opened as a worktree: %q", f.herdr.log)
	}

	f.herdr.log = nil
	f.rpo.clones = map[string]string{"owner/proj": f.main}
	f.mustRun("repo", "owner/proj")
	if !f.herdr.logged("workspace create --cwd " + f.main + " --focus") {
		t.Errorf("spec not opened: %q", f.herdr.log)
	}

	// A clone already open is focused, and a refusal says why.
	f.workspace(herdr.Workspace{ID: "w1", Number: 1, Path: f.main})
	f.herdr.fail["focus-w1"] = true
	if r := f.run("repo", f.main); r.code == 0 || r.stderr != "hw: no such workspace\n" {
		t.Errorf("focus refused: exit %d, %q", r.code, r.stderr)
	}
}

func TestPRGitHub(t *testing.T) {
	f := newFixture(t)
	f.gh.head = "pr-head"
	f.mustRun("pr", "#7")
	if got, _ := f.gitTry(f.wt+"/pr-head", "branch", "--show-current"); got != "pr-head" {
		t.Errorf("branch %q", got)
	}
	if !slices.Contains(f.gh.log, "pr checkout 7 --worktree "+f.wt+"/pr-head") {
		t.Errorf("gh: %q", f.gh.log)
	}
	if !f.herdr.logged("worktree open --cwd " + f.main + " --path " + f.wt + "/pr-head --focus") {
		t.Errorf("herdr: %q", f.herdr.log)
	}

	// A fork's head, qualified by owner, is reopened in the same directory.
	f.gh.head, f.gh.local = "topic", "someone/topic"
	f.mustRun("pr", "8")
	f.herdr.log = nil
	f.mustRun("pr", "8")
	if !f.herdr.logged("worktree open --cwd " + f.main + " --path " + f.wt + "/topic --focus") {
		t.Errorf("fork head not reopened: %q", f.herdr.log)
	}

	f.gh.head = ""
	if r := f.run("pr", "9"); r.code == 0 || !strings.Contains(r.stderr, "could not resolve the head branch of #9") {
		t.Errorf("unresolved head: exit %d, %q", r.code, r.stderr)
	}
}

func TestPRAzure(t *testing.T) {
	f := newFixture(t)
	f.remoteOnly("az-topic")
	for _, url := range []string{
		"https://dev.azure.com/org/proj/_git/proj",
		"git@ssh.dev.azure.com:v3/org/proj/proj",
		"https://org.visualstudio.com/proj/_git/proj",
	} {
		f.setOrigin(url)
		f.az.log, f.gh.log = nil, nil
		f.az.source = "refs/heads/az-topic"
		f.mustRun("pr", "12")
		if !slices.Equal(f.az.log, []string{"pr show --id 12"}) || len(f.gh.log) > 0 {
			t.Errorf("%s: az %q, gh %q", url, f.az.log, f.gh.log)
		}
	}
	if got, _ := f.gitTry(f.wt+"/az-topic", "rev-parse", "--abbrev-ref", "@{upstream}"); got != "origin/az-topic" {
		t.Errorf("tracks %q", got)
	}

	// Reopened after its author pushed again, the worktree is brought up to
	// origin.
	f.git(f.wt+"/az-topic", "commit", "-q", "--allow-empty", "-m", "pushed later")
	f.git(f.wt+"/az-topic", "push", "-q", "origin", "az-topic")
	f.git(f.wt+"/az-topic", "reset", "-q", "--hard", "HEAD~1")
	f.mustRun("pr", "12")
	if got, want := f.git(f.wt+"/az-topic", "rev-parse", "HEAD"), f.git(f.main, "rev-parse", "refs/remotes/origin/az-topic"); got != want {
		t.Errorf("reopened at %s, want %s", got, want)
	}

	f.az.source = "refs/heads/nowhere"
	if r := f.run("pr", "13"); r.code == 0 || !strings.Contains(r.stderr, "could not fetch nowhere from origin") {
		t.Errorf("branch not on origin: exit %d, %q", r.code, r.stderr)
	}
	if isDir(f.wt + "/nowhere") {
		t.Error("branch not on origin left a worktree")
	}
}

func TestPRToolMissing(t *testing.T) {
	f := newFixture(t)
	f.gh.missing, f.az.missing = true, true
	if r := f.run("pr", "1"); !strings.Contains(r.stderr, "hw: gh is not installed") {
		t.Errorf("without gh: %q", r.stderr)
	}
	f.setOrigin("https://dev.azure.com/org/proj/_git/proj")
	if r := f.run("pr", "1"); !strings.Contains(r.stderr, "hw: az is not installed") {
		t.Errorf("without az: %q", r.stderr)
	}
	f.setOrigin("https://example.com/proj.git")
	if r := f.run("pr", "1"); !strings.Contains(r.stderr, "origin is neither GitHub nor Azure DevOps") {
		t.Errorf("other host: %q", r.stderr)
	}
}

func TestPRs(t *testing.T) {
	f := newFixture(t)
	f.gh.prs = []forge.PR{{Number: 3, Title: "fix it", Author: "someone"}}
	f.az.prs = []forge.PR{{Number: 12, Title: "add a thing", Author: "Some One"}}
	if got := f.mustRun("prs").stdout; got != "#3  fix it  (someone)\t3\n" {
		t.Errorf("github: %q", got)
	}
	f.setOrigin("https://dev.azure.com/org/proj/_git/proj")
	if got := f.mustRun("prs").stdout; got != "!12  add a thing  (Some One)\t12\n" {
		t.Errorf("azure: %q", got)
	}
}

func TestBranches(t *testing.T) {
	f := newFixture(t)
	f.mustRun("branch", "feature/a")
	f.git(f.main, "branch", "spare")
	// A tag of the same name must not turn the row into heads/spare.
	f.git(f.main, "tag", "spare")
	f.remoteOnly("solo")
	f.git(f.main, "fetch", "-q", "origin")
	lines := strings.Split(strings.TrimSuffix(f.mustRun("branches").stdout, "\n"), "\n")
	if !strings.HasPrefix(lines[0], "worktree ") {
		t.Errorf("worktrees first: %q", lines)
	}
	for _, want := range []string{"worktree feature/a\tfeature/a", "local    spare\tspare", "origin   solo\tsolo"} {
		if !slices.Contains(lines, want) {
			t.Errorf("missing %q in %q", want, lines)
		}
	}
	if slices.ContainsFunc(lines, func(l string) bool { return strings.HasSuffix(l, "\tHEAD") }) {
		t.Errorf("origin/HEAD listed: %q", lines)
	}
}

func TestList(t *testing.T) {
	f := newFixture(t)
	f.mustRun("branch", "based")
	f.mustRun("branch", "other")
	want := "owner/proj based\t" + f.wt + "/based\nowner/proj other\t" + f.wt + "/other\n"
	if got := f.mustRun("list").stdout; got != want {
		t.Errorf("list = %q", got)
	}
	if got := f.runIn(f.scratch, "list").stdout; got != want {
		t.Errorf("outside a repository = %q", got)
	}
	f.env["WT_ROOT"] = f.scratch + "/nowhere"
	if got := f.mustRun("list").stdout; got != "" {
		t.Errorf("empty root = %q", got)
	}
	// A root with a space in it is one path, not two words.
	spaced := f.scratch + "/wt root"
	f.git(f.scratch, "init", "-q", spaced+"/o/r/b")
	f.env["WT_ROOT"] = spaced
	if got := f.mustRun("list").stdout; got != "o/r main\t"+spaced+"/o/r/b\n" {
		t.Errorf("spaced root = %q", got)
	}
}

func TestSpaces(t *testing.T) {
	f := newFixture(t)
	f.mustRun("branch", "feature/a")
	f.mustRun("branch", "based")
	f.workspace(herdr.Workspace{ID: "w1", Number: 1, Label: "proj", Path: f.main, Focused: true})
	f.workspace(herdr.Workspace{ID: "w2", Number: 2, Label: "feature-a", Path: f.wt + "/feature-a"})
	f.workspace(herdr.Workspace{ID: "w3", Number: 3, Label: "dup"})
	f.workspace(herdr.Workspace{ID: "w4", Number: 4, Label: "again", Path: f.wt + "/feature-a"})
	f.workspace(herdr.Workspace{ID: "w5", Number: 5, Label: "~", Path: f.home + "/else"})
	f.workspace(herdr.Workspace{ID: "w6", Number: 6, Label: "next", Path: f.home + "2/proj"})

	// The open workspaces first, each worktree once, then every worktree
	// under the root with none.
	want := strings.Join([]string{
		"[2] owner/proj feature/a\trm\t" + f.wt + "/feature-a\t" + f.wt + "/feature-a",
		"[3] dup\tclose\tw3\t",
		"[5] ~/else\tclose\tw5\t" + f.home + "/else",
		"[6] " + f.home + "2/proj\tclose\tw6\t" + f.home + "2/proj",
		"[-] owner/proj based\trm\t" + f.wt + "/based\t" + f.wt + "/based",
	}, "\n") + "\n"
	if got := f.mustRun("spaces").stdout; got != want {
		t.Errorf("spaces =\n%s\nwant\n%s", got, want)
	}

	// The focused workspace's worktree is neither a row of its own nor idle.
	f.env["HERDR_ACTIVE_WORKSPACE_ID"] = "w2"
	if got := f.mustRun("spaces").stdout; strings.Contains(got, "\t"+f.wt+"/feature-a\t") {
		t.Errorf("focused worktree listed:\n%s", got)
	}
}

func TestFocused(t *testing.T) {
	f := newFixture(t)
	f.workspace(herdr.Workspace{ID: "w1", Number: 1, Path: f.main, Focused: true})
	f.workspace(herdr.Workspace{ID: "w2", Number: 2, Path: f.wt + "/feature-a"})
	f.workspace(herdr.Workspace{ID: "w3", Number: 3, Label: "loose"})
	if got := f.mustRun("focused").stdout; got != f.main+"\n" {
		t.Errorf("focused = %q", got)
	}
	f.env["HERDR_ACTIVE_WORKSPACE_ID"] = "w2"
	if got := f.mustRun("focused").stdout; got != f.wt+"/feature-a\n" {
		t.Errorf("by id = %q", got)
	}
	f.env["HERDR_ACTIVE_WORKSPACE_ID"] = "w3"
	if r := f.run("focused"); r.code == 0 {
		t.Error("no checkout and no cwd should fail")
	}
	f.env["HERDR_ACTIVE_PANE_CWD"] = "/x"
	if got := f.mustRun("focused").stdout; got != "/x\n" {
		t.Errorf("off a checkout = %q", got)
	}
}

func TestRmRefusesWhatIsNotOurs(t *testing.T) {
	f := newFixture(t)
	f.mustRun("branch", "local-only")
	f.git(f.main, "worktree", "add", "-q", "-b", "agent", f.main+"/.claude/worktrees/agent")
	for _, tc := range []struct {
		name, dir, target string
	}{
		{"main checkout", f.main, f.main},
		{"claude worktree", f.main, f.main + "/.claude/worktrees/agent"},
		{"standing in it", f.wt + "/local-only", f.wt + "/local-only"},
		{"standing below it", f.wt + "/local-only", "local-only"},
	} {
		if r := f.runIn(tc.dir, "rm", "-f", tc.target); r.code != 1 {
			t.Errorf("%s: exit %d", tc.name, r.code)
		}
	}
	if !isDir(f.wt+"/local-only") || !isDir(f.main+"/.claude/worktrees/agent") {
		t.Error("a refused target was removed")
	}
	if r := f.run("rm"); r.code != 1 || !strings.Contains(r.stderr, "usage: hw rm") {
		t.Errorf("no target: exit %d, %q", r.code, r.stderr)
	}
	if r := f.run("rm", "-x", "local-only"); r.code != 1 || r.stderr != "hw rm: unknown option: -x\n" {
		t.Errorf("unknown option: exit %d, %q", r.code, r.stderr)
	}
}

func TestRmDeletesMergedBranches(t *testing.T) {
	f := newFixture(t)
	f.git(f.main, "branch", "merged")
	f.mustRun("branch", "merged")
	f.mustRun("rm", "merged")
	if isDir(f.wt+"/merged") || f.hasBranch("merged") {
		t.Error("merged: worktree or branch left")
	}

	// A squash merge: the default branch has the change, but none of its
	// commits.
	f.mustRun("branch", "squashed")
	f.write(f.wt+"/squashed/file", "change\n")
	f.git(f.wt+"/squashed", "add", "file")
	f.git(f.wt+"/squashed", "commit", "-q", "-m", "change")
	f.git(f.main, "merge", "-q", "--squash", "squashed")
	f.git(f.main, "commit", "-q", "-m", "squash")
	f.git(f.main, "push", "-q", "origin", "main")
	f.mustRun("rm", "squashed")
	if f.hasBranch("squashed") {
		t.Error("squashed: branch left")
	}

	// An unmerged branch stays, with a word on stderr, and so does a pushed
	// one whose pull request is still open.
	f.mustRun("branch", "unmerged")
	f.write(f.wt+"/unmerged/other", "unmerged\n")
	f.git(f.wt+"/unmerged", "add", "other")
	f.git(f.wt+"/unmerged", "commit", "-q", "-m", "unmerged")
	f.git(f.wt+"/unmerged", "push", "-q", "-u", "origin", "unmerged")
	r := f.mustRun("rm", "unmerged")
	if !f.hasBranch("unmerged") || !strings.Contains(r.stderr, "kept the branch unmerged, which is not merged into origin/main") {
		t.Errorf("unmerged: branch kept %v, %q", f.hasBranch("unmerged"), r.stderr)
	}

	// The default branch stays even when its worktree goes.
	f.git(f.main, "switch", "-q", "-c", "elsewhere")
	f.git(f.main, "worktree", "add", "-q", f.wt+"/main", "main")
	f.mustRun("rm", f.wt+"/main")
	if !f.hasBranch("main") {
		t.Error("the default branch was deleted")
	}
}

func TestRmDirty(t *testing.T) {
	f := newFixture(t)
	f.mustRun("branch", "dirty")
	f.write(f.wt+"/dirty/file", "dirty\n")
	if f.run("rm", "dirty").code == 0 || !isDir(f.wt+"/dirty") {
		t.Fatal("dirty: should be refused")
	}
	f.mustRun("rm", "-f", "dirty")
	if isDir(f.wt + "/dirty") {
		t.Error("rm -f left the worktree")
	}
}

func TestRmThroughHerdr(t *testing.T) {
	f := newFixture(t)
	f.mustRun("branch", "carried")
	f.workspace(herdr.Workspace{ID: "w7", Number: 7, Path: f.wt + "/carried"})
	f.workspace(herdr.Workspace{ID: "w8", Number: 8, Label: "stray"})
	f.panes("w8", herdr.Pane{ID: "w8:p1", Cwd: f.wt + "/carried/sub"})

	// A dirty one is refused through herdr too, and closes nothing.
	f.write(f.wt+"/carried/untracked", "dirty\n")
	f.herdr.log = nil
	if r := f.run("rm", "carried"); r.code != 1 || r.stderr != "hw: contains modified or untracked files\n" {
		t.Errorf("dirty: exit %d, %q", r.code, r.stderr)
	}
	if f.herdr.loggedPrefix("workspace close") {
		t.Errorf("dirty closed a workspace: %q", f.herdr.log)
	}
	if err := os.Remove(f.wt + "/carried/untracked"); err != nil {
		t.Fatal(err)
	}

	f.herdr.log = nil
	f.mustRun("rm", "carried")
	want := []string{"worktree remove --workspace w7", "workspace close w8"}
	if !slices.Equal(f.herdr.log, want) {
		t.Errorf("herdr: %q, want %q", f.herdr.log, want)
	}
	if isDir(f.wt + "/carried") {
		t.Error("worktree left")
	}
}

func TestRmBusy(t *testing.T) {
	f := newFixture(t)
	f.mustRun("branch", "busy")
	f.workspace(herdr.Workspace{ID: "w9", Number: 9, Path: f.wt + "/busy"})
	f.panes("w9", herdr.Pane{ID: "w9:p1", Cwd: f.wt + "/busy"})
	f.herdr.busy["w9:p1"] = "sleep 600"
	r := f.run("rm", "busy")
	if r.code == 0 || r.stderr != "hw: w9:p1 is running sleep 600; -f removes "+f.wt+"/busy anyway\n" {
		t.Errorf("busy: exit %d, %q", r.code, r.stderr)
	}
	if !isDir(f.wt + "/busy") {
		t.Fatal("busy: removed")
	}
	f.herdr.log = nil
	f.mustRun("rm", "-f", "busy")
	if !f.herdr.logged("worktree remove --workspace w9 --force") {
		t.Errorf("-f did not force herdr: %q", f.herdr.log)
	}
}

func TestRmTargets(t *testing.T) {
	f := newFixture(t)
	f.mustRun("branch", "by-id")
	f.workspace(herdr.Workspace{ID: "w10", Number: 10, Path: f.wt + "/by-id"})
	// Every target is attempted.
	if r := f.run("rm", "nowhere", "w10"); r.code != 1 {
		t.Errorf("exit %d", r.code)
	}
	if isDir(f.wt + "/by-id") {
		t.Error("rm stopped at an unknown target")
	}

	// A branch named like a workspace id is the branch.
	f.herdr.ws = nil
	f.mustRun("branch", "w11")
	f.mustRun("branch", "other-11")
	f.workspace(herdr.Workspace{ID: "w11", Number: 11, Path: f.wt + "/other-11"})
	f.run("rm", "w11")
	if isDir(f.wt+"/w11") || !isDir(f.wt+"/other-11") {
		t.Error("the id was taken over the branch")
	}

	if r := f.runIn(f.scratch, "rm", "w99"); r.code != 1 || !strings.Contains(r.stderr, "not a path, a workspace, or a branch of a repository here: w99") {
		t.Errorf("outside a repository: exit %d, %q", r.code, r.stderr)
	}
}

// Only what stands on the worktree alone is closed: not a workspace on
// another checkout, not one with a pane elsewhere, not the focused one. Those
// panes are still checked for running processes.
func TestRmSharedWorktree(t *testing.T) {
	f := newFixture(t)
	f.mustRun("branch", "shared")
	f.mustRun("branch", "feature/a")
	f.workspace(herdr.Workspace{ID: "w12", Number: 12, Path: f.wt + "/shared"})
	f.workspace(herdr.Workspace{ID: "w13", Number: 13, Path: f.wt + "/feature-a"})
	f.workspace(herdr.Workspace{ID: "w14", Number: 14, Label: "mixed"})
	f.workspace(herdr.Workspace{ID: "w15", Number: 15, Label: "focused", Focused: true})
	f.panes("w13", herdr.Pane{ID: "w13:p1", Cwd: f.wt + "/shared"})
	f.panes("w14", herdr.Pane{ID: "w14:p1", Cwd: f.wt + "/shared"}, herdr.Pane{ID: "w14:p2", Cwd: f.home})
	f.panes("w15", herdr.Pane{ID: "w15:p1", Cwd: f.wt + "/shared"})
	f.herdr.busy["w14:p2"] = "-"
	f.herdr.busy["w13:p1"] = "-"
	if r := f.run("rm", "shared"); r.code == 0 || !strings.Contains(r.stderr, "w13:p1 is running process group 2") {
		t.Errorf("unnamed process: exit %d, %q", r.code, r.stderr)
	}

	clear(f.herdr.busy)
	f.herdr.log = nil
	r := f.mustRun("rm", "shared")
	if f.herdr.loggedPrefix("workspace close") {
		t.Errorf("closed a workspace: %q", f.herdr.log)
	}
	for _, pane := range []string{"w13:p1", "w14:p1", "w15:p1"} {
		if !strings.Contains(r.stderr, pane+" is left in the removed "+f.wt+"/shared") {
			t.Errorf("%s not named: %q", pane, r.stderr)
		}
	}
}

func TestRmHerdrFailures(t *testing.T) {
	f := newFixture(t)
	f.mustRun("branch", "blind")

	// A pane list herdr cannot give is a refusal, not a pass.
	f.workspace(herdr.Workspace{ID: "w16", Number: 16, Path: f.wt + "/blind"})
	f.herdr.fail["panes-w16"] = true
	if r := f.run("rm", "blind"); r.code == 0 || r.stderr != "hw: herdr could not list the panes of w16\n" {
		t.Errorf("no pane list: exit %d, %q", r.code, r.stderr)
	}
	if !isDir(f.wt + "/blind") {
		t.Fatal("removed without a pane list")
	}

	// herdr's refusal to close is passed on, not swallowed.
	f.herdr.ws = nil
	f.workspace(herdr.Workspace{ID: "w17", Number: 17, Label: "stray"})
	f.panes("w17", herdr.Pane{ID: "w17:p1", Cwd: f.wt + "/blind"})
	f.herdr.fail["close-w17"] = true
	if r := f.run("rm", "blind"); r.code == 0 || !strings.Contains(r.stderr, "hw: close the group") {
		t.Errorf("close refused: exit %d, %q", r.code, r.stderr)
	}
	if r := f.run("close", "w17"); r.code == 0 || r.stderr != "hw: close the group\n" {
		t.Errorf("close: exit %d, %q", r.code, r.stderr)
	}
}

// Outside herdr, rm still removes with git; inside, a herdr that does not
// answer is a refusal.
func TestRmWithoutHerdr(t *testing.T) {
	f := newFixture(t)
	f.mustRun("branch", "offline")
	f.herdr.fail["workspace-list"] = true
	f.env["HERDR_ENV"] = "1"
	if f.run("rm", "offline").code == 0 || !isDir(f.wt+"/offline") {
		t.Fatal("inside herdr, a silent herdr should refuse")
	}
	delete(f.env, "HERDR_ENV")
	r := f.mustRun("rm", "offline")
	if isDir(f.wt+"/offline") || !strings.Contains(r.stderr, "hw: not inside herdr; removing with git alone") {
		t.Errorf("outside herdr: %q", r.stderr)
	}
}

func TestClose(t *testing.T) {
	f := newFixture(t)
	f.mustRun("close", "w3", "w5")
	if !slices.Equal(f.herdr.log, []string{"workspace close w3", "workspace close w5"}) {
		t.Errorf("herdr: %q", f.herdr.log)
	}
	if r := f.run("close"); r.code != 1 {
		t.Errorf("no id: exit %d", r.code)
	}
}

func TestUsage(t *testing.T) {
	f := newFixture(t)
	if r := f.run("nope"); r.code != 1 || !strings.HasPrefix(r.stderr, "hw: unknown subcommand: nope\nusage:") {
		t.Errorf("unknown: exit %d, %q", r.code, r.stderr)
	}
	if r := f.run(); r.code != 1 || !strings.HasPrefix(r.stderr, "usage:") {
		t.Errorf("none: exit %d, %q", r.code, r.stderr)
	}
	if r := f.run("--help"); r.code != 0 || !strings.HasPrefix(r.stdout, "usage:") {
		t.Errorf("help: exit %d, %q", r.code, r.stdout)
	}
}

func TestGitExitStatusIsPassedOn(t *testing.T) {
	f := newFixture(t)
	f.mustRun("branch", "dirty")
	f.write(f.wt+"/dirty/file", "dirty\n")
	// git worktree remove refuses a dirty worktree with 128.
	if r := f.run("rm", "dirty"); r.code != 128 {
		t.Errorf("exit %d, want git's 128", r.code)
	}
}

// A refused rm is offered once more with -f; nothing else is asked.
func TestCleanUpOffersForceForARefusedRm(t *testing.T) {
	f := newFixture(t)
	f.mustRun("branch", "kept")
	f.mustRun("branch", "dropped")
	for _, b := range []string{"kept", "dropped"} {
		f.write(f.wt+"/"+b+"/file", "dirty\n")
	}
	rows := func(b string) []row {
		return []row{{display: "[-] owner/proj " + b, action: "rm", arg: f.wt + "/" + b, dir: f.wt + "/" + b}}
	}

	tty := &fakeTTY{in: strings.NewReader("n")}
	if err := f.app(f.main, io.Discard).cleanUp(tty, rows("kept")); err == nil {
		t.Error("a declined -f should fail")
	}
	if !isDir(f.wt + "/kept") {
		t.Error("removed without a yes")
	}
	if !strings.Contains(tty.out.String(), "remove [-] owner/proj kept anyway, discarding its changes and what runs in it? [y/N] ") {
		t.Errorf("question: %q", tty.out.String())
	}

	tty = &fakeTTY{in: strings.NewReader("y")}
	if err := f.app(f.main, io.Discard).cleanUp(tty, rows("dropped")); err != nil {
		t.Errorf("err = %v", err)
	}
	if isDir(f.wt + "/dropped") {
		t.Error("not removed after a yes")
	}

	// A refused close is not asked about again.
	f.herdr.fail["close-w3"] = true
	tty = &fakeTTY{in: strings.NewReader("y")}
	err := f.app(f.main, io.Discard).cleanUp(tty, []row{{display: "[3] loose", action: "close", arg: "w3"}})
	if err == nil || tty.out.Len() != 0 {
		t.Errorf("close: err %v, asked %q", err, tty.out.String())
	}
}

func TestPreviews(t *testing.T) {
	f := newFixture(t)
	f.git(f.main, "branch", "local")
	f.remoteOnly("remote")
	f.git(f.main, "fetch", "-q", "origin")
	a := f.app(f.main, io.Discard)
	if got := a.branchPreview("local"); !strings.Contains(got, "init") {
		t.Errorf("local: %q", got)
	}
	if got := a.branchPreview("remote"); !strings.Contains(got, "origin/remote") {
		t.Errorf("origin only: %q", got)
	}
	if got := a.branchPreview("new"); got != "a new branch from HEAD" {
		t.Errorf("new: %q", got)
	}

	if got := a.dirPreview(f.main); !strings.HasPrefix(got, f.main+"\n\n## ") || !strings.Contains(got, "init") {
		t.Errorf("checkout: %q", got)
	}
	plain := f.scratch + "/plain"
	f.write(plain+"/.hidden", "")
	if got := a.dirPreview(plain); got != plain+"\n\n.hidden\n" {
		t.Errorf("plain directory: %q", got)
	}
	if got := a.dirPreview(f.scratch + "/gone"); got != f.scratch+"/gone\nmissing\n" {
		t.Errorf("missing: %q", got)
	}
}
