// Package regexlib is a library of ready-made regular expressions, kept
// in the program: the app's own, written for file names, and those of
// open collections (sources/, each with its licence). The window's pattern
// editor searches it; nothing is asked of the internet.
//
// library.json is made from sources/ by tools/regexlib ("mise run
// regexes"), never written by hand. Every pattern in it is one the engine
// reads: the others are left out when the file is made.
package regexlib

import (
	_ "embed"
	"encoding/json"
	"sort"
	"strings"
	"sync"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

//go:embed library.json
var data []byte

// Own is the id of the app's own source: patterns written for file names.
// They come first where nothing is searched for, and first among equals.
const Own = "brr"

// Entry is one pattern of the library.
type Entry struct {
	Title   string `json:"title"`
	Pattern string `json:"pattern"`
	// Description says what the pattern finds. The collections write
	// theirs in English, and so does the app.
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	// Source is the id of the Source the entry came from.
	Source string `json:"source"`
	// Example is a text that the pattern finds something in, where the
	// source gives one.
	Example string `json:"example,omitempty"`
}

// Source is a collection the library was made from.
type Source struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// URL is where the collection is published.
	URL string `json:"url,omitempty"`
	// Licence is its licence as an SPDX identifier, and Copyright its
	// copyright line: the texts are in sources/ and in the notices that
	// ship with the app.
	Licence   string `json:"licence"`
	Copyright string `json:"copyright,omitempty"`
	// Count is how many of its patterns the library holds.
	Count int `json:"count"`
}

// Library is the whole of it.
type Library struct {
	Sources []Source `json:"sources"`
	Entries []Entry  `json:"entries"`

	read []words // what a search reads of each entry
}

// words are the words of an entry, as a search compares them.
type words struct {
	title, tags, rest []string
	pattern           string
}

var (
	once   sync.Once
	loaded *Library
)

// Load returns the library. It is read once.
func Load() *Library {
	once.Do(func() {
		lib, err := Read(data)
		if err != nil {
			panic("regexlib: library.json cannot be read: " + err.Error()) // a test would have failed
		}
		loaded = lib
	})
	return loaded
}

// Read reads a library as library.json holds it.
func Read(data []byte) (*Library, error) {
	lib := &Library{}
	if err := json.Unmarshal(data, lib); err != nil {
		return nil, err
	}
	lib.read = make([]words, len(lib.Entries))
	for i, e := range lib.Entries {
		lib.read[i] = words{title: wordsOf(e.Title), tags: wordsOf(strings.Join(e.Tags, " ")),
			rest: wordsOf(e.Description + " " + e.Example), pattern: strings.ToLower(e.Pattern)}
	}
	return lib, nil
}

// Source returns the source with an id.
func (l *Library) Source(id string) (Source, bool) {
	for _, s := range l.Sources {
		if s.ID == id {
			return s, true
		}
	}
	return Source{}, false
}

// wordsOf cuts a text into the words a search compares: letters and
// digits, in lower case and without accents.
func wordsOf(text string) []string {
	text = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1 // an accent, apart from its letter
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(text))
	return strings.FieldsFunc(text, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	})
}

// How much a word of the search counts for where it is found.
const (
	inTitle   = 8
	inTags    = 5
	inRest    = 2
	inPattern = 3 // the search, as it is typed, is part of the pattern: "\d{4}"
	whole     = 2 // the word is a whole word there, not the start of one
	ownFirst  = 3 // the app's own patterns are the ones written for file names
	allTitle  = 2 // the search is the title
)

// Search returns the entries that a search finds, the best first, limit of
// them at most, and how many there are in all. Every word of the search
// must be in an entry: at the start of a word of its title, its tags, its
// description or its example. A search that is part of a pattern, typed as
// it is, finds that pattern too. An empty search finds every entry, the
// app's own first.
func (l *Library) Search(query string, limit int) (found []Entry, total int) {
	typed := strings.ToLower(strings.TrimSpace(query))
	asked := wordsOf(query)
	type hit struct{ at, score int }
	var hits []hit
	for i := range l.Entries {
		entry, read := &l.Entries[i], &l.read[i]
		score := 0
		if typed != "" {
			// A search with signs in it is tried on the pattern itself.
			if len(typed) >= 2 && strings.ContainsFunc(typed, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != ' ' }) &&
				strings.Contains(read.pattern, typed) {
				score = inPattern * len(asked)
				if score == 0 {
					score = inPattern
				}
			} else {
				if len(asked) == 0 {
					continue
				}
				for _, word := range asked {
					best := read.worth(word)
					if best == 0 && len(word) > 3 && strings.HasSuffix(word, "s") {
						best = read.worth(strings.TrimSuffix(word, "s")) // "dates" finds a date
					}
					if best == 0 {
						score = 0
						break
					}
					score += best
				}
				if score == 0 {
					continue
				}
				if strings.Join(read.title, " ") == strings.Join(asked, " ") {
					score += allTitle
				}
			}
		}
		if entry.Source == Own {
			score += ownFirst
		}
		hits = append(hits, hit{i, score})
	}
	sort.SliceStable(hits, func(a, b int) bool { return hits[a].score > hits[b].score })
	total = len(hits)
	if limit > 0 && len(hits) > limit {
		hits = hits[:limit]
	}
	found = make([]Entry, len(hits))
	for i, h := range hits {
		found[i] = l.Entries[h.at]
	}
	return found, total
}

// worth is what a word of the search counts for in an entry: the most of
// what it counts for in the title, the tags and the rest.
func (w *words) worth(word string) int {
	return max(starts(w.title, word, inTitle), starts(w.tags, word, inTags), starts(w.rest, word, inRest))
}

// starts is what a word of the search counts for among the words of a
// part: found as a whole word, at the start of one, or not at all.
func starts(have []string, word string, worth int) int {
	best := 0
	for _, w := range have {
		switch {
		case w == word:
			return worth + whole
		case strings.HasPrefix(w, word):
			best = worth
		}
	}
	return best
}
