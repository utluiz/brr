package core

import (
	"strconv"
	"strings"

	"github.com/dlclark/regexp2"
)

// Set A: the nine actions of the original requirements.

func init() {
	Register("Replace a text", func() Action { return &Replace{} })
	Register("Replace what a regular expression matches", func() Action { return &Regex{} })
	Register("Add a text at the start", func() Action { return &AddPrefix{} })
	Register("Add a text at the end", func() Action { return &AddSuffix{} })
	Register("Insert a text at a position", func() Action { return &Insert{} })
	Register("Remove a text", func() Action { return &Remove{} })
	Register("Remove a text from the start", func() Action { return &RemovePrefix{} })
	Register("Remove a text from the end", func() Action { return &RemoveSuffix{} })
	Register("Remove a number of characters", func() Action { return &RemoveChars{} })
}

// Replace swaps one text for another.
type Replace struct {
	Find       string     `ren:"find,primary,required,tokens" help:"Text to find"`
	With       string     `ren:"with,tokens" help:"Text to put in its place; with wildcards, $1 is what the first * or ? matched"`
	Wildcards  bool       `ren:"wildcards" help:"* matches any run of characters and ? exactly one; \\* and \\? are the characters themselves"`
	IgnoreCase bool       `ren:"ignore_case" help:"Match upper and lower case alike"`
	Occurrence Occurrence `ren:"occurrence" help:"Which matches to replace: all, first, last or a number"`
	WholeWords bool       `ren:"whole_words" help:"Match only whole words"`
	Where      string     `ren:"where" enum:"anywhere,start,end" default:"anywhere" help:"Where the text must be"`
}

func (a *Replace) Type() string { return "replace" }

func (a *Replace) Compile() (Transform, []Problem) {
	find, ps := parseTemplate("find", a.Find, false)
	with, ps2 := parseTemplate("with", a.With, a.Wildcards)
	ps = append(ps, ps2...)
	f := &finder{text: find, wildcards: a.Wildcards, ignoreCase: a.IgnoreCase, wholeWords: a.WholeWords, where: a.Where}
	if a.Wildcards {
		wild := countWildcards(find)
		for _, p := range with.parts {
			switch {
			case p.kind == partNamedGroup:
				ps = append(ps, problem("regex.group", "with",
					Message{"problem.regex.group.wildcard_named", "${{name}} means nothing here: $1 is what the first * or ? matched. Write $$ for a literal dollar sign", "Replace rule with wildcards: the replacement has a named reference, where only numbers work; {name} is the name typed inside the braces, such as year."},
					"name", p.text))
			case p.kind == partGroup && (p.group < 0 || p.group > wild):
				ps = append(ps, problem("regex.group", "with",
					Message{"problem.regex.group.wildcard_missing", "find has no wildcard {number}. Write $$ for a literal dollar sign", "Replace rule with wildcards: the replacement refers to a wildcard the searched text lacks; {number} is its number, as in $2; find names the field."},
					"number", p.group).with("group", p.group))
			}
		}
	}
	if len(ps) > 0 {
		return nil, ps
	}
	if err := f.prepare(); err != nil {
		return nil, []Problem{regexProblem("find", err)}
	}
	return func(text string, ctx *FileCtx) (string, error) {
		if f.required != "" && !strings.Contains(text, f.required) {
			return text, nil
		}
		re, err := f.regex(ctx)
		if err != nil {
			return text, err
		}
		return replaceMatches(ctx, re, text, a.Occurrence, func(m *regexp2.Match, e *edit) (string, error) {
			return with.write(ctx, matchGroups{m}, e)
		})
	}, nil
}

// Regex replaces what a regular expression matches.
type Regex struct {
	Pattern    string     `ren:"pattern,primary,required,regex" help:"Regular expression to find"`
	With       string     `ren:"with,tokens" help:"Replacement; $1 or ${name} is a group of the match"`
	IgnoreCase bool       `ren:"ignore_case" help:"Match upper and lower case alike"`
	Occurrence Occurrence `ren:"occurrence" help:"Which matches to replace: all, first, last or a number"`
}

func (a *Regex) Type() string { return "regex" }

func (a *Regex) Compile() (Transform, []Problem) {
	with, ps := parseTemplate("with", a.With, true)
	re, err := compileRegex(a.Pattern, a.IgnoreCase)
	if err != nil {
		return nil, append(ps, regexProblem("pattern", err))
	}
	ps = append(ps, checkGroupRefs("with", with, re)...)
	if len(ps) > 0 {
		return nil, ps
	}
	return func(text string, ctx *FileCtx) (string, error) {
		return replaceMatches(ctx, re, text, a.Occurrence, func(m *regexp2.Match, e *edit) (string, error) {
			return with.write(ctx, matchGroups{m}, e)
		})
	}, nil
}

// checkGroupRefs reports references to groups the pattern does not have.
func checkGroupRefs(field string, t *Template, re *regexp2.Regexp) []Problem {
	var ps []Problem
	numbers := map[int]bool{}
	for _, n := range re.GetGroupNumbers() {
		numbers[n] = true
	}
	for _, p := range t.parts {
		switch {
		case p.kind == partGroup && !numbers[p.group]:
			ps = append(ps, problem("regex.group", field,
				Message{"problem.regex.group.numbered", "The pattern has no group {group}", "Rule that replaces what a regular expression matches: the replacement refers to a group the pattern lacks; {group} is the group's number, as in $3."},
				"group", p.group).with("group", p.group))
		case p.kind == partNamedGroup && re.GroupNumberFromName(p.text) < 0:
			ps = append(ps, problem("regex.group", field,
				Message{"problem.regex.group.named", "The pattern has no group named {group}", "Rule that replaces what a regular expression matches: the replacement refers to a named group the pattern lacks; {group} is the name, in quotes."},
				"group", strconv.Quote(p.text)).with("group", p.text))
		}
	}
	return ps
}

// AddPrefix adds a text at the start.
type AddPrefix struct {
	Text string `ren:"text,primary,required,tokens" help:"Text to add"`
}

func (a *AddPrefix) Type() string { return "add_prefix" }

func (a *AddPrefix) Compile() (Transform, []Problem) {
	t, ps := parseTemplate("text", a.Text, false)
	if len(ps) > 0 {
		return nil, ps
	}
	return func(text string, ctx *FileCtx) (string, error) {
		e := ctx.edit(text)
		add, err := t.write(ctx, nil, e)
		e.rest(0)
		e.done()
		return add + text, err
	}, nil
}

// AddSuffix adds a text at the end.
type AddSuffix struct {
	Text string `ren:"text,primary,required,tokens" help:"Text to add"`
}

func (a *AddSuffix) Type() string { return "add_suffix" }

func (a *AddSuffix) Compile() (Transform, []Problem) {
	t, ps := parseTemplate("text", a.Text, false)
	if len(ps) > 0 {
		return nil, ps
	}
	return func(text string, ctx *FileCtx) (string, error) {
		e := ctx.edit(text)
		e.rest(0)
		add, err := t.write(ctx, nil, e)
		e.done()
		return text + add, err
	}, nil
}

// Insert puts a text at a position, next to another text, or at regular
// intervals.
type Insert struct {
	Text       string     `ren:"text,primary,required,tokens" help:"Text to insert"`
	At         Position   `ren:"at" help:"Where: start, end, or a number of characters in (negative counts from the end)"`
	Before     string     `ren:"before,tokens" help:"Insert before this text instead of at a position"`
	After      string     `ren:"after,tokens" help:"Insert after this text instead of at a position"`
	Occurrence Occurrence `ren:"occurrence" default:"first" help:"Which match of before or after to use"`
	Overwrite  bool       `ren:"overwrite" help:"Write over the characters at the position instead of moving them"`
	Every      int        `ren:"every" min:"0" help:"Insert after every N characters instead of at a position"`
}

func (a *Insert) Type() string { return "insert" }

func (a *Insert) Compile() (Transform, []Problem) {
	t, ps := parseTemplate("text", a.Text, false)
	modes := 0
	for _, used := range []bool{a.At != PositionStart, a.Before != "", a.After != "", a.Every > 0} {
		if used {
			modes++
		}
	}
	if modes > 1 {
		ps = append(ps, problem("field.conflict", "at",
			Message{"problem.field.conflict.insert_place", "Use only one of at, before, after and every", "Rule that inserts a text: more than one way to say where is given; at, before, after and every are field names."}))
	}
	if a.Overwrite && (a.Before != "" || a.After != "" || a.Every > 0) {
		ps = append(ps, problem("field.conflict", "overwrite",
			Message{"problem.field.conflict.insert_overwrite", "overwrite works only with at", "Rule that inserts a text: writing over is on although the place is not a position; overwrite and at are field names."}))
	}
	if a.Before == "" && a.After == "" && isSet(a, "occurrence") {
		ps = append(ps, problem("field.conflict", "occurrence",
			Message{"problem.field.conflict.insert_occurrence", "occurrence works only with before or after", "Rule that inserts a text: which match to use is set, but no text to insert next to; occurrence, before, after are field names."}))
	}
	anchorField, anchorText := "before", a.Before
	if a.After != "" {
		anchorField, anchorText = "after", a.After
	}
	var anchor *finder
	if anchorText != "" {
		tpl, ps2 := parseTemplate(anchorField, anchorText, false)
		ps = append(ps, ps2...)
		anchor = &finder{text: tpl}
		if len(ps2) == 0 {
			if err := anchor.prepare(); err != nil {
				ps = append(ps, regexProblem(anchorField, err))
			}
		}
	}
	if len(ps) > 0 {
		return nil, ps
	}
	return func(text string, ctx *FileCtx) (string, error) {
		add, err := t.expand(ctx)
		if err != nil {
			return text, err
		}
		switch {
		case anchor != nil:
			re, err := anchor.regex(ctx)
			if err != nil {
				return text, err
			}
			return replaceMatches(ctx, re, text, a.Occurrence, func(m *regexp2.Match, e *edit) (string, error) {
				if a.After != "" {
					e.keepMatch(m)
					e.add(add)
					return m.String() + add, nil
				}
				e.add(add)
				e.keepMatch(m)
				return add + m.String(), nil
			})
		case a.Every > 0:
			cs := chars(text)
			e, pos := ctx.edit(text), 0
			var b strings.Builder
			for i, c := range cs {
				if i > 0 && i%a.Every == 0 {
					b.WriteString(add)
					e.add(add)
				}
				b.WriteString(c)
				if e != nil {
					e.keep(pos, pos+runeLen(c))
					pos += runeLen(c)
				}
			}
			e.done()
			return b.String(), nil
		}
		cs := chars(text)
		at := a.At.resolve(len(cs))
		rest := at
		if a.Overwrite {
			rest = min(at+len(chars(add)), len(cs))
		}
		if e := ctx.edit(text); e != nil {
			pos := runeOffsets(cs)
			e.keep(0, pos[at])
			e.add(add)
			e.rest(pos[rest])
			e.done()
		}
		return join(cs[:at]) + add + join(cs[rest:]), nil
	}, nil
}

// Remove deletes a text.
type Remove struct {
	Text       string     `ren:"text,primary,required,tokens" help:"Text to remove"`
	Wildcards  bool       `ren:"wildcards" help:"* matches any run of characters and ? exactly one; \\* and \\? are the characters themselves"`
	IgnoreCase bool       `ren:"ignore_case" help:"Match upper and lower case alike"`
	Occurrence Occurrence `ren:"occurrence" help:"Which matches to remove: all, first, last or a number"`
}

func (a *Remove) Type() string { return "remove" }

func (a *Remove) Compile() (Transform, []Problem) {
	return compileRemoval(a.Text, &finder{wildcards: a.Wildcards, ignoreCase: a.IgnoreCase}, a.Occurrence)
}

// RemovePrefix deletes a text from the start, when it is there.
type RemovePrefix struct {
	Text       string `ren:"text,primary,required,tokens" help:"Text to remove from the start"`
	IgnoreCase bool   `ren:"ignore_case" help:"Match upper and lower case alike"`
}

func (a *RemovePrefix) Type() string { return "remove_prefix" }

func (a *RemovePrefix) Compile() (Transform, []Problem) {
	return compileRemoval(a.Text, &finder{ignoreCase: a.IgnoreCase, where: "start"}, OccurrenceFirst)
}

// RemoveSuffix deletes a text from the end, when it is there.
type RemoveSuffix struct {
	Text       string `ren:"text,primary,required,tokens" help:"Text to remove from the end"`
	IgnoreCase bool   `ren:"ignore_case" help:"Match upper and lower case alike"`
}

func (a *RemoveSuffix) Type() string { return "remove_suffix" }

func (a *RemoveSuffix) Compile() (Transform, []Problem) {
	return compileRemoval(a.Text, &finder{ignoreCase: a.IgnoreCase, where: "end"}, OccurrenceLast)
}

func compileRemoval(text string, f *finder, occ Occurrence) (Transform, []Problem) {
	tpl, ps := parseTemplate("text", text, false)
	if len(ps) > 0 {
		return nil, ps
	}
	f.text = tpl
	if err := f.prepare(); err != nil {
		return nil, []Problem{regexProblem("text", err)}
	}
	return func(text string, ctx *FileCtx) (string, error) {
		if f.required != "" && !strings.Contains(text, f.required) {
			return text, nil
		}
		re, err := f.regex(ctx)
		if err != nil {
			return text, err
		}
		return replaceMatches(ctx, re, text, occ, func(*regexp2.Match, *edit) (string, error) { return "", nil })
	}, nil
}

// RemoveChars deletes a number of characters, counted from either end.
type RemoveChars struct {
	Count int    `ren:"count,primary,required" min:"1" help:"How many characters to remove"`
	From  string `ren:"from" enum:"start,end" default:"start" help:"Which end to count from"`
	At    int    `ren:"at" min:"0" help:"Characters to skip first"`
}

func (a *RemoveChars) Type() string { return "remove_chars" }

func (a *RemoveChars) Compile() (Transform, []Problem) {
	return func(text string, ctx *FileCtx) (string, error) {
		cs := chars(text)
		n := len(cs)
		from := min(a.At, n)
		to := from + min(a.Count, n-from)
		if a.From == "end" {
			from, to = n-to, n-from
		}
		if e := ctx.edit(text); e != nil {
			pos := runeOffsets(cs)
			e.keep(0, pos[from])
			e.rest(pos[to])
			e.done()
		}
		return join(cs[:from]) + join(cs[to:]), nil
	}, nil
}
