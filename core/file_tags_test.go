package core

import (
	"path/filepath"
	"strings"
	"testing"
)

// What a file says about itself inside, token by token: the values as the
// file holds them, a slash and all, and nothing for a token that finds
// nothing or for a file of another kind.
func TestTheTagsOfAFile(t *testing.T) {
	said := func(path string) string {
		tags, err := FileTags(path)
		must(t, err)
		var out []string
		for _, tag := range tags {
			out = append(out, tag.Token.Name+"="+tag.Value)
		}
		return strings.Join(out, " ")
	}
	for name, want := range map[string]string{
		"ffmpeg-v23.mp3": "audio.title=Für Elise / Live audio.artist=AC/DC audio.album=Привет, мир audio.album_artist=Various Artists audio.track=3 " +
			"audio.disc=1 audio.year=2019 audio.genre=Hard Rock audio.composer=Ludwig van Beethoven audio.duration=0s audio.bitrate=8",
		"no-tags.mp3": "audio.duration=0s audio.bitrate=8",
	} {
		if got := said(filepath.Join("testdata", "audio", name)); got != want {
			t.Errorf("%s:\n got %s\nwant %s", name, got, want)
		}
	}
	if got := said("file_tags.go"); got != "" {
		t.Errorf("a file of another kind: %s", got)
	}
	if got := said("testdata"); got != "" {
		t.Errorf("a folder: %s", got)
	}
	if _, err := FileTags(filepath.Join("testdata", "no such file.mp3")); err == nil {
		t.Error("a file that is not there gave no error")
	}
	// Each of those tokens has a name to be listed under, and no other has.
	for _, token := range Tokens() {
		reads := len(token.reads) > 0 && token.reads[0] != ReadsPage
		if (token.Label() != "") != reads {
			t.Errorf("{%s} reads %v and is listed as %q", token.Name, token.reads, token.Label())
		}
	}
}
