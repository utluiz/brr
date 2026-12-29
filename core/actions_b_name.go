package core

import (
	"strings"
)

// Set B, continued: the actions that know what a file name is.

// Extension changes the extension. It is always given the full name.
type Extension struct {
	Mode string `ren:"mode,primary,required" enum:"lower,upper,set,append,remove,dedupe" help:"What to do with the extension: lower or upper changes its case, set replaces or adds it, append adds another one after it, remove takes it off, and dedupe turns a.jpg.JPG into a.jpg"`
	Text string `ren:"text,tokens" help:"The extension to set or to append; the dot in front is optional"`
}

func (a *Extension) Type() string { return "extension" }

func (a *Extension) editsFullName() {}

func (a *Extension) Compile() (Transform, []Problem) {
	t, ps := parseTemplate("text", a.Text, false)
	if a.Mode == "set" || a.Mode == "append" {
		if s, ok := t.constant(); ok && len(ps) == 0 && strings.TrimPrefix(s, ".") == "" {
			ps = append(ps, problem("field.required", "text",
				Message{"problem.field.required.extension_text", "text is required: the extension to {mode}", "Rule that changes the extension: no extension is typed; text is the field's name, {mode} the chosen mode, set or append."},
				"mode", a.Mode))
		}
	} else if a.Text != "" {
		ps = append(ps, problem("field.conflict", "text",
			Message{"problem.field.conflict.extension_text", "text works only with mode set or append", "Rule that changes the extension: an extension is typed although the mode needs none; text and mode are field names, set and append values."}))
	}
	if len(ps) > 0 {
		return nil, ps
	}
	return func(name string, ctx *FileCtx) (string, error) {
		if ctx.Entry.IsDir {
			return name, nil
		}
		stem, ext := splitName(name, false)
		e := ctx.edit(name)
		defer e.done()
		switch a.Mode {
		case "lower", "upper":
			out := joinName(stem, strings.ToLower(ext))
			if a.Mode == "upper" {
				out = joinName(stem, strings.ToUpper(ext))
			}
			if e != nil {
				e.change(0, e.n, out) // letter for letter
			}
			return out, nil
		case "remove":
			e.keep(0, runeLen(stem))
			return stem, nil
		case "dedupe":
			for {
				inner, again := splitName(stem, false)
				if again == "" || !strings.EqualFold(again, ext) {
					out := joinName(stem, ext)
					e.keep(0, runeLen(out)) // what is left is the start of the name
					return out, nil
				}
				stem, ext = inner, again
			}
		}
		text, err := t.expand(ctx, nil)
		text = strings.TrimPrefix(text, ".")
		switch {
		case err != nil || text == "":
			e.rest(0)
			return name, err
		case a.Mode == "append" || ext == "":
			e.rest(0)
			e.add("." + text)
			return name + "." + text, nil
		}
		e.keep(0, runeLen(stem)+1)
		e.add(text)
		return joinName(stem, text), nil
	}, nil
}

// Sanitize replaces what a file name cannot contain. It is always given
// the full name.
type Sanitize struct {
	For  string `ren:"for" enum:"windows,macos,both" default:"both" help:"The system whose rules the name must follow"`
	With string `ren:"with" default:"_" help:"What to put in place of a character that is not allowed; leave it empty to remove the character"`
}

func (a *Sanitize) Type() string { return "sanitize" }

func (a *Sanitize) editsFullName() {}

func (a *Sanitize) Compile() (Transform, []Problem) {
	windows := a.For != "macos"
	illegal := func(r rune) bool {
		if r == '/' || r == ':' || r == 0 {
			return true
		}
		return windows && (r < 0x20 || strings.ContainsRune(windowsIllegal, r))
	}
	if strings.ContainsFunc(a.With, illegal) {
		return nil, []Problem{problem("field.range", "with",
			Message{"problem.field.range.sanitize_with", "with must not hold a character that a file name cannot have", "Rule that replaces characters a file name cannot have: the replacement is itself such a character; with is the field's name, not the preposition."}).with("value", a.With)}
	}
	// With nothing to put in its place, a character is removed. Where that
	// would leave no name, or one that is reserved, _ is used after all.
	spare := a.With
	if spare == "" {
		spare = "_"
	}
	return func(name string, ctx *FileCtx) (string, error) {
		old := name
		// A character put for one that is not allowed is that one, changed.
		defer func() { ctx.rewrote(old, name, compare{alter: true}) }()
		if strings.ContainsFunc(name, illegal) {
			var b strings.Builder
			for _, r := range name {
				if illegal(r) {
					b.WriteString(a.With)
				} else {
					b.WriteRune(r)
				}
			}
			name = b.String()
		}
		if windows {
			name = strings.TrimRight(name, ". ")
			// Windows reserves a name such as CON whatever follows its first dot.
			device, rest := name, ""
			if dot := strings.IndexByte(name, '.'); dot >= 0 {
				device, rest = name[:dot], name[dot:]
			}
			if windowsReserved[strings.ToUpper(strings.TrimRight(device, " "))] {
				name = device + spare + rest
			}
		}
		// Nothing left, or nothing but the extension, which is a hidden file.
		if name == "" || (strings.HasPrefix(name, ".") && !strings.HasPrefix(old, ".")) {
			name = spare + name
		}
		return name, nil
	}, nil
}

// ReformatDate rewrites a date that is in the name.
type ReformatDate struct {
	To    string `ren:"to,primary,required" help:"How to write the date, such as YYYY-MM-DD or D MMM YYYY"`
	From  string `ren:"from" default:"YYYY-MM-DD;YYYY.MM.DD;YYYY_MM_DD;YYYYMMDD;DD-MM-YYYY;DD.MM.YYYY" help:"How the date is written now; several formats separated by ; are tried in this order"`
	Shift string `ren:"shift" help:"Move the date by an amount of time before it is written: +1d is a day later, -2h two hours earlier, +1y 6mo a year and six months later; the units are y, mo, w, d, h, m and s"`
}

func (a *ReformatDate) Type() string { return "reformat_date" }

func (a *ReformatDate) Compile() (Transform, []Problem) {
	var ps []Problem
	to, err := ParseDateLayout(a.To)
	if err != nil {
		ps = append(ps, problem("date.format", "to",
			Message{"problem.date.format.to", "{error}", "Date rewriting rule: the format the date is written with is wrong; {error} is the whole sentence that says why."},
			"error", capital{err}).with("format", a.To))
	}
	var from []*DateLayout
	formats := 0
	for _, format := range strings.Split(a.From, ";") {
		if format = strings.TrimSpace(format); format == "" {
			continue
		}
		formats++
		layout, err := ParseDateLayout(format)
		if err != nil {
			ps = append(ps, problem("date.format", "from",
				Message{"problem.date.format.from", "{format} cannot be used: {error}", "Date rewriting rule: a format the date is read with is wrong; {format} is that format, such as DD/MM, {error} the reason."},
				"format", format, "error", err).with("format", format))
			continue
		}
		// A part that is written and was not read would come out as 1.
		if lacks := layout.lacks(to); len(lacks) > 0 {
			parts := make([]any, len(lacks))
			for i, part := range lacks {
				parts[i] = datePart[part]
			}
			ps = append(ps, problem("date.missing", "from",
				Message{"problem.date.missing", "{format} has no {parts}, which to asks for", "Date rewriting rule: a format the date is read with lacks a part the new format writes; {format} is that format, {parts} the parts."},
				"format", format, "parts", either(parts)).with("format", format))
			continue
		}
		from = append(from, layout)
	}
	if formats == 0 {
		ps = append(ps, problem("date.format", "from",
			Message{"problem.date.format.from_missing", "from needs at least one date format, such as YYYY-MM-DD", "Date rewriting rule: no format to read the date with is given; from is the field's name, not the preposition."}))
	}
	shift, err := ParseDateShift(a.Shift)
	if err != nil {
		ps = append(ps, problem("date.shift", "shift",
			Message{"problem.date.shift", "{error}", "Date rewriting rule: the amount to move the date by cannot be read; {error} is the whole sentence that says why."},
			"error", capital{err}).with("value", a.Shift))
	}
	if len(ps) > 0 {
		return nil, ps
	}
	return func(text string, ctx *FileCtx) (string, error) {
		for _, layout := range from {
			if date, start, end, ok := layout.Find(text); ok {
				written := to.Format(shift.Apply(date))
				if e := ctx.edit(text); e != nil {
					first, last := runeLen(text[:start]), runeLen(text[:end])
					e.keep(0, first)
					e.rewrite(first, last, written) // the date as a whole, not digit for digit
					e.rest(last)
					e.done()
				}
				return text[:start] + written + text[end:], nil
			}
		}
		return text, nil
	}, nil
}
