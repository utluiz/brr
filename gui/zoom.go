package gui

// The window can show the pages larger or smaller, as a browser does. The
// session keeps the size with its other settings; the shell gives it to its
// web view. A plain browser zooms by itself and never asks.

// zoomLevels are the sizes a step goes through: a browser's.
var zoomLevels = []float64{0.5, 0.67, 0.75, 0.8, 0.9, 1, 1.1, 1.25, 1.5, 1.75, 2}

// The changes of size a page or a menu can ask for.
const (
	ZoomIn    = "in"
	ZoomOut   = "out"
	ZoomReset = "reset"
)

// zoomStep returns the size after a change: the next larger one, the next
// smaller one, or the actual size.
func zoomStep(now float64, change string) float64 {
	const close = 0.001 // a size read back from a web view is not exact
	switch change {
	case ZoomIn:
		for _, level := range zoomLevels {
			if level > now+close {
				return level
			}
		}
		return zoomLevels[len(zoomLevels)-1]
	case ZoomOut:
		for i := len(zoomLevels) - 1; i >= 0; i-- {
			if zoomLevels[i] < now-close {
				return zoomLevels[i]
			}
		}
		return zoomLevels[0]
	}
	return 1
}

// Zoom returns how large the pages are shown: 1 is their actual size.
func (a *App) Zoom() float64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.zoom()
}

// zoom is the size that is kept, within the sizes there are. A settings
// file may say anything.
func (a *App) zoom() float64 {
	if a.settings.Zoom == 0 {
		return 1
	}
	return min(zoomLevels[len(zoomLevels)-1], max(zoomLevels[0], a.settings.Zoom))
}

// ChangeZoom makes the pages larger, smaller or their actual size, keeps
// that for the next run, and returns the new size. The caller shows it.
func (a *App) ChangeZoom(change string) float64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.changeZoom(change)
}

func (a *App) changeZoom(change string) float64 {
	now := a.zoom()
	level := zoomStep(now, change)
	if level != now {
		a.settings.Zoom = level
		if level == 1 {
			a.settings.Zoom = 0 // the actual size is not written down
		}
		a.saveSettings()
	}
	return level
}
