//go:build darwin

package launch

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"

	"brr/core"
)

// run is a variable so that a test can see the command and start nothing.
var run = func(name string, args ...string) ([]byte, error) {
	return exec.Command(name, args...).CombinedOutput()
}

// start asks macOS to open the app, as Finder does: the app then belongs to
// the user's session and not to the terminal, and an app that is open gets
// the folder in its window.
//
// A build folder holds no app for macOS to open: the app's program lies
// beside the tool there, as on Linux, and is run. Asked for an app by its
// name alone, macOS opens whichever copy it knows of, an older one too.
func start(self, path string) error {
	if program := filepath.Join(filepath.Dir(self), Program); bundleOf(self) == "" && isFile(program) {
		return spawn(program, path)
	}
	out, err := run("/usr/bin/open", openArgs(self, path)...)
	if err != nil {
		return fmt.Errorf("cannot open the app: %s", strings.TrimSpace(string(out)))
	}
	return nil
}

// spawn runs the app's program. An app that is open takes the folder from
// the one started here, which then ends: see cmd/brr-gui/arrive.go.
func spawn(program, path string) error {
	var args []string
	if path != "" {
		args = []string{path}
	}
	cmd := exec.Command(program, args...)
	// A session of its own: the app stays when the terminal closes.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("cannot start the app: %w", err)
	}
	return cmd.Process.Release()
}

// openArgs are the arguments of open(1): the app, and what it is to show.
func openArgs(self, path string) []string {
	app := core.ProgramName // by name: macOS knows where the app is
	if own := bundleOf(self); own != "" {
		app = own
	}
	args := []string{"-a", app}
	if path != "" {
		args = append(args, path)
	}
	return args
}

// bundleOf returns the app that came with a program: the one the program
// is inside of, or the one beside it. "" if there is neither.
func bundleOf(self string) string {
	const inside = ".app/Contents/"
	if i := strings.Index(self, inside); i >= 0 {
		return self[:i+len(".app")]
	}
	beside := filepath.Join(filepath.Dir(self), Bundle)
	if info, err := os.Stat(beside); err == nil && info.IsDir() {
		return beside
	}
	return ""
}
