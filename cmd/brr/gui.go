package main

import (
	"fmt"
	"os"
	"path/filepath"

	"brr/core"
	"brr/platform/launch"
)

// openApp starts the app on a path. A test puts its own in its place.
var openApp = launch.Open

// gui opens the app's window on a folder, as `open .` opens Finder on one:
// the folder named, or the one the shell is in. A file stands for the
// folder that holds it. An app that is open shows the folder in its window.
func (a *app) gui(args []string) int {
	if len(args) > 1 {
		fmt.Fprintf(a.stderr, "error: %s gui takes one folder, not %d\n", core.ProgramName, len(args))
		return exitUsage
	}
	path := "."
	if len(args) == 1 {
		path = args[0]
	}
	full, err := filepath.Abs(path)
	if err != nil {
		fmt.Fprintln(a.stderr, "error:", err)
		return exitUsage
	}
	if _, err := os.Stat(full); err != nil {
		fmt.Fprintf(a.stderr, "error: there is no folder %s\n", full)
		return exitUsage
	}
	if err := openApp(full); err != nil {
		fmt.Fprintln(a.stderr, "error:", err)
		return exitFailed
	}
	return exitOK
}
