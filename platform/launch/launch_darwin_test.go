//go:build darwin

package launch

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestTheAppThatCameWithTheProgram(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "beside", Bundle), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name, self, path string
		want             []string
	}{
		{"the app beside the tool", filepath.Join(dir, "beside", "brr"), "/photos",
			[]string{"-a", filepath.Join(dir, "beside", Bundle), "/photos"}},
		{"the app the tool is inside of", "/Applications/brr.app/Contents/Helpers/brr", "/photos",
			[]string{"-a", "/Applications/brr.app", "/photos"}},
		{"no app with the tool: the one macOS knows by its name", filepath.Join(dir, "alone", "brr"), "/photos",
			[]string{"-a", "brr", "/photos"}},
		{"no folder: the app where it was", filepath.Join(dir, "alone", "brr"), "",
			[]string{"-a", "brr"}},
	} {
		if got := openArgs(c.self, c.path); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: open %q, want %q", c.name, got, c.want)
		}
	}
}

func TestStartAsksMacOSAndSaysWhatItAnswered(t *testing.T) {
	was := run
	defer func() { run = was }()
	var asked []string
	run = func(name string, args ...string) ([]byte, error) {
		asked = append([]string{name}, args...)
		return nil, nil
	}
	if err := start("/usr/local/bin/brr", "/photos"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"/usr/bin/open", "-a", "brr", "/photos"}; !reflect.DeepEqual(asked, want) {
		t.Errorf("ran %q, want %q", asked, want)
	}
	run = func(string, ...string) ([]byte, error) {
		return []byte("Unable to find application named 'brr'\n"), errors.New("exit status 1")
	}
	err := start("/usr/local/bin/brr", "/photos")
	if err == nil || err.Error() != "cannot open the app: Unable to find application named 'brr'" {
		t.Errorf("an app that is not there: %v", err)
	}
}

// Open asks macOS for the app of the program that asks, with the path as
// it was given, and for the app alone when no folder is named.
func TestOpenAsksMacOSForTheApp(t *testing.T) {
	was := run
	defer func() { run = was }()
	var asked [][]string
	run = func(name string, args ...string) ([]byte, error) {
		asked = append(asked, append([]string{name}, args...))
		return nil, nil
	}
	if err := Open("/photos of mine"); err != nil {
		t.Fatal(err)
	}
	if err := Open(""); err != nil {
		t.Fatal(err)
	}
	if len(asked) != 2 || len(asked[0]) != 4 {
		t.Fatalf("macOS was asked %q", asked)
	}
	if got := asked[0]; got[0] != "/usr/bin/open" || got[1] != "-a" || got[2] == "" || got[3] != "/photos of mine" {
		t.Errorf("with a folder, macOS was asked %q", got)
	}
	if want := asked[0][:3]; !reflect.DeepEqual(asked[1], want) {
		t.Errorf("with no folder, macOS was asked %q, want %q", asked[1], want)
	}
}

// A build folder holds the app's program beside the tool, and no app for
// macOS to open. The program is run with the folder as one word, whatever
// is in its name, and macOS is not asked for an app by its name: it would
// open whichever copy it knows of.
func TestStartRunsTheProgramBesideTheTool(t *testing.T) {
	was := run
	defer func() { run = was }()
	var asked [][]string
	run = func(name string, args ...string) ([]byte, error) {
		asked = append(asked, append([]string{name}, args...))
		return nil, nil
	}
	dir := t.TempDir()
	tool, program := filepath.Join(dir, "brr"), filepath.Join(dir, Program)
	// The stand-in for the app writes what it was started with, whole or not at all.
	said := program + ".said"
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > \"$0.new\" && mv \"$0.new\" \"$0.said\"\n"
	if err := os.WriteFile(program, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	startedWith := func() string {
		t.Helper()
		for range 400 {
			if got, err := os.ReadFile(said); err == nil {
				if err := os.Remove(said); err != nil {
					t.Fatal(err)
				}
				return strings.TrimSuffix(string(got), "\n")
			}
			time.Sleep(25 * time.Millisecond)
		}
		t.Fatal("the program beside the tool was not started")
		return ""
	}

	folder := filepath.Join(dir, "photos of mine", `it's "here"`)
	if err := start(tool, folder); err != nil {
		t.Fatal(err)
	}
	if got := startedWith(); got != folder {
		t.Errorf("the program was started with %q, want %q alone", got, folder)
	}
	if err := start(tool, ""); err != nil {
		t.Fatal(err)
	}
	if got := startedWith(); got != "" {
		t.Errorf("no folder named: the program was started with %q", got)
	}
	if len(asked) != 0 {
		t.Errorf("macOS was asked %q", asked)
	}

	// An app beside the tool is the one macOS opens, as Finder would.
	if err := os.MkdirAll(filepath.Join(dir, Bundle), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := start(tool, folder); err != nil {
		t.Fatal(err)
	}
	if want := []string{"/usr/bin/open", "-a", filepath.Join(dir, Bundle), folder}; len(asked) != 1 || !reflect.DeepEqual(asked[0], want) {
		t.Errorf("with an app beside the tool, macOS was asked %q, want %q", asked, want)
	}

	// A folder with the program's name is no program: macOS is asked for the app by its name.
	alone := t.TempDir()
	if err := os.MkdirAll(filepath.Join(alone, Program), 0o755); err != nil {
		t.Fatal(err)
	}
	asked = nil
	if err := start(filepath.Join(alone, "brr"), folder); err != nil {
		t.Fatal(err)
	}
	if want := []string{"/usr/bin/open", "-a", "brr", folder}; len(asked) != 1 || !reflect.DeepEqual(asked[0], want) {
		t.Errorf("with no program beside the tool, macOS was asked %q, want %q", asked, want)
	}

	// A program that cannot be run is said.
	if err := os.Chmod(program, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, Bundle)); err != nil {
		t.Fatal(err)
	}
	if err := start(tool, folder); err == nil || !strings.Contains(err.Error(), "cannot start the app") {
		t.Errorf("a program that cannot be run: %v", err)
	}
}
