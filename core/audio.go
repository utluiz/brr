package core

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

// AudioTags is what a music file says about itself in its tags. A value
// the file does not give is empty, or 0.
type AudioTags struct {
	Title, Artist, Album, AlbumArtist, Composer, Genre string
	Year                                               string // four digits
	Track, Tracks                                      int    // the song's number on the album, and how many the album has
	Disc, Discs                                        int
	BPM                                                int // beats a minute

	err error // why the file could not be read
}

func (t *AudioTags) empty() bool {
	return t.Title == "" && t.Artist == "" && t.Album == "" && t.AlbumArtist == "" && t.Composer == "" &&
		t.Genre == "" && t.Year == "" && t.Track == 0 && t.Disc == 0 && t.BPM == 0
}

// hasAudioTags reports whether a file of this name is one whose tags can
// be read: MP3, M4A, FLAC, Ogg, WAV, AIFF or WMA. Each format needs a
// reader of its own. An M4A goes by other names too: M4B for an
// audiobook, M4R for a ringtone, M4P for a song sold with a lock on it,
// and MP4, the format's own name. An Ogg file is named OGG or OGA, or
// OPUS after the way its sound is written, and an AIFF file AIF, AIFF or
// AIFC.
func hasAudioTags(name string) bool {
	switch strings.ToLower(filepath.Ext(name)) {
	case ".mp3", ".flac", ".m4a", ".m4b", ".m4r", ".m4p", ".mp4", ".ogg", ".oga", ".opus", ".wav", ".aif", ".aiff", ".aifc", ".wma":
		return true
	}
	return false
}

// readAudioTags reads the tags of a music file. A file without tags gives
// empty tags; the tags of a file that cannot be read carry the reason.
func readAudioTags(path string) *AudioTags {
	file, done := openPieces(path)
	defer done()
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
	case string(head[:4]) == "OggS":
		return oggTags(file)
	case wavStarts(head):
		return wavTags(file)
	case aiffStarts(head):
		return aiffTags(file)
	case string(head) == asfHeader[:len(head)]:
		return asfTags(file)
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
		RegisterToken(TokenInfo{Name: "audio." + name, Group: groupSong, Help: help, Option: sliceOption, Examples: sliceExamples, reads: []string{"audio"}},
			checkTextSlice,
			func(ctx *FileCtx, option string) (string, error) {
				tags, err := ctx.audio()
				if err != nil {
					return "", err
				}
				// The part to keep is counted in what goes into the name,
				// and may itself end in a dot or a space.
				r, _ := parseTextSlice(option)
				if ctx.raw {
					return r.apply(get(tags)), nil
				}
				return bareEnds(r.apply(nameSafe(get(tags)))), nil
			})
	}
	number := func(name, help string, get func(*AudioTags) int) {
		RegisterToken(TokenInfo{Name: "audio." + name, Group: groupSong, Help: help, Option: "number of digits, such as 2", reads: []string{"audio"}},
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
	text("title", "The title of a song, from the tags of an MP3, M4A, FLAC, Ogg, WAV, AIFF or WMA file", func(t *AudioTags) string { return t.Title })
	text("artist", "The artist of a song, from its tags", func(t *AudioTags) string { return t.Artist })
	text("album", "The album a song is on, from its tags", func(t *AudioTags) string { return t.Album })
	text("album_artist", "The artist of the whole album, from a song's tags", func(t *AudioTags) string { return t.AlbumArtist })
	number("track", "The number of a song on its album, from its tags", func(t *AudioTags) int { return t.Track })
	number("disc", "The number of the disc a song is on, from its tags", func(t *AudioTags) int { return t.Disc })
	text("year", "The year of a song, from its tags", func(t *AudioTags) string { return t.Year })
	text("genre", "The genre of a song, from its tags", func(t *AudioTags) string { return t.Genre })
	text("composer", "The composer of a song, from its tags", func(t *AudioTags) string { return t.Composer })
}
