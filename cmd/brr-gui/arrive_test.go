package main

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestGiven(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	here, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	type start struct {
		name string
		args []string
		want string
	}
	starts := []start{
		{"nothing", nil, ""},
		{"an empty word", []string{""}, ""},
		{"only spaces", []string{"  "}, ""},
		{"a full path", []string{filepath.Join(dir, "photos")}, filepath.Join(dir, "photos")},
		{"a folder of the one the program was started in", []string{"photos"}, filepath.Join(here, "photos")},
		{"the folder the program was started in", []string{"."}, here},
		{"only the first of two", []string{"photos", "music"}, filepath.Join(here, "photos")},
	}
	if runtime.GOOS == "windows" {
		// What Windows makes of "D:\" in the command of Explorer's menu.
		root := filepath.VolumeName(here)
		starts = append(starts, start{"the root of a drive, from Explorer", []string{root + `"`}, root + `\`})
	} else {
		starts = append(starts, start{"a name that ends in a quote is that name", []string{`photos"`}, filepath.Join(here, `photos"`)})
	}
	for _, c := range starts {
		if got := given(c.args); got != c.want {
			t.Errorf("%s: given(%q) = %q, want %q", c.name, c.args, got, c.want)
		}
	}
}

// The rule itself is tried on every system: only Windows uses it.
func TestTheRootOfADriveFromExplorer(t *testing.T) {
	for _, c := range []struct{ name, path, want string }{
		{"the root of a drive", `D:"`, `D:\`},
		{"a folder is left as it is", `D:\photos`, `D:\photos`},
		{"a folder with spaces in its name", `C:\Users\me\My Photos`, `C:\Users\me\My Photos`},
		{"a share", `\\server\share\photos`, `\\server\share\photos`},
	} {
		if got := driveRoot(c.path); got != c.want {
			t.Errorf("%s: driveRoot(%q) = %q, want %q", c.name, c.path, got, c.want)
		}
	}
}

func TestFolderOf(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(file, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(dir, "gone")
	for _, c := range []struct{ name, path, want string }{
		{"a folder is itself", dir, dir},
		{"a file is the folder that holds it", file, dir},
		// The session says what is wrong with it, and stays where it is.
		{"a path that is not there is left as it is", gone, gone},
	} {
		if got := folderOf(c.path); got != c.want {
			t.Errorf("%s: folderOf(%q) = %q, want %q", c.name, c.path, got, c.want)
		}
	}
}

// A run from source and the app that is installed are two apps: the first
// does not hand its folder to the second and end.
func TestARunFromSourceIsAnotherApp(t *testing.T) {
	t.Setenv(instanceName, "") // as the app starts; and what the check sets is taken back
	was := version
	defer func() { version = was }()
	version = "dev"
	dev := instance()
	version = "1.2.3"
	released := instance()
	if released == dev || released == "" || dev == "" {
		t.Errorf("a run from source is %q, a release %q", dev, released)
	}
	// The check is a third: an app that is open is not a second start of it.
	forget := ownInstance()
	defer forget()
	if checked := instance(); checked == dev || checked == released || checked != os.Getenv(instanceName) {
		t.Errorf("the check is %q; a run from source is %q, a release %q", checked, dev, released)
	}
}
