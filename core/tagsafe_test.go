package core

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

// What can go wrong while a tag is written, on every system: a disk that
// does not take the write, a file that is protected, a folder that takes
// no new file, a run that stops part-way, a program that dies in a write,
// and what was kept for an undo that cannot be read. In each the file is
// either what it was or what the write made of it, never something
// between, and nothing is left behind in its folder.

// failPushes makes a push to the disk fail when fails says so of the name
// of the file that is pushed. It returns a switch: off, every push works.
func failPushes(t *testing.T, fails func(name string) bool) (on *bool) {
	t.Helper()
	saved := syncFile
	t.Cleanup(func() { syncFile = saved })
	on = new(bool)
	syncFile = func(file *os.File) error {
		if *on && fails(filepath.Base(file.Name())) {
			return errors.New("the disk does not answer")
		}
		return saved(file)
	}
	return on
}

// songFile puts a file of testdata/audio in a folder under a name.
func songFile(t *testing.T, dir, name, from string) (path string, original []byte) {
	t.Helper()
	original, err := os.ReadFile(filepath.Join("testdata", "audio", from))
	must(t, err)
	path = filepath.Join(dir, name)
	must(t, os.WriteFile(path, original, 0o644))
	return path, original
}

// nothingLeft fails when a write left a file of its own in the folder.
func nothingLeft(t *testing.T, what, dir string) {
	t.Helper()
	if left, _ := filepath.Glob(filepath.Join(dir, ".brr-*")); len(left) != 0 {
		t.Errorf("%s: left behind: %v", what, left)
	}
}

// holds fails when the file is not these bytes.
func holds(t *testing.T, what, path string, want []byte) {
	t.Helper()
	if got, err := os.ReadFile(path); err != nil || !bytes.Equal(got, want) {
		t.Errorf("%s: %s holds %d bytes, not the %d expected: %v", what, filepath.Base(path), len(got), len(want), err)
	}
}

// The two ways a change is written, each with a song of testdata/audio: in
// place, where the new tags take the room of the old ones, and anew,
// where they do not.
var writeWays = []struct{ way, name, from string }{
	{"in place", "song.flac", "ffmpeg.flac"},
	{"anew", "song.mp3", "no-tags.mp3"},
}

var aTitle = []TagChange{{Field: "audio.title", To: "A title"}}

// A disk that does not take the write: of what is kept for the undo, of
// the song, or of the song as an undo puts it back. The song is what it
// was before that step, and the same step works once the disk answers.
func TestAWriteThatFailsLeavesTheFileAsItWas(t *testing.T) {
	for _, c := range writeWays {
		dir := t.TempDir()
		path, original := songFile(t, dir, c.name, c.from)
		undo := filepath.Join(dir, "kept", "undo")
		var failing string
		on := failPushes(t, func(name string) bool {
			if failing == "undo" {
				return name == "undo"
			}
			return name == c.name || strings.HasPrefix(name, ".brr-")
		})

		for _, failing = range []string{"undo", "song"} {
			*on = true
			if err := writeTags(path, aTitle, undo); err == nil {
				t.Errorf("%s: the write worked though the push of the %s failed", c.way, failing)
			}
			holds(t, c.way+", the push of the "+failing+" failed", path, original)
			nothingLeft(t, c.way, dir)
		}
		*on = false
		must(t, writeTags(path, aTitle, undo))
		written, err := os.ReadFile(path)
		must(t, err)
		if same := len(written) == len(original); same != (c.way == "in place") || tagsOf(c.name, written).Title != "A title" {
			t.Fatalf("%s: the song has %d bytes, had %d, and the title %q", c.way, len(written), len(original), tagsOf(c.name, written).Title)
		}

		// The undo: a push that fails leaves the song as the write made it.
		*on = true
		if err := restoreTags(path, undo, tagStepKept); err == nil || errors.Is(err, errTagNotRestored) {
			t.Errorf("%s: an undo whose push failed: %v", c.way, err)
		}
		holds(t, c.way+", the push of the undo's song failed", path, written)
		nothingLeft(t, c.way, dir)
		*on = false
		must(t, restoreTags(path, undo, tagStepKept))
		holds(t, c.way+", after the undo", path, original)
		nothingLeft(t, c.way, dir)
	}
}

// A song that is protected is not written into, whichever way the change
// would be written and on every system: asked first, before anything of
// it is kept. Nor does an undo write into one that was protected since.
// A song that is written anew keeps what it allows.
func TestASongThatIsProtected(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the administrator writes into every file")
	}
	for _, c := range writeWays {
		dir := t.TempDir()
		path, original := songFile(t, dir, c.name, c.from)
		undo := filepath.Join(dir, "kept", "undo")
		protect := func(mode os.FileMode) {
			t.Helper()
			must(t, os.Chmod(path, mode))
		}
		t.Cleanup(func() { _ = os.Chmod(path, 0o644) }) // so that the folder can be taken away

		protect(0o444)
		if err := writeTags(path, aTitle, undo); !errors.Is(err, os.ErrPermission) {
			t.Errorf("%s: a write into a protected song: %v", c.way, err)
		}
		holds(t, c.way+", protected", path, original)
		nothingLeft(t, c.way, dir)
		if _, err := os.Stat(undo); err == nil {
			t.Errorf("%s: something was kept for the undo of a write that was refused", c.way)
		}

		protect(0o600)
		must(t, writeTags(path, aTitle, undo))
		written, err := os.ReadFile(path)
		must(t, err)
		if info, err := os.Stat(path); runtime.GOOS != "windows" && (err != nil || info.Mode().Perm() != 0o600) {
			t.Errorf("%s: the song allows %v after the write, allowed %v: %v", c.way, info.Mode().Perm(), os.FileMode(0o600), err)
		}

		protect(0o444)
		if err := restoreTags(path, undo, tagStepKept); !errors.Is(err, os.ErrPermission) {
			t.Errorf("%s: an undo of a song protected since: %v", c.way, err)
		}
		holds(t, c.way+", protected since", path, written)
		nothingLeft(t, c.way, dir)

		protect(0o600)
		must(t, restoreTags(path, undo, tagStepKept))
		holds(t, c.way+", after the undo", path, original)
		if info, err := os.Stat(path); runtime.GOOS != "windows" && (err != nil || info.Mode().Perm() != 0o600) {
			t.Errorf("%s: the song allows %v after the undo: %v", c.way, info.Mode().Perm(), err)
		}
	}
}

// A folder that takes no new file: a change that fits in the room of the
// old tags is written all the same, and one that needs the file written
// anew is refused with the song as it was. Windows lets a folder that is
// marked so take files, so this is for the other systems.
func TestASongInAFolderThatTakesNoNewFile(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("nothing keeps a file out of the folder here")
	}
	for _, c := range writeWays {
		dir, kept := t.TempDir(), t.TempDir()
		path, original := songFile(t, dir, c.name, c.from)
		undo := filepath.Join(kept, "undo")
		must(t, os.Chmod(dir, 0o555))
		t.Cleanup(func() { _ = os.Chmod(dir, 0o755) })

		err := writeTags(path, aTitle, undo)
		switch c.way {
		case "in place":
			if err != nil || tagsOf(c.name, mustRead(t, path)).Title != "A title" {
				t.Errorf("in place: %v", err)
			}
			must(t, restoreTags(path, undo, tagStepKept))
		default:
			if !errors.Is(err, os.ErrPermission) {
				t.Errorf("anew: %v", err)
			}
		}
		holds(t, c.way+", in a folder that takes no new file", path, original)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	data, err := os.ReadFile(path)
	must(t, err)
	return data
}

// What cannot be a song, or cannot have its undo kept, is refused before
// anything changes.
func TestAWriteThatCannotStart(t *testing.T) {
	dir := t.TempDir()
	// No such file.
	if err := writeTags(filepath.Join(dir, "gone.mp3"), aTitle, filepath.Join(dir, "undo")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a song that is not there: %v", err)
	}
	// A folder with the name of a song.
	must(t, os.Mkdir(filepath.Join(dir, "album.flac"), 0o755))
	if err := writeTags(filepath.Join(dir, "album.flac"), aTitle, filepath.Join(dir, "undo")); err == nil {
		t.Error("a folder was written into")
	}
	// A tag that no step writes.
	path, original := songFile(t, dir, "song.mp3", "no-tags.mp3")
	if err := writeTags(path, []TagChange{{Field: "audio.duration", To: "1"}}, filepath.Join(dir, "undo")); err == nil {
		t.Error("the duration was written")
	}
	// What is kept for the undo has no place to go: a file stands where its folder would be.
	must(t, os.WriteFile(filepath.Join(dir, "taken"), nil, 0o644))
	for _, c := range writeWays {
		path, original := songFile(t, dir, c.name, c.from)
		if err := writeTags(path, aTitle, filepath.Join(dir, "taken", "undo")); err == nil {
			t.Errorf("%s: written with nothing kept for the undo", c.way)
		}
		holds(t, c.way+", with no place for what is kept", path, original)
	}
	holds(t, "after the refusals", path, original)
	nothingLeft(t, "after the refusals", dir)
	if _, err := os.Stat(filepath.Join(dir, "undo")); err == nil {
		t.Error("something was kept for the undo of a write that was refused")
	}
}

// What was kept for an undo and cannot be read, such as what an earlier
// version of the app kept, or a file that was cut short: the song is left
// as it is, and the undo says that it is what was kept that fails.
func TestWhatWasKeptForAnUndoCannotBeRead(t *testing.T) {
	for _, c := range writeWays {
		dir := t.TempDir()
		path, original := songFile(t, dir, c.name, c.from)
		undo := filepath.Join(dir, "kept", "undo")
		must(t, writeTags(path, aTitle, undo))
		written, kept := mustRead(t, path), mustRead(t, undo)

		lying := bytes.Clone(kept)
		lying[len(tagUndoMark)+23]++ // one byte more of the old start than there is
		for what, data := range map[string][]byte{
			"of an earlier version": append([]byte("brrtags1"), kept[len(tagUndoMark):]...),
			"cut short":             kept[:len(tagUndoMark)+20],
			"empty":                 nil,
			"with a wrong length":   lying,
			"without its last byte": kept[:len(kept)-1],
		} {
			must(t, os.WriteFile(undo, data, 0o600))
			if err := restoreTags(path, undo, tagStepKept); !errors.Is(err, errTagUndoDamaged) {
				t.Errorf("%s, %s: %v", c.way, what, err)
			}
			if _, err := tagsWritten(path, undo); !errors.Is(err, errTagUndoDamaged) {
				t.Errorf("%s, %s: asked whether the write ran: %v", c.way, what, err)
			}
			holds(t, c.way+", kept "+what, path, written)
			nothingLeft(t, c.way, dir)
		}
		// The start that was kept is that of another file: as long, and other bytes.
		if len(kept) > len(tagUndoMark)+96 {
			other := bytes.Clone(kept)
			other[len(other)-1] ^= 0xFF
			must(t, os.WriteFile(undo, other, 0o600))
			if err := restoreTags(path, undo, tagStepKept); !errors.Is(err, errTagNotRestored) {
				t.Errorf("%s, other bytes kept: %v", c.way, err)
			}
			holds(t, c.way+", other bytes kept", path, written)
		}
		// Nothing kept at all: a write that changed nothing kept nothing,
		// and its undo changes nothing.
		must(t, os.Remove(undo))
		must(t, restoreTags(path, undo, tagStepDone))
		holds(t, c.way+", nothing kept", path, written)
		// A write that did keep what it replaced, and what it kept is gone:
		// the undo says so, and does not pass for one that worked.
		if err := restoreTags(path, undo, tagStepKept); !errors.Is(err, errTagUndoMissing) {
			t.Errorf("%s, what was kept is gone: %v", c.way, err)
		}
		holds(t, c.way+", what was kept is gone", path, written)

		must(t, os.WriteFile(undo, kept, 0o600))
		must(t, restoreTags(path, undo, tagStepKept))
		holds(t, c.way+", after the undo", path, original)
	}
}

// What brr 1.0 kept for an undo has no sum of the bytes it wrote, and its
// journal does not say that a step kept something: the song still gets
// back what it held.
func TestWhatBrr1KeptIsPutBack(t *testing.T) {
	for _, c := range writeWays {
		dir := t.TempDir()
		path, original := songFile(t, dir, c.name, c.from)
		undo := filepath.Join(dir, "kept", "undo")
		must(t, writeTags(path, aTitle, undo))
		kept := mustRead(t, undo)
		const mark = len(tagUndoMark)
		older := append([]byte(tagUndoMark1), kept[mark:mark+64]...)
		must(t, os.WriteFile(undo, append(older, kept[mark+96:]...), 0o600))
		if ran, err := tagsWritten(path, undo); !ran || err != nil {
			t.Errorf("%s: asked whether the write ran: %v, %v", c.way, ran, err)
		}
		must(t, restoreTags(path, undo, tagStepDone))
		holds(t, c.way+", after the undo", path, original)
	}
}

// A song that another program wrote into after the app did is left alone
// by the undo, also where the song is as long as the app left it: the
// undo would take away what that program wrote. A write that was never
// confirmed may have stopped half-way, and is put back all the same.
func TestAnUndoLeavesALaterEditAlone(t *testing.T) {
	for _, c := range writeWays {
		dir := t.TempDir()
		path, original := songFile(t, dir, c.name, c.from)
		undo := filepath.Join(dir, "kept", "undo")
		must(t, writeTags(path, aTitle, undo))
		written := mustRead(t, path)
		// The other program: a title as long as the one the app wrote.
		must(t, writeTags(path, []TagChange{{Field: "audio.title", To: "B title"}}, filepath.Join(dir, "other")))
		later := mustRead(t, path)
		if len(later) != len(written) || bytes.Equal(later, written) {
			t.Fatalf("%s: the later edit left %d bytes after %d", c.way, len(later), len(written))
		}
		for _, step := range []tagStep{tagStepDone, tagStepKept} {
			if err := restoreTags(path, undo, step); !errors.Is(err, errTagChanged) {
				t.Errorf("%s: an undo over a later edit: %v", c.way, err)
			}
			holds(t, c.way+", edited since", path, later)
			nothingLeft(t, c.way, dir)
		}
		must(t, restoreTags(path, undo, tagStepOpen))
		holds(t, c.way+", a write that was never confirmed", path, original)
	}
}

// A run notes in its journal which steps kept what they replaced. When
// what a step kept is deleted, the undo of the run says that the song
// cannot be restored: it does not report a song as put back that still
// holds what was written.
func TestAnUndoWithoutWhatWasKeptSaysSo(t *testing.T) {
	dir := t.TempDir()
	path, _ := songFile(t, dir, "song.flac", "ffmpeg.flac")
	in, problems := Scan(t.Context(), ScanOptions{Paths: []string{path}})
	if len(problems) > 0 {
		t.Fatal(problems)
	}
	chain := mustCompile(t, actions(`  - {type: set_tag, field: audio.title, text: Title}`))
	chain.Prepare(t.Context(), &in)
	plan := chain.Preview(in)
	report := Apply(t.Context(), &plan, ApplyOptions{JournalDir: filepath.Join(dir, "history")})
	if !report.OK() || report.Updated != 1 {
		t.Fatalf("the run: %+v", report)
	}
	written := mustRead(t, path)
	kept := tagUndoFile(report.Journal, 0)
	saved := mustRead(t, kept)
	must(t, os.Remove(kept))

	back := Undo(t.Context(), report.Journal, ApplyOptions{})
	if back.OK() || back.Updated != 0 || len(back.Problems) != 1 || back.Problems[0].Code != "tags.unrestored" ||
		back.Problems[0].Message != "Cannot restore song.flac: what was kept for its undo is no longer there" {
		t.Errorf("an undo without what was kept: %+v", back)
	}
	holds(t, "what was kept is gone", path, written)
	// The run stays to be undone: with what was kept back in its place, it is.
	if LastJournal(filepath.Join(dir, "history")) != report.Journal {
		t.Error("the run is no longer the one to undo")
	}
	must(t, os.WriteFile(kept, saved, 0o600))
	if back := Undo(t.Context(), report.Journal, ApplyOptions{}); !back.OK() || back.Updated != 1 {
		t.Errorf("the undo, once what was kept is back: %+v", back)
	}
}

// threeSongs puts three songs in a folder and plans a run that writes
// their titles and renames them.
func threeSongs(t *testing.T) (dir string, before map[string][]byte, plan Plan) {
	t.Helper()
	dir = t.TempDir()
	before = map[string][]byte{}
	for name, from := range map[string]string{"a.flac": "ffmpeg.flac", "b.mp3": "no-tags.mp3", "c.mp3": "lame-both.mp3"} {
		_, before[name] = songFile(t, dir, name, from)
	}
	chain := mustCompile(t, actions(`
  - {type: set_tag, field: audio.title, text: "{name} live"}
  - {type: add_prefix, text: "new "}`))
	in, problems := Scan(context.Background(), ScanOptions{In: []string{dir}})
	if HasErrors(problems) {
		t.Fatal(problems)
	}
	chain.Prepare(context.Background(), &in)
	plan = chain.Preview(in)
	if plan.Changes() != 3 || plan.Updates() != 3 {
		t.Fatalf("the plan: %d names, %d files to write into", plan.Changes(), plan.Updates())
	}
	return dir, before, plan
}

// spoilUnseen puts something that is no song in a song's place, as long as
// the song and with its date: the check before a run cannot tell the two
// apart (changed.go), so the run meets it at the song's own step.
func spoilUnseen(t *testing.T, path string) {
	t.Helper()
	was, err := os.Lstat(path)
	must(t, err)
	must(t, os.WriteFile(path, bytes.Repeat([]byte("not a song at all "), int(was.Size())/18+1)[:was.Size()], 0o644))
	must(t, os.Chtimes(path, time.Time{}, was.ModTime()))
}

// A run stops at a song that cannot be written into: it has changed since
// the list was made, or it is protected. The songs written before it get
// back what they held, no name changes, and nothing is left to undo.
func TestARunThatCannotWriteATagPutsTheOthersBack(t *testing.T) {
	spoil := map[string]func(t *testing.T, path string) (reason string){
		"a song that is no song any more": func(t *testing.T, path string) string {
			spoilUnseen(t, path)
			return "no MP3 sound at the start"
		},
		"a song that is gone": func(t *testing.T, path string) string {
			must(t, os.Remove(path))
			return "the file is no longer there"
		},
		"a song that is protected": func(t *testing.T, path string) string {
			if os.Geteuid() == 0 {
				t.Skip("the administrator writes into every file")
			}
			must(t, os.Chmod(path, 0o444))
			t.Cleanup(func() { _ = os.Chmod(path, 0o644) })
			return "permission was denied"
		},
	}
	for what, spoil := range spoil {
		t.Run(what, func(t *testing.T) {
			dir, before, plan := threeSongs(t)
			history := t.TempDir()
			last := filepath.Join(dir, "c.mp3")
			reason := spoil(t, last)
			after, _ := os.ReadFile(last)

			report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history})
			if len(report.Problems) != 1 || report.Problems[0].Code != "tags.failed" || !report.RolledBack || report.Renamed != 0 || report.Updated != 0 {
				t.Fatalf("the run: %+v", report)
			}
			if got := report.Problems[0].Message; !strings.HasPrefix(got, "Cannot write the tags of c.mp3: ") || !strings.Contains(got, reason) {
				t.Errorf("the run says: %s", got)
			}
			holds(t, what, filepath.Join(dir, "a.flac"), before["a.flac"])
			holds(t, what, filepath.Join(dir, "b.mp3"), before["b.mp3"])
			if now, _ := os.ReadFile(last); !bytes.Equal(now, after) {
				t.Errorf("the song that stopped the run was touched")
			}
			nothingLeft(t, what, dir)
			if got := LastJournal(history); got != "" {
				t.Errorf("a run that was put back is offered for undo: %s", got)
			}
			if undone := Undo(context.Background(), report.Journal, ApplyOptions{}); codes(undone.Problems) != "undo.nothing@" {
				t.Errorf("an undo of a run that was put back: %+v", undone)
			}
			holds(t, what+", after the undo", filepath.Join(dir, "a.flac"), before["a.flac"])
		})
	}
}

// A run stops and cannot put back one of the songs it wrote: the disk
// does not take that write. The run says which song still holds what was
// written, the others are as they were, and the run stays to be undone,
// which finishes once the disk answers.
func TestARunThatCannotPutASongBackIsLeftToUndo(t *testing.T) {
	dir, before, plan := threeSongs(t)
	history := t.TempDir()
	spoilUnseen(t, filepath.Join(dir, "c.mp3"))
	// b.mp3 is written anew, and so is its undo: the second file written beside it is the one that puts it back.
	anew := 0
	on := failPushes(t, func(name string) bool {
		if strings.HasPrefix(name, ".brr-") {
			anew++
		}
		return strings.HasPrefix(name, ".brr-") && anew == 2
	})
	*on = true
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history})
	*on = false
	if len(report.Problems) != 2 || report.Problems[0].Code != "tags.failed" || report.Problems[1].Code != "tags.unrestored" || report.RolledBack {
		t.Fatalf("the run: %+v", report)
	}
	if got := report.Problems[1].Message; !strings.HasPrefix(got, "Cannot restore b.mp3: ") {
		t.Errorf("the run says: %s", got)
	}
	holds(t, "the song before it", filepath.Join(dir, "a.flac"), before["a.flac"])
	if got := tagsOf("b.mp3", mustRead(t, filepath.Join(dir, "b.mp3"))).Title; got != "b live" {
		t.Errorf("the song that was not put back has the title %q", got)
	}
	nothingLeft(t, "the run", dir)
	if got := LastJournal(history); got != report.Journal {
		t.Errorf("the run is not offered for undo: %q", got)
	}

	undone := Undo(context.Background(), report.Journal, ApplyOptions{})
	if !undone.OK() || undone.Updated != 1 || undone.Renamed != 0 {
		t.Fatalf("the undo: %+v", undone)
	}
	holds(t, "after the undo", filepath.Join(dir, "a.flac"), before["a.flac"])
	holds(t, "after the undo", filepath.Join(dir, "b.mp3"), before["b.mp3"])
	nothingLeft(t, "the undo", dir)
}

// The program dies while it writes into a song: the journal has the note
// that the step began and none that it ended. Undo looks at the song and
// at what was kept of it: a write that reached the file is put back, one
// that did not is left alone, and the songs before it are put back.
func TestUndoAfterTheProgramDiedInAWrite(t *testing.T) {
	for _, c := range []struct {
		name string
		died int                                                               // the step that was under way
		then func(t *testing.T, dir, journal string, before map[string][]byte) // what the crash left
		back int                                                               // how many songs the undo puts back
	}{
		{"a song written anew took its name", 1, func(*testing.T, string, string, map[string][]byte) {}, 2},
		{"a song written anew did not take its name yet", 1, func(t *testing.T, dir, _ string, before map[string][]byte) {
			must(t, os.WriteFile(filepath.Join(dir, "b.mp3"), before["b.mp3"], 0o644))
		}, 1},
		{"nothing was kept of the song yet", 1, func(t *testing.T, dir, journal string, before map[string][]byte) {
			must(t, os.WriteFile(filepath.Join(dir, "b.mp3"), before["b.mp3"], 0o644))
			must(t, os.Remove(tagUndoFile(journal, 1)))
		}, 1},
		{"a song written in place was written", 0, func(t *testing.T, dir, journal string, before map[string][]byte) {
			must(t, os.WriteFile(filepath.Join(dir, "b.mp3"), before["b.mp3"], 0o644)) // its step never began
			must(t, os.Remove(tagUndoFile(journal, 1)))
		}, 1},
		{"a song written in place was not written yet", 0, func(t *testing.T, dir, journal string, before map[string][]byte) {
			for _, name := range []string{"a.flac", "b.mp3"} {
				must(t, os.WriteFile(filepath.Join(dir, name), before[name], 0o644))
			}
			must(t, os.Remove(tagUndoFile(journal, 1)))
		}, 1},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir, history := t.TempDir(), t.TempDir()
			before := map[string][]byte{}
			for name, from := range map[string]string{"a.flac": "ffmpeg.flac", "b.mp3": "no-tags.mp3"} {
				_, before[name] = songFile(t, dir, name, from)
			}
			chain := mustCompile(t, actions(`  - {type: set_tag, field: audio.title, text: "{name} live"}`))
			in, problems := Scan(context.Background(), ScanOptions{In: []string{dir}})
			if HasErrors(problems) {
				t.Fatal(problems)
			}
			chain.Prepare(context.Background(), &in)
			plan := chain.Preview(in)
			report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history})
			if !report.OK() || report.Updated != 2 {
				t.Fatalf("the run: %+v", report)
			}
			// The journal as the crash left it: nothing after the note that the step began.
			journal := string(mustRead(t, report.Journal))
			note := map[int]string{0: `{"begin":0}` + "\n", 1: `{"begin":1}` + "\n"}[c.died]
			at := strings.Index(journal, note)
			if at < 0 || !strings.HasSuffix(journal, `{"finished":true}`+"\n") {
				t.Fatalf("the journal:\n%s", journal)
			}
			must(t, os.WriteFile(report.Journal, []byte(journal[:at+len(note)]), 0o600))
			c.then(t, dir, report.Journal, before)

			if got := LastJournal(history); got != report.Journal {
				t.Errorf("the run is not offered for undo: %q", got)
			}
			undone := Undo(context.Background(), report.Journal, ApplyOptions{})
			if !undone.OK() || undone.Updated != c.back {
				t.Errorf("the undo: %+v", undone)
			}
			for name, data := range before {
				holds(t, "after the undo", filepath.Join(dir, name), data)
			}
			nothingLeft(t, "the undo", dir)
			if again := Undo(context.Background(), report.Journal, ApplyOptions{}); codes(again.Problems) != "undo.nothing@" {
				t.Errorf("a second undo: %+v", again)
			}
		})
	}
}

// A FLAC file with the tag of an MP3 in front, which some programs wrote:
// the tag stays as it is, to the byte, the FLAC tags behind it are
// written, and the undo gives back the very file.
func TestAFLACBehindTheTagOfAnMP3(t *testing.T) {
	flac, err := os.ReadFile(filepath.Join("testdata", "audio", "ffmpeg.flac"))
	must(t, err)
	front := id3Song(3, 0, "", frameShape{ID: "TIT2", Data: "\x00In an MP3's"})
	front = front[:len(front)-8] // without the sound that id3Song ends with
	for what, tag := range map[string][]byte{
		"version 2.3":               front,
		"version 2.4 with a footer": []byte("ID3\x04\x00\x10\x00\x00\x00\x00" + "3DI\x04\x00\x10\x00\x00\x00\x00"),
	} {
		dir := t.TempDir()
		path, undo := filepath.Join(dir, "song.flac"), filepath.Join(dir, "undo")
		original := append(bytes.Clone(tag), flac...)
		must(t, os.WriteFile(path, original, 0o644))
		must(t, writeTags(path, []TagChange{{Field: "audio.title", To: "A title"}, {Field: "audio.track", To: "3"}}, undo))
		written := mustRead(t, path)
		if !bytes.HasPrefix(written, tag) || !bytes.HasPrefix(written[len(tag):], []byte("fLaC")) {
			t.Errorf("%s: the tag in front is not what it was", what)
		}
		if got := tagsOf("song.flac", written); got.Title != "A title" || got.Track != 3 || got.Artist != tagsOf("song.flac", flac).Artist {
			t.Errorf("%s: read back: %+v", what, got)
		}
		if !bytes.Equal(soundPart("song.flac", written[len(tag):]), soundPart("song.flac", flac)) {
			t.Errorf("%s: the sound is not the same bytes", what)
		}
		must(t, restoreTags(path, undo, tagStepKept))
		holds(t, what+", after the undo", path, original)
	}
	// A tag in front that says it is longer than the file is not written behind.
	dir := t.TempDir()
	path := filepath.Join(dir, "lying.flac")
	lying := append([]byte("ID3\x03\x00\x00\x00\x7f\x7f\x7f"), flac...)
	must(t, os.WriteFile(path, lying, 0o644))
	if err := writeTags(path, aTitle, filepath.Join(dir, "undo")); err == nil {
		t.Error("written behind a tag that is longer than the file")
	}
	holds(t, "a tag in front that lies", path, lying)
}

// What a rule would write is settled before the run starts. A value that
// a tag cannot hold marks its song in the list and stops the run with
// nothing written; the number of a disc keeps how many discs there are.
func TestWhatARuleWouldWriteIsSettledFirst(t *testing.T) {
	dir, history := t.TempDir(), t.TempDir()
	path, _ := songFile(t, dir, "song.flac", "ffmpeg.flac")
	must(t, writeTags(path, []TagChange{{Field: "audio.disc", To: "2/3"}}, filepath.Join(history, "kept")))
	held := mustRead(t, path)
	planOf := func(rule string) Plan {
		t.Helper()
		chain := mustCompile(t, actions("  - "+rule))
		in, problems := Scan(context.Background(), ScanOptions{In: []string{dir}})
		if HasErrors(problems) {
			t.Fatal(problems)
		}
		chain.Prepare(context.Background(), &in)
		return chain.Preview(in)
	}
	for _, rule := range []string{
		`{type: set_tag, field: audio.track, text: "first"}`,
		`{type: set_tag, field: audio.disc, text: "1/0"}`,
		`{type: set_tag, field: audio.bpm, text: "fast"}`,
	} {
		plan := planOf(rule)
		if item := plan.Items[0]; len(item.Issues) != 1 || item.Issues[0].Severity != SeverityError || item.Issues[0].Message == "" || len(item.Tags) != 0 {
			t.Errorf("%s: the list says %+v and would write %+v", rule, item.Issues, item.Tags)
		}
		if report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history}); report.OK() || report.Journal != "" {
			t.Errorf("%s: the run: %+v", rule, report)
		}
		holds(t, rule, path, held)
	}
	plan := planOf(`{type: set_tag, field: audio.disc, text: "1"}`)
	if tags := plan.Items[0].Tags; len(tags) != 1 || tags[0].From != "2/3" || tags[0].To != "1/3" {
		t.Errorf("the number of the disc: %+v", tags)
	}
}

func TestTagsLeaveSymbolicLinksAlone(t *testing.T) {
	for _, c := range writeWays {
		dir := t.TempDir()
		target, original := songFile(t, dir, c.name, c.from)
		link := filepath.Join(dir, "link-"+c.name)
		if err := os.Symlink(target, link); err != nil {
			t.Skip(err)
		}
		undo := filepath.Join(dir, "undo")
		in, problems := Scan(t.Context(), ScanOptions{Paths: []string{link}})
		if len(problems) > 0 || len(in.Files) != 1 {
			t.Fatalf("scan: %v", problems)
		}
		chain := mustCompile(t, actions(`  - {type: set_tag, field: audio.title, text: Title}`))
		chain.Prepare(t.Context(), &in)
		plan := chain.Preview(in)
		if !HasErrors(plan.Problems()) || plan.Updates() != 0 || !in.Files[0].Contents.Empty() {
			t.Error("preview allowed updating a link")
		}
		if ps := plan.Problems(); len(ps) != 1 || ps[0].Message != "Tags are written into a file itself, not through a link to it" {
			t.Errorf("the preview says %v", ps)
		}
		if tags, _ := FileTags(link); len(tags) > 0 {
			t.Error("read tags through a link")
		}
		if err := writeTags(link, aTitle, undo); !errors.Is(err, errTagLink) {
			t.Errorf("a tag write through a link: %v", err)
		}
		holds(t, c.way, target, original)
		if _, err := os.Readlink(link); err != nil {
			t.Error("replaced the link")
		}
		must(t, writeTags(target, aTitle, undo))
		written := mustRead(t, target)
		if err := restoreTags(link, undo, tagStepKept); !errors.Is(err, errTagLink) {
			t.Errorf("an undo through a link: %v", err)
		}
		holds(t, c.way, target, written)
	}
}

// A file that is written anew is copied first, which takes a while for a
// long one. One that changed in that time keeps what it has, and nothing
// is left beside it.
func TestAFileThatChangesWhileItIsCopiedIsLeftAlone(t *testing.T) {
	dir := t.TempDir()
	path, original := songFile(t, dir, "song.mp3", "no-tags.mp3")
	file, info, err := openSong(path)
	must(t, err)
	defer file.Close()
	edit, err := id3Edit(file, info.Size(), map[tagField]string{tagTitle: "A title"})
	must(t, err)
	if int64(len(edit.head)) == edit.old {
		t.Fatal("this file is not written anew")
	}
	must(t, os.Chtimes(path, time.Time{}, info.ModTime().Add(time.Minute)))
	if err := edit.apply(path, file, info, nil); !errors.Is(err, errTagMeanwhile) {
		t.Errorf("a file changed meanwhile: %v", err)
	}
	holds(t, "changed meanwhile", path, original)
	if left, _ := os.ReadDir(dir); len(left) != 1 {
		t.Errorf("%d items are in the folder", len(left))
	}
}
