package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"brr/gui"
)

// View → Theme: the window follows the system's light or dark appearance,
// or keeps one of them. The session keeps the choice and serves the pages'
// colours for it. Here the system is told, so that the title bar, the menus
// and the dialogs match, and the page on show reads its colours again.

// followSystem, where a system has one, keeps the window with the system's
// appearance when the system does not do that itself: appearance_linux.go.
var followSystem func(s *shell)

// keepTheme shows the window in the theme of the last run.
func (s *shell) keepTheme() {
	if followSystem != nil {
		followSystem(s)
		return
	}
	s.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		if theme := s.session.Theme(); theme != gui.ThemeSystem {
			go setAppearance(theme) // the system takes it only once the application runs
		}
	})
}

// theme changes the theme: what the entries of View → Theme do.
func (s *shell) theme(id string) {
	if !s.session.SetTheme(id) {
		return
	}
	setAppearance(id)
	s.app.Event.Emit("theme") // shell.js reads theme.css again
}
