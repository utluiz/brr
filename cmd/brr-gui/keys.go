package main

import (
	"runtime"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// The keys of the menu bar. The page is the one that knows what a key
// means: Cmd+A selects the text of a field, or else every item. So the
// menu bar shows the keys, and the page acts on them: see the keydown
// handlers in panels.js and shell.js.
//
// A system shows a key next to one entry only (macOS drops it from a
// second one), so there is one Select All and one Undo, in the Edit menu,
// for whatever has the keyboard, as in a file manager.

// shortcut writes a key next to an entry of the menu bar: Cmd+A on a Mac,
// Ctrl+A on Windows. key is what follows the modifier, as Wails names keys.
//
// A Mac's web view offers a key to the page first and to the menu bar only
// if the page leaves it, so there the entry answers to the key too. On
// Windows a key that an entry answers to never reaches the page, so there
// the key is only written next to the entry and stays the page's.
func shortcut(item *application.MenuItem, key string) *application.MenuItem {
	switch runtime.GOOS {
	case "darwin":
		return item.SetAccelerator("Cmd+" + key)
	case "linux":
		return item.SetAccelerator("Ctrl+" + key)
	}
	return item.SetLabel(item.Label() + "\t" + shown(key))
}

// shown is a key as a Windows menu writes it.
func shown(key string) string {
	parts := strings.Split(key, "+")
	last := len(parts) - 1
	switch parts[last] {
	case "plus":
		parts[last] = "Plus"
	case "-":
		parts[last] = "Minus"
	}
	return "Ctrl+" + strings.Join(parts, "+")
}

// windowMenu adds the Window menu of a Mac: what changes the window itself
// is there, not in View. The role makes it the system's own Window menu, to
// which macOS adds its entries for placing a window.
//
// Full screen is one of its entries, without a key: the system offers its
// own ways (the green button, and its own key where it has one). With an
// entry for it in the bar, the system adds none of its own to View.
func windowMenu(bar *application.Menu) {
	item := addRole(bar, application.WindowMenu)
	if item == nil {
		return
	}
	window := item.GetSubmenu()
	window.Clear()
	addRole(window, application.Minimise)
	addRole(window, application.Zoom)
	window.AddSeparator()
	window.AddRole(application.ToggleFullscreen)
	if full := window.FindByRole(application.ToggleFullscreen); full != nil {
		full.SetLabel(tr("menu.window.full_screen", "Enter Full Screen", "The system's entry of the Window menu on a Mac; makes the window fill the whole screen.")) // the system writes "Exit Full Screen" when that is what it does
		full.RemoveAccelerator()
	}
	window.AddSeparator()
	addRole(window, application.BringAllToFront)
}

// editMenu fills the Edit menu. Cut, Copy and Paste are the web view's
// own. Undo, Redo and Select All go to the page, which does them for what
// has the keyboard: a text field, or else the list, where Undo takes back
// the last rename and Select All selects every item.
func editMenu(edit *application.Menu, emit func(event string) func(*application.Context)) {
	redo := "Shift+Z"
	if runtime.GOOS != "darwin" {
		redo = "Y"
	}
	shortcut(edit.Add(tr("menu.edit.undo", "Undo", "Entry of the Edit menu; takes back the last typing in a text field, or the last rename when the list has the keyboard.")), "Z").OnClick(emit("edit-undo"))
	shortcut(edit.Add(tr("menu.edit.redo", "Redo", "Entry of the Edit menu; does again the typing that Undo took back, in the text field that has the keyboard.")), redo).OnClick(emit("edit-redo"))
	edit.AddSeparator()
	for _, own := range []struct {
		role application.Role
		key  string
	}{{application.Cut, "X"}, {application.Copy, "C"}, {application.Paste, "V"}} {
		if item := addRole(edit, own.role); item != nil && runtime.GOOS == "windows" {
			// Its key stays the web view's: see shortcut.
			item.RemoveAccelerator()
			item.SetLabel(item.Label() + "\t" + shown(own.key))
		}
	}
	edit.AddSeparator()
	shortcut(edit.Add(tr("menu.edit.select_all", "Select All", "Entry of the Edit menu; selects all the text of the field that has the keyboard, or else every item of the list.")), "A").OnClick(emit("edit-select-all"))
	shortcut(edit.Add(tr("menu.edit.select_none", "Select None", "Entry of the Edit menu; clears the selection, so that no item of the list is selected.")), "Shift+A").OnClick(emit("select-none"))
}
