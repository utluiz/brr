package core

import (
	"golang.org/x/text/unicode/norm"

	"github.com/dlclark/regexp2"
)

// Pattern is a regular expression as a rule reads one, for a front end
// that tries one outside a chain: the window's pattern editor shows what a
// pattern finds in the names before it is put into a rule.
type Pattern struct{ re *regexp2.Regexp }

// ReadPattern reads a pattern as a rule does. One that cannot be read
// comes back as the problem a rule reports for it.
func ReadPattern(pattern string, ignoreCase bool) (*Pattern, *Problem) {
	re, err := compileRegex(pattern, ignoreCase)
	if err != nil {
		p := regexProblem("pattern", err)
		return nil, &p
	}
	return &Pattern{re}, nil
}

// Piece is a run of a text: what a pattern matched, or what stands
// between two matches. A match of nothing, such as the place between a
// letter and a digit, is a piece without text.
type Piece struct {
	Text  string `json:"text"`
	Match bool   `json:"match,omitempty"`
}

// Find cuts a text into what the pattern matches and what it leaves, in
// the order of the text. The text is read in NFC, as a rule reads a name.
// A text without a match is one piece, and an empty text none.
func (p *Pattern) Find(text string) ([]Piece, error) {
	runes := []rune(norm.NFC.String(text))
	spans, err := findAll(p.re, runes)
	if err != nil {
		return nil, err
	}
	var out []Piece
	last := 0
	for _, s := range spans {
		if s.start > last {
			out = append(out, Piece{Text: string(runes[last:s.start])})
		}
		out = append(out, Piece{Text: string(runes[s.start:s.end]), Match: true})
		last = s.end
	}
	if last < len(runes) {
		out = append(out, Piece{Text: string(runes[last:])})
	}
	return out, nil
}

// Matches reports whether the pattern finds anything in a text.
func (p *Pattern) Matches(text string) (bool, error) {
	return p.re.MatchString(norm.NFC.String(text))
}

// Groups counts the capturing groups of the pattern: what a replacement
// calls $1, $2 and so on, or by their names.
func (p *Pattern) Groups() int {
	return len(p.re.GetGroupNumbers()) - 1 // group 0 is the whole match
}

// PartOf is the part of a name that a step with a target edits, and what
// of the name stands before and after it: "photo" of "photo.jpg" with
// ".jpg" after it, "jpg" with "photo." before it, or the whole name. A
// folder has no extension.
func PartOf(name string, isDir bool, target Target) (before, part, after string) {
	name = norm.NFC.String(name)
	stem, ext := splitName(name, isDir)
	switch target {
	case TargetFull:
		return "", name, ""
	case TargetExtension:
		if ext == "" {
			return name, "", ""
		}
		return stem + ".", ext, ""
	}
	if ext == "" {
		return "", stem, ""
	}
	return "", stem, "." + ext
}
