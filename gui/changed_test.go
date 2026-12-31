package gui

import (
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"brr/core"
	"brr/panels"
)

// A file that another program put in the place of a listed one is not the
// file that was previewed. Rename names it and renames nothing, the list is
// read again, and the next Rename goes through.
func TestRenameStopsAtAFileThatChangedSinceTheList(t *testing.T) {
	_, server, dir, _ := session(t, "a.txt", "b.txt")
	state := panels.Default()
	state.Add.Prefix = "x_"
	var preview Preview
	call(t, server, "/api/panels", panelsRequest{State: state}, &preview)
	call(t, server, "/api/select", SelectRequest{Op: "all"}, &preview)
	if !preview.CanRename || preview.Changes != 2 {
		t.Fatalf("the preview: %+v", preview)
	}
	must(t, os.Remove(filepath.Join(dir, "b.txt")))
	must(t, os.WriteFile(filepath.Join(dir, "b.txt"), []byte("another file altogether"), 0o644))

	var done renamed
	call(t, server, "/api/rename", map[string]any{"revision": preview.Revision}, &done)
	if done.Report.Renamed != 0 || len(done.Report.Problems) != 1 || done.Report.Problems[0].Code != "file.changed" ||
		done.Report.Problems[0].Message != "b.txt changed since the list was made, so nothing was renamed" {
		t.Fatalf("the rename: %+v", done.Report)
	}
	if got := onDisk(t, dir); got != "a.txt b.txt" || done.Preview.CanUndo {
		t.Errorf("after a rename that did not start: %s, undo offered: %v", got, done.Preview.CanUndo)
	}
	if !done.Preview.CanRename || done.Preview.Revision == preview.Revision {
		t.Fatalf("the list was not read again: %+v", done.Preview)
	}
	call(t, server, "/api/rename", map[string]any{"revision": done.Preview.Revision}, &done)
	if got := onDisk(t, dir); done.Report.Renamed != 2 || got != "x_a.txt x_b.txt" {
		t.Errorf("the next rename: %+v, the folder: %s", done.Report, got)
	}
}

// A list that is not whole is renamed only on the user's word. The preview
// says why it is not whole and still shows the new names; a rename that
// does not carry the user's yes is refused, as from a page that did not
// ask; one that carries it goes through.
func TestAnIncompleteListIsRenamedOnTheUsersWord(t *testing.T) {
	app, server, dir, _ := session(t, "a.txt", "b.txt")
	state := panels.Default()
	state.Add.Prefix = "x_"
	var preview Preview
	call(t, server, "/api/panels", panelsRequest{State: state}, &preview)
	call(t, server, "/api/select", SelectRequest{Op: "all"}, &preview)
	if preview.Incomplete != "" || !preview.CanRename {
		t.Fatalf("a list that is whole: %+v", preview)
	}

	// The reading of the folder left something out, as it says of a
	// subfolder that the system does not let it read.
	app.mu.Lock()
	app.scanProblems = []core.Problem{{Code: "scan.failed", Severity: core.SeverityError, Message: "Cannot read sub: permission denied"}}
	app.mu.Unlock()
	call(t, server, "/api/select", SelectRequest{Op: "all"}, &preview)
	if preview.Incomplete != "Cannot read sub: permission denied" || !preview.CanRename || names(preview) != "a.txt>x_a.txt b.txt>x_b.txt" {
		t.Fatalf("a list that is not whole: %q, can rename %v: %s", preview.Incomplete, preview.CanRename, names(preview))
	}
	if status := call(t, server, "/api/rename", map[string]any{"revision": preview.Revision}, nil); status != http.StatusConflict {
		t.Errorf("a rename without the user's yes: status %d", status)
	}
	if got := onDisk(t, dir); got != "a.txt b.txt" {
		t.Fatalf("a rename without the user's yes changed the folder: %s", got)
	}

	var done renamed
	call(t, server, "/api/rename", map[string]any{"revision": preview.Revision, "incomplete": true}, &done)
	if got := onDisk(t, dir); done.Report.Renamed != 2 || len(done.Report.Problems) != 0 || got != "x_a.txt x_b.txt" {
		t.Errorf("a rename with the user's yes: %+v, the folder: %s", done.Report, got)
	}
	if done.Preview.Incomplete != "" {
		t.Errorf("the folder was read again, whole, and the list says %q", done.Preview.Incomplete)
	}
}

// A subfolder that the system does not let the app read makes the list
// one that is not whole: the items of the other folders are there, with
// their new names.
func TestAFolderThatCannotBeReadLeavesTheListIncomplete(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("a folder is closed to reading with its mode, which Windows and the administrator pass over")
	}
	_, server, dir, _ := session(t, "a.txt", "closed/", "open/")
	must(t, os.WriteFile(filepath.Join(dir, "open", "b.txt"), nil, 0o644))
	must(t, os.Chmod(filepath.Join(dir, "closed"), 0))
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(dir, "closed"), 0o755) })
	state := panels.Default()
	state.Add.Prefix, state.Filters.Subfolders, state.Filters.Kind = "x_", true, "files"
	var preview Preview
	call(t, server, "/api/panels", panelsRequest{State: state}, &preview)
	call(t, server, "/api/select", SelectRequest{Op: "all"}, &preview)
	want := "Cannot read " + filepath.Join(dir, "closed") + ": permission denied"
	if preview.Incomplete != want || !preview.CanRename || names(preview) != "a.txt>x_a.txt b.txt>x_b.txt" {
		t.Errorf("the list says %q, can rename %v: %s", preview.Incomplete, preview.CanRename, names(preview))
	}
}
