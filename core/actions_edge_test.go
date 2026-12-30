package core

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// chainOut runs one chain over names and says what happened, a panic included.
func chainOut(yaml string, names ...string) (out string) {
	defer func() {
		if x := recover(); x != nil {
			out = fmt.Sprintf("PANIC: %v", x)
		}
	}()
	p, _, ps := Load(strings.NewReader(actions(yaml)), YAML, "t.yaml")
	if len(ps) > 0 {
		return "LOAD " + codes(ps)
	}
	chain, ps := Compile(p)
	if HasErrors(ps) {
		return "COMPILE " + codes(ps)
	}
	run := newRunState()
	var res []string
	for i, name := range names {
		entry := FileEntry{Dir: "/top/d", Name: name, ModTime: time.Date(2024, 3, 15, 13, 4, 5, 0, time.UTC)}
		got, ps := chain.rename(newFileCtx(&entry, i, len(names), run))
		if len(ps) > 0 {
			got += " ISSUE"
		}
		res = append(res, got)
	}
	return strings.Join(res, " | ")
}

func TestActionsAtTheEdges(t *testing.T) {
	for _, c := range []struct {
		label, chain string
		names        []string
		want         string
	}{
		{"split once: emptied name then numbering", "- {type: template, text: \"\"}\n- {type: numbering}", []string{"IMG_1.jpg", "IMG_2.jpg"}, "1.jpg | 2.jpg"},
		{"split once: remove then suffix", "- {type: remove, text: abc}\n- {type: add_suffix, text: x}", []string{"abc.txt"}, "x.txt"},
		{"split once: extension target after empty name", "- {type: strip, class: letters}\n- {type: case, to: upper, target: extension}", []string{"abc.txt"}, ".TXT ISSUE"},
		{"split once: a dot added to a name with no extension", "- {type: add_suffix, text: \".v2\"}\n- {type: add_suffix, text: x}", []string{"abc"}, "abc.v2x"},
		{"remove_chars count overflow", `- {type: remove_chars, count: 9223372036854775807, at: 1}`, []string{"abc.txt"}, "a.txt"},
		{"occurrence min int", `- {type: remove, text: a, occurrence: -9223372036854775808}`, []string{"abc.txt"}, "abc.txt"},
		{"star matches once", `- {type: replace, find: "*", with: "$1_copy", wildcards: true}`, []string{"abc.txt"}, "abc_copy.txt"},
		{"dot star matches once", `- {type: regex, pattern: ".*", with: X}`, []string{"abc.txt"}, "X.txt"},
		{"digit star", `- {type: regex, pattern: "\\d*", with: N}`, []string{"a12b.txt"}, "NaNbN.txt"},
		{"empty token is found nowhere", `- {type: replace, find: "{ext}", with: X}`, []string{"README"}, "README"},
		{"empty token: insert after", `- {type: insert, text: "-", after: "{ext}"}`, []string{"README"}, "README"},
		{"whole words keep a decomposed accent", `- {type: replace, find: cafe, with: tea, whole_words: true}`, []string{"cafe\u0301 cafe.txt"}, "cafe\u0301 tea.txt"},
		{"wildcard reference past the wildcards", `- {type: replace, find: "price*", with: "US$5", wildcards: true}`, []string{"price10.txt"}, "COMPILE regex.group@/actions/0/with"},
		{"wildcard named reference", `- {type: replace, find: "price*", with: "${zz}", wildcards: true}`, []string{"price10.txt"}, "COMPILE regex.group@/actions/0/with"},
		{"wildcard reference in range", `- {type: replace, find: "price*", with: "US$$$1", wildcards: true}`, []string{"price10.txt"}, "US$10.txt"},
		{"date shift overflow", `- {type: reformat_date, to: "YYYY-MM-DD", shift: "+99999999999999999999d"}`, []string{"2024-03-15.txt"}, "COMPILE date.shift@/actions/0/shift"},
		{"uppercase leaves a custom alphabet", `- {type: numbering, format: custom, alphabet: "aA", uppercase: true, at: start, separator: ""}`, []string{"x", "y", "z"}, "aAx | Aay | AAz"},
	} {
		if got := chainOut(c.chain, c.names...); got != c.want {
			t.Errorf("%s\n   got: %q\n  want: %q", c.label, got, c.want)
		}
	}
}

func TestAWideSkipRangeIsLeftInOneJump(t *testing.T) {
	start := time.Now()
	got := chainOut(`- {type: numbering, skip: "1-3000000000"}`, "abc.txt")
	if took := time.Since(start); got != "abc_3000000001.txt" || took > time.Second {
		t.Errorf("got %q in %v, want abc_3000000001.txt at once", got, took)
	}
}

func TestASlowPatternIsTriedOnOneFileOnly(t *testing.T) {
	start := time.Now()
	long := strings.Repeat("a", 40) + "!.txt"
	got := chainOut(`- {type: regex, pattern: "(a+)+$", with: X}`, long, long, long, long)
	if took := time.Since(start); took > 3*time.Second || strings.Count(got, "ISSUE") != 4 {
		t.Errorf("4 files took %v (want one 2 s timeout), result %q", took, got)
	}
}

func TestAListMustBeUTF8(t *testing.T) {
	dir := t.TempDir()
	list := filepath.Join(dir, "names.txt")
	if err := os.WriteFile(list, []byte("caf\xe9\n"), 0o644); err != nil { // Windows-1252
		t.Fatal(err)
	}
	p := mustLoad(t, actions(`- {type: names_from_list, file: `+inYAML(list)+`}`))
	if _, ps := Compile(p); !HasErrors(ps) {
		t.Errorf("a list that is not UTF-8 was accepted")
	}
}

func TestAShiftInUTC(t *testing.T) {
	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skip(err)
	}
	old := time.Local
	time.Local = ny
	defer func() { time.Local = old }()
	chain := mustCompile(t, actions(`- {type: add_date, timezone: utc, format: "YYYY-MM-DD hh.mm", offset: "+1d"}`))
	entry := FileEntry{Dir: "/d", Name: "a.txt", ModTime: time.Date(2024, 3, 9, 12, 0, 0, 0, time.UTC)} // the day before clocks change in New York
	got, _ := chain.rename(newFileCtx(&entry, 0, 1, newRunState()))
	if !strings.Contains(got, "2024-03-10 12.00") {
		t.Errorf("got %q, want 2024-03-10 12.00 in it", got)
	}
}

func TestATableKeepsItsEmptyLines(t *testing.T) {
	for _, ext := range []string{".txt", ".csv", ".tsv"} {
		rows, err := parseList([]byte("one\n\r\n\nfour\n\"a\nb\"\n\n"), ext)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, row := range rows {
			got = append(got, row[0])
		}
		want := "one|||four|a\nb"
		if ext != ".csv" { // only CSV has quoting
			want = "one|||four|\"a|b\""
		}
		if s := strings.Join(got, "|"); s != want {
			t.Errorf("%s: got %q, want %q", ext, s, want)
		}
	}
	dir := t.TempDir()
	list := filepath.Join(dir, "names.csv")
	must(t, os.WriteFile(list, []byte("one\n\nthree\n"), 0o644))
	if got := chainOut(`- {type: names_from_list, file: `+inYAML(list)+`}`, "a.txt", "b.txt", "c.txt"); got != "one.txt | b.txt | three.txt" {
		t.Errorf("got %q, want one.txt | b.txt | three.txt", got)
	}
}

func TestSmallMessages(t *testing.T) {
	if got := chainOut(`- {type: random, chars: custom, alphabet: "aa"}`, "a.txt"); got != "COMPILE field.format@/actions/0/alphabet" {
		t.Errorf("random alphabet aa: got %q", got)
	}
	chain := mustCompile(t, actions(`- {type: rename_pairs, pairs: [[zzz.txt, x.txt]], on_miss: error}`))
	entry := FileEntry{Dir: "/d", Name: "a.txt"}
	_, ps := chain.rename(newFileCtx(&entry, 0, 1, newRunState()))
	if len(ps) != 1 || strings.Contains(ps[0].Message, "A.txt") {
		t.Errorf("miss message changes the file name: %v", ps)
	}
}
