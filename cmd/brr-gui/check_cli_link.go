//go:build !windows

package main

import (
	"os"
	"path/filepath"

	"brr/core"
	"brr/platform/clitool"
)

// newCheckTool makes the tool of the check under dir: a file that stands
// for brr, and the folder its link goes in, which is not there yet.
func newCheckTool(dir string) *checkTool {
	path, bin := filepath.Join(dir, "app", core.ProgramName), filepath.Join(dir, "bin")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		return nil
	}
	return &checkTool{CLI: clitool.At(path, bin), path: path, link: filepath.Join(bin, core.ProgramName)}
}
