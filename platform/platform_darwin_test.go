//go:build darwin

package platform

import (
	"bytes"
	"errors"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

const probe = "BRR_ICON_PROBE"

// TestIcon draws in a process of its own: without a window server AppKit
// ends the process, and that should skip the test, not end the run.
func TestIcon(t *testing.T) {
	if os.Getenv(probe) == "" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestIcon$")
		cmd.Env = append(os.Environ(), probe+"=1")
		out, err := cmd.CombinedOutput()
		if err != nil && (bytes.Contains(out, []byte("SystemAppearance")) || bytes.Contains(out, []byte("NSISIconImageRep"))) {
			t.Skip("AppKit cannot draw here: no window server")
		}
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return
	}
	seen := map[string][]byte{}
	for _, kind := range []struct {
		name   string
		ext    string
		folder bool
	}{{"folder", "", true}, {"text file", "txt", false}, {"unknown file", "zzqq", false}, {"no extension", "", false}} {
		data, err := Icon(kind.ext, kind.folder, 32)
		if err != nil {
			t.Fatalf("%s: %v", kind.name, err)
		}
		image, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatalf("%s: not a PNG: %v", kind.name, err)
		}
		if size := image.Bounds().Size(); size.X != 32 || size.Y != 32 {
			t.Errorf("%s: %v pixels, want 32 by 32", kind.name, size)
		}
		seen[kind.name] = data
	}
	if bytes.Equal(seen["folder"], seen["text file"]) {
		t.Error("a folder and a text file have the same icon")
	}
}

func TestApps(t *testing.T) {
	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	apps := Apps(path)
	if len(apps) == 0 {
		t.Skip("the system names no app for a text file here")
	}
	for _, app := range apps {
		if app.Name == "" || filepath.Ext(app.Path) != ".app" {
			t.Errorf("odd app: %+v", app)
		}
	}
}

func TestNothingToDo(t *testing.T) {
	for name, fn := range map[string]func([]string) error{"Reveal": Reveal, "Open": Open, "QuickLook": QuickLook, "Info": Info} {
		if err := fn(nil); err == nil {
			t.Errorf("%s of nothing reports no error", name)
		}
	}
	if err := CopyFiles([]string{"/x"}, true); !errors.Is(err, ErrUnsupported) {
		t.Errorf("cut: %v", err)
	}
}
