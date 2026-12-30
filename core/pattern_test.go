package core

import (
	"reflect"
	"testing"
)

func TestAPatternFindsWhatARuleWouldFind(t *testing.T) {
	for _, c := range []struct {
		pattern, text string
		ignoreCase    bool
		want          []Piece
	}{
		{`\d+`, "a12b3", false, []Piece{{Text: "a"}, {"12", true}, {Text: "b"}, {"3", true}}},
		{`^img`, "IMG_1", true, []Piece{{"IMG", true}, {Text: "_1"}}},
		{`^img`, "IMG_1", false, []Piece{{Text: "IMG_1"}}},
		// As the engine counts matches: ".*" finds the text once, not once more with nothing.
		{`.*`, "abc", false, []Piece{{"abc", true}}},
		// A match of nothing is a piece without text, where it is.
		{`(?<=[a-z])(?=\d)`, "abc12", false, []Piece{{Text: "abc"}, {"", true}, {Text: "12"}}},
		// A name stored as a letter and an accent is read as the letter with its accent.
		{`é`, "cafe\u0301", false, []Piece{{Text: "caf"}, {"é", true}}},
		{`x`, "", false, nil},
	} {
		p, problem := ReadPattern(c.pattern, c.ignoreCase)
		if problem != nil {
			t.Fatalf("%q: %s", c.pattern, problem.Message)
		}
		got, err := p.Find(c.text)
		if err != nil || !reflect.DeepEqual(got, c.want) {
			t.Errorf("%q in %q: %v, %v; want %v", c.pattern, c.text, got, err, c.want)
		}
		found, err := p.Matches(c.text)
		want := false
		for _, piece := range c.want {
			want = want || piece.Match
		}
		if err != nil || found != want {
			t.Errorf("%q matches %q: %v, %v; want %v", c.pattern, c.text, found, err, want)
		}
	}
}

func TestAPatternThatCannotBeReadIsTheProblemOfARule(t *testing.T) {
	_, problem := ReadPattern(`(`, false)
	if problem == nil || problem.Code != "regex.invalid" || problem.ID != "problem.regex.invalid" || problem.Severity != SeverityError {
		t.Fatalf("an open bracket: %+v", problem)
	}
	// The same words as the rule that holds the pattern says.
	_, problems := Compile(&Protocol{Version: Version, Actions: []Step{NewStep(&Regex{Pattern: "("})}})
	if len(problems) == 0 || problems[0].Message != problem.Message {
		t.Errorf("the rule says %v, the pattern alone %q", problems, problem.Message)
	}
}

func TestThePartOfANameThatAStepEdits(t *testing.T) {
	for _, c := range []struct {
		name                string
		dir                 bool
		target              Target
		before, part, after string
	}{
		{"photo.jpg", false, TargetName, "", "photo", ".jpg"},
		{"photo.jpg", false, TargetExtension, "photo.", "jpg", ""},
		{"photo.jpg", false, TargetFull, "", "photo.jpg", ""},
		{"photo.jpg", false, "", "", "photo", ".jpg"},
		{"notes", false, TargetName, "", "notes", ""},
		{"notes", false, TargetExtension, "notes", "", ""},
		{".hidden", false, TargetName, "", ".hidden", ""},
		{"v1.2", true, TargetName, "", "v1.2", ""},
		{"v1.2", true, TargetExtension, "v1.2", "", ""},
	} {
		before, part, after := PartOf(c.name, c.dir, c.target)
		if before != c.before || part != c.part || after != c.after {
			t.Errorf("%q, target %q: %q | %q | %q; want %q | %q | %q", c.name, c.target, before, part, after, c.before, c.part, c.after)
		}
		if before+part+after != c.name {
			t.Errorf("%q, target %q: the three parts read %q", c.name, c.target, before+part+after)
		}
	}
}

func TestAPatternCountsItsCapturingGroups(t *testing.T) {
	for pattern, want := range map[string]int{
		`\d+`:                         0,
		`(IMG)_(\d+)`:                 2,
		`(?:IMG)_(\d+)`:               1,
		`(?<year>\d{4})-(\d\d)`:       2,
		`((a)(b))`:                    3,
		`\(not a group\)`:             0,
		`(?=ahead)(?<!behind)x(?i:y)`: 0,
	} {
		read, problem := ReadPattern(pattern, false)
		if problem != nil {
			t.Fatalf("%s: %v", pattern, problem)
		}
		if got := read.Groups(); got != want {
			t.Errorf("%s has %d capturing groups, not %d", pattern, got, want)
		}
	}
}
