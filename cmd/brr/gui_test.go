package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// appOpened puts a stand-in in the place of the app's start, and returns
// what it was asked to open: nothing as long as it was not asked.
func appOpened(t *testing.T, fails error) *[]string {
	t.Helper()
	var asked []string
	was := openApp
	openApp = func(path string) error {
		asked = append(asked, path)
		return fails
	}
	t.Cleanup(func() { openApp = was })
	return &asked
}

// same reports whether two paths are one place: a temporary folder has
// two names on a Mac.
func same(t *testing.T, a, b string) bool {
	t.Helper()
	left, err := filepath.EvalSymlinks(a)
	must(t, err)
	right, err := filepath.EvalSymlinks(b)
	must(t, err)
	return left == right
}

func TestGuiOpensTheAppOnAFolder(t *testing.T) {
	dir := folder(t, "notes.txt")
	must(t, os.Mkdir(filepath.Join(dir, "photos"), 0o755))
	for _, c := range []struct {
		name string
		args []string
		want string
	}{
		{"no folder named: the one the shell is in", []string{"gui"}, dir},
		{"the shell's folder, by its dot", []string{"gui", "."}, dir},
		{"a folder in it", []string{"gui", "photos"}, filepath.Join(dir, "photos")},
		{"a folder by its full path", []string{"gui", filepath.Join(dir, "photos")}, filepath.Join(dir, "photos")},
		// The app shows the folder that holds a file: the path goes to it as it is.
		{"a file", []string{"gui", "notes.txt"}, filepath.Join(dir, "notes.txt")},
	} {
		asked := appOpened(t, nil)
		code, out, errOut := cli(t, dir, "", c.args...)
		if code != exitOK || out != "" || errOut != "" {
			t.Errorf("%s: exit %d, printed %q and %q", c.name, code, out, errOut)
		}
		if len(*asked) != 1 || !filepath.IsAbs((*asked)[0]) || !same(t, (*asked)[0], c.want) {
			t.Errorf("%s: the app was asked for %v, want %s", c.name, *asked, c.want)
		}
	}
}

func TestGuiRefusesWhatItCannotOpen(t *testing.T) {
	dir := folder(t, "notes.txt")
	for _, c := range []struct {
		name string
		args []string
		says string
	}{
		{"a folder that is not there", []string{"gui", "nowhere"}, "there is no folder "},
		{"two folders", []string{"gui", ".", "notes.txt"}, "takes one folder, not 2"},
	} {
		asked := appOpened(t, nil)
		code, _, errOut := cli(t, dir, "", c.args...)
		if code != exitUsage || !strings.Contains(errOut, c.says) {
			t.Errorf("%s: exit %d, said %q", c.name, code, errOut)
		}
		if len(*asked) != 0 {
			t.Errorf("%s: the app was started all the same, on %v", c.name, *asked)
		}
	}
}

func TestGuiSaysWhyTheAppDidNotStart(t *testing.T) {
	dir := folder(t)
	appOpened(t, errors.New("the app was not found"))
	code, _, errOut := cli(t, dir, "", "gui")
	if code != exitFailed || errOut != "error: the app was not found\n" {
		t.Errorf("exit %d, said %q", code, errOut)
	}
}

func TestHelpNamesGui(t *testing.T) {
	_, out, _ := cli(t, t.TempDir(), "", "help")
	if !strings.Contains(out, "brr gui [FOLDER]") {
		t.Errorf("help does not name the gui command:\n%s", out)
	}
}
