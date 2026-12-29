package main

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/application"

	"brr/gui"
)

func TestPlaced(t *testing.T) {
	fresh := placed(application.WebviewWindowOptions{Title: "brr"}, gui.Window{}, false)
	if fresh.Width != defaultWidth || fresh.Height != defaultHeight || fresh.InitialPosition != application.WindowCentered || fresh.Title != "brr" {
		t.Errorf("first run: %+v", fresh)
	}
	back := placed(application.WebviewWindowOptions{}, gui.Window{X: -300, Y: 40, Width: 1500, Height: 900}, true)
	if back.Width != 1500 || back.Height != 900 || back.X != -300 || back.Y != 40 || back.InitialPosition != application.WindowXY || back.StartState != application.WindowStateNormal {
		t.Errorf("as it was left: %+v", back)
	}
	// A size from a settings file that someone edited stays usable.
	small := placed(application.WebviewWindowOptions{}, gui.Window{Width: 10, Height: 10, Maximised: true}, true)
	if small.Width != minWidth || small.Height != minHeight || small.StartState != application.WindowStateMaximised {
		t.Errorf("too small: %+v", small)
	}
}

func TestReachable(t *testing.T) {
	laptop := rect{0, 0, 1512, 982}
	left := rect{-1920, -200, 1920, 1080} // a second screen to the left, a little higher
	window := func(x, y int) gui.Window { return gui.Window{X: x, Y: y, Width: 1340, Height: 940} }
	for _, c := range []struct {
		name    string
		window  gui.Window
		screens []rect
		want    bool
	}{
		{"on the screen", window(80, 40), []rect{laptop}, true},
		{"half off the right edge", window(1000, 40), []rect{laptop}, true},
		{"a sliver at the right edge", window(1480, 40), []rect{laptop}, false},
		{"title bar above the screen", window(80, -60), []rect{laptop}, false},
		{"below the screen", window(80, 990), []rect{laptop}, false},
		{"on the second screen", window(-1800, -100), []rect{laptop, left}, true},
		{"on a second screen that is gone", window(-1800, -100), []rect{laptop}, false},
		{"no screens known", window(80, 40), nil, false},
	} {
		if got := reachable(c.window, c.screens); got != c.want {
			t.Errorf("%s: reachable = %v, want %v", c.name, got, c.want)
		}
	}
}
