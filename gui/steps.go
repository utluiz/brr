package gui

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"

	"brr/core"
	"brr/panels"
)

// The steps projection shows the chain as it is: a list of steps, each
// with its attributes. A mode that uses it gets the chain in the JSON of a
// config file and sends it back the same way, so it can show any chain,
// and the engine stays the only one that checks it.

// Catalogue is what the engine offers: a page builds its controls from it.
type Catalogue struct {
	Actions []ActionSpec `json:"actions"`
	Tokens  []TokenSpec  `json:"tokens"`
}

// ActionSpec describes one type of step.
type ActionSpec struct {
	Type   string      `json:"type"`
	Help   string      `json:"help"`
	Fields []FieldSpec `json:"fields"`
}

// FieldSpec describes one attribute of a step.
type FieldSpec struct {
	Name string `json:"name"`
	// Kind is text, number, switch, value (a word or a number, such as
	// "first" or 2) or pairs (a list of two texts).
	Kind     string `json:"kind"`
	Primary  bool   `json:"primary,omitempty"`
	Required bool   `json:"required,omitempty"`
	Tokens   bool   `json:"tokens,omitempty"`
	Regex    bool   `json:"regex,omitempty"`
	// Path says the text is the path of a file: a page puts a button
	// beside it that asks the system for the file. See /api/pick-file.
	Path bool     `json:"path,omitempty"`
	Enum []string `json:"enum,omitempty"`
	// Default is the value of a step that does not set the attribute, in
	// its text form: "false" for a switch, "start" for a place.
	Default string `json:"default"`
	Min     *int   `json:"min,omitempty"`
	Max     *int   `json:"max,omitempty"`
	Help    string `json:"help"`
}

// TokenSpec describes a {token} that text fields read.
type TokenSpec struct {
	Name string `json:"name"`
	Help string `json:"help"`
	// Group is the heading a list shows the token under.
	Group  string `json:"group"`
	Option string `json:"option,omitempty"`
	// OptionKind is "date_format" when the option is one of the date formats.
	OptionKind string `json:"option_kind,omitempty"`
	// Examples are ways to write the option, such as -3 for the last 3 characters.
	Examples []OptionExample `json:"examples,omitempty"`
	// After is the type of the step that gives the token its value: a
	// list offers the token only in a step that comes after one.
	After string `json:"after,omitempty"`
}

// OptionExample is one way to write a token's option, and what it gives.
type OptionExample struct {
	Value string `json:"value"`
	Help  string `json:"help"`
}

var fieldKinds = map[core.FieldKind]string{
	core.KindString: "text", core.KindInt: "number", core.KindBool: "switch", core.KindScalar: "value", core.KindPairs: "pairs",
}

func (a *App) catalogue() Catalogue {
	out := Catalogue{Actions: []ActionSpec{}, Tokens: []TokenSpec{}}
	for _, info := range core.Actions() {
		spec := ActionSpec{Type: info.Type, Help: phrase(actionHelp(info)), Fields: []FieldSpec{}}
		untouched := info.New()
		for _, f := range info.Fields {
			spec.Fields = append(spec.Fields, FieldSpec{Name: f.Name, Kind: fieldKinds[f.Kind], Primary: f.Primary, Required: f.Required,
				Tokens: f.Tokens, Regex: f.Regex, Path: f.Path, Enum: f.Enum, Default: f.Get(untouched), Min: f.Min, Max: f.Max, Help: phrase(fieldHelp(info, f))})
		}
		out.Actions = append(out.Actions, spec)
	}
	out.Tokens = a.tokenSpecs()
	return out
}

// tokenSpecs is the engine's tokens, as a page lists them. A token that
// reads the text of a picture is left out where this program was given
// nothing that reads one: it could only fail.
func (a *App) tokenSpecs() []TokenSpec {
	out := []TokenSpec{}
	for _, token := range core.Tokens() {
		if slices.Contains(token.Reads(), core.ReadsPage) && a.ReadText == nil {
			continue
		}
		spec := TokenSpec{Name: token.Name, Help: phrase(tokenHelp(token)), Group: phrase(tokenGroup(token.Group)), Option: phrase(tokenOption(token)),
			OptionKind: token.OptionKind, After: token.After}
		for _, eg := range token.Examples {
			spec.Examples = append(spec.Examples, OptionExample{Value: eg.Value, Help: phrase(tokenExample(token, eg))})
		}
		out = append(out, spec)
	}
	return out
}

// chainJSON is the chain as a page of the steps projection reads it.
func (a *App) chainJSON() json.RawMessage {
	var out bytes.Buffer
	_ = core.Save(&out, a.chain, core.JSON)
	return out.Bytes()
}

// waiting is a step that is on but lacks a value it cannot do without.
type waiting struct {
	field string // the attribute to fill in
	why   string // the engine's words for it
}

// readChain takes the chain a page of the steps projection sent.
//
// A step that only lacks a value, such as a Replace with nothing to find
// yet, is not an error: someone is still filling it in. It waits, switched
// off, and the other steps go on showing what they do.
func (a *App) readChain(raw json.RawMessage) {
	p, _, problems := core.Load(bytes.NewReader(raw), core.JSON, "")
	a.setChain(p, nil, nil)
	a.unread = problems
	a.waiting = hold(p)
}

// hold switches off the steps of a chain that only lack a value, and
// says which they are.
func hold(p *core.Protocol) map[int]waiting {
	var held map[int]waiting
	for i := range p.Actions {
		step := &p.Actions[i]
		if !step.Enabled {
			continue
		}
		if w, ok := waitingFor(*step); ok {
			step.Enabled = false
			if held == nil {
				held = map[int]waiting{}
			}
			held[i] = w
		}
	}
	return held
}

// waitingFor reports whether all that is wrong with a step is a value that
// is still missing.
func waitingFor(step core.Step) (waiting, bool) {
	problems := core.Validate(&core.Protocol{Version: core.Version, Actions: []core.Step{step}})
	if len(problems) == 0 {
		return waiting{}, false
	}
	for _, p := range problems {
		if p.Code != "field.required" {
			return waiting{}, false
		}
	}
	first := problems[0]
	return waiting{field: first.Path[strings.LastIndex(first.Path, "/")+1:], why: said(first)}, true
}

// unfilled reports whether a step, on or off, still lacks a value it
// cannot do without: one that was added and not filled in yet.
func unfilled(step core.Step) bool {
	step.Enabled = true // the engine does not check a step that is off
	_, waits := waitingFor(step)
	return waits
}

// filled is a chain without its unfilled steps, and for each step that is
// left its place in the chain.
func filled(p *core.Protocol) (*core.Protocol, []int) {
	out, at := *p, []int{}
	out.Actions = nil
	for i, step := range p.Actions {
		if !unfilled(step) {
			out.Actions = append(out.Actions, step)
			at = append(at, i)
		}
	}
	return &out, at
}

// placed moves what the panels say of their steps to where those steps
// are in a chain that holds other steps between them: at is the place of
// each.
func placed(fields panels.Fields, at []int) panels.Fields {
	out := panels.Fields{}
	for path, control := range fields {
		for i, place := range at {
			if rest, ok := strings.CutPrefix(path, pointer(i)); ok && (rest == "" || rest[0] == '/') {
				path = pointer(place) + rest
				break
			}
		}
		out[path] = control
	}
	return out
}
