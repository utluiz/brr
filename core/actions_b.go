package core

import (
	"math/big"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/dlclark/regexp2"
)

// Set B: seventeen more actions. This file holds the ones that cut, move
// and number parts of a name. actions_b_text.go holds the ones that work
// on characters, actions_b_name.go the ones that know what a file name is.

func init() {
	Register("Change upper and lower case", func() Action { return &Case{} })
	Register("Remove a kind of character, such as digits or symbols", func() Action { return &Strip{} })
	Register("Tidy up spaces, separators and brackets", func() Action { return &Clean{} })
	Register("Remove everything before or after a text", func() Action { return &Crop{} })
	Register("Move a part of the name to another place", func() Action { return &MovePart{} })
	Register("Swap the parts on either side of a separator", func() Action { return &Swap{} })
	Register("Split the name into parts and put them in a new order", func() Action { return &Rearrange{} })
	Register("Shorten to a number of characters", func() Action { return &Truncate{} })
	Register("Fill up to a number of characters", func() Action { return &Pad{} })
	Register("Change a number that is in the name", func() Action { return &Renumber{} })
	Register("Replace several texts in one go", func() Action { return &ReplaceList{} })
	Register("Change the extension", func() Action { return &Extension{} })
	Register("Replace characters that a file name cannot have", func() Action { return &Sanitize{} })
	Register("Remove accents from letters", func() Action { return &Transliterate{} })
	Register("Store accented letters in one standard way", func() Action { return &UnicodeNormalize{} })
	Register("Turn web codes such as %20 back into characters", func() Action { return &Decode{} })
	Register("Write a date that is in the name in another format", func() Action { return &ReformatDate{} })
}

// textFinder prepares a text field that is searched for in the name.
func textFinder(field, text string, ignoreCase bool) (*finder, []Problem) {
	tpl, ps := parseTemplate(field, text, false)
	f := &finder{text: tpl, ignoreCase: ignoreCase}
	if len(ps) == 0 {
		if err := f.prepare(); err != nil {
			ps = append(ps, regexProblem(field, err))
		}
	}
	return f, ps
}

// occurrences returns where f is found in runes. A text that is empty for
// this file is found nowhere.
func occurrences(f *finder, runes []rune, ctx *FileCtx) ([]span, error) {
	re, err := f.regex(ctx)
	if err != nil {
		return nil, err
	}
	spans, err := findAll(re, runes)
	return slices.DeleteFunc(spans, func(s span) bool { return s.start == s.end }), err
}

// occurrence returns the one match of f in runes that occ selects.
func occurrence(f *finder, runes []rune, ctx *FileCtx, occ Occurrence) (span, bool, error) {
	spans, err := occurrences(f, runes, ctx)
	from, to := occ.pick(len(spans))
	if err != nil || from == to {
		return span{}, false, err
	}
	return spans[from], true, nil
}

// Crop removes everything before a marker text, after one, or both.
type Crop struct {
	Before     string     `ren:"before,tokens" help:"Remove everything before this text"`
	After      string     `ren:"after,tokens" help:"Remove everything after this text"`
	KeepMarker bool       `ren:"keep_marker" help:"Keep the text itself; without this it is removed too"`
	Occurrence Occurrence `ren:"occurrence" default:"first" help:"Which match of the text to cut at: first, last or a number"`
	IgnoreCase bool       `ren:"ignore_case" help:"Match upper and lower case alike"`
}

func (a *Crop) Type() string { return "crop" }

func (a *Crop) Compile() (Transform, []Problem) {
	var ps []Problem
	if a.Before == "" && a.After == "" {
		ps = append(ps, problem("field.required", "before",
			Message{"problem.field.required.crop", "Give before, after or both", "Rule that removes what is before or after a text: both texts are empty; before and after are field names."}))
	}
	if a.Occurrence == OccurrenceAll {
		ps = append(ps, problem("field.range", "occurrence",
			Message{"problem.field.range.crop_occurrence", "occurrence must be first, last or a number, because the name is cut in one place", "Rule that removes what is before or after a text: every match is chosen; occurrence names the field, first and last are values."}))
	}
	find := func(field, text string) *finder {
		if text == "" {
			return nil
		}
		f, ps2 := textFinder(field, text, a.IgnoreCase)
		ps = append(ps, ps2...)
		return f
	}
	before, after := find("before", a.Before), find("after", a.After)
	if len(ps) > 0 {
		return nil, ps
	}
	return func(text string, ctx *FileCtx) (string, error) {
		runes, cut := []rune(text), false
		first := 0 // where what is left began in the text
		if before != nil {
			m, ok, err := occurrence(before, runes, ctx, a.Occurrence)
			if err != nil {
				return text, err
			}
			if ok {
				from := m.end
				if a.KeepMarker {
					from = m.start
				}
				runes, cut, first = runes[from:], true, from
			}
		}
		// The second marker is looked for in what the first one left.
		if after != nil {
			m, ok, err := occurrence(after, runes, ctx, a.Occurrence)
			if err != nil {
				return text, err
			}
			if ok {
				to := m.start
				if a.KeepMarker {
					to = m.end
				}
				runes, cut = runes[:to], true
			}
		}
		if !cut {
			return text, nil
		}
		e := ctx.edit(text)
		e.keep(first, first+len(runes))
		e.done()
		return string(runes), nil
	}, nil
}

// MovePart takes a part out of the name and puts it somewhere else.
type MovePart struct {
	Find   string   `ren:"find,tokens" help:"The text to move"`
	Count  int      `ren:"count" min:"0" help:"Move this many characters instead of a text"`
	At     Position `ren:"at" help:"Where the characters to move begin: start, or a number of characters in (negative counts from the end)"`
	To     Position `ren:"to" help:"Where the part goes: start, end, or a number of characters in, counted without the part"`
	Before string   `ren:"before,tokens" help:"Put the part before this text instead of at a position"`
	After  string   `ren:"after,tokens" help:"Put the part after this text instead of at a position"`
}

func (a *MovePart) Type() string { return "move_part" }

func (a *MovePart) Compile() (Transform, []Problem) {
	var ps []Problem
	switch {
	case a.Find == "" && a.Count == 0:
		ps = append(ps, problem("field.required", "find",
			Message{"problem.field.required.move_source", "Say what to move: give find, or count", "Rule that moves a part of the name: neither a text nor a number of characters is given; find and count are field names."}))
	case a.Find != "" && (a.Count > 0 || a.At != PositionStart):
		ps = append(ps, problem("field.conflict", "find",
			Message{"problem.field.conflict.move_source", "Use either find, or count with at", "Rule that moves a part of the name: both a text and a number of characters are given; find, count, at are field names."}))
	}
	places := 0
	for _, used := range []bool{a.To != PositionStart, a.Before != "", a.After != ""} {
		if used {
			places++
		}
	}
	if places > 1 {
		ps = append(ps, problem("field.conflict", "to",
			Message{"problem.field.conflict.move_place", "Use only one of to, before and after", "Rule that moves a part of the name: more than one place to move it to is given; to, before and after are field names."}))
	}
	find := func(field, text string) *finder {
		if text == "" {
			return nil
		}
		f, ps2 := textFinder(field, text, false)
		ps = append(ps, ps2...)
		return f
	}
	source, anchor := find("find", a.Find), find("before", a.Before)
	if after := find("after", a.After); after != nil {
		anchor = after
	}
	if len(ps) > 0 {
		return nil, ps
	}
	return func(text string, ctx *FileCtx) (string, error) {
		var part, rest string
		var start, end int // where the part is, in runes
		if source != nil {
			runes := []rune(text)
			m, ok, err := occurrence(source, runes, ctx, OccurrenceFirst)
			if err != nil || !ok {
				return text, err
			}
			part, rest = string(runes[m.start:m.end]), string(runes[:m.start])+string(runes[m.end:])
			start, end = m.start, m.end
		} else {
			cs := chars(text)
			from, to := a.At.resolve(len(cs)), len(cs)
			if a.Count < to-from {
				to = from + a.Count
			}
			if from == to {
				return text, nil
			}
			part, rest = join(cs[from:to]), join(cs[:from])+join(cs[to:])
			pos := runeOffsets(cs)
			start, end = pos[from], pos[to]
		}
		// moved says where the part went: before the rune `at` of the rest.
		moved := func(at int) {
			e := ctx.edit(text)
			if e == nil || at == start {
				return
			}
			if at < start {
				e.keep(0, at)
				e.move(start, end)
				e.keep(at, start)
				e.rest(end)
			} else {
				e.keep(0, start)
				e.keep(end, at+end-start)
				e.move(start, end)
				e.rest(at + end - start)
			}
			e.done()
		}
		if anchor != nil {
			runes := []rune(rest)
			m, ok, err := occurrence(anchor, runes, ctx, OccurrenceFirst)
			if err != nil || !ok {
				return text, err
			}
			at := m.start
			if a.After != "" {
				at = m.end
			}
			moved(at)
			return string(runes[:at]) + part + string(runes[at:]), nil
		}
		cs := chars(rest)
		at := a.To.resolve(len(cs))
		if ctx.tr != nil {
			moved(runeOffsets(cs)[at])
		}
		return join(cs[:at]) + part + join(cs[at:]), nil
	}, nil
}

// Swap exchanges the parts on either side of a separator.
type Swap struct {
	Separator  string     `ren:"separator,primary,required,tokens" help:"The text between the two parts"`
	Occurrence Occurrence `ren:"occurrence" default:"first" help:"Which match of the separator to swap around: first, last or a number; all reverses every part"`
}

func (a *Swap) Type() string { return "swap" }

func (a *Swap) Compile() (Transform, []Problem) {
	sep, ps := textFinder("separator", a.Separator, false)
	if len(ps) > 0 {
		return nil, ps
	}
	return func(text string, ctx *FileCtx) (string, error) {
		runes := []rune(text)
		spans, err := occurrences(sep, runes, ctx)
		from, to := a.Occurrence.pick(len(spans))
		if err != nil || from == to {
			return text, err
		}
		// The parts are written last to first; the separators stay put.
		spans = spans[from:to]
		e := ctx.edit(text)
		var b strings.Builder
		end := len(runes)
		for i := len(spans) - 1; i >= 0; i-- {
			b.WriteString(string(runes[spans[i].end:end]))
			e.move(spans[i].end, end)
			s := spans[len(spans)-1-i]
			b.WriteString(string(runes[s.start:s.end]))
			e.keep(s.start, s.end)
			end = spans[i].start
		}
		b.WriteString(string(runes[:end]))
		e.move(0, end)
		e.done()
		return b.String(), nil
	}, nil
}

// Rearrange splits the name into parts and writes them in a new order.
type Rearrange struct {
	To      string `ren:"to,primary,required,tokens" help:"The new text: $1 is the first part, $2 the second, $-1 the last and $0 the whole text"`
	Split   string `ren:"split,tokens" help:"The text that separates the parts"`
	Pattern string `ren:"pattern,regex" help:"A regular expression that separates the parts, instead of a text"`
}

func (a *Rearrange) Type() string { return "rearrange" }

func (a *Rearrange) Compile() (Transform, []Problem) {
	to, ps := parseTemplate("to", a.To, true)
	for _, p := range to.parts {
		if p.kind == partNamedGroup {
			ps = append(ps, problem("token.syntax", "to",
				Message{"problem.token.syntax.part_named", "${{name}} means nothing here: the parts are $1, $2 and so on. Write $$ for a literal dollar sign", "Rule that rearranges the parts of a name: the new text has a named reference; {name} is the name typed inside the braces."},
				"name", p.text))
		}
	}
	var (
		sep *finder
		re  *regexp2.Regexp
	)
	switch {
	case a.Split != "" && a.Pattern != "":
		ps = append(ps, problem("field.conflict", "split",
			Message{"problem.field.conflict.rearrange_separator", "Use either split or pattern, not both", "Rule that rearranges the parts of a name: two separators are given; split and pattern are field names."}))
	case a.Split != "":
		var ps2 []Problem
		sep, ps2 = textFinder("split", a.Split, false)
		ps = append(ps, ps2...)
	case a.Pattern != "":
		var err error
		if re, err = compileRegex(a.Pattern, false); err != nil {
			ps = append(ps, regexProblem("pattern", err))
		}
	default:
		ps = append(ps, problem("field.required", "split",
			Message{"problem.field.required.rearrange_separator", "Say what separates the parts: give split or pattern", "Rule that rearranges the parts of a name: no separator is given; split and pattern are field names."}))
	}
	if len(ps) > 0 {
		return nil, ps
	}
	return func(text string, ctx *FileCtx) (string, error) {
		runes := []rune(text)
		var (
			spans []span
			err   error
		)
		if sep != nil {
			spans, err = occurrences(sep, runes, ctx)
		} else {
			spans, err = findAll(re, runes)
			// A pattern may match between two characters, but not at an end.
			spans = slices.DeleteFunc(spans, func(s span) bool {
				return s.start == s.end && (s.start == 0 || s.start == len(runes))
			})
		}
		if err != nil || len(spans) == 0 {
			return text, err
		}
		g := partGroups{whole: text}
		last := 0
		for _, s := range spans {
			g.parts = append(g.parts, string(runes[last:s.start]))
			g.starts = append(g.starts, last)
			last = s.end
		}
		g.parts = append(g.parts, string(runes[last:]))
		g.starts = append(g.starts, last)
		e := ctx.edit(text)
		out, err := to.write(ctx, g, e)
		if err != nil {
			return text, err
		}
		e.done()
		return out, nil
	}, nil
}

// partGroups are the parts of a split name: $1 is the first, $-1 the last
// and $0 the whole text.
type partGroups struct {
	whole  string
	parts  []string
	starts []int // where each part begins in the text, in runes
}

func (g partGroups) byNumber(n int) (string, int) {
	switch {
	case n == 0:
		return g.whole, 0
	case n < 0:
		n += len(g.parts) + 1
	}
	if n < 1 || n > len(g.parts) {
		return "", -1
	}
	return g.parts[n-1], g.starts[n-1]
}

func (g partGroups) byName(string) (string, int) { return "", -1 }

// Truncate shortens the text to a number of characters.
type Truncate struct {
	Max  int    `ren:"max,primary,required" min:"1" help:"The most characters to keep"`
	From string `ren:"from" enum:"end,start" default:"end" help:"Which end to cut off"`
}

func (a *Truncate) Type() string { return "truncate" }

func (a *Truncate) Compile() (Transform, []Problem) {
	return func(text string, ctx *FileCtx) (string, error) {
		cs := chars(text)
		if len(cs) <= a.Max {
			return text, nil
		}
		from, to := 0, a.Max
		if a.From == "start" {
			from, to = len(cs)-a.Max, len(cs)
		}
		if e := ctx.edit(text); e != nil {
			pos := runeOffsets(cs)
			e.keep(pos[from], pos[to])
			e.done()
		}
		return join(cs[from:to]), nil
	}, nil
}

// Pad fills the text up to a number of characters.
type Pad struct {
	Width int    `ren:"width,primary,required" min:"1" max:"255" help:"The number of characters to reach"`
	Fill  string `ren:"fill" default:"0" help:"The character to fill with"`
	Side  string `ren:"side" enum:"left,right" default:"left" help:"Which side to fill"`
}

func (a *Pad) Type() string { return "pad" }

func (a *Pad) Compile() (Transform, []Problem) {
	if len(chars(a.Fill)) != 1 {
		return nil, []Problem{problem("field.range", "fill",
			Message{"problem.field.range.pad_fill", "fill must be exactly one character", "Rule that fills the name up to a length: the filling text is empty or longer than one character; fill is the field's name."}).with("value", a.Fill)}
	}
	if ps := checkNameText("fill", a.Fill); len(ps) > 0 {
		return nil, ps
	}
	return func(text string, ctx *FileCtx) (string, error) {
		missing := a.Width - len(chars(text))
		if missing <= 0 {
			return text, nil
		}
		fill := strings.Repeat(a.Fill, missing)
		e := ctx.edit(text)
		defer e.done()
		if a.Side == "right" {
			e.rest(0)
			e.add(fill)
			return text + fill, nil
		}
		e.add(fill)
		e.rest(0)
		return fill + text, nil
	}, nil
}

// Renumber changes a number that is already in the name.
type Renumber struct {
	Occurrence Occurrence `ren:"occurrence" default:"first" help:"Which number in the name to change: first, last, a number, or all"`
	Add        int        `ren:"add" help:"Add this to the number; a negative value takes away"`
	Set        string     `ren:"set" help:"Replace the number with this one"`
	Width      int        `ren:"width" min:"0" max:"255" help:"Write the number with at least this many digits, adding zeros in front; 0 keeps the number of digits it had, or those of set"`
}

func (a *Renumber) Type() string { return "renumber" }

var (
	numberInName = regexp.MustCompile(`[0-9]+`)
	wholeNumber  = regexp.MustCompile(`^[0-9]+$`)
)

func (a *Renumber) Compile() (Transform, []Problem) {
	var ps []Problem
	if a.Add == 0 && a.Set == "" && a.Width == 0 {
		ps = append(ps, problem("field.required", "add",
			Message{"problem.field.required.renumber", "Say how to change the number: give add, set or width", "Rule that changes a number in the name: none of its three values is given; add, set and width are field names."}))
	}
	if a.Set != "" && !wholeNumber.MatchString(a.Set) {
		ps = append(ps, problem("field.type", "set",
			Message{"problem.field.type.renumber_set", "set must be a whole number, 0 or more", "Rule that changes a number in the name: the replacing number is not made of digits only; set is the field's name, not a verb."}).with("value", a.Set))
	}
	if len(ps) > 0 {
		return nil, ps
	}
	add := big.NewInt(int64(a.Add))
	set, _ := new(big.Int).SetString(a.Set, 10) // nil when set is empty
	return func(text string, ctx *FileCtx) (string, error) {
		runs := numberInName.FindAllStringIndex(text, -1)
		from, to := a.Occurrence.pick(len(runs))
		if from == to {
			return text, nil
		}
		e, at := ctx.edit(text), 0 // at: which character (rune) the byte last begins
		var b strings.Builder
		last := 0
		for _, run := range runs[from:to] {
			old := text[run[0]:run[1]]
			n := new(big.Int)
			if set != nil {
				n.Set(set)
			} else {
				n.SetString(old, 10)
			}
			if n.Add(n, add).Sign() < 0 {
				n.SetInt64(0)
			}
			digits := n.String()
			width := a.Width
			if width == 0 {
				width = len(old)
				if set != nil {
					width = len(a.Set) // 007 is written with its zeros
				}
			}
			b.WriteString(text[last:run[0]])
			digits = strings.Repeat("0", max(width-len(digits), 0)) + digits
			b.WriteString(digits)
			if e != nil {
				start := at + runeLen(text[last:run[0]])
				e.keep(at, start)
				at = start + len(old) // a digit is one byte
				e.change(start, at, digits)
			}
			last = run[1]
		}
		b.WriteString(text[last:])
		e.rest(at)
		e.done()
		return b.String(), nil
	}, nil
}

// ReplaceList replaces several texts in one pass, so that a result is never
// replaced again.
type ReplaceList struct {
	Pairs      []Pair `ren:"pairs,required,tokens" help:"Each text to find and what to put in its place; where two could match, the one listed first wins"`
	IgnoreCase bool   `ren:"ignore_case" help:"Match upper and lower case alike"`
	WholeWords bool   `ren:"whole_words" help:"Match only whole words"`
}

func (a *ReplaceList) Type() string { return "replace_list" }

func (a *ReplaceList) Compile() (Transform, []Problem) {
	var ps []Problem
	list := &listFinder{ignoreCase: a.IgnoreCase, wholeWords: a.WholeWords}
	with := make([]*Template, len(a.Pairs))
	for i, pair := range a.Pairs {
		path := "pairs/" + strconv.Itoa(i)
		if pair.From == "" {
			ps = append(ps, problem("field.required", path,
				Message{"problem.field.required.replace_list_find", "The text to find is empty", "Rule that replaces several texts at once: a pair of its list has no text to find."}))
		}
		from, ps1 := parseTemplate(path, pair.From, false)
		to, ps2 := parseTemplate(path, pair.To, false)
		ps = append(append(ps, ps1...), ps2...)
		list.texts = append(list.texts, &finder{text: from})
		with[i] = to
	}
	if len(ps) > 0 {
		return nil, ps
	}
	if err := list.prepare(); err != nil {
		return nil, []Problem{regexProblem("pairs", err)}
	}
	return func(text string, ctx *FileCtx) (string, error) {
		re, err := list.regex(ctx)
		if err != nil {
			return text, err
		}
		return replaceMatches(ctx, re, text, OccurrenceAll, func(m *regexp2.Match, e *edit) (string, error) {
			for i := range with {
				if len(m.GroupByNumber(i+1).Captures) > 0 {
					return with[i].write(ctx, nil, e)
				}
			}
			e.keepMatch(m)
			return m.String(), nil
		})
	}, nil
}

// listFinder finds any of several texts. Each text is a group of one
// pattern, so at every place the first text in the list that fits wins.
type listFinder struct {
	texts      []*finder // used for their patterns only
	ignoreCase bool
	wholeWords bool

	fixed *regexp2.Regexp
	mu    sync.Mutex
	cache map[string]*regexp2.Regexp
}

func (l *listFinder) source(ctx *FileCtx) (string, error) {
	alts := make([]string, len(l.texts))
	for i, f := range l.texts {
		src, err := f.source(ctx)
		if err != nil {
			return "", err
		}
		if src == "" {
			src = "(?!)" // a text that is empty for this file is found nowhere
		}
		alts[i] = "(" + src + ")"
	}
	src := strings.Join(alts, "|")
	if l.wholeWords {
		src = `(?<!` + wordChar + `)(?:` + src + `)(?!` + wordChar + `)`
	}
	return src, nil
}

// prepare compiles the pattern once when it is the same for every file.
func (l *listFinder) prepare() error {
	for _, f := range l.texts {
		if _, ok := f.text.constant(); !ok {
			return nil
		}
	}
	src, err := l.source(nil)
	if err != nil {
		return err
	}
	l.fixed, err = compileRegex(src, l.ignoreCase)
	return err
}

func (l *listFinder) regex(ctx *FileCtx) (*regexp2.Regexp, error) {
	if l.fixed != nil {
		return l.fixed, nil
	}
	src, err := l.source(ctx)
	if err != nil {
		return nil, err
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if re, ok := l.cache[src]; ok {
		return re, nil
	}
	re, err := compileRegex(src, l.ignoreCase)
	if err != nil {
		return nil, err
	}
	if l.cache == nil || len(l.cache) > 256 {
		l.cache = map[string]*regexp2.Regexp{}
	}
	l.cache[src] = re
	return re, nil
}
