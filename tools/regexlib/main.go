// Command regexlib writes regexlib/library.json: the library of ready-made
// regular expressions that the app's pattern editor searches.
//
// It is made from the collections under regexlib/sources/, one folder
// each: the collection's files as it publishes them, and its licence.
// Nothing is downloaded here. A pattern goes into the library if the
// engine reads it; the same pattern is taken once, from the first
// collection that has it.
//
//	go run ./tools/regexlib            write the file
//	go run ./tools/regexlib -check     fail if the file is not what the sources give
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"

	"brr/core"
	"brr/regexlib"
)

// source is a collection, and how its files are read.
type source struct {
	regexlib.Source
	// read returns the entries of the collection, whose files are in dir.
	read func(dir string) ([]regexlib.Entry, error)
}

// What an entry may be at most. A longer pattern is one for a program,
// not for a person to pick and adapt.
const (
	maxPattern     = 600
	maxTitle       = 90
	maxDescription = 320
)

func main() {
	check := flag.Bool("check", false, "fail if regexlib/library.json is not what the sources give")
	flag.Parse()
	root, err := moduleRoot()
	if err != nil {
		fail(err)
	}
	out, notes, err := build(filepath.Join(root, "regexlib", "sources"))
	if err != nil {
		fail(err)
	}
	file := filepath.Join(root, "regexlib", "library.json")
	if *check {
		if have, _ := os.ReadFile(file); !bytes.Equal(have, out) {
			fail(fmt.Errorf("%s is not what the sources give; write it again with: mise run regexes", file))
		}
		return
	}
	for _, note := range notes {
		fmt.Println(note)
	}
	if err := os.WriteFile(file, out, 0o644); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "regexlib:", err)
	os.Exit(1)
}

// moduleRoot is the folder of go.mod, from the folder the command runs in.
func moduleRoot() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", err
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no go.mod above %s", dir)
		}
		dir = parent
	}
}

// build makes the library from the collections under dir, and notes for
// each how many of its patterns were taken and why the others were not.
func build(dir string) ([]byte, []string, error) {
	lib := regexlib.Library{}
	seen := map[string]bool{}
	var notes []string
	for _, s := range sources {
		folder := filepath.Join(dir, s.ID)
		if s.ID != regexlib.Own {
			if _, err := os.Stat(filepath.Join(folder, "LICENSE")); err != nil {
				return nil, nil, fmt.Errorf("%s has no LICENSE: a collection comes with the text of its licence", folder)
			}
		}
		entries, err := s.read(folder)
		if err != nil {
			return nil, nil, fmt.Errorf("%s: %w", s.ID, err)
		}
		left := map[string]int{}
		for _, e := range entries {
			e, why := tidy(e)
			if why == "" && seen[e.Pattern] {
				why = "in an earlier collection"
			}
			if why != "" {
				left[why]++
				continue
			}
			seen[e.Pattern] = true
			e.Source = s.ID
			lib.Entries = append(lib.Entries, e)
			s.Count++
		}
		if s.Count == 0 {
			return nil, nil, fmt.Errorf("%s: none of its %d patterns could be taken: %v", s.ID, len(entries), left)
		}
		lib.Sources = append(lib.Sources, s.Source)
		note := fmt.Sprintf("%-14s %4d of %4d", s.ID, s.Count, len(entries))
		for why, n := range left {
			note += fmt.Sprintf("; %d %s", n, why)
		}
		notes = append(notes, note)
	}
	out, err := written(lib)
	return out, notes, err
}

// written is the library as its file holds it: a source and an entry to a
// line, so that a change to one shows as one line.
func written(lib regexlib.Library) ([]byte, error) {
	var b bytes.Buffer
	line := func(value any) error {
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		return enc.Encode(value) // ends the line
	}
	list := func(name string, n int, at func(i int) any) error {
		b.WriteString(`"` + name + `": [` + "\n")
		for i := 0; i < n; i++ {
			if err := line(at(i)); err != nil {
				return err
			}
			if i < n-1 {
				b.Truncate(b.Len() - 1)
				b.WriteString(",\n")
			}
		}
		b.WriteString("]")
		return nil
	}
	b.WriteString("{\n")
	if err := list("sources", len(lib.Sources), func(i int) any { return lib.Sources[i] }); err != nil {
		return nil, err
	}
	b.WriteString(",\n")
	if err := list("entries", len(lib.Entries), func(i int) any { return lib.Entries[i] }); err != nil {
		return nil, err
	}
	b.WriteString("\n}\n")
	return b.Bytes(), nil
}

var (
	spaces = regexp.MustCompile(`\s+`)
	// A pattern written between slashes, with flags after it, as JavaScript,
	// PHP and Perl write one.
	slashed = regexp.MustCompile(`^/(.+)/([a-zA-Z]*)$`)
	// How many times, as grep and sed write it: \{3\}. The engine reads the
	// braces as characters to find, and so finds nothing.
	countedAsGrep = regexp.MustCompile(`\\\{\d+(,\d*)?\\\}`)
	// A place to fill in, as {MIN,MAX}: the pattern is a template.
	toFillIn = regexp.MustCompile(`\{[A-Z_]{3,}(,[A-Z_]{3,})?\}`)
	letter   = regexp.MustCompile(`\pL`)
)

// tidy makes an entry what the library holds, or says why it is left out.
func tidy(e regexlib.Entry) (regexlib.Entry, string) {
	e.Title = short(e.Title, maxTitle)
	e.Description = short(e.Description, maxDescription)
	e.Example = strings.TrimSpace(e.Example)
	if strings.ContainsAny(e.Example, "\r\n") || utf8.RuneCountInString(e.Example) > 120 {
		e.Example = ""
	}
	if e.Description == e.Title || !letter.MatchString(e.Description) {
		e.Description = ""
	}
	var tags []string
	for _, tag := range e.Tags {
		if tag = strings.ToLower(strings.TrimSpace(tag)); tag != "" {
			tags = append(tags, tag)
		}
	}
	e.Tags = tags

	pattern := strings.TrimSpace(e.Pattern)
	if parts := slashed.FindStringSubmatch(pattern); parts != nil {
		if _, problem := core.ReadPattern(parts[1], false); problem == nil {
			pattern = parts[1]
			if strings.ContainsAny(parts[2], "iI") && !strings.HasPrefix(pattern, "(?i)") {
				pattern = "(?i)" + pattern
			}
		}
	}
	e.Pattern = pattern
	switch {
	case e.Title == "":
		return e, "without a title"
	case pattern == "":
		return e, "without a pattern"
	case strings.ContainsAny(pattern, "\r\n"):
		return e, "on several lines"
	case utf8.RuneCountInString(pattern) > maxPattern:
		return e, "too long"
	case countedAsGrep.MatchString(pattern):
		return e, "written for another dialect"
	case toFillIn.MatchString(pattern):
		return e, "a template"
	}
	read, problem := core.ReadPattern(pattern, false)
	if problem != nil {
		return e, "not read by the engine"
	}
	// An example that the pattern finds nothing in would mislead.
	if e.Example != "" {
		if found, err := read.Matches(e.Example); err != nil || !found {
			e.Example = ""
		}
	}
	return e, ""
}

// short is a text on one line, cut at a word where it is too long.
func short(text string, most int) string {
	text = strings.TrimSpace(spaces.ReplaceAllString(text, " "))
	if utf8.RuneCountInString(text) <= most {
		return text
	}
	runes := []rune(text)[:most]
	if at := strings.LastIndexByte(string(runes), ' '); at > most/2 {
		return strings.TrimRight(string(runes)[:at], " ,;:.") + "…"
	}
	return string(runes) + "…"
}

// own is a pattern of the app's own collection, as its file writes it.
type own struct {
	regexlib.Entry
	// Finds is what the pattern matches in Example, in order: the tests
	// hold the collection to it.
	Finds []string `json:"finds"`
	// On is "full" for a pattern that is meant for the whole name,
	// extension included.
	On string `json:"on,omitempty"`
}

// readOwnFile reads the app's own collection: patterns written for file names.
func readOwnFile(dir string) ([]own, error) {
	data, err := os.ReadFile(filepath.Join(dir, "patterns.json"))
	if err != nil {
		return nil, err
	}
	var all []own
	if err := json.Unmarshal(data, &all); err != nil {
		return nil, err
	}
	return all, nil
}

func readOwn(dir string) ([]regexlib.Entry, error) {
	all, err := readOwnFile(dir)
	if err != nil {
		return nil, err
	}
	out := make([]regexlib.Entry, len(all))
	for i, e := range all {
		out[i] = e.Entry
	}
	return out, nil
}
