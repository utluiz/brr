// Package panels turns the state of the panels into a chain and back. It
// is the projection of the Classic mode of the GUI:
// the panels are a way to edit a chain, and the chain stays the truth.
package panels

import (
	"bytes"
	"fmt"
	"strconv"
	"strings"

	"brr/core"
)

// State is what the panels show. Field names in JSON are the control ids
// the pages use: "replace.find" is State.Replace.Find.
type State struct {
	Regex     Regex     `json:"regex"`
	Name      Name      `json:"name"`
	Replace   Replace   `json:"replace"`
	Case      Case      `json:"case"`
	Remove    Remove    `json:"remove"`
	Move      Move      `json:"move"`
	Add       Add       `json:"add"`
	Date      Date      `json:"date"`
	Folder    Folder    `json:"folder"`
	Numbering Numbering `json:"numbering"`
	Extension Extension `json:"extension"`
	Filters   Filters   `json:"filters"`
	// Sort is the order files are numbered in: a column, "-" to reverse.
	Sort string `json:"sort"`
}

type Regex struct {
	On         bool   `json:"on"`
	Match      string `json:"match"`
	Replace    string `json:"replace"`
	IncludeExt bool   `json:"include_ext"`
	Simple     bool   `json:"simple"` // wildcards instead of a regular expression
}

type Name struct {
	On   bool   `json:"on"`
	Mode string `json:"mode"` // keep, remove, fixed
	Text string `json:"text"`
}

type Replace struct {
	On        bool   `json:"on"`
	Find      string `json:"find"`
	With      string `json:"with"`
	MatchCase bool   `json:"match_case"`
	First     bool   `json:"first"`
}

type Case struct {
	On     bool   `json:"on"`
	Mode   string `json:"mode"` // same, or a value of the case action
	Except string `json:"except"`
}

type Remove struct {
	On           bool   `json:"on"`
	First        int    `json:"first"`
	Last         int    `json:"last"`
	From         int    `json:"from"`
	To           int    `json:"to"`
	Chars        string `json:"chars"`
	Words        string `json:"words"`
	CropMode     string `json:"crop_mode"` // before, after
	Crop         string `json:"crop"`
	Digits       bool   `json:"digits"`
	Letters      bool   `json:"letters"`
	Symbols      bool   `json:"symbols"`
	Accents      bool   `json:"accents"`
	Trim         bool   `json:"trim"`
	DoubleSpaces bool   `json:"double_spaces"`
	LeadDots     string `json:"lead_dots"` // none, ".", ".."
}

type Move struct {
	On       bool   `json:"on"`
	Mode     string `json:"mode"` // none, first, last
	Count    int    `json:"count"`
	To       string `json:"to"` // start, end, position
	Position int    `json:"position"`
}

type Add struct {
	On        bool   `json:"on"`
	Prefix    string `json:"prefix"`
	Insert    string `json:"insert"`
	At        int    `json:"at"`
	Suffix    string `json:"suffix"`
	WordSpace bool   `json:"word_space"`
}

type Date struct {
	On        bool   `json:"on"`
	Mode      string `json:"mode"` // none, prefix, suffix
	Type      string `json:"type"` // modified, created, accessed, now
	Format    string `json:"format"`
	Separator string `json:"separator"`
	Offset    string `json:"offset"`
}

type Folder struct {
	On        bool   `json:"on"`
	Mode      string `json:"mode"` // none, prefix, suffix
	Separator string `json:"separator"`
	Levels    int    `json:"levels"`
}

type Numbering struct {
	On        bool   `json:"on"`
	Mode      string `json:"mode"` // none, prefix, suffix, insert
	At        int    `json:"at"`
	Start     int    `json:"start"`
	Step      int    `json:"step"`
	Pad       string `json:"pad"` // auto, or a number of digits
	Separator string `json:"separator"`
	PerFolder bool   `json:"per_folder"`
	Type      string `json:"type"` // a format of the numbering action
	Upper     bool   `json:"upper"`
}

type Extension struct {
	On   bool   `json:"on"`
	Mode string `json:"mode"` // same, lower, upper, fixed, extra, remove
	Text string `json:"text"`
}

type Filters struct {
	On         bool   `json:"on"`
	Mask       string `json:"mask"`
	Exclude    string `json:"exclude"`
	Kind       string `json:"kind"` // both, files, folders
	Hidden     bool   `json:"hidden"`
	Subfolders bool   `json:"subfolders"`
	Group      bool   `json:"group"` // files that differ only by extension move together
}

// Default is the state of untouched panels: everything on, nothing set.
func Default() State {
	return State{
		Regex:     Regex{On: true},
		Name:      Name{On: true, Mode: "keep"},
		Replace:   Replace{On: true},
		Case:      Case{On: true, Mode: "same"},
		Remove:    Remove{On: true, CropMode: "before", LeadDots: "none"},
		Move:      Move{On: true, Mode: "none", Count: 1, To: "end"},
		Add:       Add{On: true},
		Date:      Date{On: true, Mode: "none", Type: "modified", Format: "YYYY-MM-DD", Separator: "_"},
		Folder:    Folder{On: true, Mode: "none", Separator: "_", Levels: 1},
		Numbering: Numbering{On: true, Mode: "none", Start: 1, Step: 1, Pad: "auto", Separator: "_", Type: "decimal"},
		Extension: Extension{On: true, Mode: "same"},
		Filters:   Filters{On: true, Kind: core.KindBoth},
	}
}

// Fields maps places in a chain to the controls they came from: the path
// of a step to its panel ("/actions/2" → "replace"), and the path of an
// attribute to its control ("/actions/2/find" → "replace.find").
type Fields map[string]string

// Find returns the control for a problem path: the control of the
// attribute, or else of the nearest thing above it.
func (f Fields) Find(path string) string {
	for path != "" {
		if control, ok := f[path]; ok {
			return control
		}
		path = path[:strings.LastIndexByte(path, '/')]
	}
	return ""
}

// Invalid is a control whose value could not be put into the chain at all.
type Invalid struct {
	Control string
	Message string
}

// builder collects the steps the panels stand for.
type builder struct {
	p       *core.Protocol
	fields  Fields
	tokens  map[string]bool // the controls that filled an attribute which reads {tokens}
	invalid []Invalid
	panel   string
	on      bool
}

// attr is one attribute of a step: its name, its value in text form, and
// the control the value came from.
type attr struct{ name, value, control string }

func text(name, value, control string) attr { return attr{name, value, control} }
func number(name string, value int, control string) attr {
	return attr{name, strconv.Itoa(value), control}
}
func flag(name string, value bool, control string) attr {
	return attr{name, strconv.FormatBool(value), control}
}

// step appends a step of the current panel and returns it.
func (b *builder) step(typ string, attrs ...attr) *core.Step {
	info, ok := core.Lookup(typ)
	if !ok {
		panic("panels: no action of type " + typ)
	}
	action := info.New()
	path := fmt.Sprintf("/actions/%d", len(b.p.Actions))
	b.fields[path] = b.panel
	for _, a := range attrs {
		field := info.Field(a.name)
		if field == nil {
			panic("panels: " + typ + " has no attribute " + a.name)
		}
		b.fields[path+"/"+a.name] = b.panel + "." + a.control
		if field.Tokens {
			b.tokens[b.panel+"."+a.control] = true
		}
		if err := field.Set(action, a.value); err != nil {
			b.invalid = append(b.invalid, Invalid{b.panel + "." + a.control, fmt.Sprintf("%s %v", a.control, err)})
		}
	}
	step := core.NewStep(action)
	step.Enabled = b.on
	b.p.Actions = append(b.p.Actions, step)
	return &b.p.Actions[len(b.p.Actions)-1]
}

// place is the "at" of an action that adds text at the start or the end.
func place(mode string) string {
	if mode == "suffix" {
		return "end"
	}
	return "start"
}

// ToChain builds the chain the panels stand for. Panels run in the order
// of their numbers; a panel that is switched off keeps its steps in the
// chain, disabled.
func ToChain(s State) (*core.Protocol, Fields, []Invalid) {
	b := build(&s)
	if f := s.Filters; f.On {
		sel := core.Select{Include: f.Mask, Exclude: f.Exclude, Kind: f.Kind, Hidden: f.Hidden, Recursive: f.Subfolders}
		if sel.Kind == core.KindBoth {
			sel.Kind = ""
		}
		if sel != (core.Select{}) {
			b.p.Select = &sel
		}
		b.p.GroupByStem = f.Group
		for attr, control := range map[string]string{"": "", "/include": ".mask", "/exclude": ".exclude", "/kind": ".kind", "/hidden": ".hidden", "/recursive": ".subfolders"} {
			b.fields["/select"+attr] = "filters" + control
		}
		b.fields["/group_by_stem"] = "filters.group"
	}
	return b.p, b.fields, b.invalid
}

// build writes the steps of the panels.
func build(s *State) *builder {
	b := &builder{p: &core.Protocol{Version: core.Version, OrderBy: s.Sort}, fields: Fields{"/order_by": "sort"}, tokens: map[string]bool{}}
	for _, sl := range slots {
		b.panel, b.on = sl.panel, sl.on(s)
		sl.emit(s, b)
	}
	return b
}

// probe is a state in which every panel writes its steps and every free
// text holds something. Simple is the one switch that changes what a text
// is: see TokenControls.
func probe(simple bool) State {
	s := Default()
	s.Regex.Match, s.Regex.Replace, s.Regex.Simple = "x", "x", simple
	s.Name.Mode, s.Name.Text = "fixed", "x"
	s.Replace.Find, s.Replace.With = "x", "x"
	s.Case.Mode, s.Case.Except = "upper", "x"
	s.Remove.Chars, s.Remove.Words, s.Remove.Crop = "x", "x", "x"
	s.Add.Prefix, s.Add.Insert, s.Add.Suffix = "x", "x", "x"
	s.Date.Mode, s.Date.Offset = "prefix", "+1d"
	s.Folder.Mode = "prefix"
	s.Numbering.Mode = "prefix"
	s.Extension.Mode, s.Extension.Text = "fixed", "x"
	return s
}

// TokenControls lists the controls whose text reads {tokens}, such as
// "name.text", so that a page can help with them. The value is "" for a
// control that always does, or the switch that must be on for it: Match is
// a text with Simple on, and a regular expression, where braces mean
// something else, without.
//
// Nothing is listed by hand. The panels are filled in, and a control reads
// tokens when the engine says that the attribute it wrote does.
func TokenControls() map[string]string {
	plain, simple := probe(false), probe(true)
	always, withSimple := build(&plain).tokens, build(&simple).tokens
	out := map[string]string{}
	for control := range withSimple {
		if always[control] {
			out[control] = ""
		} else {
			out[control] = "regex.simple"
		}
	}
	return out
}

// view is a step as the panels read it back: only the attributes that are
// not at their default, in text form.
type view struct {
	typ   string
	step  *core.Step
	attrs map[string]string
}

func (v *view) get(name string) string { return v.attrs[name] }
func (v *view) on(name string) bool    { return v.attrs[name] == "true" }
func (v *view) int(name string) int {
	n, _ := strconv.Atoi(v.attrs[name])
	return n
}

func newView(step *core.Step) *view {
	v := &view{step: step, attrs: map[string]string{}}
	if step.Action == nil {
		return v
	}
	v.typ = step.Action.Type()
	info, ok := core.Lookup(v.typ)
	if !ok {
		v.typ = "" // an action this build does not know
		return v
	}
	for i := range info.Fields {
		if f := &info.Fields[i]; !f.IsDefault(step.Action) {
			v.attrs[f.Name] = f.Get(step.Action)
		}
	}
	return v
}

// FromChain reads a chain into panels. ok is false when the panels cannot
// show the chain exactly: steps in another order, two steps of one kind,
// or options the panels do not have. The caller then shows the chain as a
// read-only list, so that nothing in it is lost.
func FromChain(p *core.Protocol) (State, bool) {
	s := Default()
	s.Sort = p.OrderBy
	s.Filters.Group = p.GroupByStem
	if sel := p.Select; sel != nil {
		s.Filters.Mask, s.Filters.Exclude, s.Filters.Hidden, s.Filters.Subfolders = sel.Include, sel.Exclude, sel.Hidden, sel.Recursive
		if sel.Kind != "" {
			s.Filters.Kind = sel.Kind
		}
	}
	next := 0
	enabled := map[string]bool{}
	for i := range p.Actions {
		v := newView(&p.Actions[i])
		found := false
		for ; next < len(slots) && !found; next++ {
			if sl := slots[next]; sl.absorb(&s, v) {
				found = true
				if was, seen := enabled[sl.panel]; seen && was != v.step.Enabled {
					return Default(), false // half of a panel cannot be off
				}
				enabled[sl.panel] = v.step.Enabled
				if sl.repeat {
					break // the next step may belong to this slot too
				}
			}
		}
		if !found {
			return Default(), false
		}
	}
	for _, sl := range slots {
		if on, seen := enabled[sl.panel]; seen {
			sl.setOn(&s, on)
		}
	}
	// The panels show the chain only if they would write the same chain.
	again, _, invalid := ToChain(s)
	if len(invalid) > 0 || canonical(again) != canonical(p) {
		return Default(), false
	}
	return s, true
}

// canonical writes a chain out to compare it with another. A clean step
// that names its two plain jobs does what one that names none does, and is
// written as that one: the panels write it so, other editors the long way.
func canonical(p *core.Protocol) string {
	same := *p
	same.Actions = append([]core.Step(nil), p.Actions...)
	for i, step := range same.Actions {
		if clean, ok := step.Action.(*core.Clean); ok && *clean == (core.Clean{Trim: true, CollapseSpaces: true}) {
			same.Actions[i].Action = &core.Clean{}
		}
	}
	p = &same
	var b bytes.Buffer
	if err := core.Save(&b, p, core.JSON); err != nil {
		return "error: " + err.Error()
	}
	return b.String()
}
