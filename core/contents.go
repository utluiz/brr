package core

import (
	"context"
	"os"
	"strings"
	"sync"
	"time"
)

// Contents is what a file says about itself inside: the tags of a song,
// the camera of a photo, the title of a document. Each part is nil until
// Chain.Prepare has read it, and stays nil in a file of another kind.
type Contents struct {
	// Audio holds the tags of a music file.
	Audio *AudioTags
	// Sound holds how long a music file plays.
	Sound *SoundData
	// Image holds the size of a picture and what a camera wrote in it.
	Image *ImageData
	// Video holds the size, the length and the date of a video.
	Video *VideoData
	// Document holds the title, the author and the like of a document or
	// a book.
	Document *DocumentData
	// Font holds the names of a font.
	Font *FontData
}

// Empty reports whether nothing was read.
func (c *Contents) Empty() bool { return *c == Contents{} }

// contentKind is one thing that can be read from inside a file.
type contentKind struct {
	// name is what a token that needs it says in TokenInfo.reads.
	name string
	// has reports whether a file of this name can hold it.
	has func(name string) bool
	// got reports whether it was read already.
	got func(c *Contents) bool
	// read reads it from the file, whose name is given. A file that cannot
	// be read gives empty values that carry the reason.
	read func(c *Contents, file *pieces, name string)
}

// contentKinds lists what can be read. A file is told by its name, so
// that no file is opened to learn that it has nothing to give; how it
// starts then says which reader it gets.
var contentKinds = []contentKind{
	{"audio", hasAudioTags, func(c *Contents) bool { return c.Audio != nil }, func(c *Contents, file *pieces, name string) {
		tags := readTags(file, hasExtension(name, ".flac"))
		tags.err = file.err
		c.Audio = &tags
	}},
	{"sound", hasSoundData, func(c *Contents) bool { return c.Sound != nil }, func(c *Contents, file *pieces, _ string) {
		sound := readSound(file)
		sound.err = file.err
		c.Sound = &sound
	}},
	{"image", hasImageData, func(c *Contents) bool { return c.Image != nil }, func(c *Contents, file *pieces, _ string) {
		image := readImage(file)
		image.err = file.err
		c.Image = &image
	}},
	{"video", hasVideoData, func(c *Contents) bool { return c.Video != nil }, func(c *Contents, file *pieces, _ string) {
		video := readVideo(file)
		video.err = file.err
		c.Video = &video
	}},
	{"document", hasDocumentData, func(c *Contents) bool { return c.Document != nil }, func(c *Contents, file *pieces, _ string) {
		document := readDocument(file)
		document.err = file.err
		c.Document = &document
	}},
	{"font", hasFontData, func(c *Contents) bool { return c.Font != nil }, func(c *Contents, file *pieces, _ string) {
		font := readFont(file)
		font.err = file.err
		c.Font = &font
	}},
}

// The kinds that give the date a photo or a video was taken.
var takenReads = []string{"image", "video"}

// hasExtension reports whether a name ends in one of the extensions,
// which are in lower case and start with their dot.
func hasExtension(name string, extensions ...string) bool {
	dot := strings.LastIndexByte(name, '.')
	if dot < 0 {
		return false
	}
	ext := strings.ToLower(name[dot:])
	for _, known := range extensions {
		if ext == known {
			return true
		}
	}
	return false
}

// openPieces opens a file to be read a piece at a time; done closes it. A
// file that cannot be opened reads as an empty one, with the reason in
// its err. So does what is no file, without a reason: a pipe would never
// open, a folder or a device has nothing inside, and a link is the item
// it is, never followed.
func openPieces(path string) (file *pieces, done func()) {
	info, err := os.Lstat(path)
	if err != nil {
		return &pieces{err: err}, func() {}
	}
	if !info.Mode().IsRegular() {
		return &pieces{}, func() {}
	}
	f, err := os.Open(path)
	if err != nil {
		return &pieces{err: err}, func() {}
	}
	return &pieces{src: f, size: info.Size()}, func() { f.Close() }
}

// Prepare reads from inside the files what the chain asks for and
// Preview, which reads nothing, cannot get: the tags of a song, the date
// a photo was taken, the title of a document, and the page number
// printed on a scanned page (page.go). A chain that asks for none of it
// makes Prepare do nothing.
//
// Only the selected files are read, each one once, a few at a time, and
// only those whose name says they can hold what is asked. A file that
// cannot be read is not a problem here: it is one of that file, in the
// preview. ctx stops it, on a slow network folder.
func (c *Chain) Prepare(ctx context.Context, in *Input) {
	if len(c.reads) == 0 {
		return
	}
	type job struct {
		file  int
		kinds []*contentKind
	}
	var todo []job
	for i := range in.Files {
		entry := &in.Files[i]
		if entry.IsDir || entry.NonRegular || in.Selected != nil && !in.Selected[i] {
			continue
		}
		var kinds []*contentKind
		for k := range contentKinds {
			kind := &contentKinds[k]
			if c.reads[kind.name] && !kind.got(&entry.Contents) && kind.has(entry.Name) {
				kinds = append(kinds, kind)
			}
		}
		if kinds != nil {
			todo = append(todo, job{i, kinds})
		}
	}
	next := make(chan job)
	var readers sync.WaitGroup
	for range min(8, len(todo)) {
		readers.Go(func() {
			for job := range next {
				if ctx.Err() != nil {
					continue
				}
				entry := &in.Files[job.file]
				file, done := openPieces(entry.Path())
				for _, kind := range job.kinds {
					kind.read(&entry.Contents, file, entry.Name)
				}
				done()
			}
		})
	}
	for _, job := range todo {
		next <- job
	}
	close(next)
	readers.Wait()
	c.preparePages(ctx, in)
}

// contentReader is an action that needs something from inside the files,
// as a token can: reads names what, as TokenInfo.reads does.
type contentReader interface{ reads() []string }

// tokenReads lists what the steps of a protocol read from inside the
// files: what their tokens name in TokenInfo.reads, and what an action
// asks for itself.
func tokenReads(p *Protocol) map[string]bool {
	reads := map[string]bool{}
	note := func(text string) {
		if !strings.Contains(text, "{") {
			return
		}
		t, _ := parseTemplate("", text, false)
		for _, part := range t.parts {
			if part.kind == partToken {
				for _, kind := range part.token.reads {
					reads[kind] = true
				}
			}
		}
	}
	for _, step := range p.Actions {
		if !step.Enabled || step.Action == nil {
			continue
		}
		if reader, ok := step.Action.(contentReader); ok {
			for _, kind := range reader.reads() {
				reads[kind] = true
			}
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

// contentOf returns what was read of one kind from the file: data is the
// part of its Contents, and has tells the names that can hold it. A file
// of another kind gives empty values.
func contentOf[T any, P interface {
	*T
	failure() error
}](ctx *FileCtx, data P, has func(name string) bool) (P, error) {
	switch {
	case data == nil && !ctx.Entry.IsDir && has(ctx.Entry.Name):
		return nil, because(Message{"reason.contents.unread", "the file was not read", "Why a rule that uses what a file holds inside (the date a photo was taken, the title of a document and so on) fails on a file: the file has not been read."})
	case data == nil:
		return new(T), nil
	case data.failure() != nil:
		return nil, because(Message{"reason.contents.unreadable", "the file cannot be read: {error}", "Why a rule that uses what a file holds inside (the date a photo was taken, the title of a document and so on) fails on a file; {error} is what the system said."}, "error", cause(data.failure()))
	}
	return data, nil
}

func (ctx *FileCtx) sound() (*SoundData, error) {
	return contentOf(ctx, ctx.Entry.Sound, hasSoundData)
}

func (ctx *FileCtx) image() (*ImageData, error) {
	return contentOf(ctx, ctx.Entry.Image, hasImageData)
}

func (ctx *FileCtx) video() (*VideoData, error) {
	return contentOf(ctx, ctx.Entry.Video, hasVideoData)
}

func (ctx *FileCtx) document() (*DocumentData, error) {
	return contentOf(ctx, ctx.Entry.Document, hasDocumentData)
}

func (ctx *FileCtx) font() (*FontData, error) {
	return contentOf(ctx, ctx.Entry.Font, hasFontData)
}

// taken returns the date a photo or a video was taken. It is the zero
// time for a file that does not say, or that is neither.
func (ctx *FileCtx) taken() (time.Time, error) {
	switch name := ctx.Entry.Name; {
	case hasImageData(name) || ctx.Entry.Image != nil:
		image, err := ctx.image()
		if err != nil {
			return time.Time{}, err
		}
		return image.Taken, nil
	case hasVideoData(name) || ctx.Entry.Video != nil:
		video, err := ctx.video()
		if err != nil {
			return time.Time{}, err
		}
		return video.Taken, nil
	}
	return time.Time{}, nil
}

// A date read from inside a file is kept as the digits a clock showed
// where it was written, 2019-05-17 14:03:05, and is written into a name
// with those digits: a camera does not say which time zone it is in, and
// a photo taken at noon should say noon wherever it is renamed. Go's UTC
// stands for "no time zone" in such a date.

// clockTime makes such a date from its numbers. It is the zero time when
// they are no date.
func clockTime(year, month, day, hour, minute, second int) time.Time {
	if year < 1 || year > 9999 || month < 1 || month > 12 || day < 1 || hour < 0 || minute < 0 || second < 0 {
		return time.Time{}
	}
	t := time.Date(year, time.Month(month), day, hour, minute, second, 0, time.UTC)
	if t.Day() != day || t.Hour() != hour || t.Minute() != minute || t.Second() != second {
		return time.Time{} // the 31st of a short month, the 25th hour
	}
	return t
}

// clockThere keeps the digits of a date that came with the time zone of
// its place, or with none.
func clockThere(t time.Time) time.Time {
	if t.IsZero() {
		return time.Time{}
	}
	return clockTime(t.Year(), int(t.Month()), t.Day(), t.Hour(), t.Minute(), t.Second())
}

// clockHere gives the digits that a clock on this computer shows at t:
// for a date that a file gives in UTC, as a video does.
func clockHere(t time.Time) time.Time {
	if t.IsZero() {
		return time.Time{}
	}
	return clockThere(t.Local())
}
