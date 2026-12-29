package main

import (
	"fmt"

	"brr/gui"
)

// linuxSteps are the steps of --check for what the shell tells GTK. The
// real clicks, keys and menus of check_native.go are for macOS alone.
func linuxSteps(s *shell) []step {
	const background = `const bg = getComputedStyle(document.documentElement).getPropertyValue("--bg").trim();`
	looks := func(theme string, dark bool) func() (bool, string) {
		return func() (bool, string) {
			got, kept := appearanceIsDark(), s.session.Theme()
			return got == dark && kept == theme, fmt.Sprintf("GTK is asked for dark: %v, and the session keeps the theme %q", got, kept)
		}
	}
	return []step{
		{name: "Light of View → Theme shows the page and GTK's menus light",
			do: func() { s.theme(gui.ThemeLight) }, then: looks(gui.ThemeLight, false), page: background + `
			window.checkLight = bg;
			return [bg !== "", "the page's background is " + bg];`},
		{name: "Dark of View → Theme shows the page and GTK's menus dark",
			do: func() { s.theme(gui.ThemeDark) }, then: looks(gui.ThemeDark, true), page: background + `
			return [bg !== "" && bg !== window.checkLight, "the page's background is " + bg + ", and " + window.checkLight + " when light"];`},
		{name: "Light after Dark puts both back",
			do: func() { s.theme(gui.ThemeLight) }, then: looks(gui.ThemeLight, false), page: background + `
			return [bg === window.checkLight, "the page's background is " + bg];`},
	}
}
