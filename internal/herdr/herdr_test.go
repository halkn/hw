package herdr

import (
	"errors"
	"io"
	"slices"
	"testing"

	"github.com/halkn/hw/internal/testutil"
)

func TestWorkspaces(t *testing.T) {
	testutil.Stub(t, map[string]string{"herdr": `cat <<'EOF'
{"result":{"workspaces":[
  {"workspace_id":"w1","number":1,"label":"proj","focused":true,"worktree":{"checkout_path":"/r/proj"}},
  {"workspace_id":"w2","number":2,"label":"loose","focused":false}
]}}
EOF`})
	got, err := Client{Stderr: io.Discard}.Workspaces()
	if err != nil {
		t.Fatal(err)
	}
	want := []Workspace{
		{ID: "w1", Number: 1, Label: "proj", Path: "/r/proj", Focused: true},
		{ID: "w2", Number: 2, Label: "loose"},
	}
	if !slices.Equal(got, want) {
		t.Errorf("Workspaces = %+v", got)
	}
}

func TestPanes(t *testing.T) {
	log := testutil.Stub(t, map[string]string{"herdr": `echo '{"result":{"panes":[{"pane_id":"w1:p1","cwd":"/a"}]}}'`})
	got, err := Client{Stderr: io.Discard}.Panes("w1")
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, []Pane{{ID: "w1:p1", Cwd: "/a"}}) {
		t.Errorf("Panes = %+v", got)
	}
	if calls := testutil.Calls(t, log); !slices.Equal(calls, []string{"herdr pane list --workspace w1"}) {
		t.Errorf("calls = %q", calls)
	}
}

func TestForeground(t *testing.T) {
	for _, tc := range []struct {
		name, json string
		want       Foreground
	}{
		{"the shell itself", `{"result":{"process_info":{"foreground_process_group_id":1,"shell_pid":1,"foreground_processes":[{"cmdline":"-zsh"}]}}}`, Foreground{}},
		{"named", `{"result":{"process_info":{"foreground_process_group_id":2,"shell_pid":1,"foreground_processes":[{"cmdline":"sleep 600"},{"cmdline":"tee x"}]}}}`, Foreground{Busy: true, What: "sleep 600, tee x"}},
		{"unnamed", `{"result":{"process_info":{"foreground_process_group_id":2,"shell_pid":1,"foreground_processes":[]}}}`, Foreground{Busy: true, What: "process group 2"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			testutil.Stub(t, map[string]string{"herdr": "echo '" + tc.json + "'"})
			got, err := Client{Stderr: io.Discard}.Foreground("w1:p1")
			if err != nil {
				t.Fatal(err)
			}
			if got != tc.want {
				t.Errorf("Foreground = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestForegroundWithoutProcessInfoIsAnError(t *testing.T) {
	for _, body := range []string{`{"result":{}}`, `{"result":{"process_info":null}}`, `{"result":{"process_info":{"foreground_process_group_id":0,"shell_pid":0}}}`} {
		testutil.Stub(t, map[string]string{"herdr": "echo '" + body + "'"})
		if fg, err := (Client{Stderr: io.Discard}).Foreground("w1:p1"); err == nil {
			t.Errorf("%s: Foreground = %+v, want an error", body, fg)
		}
	}
}

func TestRefusalCarriesHerdrsMessage(t *testing.T) {
	testutil.Stub(t, map[string]string{"herdr": `echo '{"error":{"code":"workspace_not_found","message":"no such workspace"}}'; exit 1`})
	err := Client{}.FocusWorkspace("w9")
	if err == nil || err.Error() != "no such workspace" {
		t.Errorf("err = %v", err)
	}
}

func TestRefusalWithoutJSONCarriesTheOutput(t *testing.T) {
	testutil.Stub(t, map[string]string{"herdr": `echo 'server not running' >&2; exit 2`})
	err := Client{}.CloseWorkspace("w9")
	if err == nil || err.Error() != "server not running" {
		t.Errorf("err = %v", err)
	}
}

func TestActionArguments(t *testing.T) {
	log := testutil.Stub(t, map[string]string{"herdr": `echo '{"result":{}}'`})
	c := Client{}
	for _, err := range []error{
		c.OpenWorktree("/r/main", "/w/o/r/b"),
		c.CreateWorkspace("/r/main"),
		c.RemoveWorktree("w3", true),
		c.RemoveWorktree("w4", false),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	want := []string{
		"herdr worktree open --cwd /r/main --path /w/o/r/b --focus",
		"herdr workspace create --cwd /r/main --focus",
		"herdr worktree remove --workspace w3 --force",
		"herdr worktree remove --workspace w4",
	}
	if calls := testutil.Calls(t, log); !slices.Equal(calls, want) {
		t.Errorf("calls = %q", calls)
	}
}

func TestNotInstalled(t *testing.T) {
	testutil.Stub(t, nil)
	if _, err := (Client{}).Workspaces(); !errors.Is(err, ErrNotInstalled) {
		t.Errorf("err = %v", err)
	}
}
