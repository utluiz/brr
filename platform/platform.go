// Package platform asks the operating system for what only it knows about
// files: their icons, the apps that open them, its file manager and its
// clipboard, and the text printed in a picture. Nothing here renames. The
// GUI shell uses it for the file list and its menus; the engine and the
// CLI do not import it.
package platform

import "errors"

// ErrUnsupported is returned where a system has no such thing.
var ErrUnsupported = errors.New("not available on this system")

// App is an app that can open a file.
type App struct {
	Name string
	Path string
}

// TextLine is a line of text read in a picture, and where it is: its
// place and its size are parts of the picture's width and height, from 0
// to 1, counted from the top left corner.
type TextLine struct {
	Text string  `json:"text"`
	X    float64 `json:"x"`
	Y    float64 `json:"y"`
	W    float64 `json:"w"`
	H    float64 `json:"h"`
}

// Part is a part of a picture, in the same measure.
type Part struct{ X, Y, W, H float64 }

// Text is what ReadText read in a picture: the picture's size in pixels,
// and the lines of each part that was asked for, placed in the whole
// picture.
type Text struct {
	Width  int          `json:"width"`
	Height int          `json:"height"`
	Parts  [][]TextLine `json:"parts"`
}

func none(paths []string) error {
	if len(paths) == 0 {
		return errors.New("no files given")
	}
	return nil
}
