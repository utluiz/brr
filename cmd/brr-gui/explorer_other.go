//go:build !windows

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// Only on Windows does the app put itself in the file manager's menu, and
// need leave to come to the front: see explorer_windows.go. A Mac reads the
// entry from the app's bundle, and Linux from the files of the package.
func (s *shell) addExplorerEntry(*application.Menu) {}
func allowFront()                                   {}
