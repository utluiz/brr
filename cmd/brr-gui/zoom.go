package main

import (
	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// The window shows the pages larger or smaller, as a browser does: Zoom
// In, Zoom Out and Actual Size of the View menu, and their keys, which the
// page takes. The session keeps the size between runs; the web view does
// the work, so the page lays itself out again as in a browser.

// keepZoom shows the pages at the size they had the last time, and lets a
// page ask for another.
func (s *shell) keepZoom() {
	s.session.ShowZoom = s.showZoom
	s.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		if s.session.Zoom() != 1 {
			go s.showZoom() // the web view takes a size only once it is there
		}
	})
}

// showZoom gives the web view the size the session keeps.
func (s *shell) showZoom() { s.window.SetZoom(s.session.Zoom()) }

// zoom changes the size: what the entries of the View menu do.
func (s *shell) zoom(change string) {
	s.session.ChangeZoom(change)
	s.showZoom()
}
