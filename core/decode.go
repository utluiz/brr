package core

import (
	"strconv"
	"strings"
)

// node is a parsed value of a config file, with its position. YAML and
// JSON both become nodes, so the two formats share one decoder.
type node struct {
	kind  nodeKind
	text  string // scalar: its text form
	typ   scalarType
	keys  []*node // mapping keys, in file order
	vals  []*node
	items []*node // list items

	line, col int
}

type nodeKind int

const (
	scalarNode nodeKind = iota
	mapNode
	listNode
)

type scalarType int

const (
	typeString scalarType = iota
	typeInt
	typeFloat
	typeBool
	typeNull
)

func scalar(text string, typ scalarType) *node { return &node{kind: scalarNode, text: text, typ: typ} }

func (n *node) set(key string, value *node) {
	n.keys = append(n.keys, scalar(key, typeString))
	n.vals = append(n.vals, value)
}

// decoder turns nodes into a Protocol, recording where each element came
// from and every problem it meets.
type decoder struct {
	file     string
	origins  Origins
	problems []Problem
}

func (d *decoder) record(path string, n *node) {
	if n.line > 0 {
		d.origins[path] = Origin{File: d.file, Line: n.line, Column: n.col}
	}
}

func (d *decoder) fail(code, path string, at *node, says Message, args ...any) *Problem {
	d.record(path, at)
	d.problems = append(d.problems, problem(code, path, says, args...))
	return &d.problems[len(d.problems)-1]
}

// text returns a scalar's text. A null is an empty text.
func (d *decoder) text(path string, n *node) (string, bool) {
	if n.kind != scalarNode {
		d.fail("field.type", path, n,
			Message{"problem.field.type.single", "{setting} must be a single value", "Rules read from YAML or JSON: a setting of one value holds a list or a mapping; {setting} is the setting's name, such as find."},
			"setting", lastPart(path))
		return "", false
	}
	if n.typ == typeNull {
		return "", true
	}
	return n.text, true
}

func lastPart(path string) string {
	return path[strings.LastIndexByte(path, '/')+1:]
}

func decodeProtocol(root *node, file string) (*Protocol, Origins, []Problem) {
	d := &decoder{file: file, origins: Origins{}}
	p := &Protocol{Version: Version}
	if root.kind != mapNode {
		d.fail("config.shape", "", root,
			Message{"problem.config.shape", "A chain must be a mapping with an actions list", "Rules read from YAML or JSON: the text is not a mapping (names with values); chain: the whole list of rules; actions stays as written."})
		return p, d.origins, d.problems
	}
	seen := map[string]bool{}
	for i, key := range root.keys {
		value := root.vals[i]
		path := pointer(key.text)
		if seen[key.text] {
			d.fail("field.duplicate", path, key,
				Message{"problem.field.duplicate", "{setting} is set twice", "Rules read from YAML or JSON: the same setting is written twice in one place; {setting} is the setting's name, such as order_by."},
				"setting", key.text)
			continue
		}
		seen[key.text] = true
		d.record(path, value)
		switch key.text {
		case "$schema":
			// Where the schema is, for an editor. The chain does not hold it.
			d.text(path, value)
		case "version":
			text, ok := d.text(path, value)
			if !ok {
				continue
			}
			if reason := quoted(KindInt, value); reason != nil {
				d.fail("field.type", path, value,
					Message{"problem.field.type.version_quoted", "version {reason}", "Rules read from YAML or JSON: the version setting is a number written in quotes; {reason} is what it must be instead."},
					"reason", reason)
				continue
			}
			n, err := strconv.Atoi(decimal(text))
			if err != nil || value.typ != typeInt {
				d.fail("field.type", path, value,
					Message{"problem.field.type.version", "version must be a whole number", "Rules read from YAML or JSON: the version setting is not a whole number; version stays as written."})
				continue
			}
			if n == 0 {
				// In the model 0 means "not set", which a file cannot say.
				d.fail("config.version", path, value,
					Message{"problem.config.version", "This chain is version {version}; this program reads version {reads}", "Rules read from a file made for another version of the format; {version} is the file's version, {reads} the one the app reads."},
					"version", n, "reads", Version).
					Params = map[string]any{"version": n}
				continue
			}
			p.Version = n
		case "select":
			p.Select = d.selectRules(path, value)
		case "order_by":
			p.OrderBy, _ = d.choice(path, value, orderKeys)
		case "group_by_stem":
			if text, ok := d.text(path, value); ok {
				p.GroupByStem = d.boolean(path, value, text)
			}
		case "actions":
			if value.kind != listNode {
				if value.kind == scalarNode && value.typ == typeNull {
					continue
				}
				d.fail("field.type", path, value,
					Message{"problem.field.type.actions", "actions must be a list", "Rules read from YAML or JSON: the actions setting, the list of rules, holds something that is no list; actions stays as written."})
				continue
			}
			for j, item := range value.items {
				p.Actions = append(p.Actions, d.step(pointer("actions", j), item))
			}
		default:
			d.fail("field.unknown", path, key,
				Message{"problem.field.unknown.setting", "Unknown setting {setting}", "Rules read from YAML or JSON: a setting at the top is not one the app has; {setting} is its name, in quotes."},
				"setting", strconv.Quote(key.text)).Params = map[string]any{"field": key.text}
		}
	}
	return p, d.origins, d.problems
}

func (d *decoder) selectRules(path string, n *node) *Select {
	if n.kind != mapNode {
		d.fail("field.type", path, n,
			Message{"problem.field.type.select", "select must be a mapping", "Rules read from YAML or JSON: the select part, which says what files to take, is not a mapping (names with values)."})
		return nil
	}
	s := &Select{}
	seen := map[string]bool{}
	for i, key := range n.keys {
		value := n.vals[i]
		fieldPath := path + pointer(key.text)
		if seen[key.text] {
			d.fail("field.duplicate", fieldPath, key,
				Message{"problem.field.duplicate", "{setting} is set twice", "Rules read from YAML or JSON: the same setting is written twice in one place; {setting} is the setting's name, such as order_by."},
				"setting", key.text)
			continue
		}
		seen[key.text] = true
		d.record(fieldPath, value)
		text, ok := d.text(fieldPath, value)
		if !ok {
			continue
		}
		switch key.text {
		case "include":
			s.Include = text
		case "exclude":
			s.Exclude = text
		case "kind":
			s.Kind, _ = d.choice(fieldPath, value, selectKinds)
		case "hidden":
			s.Hidden = d.boolean(fieldPath, value, text)
		case "recursive":
			s.Recursive = d.boolean(fieldPath, value, text)
		default:
			d.fail("field.unknown", fieldPath, key,
				Message{"problem.field.unknown.select", "select has no setting {setting}", "Rules read from YAML or JSON: the select part, which says what files to take, holds an unknown setting; {setting} is its name, in quotes."},
				"setting", strconv.Quote(key.text)).Params = map[string]any{"field": key.text}
		}
	}
	return s
}

// boolean reads true or false. In quotes they are texts, which the schema
// refuses, and so does the decoder.
func (d *decoder) boolean(path string, n *node, text string) bool {
	if n.typ == typeBool {
		switch strings.ToLower(text) { // YAML also writes True and TRUE
		case "true":
			return true
		case "false":
			return false
		}
	}
	if reason := quoted(KindBool, n); reason != nil {
		d.fail("field.type", path, n,
			Message{"problem.field.type.quoted", "{setting} {reason}", "Rules read from YAML or JSON: a number or an on/off value is written in quotes; {setting} is the setting's name, {reason} what it must be instead."},
			"setting", lastPart(path), "reason", reason)
		return false
	}
	d.fail("field.type", path, n,
		Message{"problem.field.type.bool", "{setting} must be true or false", "Rules read from YAML or JSON: an on/off setting holds something else; {setting} is its name, such as hidden; true and false stay as written."},
		"setting", lastPart(path))
	return false
}

// choice reads a setting that takes one of a few words. Left empty it is
// not set. An empty text in quotes is none of the words: the engine would
// take it for "not set" too, which the schema cannot say.
func (d *decoder) choice(path string, n *node, allowed []string) (string, bool) {
	text, ok := d.text(path, n)
	if ok && text == "" && n.typ != typeNull {
		d.record(path, n)
		d.problems = append(d.problems, enumProblem(path, lastPart(path), text, allowed))
		return "", false
	}
	return text, ok
}

// quoted says what is wrong with a number or a boolean written in quotes,
// or "" when nothing is. The schema asks for the value itself. Only the
// command line, where everything is a text, reads "3" as a number.
func quoted(kind FieldKind, n *node) *Phrase {
	if n.kind != scalarNode || n.typ != typeString {
		return nil
	}
	_, err := strconv.Atoi(strings.TrimSpace(n.text))
	switch {
	case kind == KindBool && (n.text == "true" || n.text == "false"):
		return because(Message{"reason.value.unquoted_bool", "must be true or false without quotes", "What a value written in quotes must be, after the name of its setting; true and false are the words a config file writes, kept in English."})
	case (kind == KindInt || kind == KindScalar) && err == nil:
		return because(Message{"reason.value.unquoted_number", "must be a number without quotes", "What a value written in quotes must be, after the name of its setting."})
	}
	return nil
}

// decimal writes a whole number in plain digits. YAML has other spellings
// for one, such as 0x10, 0o17 and 1_000.
func decimal(text string) string {
	if _, err := strconv.Atoi(text); err == nil {
		return text
	}
	if n, err := strconv.ParseInt(text, 0, 64); err == nil {
		return strconv.FormatInt(n, 10)
	}
	return text
}

// step decodes one action. An unknown type is kept as it is.
func (d *decoder) step(path string, n *node) Step {
	step := Step{Enabled: true, Target: TargetName}
	d.record(path, n)
	if n.kind != mapNode {
		d.fail("action.shape", path, n,
			Message{"problem.action.shape", "An action must be a mapping with a type", "Rules read from YAML or JSON: an item of the list of actions is not a mapping (names with values); type stays as written."})
		return step
	}
	var typ string
	for i, key := range n.keys {
		if key.text == "type" {
			typ, _ = d.text(path+"/type", n.vals[i])
			d.record(path+"/type", n.vals[i])
		}
	}
	if typ == "" {
		d.fail("action.type_missing", path, n,
			Message{"problem.action.type_missing", "The action has no type", "Rules read from YAML or JSON: an action does not say which rule it is; type is the setting's name."})
		return step
	}
	info, known := Lookup(typ)
	var unknown *Unknown
	if known {
		step.Action = info.New()
	} else {
		unknown = &Unknown{TypeName: typ}
		step.Action = unknown
	}
	seen := map[string]bool{}
	for i, key := range n.keys {
		value := n.vals[i]
		name := key.text
		fieldPath := path + pointer(name)
		if seen[name] {
			d.fail("field.duplicate", fieldPath, key,
				Message{"problem.field.duplicate", "{setting} is set twice", "Rules read from YAML or JSON: the same setting is written twice in one place; {setting} is the setting's name, such as order_by."},
				"setting", name)
			continue
		}
		seen[name] = true
		d.record(fieldPath, value)
		switch name {
		case "type":
		case "enabled":
			if text, ok := d.text(fieldPath, value); ok {
				step.Enabled = d.boolean(fieldPath, value, text)
			}
		case "target":
			if text, ok := d.choice(fieldPath, value, targets); ok {
				step.Target = Target(text)
			}
		case "only_if":
			step.OnlyIf, _ = d.text(fieldPath, value)
		case "within":
			step.Within, _ = d.text(fieldPath, value)
		default:
			if unknown != nil {
				unknown.raw = append(unknown.raw, rawField{name, value})
				continue
			}
			f := info.Field(name)
			if f == nil {
				d.fail("field.unknown", fieldPath, key,
					Message{"problem.field.unknown.attribute", "{type} has no attribute {attribute}", "Rules read from YAML or JSON: an action has a setting its type lacks; {type} is the type, such as replace, {attribute} the setting's name, in quotes."},
					"type", typ, "attribute", strconv.Quote(name)).Params = map[string]any{"field": name, "type": typ}
				continue
			}
			d.field(fieldPath, f, step.Action, value)
		}
	}
	return step
}

func (d *decoder) field(path string, f *Field, a Action, value *node) {
	if f.Kind == KindPairs {
		if pairs, ok := d.pairs(path, value); ok {
			f.SetPairs(a, pairs)
		}
		return
	}
	text, ok := d.text(path, value)
	if !ok {
		return
	}
	if value.typ == typeNull && f.Kind != KindString {
		return // an empty value keeps the default
	}
	if value.typ == typeBool && f.Kind == KindBool {
		text = strings.ToLower(text) // YAML also writes True and TRUE
	}
	if value.typ == typeInt && f.Kind != KindString {
		text = decimal(text)
	}
	if reason := quoted(f.Kind, value); reason != nil {
		d.fail("field.type", path, value,
			Message{"problem.field.type.quoted", "{setting} {reason}", "Rules read from YAML or JSON: a number or an on/off value is written in quotes; {setting} is the setting's name, {reason} what it must be instead."},
			"setting", f.Name, "reason", reason).Params = map[string]any{"value": text}
		return
	}
	if err := f.Set(a, text); err != nil {
		d.fail("field.type", path, value,
			Message{"problem.field.type.reason", "{field} {error}", "A value cannot be read as what its field takes; {field} is the field's name or its option, such as --width, {error} what it must be."},
			"field", f.Name, "error", err).Params = map[string]any{"value": text}
	}
}

// pairs reads a list of two-item lists, or a mapping of from: to.
func (d *decoder) pairs(path string, n *node) ([]Pair, bool) {
	var pairs []Pair
	switch n.kind {
	case mapNode:
		for i, key := range n.keys {
			to, ok := d.text(path+pointer(i), n.vals[i])
			if !ok {
				return nil, false
			}
			pairs = append(pairs, Pair{key.text, to})
		}
	case listNode:
		for i, item := range n.items {
			itemPath := path + pointer(i)
			d.record(itemPath, item)
			if item.kind != listNode || len(item.items) != 2 {
				d.fail("field.type", itemPath, item,
					Message{"problem.field.type.pair", "Each pair must be a list of two texts", "Rules read from YAML or JSON: an item of a list of pairs is not a list of exactly two texts."})
				return nil, false
			}
			from, ok1 := d.text(itemPath, item.items[0])
			to, ok2 := d.text(itemPath, item.items[1])
			if !ok1 || !ok2 {
				return nil, false
			}
			pairs = append(pairs, Pair{from, to})
		}
	default:
		if n.typ == typeNull {
			return nil, true
		}
		d.fail("field.type", path, n,
			Message{"problem.field.type.pairs", "{setting} must be a list of pairs", "Rules read from YAML or JSON: a setting that takes pairs of texts holds a single value; {setting} is the setting's name, pairs."},
			"setting", lastPart(path))
		return nil, false
	}
	return pairs, true
}

// encodeProtocol builds the canonical nodes for a protocol: a fixed key
// order, and only the values that differ from their defaults.
func encodeProtocol(p *Protocol) *node {
	root := &node{kind: mapNode}
	root.set("version", scalar(strconv.Itoa(Version), typeInt))
	if !p.Select.isZero() {
		s := &node{kind: mapNode}
		if p.Select.Include != "" {
			s.set("include", scalar(p.Select.Include, typeString))
		}
		if p.Select.Exclude != "" {
			s.set("exclude", scalar(p.Select.Exclude, typeString))
		}
		if p.Select.Kind != "" && p.Select.Kind != KindBoth {
			s.set("kind", scalar(p.Select.Kind, typeString))
		}
		if p.Select.Hidden {
			s.set("hidden", scalar("true", typeBool))
		}
		if p.Select.Recursive {
			s.set("recursive", scalar("true", typeBool))
		}
		root.set("select", s)
	}
	if p.OrderBy != "" {
		root.set("order_by", scalar(p.OrderBy, typeString))
	}
	if p.GroupByStem {
		root.set("group_by_stem", scalar("true", typeBool))
	}
	actions := &node{kind: listNode}
	for _, step := range p.Actions {
		if step.Action == nil {
			continue
		}
		n := &node{kind: mapNode}
		n.set("type", scalar(step.Action.Type(), typeString))
		if u, ok := step.Action.(*Unknown); ok {
			for _, raw := range u.raw {
				n.set(raw.name, raw.value)
			}
		} else if info, ok := Lookup(step.Action.Type()); ok {
			for i := range info.Fields {
				f := &info.Fields[i]
				if f.IsDefault(step.Action) {
					continue
				}
				n.set(f.Name, fieldNode(f, step.Action))
			}
		}
		if step.Target != "" && step.Target != TargetName {
			n.set("target", scalar(string(step.Target), typeString))
		}
		if step.OnlyIf != "" {
			n.set("only_if", scalar(step.OnlyIf, typeString))
		}
		if step.Within != "" {
			n.set("within", scalar(step.Within, typeString))
		}
		if !step.Enabled {
			n.set("enabled", scalar("false", typeBool))
		}
		actions.items = append(actions.items, n)
	}
	root.set("actions", actions)
	return root
}

func fieldNode(f *Field, a Action) *node {
	if f.Kind == KindPairs {
		list := &node{kind: listNode}
		for _, pair := range f.Pairs(a) {
			list.items = append(list.items, &node{kind: listNode, items: []*node{
				scalar(pair.From, typeString), scalar(pair.To, typeString)}})
		}
		return list
	}
	return fieldNodeFromText(f, f.Get(a))
}

// fieldNodeFromText gives a field's text form the scalar type it is
// written with.
func fieldNodeFromText(f *Field, text string) *node {
	switch f.Kind {
	case KindInt:
		return scalar(text, typeInt)
	case KindBool:
		return scalar(text, typeBool)
	case KindScalar:
		if _, err := strconv.Atoi(text); err == nil {
			return scalar(text, typeInt)
		}
	}
	return scalar(text, typeString)
}
