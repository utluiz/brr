package core

import (
	"encoding"
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
)

// Action is one kind of edit to a name. An action type is a struct whose
// exported fields carry a `ren` tag; decoding, the JSON Schema and the CLI
// flags are all derived from those tags.
//
//	Find string `ren:"find,primary,required,tokens" help:"Text to find"`
//
// Tag options: primary (the value that follows --<type> on the command
// line), required, tokens (the field reads {tokens}) and regex. Further
// tags: enum, default, min, max and help.
type Action interface {
	// Type is the action's name in the protocol, in snake_case.
	Type() string
	// Compile checks the attributes and returns the edit. A Problem's Path
	// is the attribute name; the engine makes it absolute.
	Compile() (Transform, []Problem)
}

// Transform edits the targeted part of one file's name.
type Transform func(text string, ctx *FileCtx) (string, error)

// fullNameAction is implemented by actions that need the whole name, such
// as one that changes the extension. They are always given the full name,
// whatever the step's target says.
type fullNameAction interface{ editsFullName() }

// FieldKind is the type of an action attribute.
type FieldKind int

const (
	KindString FieldKind = iota
	KindInt
	KindBool
	// KindScalar is a type with its own text form, such as Occurrence.
	KindScalar
	// KindPairs is a list of text pairs.
	KindPairs
)

// Field describes one attribute of an action type.
type Field struct {
	Name     string
	Kind     FieldKind
	Primary  bool
	Required bool
	Tokens   bool
	Regex    bool
	// Path says the text is the path of a file, for a program to offer
	// the system's dialog that chooses one.
	Path     bool
	Enum     []string
	Default  string
	Min, Max *int
	Help     string

	index int
}

// ActionInfo describes a registered action type.
type ActionInfo struct {
	Type   string
	Help   string
	Fields []Field

	newAction func() Action
}

var (
	registry      = map[string]*ActionInfo{}
	registryOrder []string
)

type scalarValue interface {
	encoding.TextMarshaler
	encoding.TextUnmarshaler
}

type schemaProvider interface{ schema() omap }

var scalarValueType = reflect.TypeOf((*scalarValue)(nil)).Elem()

// Register adds an action type. It panics on a malformed type, which is a
// programming error caught by any test run.
func Register(help string, newAction func() Action) {
	sample := newAction()
	info := &ActionInfo{Type: sample.Type(), Help: help, newAction: newAction}
	if _, dup := registry[info.Type]; dup {
		panic("core: action type registered twice: " + info.Type)
	}
	rv := reflect.ValueOf(sample)
	if rv.Kind() != reflect.Pointer || rv.Elem().Kind() != reflect.Struct {
		panic("core: action " + info.Type + " must be a pointer to a struct")
	}
	rt := rv.Elem().Type()
	for i := 0; i < rt.NumField(); i++ {
		sf := rt.Field(i)
		tag, ok := sf.Tag.Lookup("ren")
		if !ok {
			continue
		}
		parts := strings.Split(tag, ",")
		f := Field{Name: parts[0], Help: sf.Tag.Get("help"), Default: sf.Tag.Get("default"), index: i}
		for _, opt := range parts[1:] {
			switch opt {
			case "primary":
				f.Primary = true
			case "required":
				f.Required = true
			case "tokens":
				f.Tokens = true
			case "regex":
				f.Regex = true
			case "path":
				f.Path = true
			default:
				panic(fmt.Sprintf("core: %s.%s: unknown tag option %q", info.Type, f.Name, opt))
			}
		}
		switch {
		case reflect.PointerTo(sf.Type).Implements(scalarValueType):
			f.Kind = KindScalar
		case sf.Type.Kind() == reflect.String:
			f.Kind = KindString
		case sf.Type.Kind() == reflect.Int:
			f.Kind = KindInt
		case sf.Type.Kind() == reflect.Bool:
			f.Kind = KindBool
		case sf.Type == reflect.TypeOf([]Pair(nil)):
			f.Kind = KindPairs
		default:
			panic(fmt.Sprintf("core: %s.%s: unsupported type %s", info.Type, f.Name, sf.Type))
		}
		if enum := sf.Tag.Get("enum"); enum != "" {
			f.Enum = strings.Split(enum, ",")
		}
		f.Min = intTag(sf.Tag, "min")
		f.Max = intTag(sf.Tag, "max")
		info.Fields = append(info.Fields, f)
	}
	registry[info.Type] = info
	registryOrder = append(registryOrder, info.Type)
}

func intTag(tag reflect.StructTag, name string) *int {
	s, ok := tag.Lookup(name)
	if !ok {
		return nil
	}
	wide, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		panic("core: bad " + name + " tag: " + s)
	}
	// Where an int is too small for the bound, it cannot pass it either.
	n := int(min(max(wide, math.MinInt), math.MaxInt))
	return &n
}

// Actions lists the registered action types in registration order.
func Actions() []*ActionInfo {
	out := make([]*ActionInfo, len(registryOrder))
	for i, name := range registryOrder {
		out[i] = registry[name]
	}
	return out
}

// Lookup finds an action type by name.
func Lookup(typ string) (*ActionInfo, bool) {
	info, ok := registry[typ]
	return info, ok
}

// New returns an action of this type with its defaults set.
func (info *ActionInfo) New() Action {
	a := info.newAction()
	for i := range info.Fields {
		if f := &info.Fields[i]; f.Default != "" {
			if err := f.Set(a, f.Default); err != nil {
				panic(fmt.Sprintf("core: %s.%s: bad default: %v", info.Type, f.Name, err))
			}
		}
	}
	return a
}

// Field finds an attribute by name.
func (info *ActionInfo) Field(name string) *Field {
	for i := range info.Fields {
		if info.Fields[i].Name == name {
			return &info.Fields[i]
		}
	}
	return nil
}

// PrimaryField is the attribute whose value follows --<type> on the
// command line, or nil.
func (info *ActionInfo) PrimaryField() *Field {
	for i := range info.Fields {
		if info.Fields[i].Primary {
			return &info.Fields[i]
		}
	}
	return nil
}

func (f *Field) value(a Action) reflect.Value {
	return reflect.ValueOf(a).Elem().Field(f.index)
}

// Get returns the attribute's value in its text form.
func (f *Field) Get(a Action) string {
	v := f.value(a)
	switch f.Kind {
	case KindString:
		return v.String()
	case KindInt:
		return strconv.FormatInt(v.Int(), 10)
	case KindBool:
		return strconv.FormatBool(v.Bool())
	case KindScalar:
		text, err := v.Addr().Interface().(scalarValue).MarshalText()
		if err != nil {
			panic(err)
		}
		return string(text)
	}
	return ""
}

// HelpMessage is Help as a Message, under the id a catalogue has it by.
func (info *ActionInfo) HelpMessage() Message {
	return Message{ID: "action." + info.Type + ".help", Text: info.Help,
		About: "What the rule " + info.Type + " does, in one sentence, where rules are listed and beside a step of that type."}
}

// Set parses a text form into the attribute.
func (f *Field) Set(a Action, text string) error {
	v := f.value(a)
	switch f.Kind {
	case KindString:
		v.SetString(text)
	case KindInt:
		n, err := strconv.Atoi(strings.TrimSpace(text))
		if err != nil {
			return because(Message{"reason.value.whole_number", "must be a whole number", "What a value must be, after the name of its field, as in: width must be a whole number."})
		}
		v.SetInt(int64(n))
	case KindBool:
		switch text {
		case "true":
			v.SetBool(true)
		case "false":
			v.SetBool(false)
		default:
			return because(Message{"reason.value.true_false", "must be true or false", "What a value must be, after the name of its field; true and false are the words a config file writes, kept in English."})
		}
	case KindScalar:
		return v.Addr().Interface().(scalarValue).UnmarshalText([]byte(text))
	case KindPairs:
		return because(Message{"reason.value.pairs", "must be a list of pairs", "What a value must be, after the name of its field: a list in which each entry is two texts."})
	}
	return nil
}

// Pairs returns the value of a KindPairs attribute.
func (f *Field) Pairs(a Action) []Pair {
	if f.Kind != KindPairs {
		return nil
	}
	return f.value(a).Interface().([]Pair)
}

// SetPairs sets a KindPairs attribute.
func (f *Field) SetPairs(a Action, pairs []Pair) {
	f.value(a).Set(reflect.ValueOf(pairs))
}

// IsDefault reports whether the attribute still has its default value, in
// which case it is left out of canonical output.
func (f *Field) IsDefault(a Action) bool {
	if f.Kind == KindPairs {
		return len(f.Pairs(a)) == 0
	}
	if f.Default != "" {
		return f.Get(a) == f.Default
	}
	return f.value(a).IsZero()
}

// isSet reports whether an attribute of an action was given a value other
// than its default.
func isSet(a Action, field string) bool {
	info, ok := Lookup(a.Type())
	if !ok {
		return false
	}
	f := info.Field(field)
	return f != nil && !f.IsDefault(a)
}

// Pair is one entry of a list attribute: a text and what replaces it.
type Pair struct{ From, To string }

// Unknown stands for an action type this build does not know. It survives
// load and save unchanged but refuses to run.
type Unknown struct {
	TypeName string
	raw      []rawField
}

type rawField struct {
	name  string
	value *node
}

func (u *Unknown) Type() string { return u.TypeName }

func (u *Unknown) Compile() (Transform, []Problem) {
	return nil, []Problem{problem("action.unknown", "type",
		Message{"problem.action.unknown", "Unknown action type {type}", "Rules that hold an action of a kind the app does not know; {type} is the kind as written, in quotes, such as a misspelt replce."},
		"type", strconv.Quote(u.TypeName)).with("type", u.TypeName)}
}
