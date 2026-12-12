// Package herdr runs the herdr CLI and reads its JSON. Every answer is
// `{"result": ...}`; a refusal is `{"error": {"message": ...}}` on stdout.
package herdr

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
)

var ErrNotInstalled = errors.New("herdr is not installed")

type Workspace struct {
	ID     string
	Number int
	Label  string
	// Path is the checkout the workspace was opened on, empty for one opened
	// off a checkout or with `workspace create` on a worktree.
	Path    string
	Focused bool
}

type Pane struct {
	ID  string
	Cwd string
}

// Foreground is what a pane runs in front of its shell.
type Foreground struct {
	// Busy is decided by the process group, not by the names, which herdr may
	// not be able to read and which differ between a login shell (-zsh) and
	// any other.
	Busy bool
	What string
}

// Client runs herdr; stderr receives herdr's own stderr from the queries.
type Client struct {
	Stderr io.Writer
}

func (Client) Installed() bool {
	_, err := exec.LookPath("herdr")
	return err == nil
}

func (c Client) query(args ...string) ([]byte, error) {
	if !c.Installed() {
		return nil, ErrNotInstalled
	}
	cmd := exec.Command("herdr", args...)
	cmd.Stderr = c.Stderr
	return cmd.Output()
}

// do runs a command whose answer is not wanted, and turns a refusal into the
// message a person reads.
func (c Client) do(args ...string) error {
	if !c.Installed() {
		return ErrNotInstalled
	}
	out, err := exec.Command("herdr", args...).CombinedOutput()
	if err == nil {
		return nil
	}
	var refusal struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(out, &refusal) == nil && refusal.Error.Message != "" {
		return errors.New(refusal.Error.Message)
	}
	if msg := strings.TrimSpace(string(out)); msg != "" {
		return errors.New(msg)
	}
	return err
}

func decode(out []byte, result any) error {
	var answer struct {
		Result json.RawMessage `json:"result"`
	}
	if err := json.Unmarshal(out, &answer); err != nil {
		return err
	}
	if len(answer.Result) == 0 || bytes.Equal(answer.Result, []byte("null")) {
		return nil
	}
	return json.Unmarshal(answer.Result, result)
}

func (c Client) Workspaces() ([]Workspace, error) {
	out, err := c.query("workspace", "list")
	if err != nil {
		return nil, err
	}
	var r struct {
		Workspaces []struct {
			ID       string `json:"workspace_id"`
			Number   int    `json:"number"`
			Label    string `json:"label"`
			Focused  bool   `json:"focused"`
			Worktree *struct {
				CheckoutPath string `json:"checkout_path"`
			} `json:"worktree"`
		} `json:"workspaces"`
	}
	if err := decode(out, &r); err != nil {
		return nil, fmt.Errorf("herdr workspace list: %w", err)
	}
	ws := make([]Workspace, len(r.Workspaces))
	for i, w := range r.Workspaces {
		ws[i] = Workspace{ID: w.ID, Number: w.Number, Label: w.Label, Focused: w.Focused}
		if w.Worktree != nil {
			ws[i].Path = w.Worktree.CheckoutPath
		}
	}
	return ws, nil
}

func (c Client) Panes(workspace string) ([]Pane, error) {
	out, err := c.query("pane", "list", "--workspace", workspace)
	if err != nil {
		return nil, err
	}
	var r struct {
		Panes []struct {
			ID  string `json:"pane_id"`
			Cwd string `json:"cwd"`
		} `json:"panes"`
	}
	if err := decode(out, &r); err != nil {
		return nil, fmt.Errorf("herdr pane list: %w", err)
	}
	panes := make([]Pane, len(r.Panes))
	for i, p := range r.Panes {
		panes[i] = Pane(p)
	}
	return panes, nil
}

func (c Client) Foreground(pane string) (Foreground, error) {
	out, err := c.query("pane", "process-info", "--pane", pane)
	if err != nil {
		return Foreground{}, err
	}
	var r struct {
		Info *struct {
			Group     int `json:"foreground_process_group_id"`
			Shell     int `json:"shell_pid"`
			Processes []struct {
				Cmdline string `json:"cmdline"`
			} `json:"foreground_processes"`
		} `json:"process_info"`
	}
	if err := decode(out, &r); err != nil {
		return Foreground{}, fmt.Errorf("herdr pane process-info: %w", err)
	}
	// A pane herdr cannot describe is not known to be idle.
	if r.Info == nil || r.Info.Shell == 0 {
		return Foreground{}, fmt.Errorf("herdr pane process-info: no process info for %s", pane)
	}
	if r.Info.Group == r.Info.Shell {
		return Foreground{}, nil
	}
	var names []string
	for _, p := range r.Info.Processes {
		if p.Cmdline != "" {
			names = append(names, p.Cmdline)
		}
	}
	what := strings.Join(names, ", ")
	if what == "" {
		what = "process group " + strconv.Itoa(r.Info.Group)
	}
	return Foreground{Busy: true, What: what}, nil
}

// OpenWorktree goes through `worktree open` rather than `workspace create`:
// only the former records the repository, which groups the workspace under
// its clone, and it focuses a workspace already open on the path.
func (c Client) OpenWorktree(main, path string) error {
	return c.do("worktree", "open", "--cwd", main, "--path", path, "--focus")
}

func (c Client) CreateWorkspace(dir string) error {
	return c.do("workspace", "create", "--cwd", dir, "--focus")
}

func (c Client) FocusWorkspace(id string) error {
	return c.do("workspace", "focus", id)
}

// RemoveWorktree closes only the workspace that carries the checkout, and
// removes it regardless of what runs in its panes.
func (c Client) RemoveWorktree(workspace string, force bool) error {
	args := []string{"worktree", "remove", "--workspace", workspace}
	if force {
		args = append(args, "--force")
	}
	return c.do(args...)
}

func (c Client) CloseWorkspace(id string) error {
	return c.do("workspace", "close", id)
}
