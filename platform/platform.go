// Package platform asks the operating system for what only it knows about
// files: their icons, the apps that open them, its file manager and its
// clipboard. Nothing here renames. The GUI shell uses it for the file list
// and its menus; the engine and the CLI do not import it.
package platform

import "errors"

// ErrUnsupported is returned where a system has no such thing.
var ErrUnsupported = errors.New("not available on this system")

// App is an app that can open a file.
type App struct {
	Name string
	Path string
}

func none(paths []string) error {
	if len(paths) == 0 {
		return errors.New("no files given")
	}
	return nil
}
