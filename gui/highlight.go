package gui

import "brr/core"

// The list marks what changes in a name: what goes, what arrives, what is
// written another way and what moves. There are two ways to find that
// out: Highlight Changes of the View menu. The session keeps the choice
// with its other settings.
//
//   - By rule: the engine follows every character of a name through the
//     rules and says what each rule did to it (core/trace.go). The marks
//     are exact, and each one names its rule.
//   - By comparing names: the page compares the old name with the new one
//     (diff in frontend/panels.js). It sees only the two names, so it
//     marks what goes and what arrives, and where two names share letters
//     it has to guess.

// The ways there are. HighlightRules is the one a new session has, and is
// not written down.
const (
	HighlightRules   = ""
	HighlightCompare = "compare"
)

// Highlights lists the ways as a menu shows them.
var Highlights = []Choice{{HighlightRules, "By Rule"}, {HighlightCompare, "By Comparing Names"}}

// Highlight returns the way that is kept.
func (a *App) Highlight() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.highlight()
}

// highlight is the way that is kept. A settings file may say anything.
func (a *App) highlight() string {
	if a.settings.Highlight == HighlightCompare {
		return HighlightCompare
	}
	return HighlightRules
}

// SetHighlight keeps a way for this run and the next ones, and reports
// whether there is such a way. The caller has the list shown again.
func (a *App) SetHighlight(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if id != HighlightRules && id != HighlightCompare {
		return false
	}
	if id != a.highlight() {
		a.settings.Highlight = id
		a.saveSettings()
	}
	return true
}

// track has a preview follow the characters of the names, for the items
// the list can show, when the marks are made by rule.
func (a *App) track(in *core.Input) {
	in.Track, in.TrackLimit = a.highlight() == HighlightRules, maxItems
}
