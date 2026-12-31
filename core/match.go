package core

import (
	"strings"
	"sync"
	"time"

	"github.com/dlclark/regexp2"
	"golang.org/x/text/unicode/norm"
)

// matchTimeout stops a pattern that backtracks without end.
const matchTimeout = 2 * time.Second

// compileRegex prepares a pattern. It is read in NFC, the form the names
// are compared in: see Chain.rename.
func compileRegex(pattern string, ignoreCase bool) (*regexp2.Regexp, error) {
	opts := regexp2.None
	if ignoreCase {
		opts |= regexp2.IgnoreCase
	}
	re, err := regexp2.Compile(norm.NFC.String(pattern), opts)
	if err != nil {
		return nil, err
	}
	re.MatchTimeout = matchTimeout
	return re, nil
}

// regexProblem turns a pattern error into a Problem on a field.
func regexProblem(field string, err error) Problem {
	return problem("regex.invalid", field,
		Message{"problem.regex.invalid", "Invalid pattern: {error}", "Shown on a field whose regular expression cannot be read; {error} is what is wrong with it, in the words of the pattern engine."},
		"error", strings.TrimPrefix(err.Error(), "error parsing regexp: "))
}

// finder locates a literal text, optionally with wildcards, inside a name.
// The text may hold tokens, so the pattern can differ per file.
type finder struct {
	text       *Template
	wildcards  bool
	ignoreCase bool
	wholeWords bool
	where      string // "anywhere", "start" or "end"

	required string // a literal that every match of a fixed wildcard pattern must contain
	fixed    *regexp2.Regexp
	mu       sync.Mutex
	cache    map[string]*regexp2.Regexp
}

const wordChar = `[\p{L}\p{N}\p{M}_]`

// wildcard is one character of a text with wildcards.
type wildcard struct {
	r    rune
	wild bool // * or ?, not the character itself
}

// wildcardsIn reads a text where * and ? are wildcards. After a backslash
// they are the characters themselves, and \\ is a backslash.
func wildcardsIn(text string) []wildcard {
	runes := []rune(text)
	out := make([]wildcard, 0, len(runes))
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		if r == '\\' && i+1 < len(runes) && strings.ContainsRune(`*?\`, runes[i+1]) {
			i++
			out = append(out, wildcard{r: runes[i]})
			continue
		}
		out = append(out, wildcard{r: r, wild: r == '*' || r == '?'})
	}
	return out
}

// countWildcards says how many wildcards a text to find has: with can
// refer to that many, as $1, $2 and so on.
func countWildcards(t *Template) int {
	n := 0
	for _, p := range t.parts {
		if p.kind != partLiteral || p.depth > 0 {
			continue
		}
		for _, w := range wildcardsIn(p.text) {
			if w.wild {
				n++
			}
		}
	}
	return n
}

// starFollows reports whether a * comes next, with nothing but ? before it.
func starFollows(rest []wildcard) bool {
	for _, w := range rest {
		if !w.wild {
			return false
		}
		if w.r == '*' {
			return true
		}
	}
	return false
}

// source builds the pattern for one file. Token values are always literal.
func (f *finder) source(ctx *FileCtx) (string, error) {
	var b strings.Builder
	parts := f.text.parts
	for i := 0; i < len(parts); i++ {
		p := &parts[i]
		if p.kind != partLiteral {
			// A token and its fallback give one value.
			end := f.text.after(i)
			value, err := (&Template{parts: parts[i:end]}).expand(ctx)
			if err != nil {
				return "", err
			}
			b.WriteString(regexp2.Escape(norm.NFC.String(value)))
			i = end - 1
			continue
		}
		if !f.wildcards {
			b.WriteString(regexp2.Escape(p.text))
			continue
		}
		last := i == len(parts)-1
		ws := wildcardsIn(p.text)
		for j, w := range ws {
			switch {
			case !w.wild:
				b.WriteString(regexp2.Escape(string(w.r)))
			case w.r == '?':
				b.WriteString("(.)")
			case starFollows(ws[j+1:]):
				// A * takes as little as it can, so one that another * follows
				// takes nothing. Saying so spares the search for it, which is
				// slow on a long name.
				b.WriteString("()")
			case last && j == len(ws)-1:
				b.WriteString("(.*)") // a final * runs to the end
			default:
				b.WriteString("(.*?)")
			}
		}
	}
	src := b.String()
	if src == "" {
		return "(?!)", nil // a text that is empty for this file is found nowhere
	}
	if f.wholeWords {
		src = `(?<!` + wordChar + `)(?:` + src + `)(?!` + wordChar + `)`
	}
	switch f.where {
	case "start":
		src = `\A(?:` + src + `)`
	case "end":
		src = `(?:` + src + `)\z`
	}
	return src, nil
}

// prepare compiles the pattern once when it is the same for every file.
func (f *finder) prepare() error {
	if _, ok := f.text.constant(); !ok {
		return nil
	}
	// A leading star can make the matcher try every suffix of a long
	// name. Check the longest required literal first. Only use the fast
	// path when the pattern has one fixed part and case matters.
	if f.wildcards && !f.ignoreCase && len(f.text.parts) == 1 {
		var literal, longest []rune
		for _, w := range wildcardsIn(f.text.parts[0].text) {
			if !w.wild {
				literal = append(literal, w.r)
				continue
			}
			if len(literal) > len(longest) {
				longest = literal
			}
			literal = nil
		}
		if len(literal) > len(longest) {
			longest = literal
		}
		f.required = norm.NFC.String(string(longest))
	}
	src, err := f.source(nil)
	if err != nil {
		return err
	}
	f.fixed, err = compileRegex(src, f.ignoreCase)
	return err
}

func (f *finder) regex(ctx *FileCtx) (*regexp2.Regexp, error) {
	if f.fixed != nil {
		return f.fixed, nil
	}
	src, err := f.source(ctx)
	if err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if re, ok := f.cache[src]; ok {
		return re, nil
	}
	re, err := compileRegex(src, f.ignoreCase)
	if err != nil {
		return nil, err
	}
	if f.cache == nil || len(f.cache) > 256 {
		f.cache = map[string]*regexp2.Regexp{}
	}
	f.cache[src] = re
	return re, nil
}

// span is a match, in runes.
type span struct {
	start, end int
	match      *regexp2.Match
}

// findAll returns every match of re in text.
func findAll(re *regexp2.Regexp, runes []rune) ([]span, error) {
	var spans []span
	m, err := re.FindRunesMatch(runes)
	for err == nil && m != nil {
		// An empty match that touches the match before it is not another
		// match: ".*" finds "abc" once, not "abc" and then "".
		if m.Length > 0 || len(spans) == 0 || spans[len(spans)-1].end != m.Index {
			spans = append(spans, span{m.Index, m.Index + m.Length, m})
		}
		m, err = re.FindNextMatch(m)
	}
	if err != nil {
		return nil, because(Message{"reason.pattern.failed", "the pattern took too long or failed: {error}", "Why a rule with a regular expression fails on a file; {error} is what the pattern engine said."}, "error", err)
	}
	return spans, nil
}

// replaceMatches rewrites the matches that occ selects.
//
// with returns what takes the place of a match, and says on e how it made
// that text (see trace.go): the text it adds, and the characters of the
// name that it keeps or writes another way. What it does not say of a
// match was removed.
func replaceMatches(ctx *FileCtx, re *regexp2.Regexp, text string, occ Occurrence, with func(m *regexp2.Match, e *edit) (string, error)) (string, error) {
	runes := []rune(text)
	spans, err := findAll(re, runes)
	if err != nil {
		return text, err
	}
	from, to := occ.pick(len(spans))
	if from == to {
		return text, nil
	}
	e := ctx.edit(text)
	var b strings.Builder
	last := 0
	for _, s := range spans[from:to] {
		b.WriteString(string(runes[last:s.start]))
		e.keep(last, s.start)
		repl, err := with(s.match, e)
		if err != nil {
			return text, err
		}
		b.WriteString(repl)
		last = s.end
	}
	b.WriteString(string(runes[last:]))
	e.rest(last)
	e.done()
	return b.String(), nil
}

// keepMatch says that a match stays as it is.
func (e *edit) keepMatch(m *regexp2.Match) { e.keep(m.Index, m.Index+m.Length) }
