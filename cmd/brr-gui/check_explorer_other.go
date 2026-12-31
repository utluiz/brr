//go:build !windows

package main

// Only on Windows does the app put itself in the file manager's menu, from
// its File menu, and only there has the check a step for it and a menu bar
// from its start: see check_explorer_windows.go. On a Mac the steps that
// use the menu bar add it (check_native.go).
func (s *shell) checkBar()             {}
func (h *hands) explorerSteps() []step { return nil }
