package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"unicode"
)

// AudioTags is what a music file says about itself in its tags. A value
// the file does not give is empty, or 0.
type AudioTags struct {
	Title, Artist, Album, AlbumArtist, Composer, Genre string
	Year                                               string // four digits
	Track, Tracks                                      int    // the song's number on the album, and how many the album has
	Disc, Discs                                        int

	err error // why the file could not be read
}

func (t *AudioTags) empty() bool {
	return t.Title == "" && t.Artist == "" && t.Album == "" && t.AlbumArtist == "" && t.Composer == "" &&
		t.Genre == "" && t.Year == "" && t.Track == 0 && t.Disc == 0
}

// hasAudioTags reports whether a file of this name is one whose tags can
// be read: MP3, M4A or FLAC. Each format needs a reader of its own. An
// M4A goes by other names too: M4B for an audiobook, M4R for a ringtone,
// M4P for a song sold with a lock on it, and MP4, the format's own name.
func hasAudioTags(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp3", ".flac", ".m4a", ".m4b", ".m4r", ".m4p", ".mp4":
		return true
	}
	return false
}

// readAudioTags reads the tags of a music file. A file without tags gives
// empty tags; the tags of a file that cannot be read carry the reason.
func readAudioTags(path string) *AudioTags {
	info, err := os.Stat(path)
	if err != nil {
		return &AudioTags{err: err}
	}
	if !info.Mode().IsRegular() {
		return &AudioTags{} // a pipe would never open, and a folder or a device has no tags
	}
	f, err := os.Open(path)
	if err != nil {
		return &AudioTags{err: err}
	}
	defer f.Close()
	file := &pieces{src: f, size: info.Size()}
	tags := readTags(file, strings.EqualFold(filepath.Ext(path), ".flac"))
	tags.err = file.err
	return &tags
}

// readTags reads the tags of a music file. How the file starts says which
// kind it is, whatever its name. flac says that the name is a FLAC's:
// only then is a FLAC looked for behind an MP3's tag, where some programs
// put one.
func readTags(file *pieces, flac bool) AudioTags {
	head := file.at(0, 12)
	switch {
	case head == nil:
		return AudioTags{}
	case string(head[4:8]) == "ftyp":
		return readMP4Tags(file)
	case string(head[:4]) == "fLaC":
		return readFLACTags(file, 0)
	case flac && string(head[:3]) == "ID3":
		if size, ok := synchsafe(head[6:10]); ok {
			if head[3] == 4 && head[5]&0x10 != 0 {
				size += 10 // a footer, which the size does not count
			}
			if tags := readFLACTags(file, 10+size); !tags.empty() {
				return tags
			}
		}
	}
	return readMP3Tags(file)
}

// Prepare reads from the files what the chain's tokens ask for and
// Preview, which reads nothing, cannot get: today, the tags of music
// files. A chain without such a token makes it do nothing.
//
// Only the selected files are read, each one once, a few at a time. A
// file that cannot be read is not a problem here: it is one of that file,
// in the preview. ctx stops it, on a slow network folder.
func (c *Chain) Prepare(ctx context.Context, in *Input) {
	if !c.reads["audio"] {
		return
	}
	var todo []int
	for i := range in.Files {
		entry := &in.Files[i]
		if entry.Audio == nil && !entry.IsDir && hasAudioTags(entry.Name) && (in.Selected == nil || in.Selected[i]) {
			todo = append(todo, i)
		}
	}
	next := make(chan int)
	var readers sync.WaitGroup
	for range min(8, len(todo)) {
		readers.Go(func() {
			for i := range next {
				if ctx.Err() == nil {
					in.Files[i].Audio = readAudioTags(in.Files[i].Path())
				}
			}
		})
	}
	for _, i := range todo {
		next <- i
	}
	close(next)
	readers.Wait()
}

// tokenReads lists what the tokens of a protocol's steps read from the
// files themselves: see TokenInfo.reads.
func tokenReads(p *Protocol) map[string]bool {
	reads := map[string]bool{}
	note := func(text string) {
		if !strings.Contains(text, "{") {
			return
		}
		t, _ := parseTemplate("", text, false)
		for _, part := range t.parts {
			if part.kind == partToken && part.token.reads != "" {
				reads[part.token.reads] = true
			}
		}
	}
	for _, step := range p.Actions {
		if !step.Enabled || step.Action == nil {
			continue
		}
		info, ok := Lookup(step.Action.Type())
		if !ok {
			continue
		}
		for i := range info.Fields {
			switch f := &info.Fields[i]; f.Kind {
			case KindString:
				note(f.Get(step.Action))
			case KindPairs:
				for _, pair := range f.Pairs(step.Action) {
					note(pair.From)
					note(pair.To)
				}
			}
		}
	}
	return reads
}

// audio returns the tags of the file. A file of another kind has none.
func (ctx *FileCtx) audio() (*AudioTags, error) {
	tags := ctx.Entry.Audio
	switch {
	case tags == nil && !ctx.Entry.IsDir && hasAudioTags(ctx.Entry.Name):
		return nil, because(Message{"reason.tags.unread", "the file's tags were not read", "Why a rule that uses a song's tags (artist, title and so on) fails on a file: its tags have not been read."})
	case tags == nil:
		return &AudioTags{}, nil
	case tags.err != nil:
		return nil, because(Message{"reason.tags.unreadable", "the file's tags cannot be read: {error}", "Why a rule that uses a song's tags (artist, title and so on) fails on a file; {error} is what the system or the tag reader said."}, "error", cause(tags.err))
	}
	return tags, nil
}

// nameSafe makes a value of a tag fit for a name on Windows and on macOS.
// A tag can hold any text, and "AC/DC" should not stop a rename: what a
// name cannot hold on either system becomes "_". A mark that shows
// nothing is left out.
func nameSafe(text string) string {
	return bareEnds(strings.Map(func(r rune) rune {
		switch {
		case invisible(r):
			return -1
		case r == '/', strings.ContainsRune(windowsIllegal, r), unicode.IsControl(r):
			return '_'
		}
		return r
	}, text))
}

// invisible reports whether a character shows nothing: it has no width,
// or only says which way the text runs. Such marks come along with text
// copied from a web page, and make two names that look the same differ.
func invisible(r rune) bool {
	switch {
	case r >= 0x200B && r <= 0x200F: // no width: a space, a non-joiner, a joiner; the two direction marks
		return true
	case r >= 0x202A && r <= 0x202E, r >= 0x2066 && r <= 0x2069: // text that runs the other way starts or ends
		return true
	case r == 0x2060, r == 0xFEFF: // no width: a word joiner, and a space that is also the byte order mark
		return true
	}
	return false
}

// bareEnds takes the dots and spaces off the ends of a value. A name that
// starts with a dot is hidden on macOS, and Windows refuses one that ends
// in a dot or a space.
func bareEnds(text string) string {
	return strings.TrimFunc(text, func(r rune) bool { return r == '.' || unicode.IsSpace(r) })
}

// registerAudioTokens adds the tokens that read a music file's tags.
func registerAudioTokens() {
	text := func(name, help string, get func(*AudioTags) string) {
		RegisterToken(TokenInfo{Name: "audio." + name, Group: groupSong, Help: help, Option: sliceOption, Examples: sliceExamples, reads: "audio"},
			checkTextSlice,
			func(ctx *FileCtx, option string) (string, error) {
				tags, err := ctx.audio()
				if err != nil {
					return "", err
				}
				// The part to keep is counted in what goes into the name,
				// and may itself end in a dot or a space.
				r, _ := parseTextSlice(option)
				return bareEnds(r.apply(nameSafe(get(tags)))), nil
			})
	}
	number := func(name, help string, get func(*AudioTags) int) {
		RegisterToken(TokenInfo{Name: "audio." + name, Group: groupSong, Help: help, Option: "number of digits, such as 2", reads: "audio"},
			checkDigits,
			func(ctx *FileCtx, option string) (string, error) {
				tags, err := ctx.audio()
				if err != nil || get(tags) == 0 {
					return "", err
				}
				width, _ := strconv.Atoi(option)
				return fmt.Sprintf("%0*d", width, get(tags)), nil
			})
	}
	text("title", "The title of a song, from the tags of an MP3, M4A or FLAC file", func(t *AudioTags) string { return t.Title })
	text("artist", "The artist of a song, from its tags", func(t *AudioTags) string { return t.Artist })
	text("album", "The album a song is on, from its tags", func(t *AudioTags) string { return t.Album })
	text("album_artist", "The artist of the whole album, from a song's tags", func(t *AudioTags) string { return t.AlbumArtist })
	number("track", "The number of a song on its album, from its tags", func(t *AudioTags) int { return t.Track })
	number("disc", "The number of the disc a song is on, from its tags", func(t *AudioTags) int { return t.Disc })
	text("year", "The year of a song, from its tags", func(t *AudioTags) string { return t.Year })
	text("genre", "The genre of a song, from its tags", func(t *AudioTags) string { return t.Genre })
	text("composer", "The composer of a song, from its tags", func(t *AudioTags) string { return t.Composer })
}
