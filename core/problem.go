// Package core is the rename engine: the data model (a chain of actions),
// its codecs, a pure preview, and the code that renames files on disk.
package core

import (
	"fmt"
	"strconv"
	"strings"
)

// Severity says whether a Problem blocks a run.
type Severity string

const (
	SeverityError   Severity = "error"
	SeverityWarning Severity = "warning"
)

// Problem is one thing wrong with a chain or with a planned rename.
//
// The engine is the only validator. It reports every problem at once, and
// Path names the element of the data model that caused it, so a front end
// can point at the flag, the file line or the field.
type Problem struct {
	// Code is a stable identifier such as "regex.invalid".
	Code     string   `json:"code"`
	Severity Severity `json:"severity"`
	// Path is a JSON Pointer into the model, such as "/actions/2/pattern".
	Path string `json:"path,omitempty"`
	// Message is plain English, ready to show.
	Message string `json:"message"`
	// Params holds the values used in Message, so a UI can rephrase it.
	Params map[string]any `json:"params,omitempty"`
	// File is the index of the file concerned, or -1 for the chain itself.
	File int `json:"file"`

	// ID names the sentence of Message, such as "problem.field.required":
	// one id for each sentence the engine says. Another language's words
	// for the sentence are found by it.
	ID string `json:"id,omitempty"`

	// says and values are what Message was written from: see In.
	says   Message
	values []any
}

// Message is a text the engine says: its id, its English words, and what
// it is. {name} in the words stands for a value. The id is how the words
// of another language are found: nothing looks a text up by its words.
type Message struct {
	ID    string // such as "problem.field.required"
	Text  string // the English words, with {name} for each value
	About string // what the text is and what its values are, for whoever translates it
}

// Phrase is a Message with its values that is said inside another one: why
// something failed, or what a value must be. It travels as an error, and
// reads in English: its words with the values in them. Where it is a value
// of a problem's Message, In says it in the other language too.
type Phrase struct {
	Message
	Values []any // as "name", value pairs
}

func (p *Phrase) Error() string { return Fill(p.Text, p.Values...) }

// Unwrap returns the error the phrase quotes, if it quotes one.
func (p *Phrase) Unwrap() error {
	for i := 1; i < len(p.Values); i += 2 {
		if err, ok := p.Values[i].(error); ok {
			return err
		}
	}
	return nil
}

// because makes a Phrase: its Message, written out, and its values.
//
//	return because(Message{"reason.date_format.empty", "the date format is empty", "Why a date format cannot be used: nothing is written in it."})
func because(says Message, values ...any) *Phrase { return &Phrase{says, values} }

// capital is a value that is said as a sentence of its own: with a capital
// letter first, in whatever language.
type capital struct{ of any }

func (c capital) String() string { return sentence(fmt.Sprint(c.of)) }

// either says a choice of things: "year or month".
func either(things []any) any {
	out := things[len(things)-1]
	for i := len(things) - 2; i >= 0; i-- {
		out = because(Message{"reason.either", "{one} or {other}", "Two things of which either would do, inside another sentence; {one} and {other} are the things, such as year and month."},
			"one", things[i], "other", out)
	}
	return out
}

// Said writes a Message in another language, with its values in it. words
// gives that language's words for a Message, which it finds by the
// Message's ID, and the English ones where it has none. A value that is a
// Phrase is said in the language too; what a message names (a file, a
// pattern, what the system said) stays as it is.
func Said(words func(Message) string, says Message, values ...any) string {
	shown := make([]any, len(values))
	copy(shown, values)
	for i := 1; i < len(shown); i += 2 {
		shown[i] = spoken(words, shown[i])
	}
	return Fill(words(says), shown...)
}

func spoken(words func(Message) string, value any) any {
	switch v := value.(type) {
	case *Phrase:
		return Said(words, v.Message, v.Values...)
	case capital:
		return sentence(fmt.Sprint(spoken(words, v.of)))
	}
	return value
}

// Fill writes values into a text: {name} becomes the value that follows
// "name" in values. What else stands between braces stays as it is.
func Fill(text string, values ...any) string {
	if len(values) < 2 || !strings.Contains(text, "{") {
		return text
	}
	pairs := make([]string, 0, len(values))
	for i := 0; i+1 < len(values); i += 2 {
		pairs = append(pairs, "{"+fmt.Sprint(values[i])+"}", fmt.Sprint(values[i+1]))
	}
	return strings.NewReplacer(pairs...).Replace(text)
}

// Error lets a Problem travel as an error.
func (p Problem) Error() string { return p.Message }

// problem is one thing wrong. What says it is a Message, written out where
// the problem is found, followed by its values as "name", value pairs:
//
//	problem("field.required", path, Message{"problem.field.required", "{field} is required", "A rule lacks a value …; {field} is its name."}, "field", name)
func problem(code, path string, says Message, values ...any) Problem {
	return Problem{Code: code, Severity: SeverityError, Path: path, Message: Fill(says.Text, values...), File: -1, ID: says.ID, says: says, values: values}
}

// In says the problem in another language: see Said. A problem that was
// not written from a Message stays as it is.
func (p Problem) In(words func(Message) string) string {
	if p.says.ID == "" {
		return p.Message
	}
	return Said(words, p.says, p.values...)
}

// Value gives one of the values the problem's message was written with,
// such as the reason of a failure, in another language: see Said. It is
// empty for a name the message has no value of.
func (p Problem) Value(words func(Message) string, name string) string {
	for i := 0; i+1 < len(p.values); i += 2 {
		if p.values[i] == name {
			return fmt.Sprint(spoken(words, p.values[i+1]))
		}
	}
	return ""
}

func (p Problem) warning() Problem {
	p.Severity = SeverityWarning
	return p
}

func (p Problem) with(key string, value any) Problem {
	params := make(map[string]any, len(p.Params)+1)
	for k, v := range p.Params {
		params[k] = v
	}
	params[key] = value
	p.Params = params
	return p
}

func (p Problem) forFile(index int) Problem {
	p.File = index
	return p
}

// HasErrors reports whether any problem has error severity.
func HasErrors(ps []Problem) bool {
	for _, p := range ps {
		if p.Severity == SeverityError {
			return true
		}
	}
	return false
}

// pointer builds a JSON Pointer from its parts.
func pointer(parts ...any) string {
	var b strings.Builder
	for _, part := range parts {
		b.WriteByte('/')
		switch v := part.(type) {
		case int:
			b.WriteString(strconv.Itoa(v))
		case string:
			b.WriteString(strings.NewReplacer("~", "~0", "/", "~1").Replace(v))
		default:
			fmt.Fprint(&b, v)
		}
	}
	return b.String()
}

// under moves problems whose Path is relative below a parent pointer. A
// relative path is an attribute name ("pattern"), an attribute and an
// index ("pairs/2"), or empty for the parent itself.
func under(parent string, ps []Problem) []Problem {
	for i := range ps {
		switch {
		case ps[i].Path == "":
			ps[i].Path = parent
		case !strings.HasPrefix(ps[i].Path, "/"):
			ps[i].Path = parent + "/" + ps[i].Path
		}
	}
	return ps
}

// Origin says where an element of the model came from.
type Origin struct {
	// Arg is the position in the argument list, counted from 1. 0 means none.
	Arg int `json:"arg,omitempty"`
	// File, Line and Column locate the element in a config file.
	File   string `json:"file,omitempty"`
	Line   int    `json:"line,omitempty"`
	Column int    `json:"column,omitempty"`
	// Field is a front end's own id for the control.
	Field string `json:"field,omitempty"`
}

// Origins maps a model path to where it came from.
type Origins map[string]Origin

// Find returns the origin of a path, or of its nearest recorded ancestor.
func (o Origins) Find(path string) (Origin, bool) {
	for {
		if origin, ok := o[path]; ok {
			return origin, true
		}
		cut := strings.LastIndexByte(path, '/')
		if cut < 0 {
			return Origin{}, false
		}
		path = path[:cut]
	}
}
