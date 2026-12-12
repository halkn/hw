// Package testutil puts stand-ins for external commands on PATH.
package testutil

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Stub writes a shell script named name into a directory that replaces PATH,
// so only the stubbed commands and the system's /bin and /usr/bin are found.
// Every call is appended to the returned log as "name args...".
func Stub(t *testing.T, scripts map[string]string) (log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "calls.log")
	for name, body := range scripts {
		script := "#!/bin/sh\necho \"" + name + " $*\" >>\"" + log + "\"\n" + body + "\n"
		if err := os.WriteFile(filepath.Join(dir, name), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+":/usr/bin:/bin")
	return log
}

// Calls reads the log Stub returned, one call per element.
func Calls(t *testing.T, log string) []string {
	t.Helper()
	b, err := os.ReadFile(log)
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimSuffix(string(b), "\n"), "\n")
}
