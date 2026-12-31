package clitool

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// file writes a program that does nothing, and the folders it is in.
func file(t *testing.T, path string, mode os.FileMode) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(filepath.Base(path)+" in "+filepath.Dir(path)), mode); err != nil {
		t.Fatal(err)
	}
	return path
}

// The tool is found where each download keeps it, and is never the app.
// The names of Windows are tried on every system; those of a Mac and of
// Linux where a file can be marked as a program.
func TestTheToolBesideTheApp(t *testing.T) {
	dir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	systems := []string{"windows"}
	if runtime.GOOS != "windows" {
		systems = append(systems, runtime.GOOS)
	}
	for _, goos := range systems {
		exe := ""
		if goos == "windows" {
			exe = ".exe"
		}
		in := func(parts ...string) string { return filepath.Join(append([]string{dir, goos}, parts...)...) }
		for _, c := range []struct {
			what, app, tool string
		}{
			{"a Mac's app", in("mac", "brr.app", "Contents", "MacOS", "brr"+exe), in("mac", "brr.app", "Contents", "Helpers", "brr"+exe)},
			{"the Windows download", in("windows", "brr"+exe), in("windows", "bin", "brr"+exe)},
			{"a Linux package, a build folder", in("linux", "brr-gui"+exe), in("linux", "brr"+exe)},
		} {
			file(t, c.app, 0o755)
			if got, found := beside(c.app, goos); found {
				t.Errorf("%s, named as %s does, without a tool: found %q", c.what, goos, got)
			}
			file(t, c.tool, 0o755)
			if got, found := beside(c.app, goos); !found || got != c.tool {
				t.Errorf("%s, named as %s does: found %v at %q, want %q", c.what, goos, found, got, c.tool)
			}
		}
		// An app that is alone in its folder is not its own tool.
		alone := file(t, in("alone", "brr"+exe), 0o755)
		if got, found := beside(alone, goos); found {
			t.Errorf("an app named as the tool, as %s does: found %q", goos, got)
		}
		// A folder with the tool's name is no tool.
		app := file(t, in("folder", "brr-gui"+exe), 0o755)
		if err := os.MkdirAll(in("folder", "brr"+exe), 0o755); err != nil {
			t.Fatal(err)
		}
		if got, found := beside(app, goos); found {
			t.Errorf("a folder named as the tool, as %s does: found %q", goos, got)
		}
		if got, found := beside(in("nowhere", "brr-gui"+exe), goos); found {
			t.Errorf("an app that is not there: found %q", got)
		}
	}

	// On Windows the tool is not looked for under the name it has elsewhere,
	// nor elsewhere under the name it has on Windows.
	app := file(t, filepath.Join(dir, "names", "app"), 0o755)
	file(t, filepath.Join(dir, "names", "brr"), 0o755)
	if got, found := beside(app, "windows"); found {
		t.Errorf("on Windows, a tool without .exe: found %q", got)
	}
	other := file(t, filepath.Join(dir, "names.exe", "app"), 0o755)
	file(t, filepath.Join(dir, "names.exe", "brr.exe"), 0o755)
	if got, found := beside(other, "linux"); found {
		t.Errorf("on Linux, a tool with .exe: found %q", got)
	}

	// This system, as the app asks.
	exe := map[bool]string{true: ".exe"}[runtime.GOOS == "windows"]
	own, tool := file(t, filepath.Join(dir, "own", "brr-gui"+exe), 0o755), file(t, filepath.Join(dir, "own", "brr"+exe), 0o755)
	if got, found := Beside(own); !found || got != tool {
		t.Errorf("on this system: found %v at %q, want %q", found, got, tool)
	}
	if runtime.GOOS != "windows" {
		// A file that cannot be run is no tool.
		app := file(t, filepath.Join(dir, "text", "brr-gui"), 0o755)
		file(t, filepath.Join(dir, "text", "brr"), 0o644)
		if got, found := Beside(app); found {
			t.Errorf("a file that cannot be run: found %q", got)
		}
		// The app is found through a link to it.
		link := filepath.Join(dir, "link-to-the-app")
		if err := os.Symlink(own, link); err != nil {
			t.Fatal(err)
		}
		if got, found := Beside(link); !found || got != tool {
			t.Errorf("through a link: found %v at %q", found, got)
		}
	}
}

func TestAWordForTheShell(t *testing.T) {
	for word, want := range map[string]string{
		"/usr/local/bin/brr":                         "/usr/local/bin/brr",
		"/Applications/brr.app/Contents/Helpers/brr": "/Applications/brr.app/Contents/Helpers/brr",
		"/Users/ana maria/Apps/brr":                  "'/Users/ana maria/Apps/brr'",
		"/tmp/it's here/brr":                         `'/tmp/it'\''s here/brr'`,
		"/tmp/$HOME/brr":                             "'/tmp/$HOME/brr'",
		"":                                           "''",
	} {
		if got := quote(word); got != want {
			t.Errorf("quote(%q) = %s, want %s", word, got, want)
		}
	}
}

// Each shell has its own file, and its own way to name a folder to search.
func TestTheLineForTheShellsFile(t *testing.T) {
	home := filepath.FromSlash("/home/ana")
	bin := filepath.Join(home, ".local", "bin")
	for _, c := range []struct{ shell, folder, file, line string }{
		{"/bin/bash", bin, "~/.bashrc", `export PATH="$HOME/.local/bin:$PATH"`},
		{"/usr/bin/zsh", bin, "~/.zshrc", `export PATH="$HOME/.local/bin:$PATH"`},
		{"/usr/bin/fish", bin, "~/.config/fish/config.fish", `fish_add_path "$HOME/.local/bin"`},
		{"/bin/dash", bin, "~/.profile", `export PATH="$HOME/.local/bin:$PATH"`},
		{"", bin, "~/.profile", `export PATH="$HOME/.local/bin:$PATH"`},
		{"/bin/zsh", "/usr/local/bin", "~/.zshrc", `export PATH="/usr/local/bin:$PATH"`},
		{"/bin/zsh", home + "-other/bin", "~/.zshrc", `export PATH="` + home + `-other/bin:$PATH"`},
	} {
		if got := profileFor(c.shell, home, c.folder); got.Folder != c.folder || got.File != c.file || got.Line != c.line {
			t.Errorf("%s, %s: add %q to %s; want %q to %s", c.shell, c.folder, got.Line, got.File, c.line, c.file)
		}
	}
}
