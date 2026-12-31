//go:build windows

package launch

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/windows/registry"

	"brr/platform/clitool"
)

// ownVerb gives the test keys of its own in the registry, so that the
// entry of an app on this machine is left alone.
func ownVerb(t *testing.T) {
	t.Helper()
	was := verb
	verb = fmt.Sprintf("brr-test-%d", os.Getpid())
	t.Cleanup(func() {
		if err := Unregister(); err != nil {
			t.Errorf("the test's keys are still in the registry: %v", err)
		}
		verb = was
	})
}

// noEntry is for a test that looks for the app: the entry of Explorer's
// menu on this machine, if there is one, does not name it.
func noEntry(t *testing.T) { ownVerb(t) }

func TestExplorerEntry(t *testing.T) {
	ownVerb(t)
	if program, ok := Registered(); ok {
		t.Fatalf("an entry before any was made: %q", program)
	}
	program := `C:\Program Files\brr of mine\brr.exe`
	const label = "Open with the test" // the words the app gives: Explorer shows them as they are
	if err := Register(program, label); err != nil {
		t.Fatal(err)
	}
	if got, ok := Registered(); !ok || got != program {
		t.Errorf("Registered() = %q, %v, want %q", got, ok, program)
	}
	// What Explorer reads: the entry's name, and the command with the item's path.
	for _, c := range clicked {
		entry, err := registry.OpenKey(registry.CURRENT_USER, explorerKey(c.class), registry.QUERY_VALUE)
		if err != nil {
			t.Fatalf("%s: %v", c.class, err)
		}
		name, _, _ := entry.GetStringValue("")
		icon, _, _ := entry.GetStringValue("Icon")
		entry.Close()
		command, err := registry.OpenKey(registry.CURRENT_USER, explorerKey(c.class)+`\command`, registry.QUERY_VALUE)
		if err != nil {
			t.Fatalf("%s: %v", c.class, err)
		}
		line, _, _ := command.GetStringValue("")
		command.Close()
		if want := `"` + program + `" "` + c.path + `"`; name != label || icon != program || line != want {
			t.Errorf("%s: name %q, icon %q, command %q; want %q, %q, %q", c.class, name, icon, line, label, program, want)
		}
	}
	// Another program takes the entry over.
	if err := Register(`D:\brr.exe`, label); err != nil {
		t.Fatal(err)
	}
	if got, _ := Registered(); got != `D:\brr.exe` {
		t.Errorf("after another program registered: %q", got)
	}
	if err := Unregister(); err != nil {
		t.Fatal(err)
	}
	if program, ok := Registered(); ok {
		t.Errorf("an entry after it was taken out: %q", program)
	}
	for _, c := range clicked {
		if key, err := registry.OpenKey(registry.CURRENT_USER, explorerKey(c.class), registry.QUERY_VALUE); err == nil {
			key.Close()
			t.Errorf("%s: the key is still there", c.class)
		}
	}
	if err := Unregister(); err != nil {
		t.Errorf("taking out an entry that is not there: %v", err)
	}
}

func TestFindTheApp(t *testing.T) {
	ownVerb(t)
	dir := t.TempDir()
	program := func(folder, name string) string {
		path := filepath.Join(dir, folder, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, nil, 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	beside, menu, onPath := program("beside", Program+".exe"), program("menu", "brr.exe"), program("path", Program+".exe")
	alone := filepath.Join(dir, "alone", "brr.exe")

	t.Setenv("PATH", filepath.Join(dir, "empty"))
	if got, err := find(alone); err == nil {
		t.Errorf("no app: %q", got)
	}
	t.Setenv("PATH", filepath.Join(dir, "path"))
	if got, err := find(alone); err != nil || got != onPath {
		t.Errorf("the app on the PATH: %q, %v", got, err)
	}
	if err := Register(menu, "a test"); err != nil {
		t.Fatal(err)
	}
	if got, err := find(alone); err != nil || got != menu {
		t.Errorf("the app of Explorer's menu: %q, %v", got, err)
	}
	if got, err := find(filepath.Join(dir, "beside", "brr.exe")); err != nil || got != beside {
		t.Errorf("the app beside the tool: %q, %v", got, err)
	}
	// The app's download keeps the tool in a folder of its own, under the
	// app: that app comes before the one of the menu and the one on the PATH.
	brought := program("download", "brr.exe")
	if got, err := find(program(filepath.Join("download", clitool.InFolder), "brr.exe")); err != nil || got != brought {
		t.Errorf("the app that brought the tool: %q, %v", got, err)
	}
	// A folder of that name with no app above it is a folder like any other.
	if got, err := find(filepath.Join(dir, "alone", clitool.InFolder, "brr.exe")); err != nil || got != menu {
		t.Errorf("a tool in a folder named as the download's, with no app above: %q, %v", got, err)
	}
	// An entry whose program is gone does not stand in the way.
	if err := Register(filepath.Join(dir, "gone", "brr.exe"), "a test"); err != nil {
		t.Fatal(err)
	}
	if got, err := find(alone); err != nil || got != onPath {
		t.Errorf("an entry whose program is gone: %q, %v", got, err)
	}
}
