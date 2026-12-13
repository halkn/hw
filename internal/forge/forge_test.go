package forge

import (
	"errors"
	"io"
	"os/exec"
	"slices"
	"testing"

	"github.com/halkn/hw/internal/testutil"
)

func TestGitHub(t *testing.T) {
	log := testutil.Stub(t, map[string]string{"gh": `case "$2" in
  view) case "$3" in
          8) echo '{"headRefName":"main","isCrossRepository":true}' ;;
          *) echo '{"headRefName":"pr-head","isCrossRepository":false}' ;;
        esac ;;
  list) echo '[{"number":3,"title":"fix it","author":{"login":"someone"}}]' ;;
esac`})
	g := GitHub{Stderr: io.Discard}
	head, err := g.PRHead(t.TempDir(), "7")
	if err != nil || head != (Head{Branch: "pr-head"}) {
		t.Errorf("PRHead = %+v, %v", head, err)
	}
	head, err = g.PRHead(t.TempDir(), "8")
	if err != nil || head != (Head{Branch: "main", Fork: true}) {
		t.Errorf("fork PRHead = %+v, %v", head, err)
	}
	prs, err := g.PRs(t.TempDir())
	if err != nil || !slices.Equal(prs, []PR{{Number: 3, Title: "fix it", Author: "someone"}}) {
		t.Errorf("PRs = %+v, %v", prs, err)
	}
	want := []string{
		"gh pr view 7 --json headRefName,isCrossRepository",
		"gh pr view 8 --json headRefName,isCrossRepository",
		"gh pr list --limit 100 --json number,title,author",
	}
	if calls := testutil.Calls(t, log); !slices.Equal(calls, want) {
		t.Errorf("calls = %q", calls)
	}
}

func TestAzure(t *testing.T) {
	log := testutil.Stub(t, map[string]string{"az": `case "$3" in
  show) printf 'refs/heads/az-topic\n' ;;
  list) echo '[{"number":12,"title":"add a thing","author":"Some One"}]' ;;
esac`})
	a := Azure{Stderr: io.Discard}
	src, err := a.PRSource(t.TempDir(), "12")
	if err != nil || src != "refs/heads/az-topic" {
		t.Errorf("PRSource = %q, %v", src, err)
	}
	prs, err := a.PRs(t.TempDir())
	if err != nil || !slices.Equal(prs, []PR{{Number: 12, Title: "add a thing", Author: "Some One"}}) {
		t.Errorf("PRs = %+v, %v", prs, err)
	}
	calls := testutil.Calls(t, log)
	if len(calls) != 2 || calls[0] != "az repos pr show --id 12 --query sourceRefName --output tsv" {
		t.Errorf("calls = %q", calls)
	}
}

func TestExitStatusIsKept(t *testing.T) {
	testutil.Stub(t, map[string]string{"gh": "exit 4"})
	_, err := GitHub{Stderr: io.Discard}.PRHead(t.TempDir(), "7")
	if xe, ok := errors.AsType[*exec.ExitError](err); !ok || xe.ExitCode() != 4 {
		t.Errorf("err = %v", err)
	}
}

func TestRpo(t *testing.T) {
	testutil.Stub(t, map[string]string{"rpo": `case "$1" in
  get) echo "/r/github.com/$2" ;;
  list) printf '/r/a\n/r/b\n' ;;
esac`})
	r := Rpo{Stderr: io.Discard}
	if dir, err := r.Get(t.TempDir(), "o/p"); err != nil || dir != "/r/github.com/o/p" {
		t.Errorf("Get = %q, %v", dir, err)
	}
	if dirs, err := r.List(t.TempDir()); err != nil || !slices.Equal(dirs, []string{"/r/a", "/r/b"}) {
		t.Errorf("List = %q, %v", dirs, err)
	}
}
