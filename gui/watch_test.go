package gui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"brr/core"
	"brr/panels"
)

// A page asks whether the folder still reads as the list shows it. It
// does until something outside the app changes it; the list that is read
// again then shows the change, and the folder reads the same once more.
func TestTheFolderIsToldToHaveChangedOnDisk(t *testing.T) {
	_, server, dir, _ := session(t, "a.txt", "b.txt", "album/")
	var preview Preview
	call(t, server, "/api/preview", map[string]any{}, &preview)
	ask := func(what string, want Changed) {
		t.Helper()
		var got Changed
		if call(t, server, "/api/changed", nil, &got); got != want {
			t.Fatalf("%s: got %+v, want %+v", what, got, want)
		}
	}
	// read is the list as a page reads it again after a change.
	read := func() {
		t.Helper()
		call(t, server, "/api/preview", map[string]any{"changed": true}, &preview)
	}
	ask("nothing happened", Changed{})

	// A file is made.
	must(t, os.WriteFile(filepath.Join(dir, "c.txt"), nil, 0o644))
	ask("a file was made", Changed{Changed: true})
	ask("the list was not read again", Changed{Changed: true})
	if read(); preview.Total != 4 {
		t.Fatalf("the list holds %d items: %s", preview.Total, names(preview))
	}
	ask("the list shows the new file", Changed{})

	// A file is edited: its size and its date say so.
	must(t, os.WriteFile(filepath.Join(dir, "a.txt"), []byte("longer than before"), 0o644))
	ask("a file was edited", Changed{Changed: true})
	read()

	// Its date alone says so too.
	later := time.Now().Add(time.Hour)
	must(t, os.Chtimes(filepath.Join(dir, "b.txt"), later, later))
	ask("a file has another date", Changed{Changed: true})
	read()

	// A folder gets another name: the tree is out of date as well.
	must(t, os.Rename(filepath.Join(dir, "album"), filepath.Join(dir, "records")))
	ask("a folder was renamed", Changed{Changed: true, Folders: true})
	read()

	// A file is deleted.
	os.Remove(filepath.Join(dir, "c.txt"))
	ask("a file was deleted", Changed{Changed: true})
	if read(); preview.Total != 3 {
		t.Fatalf("the list holds %d items: %s", preview.Total, names(preview))
	}
	ask("the list is as the folder", Changed{})
}

// What the filters leave out of the list is not a change of it, and a
// rename by the app itself leaves the list as the folder is.
func TestOnlyWhatTheListShowsIsAChange(t *testing.T) {
	_, server, dir, _ := session(t, "a.txt", "b.txt")
	state := panels.Default()
	state.Filters.Kind = "files"
	state.Add.Prefix = "x_"
	var preview Preview
	call(t, server, "/api/panels", panelsRequest{State: state}, &preview)
	var got Changed
	must(t, os.Mkdir(filepath.Join(dir, "folder"), 0o755))
	if call(t, server, "/api/changed", nil, &got); got != (Changed{}) {
		t.Fatalf("a folder was made that the list leaves out: %+v", got)
	}

	var done renamed
	call(t, server, "/api/rename", map[string]any{"revision": preview.Revision}, &done)
	if done.Report.Renamed != 2 {
		t.Fatalf("renamed %d: %+v", done.Report.Renamed, done.Report.Problems)
	}
	if call(t, server, "/api/changed", nil, &got); got != (Changed{}) {
		t.Fatalf("after the app's own rename: %+v", got)
	}
}

// A folder that is gone reads as nothing, and the list says why. That is
// told once, not again with every question; and when the folder is back,
// empty as it was, what the list says of it is out of date.
func TestAFolderThatIsGoneOrBackIsAChange(t *testing.T) {
	_, server, dir, _ := session(t)
	var preview Preview
	call(t, server, "/api/preview", map[string]any{}, &preview)
	ask := func(what string, want Changed) {
		t.Helper()
		var got Changed
		if call(t, server, "/api/changed", nil, &got); got != want {
			t.Fatalf("%s: got %+v, want %+v", what, got, want)
		}
	}
	read := func(what string, problems int) {
		t.Helper()
		call(t, server, "/api/preview", map[string]any{"changed": true}, &preview)
		if preview.Total != 0 || len(preview.Problems) != problems {
			t.Fatalf("%s: the list holds %d items and says %+v", what, preview.Total, preview.Problems)
		}
	}
	ask("an empty folder", Changed{})

	if err := os.Remove(dir); err != nil {
		t.Fatal(err)
	}
	ask("the folder is gone", Changed{Changed: true})
	read("the folder is gone", 1)
	ask("the list says that the folder is gone", Changed{})

	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ask("the folder is back", Changed{Changed: true})
	read("the folder is back", 0)
	ask("the list shows the folder", Changed{})
}

// The list shows when a file was made, and a token reads it: another
// date there is a change, though the file's size and the date it was last
// written stay.
func TestAnotherCreationDateIsAChange(t *testing.T) {
	_, server, dir, _ := session(t, "a.txt")
	file := filepath.Join(dir, "a.txt")
	made := func() time.Time {
		t.Helper()
		input, _ := core.Scan(context.Background(), core.ScanOptions{In: []string{dir}})
		if len(input.Files) != 1 {
			t.Fatalf("the folder holds %d items", len(input.Files))
		}
		return input.Files[0].Created
	}
	var preview Preview
	call(t, server, "/api/preview", map[string]any{}, &preview)
	info, err := os.Stat(file)
	if err != nil {
		t.Fatal(err)
	}
	// A file that is given a date before the one it was made on is taken to
	// be made then, where the system follows BSD; its own date is put back.
	was, written, early := made(), info.ModTime(), info.ModTime().Add(-48*time.Hour)
	if os.Chtimes(file, early, early) != nil || os.Chtimes(file, written, written) != nil {
		t.Fatal("cannot set the dates of the file")
	}
	if made().Equal(was) {
		t.Skip("this system does not move the date a file was made on")
	}
	if after, err := os.Stat(file); err != nil || !after.ModTime().Equal(written) || after.Size() != info.Size() {
		t.Fatalf("the file has another size or date: %v, %v", after, err)
	}
	var got Changed
	if call(t, server, "/api/changed", nil, &got); got != (Changed{Changed: true}) {
		t.Fatalf("a file with another creation date: %+v", got)
	}
	call(t, server, "/api/preview", map[string]any{"changed": true}, &preview)
	if call(t, server, "/api/changed", nil, &got); got != (Changed{}) {
		t.Fatalf("the list was read again: %+v", got)
	}
}

// A rename by the app changes the folder, and reads the list again. A
// question whose reading of the disk fell on either side of that says
// nothing: it would compare the folder before with the list after.
func TestAReadingDuringTheAppsOwnRenameIsNotAChange(t *testing.T) {
	_, server, _, _ := session(t, "a.txt", "b.txt", "c.txt", "d.txt")
	state := panels.Default()
	state.Add.Prefix = "x_"
	var preview Preview
	call(t, server, "/api/panels", panelsRequest{State: state}, &preview)

	stop := asking(server)
	for round := 0; round < 150; round++ {
		var done renamed
		call(t, server, "/api/rename", map[string]any{"revision": preview.Revision}, &done)
		if done.Report.Renamed != 4 {
			t.Fatalf("round %d: renamed %d: %+v", round, done.Report.Renamed, done.Report.Problems)
		}
		call(t, server, "/api/undo", map[string]any{}, &done)
		preview = done.Preview
	}
	if wrong := stop(); wrong != "" {
		t.Fatalf("only the app renamed, and still: %s", wrong)
	}
}

// asking keeps asking whether the folder changed, as a page does, until
// the function it returns is called. That one says which answer was not
// "no", if one was.
func asking(server http.Handler) (stop func() string) {
	done, wrong := make(chan struct{}), make(chan string, 1)
	go func() {
		for questions := 1; ; questions++ {
			select {
			case <-done:
				wrong <- ""
				return
			default:
			}
			var got Changed
			response := httptest.NewRecorder()
			server.ServeHTTP(response, httptest.NewRequest("GET", "/api/changed", nil))
			if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil || got != (Changed{}) {
				wrong <- fmt.Sprintf("question %d: %+v %v", questions, got, err)
				return
			}
		}
	}()
	return func() string { close(done); return <-wrong }
}

// The folder is not read while the app renames in it. Windows does not
// rename a folder that is open, as one is while it is read: folders and
// what is in them are renamed and put back, over and over, while a page
// keeps asking, and every rename and every undo works.
func TestTheFolderIsNotReadWhileTheAppRenames(t *testing.T) {
	app, server, dir, _ := session(t, "album/", "album/art/", "notes.txt")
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
		t.Fatalf("the preview: %d items, %d changes, can rename %v: %s", preview.Total, preview.Changes, preview.CanRename, names(preview))
	}

	// Each step of a rename finds the folder kept from the readings.
	steps, free := 0, 0
	app.renaming = func(done, total int) {
		steps++
		if app.reading.TryLock() {
			app.reading.Unlock()
			free++
		}
	}
	stop := asking(server)
	for round := 0; round < 60; round++ {
		var done renamed
		call(t, server, "/api/rename", map[string]any{"revision": preview.Revision}, &done)
		if done.Report.Renamed != 5 || done.Report.RolledBack || len(done.Report.Problems) != 0 {
			t.Fatalf("round %d: renamed %d, rolled back %v: %+v", round, done.Report.Renamed, done.Report.RolledBack, done.Report.Problems)
		}
		call(t, server, "/api/undo", map[string]any{}, &done)
		if done.Report.RolledBack || len(done.Report.Problems) != 0 {
			t.Fatalf("round %d: the undo: %+v", round, done.Report.Problems)
		}
		preview = done.Preview
	}
	if wrong := stop(); wrong != "" {
		t.Fatalf("only the app renamed, and still: %s", wrong)
	}
	if steps == 0 || free != 0 {
		t.Fatalf("of %d steps of the renames, %d found the folder free to be read", steps, free)
	}
	if after := below(t, dir); after != before {
		t.Fatalf("the folder holds %s, not %s", after, before)
	}
}
