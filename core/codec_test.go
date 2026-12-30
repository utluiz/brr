package core

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math/rand"
	"strings"
	"testing"
)

const exampleYAML = `version: 1
actions:
  - type: replace
    find: IMG_
    with: Photo_
    ignore_case: true
  - type: regex
    pattern: (\d{4})-(\d{2})
    with: $2-$1
    target: full
  - type: add_prefix
    text: "2026_"
  - type: remove_chars
    count: 3
    from: end
    enabled: false
`

func save(t *testing.T, p *Protocol, f Format) string {
	t.Helper()
	var b bytes.Buffer
	if err := Save(&b, p, f); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestCanonicalYAML(t *testing.T) {
	p := mustLoad(t, exampleYAML)
	if got := save(t, p, YAML); got != exampleYAML {
		t.Errorf("got:\n%s\nwant:\n%s", got, exampleYAML)
	}
	// Defaults written out explicitly are dropped again.
	verbose := strings.Replace(exampleYAML, "    ignore_case: true\n", "    ignore_case: true\n    wildcards: false\n    where: anywhere\n    occurrence: all\n    enabled: true\n    target: name\n", 1)
	if got := save(t, mustLoad(t, verbose), YAML); got != exampleYAML {
		t.Errorf("defaults were not dropped:\n%s", got)
	}
}

func TestJSONMatchesYAML(t *testing.T) {
	p := mustLoad(t, exampleYAML)
	text := save(t, p, JSON)
	if !json.Valid([]byte(text)) {
		t.Fatalf("not JSON:\n%s", text)
	}
	back, _, ps := Load(strings.NewReader(text), JSON, "x.json")
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	if got := save(t, back, YAML); got != exampleYAML {
		t.Errorf("JSON round trip changed the chain:\n%s", got)
	}
}

func TestLoadReportsEveryProblemWithItsPlace(t *testing.T) {
	src := `version: 1
colour: red
actions:
  - type: replace
    find: a
    finds: b
  - type: remove_chars
    count: many
  - find: x
  - type: insert
    text: a
    text: b
    at: sideways
`
	_, origins, ps := Load(strings.NewReader(src), YAML, "job.yaml")
	want := "field.unknown@/colour field.unknown@/actions/0/finds field.type@/actions/1/count " +
		"action.type_missing@/actions/2 field.duplicate@/actions/3/text field.type@/actions/3/at"
	if got := codes(ps); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
	places := map[string]string{"/colour": "2:1", "/actions/0/finds": "6:5", "/actions/1/count": "8:12", "/actions/3/at": "13:9"}
	for path, want := range places {
		o, ok := origins.Find(path)
		if got := fmt.Sprintf("%d:%d", o.Line, o.Column); !ok || got != want || o.File != "job.yaml" {
			t.Errorf("%s is at %s in %q, want %s", path, got, o.File, want)
		}
	}
	// A nested path falls back to its nearest recorded ancestor.
	if o, ok := origins.Find("/actions/1/count/deeper"); !ok || o.Line != 8 {
		t.Errorf("ancestor lookup failed: %+v", o)
	}
}

func TestLoadSyntaxErrors(t *testing.T) {
	_, origins, ps := Load(strings.NewReader("actions:\n  - type: [\n"), YAML, "bad.yaml")
	if codes(ps) != "config.syntax@" {
		t.Fatalf("yaml: %v", ps)
	}
	if o := origins[""]; o.Line == 0 {
		t.Errorf("yaml syntax error has no line: %+v", o)
	}
	_, origins, ps = Load(strings.NewReader("{\n  \"actions\": [\n    {\"type\": \"replace\",,}\n  ]\n}"), JSON, "bad.json")
	if codes(ps) != "config.syntax@" {
		t.Fatalf("json: %v", ps)
	}
	if o := origins[""]; o.Line != 3 {
		t.Errorf("json syntax error is on line %d, want 3", o.Line)
	}
	_, _, ps = Load(strings.NewReader(""), YAML, "empty.yaml")
	if codes(ps) != "config.syntax@" {
		t.Errorf("empty file: %v", ps)
	}
}

func TestJSONPositions(t *testing.T) {
	src := "{\n  \"version\": 1,\n  \"actions\": [\n    {\"type\": \"replace\", \"find\": \"a\", \"nope\": 1}\n  ]\n}\n"
	_, origins, ps := Load(strings.NewReader(src), JSON, "job.json")
	if codes(ps) != "field.unknown@/actions/0/nope" {
		t.Fatal(ps)
	}
	if o := origins["/actions/0/nope"]; o.Line != 4 || o.Column != 38 {
		t.Errorf("nope is at %d:%d, want 4:38", o.Line, o.Column)
	}
}

func TestUnknownActionSurvivesButRefusesToRun(t *testing.T) {
	src := "version: 1\nactions:\n  - type: frobnicate\n    level: 3\n    label: \"3\"\n    deep:\n      - a\n      - b\n    enabled: false\n  - type: add_prefix\n    text: x\n"
	p, _, ps := Load(strings.NewReader(src), YAML, "x.yaml")
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	if got := save(t, p, YAML); got != strings.Replace(src, "    deep:\n      - a\n      - b\n", "    deep: [a, b]\n", 1) {
		t.Errorf("unknown action changed:\n%s", got)
	}
	// Switched off, it does not block the run; switched on, it does.
	if ps := Validate(p); len(ps) > 0 {
		t.Errorf("disabled unknown action blocked the chain: %v", ps)
	}
	p.Actions[0].Enabled = true
	if got := codes(Validate(p)); got != "action.unknown@/actions/0/type" {
		t.Errorf("got %s", got)
	}
}

func TestNewerVersionIsRefused(t *testing.T) {
	p, _, ps := Load(strings.NewReader("version: 2\nactions: []\n"), YAML, "x.yaml")
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	if got := codes(Validate(p)); got != "config.version@/version" {
		t.Errorf("got %s", got)
	}
}

// awkward are texts that break naive quoting in YAML, JSON or a shell.
var awkward = []string{
	"a", "IMG_", "with space", " lead", "trail ", "", "true", "false", "null", "~", "123", "-5", "1.5", "yes", "no",
	"it's", `say "hi"`, `back\slash`, "$1", "${name}", "`tick`", "a;b", "a|b", "a&b", "#hash", "x: y", "- dash", "--flag", "-",
	"{name}", "{{", "é", "日本語", "👍", "a\tb", "line\nbreak", "100%", "*.jpg", "?", "[a]", "(b)", "<c>", "!bang", "@at", "=", "a=b", "'", `"`, `\`, "''", `""`, "a,b",
}

func randomProtocol(r *rand.Rand) *Protocol {
	p := &Protocol{Version: Version}
	if r.Intn(4) == 0 {
		p.Select = &Select{Include: awkward[r.Intn(len(awkward))], Exclude: awkward[r.Intn(len(awkward))],
			Kind: selectKinds[r.Intn(len(selectKinds))], Hidden: r.Intn(2) == 0, Recursive: r.Intn(2) == 0}
	}
	if r.Intn(4) == 0 {
		p.OrderBy = orderKeys[r.Intn(len(orderKeys))]
		p.GroupByStem = r.Intn(2) == 0
	}
	infos := Actions()
	for n := r.Intn(5); n > 0; n-- {
		info := infos[r.Intn(len(infos))]
		a := info.New()
		for i := range info.Fields {
			f := &info.Fields[i]
			if r.Intn(3) == 0 {
				continue
			}
			switch f.Kind {
			case KindString:
				if len(f.Enum) > 0 {
					_ = f.Set(a, f.Enum[r.Intn(len(f.Enum))])
				} else {
					_ = f.Set(a, awkward[r.Intn(len(awkward))])
				}
			case KindInt:
				_ = f.Set(a, fmt.Sprint(r.Intn(20)-5)) // a number the attribute refuses leaves it as it was
			case KindBool:
				_ = f.Set(a, fmt.Sprint(r.Intn(2) == 0))
			case KindScalar:
				for _, text := range []string{"all", "first", "last", "start", "end", "auto", "3", "-2", "0"} {
					if r.Intn(3) == 0 && f.Set(a, text) == nil {
						break
					}
				}
			case KindPairs:
				var pairs []Pair
				for k := r.Intn(3); k > 0; k-- {
					pairs = append(pairs, Pair{awkward[r.Intn(len(awkward))], awkward[r.Intn(len(awkward))]})
				}
				f.SetPairs(a, pairs)
			}
		}
		step := NewStep(a)
		step.Enabled = r.Intn(4) != 0
		step.Target = Target(targets[r.Intn(len(targets))])
		if r.Intn(4) == 0 {
			step.OnlyIf = awkward[r.Intn(len(awkward))]
		}
		if r.Intn(4) == 0 {
			step.Within = awkward[r.Intn(len(awkward))]
		}
		p.Actions = append(p.Actions, step)
	}
	return p
}

// Every notation must give back exactly the model it was made from.
func TestEveryCodecRoundTrips(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	for i := 0; i < 2000; i++ {
		p := randomProtocol(r)
		want := save(t, p, JSON)
		check := func(notation string, back *Protocol, ps []Problem) {
			t.Helper()
			if len(ps) > 0 {
				t.Fatalf("%s: problems %v\nmodel:\n%s", notation, ps, want)
			}
			if got := save(t, back, JSON); got != want {
				t.Fatalf("%s changed the model\ngot:\n%s\nwant:\n%s", notation, got, want)
			}
		}
		back, _, ps := Load(strings.NewReader(want), JSON, "x.json")
		check("JSON", back, ps)
		yamlText := save(t, p, YAML)
		back, _, ps = Load(strings.NewReader(yamlText), YAML, "x.yaml")
		check("YAML\n"+yamlText, back, ps)
		args := ToArgs(p)
		back, _, ps = FromArgs(args)
		check(fmt.Sprintf("args %q", args), back, ps)
		for _, sh := range []Shell{Sh, PowerShell} {
			line := ToCommandLine(p, sh)
			back, _, ps = FromCommandLine(line, sh)
			check(string(sh)+": "+line, back, ps)
		}
	}
}

func TestSchema(t *testing.T) {
	var schema struct {
		Properties struct {
			Actions struct {
				Items struct {
					OneOf []struct {
						Title      string
						Required   []string
						Properties map[string]json.RawMessage
					}
				}
			}
		}
	}
	if err := json.Unmarshal(Schema(), &schema); err != nil {
		t.Fatal(err)
	}
	variants := schema.Properties.Actions.Items.OneOf
	if len(variants) != len(Actions()) {
		t.Fatalf("schema has %d action types, registry has %d", len(variants), len(Actions()))
	}
	for i, info := range Actions() {
		v := variants[i]
		if v.Title != info.Type {
			t.Errorf("variant %d is %q, want %q", i, v.Title, info.Type)
		}
		for _, f := range info.Fields {
			if _, ok := v.Properties[f.Name]; !ok {
				t.Errorf("%s: schema lacks %s", info.Type, f.Name)
			}
		}
		for _, common := range []string{"type", "enabled", "target", "only_if", "within"} {
			if _, ok := v.Properties[common]; !ok {
				t.Errorf("%s: schema lacks %s", info.Type, common)
			}
		}
	}
	if !bytes.Equal(Schema(), Schema()) {
		t.Error("the schema is not the same on every call")
	}
}

// A flag can mean only one thing: an action, an attribute, or an option.
func TestNamesDoNotClash(t *testing.T) {
	reserved := map[string]string{}
	for flag := range runFlags {
		reserved[protocolName(flag)] = "a run option"
	}
	for flag := range selectFlags {
		reserved[protocolName(flag)] = "a selection rule"
	}
	for flag := range stepFlags {
		reserved[protocolName(flag)] = "an attribute of every action"
	}
	for flag := range chainFlags {
		reserved[protocolName(flag)] = "an option of the chain"
	}
	reserved["type"] = "the action type"
	types := map[string]bool{}
	for _, info := range Actions() {
		types[info.Type] = true
		if what, clash := reserved[info.Type]; clash {
			t.Errorf("action %s is also %s", info.Type, what)
		}
	}
	for _, info := range Actions() {
		primaries := 0
		for _, f := range info.Fields {
			if what, clash := reserved[f.Name]; clash {
				t.Errorf("%s.%s is also %s", info.Type, f.Name, what)
			}
			if types[f.Name] {
				t.Errorf("%s.%s is also an action type, so its flag would be ambiguous", info.Type, f.Name)
			}
			if f.Kind == KindPairs && (types[protocolName(pairFlag(&f))] || info.Field(protocolName(pairFlag(&f))) != nil) {
				t.Errorf("%s.%s: its flag %s clashes", info.Type, f.Name, pairFlag(&f))
			}
			if f.Primary {
				primaries++
			}
			if f.Help == "" {
				t.Errorf("%s.%s has no help text", info.Type, f.Name)
			}
		}
		if primaries > 1 {
			t.Errorf("%s has %d primary attributes", info.Type, primaries)
		}
	}
}

// An editor's "$schema" line is not part of the chain, in either format.
func TestSchemaKeyIsAllowedAndIgnored(t *testing.T) {
	for _, c := range []struct {
		format Format
		src    string
	}{
		{YAML, "$schema: https://example.com/brr.schema.json\nversion: 1\nactions:\n  - type: add_prefix\n    text: x\n"},
		{JSON, `{"$schema": "./brr.schema.json", "actions": [{"type": "add_prefix", "text": "x"}]}`},
	} {
		p, _, ps := Load(strings.NewReader(c.src), c.format, "job")
		if len(ps) > 0 {
			t.Errorf("%s: %v", c.src, ps)
			continue
		}
		if got, want := save(t, p, YAML), "version: 1\nactions:\n  - type: add_prefix\n    text: x\n"; got != want {
			t.Errorf("%s gave:\n%s", c.src, got)
		}
	}
	// Only at the top: inside an action it is an attribute like any other.
	_, _, ps := Load(strings.NewReader(`{"actions": [{"type": "add_prefix", "text": "x", "$schema": "x"}]}`), JSON, "job.json")
	if got := codes(ps); got != "field.unknown@/actions/0/$schema" {
		t.Errorf("inside an action: %s", got)
	}
}

// Some editors on Windows start a file with a byte-order mark.
func TestJSONWithAByteOrderMark(t *testing.T) {
	src := "\xef\xbb\xbf{\n  \"actions\": [{\"type\": \"add_prefix\", \"text\": \"x\", \"nope\": 1}]\n}\n"
	p, origins, ps := Load(strings.NewReader(src), JSON, "job.json")
	if got := codes(ps); got != "field.unknown@/actions/0/nope" || len(p.Actions) != 1 {
		t.Fatalf("got %s: %v", got, ps)
	}
	if o := origins["/actions/0/nope"]; o.Line != 2 || o.Column != 51 {
		t.Errorf("nope is at %d:%d, want 2:51", o.Line, o.Column)
	}
	if _, _, ps := Load(strings.NewReader("\xef\xbb\xbfversion: 1\nactions: []\n"), YAML, "job.yaml"); len(ps) > 0 {
		t.Errorf("YAML: %v", ps)
	}
}

// A merge key copies the keys of another mapping. It is not read, and the
// message says so, where "unknown setting <<" would not.
func TestYAMLMergeKeysAreRefused(t *testing.T) {
	src := "base: &base {type: add_prefix, text: x}\nactions:\n  - <<: *base\n    text: y\n"
	p, origins, ps := Load(strings.NewReader(src), YAML, "job.yaml")
	if codes(ps) != "config.syntax@" || !strings.Contains(ps[0].Message, "merge key (<<)") || len(p.Actions) != 0 {
		t.Fatalf("got %v", ps)
	}
	if o := origins[""]; o.Line != 3 || o.Column != 5 || o.File != "job.yaml" {
		t.Errorf("the merge key is at %d:%d in %q, want 3:5", o.Line, o.Column, o.File)
	}
	// In quotes it is a key like any other.
	_, _, ps = Load(strings.NewReader("\"<<\": 1\nactions: []\n"), YAML, "job.yaml")
	if got := codes(ps); got != "field.unknown@/<<" {
		t.Errorf("a quoted <<: %s", got)
	}
}

// YAML 1.1, which many readers still follow, takes these bare words for
// booleans, numbers and dates. Written by this program they keep their quotes.
func TestYAMLQuotesWhatOlderReadersMisread(t *testing.T) {
	for _, text := range []string{
		"yes", "no", "Yes", "NO", "on", "Off", "y", "N", "true", "False", "null", "~",
		"012", "0o17", "0x1F", "0b101", "1_000", "+12", "1:30", "190:20:30", "1:30.5",
		"1.5", ".5", "5.", "1e3", "-.inf", ".NaN", "2026-12-28", "2026-12-28 10:30:00", "=", "<<",
	} {
		p := &Protocol{Version: Version, Actions: []Step{NewStep(&Replace{Find: text, With: text, Where: "anywhere"})}}
		got := save(t, p, YAML)
		want := fmt.Sprintf("version: 1\nactions:\n  - type: replace\n    find: %[1]q\n    with: %[1]q\n", text)
		if got != want {
			t.Errorf("%q is written without quotes:\n%s", text, got)
		}
		back, _, ps := Load(strings.NewReader(got), YAML, "job.yaml")
		if len(ps) > 0 || back.Actions[0].Action.(*Replace).Find != text {
			t.Errorf("%q does not read back: %v", text, ps)
		}
	}
	// A list of pairs, too.
	p := &Protocol{Version: Version, Actions: []Step{NewStep(&ReplaceList{Pairs: []Pair{{"yes", "no"}}})}}
	if got := save(t, p, YAML); !strings.Contains(got, `- ["yes", "no"]`) {
		t.Errorf("a pair:\n%s", got)
	}
	// Words that only look like them stay bare.
	for _, text := range []string{"yesterday", "nope", "one", "IMG_", "a-b", "12a", "v1.5", "x=y"} {
		p := &Protocol{Version: Version, Actions: []Step{NewStep(&AddPrefix{Text: text})}}
		if got := save(t, p, YAML); !strings.Contains(got, "text: "+text+"\n") {
			t.Errorf("%q is written in quotes:\n%s", text, got)
		}
	}
}

// In a config file a number is a number and a switch is true or false. In
// quotes they are texts: the schema refuses them, and so does the decoder.
func TestQuotedNumbersAndSwitchesAreRefused(t *testing.T) {
	for _, c := range []struct{ line, want string }{
		{"{type: remove_chars, count: \"3\"}", "count must be a number without quotes"},
		{"{type: insert, text: x, at: \"-2\"}", "at must be a number without quotes"},
		{"{type: replace, find: a, ignore_case: \"true\"}", "ignore_case must be true or false without quotes"},
		{"{type: add_prefix, text: x, enabled: \"false\"}", "enabled must be true or false without quotes"},
		{"{type: add_prefix, text: x, target: \"\"}", "target must be one of: name, extension, full"},
	} {
		_, _, ps := Load(strings.NewReader("actions: ["+c.line+"]\n"), YAML, "job.yaml")
		if len(ps) != 1 || ps[0].Message != c.want {
			t.Errorf("%s: %v", c.line, ps)
		}
	}
	_, _, ps := Load(strings.NewReader("version: \"1\"\nactions: []\n"), YAML, "job.yaml")
	if got := codes(ps); got != "field.type@/version" {
		t.Errorf("a quoted version: %s", got)
	}
	_, _, ps = Load(strings.NewReader("version: 0\nactions: []\n"), YAML, "job.yaml")
	if got := codes(ps); got != "config.version@/version" {
		t.Errorf("version 0: %s", got)
	}
	// The other way round is fine: a text may be written as YAML writes a
	// number, and a number in any of YAML's spellings.
	p := mustLoad(t, "actions:\n  - {type: add_prefix, text: 2026}\n  - {type: remove_chars, count: 0x10, at: 1_000}\n  - {type: insert, text: 0x10, at: 0o17}\n")
	want := "version: 1\nactions:\n  - type: add_prefix\n    text: \"2026\"\n  - type: remove_chars\n    count: 16\n    at: 1000\n  - type: insert\n    text: \"0x10\"\n    at: 15\n"
	if got := save(t, p, YAML); got != want {
		t.Errorf("got:\n%s", got)
	}
}
