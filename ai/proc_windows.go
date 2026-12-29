package ai

import (
	"os/exec"
	"syscall"
)

// background keeps a helper from opening a console window of its own.
func background(cmd *exec.Cmd) {
	const createNoWindow = 0x08000000
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
