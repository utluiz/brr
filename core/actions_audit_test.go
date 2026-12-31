package core

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// The edge cases of docs/reference/audit.md that are about actions. A1, B5
// and the like only number the cases.

const cafeNFD = "cafe\u0301.txt" // café.txt with the accent stored on its own

// A1: names and the texts of the rules are compared in one form, and a
// name is written back in the form it had.
func TestAccentsAreComparedInOneForm(t *testing.T) {
	for _, c := range []struct{ label, chain, name, want string }{
		{"a typed é finds e and an accent", `- {type: replace, find: "é", with: e}`, cafeNFD, "cafe.txt"},
		{"and the other way round", "- {type: replace, find: \"e\u0301\", with: e}", "café.txt", "cafe.txt"},
		{"a pair", `- {type: rename_pairs, pairs: [["café.txt", coffee.txt]]}`, cafeNFD, "coffee.txt"},
		{"part of a pair", `- {type: rename_pairs, match: part, pairs: [["fé", fe]]}`, cafeNFD, "cafe.txt"},
		{"a letter is not found without its accent", `- {type: remove_prefix, text: cafe}`, cafeNFD, cafeNFD},
		{"an exception to the case", `- {type: case, to: upper, exceptions: "café"}`, cafeNFD, cafeNFD},
		{"an exception of one letter", `- {type: case, to: upper, exceptions: "é"}`, "e\u0301 x.txt", "e\u0301 X.txt"},
		{"a pattern", `- {type: regex, pattern: "é$", with: E}`, cafeNFD, "cafE.txt"},
		{"only_if", `- {type: add_prefix, text: x, only_if: "^café"}`, cafeNFD, "x" + cafeNFD},
		{"within", `- {type: case, to: upper, within: "fé"}`, cafeNFD, "caFE\u0301.txt"},
		{"a token in a search", `- {type: remove, text: "{name:3:4}"}`, cafeNFD, "caf.txt"},
		{"a new text takes the form of the name", `- {type: add_suffix, text: "_été"}`, cafeNFD, "cafe\u0301_e\u0301te\u0301.txt"},
		{"a name in one character stays so", "- {type: add_suffix, text: \"_e\u0301te\u0301\"}", "café.txt", "café_été.txt"},
		{"a name that is not changed comes back as it was", `- {type: replace, find: x, with: y}`, "e\u0301\u00e9.txt", "e\u0301\u00e9.txt"},
		{"the name as a token", `- {type: template, text: "{name}"}`, cafeNFD, cafeNFD},
		{"unicode_normalize is the step that changes the form", `- {type: unicode_normalize}`, cafeNFD, "café.txt"},
		{"and a later step keeps it", "- {type: unicode_normalize, form: nfd}\n- {type: add_suffix, text: \"é\"}", "café.txt", "cafe\u0301e\u0301.txt"},
	} {
		if got := chainOut(c.chain, c.name); got != c.want {
			t.Errorf("%s\n   got: %+q\n  want: %+q", c.label, got, c.want)
		}
	}

	// A step that changes nothing but the form did change the name.
	for name, want := range map[string]int{cafeNFD: 1, "café.txt": 0} {
		plan := preview(t, `  - {type: unicode_normalize}`, false, []string{name})
		if plan.Edits[0] != want {
			t.Errorf("%+q: unicode_normalize counts %d changed names, want %d", name, plan.Edits[0], want)
		}
	}
}

// A list of pairs keeps the form of a name, so the property test no
// longer renames a file to its own name in another form. This does.
func TestUnicodeNormalizeChangesTheFormOnDisk(t *testing.T) {
	dir, history := t.TempDir(), t.TempDir()
	touch(t, dir, cafeNFD)
	before := listing(t, dir)
	if before != cafeNFD+"="+cafeNFD {
		t.Skip("this disk stores names in a form of its own")
	}
	plan := scanAndPreview(t, dir, `  - {type: unicode_normalize}`)
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history})
	if got := listing(t, dir); !report.OK() || got != "café.txt="+cafeNFD {
		t.Fatalf("after apply: %+q, %+v", got, report)
	}
	undo := Undo(context.Background(), report.Journal, ApplyOptions{})
	if got := listing(t, dir); !undo.OK() || got != before {
		t.Errorf("after undo: %+q, %+v", got, undo)
	}
}

// A2: a step that leaves nothing of a name but its extension makes a
// hidden file. That is an error of the file, at the step.
func TestAnEmptiedNameIsAnError(t *testing.T) {
	const emptied = "0:name.empty:error"
	for _, c := range []struct{ label, chain, name, to, want, path string }{
		{"a step empties the name", `  - {type: remove, text: abc}`, "abc.txt", ".txt", emptied, "/actions/0"},
		{"the step that did it is named", "  - {type: add_prefix, text: a}\n  - {type: strip, class: letters}\n  - {type: case, to: upper, target: extension}",
			"bc.txt", ".TXT", emptied, "/actions/1"},
		{"a step for the whole name that changes nothing does not mend it", "  - {type: remove, text: abc}\n  - {type: sanitize}", "abc.txt", ".txt", emptied, "/actions/0"},
		{"a later step gives a name", "  - {type: template, text: \"\"}\n  - {type: add_suffix, text: x}", "abc.txt", "x.txt", "", ""},
		{"a dot name written on purpose", `  - {type: template, text: .gitignore, target: full}`, "abc.txt", ".gitignore", "", ""},
		{"a name that was a dot name already", `  - {type: remove, text: .hidden}`, ".hidden.txt", ".txt", "", ""},
		{"a dot name that keeps its name", `  - {type: add_suffix, text: x}`, ".gitignore", ".gitignorex", "", ""},
		{"no extension: the name is empty, which is said once", `  - {type: remove, text: abc}`, "abc", "", emptied, ""},
	} {
		plan := preview(t, c.chain, false, []string{c.name})
		item := plan.Items[0]
		if got := issues(plan); item.To != c.to || got != c.want {
			t.Errorf("%s: got %q with %q, want %q with %q", c.label, item.To, got, c.to, c.want)
			continue
		}
		if c.want != "" && item.Issues[0].Path != c.path {
			t.Errorf("%s: the problem is at %q, want %q", c.label, item.Issues[0].Path, c.path)
		}
	}
}

// D1: the text that stands in for an empty token may hold tokens.
func TestATokenAsFallback(t *testing.T) {
	for _, c := range []struct {
		label, chain string
		names        []string
		want         string
	}{
		{"a token", `- {type: template, text: "{ext|{name}}"}`, []string{"a.txt", "README"}, "txt.txt | README"},
		{"text and a token", `- {type: template, text: "{ext|no {name:2}!}"}`, []string{"README"}, "no RE!"},
		{"a fallback in a fallback", `- {type: template, text: "{ext|{ext|{name:1}}}-"}`, []string{"abc"}, "a-"},
		{"text after it", `- {type: add_suffix, text: "-{ext|{name}}}}"}`, []string{"ab"}, "ab-ab}"},
		{"a literal brace in it", `- {type: add_suffix, text: "{ext|{{}"}`, []string{"ab"}, "ab{"},
		{"in a text to find", `- {type: remove, text: "{ext|{name:1}}"}`, []string{"abab", "txt-a.txt"}, "bb | -a.txt"},
		{"its text is never a wildcard", `- {type: replace, find: "{ext|*}b", with: "[$1]", wildcards: true}`, []string{"a*b"}, "COMPILE regex.group@/actions/0/with"},
		{"an unknown token in it", `- {type: add_suffix, text: "{ext|{nope}}"}`, []string{"a"}, "COMPILE token.unknown@/actions/0/text"},
		{"a token in it that is not closed", `- {type: add_suffix, text: "{ext|{name}"}`, []string{"a"}, "COMPILE token.syntax@/actions/0/text"},
		{"a token in it that comes too early", `- {type: add_suffix, text: "{ext|{column:1}}"}`, []string{"a"}, "COMPILE token.step_missing@/actions/0/text"},
		{"a plain text, as before", `- {type: add_suffix, text: "{ext|$1 x}"}`, []string{"a"}, "a$1 x"},
	} {
		if got := chainOut(c.chain, c.names...); got != c.want {
			t.Errorf("%s\n   got: %q\n  want: %q", c.label, got, c.want)
		}
	}

	// What the inner token reads from the file is read.
	chain := mustCompile(t, actions(`  - {type: template, text: "{name|{audio.title}}"}`))
	if !chain.reads["audio"] {
		t.Errorf("the tags are not read for a token in a fallback")
	}
	// The text is saved as it was typed.
	const yaml = "version: 1\nactions:\n  - type: template\n    text: '{audio.title|{name}}'\n"
	if got := save(t, mustLoad(t, yaml), YAML); got != yaml {
		t.Errorf("saved as\n%s", got)
	}
}

// B5: a text that goes into every name is refused at the check when no
// name can hold it.
func TestTextThatNoNameCanHold(t *testing.T) {
	for chain, want := range map[string]string{
		`- {type: pad, width: 5, fill: "/"}`:                                  "COMPILE field.range@/actions/0/fill",
		`- {type: numbering, format: custom, alphabet: "a/"}`:                 "COMPILE field.range@/actions/0/alphabet",
		`- {type: numbering, separator: " / "}`:                               "COMPILE field.range@/actions/0/separator",
		`- {type: numbering, separator: "{parent}/"}`:                         "COMPILE field.range@/actions/0/separator",
		`- {type: random, chars: custom, alphabet: "ab/"}`:                    "COMPILE field.range@/actions/0/alphabet",
		`- {type: random, separator: "/"}`:                                    "COMPILE field.range@/actions/0/separator",
		`- {type: add_date, separator: "/"}`:                                  "COMPILE field.range@/actions/0/separator",
		`- {type: add_folder_name, separator: "/"}`:                           "COMPILE field.range@/actions/0/separator",
		"- {type: pad, width: 5, fill: \"\\0\"}":                              "COMPILE field.range@/actions/0/fill",
		`- {type: numbering, separator: "{parent}-", width: 1}`:               "ad-1",
		`- {type: numbering, format: custom, alphabet: "xy", at: start}`:      "y_a",
		`- {type: pad, width: 3, fill: "-", side: right}`:                     "a--",
		`- {type: random, chars: custom, alphabet: "ab", length: 1, seed: 1}`: "",
	} {
		got := chainOut(chain, "a")
		if want == "" {
			if strings.HasPrefix(got, "COMPILE") {
				t.Errorf("%s\n   got: %q", chain, got)
			}
			continue
		}
		if got != want {
			t.Errorf("%s\n   got: %q\n  want: %q", chain, got, want)
		}
	}
}

// B7: decode leaves encoded what a name must not hold.
func TestDecodeKeepsWhatANameCannotHold(t *testing.T) {
	runCases(t, []renameCase{
		{"a slash and a backslash", `  - {type: decode}`, "a%2Fb%2fc%5Cd%20e", "a%2Fb%2fc%5Cd e", "|"},
		{"NUL and control characters", `  - {type: decode}`, "a%00b%0Ac%7Fd%C2%85e%09", "a%00b%0Ac%7Fd%C2%85e%09", "|"},
		{"next to what is decoded", `  - {type: decode}`, "%41%2F%C3%A9%00%42", "A%2Fé%00B", "|"},
	})
}

// B10: a counter cannot start or step so far that it passes the largest
// number and starts again below zero.
func TestCounterBounds(t *testing.T) {
	for chain, want := range map[string]string{
		`- {type: numbering, start: 1000000000000000}`:                                "COMPILE field.range@/actions/0/start",
		`- {type: numbering, start: -1000000000000000}`:                               "COMPILE field.range@/actions/0/start",
		`- {type: numbering, start: 9223372036854775807}`:                             "COMPILE field.range@/actions/0/start",
		`- {type: numbering, step: 1000000000}`:                                       "COMPILE field.range@/actions/0/step",
		`- {type: numbering, step: -1000000000}`:                                      "COMPILE field.range@/actions/0/step",
		`- {type: numbering, skip: "1-1000000000000000"}`:                             "COMPILE field.format@/actions/0/skip",
		`- {type: numbering, start: 999999999999999, step: 999999999, separator: ""}`: "a0999999999999999 | a1000000999999998",
		`- {type: numbering, start: 1, skip: "1-999999999999999", separator: ""}`:     "a1000000000000000 | a1000000000000001",
	} {
		if got := chainOut(chain, "a", "a"); got != want {
			t.Errorf("%s\n   got: %q\n  want: %q", chain, got, want)
		}
	}
}

// numbered gives the names a chain makes of files, in one line.
func numbered(t *testing.T, chain string, files []FileEntry) string {
	t.Helper()
	plan := mustCompile(t, chain).Preview(Input{Files: files})
	out := make([]string, len(plan.Items))
	for i, it := range plan.Items {
		out[i] = it.To
	}
	return strings.Join(out, " ")
}

// B11: the width that is fitted to the list is that of the largest number
// given: of the files that reach the step, in each group.
func TestAutoWidthCountsTheNumberedFiles(t *testing.T) {
	var names, dirs []string
	for i := range 12 {
		names = append(names, fmt.Sprintf("x%d.jpg", i))
		dirs = append(dirs, fmt.Sprintf("x%d.jpg", i), fmt.Sprintf("x%d.xmp", i))
	}
	many := strings.Join(names, " ")
	for _, c := range []struct{ label, chain, in, want string }{
		{"only_if", `  - {type: numbering, only_if: "^k"}`, "k.a " + many + " k.b", "k_1.a " + many + " k_2.b"},
		{"only_if on what an earlier step made", "  - {type: replace, find: x1, with: k}\n  - {type: numbering, only_if: \"^k\", separator: \"\"}",
			"x1.a x2.a x3.a x4.a x5.a x6.a x7.a x8.a x9.a x10.a x11.a", "k1.a x2.a x3.a x4.a x5.a x6.a x7.a x8.a x9.a k02.a k13.a"},
		{"within", `  - {type: numbering, within: "\\d+", separator: "-"}`, "a1 b c d e f g h i j k2", "a1-1 b c d e f g h i j k2-2"},
		{"reset_per", `  - {type: numbering, reset_per: extension, separator: ""}`, "a.txt " + many + " b.txt",
			"a1.txt " + strings.NewReplacer("x0.", "x001.", "x1.", "x102.", "x2.", "x203.", "x3.", "x304.", "x4.", "x405.", "x5.", "x506.",
				"x6.", "x607.", "x7.", "x708.", "x8.", "x809.", "x9.", "x910.", "x10.", "x1011.", "x11.", "x1112.").Replace(many) + " b2.txt"},
		{"repeat", `  - {type: numbering, repeat: 4, separator: ""}`, many, strings.NewReplacer("x0.", "x01.", "x1.", "x11.", "x2.", "x21.", "x3.", "x31.",
			"x4.", "x42.", "x5.", "x52.", "x6.", "x62.", "x7.", "x72.", "x8.", "x83.", "x9.", "x93.", "x10.", "x103.", "x11.", "x113.").Replace(many)},
		{"every file", `  - {type: numbering, separator: ""}`, "a b c d e f g h i j", "a01 b02 c03 d04 e05 f06 g07 h08 i09 j10"},
		{"a width that is given", `  - {type: numbering, only_if: "^k", width: 3}`, "k a", "k_001 a"},
	} {
		if got := numbered(t, actions(c.chain), entries("/d", strings.Fields(c.in)...)); got != c.want {
			t.Errorf("%s\n   got: %s\n  want: %s", c.label, got, c.want)
		}
	}

	// Files that share a number take one between them.
	got := numbered(t, "version: 1\ngroup_by_stem: true\nactions:\n  - {type: numbering, separator: \"\"}", entries("/d", dirs[:18]...))
	if !strings.HasPrefix(got, "x01.jpg x01.xmp x12.jpg x12.xmp") || !strings.HasSuffix(got, "x89.jpg x89.xmp") {
		t.Errorf("group_by_stem: got %s", got)
	}

	// A list of 100,000 files: the count runs the counters only.
	files := make([]FileEntry, 100000)
	for i := range files {
		files[i] = FileEntry{Dir: fmt.Sprintf("/d/%d", i%500), Name: fmt.Sprintf("IMG_%d.jpg", i)}
	}
	slow := "  - {type: regex, pattern: '(\\d)(\\d)', with: '$2$1'}\n  - {type: case, to: title}\n"
	c := mustCompile(t, actions(slow+"  - {type: numbering, reset_per: folder}\n"+slow))
	order := make([]int, len(files))
	for i := range order {
		order[i] = i
	}
	run := newRunState()
	start := time.Now()
	c.measure(run, Input{Files: files}, order, len(files))
	took := time.Since(start)
	name, _ := c.rename(newFileCtx(&files[0], 0, len(files), run))
	if name != "Img_0_001.jpg" || len(run.reached) != 500 || took > time.Second {
		t.Errorf("100,000 files: got %q for the first, %d groups, in %v", name, len(run.reached), took)
	}
}

// B12: a setting that does nothing is a conflict.
func TestSettingsThatDoNothing(t *testing.T) {
	for chain, want := range map[string]string{
		`- {type: insert, text: x, occurrence: last}`:           "COMPILE field.conflict@/actions/0/occurrence",
		`- {type: insert, text: x, at: 2, occurrence: all}`:     "COMPILE field.conflict@/actions/0/occurrence",
		`- {type: insert, text: x, after: a, occurrence: last}`: "aaxb",
		`- {type: insert, text: x, occurrence: first}`:          "xaab",
		`- {type: strip, class: digits, chars: "-"}`:            "COMPILE field.conflict@/actions/0/chars",
		`- {type: strip, class: "digits, custom", chars: "a"}`:  "b",
		`- {type: extension, mode: lower, text: jpg}`:           "COMPILE field.conflict@/actions/0/text",
		`- {type: extension, mode: remove, text: jpg}`:          "COMPILE field.conflict@/actions/0/text",
		`- {type: extension, mode: dedupe, text: jpg}`:          "COMPILE field.conflict@/actions/0/text",
		`- {type: extension, mode: set, text: jpg}`:             "aab.jpg",
		`- {type: random, uuid: true, length: 4}`:               "COMPILE field.conflict@/actions/0/length",
		`- {type: sanitize, within: "a+"}`:                      "COMPILE field.conflict@/actions/0/within",
		`- {type: rename_pairs, pairs: [[a, b]], within: "a+"}`: "COMPILE field.conflict@/actions/0/within",
		`- {type: extension, mode: upper, within: "a+"}`:        "COMPILE field.conflict@/actions/0/within",
		`- {type: replace, find: a, with: b, within: "^a"}`:     "bab",
	} {
		if got := chainOut(chain, "aab"); got != want {
			t.Errorf("%s\n   got: %q\n  want: %q", chain, got, want)
		}
	}
	if got := chainOut(`- {type: random, uuid: true, length: 8, separator: ""}`, "a"); len(got) != 37 {
		t.Errorf("uuid with the default length: got %q", got)
	}
}

// B13: with wildcards on, a backslash makes * and ? the characters
// themselves.
func TestWildcardsCanBeEscaped(t *testing.T) {
	for _, c := range []struct{ label, chain, name, want string }{
		{"a star", `- {type: replace, find: 'a\*b', with: X, wildcards: true}`, "a*b axb", "X axb"},
		{"a question mark", `- {type: replace, find: 'a\?', with: X, wildcards: true}`, "a? ab", "X ab"},
		{"a backslash", `- {type: replace, find: 'a\\*', with: "[$1]", wildcards: true}`, `a\bc`, "[bc]"},
		{"a backslash before another character", `- {type: replace, find: 'a\b', with: X, wildcards: true}`, `a\b ab`, "X ab"},
		{"next to a wildcard", `- {type: replace, find: '\**\?', with: "[$1]", wildcards: true}`, "*abc? x", "[abc] x"},
		{"at the end it is not the final star", `- {type: remove, text: 'a\*', wildcards: true}`, "a*bc", "bc"},
		{"only wildcards are counted", `- {type: replace, find: '\**', with: "$2", wildcards: true}`, "*a", "COMPILE regex.group@/actions/0/with"},
		{"without wildcards a backslash is a backslash", `- {type: replace, find: 'a\*', with: X}`, `a\* a*`, "X a*"},
	} {
		if got := chainOut(c.chain, c.name); got != c.want {
			t.Errorf("%s\n   got: %q\n  want: %q", c.label, got, c.want)
		}
	}
}

// B16: a token that reads what an earlier step gives the file is checked
// with the chain, not file by file.
func TestColumnNeedsAListBeforeIt(t *testing.T) {
	list := writeList(t, "names.csv", "one,1\ntwo,2\n")
	from := `- {type: names_from_list, file: ` + inYAML(list) + `}`
	for chain, want := range map[string]string{
		`- {type: add_suffix, text: "{column:2}"}`:                                "COMPILE token.step_missing@/actions/0/text",
		`- {type: add_suffix, text: "{column:2}"}` + "\n" + from:                  "COMPILE token.step_missing@/actions/0/text",
		from + ", enabled: false}\n" + `- {type: add_suffix, text: "{column:2}"}`: "COMPILE token.step_missing@/actions/1/text",
		`- {type: replace_list, pairs: [[a, b], [c, "{column:1}"]]}`:              "COMPILE token.step_missing@/actions/0/pairs/1",
		`- {type: numbering, separator: "{column:1}"}`:                            "COMPILE token.step_missing@/actions/0/separator",
		from + "\n" + `- {type: add_suffix, text: "{column:2}"}`:                  "one1",
		`- {type: add_suffix, text: "{{column:2}}"}`:                              "a{column:2}",
	} {
		chain = strings.Replace(chain, `'}, enabled`, `', enabled`, 1)
		if got := chainOut(chain, "a"); got != want {
			t.Errorf("%s\n   got: %q\n  want: %q", chain, got, want)
		}
	}
	ps := Validate(mustLoad(t, actions(`  - {type: add_suffix, text: "{column:2}"}`)))
	if len(ps) != 1 || !strings.Contains(ps[0].Message, "{column} needs this step before it") {
		t.Errorf("got %v", ps)
	}
}

// The option of a token is named for what it counts.
func TestTheNumberOfATokenIsNamed(t *testing.T) {
	for text, want := range map[string]string{
		"{parent:0}":         "{parent:0}: the number of folders up must be between 1 and 20",
		"{random.string:0}":  "{random.string:0}: the number of characters must be between 1 and 20",
		"{random.string:21}": "{random.string:21}: the number of characters must be between 1 and 20",
		"{random.number:0}":  "{random.number:0}: the number of digits must be between 1 and 20",
		"{counter:0}":        "{counter:0}: the number of digits must be between 1 and 20",
	} {
		ps := Validate(mustLoad(t, actions(`  - {type: add_prefix, text: "`+text+`"}`)))
		if len(ps) != 1 || ps[0].Message != want {
			t.Errorf("%s: got %v", text, ps)
		}
	}
}

// Stars in a row take nothing but the last, as before, and no longer make
// a long name slow.
func TestStarsInARowAreCheap(t *testing.T) {
	for _, c := range []struct{ label, chain, name, want string }{
		{"two stars", `- {type: replace, find: "**x", with: "[$1|$2]", wildcards: true}`, "abxc", "[|ab]c"},
		{"a question mark between", `- {type: replace, find: "*?*x", with: "[$1|$2|$3]", wildcards: true}`, "abcxd", "[|a|bc]d"},
		{"stars at the end", `- {type: replace, find: "a**", with: "[$1|$2]", wildcards: true}`, "xabc", "x[|bc]"},
		{"three stars and two question marks", `- {type: replace, find: "*?*?*-", with: "[$1|$2|$3|$4|$5]", wildcards: true}`, "abcd-e", "[|a||b|cd]e"},
		{"stars apart are not a row", `- {type: replace, find: "*b*d", with: "[$1|$2]", wildcards: true}`, "abcd", "[a|c]"},
	} {
		if got := chainOut(c.chain, c.name); got != c.want {
			t.Errorf("%s\n   got: %q\n  want: %q", c.label, got, c.want)
		}
	}
	long := strings.Repeat("a", 250) + ".txt"
	names := []string{long, long, long, long, long, long, long, long}
	for _, find := range []string{"**x", "*?*x", "***?**x"} {
		start := time.Now()
		got := chainOut(`- {type: replace, find: "`+find+`", with: y, wildcards: true}`, names...)
		if took := time.Since(start); took > 500*time.Millisecond || strings.Contains(got, "ISSUE") {
			t.Errorf("%s on 8 long names took %v", find, took)
		}
	}
}

func TestRequiredWildcardText(t *testing.T) {
	for _, tc := range []struct{ chain, name, want string }{
		{`- {type: replace, find: '*\*end', with: '$1', wildcards: true}`, "ab*end", "ab"},
		{`- {type: replace, find: '*END', with: '$1', wildcards: true, ignore_case: true}`, "abend", "ab"},
		{"- {type: remove, text: '*cafe\u0301', wildcards: true}", "abcaféz", "z"},
		{`- {type: remove, text: '*end', wildcards: true}`, "abc", "abc"},
		{`- {type: replace, find: '*a?end', with: '$1$2', wildcards: true}`, "123axend", "123x"},
	} {
		if got := chainOut(tc.chain, tc.name); got != tc.want {
			t.Errorf("%s on %s: got %q, want %q", tc.chain, tc.name, got, tc.want)
		}
	}
}
