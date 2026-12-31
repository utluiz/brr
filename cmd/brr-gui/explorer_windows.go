//go:build windows

package main

import (
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"

	"brr/platform/launch"
)

// addExplorerEntry adds the entry of the File menu that puts the app in
// Explorer's right-click menu, and takes it out. On Windows the app is not
// installed, only unpacked, so nothing else could put it there. The entry
// is marked while Explorer's menu starts this very program: see explorer.go.
func (s *shell) addExplorerEntry(file *application.Menu) {
	self, err := os.Executable()
	if err != nil {
		return
	}
	entry := explorerEntry{self: self, registered: launch.Registered, register: launch.Register, unregister: launch.Unregister, languages: systemLanguages}
	file.AddSeparator()
	item := file.AddCheckbox(tr("menu.file.explorer", "Show in Explorer's Right-Click Menu",
		"Entry of the File menu on Windows, with a mark when it is on; it adds an entry for the app to the menu that Windows Explorer shows on a right click of a file or a folder, and choosing it again takes that entry away. Explorer is the file manager of Windows."), entry.shown())
	item.OnClick(func(*application.Context) { item.SetChecked(entry.toggle()) })
}

// allowFront lets the app that is open come to the front when this start
// hands its folder over. Windows lets a program raise a window only when
// the user has just used that program, which is true of this one.
func allowFront() {
	const anyProgram = ^uintptr(0) // ASFW_ANY
	_, _, _ = windows.NewLazySystemDLL("user32.dll").NewProc("AllowSetForegroundWindow").Call(anyProgram)
}
