package core

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// imported gives what the importer of macOS for sound files reads from a
// file: the attributes that the Finder shows for it and that Spotlight
// finds it by. mdimport -t asks the importer and stores nothing. Only
// what says something of the song is kept: not the dates, the sizes and
// the name of the file. It gives nil where the importer does not answer,
// as in a sandbox.
func imported(t *testing.T, mdimport, path string) map[string]string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, mdimport, "-t", "-d2", path).CombinedOutput()
	if err != nil {
		return nil
	}
	got, open := map[string]string{}, "" // open: the attribute whose value goes on over several lines
	for _, line := range strings.Split(string(out), "\n") {
		key, value, found := strings.Cut(strings.TrimSpace(line), " = ")
		switch {
		case open != "":
			if strings.HasPrefix(line, "    )") || strings.HasPrefix(line, "    }") {
				open = ""
			} else {
				got[open] += strings.TrimSpace(line)
			}
		case !found || !strings.HasPrefix(line, "    ") || strings.HasPrefix(line, "     "):
		case !strings.HasPrefix(key, "kMDItem"), strings.Contains(key, "Date"), strings.Contains(key, "Size"), strings.Contains(key, "BitRate"),
			key == "kMDItemDisplayName", key == "kMDItemAlternateNames", key == "kMDItemDocumentIdentifier", key == "kMDItemKind":
			if value = strings.TrimSpace(value); value == "(" || value == "{" {
				open = "-"
			}
		default:
			if value = strings.TrimSpace(value); value == "(" || value == "{" {
				open, value = key, ""
			}
			got[key] = strings.Trim(strings.TrimSuffix(value, ";"), `"`)
		}
	}
	if delete(got, "-"); len(got) == 0 {
		return nil
	}
	return got
}

// What macOS reads from a song is what it read before, but for the tag
// that was written: the title alone first, then the tags that its
// importer knows, each of which it gives as written. The test asks the
// importer of the system and is skipped where that does not answer.
func TestTagsAreReadByTheSystem(t *testing.T) {
	mdimport, err := exec.LookPath("mdimport")
	if err != nil {
		t.Skip("no mdimport")
	}
	for _, name := range writableSongs(t) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			original, err := os.ReadFile(filepath.Join("testdata", "audio", name))
			must(t, err)
			path := filepath.Join(t.TempDir(), name)
			must(t, os.WriteFile(path, original, 0o644))
			before := imported(t, mdimport, path)
			if before["kMDItemAudioSampleRate"] == "" {
				t.Skip("the importer of the system does not answer here")
			}
			oneTag(t, path, "audio.title", "Another Title")
			after := imported(t, mdimport, path)
			if after == nil {
				t.Skip("the importer of the system does not answer here")
			}
			for key, was := range before {
				if key != "kMDItemTitle" && after[key] != was {
					t.Errorf("after the title was written, the system read %s as %q and reads %q", key, was, after[key])
				}
			}
			if after["kMDItemTitle"] != "Another Title" {
				t.Errorf("the system reads the title as %q", after["kMDItemTitle"])
			}

			wants := map[string]string{"kMDItemTitle": "Another Title", "kMDItemAuthors": `"Someone Else"`, "kMDItemAlbum": "Another Album",
				"kMDItemComposer": "Clara Schumann", "kMDItemMusicalGenre": "Polka", "kMDItemAudioTrackNumber": "4"}
			if before["kMDItemRecordingYear"] != "" {
				wants["kMDItemRecordingYear"] = "1987" // which its importer gives for a tag of version 2.3 only
			}
			for field, text := range map[string]string{"audio.artist": "Someone Else", "audio.album": "Another Album", "audio.composer": "Clara Schumann",
				"audio.genre": "Polka", "audio.year": "1987", "audio.track": "4"} {
				oneTag(t, path, field, text)
			}
			if after = imported(t, mdimport, path); after == nil {
				t.Skip("the importer of the system does not answer here")
			}
			for key, want := range wants {
				if after[key] != want {
					t.Errorf("the system reads %s as %q, want %q", key, after[key], want)
				}
			}
			for _, key := range []string{"kMDItemAudioSampleRate", "kMDItemAudioChannelCount", "kMDItemDurationSeconds", "kMDItemContentType"} {
				if after[key] != before[key] {
					t.Errorf("the system read %s as %q and reads %q", key, before[key], after[key])
				}
			}
		})
	}
}
