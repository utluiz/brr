package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// under lists everything below dir, folders with a / at the end.
func under(t *testing.T, dir string) string {
	t.Helper()
	var out []string
	must(t, filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || path == dir {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			rel += "/"
		}
		out = append(out, rel)
		return nil
	}))
	return strings.Join(out, " ")
}

// plant makes files below dir, and the folders they need.
func plant(t *testing.T, dir string, paths ...string) {
	t.Helper()
	for _, p := range paths {
		full := filepath.Join(dir, filepath.FromSlash(p))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(p), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// A folder and everything in it, renamed in one command and put back by
// the next: the program reaches every item though the folders above it
// change their names in the same run.
func TestRecursiveRenameAndUndoOnDisk(t *testing.T) {
	dir := folder(t)
	plant(t, dir, "album/01.mp3", "album/art/cover.jpg", "notes.txt")
	before := under(t, dir)

	code, out, errOut := cli(t, dir, "", "--add-prefix", "x_", "--in", ".", "--recursive", "--apply")
	if code != exitOK || !strings.Contains(out, "Renamed 5 items") {
		t.Fatalf("exit %d\n%s%s", code, out, errOut)
	}
	if got, want := under(t, dir), "x_album/ x_album/x_01.mp3 x_album/x_art/ x_album/x_art/x_cover.jpg x_notes.txt"; got != want {
		t.Fatalf("after the rename: %s\nwant:             %s", got, want)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "x_album", "x_art", "x_cover.jpg")); string(data) != "album/art/cover.jpg" {
		t.Errorf("x_cover.jpg holds %q", data)
	}
	code, out, errOut = cli(t, dir, "", "undo")
	if code != exitOK || !strings.Contains(out, "Put back 5 names") {
		t.Fatalf("undo: exit %d\n%s%s", code, out, errOut)
	}
	if got := under(t, dir); got != before {
		t.Errorf("after undo: %s\nwant:       %s", got, before)
	}
}

// Files named one by one, in different folders, and a folder named next
// to a file that is in it.
func TestFilesOfSeveralFoldersInOneCommand(t *testing.T) {
	dir := folder(t)
	plant(t, dir, "a/one.txt", "a/two.txt", "b/one.txt", "c.txt")
	code, out, errOut := cli(t, dir, "", "--add-suffix", "_v2", "--apply", "--", "a/one.txt", "b/one.txt", "c.txt", "a")
	if code != exitOK || !strings.Contains(out, "Renamed 4 items") {
		t.Fatalf("exit %d\n%s%s", code, out, errOut)
	}
	if got, want := under(t, dir), "a_v2/ a_v2/one_v2.txt a_v2/two.txt b/ b/one_v2.txt c_v2.txt"; got != want {
		t.Fatalf("after the rename: %s\nwant:             %s", got, want)
	}
	if code, _, errOut := cli(t, dir, "", "undo"); code != exitOK {
		t.Fatalf("undo: exit %d\n%s", code, errOut)
	}
	if got, want := under(t, dir), "a/ a/one.txt a/two.txt b/ b/one.txt c.txt"; got != want {
		t.Errorf("after undo: %s\nwant:       %s", got, want)
	}
}

// A file that the system will not let go stops the command: the exit code
// says that it failed, the message names the file, and the files renamed
// before it have their old names again.
func TestACommandThatTheSystemRefusesChangesNothing(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder that the system protects from this user")
	}
	dir := folder(t)
	plant(t, dir, "open/a.txt", "open/b.txt", "shut/c.txt")
	shut := filepath.Join(dir, "shut")
	must(t, os.Chmod(shut, 0o555))
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
	before := under(t, dir)

	code, out, errOut := cli(t, dir, "", "--add-prefix", "x_", "--apply", "--", "open/a.txt", "open/b.txt", "shut/c.txt")
	if code == exitOK || !strings.Contains(out+errOut, "c.txt") || !strings.Contains(out+errOut, "permission") {
		t.Errorf("exit %d\n%s%s", code, out, errOut)
	}
	if got := under(t, dir); got != before {
		t.Errorf("the folder was left changed: %s\nwant:                        %s", got, before)
	}
}

// A list with more lines than there are files still renames them, and
// the command says that lines are left over.
func TestAListLongerThanTheFilesIsSaid(t *testing.T) {
	dir := folder(t, "a.txt", "b.txt")
	list := filepath.Join(t.TempDir(), "names.txt")
	must(t, os.WriteFile(list, []byte("one\ntwo\nthree\nfour\n"), 0o644))
	code, out, errOut := cli(t, dir, "", "--names-from-list", list, "--in", ".")
	if code != exitOK || !strings.Contains(out, "a.txt → one.txt") || !strings.Contains(out+errOut, "2 of the 4 lines in the list will not be used") {
		t.Errorf("exit %d\n%s%s", code, out, errOut)
	}
	// As lines of JSON it is a problem that is a warning.
	_, out, _ = cli(t, dir, "", "--names-from-list", list, "--in", ".", "--json")
	if !strings.Contains(out, `"code":"list.unused"`) || !strings.Contains(out, `"severity":"warning"`) {
		t.Errorf("with --json:\n%s", out)
	}
}
