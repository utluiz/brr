package core

import (
	"path/filepath"
	"slices"
)

// FileTag is what one token reads from inside a file.
type FileTag struct {
	Token *TokenInfo
	Value string
}

// tagLabels names in a word or two what each token that reads from inside
// a file reads, for a list of what a file holds: a token says the same in
// a whole sentence, its Help.
var tagLabels = map[string]string{
	"taken":       "Date taken",
	"audio.title": "Title", "audio.artist": "Artist", "audio.album": "Album", "audio.album_artist": "Album artist", "audio.track": "Track",
	"audio.disc": "Disc", "audio.year": "Year", "audio.genre": "Genre", "audio.composer": "Composer", "audio.bpm": "Beats per minute",
	"audio.duration": "Duration", "audio.bitrate": "Bit rate (kbps)",
	"photo.camera": "Camera", "photo.make": "Camera maker", "photo.lens": "Lens", "photo.iso": "ISO speed", "photo.aperture": "Aperture",
	"photo.shutter": "Exposure time", "photo.focal": "Focal length (mm)", "photo.latitude": "Latitude", "photo.longitude": "Longitude",
	"photo.title": "Title", "photo.author": "Photographer", "photo.keywords": "Keywords", "photo.rating": "Rating",
	"image.width": "Width (pixels)", "image.height": "Height (pixels)",
	"video.duration": "Duration", "video.width": "Width (pixels)", "video.height": "Height (pixels)", "video.fps": "Frames per second",
	"video.codec": "Codec", "video.camera": "Camera",
	"document.title": "Title", "document.author": "Author", "document.created": "Date", "document.pages": "Pages", "document.series": "Series",
	"document.series_number": "Number in the series", "document.isbn": "ISBN",
	"font.family": "Family", "font.style": "Style", "font.name": "Full name", "font.version": "Version",
}

// Label names in a word or two what the token reads from inside a file,
// such as Title. It is empty for a token that reads nothing there.
func (t *TokenInfo) Label() string { return tagLabels[t.Name] }

// shownOption is the option a token is read with for FileTags, where its
// own shows less than the file says: the date a photo was taken has a
// time of day.
var shownOption = map[string]string{"taken": "YYYY-MM-DD hh:mm:ss"}

// FileTags opens a file and gives what each token that reads from inside
// a file finds in it: the tags of a song, what a camera wrote in a photo,
// the title of a document. A value is as the file holds it, and not made
// fit for a name. A token that finds nothing is left out. So is the page
// number of a scanned page, which is read from its picture and takes
// long.
func FileTags(path string) ([]FileTag, error) {
	entry := FileEntry{Dir: filepath.Dir(path), Name: filepath.Base(path)}
	file, done := openPieces(path)
	defer done()
	if file.err != nil {
		return nil, file.err
	}
	for k := range contentKinds {
		if kind := &contentKinds[k]; kind.has(entry.Name) {
			kind.read(&entry.Contents, file, entry.Name)
		}
	}
	ctx := &FileCtx{Entry: &entry, Total: 1, raw: true}
	var out []FileTag
	for _, token := range Tokens() {
		if len(token.reads) == 0 || slices.Contains(token.reads, ReadsPage) {
			continue
		}
		if value, err := token.eval(ctx, shownOption[token.Name]); err == nil && value != "" {
			out = append(out, FileTag{token, value})
		}
	}
	return out, nil
}
