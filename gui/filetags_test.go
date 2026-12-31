package gui

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Show File Tags: the window lists what the one selected file holds
// inside, each tag under the heading of its kind, with its name in a word
// or two, the token that reads it and its value as the file holds it. It
// says so plainly where the selection is not one file, where the file
// holds nothing of the kind, and where the file is gone. The menu of a
// file is told whether there is such a list to show.
func TestTheTagsOfTheSelectedFile(t *testing.T) {
	app, server, dir, _ := session(t, "notes.txt", "folder/")
	copyIn(t, dir, map[string]string{"song.mp3": "audio/ffmpeg-v23.mp3", "book.epub": "document/libreoffice.epub"})
	var p Preview
	call(t, server, "/api/preview", map[string]bool{"rescan": true}, &p)
	ids := map[string]int{}
	for _, item := range p.Items {
		ids[item.From] = item.ID
	}
	pick := func(names ...string) {
		t.Helper()
		request := selectRequest{Op: "set", Scan: p.Scan}
		for _, name := range names {
			request.IDs = append(request.IDs, ids[name])
		}
		call(t, server, "/api/select", request, &p)
	}
	said := func(tags FileTags) string {
		out := []string{tags.Name}
		for _, group := range tags.Groups {
			out = append(out, "["+group.Title+"]")
			for _, tag := range group.Tags {
				if tag.Help == "" {
					t.Errorf("{%s} says nothing of what it is", tag.Token)
				}
				out = append(out, tag.Label+" {"+tag.Token+"} = "+tag.Value)
			}
		}
		return strings.Join(out, " ")
	}
	// The menu that the window would show for the selection.
	var menu MenuRequest
	app.Menu = func(req MenuRequest) { menu = req }
	lists := func() bool {
		t.Helper()
		done := make(chan MenuRequest, 1)
		app.Menu = func(req MenuRequest) { done <- req }
		if code := call(t, server, "/api/menu", map[string]any{"kind": "files"}, nil); code != http.StatusOK {
			t.Fatalf("the menu: %d", code)
		}
		menu = <-done
		return menu.Tags
	}

	pick("song.mp3")
	var tags FileTags
	if code := call(t, server, "/api/tags", struct{}{}, &tags); code != http.StatusOK {
		t.Fatalf("the tags of a song: %d", code)
	}
	want := "song.mp3 [Song tags] Title {audio.title} = Für Elise / Live Artist {audio.artist} = AC/DC Album {audio.album} = Привет, мир " +
		"Album artist {audio.album_artist} = Various Artists Track {audio.track} = 3 Disc {audio.disc} = 1 Year {audio.year} = 2019 " +
		"Genre {audio.genre} = Hard Rock Composer {audio.composer} = Ludwig van Beethoven Duration {audio.duration} = 0s Bit rate (kbps) {audio.bitrate} = 8"
	if got := said(tags); got != want || !lists() {
		t.Errorf("a song, which the menu lists: %v\n got %s\nwant %s", menu.Tags, got, want)
	}

	pick("book.epub")
	tags = FileTags{}
	call(t, server, "/api/tags", struct{}{}, &tags)
	if got := said(tags); !strings.HasPrefix(got, "book.epub [Documents and books] Title {document.title} = ") || !strings.Contains(got, " Author {document.author} = ") {
		t.Errorf("a book: %s", got)
	}

	// A file that holds nothing of the kind has an empty list, not an error.
	pick("notes.txt")
	tags = FileTags{}
	if code := call(t, server, "/api/tags", struct{}{}, &tags); code != http.StatusOK || tags.Name != "notes.txt" || tags.Groups == nil || len(tags.Groups) != 0 || !lists() {
		t.Errorf("a file that is no song: %d, %+v", code, tags)
	}

	// Not one file: two, a folder, none.
	var failed struct{ Error string }
	for what, names := range map[string][]string{"two files": {"song.mp3", "notes.txt"}, "a folder": {"folder"}, "nothing": nil} {
		pick(names...)
		failed.Error = ""
		if code := call(t, server, "/api/tags", struct{}{}, &failed); code != http.StatusConflict || failed.Error != "Select one file to see its tags" {
			t.Errorf("%s: %d, %q", what, code, failed.Error)
		}
		if len(names) > 0 && lists() {
			t.Errorf("%s: the menu lists tags", what)
		}
	}

	// A file that is gone since the folder was read.
	pick("song.mp3")
	if err := os.Remove(filepath.Join(dir, "song.mp3")); err != nil {
		t.Fatal(err)
	}
	failed.Error = ""
	if code := call(t, server, "/api/tags", struct{}{}, &failed); code != http.StatusUnprocessableEntity || !strings.HasPrefix(failed.Error, "The file cannot be read: ") {
		t.Errorf("a file that is gone: %d, %q", code, failed.Error)
	}
}
