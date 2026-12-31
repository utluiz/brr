//go:build !windows && !darwin

package clitool

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// The archive of Linux unpacked in the user's folder: the link goes in
// ~/.local/bin, which is made when it is not there, and the dialog gets
// the line for the shell while no terminal searches that folder.
func TestTheFolderOfLinux(t *testing.T) {
	home := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(home); err == nil {
		home = resolved
	}
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/bash")
	t.Setenv("PATH", "/usr/bin:/bin")
	app := file(t, filepath.Join(home, "Downloads", "brr-1.2.3-linux-x64", "brr-gui"), 0o755)
	path := file(t, filepath.Join(filepath.Dir(app), Name), 0o755)
	bin := filepath.Join(home, ".local", "bin")
	link := filepath.Join(bin, Name)

	found, ok := Beside(app)
	if !ok || found != path {
		t.Fatalf("beside the app: found %v at %q, want %q", ok, found, path)
	}
	tool := New(found)
	if tool.Bin != bin || tool.asAdmin != nil || tool.adrift != nil {
		t.Fatalf("%+v", tool)
	}
	line := Profile{Folder: bin, File: "~/.bashrc", Line: `export PATH="$HOME/.local/bin:$PATH"`}
	before := tool.Status()
	stands(t, "at first", before, Absent)
	if before.Place != link || before.Admin || before.Fixed || before.Searched || before.Profile == nil || *before.Profile != line ||
		before.ByHand != "mkdir -p "+bin+" && ln -sfn "+path+" "+link {
		t.Errorf("at first: %+v, %+v", before, before.Profile)
	}

	if err := tool.Install(""); err != nil {
		t.Fatal(err)
	}
	after := tool.Status()
	stands(t, "after Install", after, Ready)
	if target, err := os.Readlink(link); err != nil || target != path {
		t.Errorf("after Install the link leads to %q (%v)", target, err)
	}
	// The line is still shown: the folder is new to the user's terminals.
	if after.Searched || after.Profile == nil || *after.Profile != line {
		t.Errorf("after Install: %+v, %+v", after, after.Profile)
	}
	// A terminal that searches the folder needs no line.
	t.Setenv("PATH", bin+":/usr/bin:/bin")
	if got := tool.Status(); got.State != Ready || !got.Searched || got.Profile != nil {
		t.Errorf("with the folder on the path: %+v", got)
	}
	if err := tool.Remove(""); err != nil {
		t.Fatal(err)
	}
	stands(t, "after Remove", tool.Status(), Absent)
	if _, err := os.Stat(path); err != nil {
		t.Errorf("after Remove the tool is gone: %v", err)
	}

	// A package puts the tool beside the app in a folder that terminals
	// search: it is ready, and not the app's to link or to take away.
	packaged := file(t, filepath.Join(home, "usr", "bin", "brr-gui"), 0o755)
	file(t, filepath.Join(home, "usr", "bin", Name), 0o755)
	t.Setenv("PATH", filepath.Join(home, "usr", "bin")+":/bin")
	found, ok = Beside(packaged)
	if !ok {
		t.Fatal("the tool of a package was not found beside its app")
	}
	pkg := New(found)
	got := pkg.Status()
	stands(t, "a tool from a package", got, Ready)
	if !got.Fixed || got.Place != found || got.ByHand != "" || !got.Searched || got.Profile != nil {
		t.Errorf("a tool from a package: %+v", got)
	}
	if err := pkg.Install(""); err != nil {
		t.Errorf("Install of a tool from a package: %v", err)
	}
	if err := pkg.Remove(""); !errors.Is(err, ErrNotOurs) {
		t.Errorf("Remove of a tool from a package: %v", err)
	}
	if _, err := os.Lstat(link); err == nil {
		t.Error("a tool from a package got a link")
	}

	// A user without a folder of their own: the folder of the system.
	t.Setenv("HOME", "")
	if lost := New(path); lost.Bin != "/usr/local/bin" {
		t.Errorf("without a home folder the link goes in %s", lost.Bin)
	}
}
