package main

import (
	"strings"

	"brr/gui"
)

// explorerEntry is the app's entry in the right-click menu of Windows
// Explorer, as the File menu turns it on and off: explorer_windows.go. What
// reads and writes the registry is given, so the rule is tried on every
// system.
type explorerEntry struct {
	self       string                            // this very program
	registered func() (program string, ok bool)  // the program that Explorer's entry starts
	register   func(program, label string) error // puts the entry in, or makes it start another program
	unregister func() error                      // takes the entry out
	languages  func() []string                   // the system's languages, the most wanted first
}

// shown reports whether Explorer's menu starts this very program. A copy
// of the app in another folder is not it: the File menu shows the entry
// unmarked there, and choosing it makes Explorer's menu start that copy.
func (e explorerEntry) shown() bool {
	program, ok := e.registered()
	return ok && strings.EqualFold(program, e.self) // Windows takes the letters of a path in either case
}

// toggle takes the entry out when it is shown, and puts it in when it is
// not. It reports what the registry holds then, whatever was asked.
func (e explorerEntry) toggle() bool {
	if e.shown() {
		_ = e.unregister()
	} else {
		// Explorer shows the words it is given, as they are: those of the
		// system's language, not of one chosen in the app. They are the
		// ones of the day the entry was added.
		_ = e.register(e.self, gui.Entry(gui.LanguageFor(e.languages())))
	}
	return e.shown()
}
