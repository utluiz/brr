package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"brr/core"
	"brr/regexlib"
)

const sourcesDir = "../../regexlib/sources"

// regexlib/library.json is what the collections give: it is written by
// this command, never by hand.
func TestTheLibraryIsWhatTheSourcesGive(t *testing.T) {
	want, _, err := build(sourcesDir)
	if err != nil {
		t.Fatal(err)
	}
	have, err := os.ReadFile("../../regexlib/library.json")
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(have, want) {
		t.Error("regexlib/library.json is not what the sources give; write it again with: mise run regexes")
	}
}

// A collection comes with the text of its licence and with where it is
// from, and no folder is there that the library is not made from.
func TestEveryCollectionSaysWhereItIsFromAndUnderWhichLicence(t *testing.T) {
	known := map[string]bool{}
	for _, s := range sources {
		known[s.ID] = true
		if s.Licence == "" {
			t.Errorf("%s names no licence", s.ID)
		}
		if s.ID == regexlib.Own {
			continue
		}
		if s.URL == "" {
			t.Errorf("%s does not say where it is published", s.ID)
		}
		said, err := os.ReadFile(filepath.Join(sourcesDir, s.ID, "SOURCE.txt"))
		if err != nil {
			t.Errorf("%s: %v", s.ID, err)
			continue
		}
		for _, line := range []string{"Repository: " + s.URL, "Licence: " + s.Licence, "Commit: "} {
			if !strings.Contains(string(said), line) {
				t.Errorf("%s/SOURCE.txt does not say %q", s.ID, line)
			}
		}
		if licence, err := os.ReadFile(filepath.Join(sourcesDir, s.ID, "LICENSE")); err != nil || len(licence) < 200 {
			t.Errorf("%s has no text of its licence", s.ID)
		}
	}
	folders, err := os.ReadDir(sourcesDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, folder := range folders {
		if !known[folder.Name()] {
			t.Errorf("regexlib/sources/%s is in no collection of sources.go", folder.Name())
		}
	}
	if len(sources) < 10 {
		t.Errorf("only %d collections", len(sources))
	}
}

// Only a licence that lets the app be sold with the patterns: none that
// asks for the app's own source, and none that forbids selling.
func TestNoCollectionAsksMoreThanItsNotice(t *testing.T) {
	allowed := map[string]bool{"MIT": true, "Apache-2.0": true, "BSD-3-Clause": true, "BSD-2-Clause": true, "ISC": true, "CC0-1.0": true, "Unlicense": true}
	for _, s := range sources {
		if !allowed[s.Licence] {
			t.Errorf("%s is under %s", s.ID, s.Licence)
		}
	}
}

// The app's own patterns are written for file names: each finds, in its
// example, exactly what it says it finds.
func TestTheOwnPatternsFindWhatTheySay(t *testing.T) {
	all, err := readOwnFile(filepath.Join(sourcesDir, regexlib.Own))
	if err != nil {
		t.Fatal(err)
	}
	if len(all) < 80 {
		t.Errorf("only %d patterns", len(all))
	}
	titles := map[string]bool{}
	for _, e := range all {
		if titles[e.Title] {
			t.Errorf("two patterns are called %q", e.Title)
		}
		titles[e.Title] = true
		if e.Description == "" || e.Example == "" || len(e.Tags) == 0 {
			t.Errorf("%q lacks a description, an example or tags", e.Title)
		}
		pattern, problem := core.ReadPattern(e.Pattern, false)
		if problem != nil {
			t.Errorf("%q: %s is not read: %s", e.Title, e.Pattern, problem.Message)
			continue
		}
		pieces, err := pattern.Find(e.Example)
		if err != nil {
			t.Errorf("%q: %v", e.Title, err)
			continue
		}
		found := []string{}
		for _, piece := range pieces {
			if piece.Match {
				found = append(found, piece.Text)
			}
		}
		if !reflect.DeepEqual(found, e.Finds) {
			t.Errorf("%q: %s finds %q in %q, and says %q", e.Title, e.Pattern, found, e.Example, e.Finds)
		}
	}
}

func TestAPatternIsReadFromCode(t *testing.T) {
	for text, want := range map[string]string{
		`/^a[/]b\/c$/gi, rest`: `/^a[/]b\/c$/gi`,
		`/a/`:                  `/a/`,
		`/a` + "\n" + `/`:      "",
		`a/b/`:                 "",
	} {
		if got, _ := literal(text); got != want {
			t.Errorf("literal(%q) = %q, want %q", text, got, want)
		}
	}
	if got := unescaped(`\\d\"\.\n`, false); got != `\d".\n` {
		t.Errorf("as JavaScript: %q", got)
	}
	if got := unescaped(`\\b\d\'\.`, true); got != `\b\d'\.` {
		t.Errorf("as Python: %q", got)
	}
	if got, rest, ok := pyStrings(` ('a\d|'` + "\n" + `  r"b\\")), re.I)`); !ok || got != `a\d|b\\` || !strings.HasPrefix(rest, "))") {
		t.Errorf("pyStrings: %q, %q, %v", got, rest, ok)
	}
	if got := fromPython(`(?P<a>x)(?P=a)`); got != `(?<a>x)\k<a>` {
		t.Errorf("fromPython: %q", got)
	}
	if got := compact("^a [ #]\\ b   # a comment\n  (c)$"); got != `^a[ #]\ b(c)$` {
		t.Errorf("compact: %q", got)
	}
	if got := patternIn(`str.match(/<a\s+href/i)[1]`); got != `/<a\s+href/i` {
		t.Errorf("patternIn: %q", got)
	}
	for name, want := range map[string]string{"hex_color": "Hex color", "FourDigitYear": "Four digit year", "IPv4": "IPv4", "ISO8601_TIMEZONE": "ISO 8601 timezone", "btc_address": "BTC address"} {
		if got := titled(name); got != want {
			t.Errorf("titled(%q) = %q, want %q", name, got, want)
		}
	}
}

// What is no pattern for a person to pick is left out, and says why.
func TestWhatTheLibraryLeavesOut(t *testing.T) {
	for pattern, why := range map[string]string{
		"":                       "without a pattern",
		"a\nb":                   "on several lines",
		strings.Repeat("a", 601): "too long",
		`(a`:                     "not read by the engine",
		`[0-9]\{3\}`:             "written for another dialect",
		`^\w{MIN_CHARS,MAX}$`:    "a template",
	} {
		if _, got := tidy(regexlib.Entry{Title: "A title", Pattern: pattern}); got != why {
			t.Errorf("%q is left out for %q, want %q", pattern, got, why)
		}
	}
	if _, why := tidy(regexlib.Entry{Pattern: "a"}); why != "without a title" {
		t.Errorf("no title: %q", why)
	}
	e, why := tidy(regexlib.Entry{Title: " Some  title ", Pattern: `/^a\d$/gi`, Description: ":", Example: "b1", Tags: []string{" Date ", ""}})
	if why != "" || e.Title != "Some title" || e.Pattern != `(?i)^a\d$` || e.Description != "" || e.Example != "" || !reflect.DeepEqual(e.Tags, []string{"date"}) {
		t.Errorf("tidied to %+v (%s)", e, why)
	}
}
