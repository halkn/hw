// hw opens and removes the git worktrees and herdr workspaces of
// $WT_ROOT/<owner>/<repo>/<branch>.
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"

	"golang.org/x/term"

	"github.com/halkn/hw/internal/cli"
	"github.com/halkn/hw/internal/forge"
	"github.com/halkn/hw/internal/herdr"
)

func main() {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintf(os.Stderr, "hw: %v\n", err)
		os.Exit(1)
	}
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintf(os.Stderr, "hw: %v\n", err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := cli.Run(ctx, os.Args[1:], cli.Env{
		Stdout:   os.Stdout,
		Stderr:   os.Stderr,
		Getenv:   os.Getenv,
		Home:     home,
		Dir:      dir,
		Herdr:    herdr.Client{Stderr: os.Stderr},
		GitHub:   forge.GitHub{Stderr: os.Stderr},
		Azure:    forge.Azure{Stderr: os.Stderr},
		Rpo:      forge.Rpo{Stderr: os.Stderr},
		Terminal: terminal,
	})
	stop()
	os.Exit(code)
}

// terminal is the picker's screen. stdin and stderr have to be a terminal,
// which leaves stdout free to be captured; the picker itself draws on
// /dev/tty.
func terminal() (*os.File, error) {
	if !term.IsTerminal(int(os.Stdin.Fd())) || !term.IsTerminal(int(os.Stderr.Fd())) {
		return nil, nil
	}
	return os.OpenFile("/dev/tty", os.O_RDWR, 0)
}
