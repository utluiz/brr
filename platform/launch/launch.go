// Package launch is how the app is reached from outside its window: the
// entry that the system's file manager shows in its right-click menu, and
// the start of the app by another program, which is what the command line
// tool's `brr gui` does.
//
// Nothing here needs a C compiler, so the command line tool can use it:
// package platform, which does on a Mac, it cannot.
package launch

import (
	"errors"
	"os"
	"path/filepath"

	"brr/core"
)

const (
	// Program is the app's program where it sits beside the command line
	// tool: in a build, and in the Linux package.
	Program = core.ProgramName + "-gui"
	// Bundle is the app on a Mac.
	Bundle = core.ProgramName + ".app"
	// FinderMessage names the app's service to macOS: the bundle declares
	// it (tools/pack), and Finder's Services menu sends it with the items
	// selected (cmd/brr-gui/service_darwin.go).
	FinderMessage = "renameWithBrr"
)

// ErrUnsupported is returned where a system has no way to start the app.
var ErrUnsupported = errors.New("not available on this system")

// Open starts the app on a folder, or hands the folder to the app's window
// when the app is open already. path is a folder, or a file in it; "" starts
// the app where it was last.
//
// The app is the one that came with the program that asks: beside it first,
// then where the system knows the app to be.
func Open(path string) error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	if resolved, err := filepath.EvalSymlinks(self); err == nil {
		self = resolved // a link in a folder of the PATH leads to where the programs are
	}
	return start(self, path)
}
