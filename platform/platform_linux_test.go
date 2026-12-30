//go:build linux

package platform

import (
	"bytes"
	"errors"
	"image/png"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"testing"

	"github.com/ebitengine/purego"
	"github.com/godbus/dbus/v5"
)

// display starts GTK on the thread of the test, as the window does in the
// app. A machine with no screen and no GTK skips the test.
func display(t *testing.T) {
	t.Helper()
	runtime.LockOSThread()
	t.Cleanup(runtime.UnlockOSThread)
	lib, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		t.Skip("GTK 4 is not installed")
	}
	var start func() int32
	purego.RegisterLibFunc(&start, lib, "gtk_init_check")
	if start() == 0 {
		t.Skip("no screen: run under xvfb-run")
	}
}

// TestOnTheScreen is one test, because GTK belongs to the thread that
// started it.
func TestOnTheScreen(t *testing.T) {
	display(t)
	for _, cut := range []bool{false, true} {
		if err := CopyFiles([]string{"/tmp/a b.txt", "/tmp/c.txt"}, cut); err != nil {
			t.Errorf("CopyFiles, cut %v: %v", cut, err)
		}
	}
	seen := map[string][]byte{}
	for _, kind := range []struct {
		name   string
		ext    string
		folder bool
	}{{"folder", "", true}, {"text file", "txt", false}, {"unknown file", "zzqq", false}, {"no extension", "", false}} {
		data, err := Icon(kind.ext, kind.folder, 32)
		if errors.Is(err, ErrUnsupported) {
			t.Skipf("%s: the icon theme has no icon in colour (is adwaita-icon-theme installed?)", kind.name)
		}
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

func TestNothingToDo(t *testing.T) {
	for name, fn := range map[string]func([]string) error{"Reveal": Reveal, "Open": Open, "Info": Info} {
		if err := fn(nil); err == nil {
			t.Errorf("%s of nothing reports no error", name)
		}
	}
	if err := CopyFiles(nil, false); err == nil {
		t.Error("CopyFiles of nothing reports no error")
	}
	if err := QuickLook([]string{"/x"}); !errors.Is(err, ErrUnsupported) {
		t.Errorf("QuickLook: %v", err)
	}
	if err := ChooseApp(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Error("ChooseApp of a missing file reports no error")
	}
}

func TestFileURI(t *testing.T) {
	if got, want := fileURI("/tmp/a b/á#1?.txt"), "file:///tmp/a%20b/%C3%A1%231%3F.txt"; got != want {
		t.Errorf("fileURI: %s, want %s", got, want)
	}
}

// asked is what a stand-in for the file manager or the portal was asked.
type asked struct {
	method string
	uris   []string
	ask    bool
	text   string
}

type fileManagerStandIn struct{ calls chan asked }

func (f fileManagerStandIn) ShowItems(uris []string, startup string) *dbus.Error {
	f.calls <- asked{method: "ShowItems", uris: uris}
	return nil
}

func (f fileManagerStandIn) ShowItemProperties(uris []string, startup string) *dbus.Error {
	f.calls <- asked{method: "ShowItemProperties", uris: uris}
	return nil
}

type portalStandIn struct{ calls chan asked }

func (p portalStandIn) OpenFile(parent string, fd dbus.UnixFD, options map[string]dbus.Variant) (dbus.ObjectPath, *dbus.Error) {
	ask, _ := options["ask"].Value().(bool)
	// The descriptor is the caller's file: what is read from it is its text.
	file := os.NewFile(uintptr(fd), "sent")
	defer file.Close()
	text := make([]byte, 16)
	n, _ := file.ReadAt(text, 0)
	p.calls <- asked{method: "OpenFile", ask: ask, text: string(text[:n])}
	return "/org/freedesktop/portal/desktop/request/1", nil
}

// standIn answers for a name on the session bus. A machine with no bus,
// or with a desktop that holds the name, skips the test.
func standIn(t *testing.T, name string, path dbus.ObjectPath, iface string, service any) {
	t.Helper()
	bus, err := dbus.SessionBus()
	if err != nil {
		t.Skip("no session bus: run under dbus-run-session")
	}
	reply, err := bus.RequestName(name, dbus.NameFlagDoNotQueue)
	if err != nil || reply != dbus.RequestNameReplyPrimaryOwner {
		t.Skipf("%s is taken by the desktop", name)
	}
	t.Cleanup(func() { _, _ = bus.ReleaseName(name) })
	if err := bus.Export(service, path, iface); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = bus.Export(nil, path, iface) })
}

func TestTheFileManagerIsAsked(t *testing.T) {
	calls := make(chan asked, 4)
	standIn(t, "org.freedesktop.FileManager1", "/org/freedesktop/FileManager1", "org.freedesktop.FileManager1", fileManagerStandIn{calls})
	paths := []string{"/tmp/a b.txt", "/tmp/c.txt"}
	want := []string{"file:///tmp/a%20b.txt", "file:///tmp/c.txt"}
	for method, fn := range map[string]func([]string) error{"ShowItems": Reveal, "ShowItemProperties": Info} {
		if err := fn(paths); err != nil {
			t.Fatalf("%s: %v", method, err)
		}
		if got := <-calls; got.method != method || !reflect.DeepEqual(got.uris, want) {
			t.Errorf("%s: the file manager was asked %+v", method, got)
		}
	}
}

func TestThePortalIsAskedToChooseAnApp(t *testing.T) {
	calls := make(chan asked, 1)
	standIn(t, "org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop", "org.freedesktop.portal.OpenURI", portalStandIn{calls})
	path := filepath.Join(t.TempDir(), "note.txt")
	if err := os.WriteFile(path, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := ChooseApp(path); err != nil {
		t.Fatal(err)
	}
	if got := <-calls; !got.ask || got.text != "hello" {
		t.Errorf("the portal was asked %+v", got)
	}
}
