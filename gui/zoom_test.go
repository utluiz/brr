package gui

import (
	"net/http"
	"testing"
	"time"
)

func TestZoomSteps(t *testing.T) {
	for _, c := range []struct {
		now    float64
		change string
		want   float64
	}{
		{1, ZoomIn, 1.1}, {1.1, ZoomIn, 1.25}, {2, ZoomIn, 2},
		{1, ZoomOut, 0.9}, {0.5, ZoomOut, 0.5},
		{1.75, ZoomReset, 1}, {1, ZoomReset, 1},
		// A size from elsewhere, or one a web view gave back not quite exact.
		{1.2, ZoomIn, 1.25}, {1.2, ZoomOut, 1.1}, {1.2500001, ZoomIn, 1.5}, {1.0999999, ZoomOut, 1},
	} {
		if got := zoomStep(c.now, c.change); got != c.want {
			t.Errorf("%v %s: got %v, want %v", c.now, c.change, got, c.want)
		}
	}
}

func TestZoomLastsBetweenRuns(t *testing.T) {
	app, server, _, stateDir := session(t, "a.txt")

	// A plain browser zooms by itself: the page is told not to ask.
	var state State
	call(t, server, "/api/state", nil, &state)
	if status := call(t, server, "/api/zoom", map[string]any{"change": ZoomIn}, nil); state.Zooms || status != http.StatusNotImplemented {
		t.Fatalf("without a window: zooms is %v, asking answers %d", state.Zooms, status)
	}

	shown := make(chan float64, 8)
	app.ShowZoom = func() { shown <- app.Zoom() }
	call(t, server, "/api/state", nil, &state)
	if !state.Zooms {
		t.Fatal("with a window, the page is not told that it zooms")
	}
	ask := func(change string, want float64) {
		t.Helper()
		var reply struct{ Zoom float64 }
		if status := call(t, server, "/api/zoom", map[string]any{"change": change}, &reply); status != http.StatusOK || reply.Zoom != want {
			t.Fatalf("%s: status %d, zoom %v, want %v", change, status, reply.Zoom, want)
		}
		select {
		case got := <-shown:
			if got != want {
				t.Fatalf("%s: the window was shown %v, want %v", change, got, want)
			}
		case <-time.After(2 * time.Second):
			t.Fatalf("%s: the window was not told", change)
		}
	}
	ask(ZoomIn, 1.1)
	ask(ZoomIn, 1.25)
	if status := call(t, server, "/api/zoom", map[string]any{"change": "huge"}, nil); status != http.StatusBadRequest {
		t.Errorf("an unknown change answers %d", status)
	}
	if got := New(stateDir).Zoom(); got != 1.25 {
		t.Errorf("the next run starts at %v, want 1.25", got)
	}

	ask(ZoomOut, 1.1)
	ask(ZoomReset, 1)
	if got := New(stateDir).Zoom(); got != 1 {
		t.Errorf("after a reset the next run starts at %v", got)
	}
	// The menu changes the size without a page.
	if got := app.ChangeZoom(ZoomOut); got != 0.9 || New(stateDir).Zoom() != 0.9 {
		t.Errorf("zoom out gives %v, and the next run starts at %v", got, New(stateDir).Zoom())
	}
}

// A settings file may say anything: the size stays one the window can show.
func TestZoomThatCannotBeTrusted(t *testing.T) {
	app, _, _, _ := session(t)
	for kept, want := range map[float64]float64{0: 1, -3: 0.5, 0.01: 0.5, 40: 2, 1.3: 1.3} {
		app.settings.Zoom = kept
		if got := app.Zoom(); got != want {
			t.Errorf("kept %v: got %v, want %v", kept, got, want)
		}
	}
}
