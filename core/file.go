package core

import (
	"math/rand/v2"
	"path/filepath"
	"strconv"
	"time"

	"golang.org/x/text/unicode/norm"
)

// FileEntry is one item offered for renaming: a file, a folder or a link.
type FileEntry struct {
	// Dir is the folder that holds the item, as an absolute path.
	Dir string
	// Name is the item's current name.
	Name  string
	IsDir bool
	// NonRegular marks links, devices and pipes. They can be renamed, but
	// their contents must never be read or written as ordinary files.
	NonRegular bool
	Size       int64
	ModTime    time.Time
	// Created and Accessed are zero where the system does not record them.
	Created  time.Time
	Accessed time.Time
	// Contents holds what was read from inside the file, once Chain.Prepare
	// read it: the tags of a song, the date of a photo.
	Contents
	// Page holds what was read of a scanned page, once Chain.Prepare read
	// its picture: see page.go.
	Page *PageRead
	// page is the page number that Chain.Prepare settled on, or nil.
	page *pageCandidate
	// id is what the system knows the item by, where Scan learnt it: a run
	// tells with it whether the item of this name is still this one.
	id fileIdentity
}

// Path is the item's full path.
func (e FileEntry) Path() string { return filepath.Join(e.Dir, e.Name) }

// FileCtx is what an action may know about the file it is editing, beyond
// the text it is given.
type FileCtx struct {
	Entry *FileEntry
	// Index is the file's place in the list, from 0. Total is the list size.
	Index, Total int
	// Stem and Ext are the two parts of the original name, in NFC: the
	// form the steps see the name in.
	Stem, Ext string

	run    *runState
	leader int                // with group_by_stem: the file this one takes its numbers from, or -1
	step   int                // the step being run
	row    []string           // the list row an earlier step gave this file, for {column}
	rngs   map[int]*rand.Rand // the file's random source for each step
	form   nameForm           // the Unicode form a step asked for: see written
	tr     *tracer            // follows the characters of the name through the steps, when asked: see trace.go
	raw    bool               // a token gives its value as it is, for a tag, and not made fit for a name
	writes []TagChange        // what the steps write into the file's tags: see SetTag
}

// writeTag notes a value for a tag of the file. The last step that writes a
// tag decides what it gets.
func (ctx *FileCtx) writeTag(field, value string) {
	for i := range ctx.writes {
		if ctx.writes[i].Field == field {
			ctx.writes[i].To = value
			return
		}
	}
	ctx.writes = append(ctx.writes, TagChange{Field: field, To: value})
}

// nameForm is the Unicode form a new name is stored in.
type nameForm int

const (
	formOwn nameForm = iota // the form of the old name
	formNFC                 // a letter and its accent as one character
	formNFD                 // as two
)

// runState is shared by every file of one preview. It is what lets a
// counter count only the files that reach it, and gives "now" one value.
type runState struct {
	now  time.Time
	seqs map[string]*sequence
	// remember keeps the number each file got, for group_by_stem.
	remember bool
	// edits, if set, counts for each step the names it changed.
	edits []int
	// track says to follow the characters of each name: see trace.go.
	track bool
	// tooSlow holds, for a step whose pattern ran out of time on one file,
	// the error every later file gets without trying again.
	tooSlow map[int]error
	// reached holds, for each counter that fits its width to the list and
	// each of its groups, how many numbers its files take: see
	// Chain.measure. measuring is set while they are being counted.
	reached   map[string]int
	measuring bool
}

type sequence struct {
	next     int         // how many files have asked so far
	lastFile int         // the file that asked last, so asking twice gives one number
	given    map[int]int // the number each file got, when the run remembers them
	value    any         // extra state kept by the action
}

func newRunState() *runState {
	return &runState{now: time.Now(), seqs: map[string]*sequence{}}
}

func newFileCtx(entry *FileEntry, index, total int, run *runState) *FileCtx {
	stem, ext := splitName(norm.NFC.String(entry.Name), entry.IsDir)
	return &FileCtx{Entry: entry, Index: index, Total: total, Stem: stem, Ext: ext, run: run, leader: -1}
}

// sequence returns this step's counter for a group of files.
func (ctx *FileCtx) sequence(group string) *sequence {
	key := strconv.Itoa(ctx.step) + "\x00" + group
	s := ctx.run.seqs[key]
	if s == nil {
		s = &sequence{lastFile: -1}
		ctx.run.seqs[key] = s
	}
	return s
}

// seq numbers the files that reach the current step, from 0, separately
// for each group. A file skipped by only_if does not use up a number, and
// asking again for the same file gives the same number. A file that
// follows another (group_by_stem) gets that file's number.
func (ctx *FileCtx) seq(group string) int {
	s := ctx.sequence(group)
	if ctx.leader >= 0 {
		if n, ok := s.given[ctx.leader]; ok {
			return n
		}
	}
	if s.lastFile != ctx.Index {
		s.lastFile = ctx.Index
		s.next++
		if ctx.run.remember {
			if s.given == nil {
				s.given = map[int]int{}
			}
			s.given[ctx.Index] = s.next - 1
		}
	}
	return s.next - 1
}
