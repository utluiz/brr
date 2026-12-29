package core

import (
	"regexp"
	"strconv"
	"testing"
)

// The part of a token to keep: a number of characters, or Python's slice.
func TestTextSlice(t *testing.T) {
	for option, want := range map[string]string{
		"": "abcdef", ":": "abcdef",
		"3": "abc", "-2": "ef", "0": "", "9": "abcdef", "-9": "abcdef",
		"2:": "cdef", ":4": "abcd", ":-2": "abcd", "-2:": "ef",
		"1:3": "bc", "2:-1": "cde", "-4:-1": "cde", "-4:5": "cde",
		"3:3": "", "4:2": "", "9:": "", ":-9": "", "-9:2": "ab", "2:99": "cdef",
	} {
		r, err := parseTextSlice(option)
		if err != nil {
			t.Errorf("%q: %v", option, err)
		} else if got := r.apply("abcdef"); got != want {
			t.Errorf("%q gives %q, want %q", option, got, want)
		}
	}
	// A character is what a reader sees as one: an accent stays on its letter.
	if r, _ := parseTextSlice("-2"); r.apply("ae\u0301ñ") != "e\u0301ñ" {
		t.Errorf("-2 gives %q", r.apply("ae\u0301ñ"))
	}
	for _, option := range []string{"x", "2-5", "3-", "1:2:3", "1.5", "2:x", " 2", "--2", ":2:"} {
		if _, err := parseTextSlice(option); err == nil {
			t.Errorf("%q is taken", option)
		}
	}
	// Every example the engine offers is a slice, and in a name.
	for _, eg := range sliceExamples {
		if err := checkTextSlice(eg.Value); err != nil || eg.Help == "" {
			t.Errorf("the example %q: %v", eg.Value, err)
		}
	}
	runCases(t, []renameCase{
		{"a slice in a name", `  - {type: template, text: "{name:4:}-{name:3}.{ext:-2}"}`, "IMG_0002.jpeg", "0002-IMG.eg.jpeg", ""},
		{"a fallback after a slice", `  - {type: template, text: "{name:9:|none}"}`, "abc", "none", ""},
	})
	if _, ps := Compile(mustLoad(t, actions(`  - {type: template, text: "{name:2-5}"}`))); len(ps) != 1 || ps[0].Code != "token.option" {
		t.Errorf("{name:2-5}: %v", ps)
	}
}

func TestRandomNumber(t *testing.T) {
	names := make([]string, 100)
	for i := range names {
		names[i] = "f" + strconv.Itoa(i)
	}
	// A hundred files and a hundred numbers of two digits: each file gets its own.
	got := renameAll(t, actions(`  - {type: template, text: "{random.number:2}"}`), names...)
	seen := map[string]bool{}
	for _, name := range got {
		if !regexp.MustCompile(`^\d{2}$`).MatchString(name) {
			t.Fatalf("unexpected name %q", name)
		}
		seen[name] = true
	}
	if len(seen) != len(names) {
		t.Errorf("%d different numbers for %d files", len(seen), len(names))
	}
	if again := renameAll(t, actions(`  - {type: template, text: "{random.number:2}"}`), names...); again[7] != got[7] {
		t.Errorf("not repeatable: %q then %q", got[7], again[7])
	}
	if one := renameAll(t, actions(`  - {type: template, text: "{random.number}-{random.string}"}`), "a")[0]; !regexp.MustCompile(`^\d{6}-[a-z0-9]{8}$`).MatchString(one) {
		t.Errorf("unexpected name %q", one)
	}
	// One file more than there are numbers: only that file fails.
	plan := preview(t, `  - {type: template, text: "{random.number:1}"}`, true, names[:11])
	if got := issues(plan); got != "10:action.failed:error" {
		t.Errorf("got %q", got)
	}
}
