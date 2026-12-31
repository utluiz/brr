package main

import (
	"errors"
	"math"
	"path/filepath"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"brr/gui"
	"brr/platform"
)

// The context menus. The page says what was clicked and where; the menu
// that opens is the system's own, filled here. No system lets another
// program show the menu its file manager shows, so the entries are ours and
// do what the file manager's do.

// entry is one line of a menu: an action, a submenu, or with no label a
// separator.
type entry struct {
	label string
	do    func() error
	sub   []entry
}

// fileTools is what the entries of a file menu call. The window fills it
// with the system's; a test fills it with its own.
type fileTools struct {
	open, reveal, look, info func(paths []string) error
	copyFiles                func(paths []string, cut bool) error
	copyText                 func(text string) error
	apps                     func(path string) []platform.App
	openWith                 func(app string, paths []string) error
	// chooseApp lets the user pick the app: the "Other…" of a Mac, the
	// "Open with" dialog of Windows, the app chooser of a Linux desktop.
	chooseApp func(paths []string) error
	// tags has the window list what the file holds inside, such as the
	// tags of a song. It is nil where the menu is not about one file.
	tags func() error
}

// maxApps keeps the Open With menu from filling the screen.
const maxApps = 15

// fileMenu lists the entries for files or folders, in the words and the
// order of the system's file manager. folder is true for a folder of the
// tree, which is shown, not opened in an app.
func fileMenu(goos string, paths []string, folder bool, t fileTools) []entry {
	mac := goos == "darwin"
	one := len(paths) == 1
	names := make([]string, len(paths))
	for i, path := range paths {
		names[i] = filepath.Base(path)
	}
	plural := func(single, several string) string {
		if one {
			return single
		}
		return several
	}
	sep := entry{}
	on := func(fn func([]string) error) func() error { return func() error { return fn(paths) } }
	text := func(lines []string) func() error {
		return func() error { return t.copyText(strings.Join(lines, "\n")) }
	}

	if !mac {
		// The same entries on Windows and on Linux, each in its own words:
		// a Linux desktop writes its menus with capitals, as a Mac does.
		with, reveal := tr("menu.context.open_with.windows", "Open with…", "Entry of a single file's context menu on Windows; opens the system's dialog to pick the app that opens it."),
			tr("menu.context.reveal.windows", "Show in Explorer", "Entry of a file's or folder's context menu on Windows; opens Explorer, the system's file manager, with the item selected.")
		name, path := plural(
			tr("menu.context.copy_name.windows.one", "Copy name", "Singular of “Copy names”: entry of a file's or folder's context menu on Windows; copies the item's name as text."),
			tr("menu.context.copy_name.windows.many", "Copy names", "Plural of “Copy name”: shows on Windows when several items are selected; copies their names as text, one on each line."),
		), tr("menu.context.copy_path.windows", "Copy as path", "Entry of a file's or folder's context menu on Windows; copies the full path of each selected item as text.")
		if goos == "linux" {
			with, reveal = tr("menu.context.open_with.linux", "Open With…", "Entry of a file's context menu on Linux: opens a dialog to choose the app that opens the file."),
				tr("menu.context.reveal.linux", "Show in File Manager", "Entry of a file's or folder's context menu on Linux: shows the item in the system's file manager.")
			name, path = plural(
				tr("menu.context.copy_name.one", "Copy Name", "Singular of “Copy Names”: entry of a file's or folder's context menu on a Mac and on Linux; copies the item's name as text."),
				tr("menu.context.copy_name.many", "Copy Names", "Plural of “Copy Name”: shows when several items are selected; copies their names as text, one on each line."),
			), plural(
				tr("menu.context.copy_path.one", "Copy Path", "Singular of “Copy Paths”: entry of a file's or folder's context menu on a Mac and on Linux; copies the item's full path as text."),
				tr("menu.context.copy_path.many", "Copy Paths", "Plural of “Copy Path”: shows when several items are selected; copies their full paths as text, one on each line."),
			)
		}
		out := []entry{{label: tr("menu.context.open", "Open", "Entry of a file's or folder's context menu; opens the selected items as a double click in the file manager does."), do: on(t.open)}}
		if one && !folder {
			out = append(out, entry{label: with, do: on(t.chooseApp)})
		}
		out = append(out, entry{label: reveal, do: on(t.reveal)})
		if one && !folder && t.tags != nil {
			label := tr("menu.context.show_tags.windows", "Show file tags", "Entry of a single file's context menu on Windows; opens a dialog of the window that lists what the file holds inside and the app reads, such as the tags of a song or what a camera wrote in a photo.")
			if goos == "linux" {
				label = tr("menu.context.show_tags", "Show File Tags", "Entry of a single file's context menu on a Mac and on Linux; opens a dialog of the window that lists what the file holds inside and the app reads, such as the tags of a song or what a camera wrote in a photo.")
			}
			out = append(out, entry{label: label, do: t.tags})
		}
		return append(out,
			sep,
			entry{label: tr("menu.context.cut_files", "Cut", "Entry of a file's or folder's context menu on Windows and Linux; marks the selected items to be moved where they are pasted."), do: func() error { return t.copyFiles(paths, true) }},
			entry{label: tr("menu.context.copy_files", "Copy", "Entry of a file's or folder's context menu; puts the selected items on the clipboard, to paste them in the file manager."), do: func() error { return t.copyFiles(paths, false) }},
			entry{label: name, do: text(names)},
			entry{label: path, do: text(paths)},
			sep,
			entry{label: tr("menu.context.properties", "Properties", "Entry of a file's or folder's context menu on Windows and Linux; opens the system's window of details about the item."), do: on(t.info)},
		)
	}

	out := []entry{{label: tr("menu.context.open", "Open", "Entry of a file's or folder's context menu; opens the selected items as a double click in the file manager does."), do: on(t.open)}}
	if !folder {
		var with []entry
		for i, app := range t.apps(paths[0]) {
			if i == maxApps {
				break
			}
			label := app.Name
			if i == 0 {
				label += " " + tr("menu.context.open_with.default", "(default)", "Added after the name of the app that opens the file by default, in the Open With submenu on a Mac: “Viewer (default)”.")
			}
			with = append(with, entry{label: label, do: func() error { return t.openWith(app.Path, paths) }})
			if i == 0 {
				with = append(with, sep)
			}
		}
		if n := len(with); n > 0 && with[n-1].label != "" {
			with = append(with, sep)
		}
		with = append(with, entry{label: tr("menu.context.open_with.other", "Other…", "Last entry of the Open With submenu on a Mac; opens a dialog to pick an app that is not listed."), do: on(t.chooseApp)})
		out = append(out, entry{label: tr("menu.context.open_with.mac", "Open With", "Submenu of a file's context menu on a Mac; lists the apps that can open the file."), sub: with})
	}
	out = append(out, sep, entry{label: tr("menu.context.reveal.mac", "Show in Finder", "Entry of a file's or folder's context menu on a Mac; opens Finder, the system's file manager, with the item selected."), do: on(t.reveal)})
	if !folder {
		out = append(out, entry{label: tr("menu.context.quick_look", "Quick Look", "Entry of a file's context menu on a Mac; shows the file in Quick Look, the system's preview window, without opening an app."), do: on(t.look)})
	}
	out = append(out, entry{label: tr("menu.context.get_info", "Get Info", "Entry of a file's or folder's context menu on a Mac; opens the system's window of details about the item."), do: on(t.info)})
	if one && !folder && t.tags != nil {
		out = append(out, entry{label: tr("menu.context.show_tags", "Show File Tags", "Entry of a single file's context menu on a Mac and on Linux; opens a dialog of the window that lists what the file holds inside and the app reads, such as the tags of a song or what a camera wrote in a photo."), do: t.tags})
	}
	return append(out,
		sep,
		entry{label: tr("menu.context.copy_files", "Copy", "Entry of a file's or folder's context menu; puts the selected items on the clipboard, to paste them in the file manager."), do: func() error { return t.copyFiles(paths, false) }},
		entry{label: plural(
			tr("menu.context.copy_name.one", "Copy Name", "Singular of “Copy Names”: entry of a file's or folder's context menu on a Mac and on Linux; copies the item's name as text."),
			tr("menu.context.copy_name.many", "Copy Names", "Plural of “Copy Name”: shows when several items are selected; copies their names as text, one on each line."),
		), do: text(names)},
		entry{label: plural(
			tr("menu.context.copy_path.one", "Copy Path", "Singular of “Copy Paths”: entry of a file's or folder's context menu on a Mac and on Linux; copies the item's full path as text."),
			tr("menu.context.copy_path.many", "Copy Paths", "Plural of “Copy Path”: shows when several items are selected; copies their full paths as text, one on each line."),
		), do: text(paths)},
	)
}

const contextMenu = "brr"

// menus shows the context menus of a window.
type menus struct {
	app    *application.App
	window *application.WebviewWindow
	menu   *application.ContextMenu
	mu     sync.Mutex // one menu at a time
	goos   string
	// instead, when set, takes the place of the system's tools: the
	// check's, which note what an entry asks for and do nothing.
	instead *fileTools
}

func newMenus(app *application.App, window *application.WebviewWindow, goos string) *menus {
	return &menus{app: app, window: window, menu: application.NewContextMenu(contextMenu), goos: goos}
}

// onMain runs fn on the thread of the window, where the system wants its
// calls made.
func onMain(fn func([]string) error) func([]string) error {
	return func(paths []string) error {
		return application.InvokeSyncWithError(func() error { return fn(paths) })
	}
}

func (m *menus) tools() fileTools {
	return fileTools{
		open:   onMain(platform.Open),
		reveal: onMain(platform.Reveal),
		look:   platform.QuickLook,
		info:   onMain(platform.Info),
		copyFiles: func(paths []string, cut bool) error {
			return application.InvokeSyncWithError(func() error { return platform.CopyFiles(paths, cut) })
		},
		copyText: func(text string) error {
			if !m.app.Clipboard.SetText(text) {
				return errors.New("the clipboard did not take the text")
			}
			return nil
		},
		apps: platform.Apps,
		openWith: func(app string, paths []string) error {
			return application.InvokeSyncWithError(func() error { return platform.OpenWith(app, paths) })
		},
		chooseApp: func(paths []string) error {
			if m.goos != "darwin" {
				return platform.ChooseApp(paths[0])
			}
			app, err := m.app.Dialog.OpenFile().SetTitle(tr("dialog.open.app.title", "Choose an app", "Title of the system's dialog that opens from Open With → Other… on a Mac, to pick the app that opens the file.")).SetDirectory("/Applications").
				AddFilter(tr("dialog.open.app.filter", "Apps", "Name of the file filter in the “Choose an app” dialog on a Mac: only apps can be picked."), "*.app").CanChooseFiles(true).CanChooseDirectories(false).PromptForSingleSelection()
			if err != nil || app == "" {
				return nil //nolint:nilerr // the user changed their mind
			}
			return application.InvokeSyncWithError(func() error { return platform.OpenWith(app, paths) })
		},
	}
}

// fill replaces the entries of the menu with those for a request. It
// reports whether there is anything to show.
func (m *menus) fill(req gui.MenuRequest) bool {
	m.menu.Clear()
	switch req.Kind {
	case "files", "folder", "list":
		if len(req.Paths) == 0 {
			return false
		}
		tools := m.tools()
		if m.instead != nil {
			tools = *m.instead
		}
		if req.Tags {
			// The page shows them: the tags of the file that it has selected.
			tools.tags = func() error {
				m.app.Event.Emit("show-tags")
				return nil
			}
		}
		entries := fileMenu(m.goos, req.Paths, req.Kind != "files", tools)
		if req.Kind != "folder" {
			// In the list, on an item or beside the items. The page selects.
			entries = withSelectAll(m.goos, entries, func() error {
				m.app.Event.Emit("select-all")
				return nil
			})
		}
		m.add(m.menu.Menu, entries)
	case "edit":
		// The web view does these itself, on the field that was clicked.
		m.role(application.Cut)
		m.role(application.Copy)
		m.role(application.Paste)
		m.menu.AddSeparator()
		m.role(application.SelectAll)
	case "text":
		// Text of the window that is selected can be copied, nothing more.
		m.role(application.Copy)
	default:
		return false
	}
	m.menu.Update()
	return true
}

// role adds one of the web view's own entries, such as Copy. On Windows
// it comes without its key: a key that a menu entry answers to never
// reaches the page there, even after the menu has closed, and Ctrl+A
// outside a text field is the page's. See shortcut in keys.go.
func (m *menus) role(role application.Role) {
	item := addRole(m.menu.Menu, role) // language.go
	if m.goos == "darwin" {
		return
	}
	if item != nil {
		item.RemoveAccelerator()
	}
}

// withSelectAll adds Select All to the menu of the list. On Windows and
// on Linux it goes before Properties, which stays last as in their file
// managers.
func withSelectAll(goos string, entries []entry, do func() error) []entry {
	if goos == "darwin" {
		return append(entries, entry{}, entry{label: tr("menu.context.select_all", "Select All", "Entry of the list's context menu on a Mac and on Linux; selects every item of the list."), do: do})
	}
	label := tr("menu.context.select_all.windows", "Select all", "Entry of the list's context menu on Windows; selects every item of the list.")
	if goos == "linux" {
		label = tr("menu.context.select_all", "Select All", "Entry of the list's context menu on a Mac and on Linux; selects every item of the list.")
	}
	n := max(0, len(entries)-2)
	out := append([]entry{}, entries[:n]...)
	out = append(out, entry{}, entry{label: label, do: do})
	return append(out, entries[n:]...)
}

func (m *menus) add(menu *application.Menu, entries []entry) {
	for _, e := range entries {
		switch {
		case e.label == "":
			menu.AddSeparator()
		case e.sub != nil:
			m.add(menu.AddSubmenu(e.label), e.sub)
		default:
			menu.Add(e.label).OnClick(func(*application.Context) {
				if err := e.do(); err != nil {
					m.app.Dialog.Error().SetTitle(strings.TrimSuffix(e.label, "…")).SetMessage(sentence(err)).Show()
				}
			})
		}
	}
}

// show opens the menu for a request, where the page says the pointer is.
// It returns when the menu has closed.
func (m *menus) show(req gui.MenuRequest) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fill(req) {
		// The page counts in its own pixels, which zoom makes larger or
		// smaller than the window's.
		zoom := m.window.GetZoom()
		if zoom <= 0 {
			zoom = 1
		}
		at := func(n int) int { return int(math.Round(float64(n) * zoom)) }
		m.window.OpenContextMenu(&application.ContextMenuData{Id: contextMenu, X: at(req.X), Y: at(req.Y)})
	}
}

// sentence makes a message of an error: a capital first, a full stop last.
func sentence(err error) string {
	text := strings.TrimSpace(err.Error())
	if text == "" {
		return tr("dialog.error.unknown", "That did not work.", "Message of the error box shown when an entry of a context menu fails and no reason is known.")
	}
	text = strings.ToUpper(text[:1]) + text[1:]
	if !strings.HasSuffix(text, ".") {
		text += "."
	}
	return text
}
