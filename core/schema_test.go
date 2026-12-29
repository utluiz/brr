package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"strings"
	"testing"
)

// The schema, the decoder and the engine each say what a chain may hold.
// The engine decides, and these tests fail when the other two stop
// following it: every attribute of every action is tried with every kind
// of value, and the schema must give the verdict the engine gives.

// chainCases are whole chains with the verdict all three must give.
var chainCases = []struct {
	json string
	ok   bool
}{
	{`{}`, true},
	{`{"actions": []}`, true},
	{`{"actions": null}`, true},
	{`[]`, false},
	{`"x"`, false},
	{`null`, false},
	{`{"colour": "red"}`, false},

	{`{"version": 1}`, true},
	{`{"version": 0}`, false},
	{`{"version": 2}`, false},
	{`{"version": "1"}`, false},
	{`{"version": null}`, false},
	{`{"version": 1.5}`, false},
	{`{"version": true}`, false},

	{`{"$schema": "https://example.com/brr.schema.json"}`, true},
	{`{"$schema": ["x"]}`, false},

	{`{"select": {}}`, true},
	{`{"select": null}`, false},
	{`{"select": []}`, false},
	{`{"select": {"include": "*.jpg", "exclude": 5, "kind": "files", "hidden": true, "recursive": false}}`, true},
	{`{"select": {"include": null, "exclude": null, "kind": null}}`, true},
	{`{"select": {"include": []}}`, false},
	{`{"select": {"kind": ""}}`, false},
	{`{"select": {"kind": "nope"}}`, false},
	{`{"select": {"hidden": "true"}}`, false},
	{`{"select": {"hidden": null}}`, false},
	{`{"select": {"recursive": 1}}`, false},
	{`{"select": {"colour": 1}}`, false},

	{`{"order_by": "-size"}`, true},
	{`{"order_by": null}`, true},
	{`{"order_by": ""}`, false},
	{`{"order_by": "sideways"}`, false},
	{`{"order_by": 1}`, false},
	{`{"group_by_stem": true}`, true},
	{`{"group_by_stem": "true"}`, false},
	{`{"group_by_stem": null}`, false},

	{`{"actions": {}}`, false},
	{`{"actions": "x"}`, false},
	{`{"actions": [1]}`, false},
	{`{"actions": [null]}`, false},
	{`{"actions": [[]]}`, false},
	{`{"actions": [{}]}`, false},
	{`{"actions": [{"type": 5}]}`, false},
	{`{"actions": [{"type": null}]}`, false},
	{`{"actions": [{"type": "frobnicate"}]}`, false},

	// What every action has.
	{step(`"type": "add_prefix", "text": "x", "enabled": true`), true},
	{step(`"type": "add_prefix", "text": "x", "enabled": false`), true},
	{step(`"type": "add_prefix", "text": "x", "enabled": "false"`), false},
	{step(`"type": "add_prefix", "text": "x", "enabled": null`), false},
	{step(`"type": "add_prefix", "text": "x", "enabled": 0`), false},
	{step(`"type": "add_prefix", "text": "x", "target": "full"`), true},
	{step(`"type": "add_prefix", "text": "x", "target": null`), true},
	{step(`"type": "add_prefix", "text": "x", "target": ""`), false},
	{step(`"type": "add_prefix", "text": "x", "target": "nope"`), false},
	{step(`"type": "add_prefix", "text": "x", "target": 1`), false},
	{step(`"type": "add_prefix", "text": "x", "only_if": "a", "within": 5`), true},
	{step(`"type": "add_prefix", "text": "x", "only_if": null, "within": null`), true},
	{step(`"type": "add_prefix", "text": "x", "only_if": []`), false},
	{step(`"type": "add_prefix", "text": "x", "within": {}`), false},
	{step(`"type": "add_prefix", "text": "x", "colour": 1`), false},

	// A text: YAML reads 2026 as a number and True as a boolean.
	{step(`"type": "add_prefix", "text": 2026`), true},
	{step(`"type": "add_prefix", "text": true`), true},
	{step(`"type": "add_prefix", "text": ""`), false},
	{step(`"type": "add_prefix", "text": null`), false},
	{step(`"type": "add_prefix"`), false},
	{step(`"type": "replace", "find": "a", "with": null`), true},

	// A number and a switch are not texts.
	{step(`"type": "remove_chars", "count": 3`), true},
	{step(`"type": "remove_chars", "count": "3"`), false},
	{step(`"type": "remove_chars", "count": 0`), false},
	{step(`"type": "remove_chars", "count": 3.5`), false},
	{step(`"type": "remove_chars", "count": null`), false},
	{step(`"type": "remove_chars", "count": 3, "at": null`), true},
	{step(`"type": "replace", "find": "a", "ignore_case": true`), true},
	{step(`"type": "replace", "find": "a", "ignore_case": "true"`), false},
	{step(`"type": "replace", "find": "a", "ignore_case": null`), true},
	{step(`"type": "replace", "find": "a", "where": "start"`), true},
	{step(`"type": "replace", "find": "a", "where": null`), false},

	// A word or a number.
	{step(`"type": "insert", "text": "x", "at": 2, "occurrence": "last"`), true},
	{step(`"type": "insert", "text": "x", "at": "end", "occurrence": -2`), true},
	{step(`"type": "insert", "text": "x", "at": "2"`), false},
	{step(`"type": "insert", "text": "x", "at": "middle"`), false},
	{step(`"type": "insert", "text": "x", "occurrence": 0`), false},
	{step(`"type": "insert", "text": "x", "at": null, "occurrence": null`), true},
	{step(`"type": "numbering", "width": 30`), true},
	{step(`"type": "numbering", "width": 31`), false},

	// Pairs, as a list or as a mapping.
	{step(`"type": "replace_list", "pairs": [["a", "b"], ["c", 1]]`), true},
	{step(`"type": "replace_list", "pairs": {"a": "b", "c": 1}`), true},
	{step(`"type": "replace_list", "pairs": []`), false},
	{step(`"type": "replace_list", "pairs": {}`), false},
	{step(`"type": "replace_list", "pairs": null`), false},
	{step(`"type": "replace_list", "pairs": [["a"]]`), false},
	{step(`"type": "replace_list", "pairs": [["a", "b", "c"]]`), false},
	{step(`"type": "replace_list", "pairs": "a=b"`), false},
	{step(`"type": "replace_list"`), false},
}

// leftApart are the places where the schema and the engine are known to
// differ. Each is here with both verdicts, so the list stays true: closing
// one fails this test until its line is moved to chainCases.
var leftApart = []struct {
	why            string
	json           string
	schema, engine bool
}{
	{"the engine does not check a step that is switched off", step(`"type": "replace", "enabled": false`), false, true},
	{"an action type this version does not know is kept while it is switched off",
		step(`"type": "frobnicate", "level": 3, "enabled": false`), false, true},
	{"what an action checks in its own Compile is not in the field tags", step(`"type": "crop"`), true, false},
	{"a whole number with a point is a whole number to a schema", step(`"type": "remove_chars", "count": 3.0`), true, false},
	{"a whole number with a point is a whole number to a schema", `{"version": 1.0}`, true, false},
	{"a schema has no largest number", step(`"type": "remove_chars", "count": 99999999999999999999`), true, false},
}

// step is a chain of one action, given as the inside of its mapping.
func step(inside string) string { return `{"actions": [{` + inside + `}]}` }

func TestSchemaAndEngineAgree(t *testing.T) {
	c := newAgreement(t)
	for _, chain := range chainCases {
		schema, engine, problems := c.verdicts([]byte(chain.json), true)
		if schema != chain.ok || engine != chain.ok {
			t.Errorf("%s\n\twant %s; the schema %s, the engine %s %v", chain.json, verb(chain.ok), verb(schema), verb(engine), problems)
		}
	}
	for _, gap := range leftApart {
		schema, engine, problems := c.verdicts([]byte(gap.json), false)
		if schema != gap.schema || engine != gap.engine {
			t.Errorf("%s: %s\n\tthe schema %s, the engine %s %v", gap.why, gap.json, verb(schema), verb(engine), problems)
		}
	}
}

// Every attribute of every action, tried with every kind of value.
func TestSchemaAndEngineAgreeOnEveryAttribute(t *testing.T) {
	c := newAgreement(t)
	for _, info := range Actions() {
		base := map[string]any{"type": info.Type}
		for i := range info.Fields {
			if f := &info.Fields[i]; f.Required {
				base[f.Name] = sampleValue(info, f)
			}
		}
		if schema, engine, problems := c.verdicts(chainOf(base), true); !schema || !engine {
			t.Errorf("%s with only what it requires: the schema %s, the engine %s %v", info.Type, verb(schema), verb(engine), problems)
			continue
		}
		for i := range info.Fields {
			f := &info.Fields[i]
			tried := map[string]any{}
			for name, value := range base {
				tried[name] = value
			}
			delete(tried, f.Name)
			c.same(info.Type+" without "+f.Name, chainOf(tried))
			for _, value := range probeValues(f) {
				tried[f.Name] = value
				c.same(info.Type+"."+f.Name, chainOf(tried))
			}
		}
	}
}

func chainOf(step map[string]any) []byte {
	data, err := json.Marshal(map[string]any{"version": Version, "actions": []any{step}})
	if err != nil {
		panic(err)
	}
	return data
}

// sampleValue is a value the engine takes for a required attribute.
func sampleValue(info *ActionInfo, f *Field) any {
	switch f.Kind {
	case KindInt:
		if f.Min != nil && *f.Min > 1 {
			return *f.Min
		}
		return 1
	case KindBool:
		return true
	case KindPairs:
		return []any{[]any{"a", "b"}}
	case KindScalar:
		return jsonValue(fieldNodeFromText(f, f.Get(info.New())))
	}
	if len(f.Enum) > 0 {
		return f.Enum[0]
	}
	return "x"
}

// probeValues are what an attribute is tried with: every kind of JSON
// value, the words of the engine's own value types, and the edges of the
// attribute's range.
func probeValues(f *Field) []any {
	values := []any{
		nil, "", "x", "3", "-2", " 3", "true", "false", true, false, 0, 1, -1, 3, 30, 31, 255, 256, 1.5,
		"all", "first", "last", "start", "end", "auto", "nope",
		[]any{}, []any{"a", "b"}, []any{[]any{}}, []any{[]any{"a"}}, []any{[]any{"a", "b"}}, []any{[]any{"a", "b", "c"}},
		[]any{[]any{"a", 1}}, []any{[]any{true, nil}}, []any{[]any{"a", []any{}}}, []any{[]any{"a", "b"}, "c"},
		map[string]any{}, map[string]any{"a": "b"}, map[string]any{"a": 1, "b": nil}, map[string]any{"a": []any{}}, map[string]any{"a": map[string]any{}},
	}
	for _, word := range f.Enum {
		values = append(values, word)
	}
	if f.Min != nil {
		values = append(values, *f.Min-1, *f.Min)
	}
	if f.Max != nil {
		values = append(values, *f.Max, *f.Max+1)
	}
	return values
}

// agreement compares what the schema and the engine say of a chain.
type agreement struct {
	t      *testing.T
	schema map[string]any
	apart  int
}

func newAgreement(t *testing.T) *agreement {
	c := &agreement{t: t}
	if err := json.Unmarshal(Schema(), &c.schema); err != nil {
		t.Fatal(err)
	}
	return c
}

// same fails the test when the schema and the engine differ on a chain.
func (c *agreement) same(what string, chain []byte) {
	c.t.Helper()
	schema, engine, problems := c.verdicts(chain, true)
	if schema == engine {
		return
	}
	c.t.Errorf("%s: %s\n\tthe schema %s, the engine %s %v", what, chain, verb(schema), verb(engine), problems)
	if c.apart++; c.apart >= 25 {
		c.t.Fatal("and more: stopping here")
	}
}

func verb(ok bool) string {
	if ok {
		return "takes it"
	}
	return "refuses it"
}

// verdicts says whether the schema and the engine take a chain. With
// declaredOnly the engine is the decoder and the checks declared in the
// field tags, which is as far as the schema can follow: see declared.
func (c *agreement) verdicts(chain []byte, declaredOnly bool) (schema, engine bool, problems []Problem) {
	c.t.Helper()
	dec := json.NewDecoder(bytes.NewReader(chain))
	dec.UseNumber()
	var value any
	if err := dec.Decode(&value); err != nil {
		c.t.Fatalf("%s: %v", chain, err)
	}
	schema = c.takes(c.schema, value)

	p, _, problems := Load(bytes.NewReader(chain), JSON, "chain.json")
	if !HasErrors(problems) {
		problems = Validate(p)
		if declaredOnly {
			problems = declared(p, problems)
		}
	}
	return schema, !HasErrors(problems), problems
}

// declared leaves out the problems an action finds in its own Compile,
// which runs once the checks of its field tags pass. Those, and whether a
// pattern parses, are beyond the tags and so beyond the schema.
func declared(p *Protocol, problems []Problem) []Problem {
	var out []Problem
	for _, found := range problems {
		rest, inStep := strings.CutPrefix(found.Path, "/actions/")
		index, field, _ := strings.Cut(rest, "/")
		i, _ := strconv.Atoi(index)
		switch {
		case strings.HasPrefix(found.Code, "regex."):
		case !inStep, field == "target", strings.HasPrefix(found.Code, "action."):
			out = append(out, found)
		case p.Actions[i].Action != nil && len(checkFields(p.Actions[i].Action)) > 0:
			out = append(out, found)
		}
	}
	return out
}

// takes is a JSON Schema validator for the keywords the schema is written
// with. A keyword it does not know fails the test: teach it here first.
func (c *agreement) takes(schema map[string]any, value any) bool {
	c.t.Helper()
	ok := true
	for keyword, want := range schema {
		switch keyword {
		case "$schema", "title", "description", "default", "format":
			// These say nothing about what is allowed.
		case "type":
			names, many := want.([]any)
			if !many {
				names = []any{want}
			}
			found := false
			for _, name := range names {
				found = found || isType(name.(string), value)
			}
			ok = ok && found
		case "const":
			ok = ok && sameValue(want, value)
		case "enum":
			found := false
			for _, choice := range want.([]any) {
				found = found || sameValue(choice, value)
			}
			ok = ok && found
		case "not":
			ok = ok && !c.takes(want.(map[string]any), value)
		case "oneOf":
			matches := 0
			for _, option := range want.([]any) {
				if c.takes(option.(map[string]any), value) {
					matches++
				}
			}
			ok = ok && matches == 1
		case "minimum", "maximum":
			if n, isNumber := value.(json.Number); isNumber {
				f, _ := n.Float64()
				ok = ok && (keyword == "minimum" && f >= want.(float64) || keyword == "maximum" && f <= want.(float64))
			}
		case "minLength":
			if s, isString := value.(string); isString {
				ok = ok && float64(len([]rune(s))) >= want.(float64)
			}
		case "items", "minItems", "maxItems":
			list, isList := value.([]any)
			if !isList {
				continue
			}
			switch keyword {
			case "minItems":
				ok = ok && float64(len(list)) >= want.(float64)
			case "maxItems":
				ok = ok && float64(len(list)) <= want.(float64)
			default:
				for _, item := range list {
					ok = ok && c.takes(want.(map[string]any), item)
				}
			}
		case "minProperties":
			if object, isObject := value.(map[string]any); isObject {
				ok = ok && float64(len(object)) >= want.(float64)
			}
		case "required":
			if object, isObject := value.(map[string]any); isObject {
				for _, name := range want.([]any) {
					_, has := object[name.(string)]
					ok = ok && has
				}
			}
		case "properties":
			if object, isObject := value.(map[string]any); isObject {
				for name, property := range want.(map[string]any) {
					if v, has := object[name]; has {
						ok = ok && c.takes(property.(map[string]any), v)
					}
				}
			}
		case "additionalProperties":
			object, isObject := value.(map[string]any)
			if !isObject {
				continue
			}
			known, _ := schema["properties"].(map[string]any)
			for name, v := range object {
				if _, has := known[name]; has {
					continue
				}
				if rest, isSchema := want.(map[string]any); isSchema {
					ok = ok && c.takes(rest, v)
				} else {
					ok = ok && want.(bool)
				}
			}
		default:
			c.t.Fatalf("the schema uses %q, which this test cannot check", keyword)
		}
	}
	return ok
}

func isType(name string, value any) bool {
	switch name {
	case "object":
		_, ok := value.(map[string]any)
		return ok
	case "array":
		_, ok := value.([]any)
		return ok
	case "string":
		_, ok := value.(string)
		return ok
	case "boolean":
		_, ok := value.(bool)
		return ok
	case "null":
		return value == nil
	case "number", "integer":
		n, ok := value.(json.Number)
		if !ok {
			return false
		}
		f, err := n.Float64()
		return err == nil && (name == "number" || f == math.Trunc(f))
	}
	panic(fmt.Sprintf("the schema uses the type %q, which this test cannot check", name))
}

// sameValue compares a value of the schema with one of a chain. Neither is
// a list or a mapping.
func sameValue(want, value any) bool {
	if n, ok := value.(json.Number); ok {
		f, _ := n.Float64()
		return want == f
	}
	return want == value
}
