//go:build !darwin

package main

// The app has a service on macOS only: see service_darwin.go. Elsewhere
// the file manager starts the app with the folder.
func provideService(*shell)          {}
func askService(string, string) bool { return false }
func openWith(string) bool           { return false }
