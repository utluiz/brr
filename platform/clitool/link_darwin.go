//go:build darwin

package clitool

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
)

// bin is the folder of a Mac for programs that did not come with macOS.
// Every terminal searches it: /etc/paths names it.
const bin = "/usr/local/bin"

// New returns the tool at path, to be linked in /usr/local/bin.
func New(path string) *Tool {
	return &Tool{Path: path, Bin: bin, searched: searched, asAdmin: asAdmin(osascript), adrift: adrift}
}

// searched lists the folders a terminal starts with: those of /etc/paths
// and of the files in /etc/paths.d, which macOS reads for every shell
// that logs in, as each window of Terminal does. The path of this program
// says little: an app opened from Finder has the system's folders alone.
func searched() []string {
	folders := filepath.SplitList(os.Getenv("PATH"))
	files, _ := filepath.Glob("/etc/paths.d/*")
	for _, file := range append([]string{"/etc/paths"}, files...) {
		data, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		for _, line := range strings.Split(string(data), "\n") {
			if line = strings.TrimSpace(line); line != "" {
				folders = append(folders, line)
			}
		}
	}
	return folders
}

// adrift reports whether the app runs from a place that does not last: its
// disk image, or the read-only copy that macOS runs a downloaded app from
// until it is moved.
func adrift(path string) bool {
	if strings.Contains(path, "/AppTranslocation/") {
		return true
	}
	const readOnly = 0x1 // MNT_RDONLY
	var volume syscall.Statfs_t
	return syscall.Statfs(path, &volume) == nil && volume.Flags&readOnly != 0
}

// asAdmin has macOS ask for an administrator's password, with why as the
// question, and runs the command if one is given. run runs an AppleScript
// and returns what it printed: osascript, and in the tests a function of
// their own, so that no test ever asks for a password.
func asAdmin(run func(script string) ([]byte, error)) func(command, why string) error {
	return func(command, why string) error {
		out, err := run(adminScript(command, why))
		if err == nil {
			return nil
		}
		said := string(bytes.TrimSpace(out))
		if strings.Contains(said, "(-128)") { // userCanceledErr
			return ErrCancelled
		}
		if said == "" {
			return err
		}
		return errors.New(said)
	}
}

// osascript runs an AppleScript, as the system's own program for it does.
func osascript(script string) ([]byte, error) {
	return exec.Command("/usr/bin/osascript", "-e", script).CombinedOutput()
}

// adminScript is the AppleScript that asks and runs.
func adminScript(command, why string) string {
	text := func(s string) string {
		return `"` + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s) + `"`
	}
	script := "do shell script " + text(command)
	if why != "" {
		script += " with prompt " + text(why)
	}
	return script + " with administrator privileges"
}
