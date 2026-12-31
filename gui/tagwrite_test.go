package gui

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"brr/panels"
)

// copyIn puts files of the engine's test data in a folder, under names
// of their own.
func copyIn(t *testing.T, dir string, files map[string]string) map[string][]byte {
	t.Helper()
	held := map[string][]byte{}
	for name, from := range files {
		data, err := os.ReadFile(filepath.Join("..", "core", "testdata", filepath.FromSlash(from)))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
		held[name] = data
	}
	return held
}

// A step that writes a tag is not a rename: the list says what each tag
// holds and gets, the window counts the files written into apart from the
// names that change, the run writes them, and the undo of a run that only
// wrote tags gives back the very files.
func TestTagsWrittenFromTheWindow(t *testing.T) {
	app, server, dir, stateDir := session(t, "notes.txt")
	held := copyIn(t, dir, map[string]string{"01 - First.flac": "audio/ffmpeg.flac", "02 - Second.mp3": "audio/no-tags.mp3"})
	said := func(p Preview) string {
		var out []string
		for _, item := range p.Items {
			line := item.From + ">" + item.To
			for _, tag := range item.Tags {
				line += " [" + tag.Field + ": " + tag.From + " → " + tag.To + "]"
			}
			if item.Problem != "" {
				line += " (" + item.Problem + ")"
			}
			out = append(out, line)
		}
		return strings.Join(out, " | ")
	}

	// An answer is read into a preview of its own: read into the one before, it would keep what the new one leaves out.
	ask := func(path string, body any) (p Preview) {
		t.Helper()
		call(t, server, path, body, &p)
		return p
	}
	ask("/api/preview", map[string]bool{"rescan": true})
	p := ask("/api/chain", chainOf(stepList{
		{"type": "set_tag", "field": "audio.title", "match": `^\d+ - (.+)$`, "text": "$1"},
		{"type": "set_tag", "field": "audio.album", "text": "Привет, мир"}, // the first song holds it already
	}))
	// Every file is selected: the one that is no song stops the run, and says why.
	if !strings.Contains(said(p), "notes.txt>notes.txt (Tags can be written into MP3 and FLAC files only)") || p.CanRename || p.Conflicts != 1 {
		t.Errorf("with a file that is no song: %s; can rename %v, %d conflicts", said(p), p.CanRename, p.Conflicts)
	}
	ids := map[string]int{}
	for _, item := range p.Items {
		ids[item.From] = item.ID
	}
	p = ask("/api/select", selectRequest{Op: "set", IDs: []int{ids["01 - First.flac"], ids["02 - Second.mp3"]}, Scan: p.Scan})
	want := "01 - First.flac>01 - First.flac [audio.title: Für Elise / Live → First] | " +
		"02 - Second.mp3>02 - Second.mp3 [audio.title:  → Second] [audio.album:  → Привет, мир] | notes.txt>notes.txt"
	if got := said(p); got != want || p.Changes != 0 || p.Updates != 2 || p.Touched != 2 || !p.CanRename || p.CanUndo {
		t.Errorf("the songs selected:\n got %s\nwant %s\n%d changes, %d updates, %d touched, can rename %v", got, want, p.Changes, p.Updates, p.Touched, p.CanRename)
	}
	// Each step says how many files it writes into.
	if len(p.Steps) != 2 || p.Steps[0].Changes != 2 || p.Steps[1].Changes != 1 {
		t.Errorf("the steps: %+v", p.Steps)
	}
	// With only the changes on show, a file that is written into is one.
	only := ask("/api/preview", map[string]bool{"only_changes": true})
	if len(only.Items) != 2 {
		t.Errorf("changes only: %s", said(only))
	}

	type ran struct {
		Report struct {
			Renamed int `json:"renamed"`
			Updated int `json:"updated"`
		} `json:"report"`
		Preview Preview `json:"preview"`
	}
	run := func(path string, body any) (done ran) {
		t.Helper()
		call(t, server, path, body, &done)
		return done
	}
	done := run("/api/rename", map[string]int{"revision": only.Revision})
	if done.Report.Renamed != 0 || done.Report.Updated != 2 {
		t.Errorf("the run: %+v", done.Report)
	}
	// The files are read again: nothing is left to write, and the run can be undone.
	if p = done.Preview; p.Updates != 0 || p.CanRename || !p.CanUndo || strings.Contains(said(p), "[") {
		t.Errorf("after the run: %s; %d updates, can rename %v, can undo %v", said(p), p.Updates, p.CanRename, p.CanUndo)
	}
	for name, before := range held {
		if now, _ := os.ReadFile(filepath.Join(dir, name)); bytes.Equal(now, before) {
			t.Errorf("%s was not written into", name)
		}
	}
	// A rename and a tag in one run: both are counted, and both are undone.
	p = ask("/api/chain", chainOf(stepList{
		{"type": "set_tag", "field": "audio.track", "text": "{counter}"},
		{"type": "add_prefix", "text": "{audio.title} - "},
	}))
	if p.Changes != 2 || p.Updates != 2 || p.Touched != 2 || !strings.Contains(said(p), "02 - Second.mp3>Second - 02 - Second.mp3 [audio.track:  → 2]") {
		t.Errorf("a name and a tag: %s; %d changes, %d updates, %d touched", said(p), p.Changes, p.Updates, p.Touched)
	}
	done = run("/api/rename", map[string]int{"revision": p.Revision})
	if done.Report.Renamed != 2 || done.Report.Updated != 2 || !strings.Contains(onDisk(t, dir), "Second - 02 - Second.mp3") {
		t.Errorf("the second run: %+v; on disk: %s", done.Report, onDisk(t, dir))
	}

	// Undo, twice: the names and the very bytes.
	for range 2 {
		done = run("/api/undo", map[string]bool{})
		if done.Report.Updated != 2 {
			t.Errorf("the undo: %+v", done.Report)
		}
	}
	for name, before := range held {
		if now, err := os.ReadFile(filepath.Join(dir, name)); err != nil || !bytes.Equal(now, before) {
			t.Errorf("%s after the undo: %d bytes, were %d: %v", name, len(now), len(before), err)
		}
	}
	if p = done.Preview; p.CanUndo || p.Updates != 2 {
		t.Errorf("after the undo: %s; can undo %v", said(p), p.CanUndo)
	}

	// "Do not ask again" is kept with the layout, for the next run too.
	layout := app.Layout()
	layout.SkipUpdateWarning = true
	call(t, server, "/api/layout", layout, nil)
	if next := New(stateDir); !next.Layout().SkipUpdateWarning {
		t.Error("the next run asks again")
	}
}

// Undo is Undo Update while the run it would take back wrote into files,
// and the menu bar is told when that changes. A file that would not come
// out of the undo as it was is left as it is and named with the reason;
// the run stays, and the same undo finishes once the cause is gone.
func TestAnUndoOfAnUpdate(t *testing.T) {
	app, server, dir, _ := session(t)
	held := copyIn(t, dir, map[string]string{"one.mp3": "audio/ffmpeg-v23.mp3", "two.flac": "audio/ffmpeg.flac"})
	told := make(chan bool, 8)
	app.UndoChanged = func() { told <- app.UndoUpdates() }
	kind := func(what string, want bool) {
		t.Helper()
		select {
		case got := <-told:
			if got != want {
				t.Errorf("%s: the menu bar is told that Undo takes back an update: %v", what, got)
			}
		case <-time.After(5 * time.Second):
			t.Errorf("%s: the menu bar is told nothing", what)
		}
	}
	type ran struct {
		Report struct {
			Renamed  int `json:"renamed"`
			Updated  int `json:"updated"`
			Problems []struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"problems"`
		} `json:"report"`
		Unrestored []Unrestored `json:"unrestored"`
		Preview    Preview      `json:"preview"`
	}
	run := func(path string, body any) (done ran) {
		t.Helper()
		call(t, server, path, body, &done)
		return done
	}
	chain := func(steps stepList) (p Preview) {
		t.Helper()
		call(t, server, "/api/chain", chainOf(steps), &p)
		return p
	}
	var p Preview
	call(t, server, "/api/preview", map[string]bool{"rescan": true}, &p)
	call(t, server, "/api/select", selectRequest{Op: "all", Scan: p.Scan}, &p)

	// A run that only renames, then one that writes into the files too.
	p = chain(stepList{{"type": "add_suffix", "text": " x"}})
	done := run("/api/rename", map[string]int{"revision": p.Revision})
	if p = done.Preview; done.Report.Renamed != 2 || !p.CanUndo || p.UndoUpdates || len(done.Unrestored) != 0 {
		t.Fatalf("a rename: %+v; can undo %v, an update %v, %v", done.Report, p.CanUndo, p.UndoUpdates, done.Unrestored)
	}
	p = chain(stepList{
		{"type": "set_tag", "field": "audio.title", "text": "{name}"},
		{"type": "add_prefix", "text": "new "},
	})
	done = run("/api/rename", map[string]int{"revision": p.Revision})
	if p = done.Preview; done.Report.Renamed != 2 || done.Report.Updated != 2 || !p.CanUndo || !p.UndoUpdates || len(done.Unrestored) != 0 {
		t.Fatalf("an update: %+v; can undo %v, an update %v, %v", done.Report, p.CanUndo, p.UndoUpdates, done.Unrestored)
	}
	kind("after an update", true)

	// One byte of a song's sound is another: it would not come out as it was.
	song := filepath.Join(dir, "new one x.mp3")
	written, err := os.ReadFile(song)
	if err != nil {
		t.Fatal(err)
	}
	other := bytes.Clone(written)
	other[len(other)-200] ^= 0xFF
	if err := os.WriteFile(song, other, 0o644); err != nil {
		t.Fatal(err)
	}
	done = run("/api/undo", map[string]bool{})
	want := []Unrestored{{Name: "one x.mp3", Reason: "what it held before does not come out as it was"}}
	if p = done.Preview; len(done.Report.Problems) != 1 || done.Report.Problems[0].Code != "tags.unrestored" || !slices.Equal(done.Unrestored, want) ||
		done.Report.Renamed != 2 || done.Report.Updated != 1 || !p.CanUndo || !p.UndoUpdates {
		t.Fatalf("an undo of a song that changed: %+v, %+v; can undo %v, an update %v", done.Report, done.Unrestored, p.CanUndo, p.UndoUpdates)
	}
	if now, _ := os.ReadFile(filepath.Join(dir, "one x.mp3")); !bytes.Equal(now, other) {
		t.Error("the song that would not come out as it was has been touched")
	}
	if got := onDisk(t, dir); got != "one x.mp3 two x.flac" {
		t.Errorf("on disk: %s", got)
	}
	// The run stays, and the same undo says the same in every language the
	// app speaks: the name as it is, the reason in that language's words.
	t.Cleanup(func() { app.SetLanguage(English) })
	for _, language := range Languages[2:] {
		app.SetLanguage(language.ID)
		done = run("/api/undo", map[string]bool{})
		reason := translations[language.ID]["reason.tag.unrestored"]
		if reason == "" || reason == want[0].Reason || !slices.Equal(done.Unrestored, []Unrestored{{Name: "one x.mp3", Reason: reason}}) ||
			len(done.Report.Problems) != 1 || !strings.Contains(done.Report.Problems[0].Message, reason) || !strings.Contains(done.Report.Problems[0].Message, "one x.mp3") ||
			!done.Preview.CanUndo || !done.Preview.UndoUpdates {
			t.Errorf("%s: the undo again: %+v, %+v", language.ID, done.Report, done.Unrestored)
		}
	}
	app.SetLanguage(English)
	if now, _ := os.ReadFile(filepath.Join(dir, "one x.mp3")); !bytes.Equal(now, other) {
		t.Error("an undo that was asked again touched the song")
	}

	// The song is as the run left it again: the same undo finishes, and the
	// rename before it is what Undo takes back next.
	if err := os.WriteFile(filepath.Join(dir, "one x.mp3"), written, 0o644); err != nil {
		t.Fatal(err)
	}
	done = run("/api/undo", map[string]bool{})
	if p = done.Preview; len(done.Report.Problems) != 0 || done.Report.Updated != 1 || len(done.Unrestored) != 0 || !p.CanUndo || p.UndoUpdates {
		t.Fatalf("the undo again: %+v, %+v; can undo %v, an update %v", done.Report, done.Unrestored, p.CanUndo, p.UndoUpdates)
	}
	kind("after its undo", false)
	done = run("/api/undo", map[string]bool{})
	if p = done.Preview; done.Report.Renamed != 2 || p.CanUndo || p.UndoUpdates {
		t.Errorf("the undo of the rename: %+v; can undo %v, an update %v", done.Report, p.CanUndo, p.UndoUpdates)
	}
	for name, before := range held {
		if now, err := os.ReadFile(filepath.Join(dir, name)); err != nil || !bytes.Equal(now, before) {
			t.Errorf("%s after the undo: %d bytes, were %d: %v", name, len(now), len(before), err)
		}
	}
	select {
	case got := <-told:
		t.Errorf("the menu bar is told once more: %v", got)
	default:
	}
}

// A run that stops at a song it cannot write into: the songs written
// before it get back what they held, no name changes, the answer says
// why, names no file that was left with what was written, and nothing is
// left to undo.
func TestARunFromTheWindowThatStopsAtASong(t *testing.T) {
	app, server, dir, _ := session(t)
	held := copyIn(t, dir, map[string]string{"a.flac": "audio/ffmpeg.flac", "b.mp3": "audio/no-tags.mp3", "c.mp3": "audio/lame-both.mp3"})
	var p Preview
	call(t, server, "/api/preview", map[string]bool{"rescan": true}, &p)
	call(t, server, "/api/select", selectRequest{Op: "all", Scan: p.Scan}, &p)
	call(t, server, "/api/chain", chainOf(stepList{
		{"type": "set_tag", "field": "audio.title", "text": "{name} live"},
		{"type": "add_prefix", "text": "new "},
	}), &p)
	if p.Updates != 3 || p.Changes != 3 || !p.CanRename {
		t.Fatalf("the list: %d updates, %d changes, can rename %v", p.Updates, p.Changes, p.CanRename)
	}
	// The list is made, and then the last song is no song any more. What
	// took its place is as long and has its date, so the check before the
	// run cannot tell the two apart, and the run meets it at its own step.
	was, err := os.Lstat(filepath.Join(dir, "c.mp3"))
	must(t, err)
	spoiled := bytes.Repeat([]byte("not a song at all "), int(was.Size())/18+1)[:was.Size()]
	must(t, os.WriteFile(filepath.Join(dir, "c.mp3"), spoiled, 0o644))
	must(t, os.Chtimes(filepath.Join(dir, "c.mp3"), time.Time{}, was.ModTime()))
	var done struct {
		Report struct {
			Renamed    int  `json:"renamed"`
			Updated    int  `json:"updated"`
			RolledBack bool `json:"rolled_back"`
			Problems   []struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"problems"`
		} `json:"report"`
		Unrestored []Unrestored `json:"unrestored"`
		Preview    Preview      `json:"preview"`
	}
	call(t, server, "/api/rename", map[string]int{"revision": p.Revision}, &done)
	if len(done.Report.Problems) != 1 || done.Report.Problems[0].Code != "tags.failed" || !strings.HasPrefix(done.Report.Problems[0].Message, "Cannot write the tags of c.mp3: ") ||
		!done.Report.RolledBack || done.Report.Renamed != 0 || done.Report.Updated != 0 {
		t.Errorf("the run: %+v", done.Report)
	}
	// A list, though an empty one: the page asks how long it is.
	if done.Unrestored == nil || len(done.Unrestored) != 0 {
		t.Errorf("the files left with what was written: %#v", done.Unrestored)
	}
	if done.Preview.CanUndo || done.Preview.UndoUpdates || app.UndoUpdates() {
		t.Errorf("after the run: can undo %v, an update %v", done.Preview.CanUndo, done.Preview.UndoUpdates)
	}
	if got := onDisk(t, dir); got != "a.flac b.mp3 c.mp3" {
		t.Errorf("on disk: %s", got)
	}
	held["c.mp3"] = spoiled
	for name, before := range held {
		if now, err := os.ReadFile(filepath.Join(dir, name)); err != nil || !bytes.Equal(now, before) {
			t.Errorf("%s after the run: %d bytes, were %d: %v", name, len(now), len(before), err)
		}
	}
}

// What is read from inside a photo is kept as the tags of a song are: it
// follows the file to its new name, and a file that changed is read again.
func TestWhatIsInsideAPhotoIsKept(t *testing.T) {
	app, server, dir, _ := session(t, "notes.txt")
	copyIn(t, dir, map[string]string{"photo.jpg": "image/imageio.jpg"})
	state := panels.Default()
	state.Add.Prefix = "{photo.camera|none} "
	var p Preview
	call(t, server, "/api/preview", map[string]bool{"rescan": true}, nil)
	call(t, server, "/api/select", selectRequest{Op: "all"}, nil)
	call(t, server, "/api/panels", panelsRequest{State: state}, &p)
	if got := names(p); got != "notes.txt>none notes.txt photo.jpg>Canon EOS R5 photo.jpg" {
		t.Errorf("the names: %s", got)
	}
	kept := func() string {
		var out []string
		for path, tags := range app.tags {
			if tags.inside.Image != nil {
				out = append(out, filepath.Base(path))
			}
		}
		return strings.Join(out, " ")
	}
	if kept() != "photo.jpg" {
		t.Errorf("kept: %q", kept())
	}
	var done struct {
		Preview Preview `json:"preview"`
	}
	call(t, server, "/api/rename", map[string]int{"revision": p.Revision}, &done)
	// The photo is not read again under its new name: what was read came with it.
	if got := names(done.Preview); !strings.Contains(got, "Canon EOS R5 photo.jpg>Canon EOS R5 Canon EOS R5 photo.jpg") || kept() != "Canon EOS R5 photo.jpg" {
		t.Errorf("after the rename: %s; kept: %q", got, kept())
	}
	// Another photo under that name: its size says that it changed.
	copyIn(t, dir, map[string]string{"Canon EOS R5 photo.jpg": "image/imageio-upright.jpg"})
	var again Preview
	call(t, server, "/api/preview", map[string]bool{"changed": true}, &again)
	if got := names(again); !strings.Contains(got, "Canon EOS R5 photo.jpg>iPhone 15 Pro Canon EOS R5 photo.jpg") {
		t.Errorf("after the photo changed: %s", got)
	}
}

func TestUnreadableJournalKeepsTagUndoAvailable(t *testing.T) {
	app, server, dir, _ := session(t)
	before := copyIn(t, dir, map[string]string{"song.flac": "audio/ffmpeg.flac"})
	app.scan(true)
	app.selectFiles(SelectRequest{Op: "all"})
	var p Preview
	call(t, server, "/api/chain", chainOf(stepList{{"type": "set_tag", "field": "audio.title", "text": "Updated"}}), &p)
	report, ok := app.rename(p.Revision, false)
	if !ok || report.Updated != 1 {
		t.Fatalf("update: %+v", report)
	}
	must(t, os.Rename(report.Journal, report.Journal+".away"))
	if failed, ok := app.undo(); !ok || failed.OK() || !app.UndoUpdates() {
		t.Fatalf("lost undo after read error: %+v", failed)
	}
	must(t, os.Rename(report.Journal+".away", report.Journal))
	if retry, ok := app.undo(); !ok || !retry.OK() || retry.Updated != 1 {
		t.Fatalf("retry: %+v", retry)
	}
	if data, err := os.ReadFile(filepath.Join(dir, "song.flac")); err != nil || !bytes.Equal(data, before["song.flac"]) {
		t.Fatal("song was not restored")
	}
}
