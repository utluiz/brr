package core

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// soundPart returns the part of a FLAC or an MP3 file that is its sound:
// what follows the tags at its start, without the old tag at the end of
// an MP3.
func soundPart(name string, data []byte) []byte {
	if strings.HasSuffix(name, ".flac") {
		for pos := 4; ; {
			last := data[pos]&0x80 != 0
			pos += 4 + (int(data[pos+1])<<16 | int(data[pos+2])<<8 | int(data[pos+3]))
			if last {
				return data[pos:]
			}
		}
	}
	start, end := 0, len(data)
	if string(data[:3]) == "ID3" {
		n, _ := synchsafe(data[6:10])
		start = 10 + int(n)
	}
	if end-start >= 128 && string(data[end-128:end-125]) == "TAG" {
		end -= 128
	}
	return data[start:end]
}

func tagsOf(name string, data []byte) AudioTags {
	return readTags(&pieces{src: bytes.NewReader(data), size: int64(len(data))}, strings.HasSuffix(name, ".flac"))
}

// writableSongs are the files of testdata/audio whose tags can be written.
func writableSongs(t *testing.T) []string {
	var names []string
	found, _ := filepath.Glob(filepath.Join("testdata", "audio", "*"))
	for _, path := range found {
		if tagsWritable(path) {
			names = append(names, filepath.Base(path))
		}
	}
	if len(names) < 12 {
		t.Fatalf("only %d files to write into: %v", len(names), names)
	}
	return names
}

// Every tag is written into every FLAC and MP3 of testdata/audio, written
// by ffmpeg and LAME: with and without tags, with a cover, with an old
// tag at the end, in versions 2.3 and 2.4. What is read back is what was
// written, the sound is the same bytes, what the file held besides is
// still there, and the undo gives the very file that was there.
func TestTagsAreWrittenAndPutBack(t *testing.T) {
	first := []TagChange{
		{Field: "audio.title", To: "Über den Wolken 夜に"}, {Field: "audio.artist", To: "AC/DC"}, {Field: "audio.album", To: ""},
		{Field: "audio.album_artist", To: "Various"}, {Field: "audio.composer", To: "Ludwig van Beethoven"}, {Field: "audio.genre", To: "Rock"},
		{Field: "audio.year", To: "2021"}, {Field: "audio.track", To: "7/9"}, {Field: "audio.disc", To: "2"}, {Field: "audio.bpm", To: "128"},
	}
	want := AudioTags{Title: "Über den Wolken 夜に", Artist: "AC/DC", AlbumArtist: "Various", Composer: "Ludwig van Beethoven", Genre: "Rock",
		Year: "2021", Track: 7, Tracks: 9, Disc: 2, BPM: 128}
	second := []TagChange{{Field: "audio.title", To: "A longer title than the one before it, by a good many letters"}, {Field: "audio.track", To: "8/9"}}
	again := want
	again.Title, again.Track = second[0].To, 8
	inPlace := 0
	for _, name := range writableSongs(t) {
		original, err := os.ReadFile(filepath.Join("testdata", "audio", name))
		must(t, err)
		dir := t.TempDir()
		path, undo1, undo2 := filepath.Join(dir, name), filepath.Join(dir, "undo", "1"), filepath.Join(dir, "undo", "2")
		must(t, os.WriteFile(path, original, 0o640))
		// What the system says the file allows: Windows knows only whether
		// a file can be written.
		before, err := os.Stat(path)
		must(t, err)

		if ran, err := tagsWritten(path, undo1); ran || err != nil {
			t.Errorf("%s: before anything was written: %v, %v", name, ran, err)
		}
		if err := writeTags(path, first, undo1); err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		written, err := os.ReadFile(path)
		must(t, err)
		if got := tagsOf(name, written); got != want {
			t.Errorf("%s:\n got %+v\nwant %+v", name, got, want)
		}
		if !bytes.Equal(soundPart(name, written), soundPart(name, original)) {
			t.Errorf("%s: the sound is not what it was", name)
		}
		if len(written) == len(original) {
			inPlace++
		}
		if ran, err := tagsWritten(path, undo1); !ran || err != nil {
			t.Errorf("%s: after the tags were written: %v, %v", name, ran, err)
		}
		if info, err := os.Stat(path); err != nil {
			t.Errorf("%s: %v", name, err)
		} else if info.Mode().Perm() != before.Mode().Perm() {
			t.Errorf("%s: the file's permissions are %v, they were %v", name, info.Mode().Perm(), before.Mode().Perm())
		}
		// What the file held besides: a cover picture, the lines and frames
		// that are not written here.
		for _, kept := range []string{"\x89PNG", "encoder=", "TSSE", "comment=", "COMM"} {
			if bytes.Contains(original, []byte(kept)) && !bytes.Contains(written, []byte(kept)) {
				t.Errorf("%s: %q is gone", name, kept)
			}
		}
		if left, _ := filepath.Glob(filepath.Join(dir, ".brr-*")); len(left) != 0 {
			t.Errorf("%s: left behind: %v", name, left)
		}

		// A second change finds room in a file that was written anew: it
		// was given some, so its size stays, and so does where its sound is.
		must(t, writeTags(path, second, undo2))
		twice, err := os.ReadFile(path)
		must(t, err)
		anew := len(written) != len(original)
		if got := tagsOf(name, twice); got != again || anew && len(twice) != len(written) || !bytes.Equal(soundPart(name, twice), soundPart(name, original)) {
			t.Errorf("%s, a second change: %d bytes after %d\n got %+v\nwant %+v", name, len(twice), len(written), got, again)
		}
		// The same values again change nothing, and keep nothing for an undo.
		none := filepath.Join(dir, "undo", "3")
		must(t, writeTags(path, second, none))
		if _, err := os.Stat(none); !os.IsNotExist(err) {
			t.Errorf("%s: writing what is there kept something for an undo: %v", name, err)
		}
		must(t, restoreTags(path, none, tagStepDone))

		// The undo, newest first, gives the bytes that were there.
		must(t, restoreTags(path, undo2, tagStepKept))
		if back, _ := os.ReadFile(path); !bytes.Equal(back, written) {
			t.Errorf("%s: the second change was not put back", name)
		}
		must(t, restoreTags(path, undo1, tagStepKept))
		if back, _ := os.ReadFile(path); !bytes.Equal(back, original) {
			t.Errorf("%s: the file is not what it was: %d bytes, were %d", name, len(back), len(original))
		}
		// A file that was changed since is left alone.
		must(t, os.WriteFile(path, append(bytes.Clone(original), 0), 0o640))
		if err := restoreTags(path, undo1, tagStepKept); err == nil || !strings.Contains(err.Error(), "changed since") {
			t.Errorf("%s: an undo on a file that was changed since: %v", name, err)
		}
	}
	// ffmpeg and LAME leave room behind their tags: some files take even
	// the first change in place.
	if inPlace == 0 {
		t.Error("no file was written in place")
	}
}

// What is written is read by another program: ffprobe gives the values
// back and ffmpeg plays the sound to its end without a complaint. The
// test needs both on the PATH and is skipped without them.
func TestTagsAreReadByAnotherProgram(t *testing.T) {
	ffprobe, err := exec.LookPath("ffprobe")
	if err != nil {
		t.Skip("no ffprobe")
	}
	ffmpeg, err := exec.LookPath("ffmpeg")
	if err != nil {
		t.Skip("no ffmpeg")
	}
	changes := []TagChange{
		{Field: "audio.title", To: "Für Elise 夜"}, {Field: "audio.artist", To: "AC/DC"}, {Field: "audio.album", To: "Live"},
		{Field: "audio.album_artist", To: "Various"}, {Field: "audio.composer", To: "Beethoven"}, {Field: "audio.genre", To: "Rock"},
		{Field: "audio.year", To: "2021"}, {Field: "audio.track", To: "7/9"}, {Field: "audio.disc", To: "2"}, {Field: "audio.bpm", To: "128"},
	}
	for _, name := range writableSongs(t) {
		original, err := os.ReadFile(filepath.Join("testdata", "audio", name))
		must(t, err)
		dir := t.TempDir()
		path := filepath.Join(dir, name)
		must(t, os.WriteFile(path, original, 0o644))
		must(t, writeTags(path, changes, filepath.Join(dir, "undo")))

		out, err := exec.Command(ffprobe, "-v", "error", "-show_entries", "format_tags", "-of", "json", path).Output()
		if err != nil {
			t.Errorf("%s: ffprobe: %v", name, err)
			continue
		}
		var said struct {
			Format struct {
				Tags map[string]string `json:"tags"`
			} `json:"format"`
		}
		must(t, json.Unmarshal(out, &said))
		got := map[string]string{}
		for key, value := range said.Format.Tags {
			got[strings.ToLower(key)] = value
		}
		// ffprobe gives a tag as the file writes it, and a write keeps the
		// way of the file: 07 where the track had two digits, a line of its
		// own for how many tracks there are, the month and the day behind
		// the year.
		got["track"] = strings.TrimLeft(got["track"], "0")
		if total := got["tracktotal"]; total != "" {
			got["track"] += "/" + total
		}
		if bpm, flac := got["bpm"]; flac {
			got["tbpm"] = bpm
		}
		got["date"] = yearOf(got["date"])
		wants := map[string]string{"title": "Für Elise 夜", "artist": "AC/DC", "album": "Live", "album_artist": "Various", "composer": "Beethoven",
			"genre": "Rock", "date": "2021", "disc": "2", "track": "7/9", "tbpm": "128"}
		for key, want := range wants {
			if got[key] != want {
				t.Errorf("%s: ffprobe reads %s as %q, want %q (all: %v)", name, key, got[key], want, got)
			}
		}
		if said, err := exec.Command(ffmpeg, "-v", "error", "-i", path, "-f", "null", "-").CombinedOutput(); err != nil || len(bytes.TrimSpace(said)) != 0 {
			t.Errorf("%s: ffmpeg playing it: %v %s", name, err, said)
		}
	}
}

// A file whose tags are not written here is left as it is, and says why.
func TestTagsThatAreNotWritten(t *testing.T) {
	flac, err := os.ReadFile(filepath.Join("testdata", "audio", "ffmpeg.flac"))
	must(t, err)
	for name, data := range map[string][]byte{
		"old.mp3":       append([]byte("ID3\x02\x00\x00\x00\x00\x00\x0aTT2\x00\x00\x04\x00abc"), 0xFF, 0xFB, 0x90, 0),
		"unsynced.mp3":  append([]byte("ID3\x04\x00\x80\x00\x00\x00\x00"), 0xFF, 0xFB, 0x90, 0),
		"text.mp3":      []byte("not a song at all"),
		"empty.mp3":     nil,
		"extended.mp3":  append([]byte("ID3\x03\x00\x40\x00\x00\x00\x0a\x00\x00\x00\x06\x00\x00\x00\x00\x00\x00"), 0xFF, 0xFB, 0x90, 0),
		"footer.mp3":    append([]byte("ID3\x04\x00\x10\x00\x00\x00\x00"+"3DI\x04\x00\x10\x00\x00\x00\x00"), 0xFF, 0xFB, 0x90, 0),
		"cut.mp3":       []byte("ID3\x03\x00\x00\x00\x00\x10\x00TIT2"),
		"bad-frame.mp3": append([]byte("ID3\x03\x00\x00\x00\x00\x00\x0c\x01\x02\x03\x04\x00\x00\x00\x02\x00\x00ab"), 0xFF, 0xFB),
		"text.flac":     []byte("not a song at all"),
		"cut.flac":      flac[:40],
		"no-end.flac":   append([]byte("fLaC\x00\x00\x00\x02ab"), bytes.Repeat([]byte{1, 0, 0, 0}, 2000)...),
		"lying.flac":    []byte("fLaC\x84\x00\x00\x10\x03\x00\x00\x00abc\xff\xff\xff\x7f"),
		"song.ogg":      flac,
	} {
		dir := t.TempDir()
		path, undo := filepath.Join(dir, name), filepath.Join(dir, "undo")
		must(t, os.WriteFile(path, data, 0o644))
		err := writeTags(path, []TagChange{{Field: "audio.title", To: "A title"}}, undo)
		if after, _ := os.ReadFile(path); err == nil || !bytes.Equal(after, data) {
			t.Errorf("%s: %v; the file has %d bytes, had %d", name, err, len(after), len(data))
		}
		if _, kept := os.Stat(undo); kept == nil {
			t.Errorf("%s: something was kept for an undo", name)
		}
		if left, _ := filepath.Glob(filepath.Join(dir, ".brr-*")); len(left) != 0 {
			t.Errorf("%s: left behind: %v", name, left)
		}
	}
	// A tag that is taken away from a file that has none changes nothing.
	dir := t.TempDir()
	path := filepath.Join(dir, "plain.mp3")
	must(t, os.WriteFile(path, []byte{0xFF, 0xFB, 0x90, 0, 1, 2, 3}, 0o644))
	must(t, writeTags(path, []TagChange{{Field: "audio.title", To: ""}}, filepath.Join(dir, "undo")))
	if after, _ := os.ReadFile(path); len(after) != 7 {
		t.Errorf("a tag taken from a file without tags: %d bytes", len(after))
	}
}

// A run that writes tags and renames: the preview says what each tag
// held and gets, the run does both, and the undo gives back the names
// and the very files.
func TestARunThatWritesTags(t *testing.T) {
	dir, history := t.TempDir(), t.TempDir()
	files := map[string]string{"01 - Für Elise.flac": "ffmpeg.flac", "02 - Déjà Vu.mp3": "no-tags.mp3", "03 - Third.MP3": "lame-both.mp3"}
	before := map[string][]byte{}
	for name, from := range files {
		data, err := os.ReadFile(filepath.Join("testdata", "audio", from))
		must(t, err)
		must(t, os.WriteFile(filepath.Join(dir, name), data, 0o644))
		before[name] = data
	}
	must(t, os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("notes"), 0o644))
	chain := mustCompile(t, actions(`
  - {type: set_tag, field: audio.title, match: '^\d+ - (.+)$', text: "$1"}
  - {type: set_tag, field: audio.track, text: "{counter:2}"}
  - {type: set_tag, field: audio.album_artist, text: "{audio.artist}"}
  - {type: set_tag, field: audio.genre, text: ""}
  - {type: regex, pattern: '^\d+ - ', with: ""}
  - {type: add_prefix, text: "{audio.artist|Unknown} - "}`))
	scan := func() Input {
		in, problems := Scan(context.Background(), ScanOptions{In: []string{dir}})
		if HasErrors(problems) {
			t.Fatal(problems)
		}
		chain.Prepare(context.Background(), &in)
		return in
	}
	said := func(plan Plan) string {
		var lines []string
		for _, item := range plan.Items {
			line := item.From + " → " + item.To
			for _, tag := range item.Tags {
				line += " [" + strings.TrimPrefix(tag.Field, "audio.") + ": " + tag.From + " → " + tag.To + "]"
			}
			for _, issue := range item.Issues {
				line += " (" + issue.Message + ")"
			}
			lines = append(lines, line)
		}
		return strings.Join(lines, "\n")
	}

	// A file of another kind stops the run: nothing is written, nothing renamed.
	in := scan()
	plan := chain.Preview(in)
	if got := said(plan); !strings.Contains(got, "notes.txt → Unknown - notes.txt (Tags can be written into MP3 and FLAC files only)") {
		t.Errorf("the preview of every file:\n%s", got)
	}
	if report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history}); report.OK() || report.Journal != "" {
		t.Errorf("a run with a file of another kind: %+v", report)
	}

	in = scan()
	in.Selected = []bool{true, true, true, false}
	plan = chain.Preview(in)
	// A slash in a tag stays one in another tag, and is none in a name. A
	// tag that holds the value already is not written, and a number
	// alone keeps how many tracks there are.
	want := `01 - Für Elise.flac → AC_DC - Für Elise.flac [title: Für Elise / Live → Für Elise] [track: 3/12 → 1/12] [album_artist: Various Artists → AC/DC] [genre: Hard Rock → ]
02 - Déjà Vu.mp3 → Unknown - Déjà Vu.mp3 [title:  → Déjà Vu] [track:  → 2]
03 - Third.MP3 → Both - Third.MP3 [title: Both tags → Third] [track: 5 → 3] [album_artist:  → Both] [genre: Rock → ]
notes.txt → notes.txt`
	if got := said(plan); got != want {
		t.Errorf("the preview:\n%s\nwant:\n%s", got, want)
	}
	if plan.Changes() != 3 || plan.Updates() != 3 {
		t.Errorf("%d new names and %d files written into", plan.Changes(), plan.Updates())
	}
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history})
	if !report.OK() || report.Renamed != 3 || report.Updated != 3 {
		t.Fatalf("the run: %+v", report)
	}
	// The files have their new names and their new tags, and a preview of
	// the same rules finds nothing left to write.
	for name, tags := range map[string]AudioTags{
		"AC_DC - Für Elise.flac": {Title: "Für Elise", Track: 1, Tracks: 12, AlbumArtist: "AC/DC"},
		"Unknown - Déjà Vu.mp3":  {Title: "Déjà Vu", Track: 2},
		"Both - Third.MP3":       {Title: "Third", Track: 3, AlbumArtist: "Both"},
	} {
		got := readAudioTags(filepath.Join(dir, name))
		if got.Title != tags.Title || got.Track != tags.Track || got.Tracks != tags.Tracks || got.AlbumArtist != tags.AlbumArtist || got.Genre != "" {
			t.Errorf("%s: %+v", name, *got)
		}
	}
	if kept, _ := filepath.Glob(filepath.Join(strings.TrimSuffix(report.Journal, ".jsonl")+".tags", "*")); len(kept) != 3 {
		t.Errorf("kept for the undo: %v", kept)
	}

	// The undo: the old names, and the very bytes.
	undone := Undo(context.Background(), report.Journal, ApplyOptions{})
	if !undone.OK() || undone.Renamed != 3 || undone.Updated != 3 {
		t.Fatalf("the undo: %+v", undone)
	}
	for name, data := range before {
		if got, err := os.ReadFile(filepath.Join(dir, name)); err != nil || !bytes.Equal(got, data) {
			t.Errorf("%s after the undo: %d bytes, were %d: %v", name, len(got), len(data), err)
		}
	}
	if again := Undo(context.Background(), report.Journal, ApplyOptions{}); len(again.Problems) != 1 || again.Problems[0].Code != "undo.nothing" {
		t.Errorf("a second undo: %+v", again)
	}
}

// An undo gives back the very file or leaves it alone. What was written
// with the file's tags holds the sum of the whole file as it was; a file
// whose sound changed since, though not its size, would not come out with
// that sum, and neither would any file if what was kept is not what was
// written. Such a file stays as the undo found it, the undo of the run
// says which one it is and goes on with the others, and once the cause is
// gone the same undo puts it back.
func TestAnUndoThatWouldNotGiveTheFileBack(t *testing.T) {
	changes := []TagChange{{Field: "audio.title", To: "Another title"}}
	for _, name := range []string{"ffmpeg-v24.mp3", "lame-both.mp3", "ffmpeg.flac", "no-tags.mp3", "ffmpeg-bpm.flac"} {
		original, err := os.ReadFile(filepath.Join("testdata", "audio", name))
		must(t, err)
		dir := t.TempDir()
		path, undo := filepath.Join(dir, name), filepath.Join(dir, "undo")
		must(t, os.WriteFile(path, original, 0o644))
		must(t, writeTags(path, changes, undo))
		written, err := os.ReadFile(path)
		must(t, err)
		kept, err := os.ReadFile(undo)
		must(t, err)
		if want := sha256.Sum256(original); !bytes.Contains(kept, want[:]) {
			t.Errorf("%s: what is kept for the undo does not hold the sum of the file", name)
		}
		refused := func(what string) {
			t.Helper()
			before, err := os.ReadFile(path)
			must(t, err)
			if err := restoreTags(path, undo, tagStepKept); !errors.Is(err, errTagNotRestored) {
				t.Errorf("%s, %s: %v", name, what, err)
			}
			if after, _ := os.ReadFile(path); !bytes.Equal(after, before) {
				t.Errorf("%s, %s: the file was touched", name, what)
			}
			if left, _ := filepath.Glob(filepath.Join(dir, ".brr-*")); len(left) != 0 {
				t.Errorf("%s, %s: left behind: %v", name, what, left)
			}
		}
		// One byte of the sound is another, and the file is as long as it was.
		at := len(written) - 1
		if strings.HasSuffix(name, ".mp3") {
			at -= 200 // before what may be an old tag at the end
		}
		other := bytes.Clone(written)
		other[at] ^= 0xFF
		must(t, os.WriteFile(path, other, 0o644))
		refused("a file whose sound changed")
		// The file is as it was written, and the sum that was kept is another.
		must(t, os.WriteFile(path, written, 0o644))
		wrong := bytes.Clone(kept)
		wrong[len(tagUndoMark)+32] ^= 0xFF
		must(t, os.WriteFile(undo, wrong, 0o600))
		refused("a sum that is another")
		// Nothing wrong: the very file.
		must(t, os.WriteFile(undo, kept, 0o600))
		must(t, restoreTags(path, undo, tagStepKept))
		if back, _ := os.ReadFile(path); sha256.Sum256(back) != sha256.Sum256(original) {
			t.Errorf("%s: the file is not what it was", name)
		}
	}

	// The sound is not kept a second time: a megabyte of it adds nothing to
	// what is kept for the undo.
	for _, name := range []string{"ffmpeg-v24.mp3", "no-tags.mp3", "ffmpeg.flac"} {
		original, err := os.ReadFile(filepath.Join("testdata", "audio", name))
		must(t, err)
		original = append(original, bytes.Repeat([]byte{0xAA, 0x55}, 1<<19)...)
		dir := t.TempDir()
		path, undo := filepath.Join(dir, name), filepath.Join(dir, "undo")
		must(t, os.WriteFile(path, original, 0o644))
		must(t, writeTags(path, changes, undo))
		if kept, err := os.Stat(undo); err != nil || kept.Size() > 64<<10 {
			t.Errorf("%s: what is kept for the undo of a file of %d bytes: %v, %v", name, len(original), kept, err)
		}
		must(t, restoreTags(path, undo, tagStepKept))
		if back, _ := os.ReadFile(path); !bytes.Equal(back, original) {
			t.Errorf("%s: the long file is not what it was", name)
		}
	}

	// A run of two songs, one of which changes before the undo.
	dir, history := t.TempDir(), t.TempDir()
	before := map[string][]byte{}
	for name, from := range map[string]string{"one.mp3": "ffmpeg-v23.mp3", "two.flac": "ffmpeg.flac"} {
		data, err := os.ReadFile(filepath.Join("testdata", "audio", from))
		must(t, err)
		must(t, os.WriteFile(filepath.Join(dir, name), data, 0o644))
		before[name] = data
	}
	chain := mustCompile(t, actions(`
  - {type: set_tag, field: audio.title, text: "{name}"}
  - {type: add_prefix, text: "new "}`))
	in, problems := Scan(context.Background(), ScanOptions{In: []string{dir}})
	if HasErrors(problems) {
		t.Fatal(problems)
	}
	chain.Prepare(context.Background(), &in)
	plan := chain.Preview(in)
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history})
	if !report.OK() || report.Renamed != 2 || report.Updated != 2 {
		t.Fatalf("the run: %+v", report)
	}
	song := filepath.Join(dir, "new one.mp3")
	written, err := os.ReadFile(song)
	must(t, err)
	other := bytes.Clone(written)
	other[len(other)-200] ^= 0xFF
	must(t, os.WriteFile(song, other, 0o644))

	undone := Undo(context.Background(), report.Journal, ApplyOptions{})
	if undone.OK() || len(undone.Problems) != 1 || undone.Problems[0].Code != "tags.unrestored" || undone.Renamed != 2 || undone.Updated != 1 ||
		undone.Problems[0].Message != "Cannot restore one.mp3: what it held before does not come out as it was" {
		t.Fatalf("the undo: %+v", undone)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "one.mp3")); !bytes.Equal(got, other) {
		t.Error("the song that would not come out as it was has been touched")
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "two.flac")); !bytes.Equal(got, before["two.flac"]) {
		t.Error("the other song is not what it was")
	}
	// The song is again as the run left it: the same undo finishes.
	must(t, os.WriteFile(filepath.Join(dir, "one.mp3"), written, 0o644))
	again := Undo(context.Background(), report.Journal, ApplyOptions{})
	if !again.OK() || again.Updated != 1 || again.Renamed != 0 {
		t.Fatalf("the undo again: %+v", again)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "one.mp3")); !bytes.Equal(got, before["one.mp3"]) {
		t.Error("the song is not what it was")
	}
	if last := Undo(context.Background(), report.Journal, ApplyOptions{}); len(last.Problems) != 1 || last.Problems[0].Code != "undo.nothing" {
		t.Errorf("a third undo: %+v", last)
	}
}

// What a step may write into a tag.
func TestTheValuesOfATag(t *testing.T) {
	for _, c := range []struct {
		field tagField
		text  string
		total int
		want  string
		fails bool
	}{
		{tagTitle, "  A title\twith a tab\n", 0, "A title with a tab", false},
		{tagTitle, "", 0, "", false},
		{tagTrack, "03", 0, "3", false},
		{tagTrack, "03", 12, "3/12", false},
		{tagTrack, "3/9", 12, "3/9", false},
		{tagTrack, "three", 0, "", true},
		{tagTrack, "3/", 0, "", true},
		{tagTrack, "0", 0, "", true},
		{tagDisc, "", 2, "", false},
		{tagBPM, "128", 0, "128", false},
		{tagBPM, "127.6", 0, "", true},
		{tagTitle, strings.Repeat("a", maxTextFrame+1), 0, "", true},
	} {
		got, err := tagValue(c.field, c.text, c.total)
		if got != c.want || (err != nil) != c.fails {
			t.Errorf("%d %q of %d: %q, %v", c.field, c.text, c.total, got, err)
		}
	}
	// The rule is listed with its field, and refuses a tag that is not written.
	if _, problems := Compile(mustLoad(t, actions(`  - {type: set_tag, field: audio.duration, text: x}`))); !HasErrors(problems) {
		t.Error("a tag that cannot be written was taken")
	}
	if _, problems := Compile(mustLoad(t, actions(`  - {type: set_tag, field: audio.title, match: "(", text: "$1"}`))); !HasErrors(problems) {
		t.Error("a pattern that is none was taken")
	}
	if _, problems := Compile(mustLoad(t, actions(`  - {type: set_tag, field: audio.title, match: "(a)", text: "$2"}`))); !HasErrors(problems) {
		t.Error("a group that the pattern does not have was taken")
	}
}
