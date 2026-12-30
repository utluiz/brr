package core

import (
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"github.com/dlclark/regexp2"
	"golang.org/x/text/unicode/norm"
)

// TokenInfo describes a token: a {name} inside a text field that is
// replaced, per file, by a value such as the file's date or a counter.
type TokenInfo struct {
	Name string
	Help string
	// Option describes the text allowed after ":", or is empty.
	Option string
	// OptionKind says what the option is when a program can offer a list
	// for it: OptionDate for a date format. It is empty for any other text.
	OptionKind string
	// Examples are ways to write the option, for a list to offer.
	Examples []OptionExample
	// Group is the heading a list of the tokens shows the token under.
	Group string
	// After is the type of the step that gives the token its value, such
	// as names_from_list for {column}. Without that step earlier in the
	// chain the token is a problem, and a list of tokens leaves it out.
	After string

	// reads names what the token needs from inside the file, such as
	// "audio" for a song's tags: one or more of contentKinds, or ReadsPage
	// for the text of a picture. Chain.Prepare reads it before a preview.
	reads []string
	check func(option string) error
	eval  func(ctx *FileCtx, option string) (string, error)
}

// Reads names what the token needs from inside the file, if anything:
// "audio" for the tags of a song, ReadsPage for the text of a picture.
func (t *TokenInfo) Reads() []string { return t.reads }

// OptionExample is one way to write a token's option, and what it gives.
type OptionExample struct{ Value, Help string }

// OptionDate is the OptionKind of a token whose option is a date format.
const OptionDate = "date_format"

// The groups of the tokens.
const (
	groupFile  = "File"
	groupCount = "Counting"
	groupDate  = "Dates"
	groupMore  = "Random"
	groupList  = "List file"
	groupSong  = "Song tags"
	groupPage  = "Scanned pages"
)

var (
	tokens     = map[string]*TokenInfo{}
	tokenOrder []string
)

// RegisterToken adds a token. check validates the option once, when the
// chain is compiled; eval produces the value for one file.
func RegisterToken(info TokenInfo, check func(option string) error, eval func(ctx *FileCtx, option string) (string, error)) {
	if _, dup := tokens[info.Name]; dup {
		panic("core: token registered twice: " + info.Name)
	}
	info.check, info.eval = check, eval
	tokens[info.Name] = &info
	tokenOrder = append(tokenOrder, info.Name)
}

// Tokens lists the registered tokens in registration order.
func Tokens() []*TokenInfo {
	out := make([]*TokenInfo, len(tokenOrder))
	for i, name := range tokenOrder {
		out[i] = tokens[name]
	}
	return out
}

type partKind int

const (
	partLiteral partKind = iota
	partToken
	partGroup      // $1: a numbered group of the match
	partNamedGroup // ${name}
)

type templatePart struct {
	kind   partKind
	text   string // literal text, or the group name
	group  int
	token  *TokenInfo
	option string
	// depth is 0 for the text itself and 1 for the fallback of one of its
	// tokens: the text after | that stands in for an empty value. A token
	// in a fallback may have one too, at depth 2.
	depth int
}

// Template is a parsed text field: literal text mixed with tokens and, in
// replacement fields, references to groups of the match.
//
// The parts of a fallback come right after their token, one level deeper,
// so whoever walks the parts meets every token, the inner ones too.
type Template struct{ parts []templatePart }

// after returns the index of the part that follows part i and its fallback.
func (t *Template) after(i int) int {
	end := i + 1
	for end < len(t.parts) && t.parts[end].depth > t.parts[i].depth {
		end++
	}
	return end
}

var tokenName = regexp.MustCompile(`^[a-z][a-z0-9_.]*$`)

// parseTemplate reads a text field. {{ and }} are literal braces. With refs
// set, $1, ${name}, $& and \1 refer to groups of the match and $$ is a
// literal dollar. Problems carry field as their path.
//
// The text is read in NFC, the form the names are compared in: see
// Chain.rename.
func parseTemplate(field, s string, refs bool) (*Template, []Problem) {
	s = norm.NFC.String(s)
	var (
		t   Template
		ps  []Problem
		lit strings.Builder
	)
	flush := func() {
		if lit.Len() > 0 {
			t.parts = append(t.parts, templatePart{kind: partLiteral, text: lit.String()})
			lit.Reset()
		}
	}
	for i := 0; i < len(s); {
		c := s[i]
		next := byte(0)
		if i+1 < len(s) {
			next = s[i+1]
		}
		switch {
		case refs && c == '$' && next == '$':
			lit.WriteByte('$')
			i += 2
		case refs && c == '$' && next == '&':
			flush()
			t.parts = append(t.parts, templatePart{kind: partGroup})
			i += 2
		case refs && (c == '$' || c == '\\') && next >= '0' && next <= '9',
			refs && c == '$' && next == '-' && i+2 < len(s) && s[i+2] >= '0' && s[i+2] <= '9':
			// $1, \1, or $-1 for a group counted from the end.
			end := i + 1
			if next == '-' {
				end++
			}
			for end < len(s) && s[end] >= '0' && s[end] <= '9' && (c == '$' || end == i+1) {
				end++
			}
			n, _ := strconv.Atoi(s[i+1 : end])
			flush()
			t.parts = append(t.parts, templatePart{kind: partGroup, group: n})
			i = end
		case refs && c == '$' && next == '{':
			end := strings.IndexByte(s[i:], '}')
			if end < 0 {
				ps = append(ps, problem("token.syntax", field,
					Message{"problem.token.syntax.group_open", "${ has no closing }. Write $$ for a literal dollar sign", "Shown on a replacement text where ${ begins a reference to a matched group and no } closes it; $$ gives a plain dollar sign."}))
				lit.WriteString(s[i:])
				i = len(s)
				continue
			}
			name := s[i+2 : i+end]
			flush()
			if n, err := strconv.Atoi(name); err == nil {
				t.parts = append(t.parts, templatePart{kind: partGroup, group: n})
			} else {
				t.parts = append(t.parts, templatePart{kind: partNamedGroup, text: name})
			}
			i += end + 1
		case c == '{' && next == '{':
			lit.WriteByte('{')
			i += 2
		case c == '}' && next == '}':
			lit.WriteByte('}')
			i += 2
		case c == '{':
			end := tokenEnd(s[i:])
			if end < 0 {
				ps = append(ps, problem("token.syntax", field,
					Message{"problem.token.syntax.open", "{ has no closing }. Write {{ for a literal brace", "Shown on a text field where { begins a token, a placeholder for a value such as the file's name, and no } closes it; {{ gives a plain brace."}))
				lit.WriteString(s[i:])
				i = len(s)
				continue
			}
			parts, problems := parseToken(field, s[i+1:i+end])
			if len(problems) > 0 {
				ps = append(ps, problems...)
				lit.WriteString(s[i : i+end+1])
			} else {
				flush()
				t.parts = append(t.parts, parts...)
			}
			i += end + 1
		case c == '}':
			ps = append(ps, problem("token.syntax", field,
				Message{"problem.token.syntax.close", "} has no opening {. Write }} for a literal brace", "Shown on a text field where } has no { before it to close; }} gives a plain brace."}))
			lit.WriteByte('}')
			i++
		default:
			lit.WriteByte(c)
			i++
		}
	}
	flush()
	return &t, ps
}

// tokenEnd returns the index of the } that closes the token s begins
// with, or -1. The fallback of a token may hold tokens, so braces nest;
// {{ is a literal brace there, as it is outside a token.
func tokenEnd(s string) int {
	depth := 0
	for i := 0; i < len(s); i++ {
		switch {
		case s[i] == '{' && i > 0 && i+1 < len(s) && s[i+1] == '{':
			i++
		case s[i] == '{':
			depth++
		case s[i] == '}':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return -1
}

// parseToken reads what is between the braces of a token. It returns the
// token and, after it, the parts of its fallback.
func parseToken(field, body string) ([]templatePart, []Problem) {
	part := templatePart{kind: partToken}
	var fallback *Template
	var ps []Problem
	if bar := strings.IndexByte(body, '|'); bar >= 0 {
		// A fallback is a text of its own: {audio.title|{name}}. It has no
		// groups of a match, so a dollar sign there is always literal.
		fallback, ps = parseTemplate(field, body[bar+1:], false)
		body = body[:bar]
	}
	name := body
	if colon := strings.IndexByte(body, ':'); colon >= 0 {
		name, part.option = body[:colon], body[colon+1:]
	}
	if !tokenName.MatchString(name) {
		return nil, append(ps, problem("token.syntax", field,
			Message{"problem.token.syntax.name", "{{text}} is not a token. Write {{ for a literal brace", "Shown on a text field where what is between braces cannot be the name of a token; {text} is the text between the braces."},
			"text", body))
	}
	info, ok := tokens[name]
	if !ok {
		return nil, append(ps, problem("token.unknown", field,
			Message{"problem.token.unknown", "Unknown token {{token}}. Write {{ for a literal brace", "Shown on a text field that holds a word in braces that is no token, a placeholder for a value such as the file's name; {token} is that word."},
			"token", name).with("token", name))
	}
	part.token = info
	if info.check != nil {
		if err := info.check(part.option); err != nil {
			return nil, append(ps, problem("token.option", field,
				Message{"problem.token.option.reason", "{{token}}: {error}", "Text field where a token is written with an option it cannot take; {token} is the token with its option, such as size:x, {error} the reason."},
				"token", body, "error", err).with("token", name))
		}
	} else if part.option != "" {
		return nil, append(ps, problem("token.option", field,
			Message{"problem.token.option.none", "{{token}} takes no option", "Text field where a token is written with : and an option it does not have; {token} is the token's name, such as size."},
			"token", name).with("token", name))
	}
	parts := []templatePart{part}
	if fallback != nil {
		for _, p := range fallback.parts {
			p.depth++
			parts = append(parts, p)
		}
	}
	return parts, ps
}

// tokenStepProblems reports the tokens that only an earlier step gives a
// value and that have no such step: {column} with no list file before it.
// A token nothing can fill is a mistake in the chain, not in each file.
func tokenStepProblems(p *Protocol) []Problem {
	var ps []Problem
	earlier := map[string]bool{}
	for i, step := range p.Actions {
		if !step.Enabled || step.Action == nil {
			continue
		}
		info, ok := Lookup(step.Action.Type())
		if !ok {
			continue
		}
		check := func(text string, path ...any) {
			if !strings.Contains(text, "{") {
				return
			}
			// Read as a replacement, where ${name} is a group: so that no group is taken for a token.
			t, _ := parseTemplate("", text, true)
			for _, part := range t.parts {
				if part.kind != partToken || part.token.After == "" || earlier[part.token.After] {
					continue
				}
				needs, _ := Lookup(part.token.After)
				ps = append(ps, problem("token.step_missing", pointer(append([]any{"actions", i}, path...)...),
					Message{"problem.token.step_missing", "{{token}} needs this step before it: {step} ({type})", "A token is used and no earlier rule gives it a value; {token} is the token's name, {step} what the needed rule does, {type} its type."},
					"token", part.token.Name, "step", because(needs.HelpMessage()), "type", part.token.After).
					with("token", part.token.Name).with("needs", part.token.After))
			}
		}
		for f := range info.Fields {
			switch field := &info.Fields[f]; {
			case !field.Tokens:
			case field.Kind == KindString:
				check(field.Get(step.Action), field.Name)
			case field.Kind == KindPairs:
				for n, pair := range field.Pairs(step.Action) {
					check(pair.From, field.Name, n)
					check(pair.To, field.Name, n)
				}
			}
		}
		earlier[step.Action.Type()] = true
	}
	return ps
}

// constant returns the text when the template has no per-file parts.
func (t *Template) constant() (string, bool) {
	var b strings.Builder
	for _, p := range t.parts {
		if p.kind != partLiteral {
			return "", false
		}
		b.WriteString(p.text)
	}
	return b.String(), true
}

// groups gives a replacement the texts its $1 and ${name} refer to. Each
// is a piece of the text being edited, and at is where it begins there,
// in characters (runes); it is -1 for a group that is not there.
type groups interface {
	byNumber(n int) (text string, at int)
	byName(name string) (text string, at int)
}

// matchGroups are the groups of a regular expression match.
type matchGroups struct{ m *regexp2.Match }

func (g matchGroups) byNumber(n int) (string, int) {
	if n < 0 {
		return "", -1
	}
	return groupText(g.m.GroupByNumber(n))
}

func (g matchGroups) byName(name string) (string, int) {
	return groupText(g.m.GroupByName(name))
}

func groupText(group *regexp2.Group) (string, int) {
	if group == nil || len(group.Captures) == 0 {
		return "", -1
	}
	return group.String(), group.Index
}

// expand produces the text for one file, in a field that is not a
// replacement.
func (t *Template) expand(ctx *FileCtx) (string, error) { return t.write(ctx, nil, nil) }

// write is expand for a replacement as well: g holds the groups of the
// current match, or is nil. It also says on e, piece by piece, where the
// text comes from (see trace.go): a group of the match is text of the name
// that is kept, {name} and {ext} are text of the old name, and the rest
// is added.
func (t *Template) write(ctx *FileCtx, g groups, e *edit) (string, error) {
	if len(t.parts) == 1 && t.parts[0].kind == partLiteral {
		e.add(t.parts[0].text)
		return t.parts[0].text, nil
	}
	var b strings.Builder
	for i := 0; i < len(t.parts); i++ {
		p := &t.parts[i]
		switch p.kind {
		case partLiteral:
			b.WriteString(p.text)
			e.add(p.text)
		case partToken:
			value, err := p.token.eval(ctx, p.option)
			// A token with nothing to give for this file: its fallback
			// stands in, and without one the reason is said.
			if none := (*noValue)(nil); errors.As(err, &none) {
				if value, err = "", none.why; t.after(i) > i+1 {
					err = nil
				}
			}
			if err != nil {
				return "", because(Message{"reason.token.value", "{{token}}: {error}", "Why a rule fails on a file: a token has no value there; {token} is the token's name, {error} the reason."}, "token", p.token.Name, "error", err)
			}
			b.WriteString(value)
			if value == "" {
				continue
			}
			i = t.after(i) - 1 // the fallback is for an empty value only
			if e == nil {
				continue
			}
			if from, to, ok := oldNamePlace(ctx, p); ok {
				e.old(from, to)
			} else {
				e.add(value)
			}
		case partGroup, partNamedGroup:
			if g == nil {
				continue
			}
			var (
				text string
				at   int
			)
			if p.kind == partGroup {
				text, at = g.byNumber(p.group)
			} else {
				text, at = g.byName(p.text)
			}
			b.WriteString(text)
			switch {
			case e == nil:
			case at >= 0:
				e.keep(at, at+runeLen(text))
			default:
				e.add(text)
			}
		}
	}
	return b.String(), nil
}

// oldNamePlace says which characters of the old name a token stands for:
// {name} and {ext} do, whole or the part their option keeps.
func oldNamePlace(ctx *FileCtx, p *templatePart) (from, to int, ok bool) {
	text, base := ctx.Stem, 0
	switch p.token.Name {
	case "name":
	case "ext":
		text, base = ctx.Ext, runeLen(ctx.Stem)+1
	default:
		return 0, 0, false
	}
	r, err := parseTextSlice(p.option)
	if err != nil {
		return 0, 0, false
	}
	cs := chars(text)
	first, last := r.bounds(len(cs))
	at := runeOffsets(cs)
	return base + at[first], base + at[last], true
}

// textSlice is the option of text tokens: the part of the value to keep.
// A number alone keeps that many characters, from the start or, when it is
// negative, from the end: "5", "-3". Two numbers around a colon are a slice
// as Python writes it: "2:5" drops the first 2 and stops at the 5th, "2:"
// only drops the first 2, ":-3" drops the last 3. A number past an end of
// the value stops at that end.
type textSlice struct {
	start, end       int
	hasStart, hasEnd bool
}

// sliceOption and sliceExamples describe a textSlice to who writes one.
const sliceOption = "part to keep, such as 5, -3 or 2:5"

var sliceExamples = []OptionExample{
	{"5", "The first 5 characters"},
	{"-3", "The last 3"},
	{"2:", "All but the first 2"},
	{":-3", "All but the last 3"},
	{"2:5", "The 3rd to the 5th: after 2, up to 5"},
}

func parseTextSlice(option string) (textSlice, error) {
	var r textSlice
	if option == "" {
		return r, nil
	}
	bad := because(Message{"reason.token.slice", "the part to keep must be a number of characters, such as 5 or -3, or a slice, such as 2:5", "Why the option of a token such as {name:5} cannot be read; the examples are written as they are."})
	first, last, isSlice := strings.Cut(option, ":")
	if !isSlice {
		n, err := strconv.Atoi(option)
		if err != nil {
			return r, bad
		}
		if n < 0 {
			return textSlice{start: n, hasStart: true}, nil
		}
		return textSlice{end: n, hasEnd: true}, nil
	}
	var err error
	if first != "" {
		if r.start, err = strconv.Atoi(first); err != nil {
			return r, bad
		}
		r.hasStart = true
	}
	if last != "" {
		if r.end, err = strconv.Atoi(last); err != nil {
			return r, bad
		}
		r.hasEnd = true
	}
	return r, nil
}

func (r textSlice) apply(s string) string {
	if !r.hasStart && !r.hasEnd {
		return s
	}
	cs := chars(s)
	from, to := r.bounds(len(cs))
	return join(cs[from:to])
}

// bounds is the part of a text of n characters that the slice keeps.
func (r textSlice) bounds(n int) (from, to int) {
	from, to = 0, n
	if r.hasStart {
		from = slicePoint(r.start, n)
	}
	if r.hasEnd {
		to = slicePoint(r.end, n)
	}
	if from >= to {
		return 0, 0
	}
	return from, to
}

// slicePoint is where a number of a slice cuts a text of n characters.
func slicePoint(i, n int) int {
	if i < 0 {
		i += n
	}
	return max(0, min(i, n))
}

func checkTextSlice(option string) error {
	_, err := parseTextSlice(option)
	return err
}

// checkNumber makes the check of an option that is a number from 1 to
// 20. wrong says so, for what the number counts.
func checkNumber(wrong Message) func(option string) error {
	return func(option string) error {
		if option == "" {
			return nil
		}
		if n, err := strconv.Atoi(option); err != nil || n < 1 || n > 20 {
			return because(wrong)
		}
		return nil
	}
}

func checkDigits(option string) error {
	return checkNumber(Message{"reason.token.count.digits", "the number of digits must be between 1 and 20", "Why the option of a token that writes a number, such as {counter:3}, cannot be used."})(option)
}

func checkDateFormat(option string) error {
	if option == "" {
		return nil
	}
	_, err := ParseDateLayout(option)
	return err
}

// dateToken makes a token for one of the file's dates. The option is a
// date format; without one the date is written as YYYY-MM-DD.
func dateToken(source string) func(ctx *FileCtx, option string) (string, error) {
	return func(ctx *FileCtx, option string) (string, error) {
		t, err := ctx.when(source)
		if err != nil || t.IsZero() {
			return "", err // no date is an empty value, so that {created|unknown} works
		}
		if option == "" {
			option = "YYYY-MM-DD"
		}
		layout, err := ParseDateLayout(option)
		if err != nil {
			return "", err
		}
		return layout.Format(t), nil
	}
}

// randomToken makes a token of random characters of one of randomSets.
// The option is how many; without one it is length.
func randomToken(set string, length int) func(ctx *FileCtx, option string) (string, error) {
	symbols := chars(randomSets[set])
	return func(ctx *FileCtx, option string) (string, error) {
		n := length
		if option != "" {
			n, _ = strconv.Atoi(option)
		}
		return ctx.randomText(0, symbols, n)
	}
}

func init() {
	date := func(name, help string) TokenInfo {
		return TokenInfo{Name: name, Group: groupDate, Help: help, Option: "date format, such as YYYYMMDD", OptionKind: OptionDate}
	}
	RegisterToken(TokenInfo{Name: "name", Group: groupFile, Help: "The original name, without its extension", Option: sliceOption, Examples: sliceExamples},
		checkTextSlice,
		func(ctx *FileCtx, option string) (string, error) {
			r, _ := parseTextSlice(option)
			return r.apply(ctx.Stem), nil
		})
	RegisterToken(TokenInfo{Name: "ext", Group: groupFile, Help: "The original extension, without the dot", Option: sliceOption, Examples: sliceExamples},
		checkTextSlice,
		func(ctx *FileCtx, option string) (string, error) {
			r, _ := parseTextSlice(option)
			return r.apply(ctx.Ext), nil
		})
	RegisterToken(TokenInfo{Name: "counter", Group: groupCount, Help: "A number that goes up by one for each file, from 1", Option: "number of digits, such as 3"},
		checkDigits,
		func(ctx *FileCtx, option string) (string, error) {
			width, _ := strconv.Atoi(option)
			return fmt.Sprintf("%0*d", width, ctx.seq("")+1), nil
		})
	RegisterToken(TokenInfo{Name: "count", Group: groupCount, Help: "How many files are in the list"}, nil,
		func(ctx *FileCtx, _ string) (string, error) { return strconv.Itoa(ctx.Total), nil })
	RegisterToken(date("date", "The date the file was last modified"), checkDateFormat, dateToken("modified"))
	RegisterToken(date("created", "The date the file was created"), checkDateFormat, dateToken("created"))
	RegisterToken(date("accessed", "The date the file was last opened"), checkDateFormat, dateToken("accessed"))
	RegisterToken(date("now", "The current date"), checkDateFormat, dateToken("now"))
	taken := date("taken", "The date a photo or a video was taken, from inside the file")
	taken.reads = takenReads
	RegisterToken(taken, checkDateFormat, dateToken("taken"))
	RegisterToken(TokenInfo{Name: "parent", Group: groupFile, Help: "The name of the folder the file is in", Option: "number of folders up, such as 2"},
		checkNumber(Message{"reason.token.count.folders", "the number of folders up must be between 1 and 20", "Why the option of the token for a folder's name, such as {parent:2}, cannot be used: it says how many folders above the file."}),
		func(ctx *FileCtx, option string) (string, error) {
			up := 1
			if option != "" {
				up, _ = strconv.Atoi(option)
			}
			folders := parents(ctx.Entry.Dir)
			if up > len(folders) {
				return "", nil
			}
			return folders[len(folders)-up], nil
		})
	RegisterToken(TokenInfo{Name: "size", Group: groupFile, Help: "The size of the file, in bytes"}, nil,
		func(ctx *FileCtx, _ string) (string, error) { return strconv.FormatInt(ctx.Entry.Size, 10), nil })
	RegisterToken(TokenInfo{Name: "random.string", Group: groupMore, Help: "Random letters and digits, different for every file", Option: "number of characters, such as 6"},
		checkNumber(Message{"reason.token.count.characters", "the number of characters must be between 1 and 20", "Why the option of the token for a random text, such as {random.string:6}, cannot be used."}),
		randomToken("alphanumeric", 8))
	RegisterToken(TokenInfo{Name: "random.number", Group: groupMore, Help: "A random number of 6 digits, different for every file", Option: "number of digits, such as 4"},
		checkDigits, randomToken("digits", 6))
	RegisterToken(TokenInfo{Name: "column", Group: groupList, After: "names_from_list",
		Help: "A column of the file's line in the list file, such as the 2nd of a CSV file", Option: "column number, such as 2"},
		func(option string) error {
			if n, err := strconv.Atoi(option); option != "" && (err != nil || n < 1) {
				return because(Message{"reason.token.column", "the column must be a number from 1, such as {column:2}", "Why the option of the token for a column of a list file cannot be used; {column:2} is written as it is."})
			}
			return nil
		},
		func(ctx *FileCtx, option string) (string, error) {
			if ctx.row == nil {
				return "", because(Message{"reason.token.no_list_line", "the file has no line of a list file: a step that takes names from one must run on it first", "Why the token for a column of a list file has no value on a file: no earlier rule gave the file a line of such a list."})
			}
			n := 1
			if option != "" {
				n, _ = strconv.Atoi(option)
			}
			if n > len(ctx.row) {
				return "", nil
			}
			return ctx.row[n-1], nil
		})
	registerAudioTokens()
	registerContentTokens()
	registerPageTokens()
}
