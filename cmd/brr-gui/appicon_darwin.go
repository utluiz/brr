package main

import (
	_ "embed"
	"os"
	"strings"
)

// Built by `mise run icons` from assets/icon/icon.svg.
//
//go:embed appicon_darwin.png
var dockIcon []byte

// appIcon is the Dock icon for a run outside the app bundle, such as
// `mise run gui`. Inside the bundle it is nil: macOS shows the bundle's own
// icon, and should keep doing so.
func appIcon() []byte {
	if exe, err := os.Executable(); err == nil && strings.Contains(exe, ".app/Contents/MacOS/") {
		return nil
	}
	return dockIcon
}
