package gui

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"brr/panels"
)

// below lists everything under dir, folders with a / at the end.
func below(t *testing.T, dir string) string {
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

// renamed is the answer to /api/rename and /api/undo.
type renamed struct {
	Report struct {
		Renamed    int
		RolledBack bool `json:"rolled_back"`
		Problems   []Problem
	}
	Preview Preview
}

// With subfolders shown, a folder is renamed in the same click as the
// files in it, and Undo puts every one back.
func TestSubfoldersAreRenamedWithWhatIsInThemAndUndone(t *testing.T) {
	_, server, dir, _ := session(t, "album/", "album/art/", "notes.txt")
	for _, name := range []string{"album/01.mp3", "album/art/cover.jpg"} {
		must(t, os.WriteFile(filepath.Join(dir, filepath.FromSlash(name)), []byte(name), 0o644))
	}
	before := below(t, dir)

	state := panels.Default()
	state.Filters.Subfolders = true
	state.Add.Prefix = "x_"
	var preview Preview
	call(t, server, "/api/panels", panelsRequest{State: state}, &preview)
	call(t, server, "/api/select", SelectRequest{Op: "all"}, &preview)
	if preview.Total != 5 || preview.Changes != 5 || !preview.CanRename {
		t.Fatalf("the preview: %d items, %d changes, can rename %v: %s; %+v", preview.Total, preview.Changes, preview.CanRename, names(preview), preview.Problems)
	}
	var done renamed
	call(t, server, "/api/rename", map[string]any{"revision": preview.Revision}, &done)
	if done.Report.Renamed != 5 || len(done.Report.Problems) != 0 {
		t.Fatalf("rename: %+v", done.Report)
	}
	if got, want := below(t, dir), "x_album/ x_album/x_01.mp3 x_album/x_art/ x_album/x_art/x_cover.jpg x_notes.txt"; got != want {
		t.Fatalf("after the rename: %s\nwant:             %s", got, want)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, "x_album", "x_art", "x_cover.jpg")); string(data) != "album/art/cover.jpg" {
		t.Errorf("x_cover.jpg holds %q", data)
	}
	// The list shows the folder as it is now, with the items still selected.
	if done.Preview.Total != 5 || done.Preview.Selected != 5 || !strings.Contains(names(done.Preview), "x_cover.jpg>") || !done.Preview.CanUndo {
		t.Errorf("the list after the rename: %d items, %d selected: %s", done.Preview.Total, done.Preview.Selected, names(done.Preview))
	}
	call(t, server, "/api/undo", map[string]bool{}, &done)
	if got := below(t, dir); got != before {
		t.Errorf("after undo: %s\nwant:       %s", got, before)
	}
}

// The system refuses a rename in a folder that may not be written to.
// The click changes nothing: every name is as it was, the answer says
// which file and why, and there is nothing to undo.
func TestARenameTheSystemRefusesLeavesTheFolderAsItWas(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder that the system protects from this user")
	}
	_, server, dir, _ := session(t, "open/", "open/a.txt", "open/b.txt", "shut/", "shut/c.txt")
	state := panels.Default()
	state.Filters.Subfolders = true
	state.Filters.Kind = "files"
	state.Add.Prefix = "x_"
	var preview Preview
	call(t, server, "/api/panels", panelsRequest{State: state}, &preview)
	call(t, server, "/api/select", SelectRequest{Op: "all"}, &preview)
	if preview.Changes != 3 || !preview.CanRename {
		t.Fatalf("the preview: %d changes: %s; %+v", preview.Changes, names(preview), preview.Problems)
	}
	shut := filepath.Join(dir, "shut")
	must(t, os.Chmod(shut, 0o555))
	t.Cleanup(func() { _ = os.Chmod(shut, 0o755) })
	before := below(t, dir)

	var done renamed
	call(t, server, "/api/rename", map[string]any{"revision": preview.Revision}, &done)
	if done.Report.Renamed != 0 || !done.Report.RolledBack || len(done.Report.Problems) == 0 {
		t.Fatalf("the answer: %+v", done.Report)
	}
	if msg := done.Report.Problems[0].Message; !strings.Contains(msg, "c.txt") || !strings.Contains(msg, "permission") {
		t.Errorf("the message does not name the file and the reason: %s", msg)
	}
	if got := below(t, dir); got != before {
		t.Errorf("the folder was left changed: %s\nwant:                        %s", got, before)
	}
	if done.Preview.CanUndo || done.Preview.Selected != 3 || done.Preview.Changes != 3 {
		t.Errorf("after the refusal: can undo %v, %d selected, %d changes", done.Preview.CanUndo, done.Preview.Selected, done.Preview.Changes)
	}
}

// A list file with more lines than there are items: the preview carries
// the engine's warning, on the step, and Rename stays possible.
func TestAListLongerThanTheItemsIsAWarningOfThePreview(t *testing.T) {
	_, server, _, _ := session(t, "a.txt", "b.txt")
	list := filepath.Join(t.TempDir(), "names.txt")
	must(t, os.WriteFile(list, []byte("one\ntwo\nthree\nfour\n"), 0o644))
	var state State
	if status := call(t, server, "/api/import", map[string]string{"text": "actions:\n  - type: names_from_list\n    file: " + list + "\n"}, &state); status != 200 {
		t.Fatalf("import: status %d", status)
	}
	p := state.Preview
	if names(p) != "a.txt>one.txt b.txt>two.txt" || !p.CanRename {
		t.Fatalf("the preview: %s, can rename %v, %+v", names(p), p.CanRename, p.Problems)
	}
	if len(p.Problems) != 1 || p.Problems[0].Code != "list.unused" || p.Problems[0].Severity != "warning" || p.Problems[0].Path != "/actions/0/file" ||
		!strings.Contains(p.Problems[0].Message, "2 of the 4 lines") {
		t.Errorf("the problems: %+v", p.Problems)
	}
}

// The tree lists hidden folders only when asked, as the list of files
// does, and never a file.
func TestTheTreeShowsHiddenFoldersOnlyWhenAsked(t *testing.T) {
	_, server, dir, _ := session(t, "Seen/", ".git/", "apple/", ".hidden.txt", "file.txt")
	listed := func(query string) string {
		var folders []Place
		call(t, server, "/api/folders?path="+dir+query, nil, &folders)
		var out []string
		for _, f := range folders {
			out = append(out, f.Name)
			if f.Path != filepath.Join(dir, f.Name) {
				t.Errorf("%s has the path %s", f.Name, f.Path)
			}
		}
		return strings.Join(out, " ")
	}
	if got := listed(""); got != "apple Seen" {
		t.Errorf("without hidden items: %q", got)
	}
	if got := listed("&hidden=true"); got != ".git apple Seen" {
		t.Errorf("with hidden items: %q", got)
	}
	if got := listed("&hidden=false"); got != "apple Seen" {
		t.Errorf("hidden=false: %q", got)
	}
}
