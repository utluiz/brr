//go:build linux

package launch

import (
	"fmt"
	"os/exec"
	"path/filepath"
	"syscall"
)

// start runs the app's program. An app that is open takes the folder from
// the one started here, which then ends: see cmd/brr-gui/arrive.go.
func start(self, path string) error {
	program, err := find(self)
	if err != nil {
		return err
	}
	cmd := exec.Command(program, arguments(path)...)
	// A session of its own: the app stays when the terminal closes.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("cannot start the app: %w", err)
	}
	return cmd.Process.Release()
}

// find returns the app's program: the one beside the program that asks,
// as the package and the archive have them, or else the one on the PATH.
func find(self string) (string, error) {
	if beside := filepath.Join(filepath.Dir(self), Program); isFile(beside) {
		return beside, nil
	}
	if found, err := exec.LookPath(Program); err == nil {
		return found, nil
	}
	return "", fmt.Errorf("the app was not found: %s is not beside %s, nor on the PATH", Program, self)
}

func arguments(path string) []string {
	if path == "" {
		return nil
	}
	return []string{path}
}
