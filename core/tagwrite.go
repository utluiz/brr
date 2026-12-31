package core

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// Writing a tag changes what a file holds, which no rename does. Three
// things keep it as safe as a rename:
//
//   - Only the part of the file that holds the tags is made anew: the
//     bytes before the sound, and for an MP3 the old tag at its end. The
//     sound is copied as it is, or not touched at all.
//   - What is replaced is kept in a file beside the journal before the
//     file is touched, so an undo puts back the very bytes that were
//     there. That is little: the tags, not the sound. With it goes the
//     SHA-256 of the whole file as it was. An undo holds what it would
//     put together against that sum before it changes a byte, and the
//     file as the disk gives it back afterwards: a file that does not
//     come out as it was is left as the undo found it.
//   - Where the new tags take the room of the old ones, they are written
//     in their place, and put back if the write fails part-way. Where
//     they do not, the file is written anew beside the old one and takes
//     its name in one step.
//
// A file that cannot be written into, because it is protected or another
// program holds it, is refused before anything of it is kept or changed,
// on every system and whichever way the change would be written.

// TagChange is a value that a step writes into the tags of a file.
type TagChange struct {
	// Field names the tag as the token that reads it does: audio.title.
	Field string `json:"field"`
	// From is what the tag holds, as its token gives it, and To what it
	// gets. An empty To takes the tag away.
	From string `json:"from,omitempty"`
	To   string `json:"to"`
}

// tagWriteFields names the tags that can be written, each by the token
// that reads it. tagWriteNames lists them for the rule's field.
var tagWriteFields = map[string]tagField{
	"audio.title": tagTitle, "audio.artist": tagArtist, "audio.album": tagAlbum, "audio.album_artist": tagAlbumArtist,
	"audio.composer": tagComposer, "audio.genre": tagGenre, "audio.year": tagYear, "audio.track": tagTrack,
	"audio.disc": tagDisc, "audio.bpm": tagBPM,
}

const (
	// maxTagHead caps the part of a file that is made anew: its tags, with
	// a cover picture among them.
	maxTagHead = 64 << 20
	// tagUndoMark starts the file that keeps what a write replaced.
	tagUndoMark = "brrtags3"
	// tagUndoMark1 starts such a file as brr 1.0 kept it: the same, less
	// the sum of the bytes that the write put into the file.
	tagUndoMark1 = "brrtags2"
)

// tagStep is what a run knows of a step that wrote tags, when the step is
// put back.
type tagStep int

const (
	// tagStepOpen was noted and never confirmed: the program died while it
	// ran, and the file may hold any part of what it wrote.
	tagStepOpen tagStep = iota
	// tagStepDone was confirmed. A journal of brr 1.0 says no more of it.
	tagStepDone
	// tagStepKept was confirmed, and kept what it replaced for its undo.
	tagStepKept
)

// tagSum is the SHA-256 of a whole file, or of the bytes a write put into
// one.
type tagSum = [sha256.Size]byte

// sumOf reads to the end and gives the sum of what it read.
func sumOf(from io.Reader) (sum tagSum, err error) {
	hash := sha256.New()
	if _, err = io.Copy(hash, from); err == nil {
		hash.Sum(sum[:0])
	}
	return sum, err
}

// tagsWritable reports whether the tags of a file of this name can be
// written: an MP3 or a FLAC.
func tagsWritable(name string) bool { return hasExtension(name, ".flac", ".mp3") }

// value gives what a tag holds, as the token that reads it does.
func (t *AudioTags) value(field tagField) string {
	part := func(n, of int) string {
		switch {
		case n == 0:
			return ""
		case of == 0:
			return strconv.Itoa(n)
		}
		return fmt.Sprintf("%d/%d", n, of)
	}
	switch field {
	case tagTitle:
		return t.Title
	case tagArtist:
		return t.Artist
	case tagAlbum:
		return t.Album
	case tagAlbumArtist:
		return t.AlbumArtist
	case tagComposer:
		return t.Composer
	case tagGenre:
		return t.Genre
	case tagYear:
		return t.Year
	case tagTrack:
		return part(t.Track, t.Tracks)
	case tagDisc:
		return part(t.Disc, t.Discs)
	case tagBPM:
		return whole(t.BPM)
	}
	return ""
}

// tagValue makes the text a step gives fit for a tag: one line, and for a
// number of a track or a disc "3" or "3 of 12" written as 3/12. total is
// how many the tag says there are, which a number alone keeps.
func tagValue(field tagField, text string, total int) (string, error) {
	text = tidyTag(text)
	if text == "" {
		return "", nil
	}
	digits := func(s string) (int, bool) {
		n, err := strconv.Atoi(s)
		return n, err == nil && n > 0 && strings.Trim(s, "0123456789") == ""
	}
	switch field {
	case tagTrack, tagDisc:
		first, second, both := strings.Cut(text, "/")
		n, ok := digits(first)
		of, ok2 := digits(second)
		switch {
		case !ok || both && !ok2:
			return "", because(Message{"reason.tag.number", "a track or a disc is a number, such as 3 or 3/12", "Why a rule cannot write the number of a track or of a disc into a file's tags: the text it was given is no such number. 3/12 is the third of twelve."})
		case both:
			return fmt.Sprintf("%d/%d", n, of), nil
		case total > 0:
			return fmt.Sprintf("%d/%d", n, total), nil
		}
		return strconv.Itoa(n), nil
	case tagBPM:
		n, ok := digits(text)
		if !ok {
			return "", because(Message{"reason.tag.bpm", "the beats a minute are a whole number, such as 128", "Why a rule cannot write the beats a minute into a file's tags: the text it was given is no whole number."})
		}
		return strconv.Itoa(n), nil
	}
	if len(text) > maxTextFrame {
		return "", because(Message{"reason.tag.long", "the text is too long for a tag", "Why a rule cannot write a text into a file's tags: it is far longer than any title or name."})
	}
	return text, nil
}

// tagLike makes a value follow the one it takes the place of in a file,
// where the two can say the same in more than one way. A number of a
// track or of a disc is as wide as the old one, 08 after 07. A year that
// takes the place of a whole date leaves the month and the day.
func tagLike(field tagField, old, now string) string {
	wide := func(old, now string) string {
		if old = strings.TrimSpace(old); strings.HasPrefix(old, "0") && strings.Trim(old, "0123456789") == "" {
			for len(now) < len(old) {
				now = "0" + now
			}
		}
		return now
	}
	switch field {
	case tagTrack, tagDisc:
		was, wasOf, _ := strings.Cut(old, "/")
		n, of, both := strings.Cut(now, "/")
		if n = wide(was, n); both {
			return n + "/" + wide(wasOf, of)
		}
		return n
	case tagYear:
		if len(now) == 4 && yearOf(now) != "" && len(old) > 4 && yearOf(old) != "" {
			return now + old[4:]
		}
	}
	return now
}

// tagChanges turns what the steps of a chain wrote for one file into the
// changes of its tags. A value that the tag holds already is no change.
func tagChanges(ctx *FileCtx) ([]TagChange, []Problem) {
	if len(ctx.writes) == 0 {
		return nil, nil
	}
	entry := ctx.Entry
	fail := func(err error) []Problem {
		return []Problem{problem("tags.unwritable", "",
			Message{"problem.tags.unwritable", "{error}", "Shown on a file whose tags a rule cannot write; {error} is the whole sentence that says why."},
			"error", capital{err}).forFile(ctx.Index)}
	}
	if entry.NonRegular && tagsWritable(entry.Name) {
		return nil, fail(errTagLink)
	}
	if entry.IsDir || entry.NonRegular || !tagsWritable(entry.Name) {
		return nil, fail(because(Message{"reason.tag.kind", "tags can be written into MP3 and FLAC files only", "Why a rule that writes a tag fails on a file: the file is of another kind, or a folder."}))
	}
	tags, err := ctx.audio()
	if err != nil {
		return nil, fail(err)
	}
	var changes []TagChange
	for _, write := range ctx.writes {
		field := tagWriteFields[write.Field]
		total := 0
		switch field {
		case tagTrack:
			total = tags.Tracks
		case tagDisc:
			total = tags.Discs
		}
		to, err := tagValue(field, write.To, total)
		if err != nil {
			return nil, fail(err)
		}
		if from := tags.value(field); from != to {
			changes = append(changes, TagChange{Field: write.Field, From: from, To: to})
		}
	}
	return changes, nil
}

// tagEdit is the change of a file that writes its tags: the bytes that
// take the place of its first old bytes, and those that take the place of
// as many at its end.
type tagEdit struct {
	old  int64
	head []byte
	tail []byte
}

// errTagForm says that the tags of a file are written in a way that is
// read and not written.
func errTagForm(what string) error {
	return because(Message{"reason.tag.form", "its tags are written in a way that is not written here: {what}", "Why the tags of a file cannot be written; {what} names the way they are stored, in English, such as ID3 version 2.2."}, "what", what)
}

var errTagDamaged = because(Message{"reason.tag.damaged", "its tags are damaged", "Why the tags of a file cannot be written: what the file holds before its sound does not add up."})

// errTagLink says that an item is a link. A link is renamed as the item
// it is and never followed: the file it leads to is not written into.
var errTagLink = because(Message{"reason.tag.link", "tags are written into a file itself, not through a link to it", "Why a rule that writes a tag fails on an item: the item is a symbolic link, which is renamed and never followed, so the song it leads to is left as it is."})

// errTagMeanwhile says that what is under a name is no longer the file
// that was looked at a moment before, or no longer as it was then: it is
// left alone.
var errTagMeanwhile = because(Message{"reason.tag.meanwhile", "another program changed the file meanwhile", "Why a file is left as it is, after a colon: between the moment the app looked at the file and the moment it would write into it or rename it, something else changed or replaced the file."})

// errTagUndoDamaged says that what was kept for the undo of a write is not
// what the app keeps: it was cut short, or an earlier version kept it.
var errTagUndoDamaged = because(Message{"reason.tag.undo_damaged", "what was kept for its undo cannot be read", "Why an undo leaves a file as it is, after a colon: the app kept what the file held before its tags were written, and what it kept is damaged or was kept by an earlier version of the app."})

// errTagUndoMissing says that a write kept what it replaced, and that it
// is no longer where it was kept: the file cannot get it back.
var errTagUndoMissing = because(Message{"reason.tag.undo_missing", "what was kept for its undo is no longer there", "Why an undo leaves a file as it is, after a colon: the app kept what the file held before its tags were written, and that copy has been deleted since."})

// errTagChanged says that a file is not as the write left it: an undo
// would take away what was written into it since.
var errTagChanged = because(Message{"reason.tag.changed", "the file was changed since its tags were written", "Why an undo cannot put the old tags of a file back: the file no longer has the size the app left it with, or no longer holds the tags the app wrote."})

// errTagNotRestored says that an undo did not get the file that was there
// before its tags were written: the file is left as the undo found it.
var errTagNotRestored = because(Message{"reason.tag.unrestored", "what it held before does not come out as it was", "Why an undo leaves a file as it is, after a colon: the app put together what the file held before its tags were written, and the result is not that file, byte for byte. It is unexpected."})

// writeTags writes the changes into the tags of a file. What it replaces
// is kept in the file undo first; no file undo is made when nothing in
// the file changes.
func writeTags(path string, changes []TagChange, undo string) error {
	set := map[tagField]string{}
	for _, c := range changes {
		field := tagWriteFields[c.Field]
		if field == 0 {
			return errTagForm(c.Field)
		}
		set[field] = c.To
	}
	file, info, err := openSong(path)
	if err != nil {
		return err
	}
	defer file.Close()
	var edit tagEdit
	switch {
	case hasExtension(path, ".flac"):
		edit, err = flacEdit(file, info.Size(), set)
	case hasExtension(path, ".mp3"):
		edit, err = id3Edit(file, info.Size(), set)
	default:
		err = because(Message{"reason.tag.kind", "tags can be written into MP3 and FLAC files only", "Why a rule that writes a tag fails on a file: the file is of another kind, or a folder."})
	}
	if err != nil {
		return err
	}
	was := tagEdit{old: int64(len(edit.head)), head: make([]byte, edit.old), tail: make([]byte, len(edit.tail))}
	if _, err := file.ReadAt(was.head, 0); err != nil {
		return err
	}
	if _, err := file.ReadAt(was.tail, info.Size()-int64(len(was.tail))); err != nil {
		return err
	}
	if string(was.head) == string(edit.head) && string(was.tail) == string(edit.tail) {
		return nil
	}
	sum, err := sumOf(io.NewSectionReader(file, 0, info.Size()))
	if err != nil {
		return err
	}
	if err := keepTagUndo(undo, info.Size(), was, sum, sumOfParts(edit.head, edit.tail)); err != nil {
		return err
	}
	return edit.apply(path, file, info, nil)
}

// sumOfParts is the sum of the bytes at the start of a file and of those
// at its end, read as one.
func sumOfParts(head, tail []byte) (sum tagSum) {
	hash := sha256.New()
	hash.Write(head)
	hash.Write(tail)
	hash.Sum(sum[:0])
	return sum
}

// keptTagUndo reports whether a write kept what it replaced: it keeps
// nothing where the file holds the same bytes afterwards.
func keptTagUndo(undo string) bool {
	_, err := os.Lstat(undo)
	return err == nil
}

// openSong opens a file to read its tags and to write them. The name is
// looked at first: a link is not followed, and a pipe would never open.
// What opens must be what was looked at. The file is opened for writing,
// which gives a protected file the same answer on every system: one that
// is written anew would take the name of the old one whatever the old one
// allows, on some systems and not on others. A change in place is written
// through this same handle, so it reaches the file that was read.
func openSong(path string) (*os.File, os.FileInfo, error) {
	entry, err := os.Lstat(path)
	if err != nil {
		return nil, nil, err
	}
	switch {
	case entry.IsDir():
		return nil, nil, because(Message{"reason.tag.kind", "tags can be written into MP3 and FLAC files only", "Why a rule that writes a tag fails on a file: the file is of another kind, or a folder."})
	case !entry.Mode().IsRegular():
		return nil, nil, errTagLink
	}
	file, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return nil, nil, err
	}
	info, err := file.Stat()
	if err == nil && !os.SameFile(entry, info) {
		err = errTagMeanwhile
	}
	if err != nil {
		file.Close()
		return nil, nil, err
	}
	return file, info, nil
}

// keepTagUndo writes down what a write is about to replace: how long the
// file is, how many bytes its new start has, the sum of the whole file,
// the sum of the bytes the write puts at its start and at its end, and
// the bytes of its old start and of its old end. The file is on the disk
// before the write starts.
func keepTagUndo(path string, size int64, was tagEdit, sum, written tagSum) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	out, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	head := []byte(tagUndoMark)
	head = binary.BigEndian.AppendUint64(head, uint64(size))
	head = binary.BigEndian.AppendUint64(head, uint64(was.old))
	head = binary.BigEndian.AppendUint64(head, uint64(len(was.head)))
	head = binary.BigEndian.AppendUint64(head, uint64(len(was.tail)))
	head = append(head, sum[:]...)
	head = append(head, written[:]...)
	for _, part := range [][]byte{head, was.head, was.tail} {
		if _, err := out.Write(part); err != nil {
			out.Close()
			return err
		}
	}
	if err := syncFile(out); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// tagUndo is what was kept of a file before a write.
type tagUndo struct {
	size int64   // how long the file was
	back tagEdit // puts its old bytes back
	sum  tagSum  // of the whole file as it was
	// written is the sum of the bytes the write put at the start of the
	// file and at its end. It is nil in what brr 1.0 kept.
	written *tagSum
}

// readTagUndo reads what keepTagUndo wrote.
func readTagUndo(path string) (kept tagUndo, err error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return kept, err
	}
	const mark = len(tagUndoMark)
	head := mark + 32 + 2*len(kept.sum)
	switch {
	case len(data) < mark:
		return kept, errTagUndoDamaged
	case string(data[:mark]) == tagUndoMark:
		kept.written = new(tagSum)
	case string(data[:mark]) == tagUndoMark1:
		head -= len(kept.sum)
	default:
		return kept, errTagUndoDamaged
	}
	if len(data) < head {
		return kept, errTagUndoDamaged
	}
	numbers := data[mark:head]
	kept.size, kept.back.old = int64(binary.BigEndian.Uint64(numbers)), int64(binary.BigEndian.Uint64(numbers[8:]))
	first, last := binary.BigEndian.Uint64(numbers[16:]), binary.BigEndian.Uint64(numbers[24:])
	if first > uint64(len(data)-head) || last != uint64(len(data)-head)-first {
		return kept, errTagUndoDamaged
	}
	copy(kept.sum[:], numbers[32:])
	if kept.written != nil {
		copy(kept.written[:], numbers[32+len(kept.sum):])
	}
	kept.back.head, kept.back.tail = data[head:head+int(first)], data[head+int(first):]
	return kept, nil
}

// after is how long the file is once the write is made.
func (u tagUndo) after() int64 { return u.size - int64(len(u.back.head)) + u.back.old }

// tagsWritten reports whether a write that was noted and never confirmed
// reached the file. It did not when nothing was kept for its undo: that
// is written first. Where the new tags took the room of the old ones the
// file has its old size either way, and putting the old bytes back is
// right in both cases.
func tagsWritten(path, undo string) (bool, error) {
	kept, err := readTagUndo(undo)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	info, err := os.Lstat(path)
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() {
		return false, errTagMeanwhile // a link or a folder has taken the name
	}
	return info.Size() == kept.after(), nil
}

// restoreTags puts back what a write replaced. A file that is not as the
// write left it was changed since, and is left alone: one of another
// size, and one that holds other bytes where a confirmed write put its
// own. A write that was never confirmed may have stopped half-way, so
// those bytes say nothing of it. A file that does not come out with the
// sum it had before the write is left alone too: see apply.
//
// A write keeps nothing where it changes nothing, so nothing kept is
// nothing to put back. A step that did keep what it replaced, and lost
// it since, cannot be put back, and says so.
func restoreTags(path, undo string, step tagStep) error {
	kept, err := readTagUndo(undo)
	if errors.Is(err, os.ErrNotExist) {
		if step == tagStepKept {
			return errTagUndoMissing
		}
		return nil // the write changed nothing
	}
	if err != nil {
		return err
	}
	file, info, err := openSong(path)
	if err != nil {
		return err
	}
	defer file.Close()
	back := kept.back
	if info.Size() != kept.after() {
		return errTagChanged
	}
	if step != tagStepOpen && kept.written != nil {
		head, tail := make([]byte, back.old), make([]byte, len(back.tail))
		if _, err := file.ReadAt(head, 0); err != nil {
			return err
		}
		if _, err := file.ReadAt(tail, info.Size()-int64(len(tail))); err != nil {
			return err
		}
		if sumOfParts(head, tail) != *kept.written {
			return errTagChanged
		}
	}
	return back.apply(path, file, info, &kept.sum)
}

// apply makes the change. Where the new start is as long as the old one
// it is written in its place, and a write that fails part-way puts back
// what it found. Where it is not, the file is written anew beside the old
// one, with the sound copied as it is, and then takes its name: at no
// moment is there half a file under that name.
//
// want, for an undo, is the sum the file must have afterwards. What the
// change would give is held against it first: in a file that is written
// anew before the new file takes the name, and in one that is written in
// place before a byte of it changes, and once more on the file as the
// disk gives it back. A file that does not come out with that sum stays
// as it was found, and the error is errTagNotRestored.
func (e tagEdit) apply(path string, file *os.File, info os.FileInfo, want *tagSum) error {
	size := info.Size()
	if e.old < 0 || e.old+int64(len(e.tail)) > size {
		return errTagDamaged
	}
	// result is what the file holds once the change is made: the new
	// start, what lies between as it is, and the new end.
	result := func() io.Reader {
		return io.MultiReader(bytes.NewReader(e.head), io.NewSectionReader(file, e.old, size-e.old-int64(len(e.tail))), bytes.NewReader(e.tail))
	}
	if int64(len(e.head)) == e.old {
		if want != nil {
			if got, err := sumOf(result()); err != nil {
				return err
			} else if got != *want {
				return errTagNotRestored
			}
		}
		// What is there now is kept at hand, to put back.
		found := tagEdit{old: e.old, head: make([]byte, e.old), tail: make([]byte, len(e.tail))}
		if _, err := file.ReadAt(found.head, 0); err != nil {
			return err
		}
		if _, err := file.ReadAt(found.tail, size-int64(len(found.tail))); err != nil {
			return err
		}
		err := e.inPlace(file, size)
		if err == nil && want != nil {
			if got, failed := sumOf(io.NewSectionReader(file, 0, size)); failed != nil || got != *want {
				err = errTagNotRestored
			}
		}
		if err != nil {
			_ = found.inPlace(file, size) // as it was found
		}
		return err
	}
	out, err := os.CreateTemp(filepath.Dir(path), ".brr-*.tmp")
	if err != nil {
		return err
	}
	fail := func(err error) error {
		out.Close()
		os.Remove(out.Name())
		return err
	}
	sum, to := sha256.New(), io.Writer(out)
	if want != nil {
		to = io.MultiWriter(out, sum)
	}
	if _, err := io.Copy(to, result()); err != nil {
		return fail(err)
	}
	if want != nil && !bytes.Equal(sum.Sum(nil), want[:]) {
		return fail(errTagNotRestored)
	}
	if err := out.Chmod(info.Mode().Perm()); err != nil {
		return fail(err)
	}
	if err := syncFile(out); err != nil {
		return fail(err)
	}
	if err := out.Close(); err != nil {
		os.Remove(out.Name())
		return err
	}
	// A long file takes a while to copy. One that another program changed
	// or replaced in that time keeps what it has now: the copy is dropped.
	current, err := os.Lstat(path)
	if err == nil && (!os.SameFile(info, current) || current.Size() != size || !current.ModTime().Equal(info.ModTime())) {
		err = errTagMeanwhile
	}
	if err != nil {
		os.Remove(out.Name())
		return err
	}
	file.Close() // Windows gives a name to another file only once nothing holds the old one open
	if err := os.Rename(out.Name(), path); err != nil {
		os.Remove(out.Name())
		return err
	}
	return nil
}

// inPlace writes the new start and the new end over the old ones, which
// are as long.
func (e tagEdit) inPlace(file *os.File, size int64) error {
	if _, err := file.WriteAt(e.head, 0); err != nil {
		return err
	}
	if len(e.tail) > 0 {
		if _, err := file.WriteAt(e.tail, size-int64(len(e.tail))); err != nil {
			return err
		}
	}
	return syncFile(file)
}
