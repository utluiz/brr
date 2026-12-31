//go:build windows

package main

// newCheckTool makes no tool on Windows: the check makes a link in a
// folder of its own, which is not how Windows does it, and the window is
// checked on macOS and on Linux. The Path variable is tried apart, in
// platform/clitool, and its dialog is shown by the step of check_cli.go
// on the other systems.
func newCheckTool(string) *checkTool { return nil }
