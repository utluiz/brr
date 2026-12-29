//go:build !darwin

package main

// appIcon is nil on Windows: the program carries its icon as a resource
// (rsrc_windows_*.syso, built by `mise run icons`), where Explorer and
// Wails both look. Handing Wails a picture as well would replace the
// window's icon with one size stretched to fit.
//
// It is nil on Linux too: a window there takes the icon of the desktop
// entry that names its application, which the downloads install. See
// appID in main.go.
func appIcon() []byte { return nil }
