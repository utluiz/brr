package gui

import (
	"bytes"
	"io/fs"
	"net/http"
)

// The window follows the system's light or dark appearance, or keeps one of
// them: Theme of the View menu. The session keeps the choice with its other
// settings. The pages take their colours from theme.css, which is served
// for the choice (see themed); the shell tells the system, so that the
// title bar, the menus and the dialogs match.

// Choice is one entry of a menu that offers a setting: its value and the
// words that name it.
type Choice struct {
	ID    string
	Title string
}

// The themes there are. ThemeSystem follows the system and is not written
// down.
const (
	ThemeSystem = ""
	ThemeLight  = "light"
	ThemeDark   = "dark"
)

// Themes lists the themes as a menu shows them.
var Themes = []Choice{{ThemeSystem, "System Default"}, {ThemeLight, "Light"}, {ThemeDark, "Dark"}}

// Theme returns the theme that is kept.
func (a *App) Theme() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.theme()
}

// theme is the theme that is kept. A settings file may say anything.
func (a *App) theme() string {
	switch a.settings.Theme {
	case ThemeLight, ThemeDark:
		return a.settings.Theme
	}
	return ThemeSystem
}

// SetTheme keeps a theme for this run and the next ones, and reports
// whether there is such a theme. The caller shows it.
func (a *App) SetTheme(theme string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if theme != ThemeSystem && theme != ThemeLight && theme != ThemeDark {
		return false
	}
	if theme != a.theme() {
		a.settings.Theme = theme
		a.saveSettings()
	}
	return true
}

// themed returns theme.css for a theme. The file gives its dark colours
// where the system asks for dark. For a theme that is kept, the answer is
// written in: always for dark, never for light. A web view that cannot be
// told to look light or dark shows the theme all the same.
func themed(css []byte, theme string) []byte {
	var answer, scheme string
	switch theme {
	case ThemeDark:
		answer, scheme = "(min-width: 0)", "dark"
	case ThemeLight:
		// Wider than any window. A width of at most 0 would not do: the
		// page of a window that is not on show is 0 wide.
		answer, scheme = "(min-width: 9999999px)", "light"
	default:
		return css
	}
	css = bytes.ReplaceAll(css, []byte("(prefers-color-scheme: dark)"), []byte(answer))
	return bytes.ReplaceAll(css, []byte("color-scheme: light dark;"), []byte("color-scheme: "+scheme+";"))
}

// serveTheme serves theme.css for the theme that is kept. It is never
// cached: a page reads it again when the theme changes.
func (a *App) serveTheme(pages fs.FS) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		css, err := fs.ReadFile(pages, "theme.css")
		if err != nil {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
		w.Header().Set("Cache-Control", "no-store")
		w.Write(themed(css, a.Theme()))
	}
}
