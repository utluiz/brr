package gui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"brr/panels"
)

// The tags of a song are read for the selected songs only, when a rule
// asks for them, and go into the names like any other token.
func TestSongTagsInNames(t *testing.T) {
	app, server, dir, _ := session(t, "notes.txt")
	for _, name := range []string{"ffmpeg-v23.mp3", "lame-v1.mp3"} {
		data, err := os.ReadFile(filepath.Join("..", "core", "testdata", "audio", name))
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	read := func() string {
		var out []string
		for _, file := range app.input.Files {
			if file.Audio != nil {
				out = append(out, file.Name)
			}
		}
		return strings.Join(out, " ")
	}

	state := panels.Default()
	state.Add.Prefix = "{audio.artist} - "
	var p Preview
	call(t, server, "/api/preview", map[string]bool{"rescan": true}, &p)
	call(t, server, "/api/select", selectRequest{Op: "none"}, &p)
	call(t, server, "/api/panels", panelsRequest{State: state}, &p)
	if p.Changes != 0 || read() != "" {
		t.Errorf("nothing selected: %d changes, tags read of %q", p.Changes, read())
	}

	ids := map[string]int{}
	for _, item := range p.Items {
		ids[item.From] = item.ID
	}
	call(t, server, "/api/select", selectRequest{Op: "set", IDs: []int{ids["lame-v1.mp3"], ids["notes.txt"]}, Scan: p.Scan}, &p)
	if got := names(p); got != "ffmpeg-v23.mp3>ffmpeg-v23.mp3 lame-v1.mp3>Miles Davis - lame-v1.mp3 notes.txt> - notes.txt" || read() != "lame-v1.mp3" {
		t.Errorf("one song selected: %s; tags read of %q", got, read())
	}
	call(t, server, "/api/select", selectRequest{Op: "set", IDs: []int{ids["lame-v1.mp3"], ids["ffmpeg-v23.mp3"]}, Scan: p.Scan}, &p)
	if got := names(p); got != "ffmpeg-v23.mp3>AC_DC - ffmpeg-v23.mp3 lame-v1.mp3>Miles Davis - lame-v1.mp3 notes.txt>notes.txt" || !p.CanRename || len(p.Problems) != 0 {
		t.Errorf("both songs selected: %s; can rename %v; %+v", got, p.CanRename, p.Problems)
	}

	var done struct {
		Preview Preview `json:"preview"`
	}
	call(t, server, "/api/rename", map[string]int{"revision": p.Revision}, &done)
	if got := onDisk(t, dir); !strings.Contains(got, "AC_DC - ffmpeg-v23.mp3") || !strings.Contains(got, "Miles Davis - lame-v1.mp3") {
		t.Errorf("on disk: %s", got)
	}
	// The songs are still selected, under their new names, and their tags
	// came with them: the names would now get the artist twice.
	if got := names(done.Preview); !strings.Contains(got, "AC_DC - ffmpeg-v23.mp3>AC_DC - AC_DC - ffmpeg-v23.mp3") {
		t.Errorf("after the rename: %s", got)
	}

	// A page that lists the tokens gets these too.
	var catalogue Catalogue
	call(t, server, "/api/actions", nil, &catalogue)
	found := false
	for _, token := range catalogue.Tokens {
		found = found || token.Name == "audio.title"
	}
	if !found {
		t.Error("the catalogue does not list audio.title")
	}
}
