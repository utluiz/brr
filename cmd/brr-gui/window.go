package main

import (
	"runtime"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

	"brr/gui"
)

// The window opens where it was the last time, at the size it had. The
// session keeps both with its other settings.

const (
	defaultWidth, defaultHeight = 1340, 940
	minWidth, minHeight         = 1100, 700
)

// placed says where the window opens: as it was left, or in the middle of
// the screen at its usual size when nothing was kept.
func placed(options application.WebviewWindowOptions, saved gui.Window, kept bool) application.WebviewWindowOptions {
	options.Width, options.Height = defaultWidth, defaultHeight
	options.MinWidth, options.MinHeight = minWidth, minHeight
	if !kept {
		return options
	}
	options.Width, options.Height = max(minWidth, saved.Width), max(minHeight, saved.Height)
	options.InitialPosition, options.X, options.Y = application.WindowXY, saved.X, saved.Y
	if saved.Maximised {
		options.StartState = application.WindowStateMaximised
	}
	return options
}

// rect is an area of the desktop, in the units the window's place is in.
type rect struct{ X, Y, Width, Height int }

// reachable reports whether a window can be taken hold of: enough of its
// title bar lies on one of the screens. A screen that was unplugged since
// the last run leaves a window where no pointer gets to.
func reachable(w gui.Window, screens []rect) bool {
	const grip, bar = 120, 28
	for _, s := range screens {
		wide := min(w.X+w.Width, s.X+s.Width) - max(w.X, s.X)
		high := min(w.Y+bar, s.Y+s.Height) - max(w.Y, s.Y)
		if wide >= grip && high >= bar/2 {
			return true
		}
	}
	return false
}

// keepPlace remembers the window's place whenever it moves or changes
// size, and brings a window that cannot be reached back onto the screen.
func (s *shell) keepPlace() {
	var mu sync.Mutex
	var later *time.Timer
	moved := func(*application.WindowEvent) {
		// A drag is many events: the place is saved when it comes to rest.
		mu.Lock()
		defer mu.Unlock()
		if later != nil {
			later.Stop()
		}
		later = time.AfterFunc(400*time.Millisecond, s.savePlace)
	}
	s.window.OnWindowEvent(events.Common.WindowDidMove, moved)
	s.window.OnWindowEvent(events.Common.WindowDidResize, moved)
	// Linux tells of the two under names of its own.
	s.window.OnWindowEvent(events.Linux.WindowDidMove, moved)
	s.window.OnWindowEvent(events.Linux.WindowDidResize, moved)
	s.window.OnWindowEvent(events.Common.WindowMaximise, moved)
	s.window.OnWindowEvent(events.Common.WindowUnMaximise, moved)
	s.window.RegisterHook(events.Common.WindowClosing, func(*application.WindowEvent) { s.savePlace() })
	s.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) { go s.rescue() })
}

// savePlace writes down where the window is. A window that is minimised
// or full screen has no place of its own: the one from before stays.
func (s *shell) savePlace() {
	w := s.window
	if w.IsMinimised() || w.IsFullscreen() {
		return
	}
	// Windows and Linux keep the place a maximised window goes back to; on
	// a Mac a zoomed window is just a large one.
	if runtime.GOOS != "darwin" && w.IsMaximised() {
		if saved, kept := s.session.Window(); kept {
			saved.Maximised = true
			s.session.SetWindow(saved)
		}
		return
	}
	x, y := w.Position()
	width, height := w.Size()
	if width < minWidth/2 || height < minHeight/2 {
		return // the window is gone, or not there yet
	}
	s.session.SetWindow(gui.Window{X: x, Y: y, Width: width, Height: height})
}

// rescue centres the window if the place it was given is on no screen.
func (s *shell) rescue() {
	saved, kept := s.session.Window()
	if !kept {
		return
	}
	var screens []rect
	for _, screen := range s.app.Screen.GetAll() {
		screens = append(screens, rect{screen.Bounds.X, screen.Bounds.Y, screen.Bounds.Width, screen.Bounds.Height})
	}
	if len(screens) > 0 && !reachable(saved, screens) {
		s.window.Center()
	}
}
