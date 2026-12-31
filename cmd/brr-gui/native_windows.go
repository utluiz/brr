//go:build windows

package main

import (
	"fmt"
	"path/filepath"
	"strings"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// What the check has of the window itself on Windows: its menu bar. The
// bar is read as Windows holds it, and an entry is chosen as a click on it
// is: the window is sent the entry's command. No menu opens, and the window
// stays out of sight. Only --check calls any of it.
//
// Real mouse and key events, the menus of a right click and pictures of
// the window are for macOS alone: see native_darwin.go. Nothing of those
// below is ever called.
const nativeInput = false

func nativeMouse(*application.WebviewWindow, int, point, uint, int)  {}
func nativeKey(*application.WebviewWindow, string, uint16, uint) int { return 0 }
func nativeWaits() int                                               { return 0 }
func hideMenus()                                                     {}
func chooseNext(string)                                              {}
func menusSeen() []shownMenu                                         { return nil }
func menuKeys() map[string]string                                    { return nil }
func snapshot(*application.WebviewWindow, string)                    {}

// ---- the menu bar ----

var (
	menus32          = windows.NewLazySystemDLL("user32.dll")
	getMenu          = menus32.NewProc("GetMenu")
	getMenuItemCount = menus32.NewProc("GetMenuItemCount")
	getMenuString    = menus32.NewProc("GetMenuStringW")
	getMenuState     = menus32.NewProc("GetMenuState")
	getMenuItemID    = menus32.NewProc("GetMenuItemID")
	getSubMenu       = menus32.NewProc("GetSubMenu")
	postMessage      = menus32.NewProc("PostMessageW")
)

// The numbers of Windows for the entries of a menu, and for the message a
// window gets when one is chosen.
const (
	byPosition    = 0x0400 // MF_BYPOSITION
	entryGrayed   = 0x0001 // MF_GRAYED
	entryDisabled = 0x0002 // MF_DISABLED
	entryChecked  = 0x0008 // MF_CHECKED
	entryIsLine   = 0x0800 // MF_SEPARATOR
	menuCommand   = 0x0111 // WM_COMMAND
)

// barEntry is an entry of the menu bar, as Windows holds it.
type barEntry struct {
	title string
	// command is what the window is sent when the entry is chosen.
	command uintptr
	// line: a separator. marked: it carries a mark. off: it cannot be chosen.
	line, marked, off bool
	// opens says that the entry opens a menu, and under is what that holds.
	opens bool
	under []barEntry
}

// barEntries reads the entries of a menu, and of the menus under it.
func barEntries(menu uintptr) (out []barEntry) {
	count, _, _ := getMenuItemCount.Call(menu)
	for i := uintptr(0); int32(count) > 0 && i < count; i++ {
		var e barEntry
		text := make([]uint16, 256)
		_, _, _ = getMenuString.Call(menu, i, uintptr(unsafe.Pointer(&text[0])), uintptr(len(text)), byPosition)
		e.title, _, _ = strings.Cut(windows.UTF16ToString(text), "\t") // after a tab comes the key the entry shows
		if under, _, _ := getSubMenu.Call(menu, i); under != 0 {
			e.opens, e.under = true, barEntries(under)
		} else {
			state, _, _ := getMenuState.Call(menu, i, byPosition)
			e.command, _, _ = getMenuItemID.Call(menu, i)
			e.line, e.marked, e.off = state&entryIsLine != 0, state&entryChecked != 0, state&(entryGrayed|entryDisabled) != 0
		}
		out = append(out, e)
	}
	return out
}

// bar reads the menu bar of the app's window, on the thread that owns it.
// A window without a bar has no entries.
func bar() (window uintptr, entries []barEntry) {
	app := application.Get()
	if app == nil {
		return 0, nil
	}
	application.InvokeSync(func() {
		for _, w := range app.Window.GetAll() {
			if window = uintptr(w.NativeWindow()); window == 0 {
				continue
			}
			if menu, _, _ := getMenu.Call(window); menu != 0 {
				entries = barEntries(menu)
			}
			return
		}
	})
	return window, entries
}

// outlineOf lists what a person sees in a menu: its entries, a line as
// "-", and a menu under an entry in brackets after its title.
func outlineOf(entries []barEntry) string {
	var parts []string
	for _, e := range entries {
		switch {
		case e.opens:
			parts = append(parts, e.title+" > ["+outlineOf(e.under)+"]")
		case e.line:
			parts = append(parts, "-")
		default:
			parts = append(parts, e.title)
		}
	}
	return strings.Join(parts, " | ")
}

// menuBar returns the outline of the menu bar.
func menuBar() string {
	_, entries := bar()
	return outlineOf(entries)
}

// menuMarks returns the entries of the menu bar that carry a mark.
func menuMarks() string {
	_, entries := bar()
	var marks []string
	var look func([]barEntry)
	look = func(in []barEntry) {
		for _, e := range in {
			if e.marked {
				marks = append(marks, e.title)
			}
			look(e.under)
		}
	}
	look(entries)
	return strings.Join(marks, " | ")
}

// chooseInMenuBar chooses an entry of the menu bar by its title: the
// window is sent what a click on the entry sends it. An entry that is off
// cannot be chosen, as it cannot be clicked.
func chooseInMenuBar(title string) bool {
	window, entries := bar()
	var find func([]barEntry) (barEntry, bool)
	find = func(in []barEntry) (barEntry, bool) {
		for _, e := range in {
			if e.opens {
				if found, ok := find(e.under); ok {
					return found, true
				}
			} else if !e.line && e.title == title {
				return e, true
			}
		}
		return barEntry{}, false
	}
	entry, ok := find(entries)
	if !ok || entry.off {
		return false
	}
	sent, _, _ := postMessage.Call(window, menuCommand, entry.command, 0)
	return sent != 0
}

// ---- what a person would notice ----

// windowState returns what a person would notice: 1 the window came to the
// front, 2 the window shows, 4 the window took the keyboard, which Windows
// gives to the window in front.
func windowState(w *application.WebviewWindow) int {
	window := windows.HWND(uintptr(w.NativeWindow()))
	if window == 0 {
		return 0
	}
	bits := 0
	if windows.GetForegroundWindow() == window {
		bits |= 1 | 4
	}
	if windows.IsWindowVisible(window) {
		bits |= 2
	}
	return bits
}

// webEngine names the web view's engine and the system it runs on: what a
// step that fails on one machine only is read against. The engine is the
// WebView2 runtime that is installed, for the computer or for this user,
// where the registry names it: the app looks for it there too.
func webEngine() string {
	system := "Windows"
	if v := windows.RtlGetVersion(); v != nil {
		system = fmt.Sprintf("Windows %d.%d.%d", v.MajorVersion, v.MinorVersion, v.BuildNumber)
	}
	const runtime = `Software\Microsoft\EdgeUpdate\ClientState\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`
	for _, root := range []registry.Key{registry.LOCAL_MACHINE, registry.CURRENT_USER} {
		key, err := registry.OpenKey(root, runtime, registry.QUERY_VALUE|registry.WOW64_32KEY)
		if err != nil {
			continue
		}
		folder, _, err := key.GetStringValue("EBWebView") // the folder of the runtime, named after its version
		_ = key.Close()
		if err == nil && folder != "" {
			return "WebView2 " + filepath.Base(folder) + ", " + system
		}
	}
	return "The registry names no WebView2 runtime, " + system
}
