package cli

import (
	"io"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/halkn/hw/internal/forge"
	"github.com/halkn/hw/internal/herdr"
)

func lastLine(s string) string {
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	return lines[len(lines)-1]
}

func TestSwitchMakesTheWorktreeUnderWt(t *testing.T) {
	f := newFixture(t)
	r := f.mustRun("feat/x")
	if got := lastLine(r.stdout); got != f.wt+"/feat/x" {
		t.Errorf("last line of stdout = %q", got)
	}
	if got, _ := f.gitTry(f.wt+"/feat/x", "branch", "--show-current"); got != "feat/x" {
		t.Errorf("branch = %q", got)
	}

	if got := lastLine(f.mustRun("feat/x").stdout); got != f.wt+"/feat/x" {
		t.Errorf("second time = %q", got)
	}
	if n := len(strings.Split(f.git(f.main, "worktree", "list"), "\n")); n != 2 {
		t.Errorf("%d worktrees, want the main checkout and feat/x", n)
	}

	if b, err := os.ReadFile(f.wt + "/.gitignore"); err != nil || string(b) != "*\n" {
		t.Errorf(".wt/.gitignore = %q, %v", b, err)
	}
	if got := f.git(f.main, "status", "--porcelain", "--untracked-files=all"); got != "" {
		t.Errorf("the main checkout sees %q", got)
	}
	if len(f.herdr.log) > 0 {
		t.Errorf("herdr was called outside herdr: %q", f.herdr.log)
	}
}

func TestSwitchTakesTheLocalBranchThenOrigins(t *testing.T) {
	f := newFixture(t)
	f.git(f.main, "branch", "local-only")
	f.remoteOnly("remote-only")

	f.mustRun("local-only")
	if got, _ := f.gitTry(f.wt+"/local-only", "branch", "--show-current"); got != "local-only" {
		t.Errorf("local branch: %q", got)
	}
	f.mustRun("remote-only")
	if got, _ := f.gitTry(f.wt+"/remote-only", "rev-parse", "--abbrev-ref", "@{upstream}"); got != "origin/remote-only" {
		t.Errorf("remote-only branch tracks %q", got)
	}
	if _, ok := f.gitTry(f.wt+"/new", "rev-parse"); ok {
		t.Fatal("setup: new exists")
	}
	f.mustRun("new")
	if got, want := f.git(f.wt+"/new", "rev-parse", "HEAD"), f.git(f.main, "rev-parse", "HEAD"); got != want {
		t.Errorf("new starts at %s, want HEAD %s", got, want)
	}
}

func TestSwitchStartPoint(t *testing.T) {
	f := newFixture(t)
	f.mustRun("based", "main")
	if got := f.git(f.wt+"/based", "rev-parse", "HEAD"); got != f.git(f.main, "rev-parse", "main") {
		t.Errorf("based on main: %s", got)
	}
	if r := f.run("main", "main"); r.code == 0 {
		t.Error("a start-point on a branch checked out already should fail")
	}
	if r := f.run("nowhere", "no-such-ref"); r.code == 0 || !strings.Contains(r.stderr, "no such commit: no-such-ref") {
		t.Errorf("unknown start-point: exit %d, %q", r.code, r.stderr)
	}

	// HEAD and a start-point are read where the caller stands.
	f.git(f.wt+"/based", "commit", "-q", "--allow-empty", "-m", "ahead")
	ahead := f.git(f.wt+"/based", "rev-parse", "HEAD")
	if r := f.runIn(f.wt+"/based", "from-here"); r.code != 0 {
		t.Fatal(r.stderr)
	}
	if r := f.runIn(f.wt+"/based", "spike", "HEAD"); r.code != 0 {
		t.Fatal(r.stderr)
	}
	for _, b := range []string{"from-here", "spike"} {
		if got := f.git(f.wt+"/"+b, "rev-parse", "HEAD"); got != ahead {
			t.Errorf("%s starts at %s, want %s", b, got, ahead)
		}
	}
}

func TestSwitchByPathAndByName(t *testing.T) {
	f := newFixture(t)
	f.mustRun("feat/x")
	// From outside any repository, a path is enough.
	if r := f.runIn(f.scratch, f.wt+"/feat/x"); r.code != 0 || lastLine(r.stdout) != f.wt+"/feat/x" {
		t.Errorf("by path: exit %d, %q, %q", r.code, r.stdout, r.stderr)
	}
	if r := f.runIn(f.wt+"/feat", "x"); r.code != 0 || lastLine(r.stdout) != f.wt+"/feat/x" {
		t.Errorf("by relative path: exit %d, %q, %q", r.code, r.stdout, r.stderr)
	}
	if r := f.run(f.wt+"/feat/x", "main"); r.code == 0 {
		t.Error("a start-point with a worktree path should fail")
	}

	// A worktree named apart from its branch is found by its name under .wt.
	f.git(f.main, "worktree", "add", "-q", "-b", "user/topic", f.wt+"/topic")
	if got := lastLine(f.mustRun("topic").stdout); got != f.wt+"/topic" {
		t.Errorf("by name = %q", got)
	}
	if got := lastLine(f.mustRun("user/topic").stdout); got != f.wt+"/topic" {
		t.Errorf("by branch = %q", got)
	}

	// A branch checked out in the main checkout is opened there.
	if got := lastLine(f.mustRun("main").stdout); got != f.main {
		t.Errorf("main = %q", got)
	}
}

func TestSwitchRefuses(t *testing.T) {
	f := newFixture(t)
	if r := f.run("bad..name"); r.code == 0 || !strings.Contains(r.stderr, "not a valid branch name: bad..name") {
		t.Errorf("bad name: exit %d, %q", r.code, r.stderr)
	}
	f.write(f.wt+"/stray/file", "x\n")
	if r := f.run("stray"); r.code == 0 || !strings.Contains(r.stderr, "in the way") {
		t.Errorf("a directory in the way: exit %d, %q", r.code, r.stderr)
	}
	if r := f.runIn(f.scratch, "x"); r.code == 0 || r.stderr != "hw: not inside a git repository\n" {
		t.Errorf("outside a repository: exit %d, %q", r.code, r.stderr)
	}
}

func TestSwitchInsideHerdr(t *testing.T) {
	f := newFixture(t)
	f.env["HERDR_ENV"] = "1"
	f.mustRun("feat/x")
	if !slices.Equal(f.herdr.log, []string{"worktree open --cwd " + f.main + " --path " + f.wt + "/feat/x --focus"}) {
		t.Errorf("herdr: %q", f.herdr.log)
	}

	f.herdr.log = nil
	f.mustRun("main")
	if !slices.Equal(f.herdr.log, []string{"workspace create --cwd " + f.main + " --focus"}) {
		t.Errorf("main checkout: %q", f.herdr.log)
	}
	f.workspace(herdr.Workspace{ID: "w1", Number: 1, Path: f.main})
	f.herdr.log = nil
	f.mustRun("main")
	if !slices.Equal(f.herdr.log, []string{"workspace focus w1"}) {
		t.Errorf("main checkout open already: %q", f.herdr.log)
	}

	// A popup is told by the workspace it ran over.
	delete(f.env, "HERDR_ENV")
	f.env["HERDR_ACTIVE_WORKSPACE_ID"] = "w1"
	f.herdr.log = nil
	f.mustRun("feat/x")
	if !f.herdr.logged("worktree open --cwd " + f.main + " --path " + f.wt + "/feat/x --focus") {
		t.Errorf("popup: %q", f.herdr.log)
	}

	f.herdr.missing = true
	if r := f.run("feat/x"); r.code == 0 || r.stderr != "hw: herdr is not installed\n" {
		t.Errorf("no herdr: exit %d, %q", r.code, r.stderr)
	}
}

func TestList(t *testing.T) {
	f := newFixture(t)
	f.mustRun("feat/x")
	f.git(f.main, "worktree", "add", "-q", "--detach", f.wt+"/loose")
	head := f.git(f.main, "rev-parse", "--short=7", "HEAD")
	want := f.main + "\tmain\n" + f.wt + "/feat/x\tfeat/x\n" + f.wt + "/loose\t" + head + "\n"
	if got := f.mustRun().stdout; got != want {
		t.Errorf("list =\n%s\nwant\n%s", got, want)
	}
}

func TestRepo(t *testing.T) {
	f := newFixture(t)
	f.env["HERDR_ENV"] = "1"
	f.mustRun("feat/x")
	f.herdr.log = nil
	f.mustRun("--repo", f.wt+"/feat/x")
	if !f.herdr.logged("worktree open --cwd " + f.main + " --path " + f.wt + "/feat/x --focus") {
		t.Errorf("worktree path not opened as a worktree: %q", f.herdr.log)
	}

	f.herdr.log = nil
	f.rpo.clones = map[string]string{"owner/proj": f.main}
	if r := f.mustRun("--repo", "owner/proj"); lastLine(r.stdout) != f.main {
		t.Errorf("stdout = %q", r.stdout)
	}
	if !f.herdr.logged("workspace create --cwd " + f.main + " --focus") {
		t.Errorf("spec not opened: %q", f.herdr.log)
	}

	f.workspace(herdr.Workspace{ID: "w1", Number: 1, Path: f.main})
	f.herdr.fail["focus-w1"] = true
	if r := f.run("--repo", f.main); r.code == 0 || !strings.HasSuffix(r.stderr, "hw: no such workspace\n") {
		t.Errorf("focus refused: exit %d, %q", r.code, r.stderr)
	}
}

func TestPRGitHub(t *testing.T) {
	f := newFixture(t)
	f.remoteOnly("pr-head")
	f.gh.head = forge.Head{Branch: "pr-head"}
	if got := lastLine(f.mustRun("--pr", "#7").stdout); got != f.wt+"/pr-head" {
		t.Errorf("stdout = %q", got)
	}
	if got, _ := f.gitTry(f.wt+"/pr-head", "rev-parse", "--abbrev-ref", "@{upstream}"); got != "origin/pr-head" {
		t.Errorf("tracks %q", got)
	}

	f.gh.head = forge.Head{Branch: "main", Fork: true}
	if r := f.run("--pr", "8"); r.code == 0 || !strings.Contains(r.stderr, "#8 comes from a fork") {
		t.Errorf("fork: exit %d, %q", r.code, r.stderr)
	}
	f.gh.head = forge.Head{}
	if r := f.run("--pr", "9"); r.code == 0 || !strings.Contains(r.stderr, "could not resolve the head branch of #9") {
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
		f.mustRun("--pr", "12")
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
	f.mustRun("--pr", "12")
	if got, want := f.git(f.wt+"/az-topic", "rev-parse", "HEAD"), f.git(f.main, "rev-parse", "refs/remotes/origin/az-topic"); got != want {
		t.Errorf("reopened at %s, want %s", got, want)
	}

	f.az.source = "refs/heads/nowhere"
	if r := f.run("--pr", "13"); r.code == 0 || !strings.Contains(r.stderr, "could not fetch nowhere from origin") {
		t.Errorf("branch not on origin: exit %d, %q", r.code, r.stderr)
	}
	if isDir(f.wt + "/nowhere") {
		t.Error("branch not on origin left a worktree")
	}
}

func TestPRToolMissing(t *testing.T) {
	f := newFixture(t)
	f.gh.missing, f.az.missing = true, true
	if r := f.run("--pr", "1"); !strings.Contains(r.stderr, "hw: gh is not installed") {
		t.Errorf("without gh: %q", r.stderr)
	}
	f.setOrigin("https://dev.azure.com/org/proj/_git/proj")
	if r := f.run("--pr", "1"); !strings.Contains(r.stderr, "hw: az is not installed") {
		t.Errorf("without az: %q", r.stderr)
	}
	f.setOrigin("https://example.com/proj.git")
	if r := f.run("--pr", "1"); !strings.Contains(r.stderr, "origin is neither GitHub nor Azure DevOps") {
		t.Errorf("other host: %q", r.stderr)
	}
}

func TestRemoveRefusesWhatIsNotOurs(t *testing.T) {
	f := newFixture(t)
	f.mustRun("mine")
	f.git(f.main, "worktree", "add", "-q", "-b", "agent", f.main+"/.claude/worktrees/agent")
	f.git(f.main, "worktree", "add", "-q", "-b", "elsewhere", f.scratch+"/elsewhere")
	for _, tc := range []struct {
		name, dir, target string
	}{
		{"main checkout", f.main, f.main},
		{"main checkout by branch", f.wt + "/mine", "main"},
		{"claude worktree", f.main, f.main + "/.claude/worktrees/agent"},
		{"claude worktree by branch", f.main, "agent"},
		{"outside .wt", f.main, "elsewhere"},
		{"standing in it", f.wt + "/mine", f.wt + "/mine"},
		{"standing below it", f.wt + "/mine/sub", "mine"},
		{"nothing", f.main, "nowhere"},
	} {
		if err := os.MkdirAll(tc.dir, 0o755); err != nil {
			t.Fatal(err)
		}
		if r := f.runIn(tc.dir, "-D", tc.target); r.code != 1 {
			t.Errorf("%s: exit %d, %q", tc.name, r.code, r.stderr)
		}
	}
	for _, d := range []string{f.wt + "/mine", f.main + "/.claude/worktrees/agent", f.scratch + "/elsewhere"} {
		if !isDir(d) {
			t.Errorf("%s was removed", d)
		}
	}
}

func TestRemoveLeavesTheJudgementToGit(t *testing.T) {
	f := newFixture(t)

	f.mustRun("dirty")
	f.write(f.wt+"/dirty/file", "dirty\n")
	// git worktree remove refuses a dirty worktree with 128.
	if r := f.run("-d", "dirty"); r.code != 128 || !isDir(f.wt+"/dirty") {
		t.Errorf("dirty: exit %d, left %v", r.code, isDir(f.wt+"/dirty"))
	}

	f.git(f.main, "branch", "merged")
	f.mustRun("merged")
	f.mustRun("-d", "merged")
	if isDir(f.wt+"/merged") || f.hasBranch("merged") {
		t.Error("merged: worktree or branch left")
	}

	f.mustRun("feat/unmerged")
	f.git(f.wt+"/feat/unmerged", "commit", "-q", "--allow-empty", "-m", "unmerged")
	r := f.run("-d", "feat/unmerged")
	if r.code != 0 || isDir(f.wt+"/feat/unmerged") || !f.hasBranch("feat/unmerged") {
		t.Errorf("unmerged: exit %d, worktree left %v, branch kept %v", r.code, isDir(f.wt+"/feat/unmerged"), f.hasBranch("feat/unmerged"))
	}
	if !strings.Contains(r.stderr, "hw: kept the branch feat/unmerged, which git does not take as merged; -D deletes it") {
		t.Errorf("unmerged: %q", r.stderr)
	}
	if isDir(f.wt + "/feat") {
		t.Error("the emptied .wt/feat is left")
	}
}

func TestRemoveForce(t *testing.T) {
	f := newFixture(t)
	f.mustRun("dirty")
	f.git(f.wt+"/dirty", "commit", "-q", "--allow-empty", "-m", "unmerged")
	f.write(f.wt+"/dirty/file", "dirty\n")
	f.mustRun("-D", "dirty")
	if isDir(f.wt+"/dirty") || f.hasBranch("dirty") {
		t.Error("-D left the worktree or the branch")
	}
}

func TestRemoveKeepsTheDefaultBranch(t *testing.T) {
	for _, flag := range []string{"-d", "-D"} {
		t.Run(flag, func(t *testing.T) {
			f := newFixture(t)
			f.git(f.main, "switch", "-q", "-c", "elsewhere")
			f.mustRun("main")
			f.mustRun(flag, "main")
			if isDir(f.wt+"/main") || !f.hasBranch("main") {
				t.Errorf("worktree left %v, branch kept %v", isDir(f.wt+"/main"), f.hasBranch("main"))
			}
		})
	}
}

func TestRemoveTargets(t *testing.T) {
	f := newFixture(t)
	f.mustRun("by-path")
	f.mustRun("by-branch")
	f.git(f.main, "worktree", "add", "-q", "-b", "user/named", f.wt+"/named")
	// Every target is tried.
	if r := f.run("-d", "nowhere", f.wt+"/by-path", "by-branch", "named"); r.code != 1 {
		t.Errorf("exit %d", r.code)
	}
	for _, d := range []string{"by-path", "by-branch", "named"} {
		if isDir(f.wt + "/" + d) {
			t.Errorf("%s left", d)
		}
	}
}

func TestRemoveThroughHerdr(t *testing.T) {
	f := newFixture(t)
	f.mustRun("carried")
	f.workspace(herdr.Workspace{ID: "w7", Number: 7, Path: f.wt + "/carried"})
	f.workspace(herdr.Workspace{ID: "w8", Number: 8, Label: "stray"})
	f.panes("w8", herdr.Pane{ID: "w8:p1", Cwd: f.wt + "/carried/sub"})

	// What git refuses closes nothing.
	f.write(f.wt+"/carried/untracked", "dirty\n")
	if r := f.run("-d", "carried"); r.code == 0 || len(f.herdr.log) > 0 {
		t.Errorf("dirty: exit %d, herdr %q", r.code, f.herdr.log)
	}
	if err := os.Remove(f.wt + "/carried/untracked"); err != nil {
		t.Fatal(err)
	}

	f.mustRun("-d", "carried")
	if want := []string{"workspace close w7", "workspace close w8"}; !slices.Equal(f.herdr.log, want) {
		t.Errorf("herdr: %q, want %q", f.herdr.log, want)
	}
	if isDir(f.wt + "/carried") {
		t.Error("worktree left")
	}
}

func TestRemoveBusy(t *testing.T) {
	f := newFixture(t)
	f.mustRun("busy")
	f.workspace(herdr.Workspace{ID: "w9", Number: 9, Path: f.wt + "/busy"})
	f.panes("w9", herdr.Pane{ID: "w9:p1", Cwd: f.wt + "/busy"})
	f.herdr.busy["w9:p1"] = "sleep 600"
	r := f.run("-d", "busy")
	if r.code == 0 || r.stderr != "hw: w9:p1 is running sleep 600; -D removes "+f.wt+"/busy anyway\n" {
		t.Errorf("busy: exit %d, %q", r.code, r.stderr)
	}
	if !isDir(f.wt + "/busy") {
		t.Fatal("busy: removed")
	}
	f.mustRun("-D", "busy")
	if isDir(f.wt+"/busy") || !f.herdr.logged("workspace close w9") {
		t.Errorf("-D: left %v, herdr %q", isDir(f.wt+"/busy"), f.herdr.log)
	}
}

// Only what stands on the worktree alone is closed: not a workspace on
// another checkout, not one with a pane elsewhere, not the focused one. Those
// panes are still checked for running processes.
func TestRemoveSharedWorktree(t *testing.T) {
	f := newFixture(t)
	f.mustRun("shared")
	f.mustRun("other")
	f.workspace(herdr.Workspace{ID: "w13", Number: 13, Path: f.wt + "/other"})
	f.workspace(herdr.Workspace{ID: "w14", Number: 14, Label: "mixed"})
	f.workspace(herdr.Workspace{ID: "w15", Number: 15, Label: "focused", Focused: true})
	f.panes("w13", herdr.Pane{ID: "w13:p1", Cwd: f.wt + "/shared"})
	f.panes("w14", herdr.Pane{ID: "w14:p1", Cwd: f.wt + "/shared"}, herdr.Pane{ID: "w14:p2", Cwd: f.home})
	f.panes("w15", herdr.Pane{ID: "w15:p1", Cwd: f.wt + "/shared"})
	f.herdr.busy["w14:p2"] = "-"
	f.herdr.busy["w13:p1"] = "-"
	if r := f.run("-d", "shared"); r.code == 0 || !strings.Contains(r.stderr, "w13:p1 is running process group 2") {
		t.Errorf("unnamed process: exit %d, %q", r.code, r.stderr)
	}

	clear(f.herdr.busy)
	r := f.mustRun("-d", "shared")
	if f.herdr.loggedPrefix("workspace close") {
		t.Errorf("closed a workspace: %q", f.herdr.log)
	}
	for _, pane := range []string{"w13:p1", "w14:p1", "w15:p1"} {
		if !strings.Contains(r.stderr, pane+" is left in the removed "+f.wt+"/shared") {
			t.Errorf("%s not named: %q", pane, r.stderr)
		}
	}
}

func TestRemoveHerdrFailures(t *testing.T) {
	f := newFixture(t)
	f.mustRun("blind")

	// A pane list herdr cannot give is a refusal, not a pass.
	f.workspace(herdr.Workspace{ID: "w16", Number: 16, Path: f.wt + "/blind"})
	f.herdr.fail["panes-w16"] = true
	if r := f.run("-d", "blind"); r.code == 0 || r.stderr != "hw: herdr could not list the panes of w16\n" {
		t.Errorf("no pane list: exit %d, %q", r.code, r.stderr)
	}
	if !isDir(f.wt + "/blind") {
		t.Fatal("removed without a pane list")
	}

	// herdr's refusal to close is passed on, after the worktree is gone.
	f.herdr.fail["panes-w16"] = false
	f.herdr.fail["close-w16"] = true
	if r := f.run("-d", "blind"); r.code == 0 || r.stderr != "hw: close the group\n" {
		t.Errorf("close refused: exit %d, %q", r.code, r.stderr)
	}
	if isDir(f.wt + "/blind") {
		t.Error("worktree left")
	}
}

// Outside herdr, -d removes with git alone; inside, a herdr that does not
// answer is a refusal.
func TestRemoveWithoutHerdr(t *testing.T) {
	f := newFixture(t)
	f.mustRun("offline")
	f.herdr.fail["workspace-list"] = true
	f.env["HERDR_ENV"] = "1"
	if f.run("-d", "offline").code == 0 || !isDir(f.wt+"/offline") {
		t.Fatal("inside herdr, a silent herdr should refuse")
	}
	delete(f.env, "HERDR_ENV")
	if r := f.run("-d", "offline"); r.code != 0 || isDir(f.wt+"/offline") {
		t.Errorf("outside herdr: exit %d, %q", r.code, r.stderr)
	}
}

func TestUsage(t *testing.T) {
	f := newFixture(t)
	for _, tc := range []struct {
		name   string
		args   []string
		stderr string
	}{
		{"unknown option", []string{"-x"}, "hw: unknown option: -x\nusage:"},
		{"two modes", []string{"-d", "--pr", "1"}, "hw: -d and --pr do not go together"},
		{"-d without a target off a terminal", []string{"-d"}, "usage:"},
		{"--pr without a number off a terminal", []string{"--pr"}, "usage:"},
		{"--repo without a spec off a terminal", []string{"--repo"}, "usage:"},
		{"three targets", []string{"a", "b", "c"}, "usage:"},
	} {
		if r := f.run(tc.args...); r.code != 1 || !strings.HasPrefix(r.stderr, tc.stderr) {
			t.Errorf("%s: exit %d, %q", tc.name, r.code, r.stderr)
		}
	}
	if r := f.run("--help"); r.code != 0 || !strings.HasPrefix(r.stdout, "usage:") {
		t.Errorf("help: exit %d, %q", r.code, r.stdout)
	}
	// What used to be a command is a branch now.
	if r := f.mustRun("list"); lastLine(r.stdout) != f.wt+"/list" {
		t.Errorf("list: %q", r.stdout)
	}
}

func TestBranchRows(t *testing.T) {
	f := newFixture(t)
	f.mustRun("feature/a")
	f.git(f.main, "branch", "spare")
	// A tag of the same name must not turn the row into heads/spare.
	f.git(f.main, "tag", "spare")
	f.remoteOnly("solo")
	f.git(f.main, "fetch", "-q", "origin")
	rows, err := f.app(f.main, io.Discard).branchRows()
	if err != nil {
		t.Fatal(err)
	}
	var shown []string
	for _, r := range rows {
		shown = append(shown, r.display+"\t"+r.arg)
	}
	if !strings.HasPrefix(shown[0], "worktree ") {
		t.Errorf("worktrees first: %q", shown)
	}
	for _, want := range []string{"worktree feature/a\tfeature/a", "local    spare\tspare", "origin   solo\tsolo"} {
		if !slices.Contains(shown, want) {
			t.Errorf("missing %q in %q", want, shown)
		}
	}
	if slices.ContainsFunc(shown, func(l string) bool { return strings.HasSuffix(l, "\tHEAD") }) {
		t.Errorf("origin/HEAD listed: %q", shown)
	}
}

func TestPRRows(t *testing.T) {
	f := newFixture(t)
	f.gh.prs = []forge.PR{{Number: 3, Title: "fix it", Author: "someone"}}
	f.az.prs = []forge.PR{{Number: 12, Title: "add a thing", Author: "Some One"}}
	rows, err := f.app(f.main, io.Discard).prRows()
	if err != nil || !slices.Equal(rows, []row{{display: "#3  fix it  (someone)", arg: "3"}}) {
		t.Errorf("github: %+v, %v", rows, err)
	}
	f.setOrigin("https://dev.azure.com/org/proj/_git/proj")
	rows, err = f.app(f.main, io.Discard).prRows()
	if err != nil || !slices.Equal(rows, []row{{display: "!12  add a thing  (Some One)", arg: "12"}}) {
		t.Errorf("azure: %+v, %v", rows, err)
	}
}

func TestRemovalRows(t *testing.T) {
	f := newFixture(t)
	f.mustRun("feat/a")
	f.mustRun("here")
	f.git(f.main, "worktree", "add", "-q", "-b", "user/named", f.wt+"/named")
	f.git(f.main, "worktree", "add", "-q", "-b", "agent", f.main+"/.claude/worktrees/agent")
	f.workspace(herdr.Workspace{ID: "w2", Number: 2, Path: f.wt + "/feat/a"})
	rows, err := f.app(f.wt+"/here", io.Discard).removalRows()
	if err != nil {
		t.Fatal(err)
	}
	want := []row{
		{display: "feat/a  [2]", arg: f.wt + "/feat/a"},
		{display: "named (user/named)", arg: f.wt + "/named"},
	}
	if !slices.Equal(rows, want) {
		t.Errorf("rows = %+v, want %+v", rows, want)
	}
}

// A refused -d is offered once more as -D; nothing else is asked.
func TestRemoveChosenOffersForce(t *testing.T) {
	f := newFixture(t)
	f.mustRun("kept")
	f.mustRun("dropped")
	for _, b := range []string{"kept", "dropped"} {
		f.write(f.wt+"/"+b+"/file", "dirty\n")
	}
	rows := func(b string) []row { return []row{{display: b, arg: f.wt + "/" + b}} }

	tty := &fakeTTY{in: strings.NewReader("n")}
	if err := f.app(f.main, io.Discard).removeChosen(tty, rows("kept"), false); err == nil {
		t.Error("a declined -D should fail")
	}
	if !isDir(f.wt + "/kept") {
		t.Error("removed without a yes")
	}
	if !strings.Contains(tty.out.String(), "remove kept anyway, discarding its changes, its unmerged branch and what runs in it? [y/N] ") {
		t.Errorf("question: %q", tty.out.String())
	}

	tty = &fakeTTY{in: strings.NewReader("y")}
	if err := f.app(f.main, io.Discard).removeChosen(tty, rows("dropped"), false); err != nil {
		t.Errorf("err = %v", err)
	}
	if isDir(f.wt + "/dropped") {
		t.Error("not removed after a yes")
	}

	// Under -D there is nothing more to offer.
	f.mustRun("busy")
	f.workspace(herdr.Workspace{ID: "w3", Number: 3, Path: f.wt + "/busy"})
	f.herdr.fail["close-w3"] = true
	tty = &fakeTTY{in: strings.NewReader("y")}
	if err := f.app(f.main, io.Discard).removeChosen(tty, rows("busy"), true); err == nil || tty.out.Len() != 0 {
		t.Errorf("-D: err %v, asked %q", err, tty.out.String())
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
