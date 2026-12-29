//go:build !darwin && !linux

package main

// On Windows the pages alone show the theme: they get their colours for it
// from the session. The title bar follows the system. See theme.go.
func setAppearance(string) {}

func appearanceIsDark() bool { return false }
