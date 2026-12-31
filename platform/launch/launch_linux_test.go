//go:build linux

package launch

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestFindTheApp(t *testing.T) {
	dir := t.TempDir()
	program := func(folder string) string {
		path := filepath.Join(dir, folder, Program)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	beside, onPath := program("beside"), program("path")

	t.Setenv("PATH", filepath.Join(dir, "path"))
	if got, err := find(filepath.Join(dir, "beside", "brr")); err != nil || got != beside {
		t.Errorf("the app beside the tool: %q, %v", got, err)
	}
	if got, err := find(filepath.Join(dir, "alone", "brr")); err != nil || got != onPath {
		t.Errorf("the app on the PATH: %q, %v", got, err)
	}
	t.Setenv("PATH", filepath.Join(dir, "empty"))
	if got, err := find(filepath.Join(dir, "alone", "brr")); err == nil || !strings.Contains(err.Error(), "was not found") {
		t.Errorf("no app: %q, %v", got, err)
	}
}

// Only Windows has an entry of the file manager's menu that names the app:
// see launch_windows_test.go.
func noEntry(t *testing.T) { t.Helper() }
