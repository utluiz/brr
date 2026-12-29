//go:build windows

package platform

import (
	"bytes"
	"image/png"
	"testing"
)

func TestIcon(t *testing.T) {
	for _, kind := range []struct {
		name   string
		ext    string
		folder bool
	}{{"folder", "", true}, {"text file", "txt", false}, {"no extension", "", false}} {
		data, err := Icon(kind.ext, kind.folder, 32)
		if err != nil {
			t.Fatalf("%s: %v", kind.name, err)
		}
		image, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s: not a PNG: %v", kind.name, err)
		}
		if size := image.Bounds().Size(); size.X < 16 || size.X != size.Y {
			t.Errorf("%s: %v pixels", kind.name, size)
		}
	}
}

func TestNothingToDo(t *testing.T) {
	for name, fn := range map[string]func([]string) error{"Reveal": Reveal, "Open": Open, "Info": Info} {
		if err := fn(nil); err == nil {
			t.Errorf("%s of nothing reports no error", name)
		}
	}
}
