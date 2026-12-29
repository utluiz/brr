package panels

import (
	"strconv"
	"strings"

	"brr/core"
)

// A slot is one kind of step a panel can write, at its place in the order
// the panels run. emit writes the step when the panel asks for it; absorb
// reads such a step back and reports whether it was one.
type slot struct {
	panel  string
	repeat bool // the slot may hold several steps in a row
	emit   func(s *State, b *builder)
	absorb func(s *State, v *view) bool
}

// toggle returns the panel's on/off switch.
func (sl slot) toggle(s *State) *bool {
	switch sl.panel {
	case "regex":
		return &s.Regex.On
	case "name":
		return &s.Name.On
	case "replace":
		return &s.Replace.On
	case "case":
		return &s.Case.On
	case "remove":
		return &s.Remove.On
	case "move":
		return &s.Move.On
	case "add":
		return &s.Add.On
	case "date":
		return &s.Date.On
	case "folder":
		return &s.Folder.On
	case "numbering":
		return &s.Numbering.On
	}
	return &s.Extension.On
}

func (sl slot) on(s *State) bool        { return *sl.toggle(s) }
func (sl slot) setOn(s *State, on bool) { *sl.toggle(s) = on }

// only reports whether the step sets no attribute besides the ones named.
func (v *view) only(names ...string) bool {
	for name := range v.attrs {
		known := false
		for _, n := range names {
			known = known || n == name
		}
		if !known {
			return false
		}
	}
	return true
}

// position reads an "at" that the panels show as prefix, suffix or a number.
func position(at string) (mode string, n int) {
	switch at {
	case "", "start":
		return "prefix", 0
	case "end":
		return "suffix", 0
	}
	n, _ = strconv.Atoi(at)
	return "insert", n
}

// slots lists every step the panels can write, in the order they run:
// the order of the panels' numbers.
var slots = []slot{
	// 1 RegEx
	{panel: "regex",
		emit: func(s *State, b *builder) {
			r := s.Regex
			if r.Match == "" {
				return
			}
			var step *core.Step
			if r.Simple {
				step = b.step("replace", text("find", r.Match, "match"), text("with", r.Replace, "replace"), flag("wildcards", true, "simple"))
			} else {
				step = b.step("regex", text("pattern", r.Match, "match"), text("with", r.Replace, "replace"))
			}
			if r.IncludeExt {
				step.Target = core.TargetFull
			}
		},
		absorb: func(s *State, v *view) bool {
			switch {
			case v.typ == "regex":
				s.Regex.Match, s.Regex.Simple = v.get("pattern"), false
			case v.typ == "replace" && v.on("wildcards"):
				s.Regex.Match, s.Regex.Simple = v.get("find"), true
			default:
				return false
			}
			s.Regex.Replace, s.Regex.IncludeExt = v.get("with"), v.step.Target == core.TargetFull
			return true
		}},

	// 2 Name
	{panel: "name",
		emit: func(s *State, b *builder) {
			switch s.Name.Mode {
			case "remove":
				b.step("template", text("text", "", "mode"))
			case "fixed":
				b.step("template", text("text", s.Name.Text, "text"))
			}
		},
		absorb: func(s *State, v *view) bool {
			if v.typ != "template" {
				return false
			}
			s.Name.Mode, s.Name.Text = "fixed", v.get("text")
			if s.Name.Text == "" {
				s.Name.Mode = "remove"
			}
			return true
		}},

	// 3 Replace
	{panel: "replace",
		emit: func(s *State, b *builder) {
			r := s.Replace
			if r.Find == "" {
				return
			}
			attrs := []attr{text("find", r.Find, "find"), text("with", r.With, "with"), flag("ignore_case", !r.MatchCase, "match_case")}
			if r.First {
				attrs = append(attrs, text("occurrence", "first", "first"))
			}
			b.step("replace", attrs...)
		},
		absorb: func(s *State, v *view) bool {
			if v.typ != "replace" || v.on("wildcards") {
				return false
			}
			s.Replace.Find, s.Replace.With = v.get("find"), v.get("with")
			s.Replace.MatchCase, s.Replace.First = !v.on("ignore_case"), v.get("occurrence") == "first"
			return true
		}},

	// 4 Case
	{panel: "case",
		emit: func(s *State, b *builder) {
			if s.Case.Mode != "same" && s.Case.Mode != "" {
				b.step("case", text("to", s.Case.Mode, "mode"), text("exceptions", s.Case.Except, "except"))
			}
		},
		absorb: func(s *State, v *view) bool {
			if v.typ != "case" {
				return false
			}
			s.Case.Mode, s.Case.Except = v.get("to"), v.get("exceptions")
			return true
		}},

	// 5 Remove
	{panel: "remove",
		emit: func(s *State, b *builder) {
			if s.Remove.First > 0 {
				b.step("remove_chars", number("count", s.Remove.First, "first"))
			}
		},
		absorb: func(s *State, v *view) bool {
			if v.typ != "remove_chars" || !v.only("count") {
				return false
			}
			s.Remove.First = v.int("count")
			return true
		}},
	{panel: "remove",
		emit: func(s *State, b *builder) {
			if s.Remove.Last > 0 {
				b.step("remove_chars", number("count", s.Remove.Last, "last"), text("from", "end", "last"))
			}
		},
		absorb: func(s *State, v *view) bool {
			if v.typ != "remove_chars" || v.get("from") != "end" || !v.only("count", "from") {
				return false
			}
			s.Remove.Last = v.int("count")
			return true
		}},
	{panel: "remove",
		emit: func(s *State, b *builder) {
			if r := s.Remove; r.From >= 1 && r.To >= r.From {
				b.step("remove_chars", number("count", r.To-r.From+1, "to"), number("at", r.From-1, "from"))
			}
		},
		absorb: func(s *State, v *view) bool {
			if v.typ != "remove_chars" || !v.only("count", "at") {
				return false
			}
			s.Remove.From, s.Remove.To = v.int("at")+1, v.int("at")+v.int("count")
			return true
		}},
	{panel: "remove",
		emit: func(s *State, b *builder) {
			r := s.Remove
			var classes []string
			control := "chars"
			for _, c := range []struct {
				on   bool
				name string
			}{{r.Digits, "digits"}, {r.Letters, "letters"}, {r.Symbols, "symbols"}} {
				if c.on {
					classes = append(classes, c.name)
					control = c.name
				}
			}
			if r.Chars != "" {
				classes = append(classes, "custom")
			}
			if len(classes) > 0 {
				b.step("strip", text("class", strings.Join(classes, ","), control), text("chars", r.Chars, "chars"))
			}
		},
		absorb: func(s *State, v *view) bool {
			if v.typ != "strip" {
				return false
			}
			for _, class := range strings.Split(v.get("class"), ",") {
				switch class {
				case "digits":
					s.Remove.Digits = true
				case "letters":
					s.Remove.Letters = true
				case "symbols":
					s.Remove.Symbols = true
				}
			}
			s.Remove.Chars = v.get("chars")
			return true
		}},
	{panel: "remove", repeat: true,
		emit: func(s *State, b *builder) {
			for _, word := range strings.Fields(s.Remove.Words) {
				b.step("remove", text("text", word, "words"))
			}
		},
		absorb: func(s *State, v *view) bool {
			if v.typ != "remove" {
				return false
			}
			s.Remove.Words = strings.TrimSpace(s.Remove.Words + " " + v.get("text"))
			return true
		}},
	{panel: "remove",
		emit: func(s *State, b *builder) {
			if r := s.Remove; r.Crop != "" {
				side := "before"
				if r.CropMode == "after" {
					side = "after"
				}
				b.step("crop", text(side, r.Crop, "crop"), flag("keep_marker", true, "crop"))
			}
		},
		absorb: func(s *State, v *view) bool {
			if v.typ != "crop" {
				return false
			}
			s.Remove.CropMode, s.Remove.Crop = "before", v.get("before")
			if v.get("after") != "" {
				s.Remove.CropMode, s.Remove.Crop = "after", v.get("after")
			}
			return true
		}},
	{panel: "remove",
		emit: func(s *State, b *builder) {
			if s.Remove.Accents {
				b.step("transliterate")
			}
		},
		absorb: func(s *State, v *view) bool {
			s.Remove.Accents = v.typ == "transliterate"
			return s.Remove.Accents
		}},
	{panel: "remove",
		emit: func(s *State, b *builder) {
			switch r := s.Remove; {
			case r.Trim && r.DoubleSpaces:
				b.step("clean") // with nothing set it does both
			case r.Trim:
				b.step("clean", flag("trim", true, "trim"))
			case r.DoubleSpaces:
				b.step("clean", flag("collapse_spaces", true, "double_spaces"))
			}
		},
		absorb: func(s *State, v *view) bool {
			if v.typ != "clean" || !v.only("trim", "collapse_spaces") {
				return false
			}
			both := len(v.attrs) == 0
			s.Remove.Trim, s.Remove.DoubleSpaces = both || v.on("trim"), both || v.on("collapse_spaces")
			return true
		}},
	{panel: "remove",
		emit: func(s *State, b *builder) {
			if dots := s.Remove.LeadDots; dots == "." || dots == ".." {
				b.step("remove_prefix", text("text", dots, "lead_dots"))
			}
		},
		absorb: func(s *State, v *view) bool {
			if v.typ != "remove_prefix" {
				return false
			}
			s.Remove.LeadDots = v.get("text")
			return true
		}},

	// 6 Move parts
	{panel: "move",
		emit: func(s *State, b *builder) {
			m := s.Move
			if m.Mode != "first" && m.Mode != "last" || m.Count < 1 {
				return
			}
			attrs := []attr{number("count", m.Count, "count")}
			if m.Mode == "last" {
				attrs = append(attrs, number("at", -m.Count, "mode"))
			}
			switch m.To {
			case "end":
				attrs = append(attrs, text("to", "end", "to"))
			case "position":
				attrs = append(attrs, number("to", m.Position, "position"))
			}
			b.step("move_part", attrs...)
		},
		absorb: func(s *State, v *view) bool {
			if v.typ != "move_part" {
				return false
			}
			s.Move.Mode, s.Move.Count = "first", v.int("count")
			if v.get("at") != "" {
				s.Move.Mode = "last"
			}
			switch mode, n := position(v.get("to")); mode {
			case "prefix":
				s.Move.To = "start"
			case "suffix":
				s.Move.To = "end"
			default:
				s.Move.To, s.Move.Position = "position", n
			}
			return true
		}},

	// 7 Add
	{panel: "add",
		emit: func(s *State, b *builder) {
			if s.Add.Prefix != "" {
				b.step("add_prefix", text("text", s.Add.Prefix, "prefix"))
			}
		},
		absorb: func(s *State, v *view) bool {
			if v.typ != "add_prefix" {
				return false
			}
			s.Add.Prefix = v.get("text")
			return true
		}},
	{panel: "add",
		emit: func(s *State, b *builder) {
			if s.Add.Insert != "" {
				b.step("insert", text("text", s.Add.Insert, "insert"), number("at", s.Add.At, "at"))
			}
		},
		absorb: func(s *State, v *view) bool {
			if v.typ != "insert" {
				return false
			}
			s.Add.Insert, s.Add.At = v.get("text"), v.int("at")
			return true
		}},
	{panel: "add",
		emit: func(s *State, b *builder) {
			if s.Add.Suffix != "" {
				b.step("add_suffix", text("text", s.Add.Suffix, "suffix"))
			}
		},
		absorb: func(s *State, v *view) bool {
			if v.typ != "add_suffix" {
				return false
			}
			s.Add.Suffix = v.get("text")
			return true
		}},
	{panel: "add",
		emit: func(s *State, b *builder) {
			if s.Add.WordSpace {
				b.step("clean", flag("split_camel_case", true, "word_space"))
			}
		},
		absorb: func(s *State, v *view) bool {
			s.Add.WordSpace = v.typ == "clean" && v.on("split_camel_case")
			return s.Add.WordSpace
		}},

	// 8 Auto date
	{panel: "date",
		emit: func(s *State, b *builder) {
			d := s.Date
			if d.Mode != "prefix" && d.Mode != "suffix" {
				return
			}
			b.step("add_date", text("format", d.Format, "format"), text("source", d.Type, "type"), text("at", place(d.Mode), "mode"),
				text("separator", d.Separator, "separator"), text("offset", d.Offset, "offset"))
		},
		absorb: func(s *State, v *view) bool {
			if v.typ != "add_date" {
				return false
			}
			info, _ := core.Lookup("add_date")
			s.Date.Mode, _ = position(v.get("at"))
			s.Date.Format, s.Date.Type = info.Field("format").Get(v.step.Action), info.Field("source").Get(v.step.Action)
			s.Date.Separator, s.Date.Offset = info.Field("separator").Get(v.step.Action), v.get("offset")
			return true
		}},

	// 9 Append folder name
	{panel: "folder",
		emit: func(s *State, b *builder) {
			f := s.Folder
			if f.Mode != "prefix" && f.Mode != "suffix" {
				return
			}
			b.step("add_folder_name", number("levels", f.Levels, "levels"), text("at", place(f.Mode), "mode"), text("separator", f.Separator, "separator"))
		},
		absorb: func(s *State, v *view) bool {
			if v.typ != "add_folder_name" {
				return false
			}
			info, _ := core.Lookup("add_folder_name")
			s.Folder.Mode, _ = position(v.get("at"))
			s.Folder.Levels, _ = strconv.Atoi(info.Field("levels").Get(v.step.Action))
			s.Folder.Separator = info.Field("separator").Get(v.step.Action)
			return true
		}},

	// 10 Numbering
	{panel: "numbering",
		emit: func(s *State, b *builder) {
			n := s.Numbering
			var at attr
			switch n.Mode {
			case "prefix":
				at = text("at", "start", "mode")
			case "suffix":
				at = text("at", "end", "mode")
			case "insert":
				at = number("at", n.At, "at")
			default:
				return
			}
			attrs := []attr{at, number("start", n.Start, "start"), number("step", n.Step, "step"), text("width", n.Pad, "pad"),
				text("format", n.Type, "type"), flag("uppercase", n.Upper, "upper"), text("separator", n.Separator, "separator")}
			if n.PerFolder {
				attrs = append(attrs, text("reset_per", "folder", "per_folder"))
			}
			b.step("numbering", attrs...)
		},
		absorb: func(s *State, v *view) bool {
			if v.typ != "numbering" {
				return false
			}
			info, _ := core.Lookup("numbering")
			value := func(name string) string { return info.Field(name).Get(v.step.Action) }
			n := &s.Numbering
			n.Mode, n.At = position(value("at"))
			n.Start, _ = strconv.Atoi(value("start"))
			n.Step, _ = strconv.Atoi(value("step"))
			n.Pad, n.Type, n.Separator = value("width"), value("format"), value("separator")
			n.Upper, n.PerFolder = v.on("uppercase"), value("reset_per") == "folder"
			return true
		}},

	// 11 Extension
	{panel: "extension",
		emit: func(s *State, b *builder) {
			mode := map[string]string{"lower": "lower", "upper": "upper", "fixed": "set", "extra": "append", "remove": "remove"}[s.Extension.Mode]
			if mode == "" {
				return
			}
			attrs := []attr{text("mode", mode, "mode")}
			if mode == "set" || mode == "append" {
				attrs = append(attrs, text("text", s.Extension.Text, "text"))
			}
			b.step("extension", attrs...)
		},
		absorb: func(s *State, v *view) bool {
			if v.typ != "extension" {
				return false
			}
			mode := map[string]string{"lower": "lower", "upper": "upper", "set": "fixed", "append": "extra", "remove": "remove"}[v.get("mode")]
			if mode == "" {
				return false
			}
			s.Extension.Mode, s.Extension.Text = mode, v.get("text")
			return true
		}},
}
