package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"

	"brr/core"
	"brr/gui"
)

// The menus and the dialogs are written in English here, and shown in the
// language the app speaks: the system's, or the one chosen with
// View → Language. See gui/locale.go.

// tr is a message in the language the app speaks: its id, its English
// words, what it is (for whoever translates it), and then its values, as
// "name", value for each {name} of the words. spoken is that language. A
// shell sets them to its session's; without one, as in the tests, they are
// English.
var (
	tr     = func(id, text, about string, values ...any) string { return core.Fill(text, values...) }
	spoken = func() string { return gui.English }
)

// named is a message of the app's lists, such as the name of a mode or of
// a theme, in the language the app speaks. Those are written in gui.
func named(m gui.Message) string { return tr(m.ID, m.Text, m.About) }

// language shows the app in another language: View → Language. The menu
// bar is written again, and the page loads again, since it reads its words
// when it loads. The rules and the list stay: the session holds them.
func (s *shell) language(id string) {
	if !s.session.SetLanguage(id) {
		return
	}
	s.addMenus()
	s.app.Event.Emit("language")
}

// roleName is the name of an entry that the system or the web view acts
// on. Wails names them in English.
func roleName(role application.Role) string {
	switch role {
	case application.ServicesMenu:
		return tr("menu.app.services", "Services", "The system's submenu of the app's own menu on a Mac, filled with what other apps offer to do.")
	case application.Hide:
		return tr("menu.app.hide", "Hide brr", "The system's entry of the app's own menu on a Mac; hides the app's window; brr is the app's name, kept as it is.")
	case application.HideOthers:
		return tr("menu.app.hide_others", "Hide Others", "The system's entry of the app's own menu on a Mac; hides the windows of every other app.")
	case application.UnHide:
		return tr("menu.app.show_all", "Show All", "The system's entry of the app's own menu on a Mac; shows again the apps that were hidden.")
	case application.Quit:
		return tr("menu.app.quit", "Quit brr", "The system's entry of the app's own menu on a Mac; ends the app; brr is the app's name, kept as it is.")
	case application.WindowMenu:
		return tr("menu.window", "Window", "Title of the system's Window menu of the menu bar on a Mac; its entries act on the app's window.")
	case application.Minimise:
		return tr("menu.window.minimize", "Minimize", "The system's entry of the Window menu on a Mac; puts the window away in the Dock.")
	case application.Zoom:
		return tr("menu.window.zoom", "Zoom", "The system's entry of the Window menu on a Mac; makes the window as large as fits, or its former size again; not View's zoom.")
	case application.BringAllToFront:
		return tr("menu.window.all_to_front", "Bring All to Front", "The system's entry of the Window menu on a Mac; puts all windows of the app in front of those of other apps.")
	case application.Cut:
		return tr("menu.edit.cut", "Cut", "Entry of the Edit menu and of a text field's context menu; removes the selected text and keeps it on the clipboard.")
	case application.Copy:
		return tr("menu.edit.copy", "Copy", "Entry of the Edit menu and of the context menu of a text field or of selected text; copies the selected text.")
	case application.Paste:
		return tr("menu.edit.paste", "Paste", "Entry of the Edit menu and of a text field's context menu; puts the clipboard's text where the cursor is.")
	case application.SelectAll:
		return tr("menu.context.select_all_text", "Select All", "Entry of a text field's context menu; selects all the text of that field.")
	}
	return ""
}

// addRole adds such an entry to a menu, named in the language the app
// speaks. In English the name is left as Wails wrote it.
func addRole(menu *application.Menu, role application.Role) *application.MenuItem {
	menu.AddRole(role)
	item := menu.FindByRole(role)
	if item == nil {
		return nil
	}
	if name := roleName(role); name != "" && spoken() != gui.English {
		item.SetLabel(name)
	}
	return item
}
