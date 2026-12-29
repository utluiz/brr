package gui

import "brr/core"

// Tagline is the title of the window and the first line of the About screen.
const Tagline = "Bulk renaming goes " + core.ProgramName

// standsFor is what the letters of the name stand for.
const standsFor = "Bulk Rename Repeat"

// About is what the About screen shows of the program itself. The shell
// sets it: only the program knows how it was built.
type About struct {
	Version string // as in the VERSION file
	Built   string // when the program was built, in UTC, as 2026-12-28T14:03:07Z; empty if not known
}

// aboutReply is the answer to /api/about. The logo is the page /logo.svg.
type aboutReply struct {
	Name      string `json:"name"`
	Tagline   string `json:"tagline"`
	StandsFor string `json:"stands_for"`
	Version   string `json:"version"`
	Built     string `json:"built"`
}

func (a *App) about() aboutReply {
	return aboutReply{Name: core.ProgramName, Tagline: Tagline, StandsFor: standsFor, Version: a.About.Version, Built: a.About.Built}
}
