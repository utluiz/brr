package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A rule that writes tags, from the command line: the list says what each
// tag holds and gets and that the files themselves change, --apply writes
// the tags and renames, and undo gives back the names and the very files.
// A song that changed since is left as it is: undo says which one, fails,
// and finishes once the song is what the run left.
func TestTagsWrittenFromTheCommandLine(t *testing.T) {
	dir := folder(t)
	songs := []string{"ffmpeg-v23.mp3", "ffmpeg.flac", "no-tags.mp3"}
	before := map[string][]byte{}
	for _, name := range songs {
		song(t, dir, name)
		data, err := os.ReadFile(filepath.Join(dir, name))
		must(t, err)
		before[name] = data
	}
	same := func(what string, names ...string) {
		t.Helper()
		for _, name := range names {
			if now, err := os.ReadFile(filepath.Join(dir, name)); err != nil || !bytes.Equal(now, before[name]) {
				t.Errorf("%s: %s holds %d bytes, held %d: %v", what, name, len(now), len(before[name]), err)
			}
		}
	}
	rule := []string{"--set-tag", "audio.title", "--text", "{name} live", "--add-prefix", "new ", "--in", "."}

	// The list, and nothing changes.
	code, out, _ := cli(t, dir, "", rule...)
	want := "ffmpeg-v23.mp3 → new ffmpeg-v23.mp3\n" +
		"    audio.title: \"Für Elise / Live\" → \"ffmpeg-v23 live\"\n" +
		"ffmpeg.flac → new ffmpeg.flac\n" +
		"    audio.title: \"Für Elise / Live\" → \"ffmpeg live\"\n" +
		"no-tags.mp3 → new no-tags.mp3\n" +
		"    audio.title: \"\" → \"no-tags live\"\n" +
		"3 of 3 items would be renamed and the tags of 3 written. Add --apply to do it.\n" +
		"This writes into the files: keep a copy of them.\n"
	if code != exitOK || out != want {
		t.Errorf("the list: exit %d\n%s", code, out)
	}
	same("after the list", songs...)
	// For a program: each item says what is written into it.
	code, out, _ = cli(t, dir, "", append(rule, "--json")...)
	if code != exitOK || !strings.Contains(out, `"tags":[{"field":"audio.title","to":"no-tags live"}]`) ||
		!strings.Contains(out, `"tags":[{"field":"audio.title","from":"Für Elise / Live","to":"ffmpeg live"}]`) {
		t.Errorf("the list for a program: exit %d\n%s", code, out)
	}
	same("after the list for a program", songs...)

	code, out, errOut := cli(t, dir, "", append(rule, "--apply")...)
	if code != exitOK || !strings.Contains(out, "Renamed 3 items and wrote the tags of 3. Undo with: brr undo") {
		t.Fatalf("the run: exit %d\n%s%s", code, out, errOut)
	}
	if got := strings.Join(listed(t, dir), "|"); got != "new ffmpeg-v23.mp3|new ffmpeg.flac|new no-tags.mp3" {
		t.Fatalf("after the run: %s", got)
	}
	// The titles are in the files: a name made of the title says so.
	if _, out, _ := cli(t, dir, "", "--template", "{audio.title}", "--in", "."); !strings.Contains(out, "new ffmpeg.flac → ffmpeg live.flac") ||
		!strings.Contains(out, "new no-tags.mp3 → no-tags live.mp3") || !strings.Contains(out, "new ffmpeg-v23.mp3 → ffmpeg-v23 live.mp3") {
		t.Errorf("the titles after the run:\n%s", out)
	}

	// One byte of a song's sound is another: its undo would not give back the file that was there.
	changed := filepath.Join(dir, "new ffmpeg-v23.mp3")
	written, err := os.ReadFile(changed)
	must(t, err)
	other := bytes.Clone(written)
	other[len(other)-200] ^= 0xFF
	must(t, os.WriteFile(changed, other, 0o644))
	code, out, errOut = cli(t, dir, "", "undo")
	if code != exitFailed || !strings.Contains(out+errOut, "Cannot restore ffmpeg-v23.mp3: what it held before does not come out as it was") ||
		!strings.Contains(out, "the rest could not be undone") {
		t.Errorf("the undo of a song that changed: exit %d\n%s%s", code, out, errOut)
	}
	if got := strings.Join(listed(t, dir), "|"); got != "ffmpeg-v23.mp3|ffmpeg.flac|no-tags.mp3" {
		t.Errorf("after that undo: %s", got)
	}
	same("after that undo", "ffmpeg.flac", "no-tags.mp3")
	if now, _ := os.ReadFile(filepath.Join(dir, "ffmpeg-v23.mp3")); !bytes.Equal(now, other) {
		t.Error("the song that would not come out as it was has been touched")
	}

	// The song is what the run left again: the same undo finishes.
	must(t, os.WriteFile(filepath.Join(dir, "ffmpeg-v23.mp3"), written, 0o644))
	code, out, errOut = cli(t, dir, "", "undo")
	if code != exitOK || !strings.Contains(out, "the tags of 1 files") {
		t.Errorf("the undo again: exit %d\n%s%s", code, out, errOut)
	}
	same("after the undo", songs...)
	if code, _, errOut := cli(t, dir, "", "undo"); code != exitUsage || !strings.Contains(errOut, "no run to undo") {
		t.Errorf("a third undo: exit %d, %s", code, errOut)
	}
}

// A run that stops at a song it cannot write into puts back the songs it
// wrote before, renames nothing, says why and fails.
func TestARunFromTheCommandLineThatCannotWriteATag(t *testing.T) {
	dir := folder(t)
	song(t, dir, "ffmpeg.flac")
	song(t, dir, "no-tags.mp3")
	flac, err := os.ReadFile(filepath.Join(dir, "ffmpeg.flac"))
	must(t, err)
	// A file with the name of a song and none of its sound.
	must(t, os.WriteFile(filepath.Join(dir, "zz.mp3"), []byte("not a song at all"), 0o644))
	code, out, errOut := cli(t, dir, "", "--set-tag", "audio.title", "--text", "{name}", "--add-prefix", "new ", "--apply", "--in", ".")
	if code != exitFailed || !strings.Contains(out+errOut, "Cannot write the tags of zz.mp3") || !strings.Contains(out, "nothing is renamed") {
		t.Errorf("exit %d\n%s%s", code, out, errOut)
	}
	if got := strings.Join(listed(t, dir), "|"); got != "ffmpeg.flac|no-tags.mp3|zz.mp3" {
		t.Errorf("after the run: %s", got)
	}
	if now, _ := os.ReadFile(filepath.Join(dir, "ffmpeg.flac")); !bytes.Equal(now, flac) {
		t.Error("the song written before the one that failed did not get back what it held")
	}
	if code, _, errOut := cli(t, dir, "", "undo"); code != exitUsage || !strings.Contains(errOut, "no run to undo") {
		t.Errorf("an undo after it: exit %d, %s", code, errOut)
	}
}
