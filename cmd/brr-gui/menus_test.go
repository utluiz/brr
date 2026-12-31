package main

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	"brr/platform"
)

// outline writes a menu on one line: "Open | Open With > [A | B] | - | Copy".
func outline(entries []entry) string {
	out := make([]string, len(entries))
	for i, e := range entries {
		switch {
		case e.label == "":
			out[i] = "-"
		case e.sub != nil:
			out[i] = e.label + " > [" + outline(e.sub) + "]"
		default:
			out[i] = e.label
		}
	}
	return strings.Join(out, " | ")
}

// press runs every entry of a menu, submenus included.
func press(t *testing.T, entries []entry) {
	t.Helper()
	for _, e := range entries {
		switch {
		case e.sub != nil:
			press(t, e.sub)
		case e.label != "":
			if err := e.do(); err != nil {
				t.Errorf("%s: %v", e.label, err)
			}
		}
	}
}

// recorder notes what the entries of a menu ask the system to do.
func recorder(apps ...platform.App) (fileTools, *[]string) {
	var calls []string
	note := func(what string) func([]string) error {
		return func(paths []string) error {
			calls = append(calls, what+" "+strings.Join(paths, ","))
			return nil
		}
	}
	return fileTools{
		open: note("open"), reveal: note("reveal"), look: note("look"), info: note("info"), chooseApp: note("choose"),
		copyFiles: func(paths []string, cut bool) error {
			calls = append(calls, fmt.Sprintf("copy cut=%v %s", cut, strings.Join(paths, ",")))
			return nil
		},
		copyText: func(text string) error {
			calls = append(calls, "text "+strings.ReplaceAll(text, "\n", "+"))
			return nil
		},
		apps: func(string) []platform.App { return apps },
		openWith: func(app string, paths []string) error {
			calls = append(calls, "with "+app+" "+strings.Join(paths, ","))
			return nil
		},
	}, &calls
}

func TestFileMenuOnAMac(t *testing.T) {
	tools, calls := recorder(platform.App{Name: "Preview", Path: "/Apps/Preview.app"}, platform.App{Name: "Pixel", Path: "/Apps/Pixel.app"})
	one := fileMenu("darwin", []string{"/p/a.jpg"}, false, tools)
	want := "Open | Open With > [Preview (default) | - | Pixel | - | Other…] | - | Show in Finder | Quick Look | Get Info | - | Copy | Copy Name | Copy Path"
	if got := outline(one); got != want {
		t.Errorf("one file:\n got %s\nwant %s", got, want)
	}
	press(t, one)
	wantCalls := "open /p/a.jpg; with /Apps/Preview.app /p/a.jpg; with /Apps/Pixel.app /p/a.jpg; choose /p/a.jpg; reveal /p/a.jpg; look /p/a.jpg; info /p/a.jpg; copy cut=false /p/a.jpg; text a.jpg; text /p/a.jpg"
	if got := strings.Join(*calls, "; "); got != wantCalls {
		t.Errorf("one file does:\n got %s\nwant %s", got, wantCalls)
	}

	// Several files: plurals, and the names and paths one a line.
	tools, calls = recorder()
	two := fileMenu("darwin", []string{"/p/a.jpg", "/p/b.jpg"}, false, tools)
	want = "Open | Open With > [Other…] | - | Show in Finder | Quick Look | Get Info | - | Copy | Copy Names | Copy Paths"
	if got := outline(two); got != want {
		t.Errorf("two files:\n got %s\nwant %s", got, want)
	}
	press(t, two)
	if got := strings.Join(*calls, "; "); !strings.HasSuffix(got, "text a.jpg+b.jpg; text /p/a.jpg+/p/b.jpg") {
		t.Errorf("two files copy: %s", got)
	}

	// A folder of the tree is shown, not opened in an app or previewed.
	tools, _ = recorder(platform.App{Name: "Finder", Path: "/Apps/Finder.app"})
	want = "Open | - | Show in Finder | Get Info | - | Copy | Copy Name | Copy Path"
	if got := outline(fileMenu("darwin", []string{"/p"}, true, tools)); got != want {
		t.Errorf("folder:\n got %s\nwant %s", got, want)
	}

	// A long list of apps is cut short.
	var many []platform.App
	for i := 0; i < 40; i++ {
		many = append(many, platform.App{Name: fmt.Sprint("App", i), Path: fmt.Sprint("/Apps/", i, ".app")})
	}
	tools, _ = recorder(many...)
	with := fileMenu("darwin", []string{"/p/a.jpg"}, false, tools)[1].sub
	if len(with) != maxApps+3 || with[len(with)-1].label != "Other…" {
		t.Errorf("open with has %d entries: %s", len(with), outline(with))
	}
}

func TestFileMenuOnWindows(t *testing.T) {
	tools, calls := recorder()
	one := fileMenu("windows", []string{`C:\p\a.jpg`}, false, tools)
	want := "Open | Open with… | Show in Explorer | - | Cut | Copy | Copy name | Copy as path | - | Properties"
	if got := outline(one); got != want {
		t.Errorf("one file:\n got %s\nwant %s", got, want)
	}
	press(t, one)
	if got := strings.Join(*calls, "; "); !strings.Contains(got, `copy cut=true C:\p\a.jpg; copy cut=false C:\p\a.jpg`) || !strings.Contains(got, `choose C:\p\a.jpg`) {
		t.Errorf("one file does: %s", got)
	}
	// The dialog to pick an app is for one file.
	want = "Open | Show in Explorer | - | Cut | Copy | Copy names | Copy as path | - | Properties"
	if got := outline(fileMenu("windows", []string{`C:\p\a.jpg`, `C:\p\b.jpg`}, false, tools)); got != want {
		t.Errorf("two files:\n got %s\nwant %s", got, want)
	}
	if got := outline(fileMenu("windows", []string{`C:\p`}, true, tools)); strings.Contains(got, "Open with") {
		t.Errorf("folder: %s", got)
	}
}

func TestFileMenuOnLinux(t *testing.T) {
	tools, calls := recorder()
	one := fileMenu("linux", []string{"/p/a.jpg"}, false, tools)
	want := "Open | Open With… | Show in File Manager | - | Cut | Copy | Copy Name | Copy Path | - | Properties"
	if got := outline(one); got != want {
		t.Errorf("one file:\n got %s\nwant %s", got, want)
	}
	press(t, one)
	wantCalls := "open /p/a.jpg; choose /p/a.jpg; reveal /p/a.jpg; copy cut=true /p/a.jpg; copy cut=false /p/a.jpg; text a.jpg; text /p/a.jpg; info /p/a.jpg"
	if got := strings.Join(*calls, "; "); got != wantCalls {
		t.Errorf("one file does:\n got %s\nwant %s", got, wantCalls)
	}
	// The desktop's window to pick an app is for one file.
	want = "Open | Show in File Manager | - | Cut | Copy | Copy Names | Copy Paths | - | Properties"
	if got := outline(fileMenu("linux", []string{"/p/a.jpg", "/p/b.jpg"}, false, tools)); got != want {
		t.Errorf("two files:\n got %s\nwant %s", got, want)
	}
	if got := outline(fileMenu("linux", []string{"/p"}, true, tools)); strings.Contains(got, "Open With") {
		t.Errorf("folder: %s", got)
	}
}

// One file gets the entry that lists what it holds inside, in the words of
// each system. Several files, a folder and a menu that the window gave no
// such list to do not.
func TestTheFileMenuListsTheTagsOfOneFile(t *testing.T) {
	plain, _ := recorder()
	tools, calls := recorder()
	tools.tags = func() error {
		*calls = append(*calls, "tags")
		return nil
	}
	for goos, want := range map[string]string{
		"darwin":  "Open | Open With > [Other…] | - | Show in Finder | Quick Look | Get Info | Show File Tags | - | Copy | Copy Name | Copy Path",
		"windows": "Open | Open with… | Show in Explorer | Show file tags | - | Cut | Copy | Copy name | Copy as path | - | Properties",
		"linux":   "Open | Open With… | Show in File Manager | Show File Tags | - | Cut | Copy | Copy Name | Copy Path | - | Properties",
	} {
		one := fileMenu(goos, []string{"/p/a.mp3"}, false, tools)
		if got := outline(one); got != want {
			t.Errorf("%s, one file:\n got %s\nwant %s", goos, got, want)
		}
		*calls = nil
		press(t, one)
		if got := strings.Join(*calls, "; "); !strings.Contains(got, "tags") {
			t.Errorf("%s, one file does: %s", goos, got)
		}
		for what, menu := range map[string][]entry{
			"two files": fileMenu(goos, []string{"/p/a.mp3", "/p/b.mp3"}, false, tools),
			"a folder":  fileMenu(goos, []string{"/p"}, true, tools),
			"no list":   fileMenu(goos, []string{"/p/a.mp3"}, false, plain),
		} {
			if got := outline(menu); strings.Contains(strings.ToLower(got), "tags") {
				t.Errorf("%s, %s: %s", goos, what, got)
			}
		}
	}
}

// In the list the menu also selects every item; a folder of the tree has
// nothing to select.
func TestSelectAllInTheMenuOfTheList(t *testing.T) {
	tools, _ := recorder()
	asked := 0
	selectAll := func() error { asked++; return nil }

	mac := withSelectAll("darwin", fileMenu("darwin", []string{"/p/a.jpg"}, false, tools), selectAll)
	if got := outline(mac); !strings.HasSuffix(got, " | Copy | Copy Name | Copy Path | - | Select All") {
		t.Errorf("on a Mac: %s", got)
	}
	// Properties stays the last entry, as in Explorer.
	windows := withSelectAll("windows", fileMenu("windows", []string{`C:\p\a.jpg`}, false, tools), selectAll)
	if got := outline(windows); !strings.HasSuffix(got, " | Copy as path | - | Select all | - | Properties") {
		t.Errorf("on Windows: %s", got)
	}
	// So it does in the file managers of Linux, which write it with capitals.
	linux := withSelectAll("linux", fileMenu("linux", []string{"/p/a.jpg"}, false, tools), selectAll)
	if got := outline(linux); !strings.HasSuffix(got, " | Copy Path | - | Select All | - | Properties") {
		t.Errorf("on Linux: %s", got)
	}
	for _, menu := range [][]entry{mac, windows, linux} {
		for _, e := range menu {
			if strings.EqualFold(e.label, "Select all") {
				_ = e.do()
			}
		}
	}
	if asked != 3 {
		t.Errorf("Select All was asked %d times, want 3", asked)
	}
	if got := outline(fileMenu("darwin", []string{"/p"}, true, tools)); strings.Contains(got, "Select") {
		t.Errorf("a folder of the tree: %s", got)
	}
}

// Windows writes a key next to an entry in words.
func TestKeysAsWindowsShowsThem(t *testing.T) {
	for key, want := range map[string]string{"A": "Ctrl+A", "Shift+A": "Ctrl+Shift+A", "Enter": "Ctrl+Enter", "0": "Ctrl+0", "plus": "Ctrl+Plus", "-": "Ctrl+Minus"} {
		if got := shown(key); got != want {
			t.Errorf("%s: got %s, want %s", key, got, want)
		}
	}
}

func TestSentence(t *testing.T) {
	for in, want := range map[string]string{"no such file": "No such file.", "Done.": "Done.", " ": "That did not work."} {
		if got := sentence(errors.New(in)); got != want {
			t.Errorf("%q: got %q, want %q", in, got, want)
		}
	}
}
