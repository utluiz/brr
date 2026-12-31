//go:build !darwin && !windows

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// The check uses the window itself on macOS only: see native_darwin.go.
// Here nothing below is ever called. Windows has its menu bar to read and
// to choose in: native_windows.go.
const nativeInput = false

func nativeMouse(*application.WebviewWindow, int, point, uint, int)  {}
func nativeKey(*application.WebviewWindow, string, uint16, uint) int { return 0 }
func nativeWaits() int                                               { return 0 }
func hideMenus()                                                     {}
func chooseNext(string)                                              {}
func menusSeen() []shownMenu                                         { return nil }
func menuBar() string                                                { return "" }
func menuMarks() string                                              { return "" }
func menuKeys() map[string]string                                    { return nil }
func chooseInMenuBar(string) bool                                    { return false }
func windowState(*application.WebviewWindow) int                     { return 0 }
func snapshot(*application.WebviewWindow, string)                    {}
func webEngine() string                                              { return "" }
