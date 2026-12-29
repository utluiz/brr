//go:build !windows

package ai

import "os/exec"

// background keeps a helper from opening a console window of its own,
// which only Windows would do.
func background(*exec.Cmd) {}
