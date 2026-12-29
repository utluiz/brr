package ai

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"

	"brr/core"
)

// renamed runs a chain over names, as a preview does, and returns the new names.
func renamed(t *testing.T, p *core.Protocol, names ...string) []string {
	t.Helper()
	chain, problems := core.Compile(p)
	if chain == nil {
		t.Fatalf("the chain does not compile: %v", problems)
	}
	in := core.Input{}
	for _, name := range names {
		in.Files = append(in.Files, core.FileEntry{Dir: "/d", Name: name})
	}
	plan := chain.Preview(in)
	out := make([]string, len(names))
	for i := range plan.Items {
		out[plan.Items[i].Source] = plan.Items[i].To
	}
	return out
}

// The menu offers nothing the engine does not have: every type and
// attribute is the engine's, with a value the engine reads.
func TestTheMenuIsTheEngines(t *testing.T) {
	seen := map[string]bool{}
	for _, o := range menu {
		if seen[o.typ] {
			t.Errorf("%s is on the menu twice", o.typ)
		}
		seen[o.typ] = true
		info, ok := core.Lookup(o.typ)
		if !ok {
			t.Errorf("the engine has no action %s", o.typ)
			continue
		}
		offered := map[string]field{}
		for _, f := range o.fields {
			offered[f.name] = f
			known := info.Field(f.name)
			if known == nil {
				t.Errorf("%s has no attribute %s", o.typ, f.name)
				continue
			}
			switch {
			case len(f.enum) > 0:
				for _, value := range f.enum {
					if len(known.Enum) > 0 && !slices.Contains(known.Enum, value) {
						t.Errorf("%s.%s cannot be %q: the engine takes %v", o.typ, f.name, value, known.Enum)
					}
					if err := known.Set(info.New(), value); err != nil {
						t.Errorf("%s.%s cannot be %q: %v", o.typ, f.name, value, err)
					}
				}
			case f.kind == "int" && known.Kind != core.KindInt && known.Kind != core.KindScalar,
				f.kind == "bool" && known.Kind != core.KindBool,
				f.kind == "text" && known.Kind != core.KindString:
				t.Errorf("%s.%s is offered as %s, which the engine does not read", o.typ, f.name, f.kind)
			}
		}
		for _, known := range info.Fields {
			if f, ok := offered[known.Name]; known.Required && (!ok || !f.required) {
				t.Errorf("%s needs %s, and the menu does not ask for it", o.typ, known.Name)
			}
		}
	}
	if last := menu[len(menu)-1].typ; last != "regex" {
		t.Errorf("regex is offered after the purpose-built actions, not before %s", last)
	}
	// Left off on purpose: these read a file that the chain names.
	for _, typ := range []string{"names_from_list", "rename_pairs"} {
		if _, ok := offer(typ); ok {
			t.Errorf("%s is on the menu", typ)
		}
	}
}

// Every worked example is an answer the engine accepts, and does what its
// request says. One that only some requests get is for its own request
// too: that request is offered every action and attribute of its answer.
func TestTheExamplesRun(t *testing.T) {
	want := [][]string{
		{"task_done.txt", "list_done.md"},
		{"blue + red.png", "down + up.gif"},
		{"a.TXT", "b.TXT"},
		{"12a.csv", "7.csv"},
		{"0042.png", "17.png"},
		{"home.vcf", "work.vcf"},

		{"Senor Anejo.txt", "creme.doc"},
		{"img0012.png", "img0007.png"},
		{"p5.txt", "p12.txt"},
		{"log 03-09-2024.txt", "log 12-01-2023.txt"},
		{"Trip-01.pdf", "Trip-02.pdf"},
		{"page1.png", "page2.png"},
		{"doc_1.jpg", "doc_2.jpg"},
		{"holiday001.png", "holiday002.png"},
		{"a-very-long-.txt", "ok.txt"},
		{"_001IMG.jpg", "_002IMG.jpg"},
		{"ABchapter.txt", "XYsection.txt"},
		{"d-one.txt", "d-two.txt"},
		{"a_b_.txt", "what_.md"},
		{"a b.txt", "x&y.md"},
		{"12.txt", "7.md"},
		{"123x.txt", "9.md"},
		{"daily Report.txt", "team Photo.png"},
		{"a_b.txt", "x.md"},
		{"a-b.c.txt", "x-y.md"},
		{"my-holiday.txt", "to-do-list.md"},
		{"big.red.car.txt", "a.b.md"},
		{"ab_123.txt", "cd_456.txt"},
		{"abc.123.txt", "xyz.456.txt"},
		{"A.jpg", "B.png"},
		{"report.txt", "photo.png"},
		{"Paris.jpg", "Rome.jpg"},
		{"report - 2024.txt", "notes - 2023.txt"},

		{"1_scan.png", "2_up.png"},
		{"DOC-annual report.PDF", "DOC-notes.txt"},
		{"scan.pdf", "fax.pdf"},
		{"S01E02 Pilot.mkv", "S02E10 The Trip.mkv"},
		{"photo_beach.jpg", "notes.txt"},
		{"Report (final).txt", "Plan (draft) v2.txt"},
	}
	if len(want) != len(shots) {
		t.Fatalf("%d examples, %d results to expect", len(shots), len(want))
	}
	for i, s := range shots {
		chain, problems := read(s.answer)
		if core.HasErrors(problems) {
			t.Errorf("%q: %v", s.request, problems)
			continue
		}
		if got := renamed(t, chain, s.names...); !slices.Equal(got, want[i]) {
			t.Errorf("%q gives %v, not %v", s.request, got, want[i])
		}
		if s.asks != nil && !s.asks(s.request) {
			t.Errorf("%q is not a request that gets its own example", s.request)
		}
		on := menuFor(s.request)
		if s.full {
			on = fullMenu()
		}
		if why := allowed(chain, on); why != "" {
			t.Errorf("%q: %s", s.request, why)
		}
	}
}

// allowed reports what a chain uses that a menu does not offer.
func allowed(chain *core.Protocol, menu []offered) string {
	for _, step := range chain.Actions {
		var on *offered
		for i := range menu {
			if menu[i].typ == step.Action.Type() {
				on = &menu[i]
			}
		}
		if on == nil {
			return step.Action.Type() + " is not on the menu"
		}
		info, _ := core.Lookup(on.typ)
		for i := range info.Fields {
			f := &info.Fields[i]
			if !f.IsDefault(step.Action) && !slices.ContainsFunc(on.fields, func(o field) bool { return o.name == f.Name }) {
				return on.typ + " is offered without " + f.Name
			}
		}
	}
	return ""
}

// The prompt of a request that asks for nothing more is the one the
// accuracy of docs/reference/ai.md was measured with. A small model is
// sensitive to its wording: after a change, run the accuracy test again
// (eval_test.go), write down what it gives, and put the new sum here.
func TestThePlainPromptIsTheMeasuredOne(t *testing.T) {
	const measured = "31e1b019aedd798c"
	prompt := ask(Request{Text: "x"})
	text, _ := json.Marshal(prompt.Messages)
	sum := sha256.Sum256(append(text, prompt.Schema...))
	if got := hex.EncodeToString(sum[:8]); got != measured {
		t.Errorf("the prompt every request gets has changed: its sum is %s, and %s was measured", got, measured)
	}
}

// A request gets the short menu, and what its own words ask for on top.
func TestTheMenuOfARequest(t *testing.T) {
	short := menuFor("")
	for _, o := range short {
		if o.asks != nil {
			t.Errorf("%s is on the menu of a request that says nothing", o.typ)
		}
		for _, f := range o.fields {
			if f.asks != nil {
				t.Errorf("%s.%s is offered to a request that says nothing", o.typ, f.name)
			}
		}
	}
	names := func(request string) string {
		var extra []string
		menu := menuFor(request)
		for _, o := range menu {
			if o.asks != nil {
				extra = append(extra, o.typ)
			}
			for _, f := range o.fields {
				if f.asks != nil {
					extra = append(extra, o.typ+"."+f.name)
				}
			}
		}
		if last := menu[len(menu)-1].typ; last != "regex" {
			t.Errorf("%q: regex is not the last action, %s is", request, last)
		}
		return strings.Join(extra, " ")
	}
	for request, want := range map[string]string{
		// The plain requests get nothing more.
		"Add 'new_' to the beginning of each name":                  "",
		"Remove the first 3 characters":                             "",
		"Cut off the last 4 characters of the name":                 "",
		"Remove 'IMG-' from the start and add '-edited' at the end": "",
		"Change the extension htm to html":                          "",
		"Add a number at the end":                                   "",
		"lowercase everything":                                      "",

		"take the accents off":                             "transliterate",
		"Write the numbers with 3 digits":                  "renumber",
		"add 10 to the page number":                        "renumber",
		"write the dates in the names year first":          "reformat_date",
		"name them Trip 1, Trip 2":                         "template",
		"no more than 20 characters":                       "truncate",
		"move the year to the end":                         "move_part",
		"put the last 4 characters at the front":           "move_part",
		"add the folder name":                              "add_folder_name",
		"make them safe for Windows":                       "sanitize",
		"fix the %20 in the names":                         "decode",
		"add a random id":                                  "random",
		"keep only the letters":                            "strip.keep_only",
		"everything but the digits must go":                "strip.keep_only",
		"keep only what comes before the first underscore": "",
		"use underscores instead of spaces":                "",
		"delete what is in brackets":                       "clean.trim",
		"swap the two parts":                               "",
		"underscores become spaces":                        "",
		// What sounds like more, and is for an action of every menu.
		"add a counter of 3 digits at the end":                 "",
		"number them 01, 02, 03 and so on":                     "",
		"add the date the file was modified, at the front":     "",
		"put today's date at the end":                          "",
		"convert the names to camel case":                      "",
		"remove the brackets and keep what is inside":          "",
		"rename the files to lower case":                       "",
		"put a dash after the first 4 characters":              "",
		"remove the digits at the start":                       "strip.where",
		"put spaces between the words that are stuck together": "clean.split_camel_case",
		"remove repeated words":                                "clean.duplicate_words",
		"cut at the last dash":                                 "crop.occurrence",
		"delete the first dash":                                "replace.occurrence remove.occurrence",
		"replace only the first dot":                           "replace.occurrence remove.occurrence",
		"number them in steps of 10":                           "numbering.step",
		// A whole new name is a template, counter or not.
		"replace all file name and add a prefix foo with a counter": "template",
		"Replace the whole name with x":                             "template",
		"rename all the files to vacation with a number":            "template",
		"give every file the name photo":                            "template",
		"Replace every dash with an underscore":                     "",
		"replace all the dots in the name with spaces":              "",
		"change the whole name to upper case":                       "",
	} {
		if got := names(request); got != want {
			t.Errorf("%q gets %q on top, not %q", request, got, want)
		}
	}
	// What is asked for is said, and is in the schema.
	prompt := ask(Request{Text: "keep only the letters"})
	if says := prompt.Messages[0].Content; !strings.Contains(says, "- strip {class, keep_only}") || !strings.Contains(says, `"keep_only" true keeps`) ||
		!strings.Contains(string(prompt.Schema), `"keep_only"`) || strings.Contains(string(schemaOf(short)), `"keep_only"`) {
		t.Errorf("a request to keep a kind of character: %s", says)
	}
	if turns := prompt.Messages; turns[len(turns)-3].Content != "Request: Only the numbers should stay\nExample file names:\n- room 12b.txt\n- no. 7.md" {
		t.Errorf("its example: %q", turns[len(turns)-3].Content)
	}
}

// large is a stand-in for the model of a service: one that gets the full prompt.
type large struct{ *Scripted }

func (l large) Info() Info {
	info := l.Scripted.Info()
	info.Full = true
	return info
}

// The model of a service is told everything, whatever the request says:
// the whole menu, the attributes that take a pattern, how the order of the
// actions decides the result, and every example. The request comes last,
// with the order said once more.
func TestTheFullPrompt(t *testing.T) {
	model := large{&Scripted{Answers: []string{lower}}}
	if _, err := Suggest(context.Background(), model, Request{Text: "small letters", Names: []string{"A.TXT"}}); err != nil {
		t.Fatal(err)
	}
	prompt := model.Asked()[0]
	says := prompt.Messages[0].Content
	for _, o := range menu {
		if !strings.Contains(says, "\n- "+o.typ+" {") {
			t.Errorf("the full prompt does not offer %s", o.typ)
		}
		for _, f := range o.fields {
			if f.says != "" && !strings.Contains(says, f.says) {
				t.Errorf("the full prompt does not say what %s.%s does", o.typ, f.name)
			}
		}
		if o.more != "" && !strings.Contains(says, o.more) {
			t.Errorf("the full prompt does not say all about %s", o.typ)
		}
	}
	for _, want := range []string{"THE ORDER IS PART OF THE ANSWER", `"only_if"`, `"within"`, `"find":".*"`, "written as in .NET",
		"- regex {pattern, with, ignore_case?, occurrence?}", "- strip {class, keep_only?, where?}", "- template {text}"} {
		if !strings.Contains(says, want) {
			t.Errorf("the full prompt does not say %q", want)
		}
	}
	turns := prompt.Messages
	if len(turns) != 2+2*len(shots) || len(fullShots()) != len(shots) {
		t.Errorf("%d turns for %d examples", len(turns), len(shots))
	}
	if last := turns[len(turns)-1]; last.Role != "user" || last.Content != "Request: small letters\nExample file names:\n- A.TXT\n\n"+orderNote {
		t.Errorf("the request reads %q", last.Content)
	}
	// The examples about order and patterns are the ones nearest to the request.
	if before := turns[len(turns)-3]; !strings.HasPrefix(before.Content, "Request: Small letters for what is in round brackets") {
		t.Errorf("the last example is %q", before.Content)
	}

	// Its schemas hold every action, with the patterns that any action takes.
	for name, schema := range map[string][]byte{"schema": prompt.Schema, "strict schema": prompt.Strict} {
		var read struct {
			Properties struct {
				Actions struct {
					Items struct {
						AnyOf []struct {
							Properties map[string]json.RawMessage
							Required   []string
						}
					}
				}
			}
		}
		if err := json.Unmarshal(schema, &read); err != nil {
			t.Fatal(name, err)
		}
		variants := read.Properties.Actions.Items.AnyOf
		if len(variants) != len(menu) {
			t.Fatalf("the %s has %d actions, the menu %d", name, len(variants), len(menu))
		}
		for i, o := range menu {
			_, onlyIf := variants[i].Properties["only_if"]
			_, within := variants[i].Properties["within"]
			if !onlyIf || within == alwaysWhole[o.typ] {
				t.Errorf("the %s of %s: only_if %v, within %v", name, o.typ, onlyIf, within)
			}
			for _, f := range o.fields {
				if _, ok := variants[i].Properties[f.name]; !ok {
					t.Errorf("the %s of %s has no %s", name, o.typ, f.name)
				}
			}
			if name == "strict schema" && len(variants[i].Required) != len(variants[i].Properties) {
				t.Errorf("the strict schema of %s leaves an attribute out of what must be given", o.typ)
			}
		}
	}

	// A model on this computer gets none of it.
	short := ask(Request{Text: "small letters"})
	if says := short.Messages[0].Content; strings.Contains(says, "only_if") || strings.Contains(says, "keep_marker") ||
		strings.Contains(string(short.Schema), "only_if") || strings.Contains(string(short.Schema), "keep_marker") {
		t.Errorf("the short prompt offers what only the full one has: %s", says)
	}
}

// "within" is offered for the actions that the engine takes it for.
func TestWithinIsOfferedWhereItWorks(t *testing.T) {
	for _, o := range menu {
		info, _ := core.Lookup(o.typ)
		step := core.NewStep(info.New())
		step.Within = "a"
		_, problems := core.Compile(&core.Protocol{Version: 1, Actions: []core.Step{step}})
		refused := slices.ContainsFunc(problems, func(p core.Problem) bool { return p.Code == "field.conflict" && strings.HasSuffix(p.Path, "/within") })
		if refused != alwaysWhole[o.typ] {
			t.Errorf("%s with within: refused %v, left out of the schema %v", o.typ, refused, alwaysWhole[o.typ])
		}
	}
}

// The patterns that the full prompt lists do what it says of them: the
// engine finds what each is said to find, and only that.
func TestTheCommonPatternsWork(t *testing.T) {
	says := fullInstructions(fullMenu())
	chain := func(action string) *core.Protocol {
		t.Helper()
		chain, problems := read(`{"actions":[` + action + `]}`)
		if core.HasErrors(problems) {
			t.Fatalf("%s: %v", action, problems)
		}
		return chain
	}
	quoted := func(text string) string {
		out, _ := json.Marshal(text)
		return string(out)
	}
	for _, r := range recipes {
		with := r.with
		if with == "" {
			with = "#"
		}
		if got := renamed(t, chain(`{"type":"regex","pattern":`+quoted(r.pattern)+`,"with":`+quoted(with)+`}`), r.from); got[0] != r.to {
			t.Errorf("%s (%s) makes %q of %q, not %q", r.says, r.pattern, got[0], r.from, r.to)
		}
		if !strings.Contains(says, "- "+r.says+": "+r.pattern) {
			t.Errorf("the full prompt does not list %s", r.says)
		}
	}
	for _, r := range picks {
		got := renamed(t, chain(`{"type":"add_prefix","text":"#","only_if":`+quoted(r.pattern)+`}`), r.from, r.to)
		if got[0] != "#"+r.from || got[1] != r.to {
			t.Errorf("%s (%s) picks %v of %q and %q", r.says, r.pattern, got, r.from, r.to)
		}
		if !strings.Contains(says, "- "+r.says+": "+r.pattern) {
			t.Errorf("the full prompt does not list %s", r.says)
		}
	}
}

// The schema lists the menu, with the type of an action before its attributes:
// a model writes the properties in the order of the schema.
func TestSchema(t *testing.T) {
	var schema struct {
		Properties struct {
			Actions struct {
				MaxItems int
				Items    struct {
					AnyOf []struct {
						Properties map[string]json.RawMessage
						Required   []string
					}
				}
			}
		}
	}
	if err := json.Unmarshal(Schema(), &schema); err != nil {
		t.Fatal(err)
	}
	variants := schema.Properties.Actions.Items.AnyOf
	if len(variants) != len(menu) || schema.Properties.Actions.MaxItems != maxActions {
		t.Fatalf("%d variants for %d actions", len(variants), len(menu))
	}
	text := string(Schema())
	for i, o := range menu {
		start := `{"type":"object","properties":{"type":{"const":"` + o.typ + `"}`
		if !strings.Contains(text, start) {
			t.Errorf("%s does not start with its type", o.typ)
		}
		if _, ok := variants[i].Properties["target"]; !ok || variants[i].Required[0] != "type" {
			t.Errorf("%s: %v, required %v", o.typ, variants[i].Properties, variants[i].Required)
		}
	}
}

const lower = `{"actions":[{"type":"case","to":"lower"}]}`

func TestSuggest(t *testing.T) {
	model := &Scripted{Answers: []string{lower}}
	got, err := Suggest(context.Background(), model, Request{Text: "  small letters, please ", Names: []string{"A.TXT", "B.TXT"}})
	if err != nil {
		t.Fatal(err)
	}
	if got.Attempts != 1 || !slices.Equal(renamed(t, got.Chain, "A.TXT"), []string{"a.TXT"}) {
		t.Errorf("attempts %d, chain %+v", got.Attempts, got.Chain)
	}
	asked := model.Asked()
	if len(asked) != 1 {
		t.Fatalf("the model was asked %d times", len(asked))
	}
	turns := asked[0].Messages
	last := turns[len(turns)-1]
	if turns[0].Role != "system" || !strings.Contains(turns[0].Content, "- strip {class}") ||
		strings.Index(turns[0].Content, "- strip") > strings.Index(turns[0].Content, "- regex") {
		t.Errorf("the instructions: %s", turns[0].Content)
	}
	if last.Role != "user" || last.Content != "Request: small letters, please\nExample file names:\n- A.TXT\n- B.TXT" {
		t.Errorf("the request reads %q", last.Content)
	}
	if len(turns) != 2+2*len(shotsFor("")) || len(shotsFor("")) != 6 || string(asked[0].Schema) != string(schemaOf(menuFor(""))) {
		t.Errorf("%d turns", len(turns))
	}
}

// An answer the engine refuses goes back to the model once, with the
// engine's words and the path of what is wrong.
func TestAnAnswerWithErrorsGoesBackOnce(t *testing.T) {
	bad := `{"actions":[{"type":"regex","pattern":"(","with":""}]}`
	model := &Scripted{Answers: []string{bad, lower}}
	got, err := Suggest(context.Background(), model, Request{Text: "small letters"})
	if err != nil {
		t.Fatal(err)
	}
	if got.Attempts != 2 || got.Chain.Actions[0].Action.Type() != "case" {
		t.Errorf("attempts %d, chain %+v", got.Attempts, got.Chain)
	}
	asked := model.Asked()
	if len(asked) != 2 {
		t.Fatalf("the model was asked %d times", len(asked))
	}
	turns := asked[1].Messages
	back := turns[len(turns)-1]
	if turns[len(turns)-2] != (Message{"assistant", bad}) || back.Role != "user" ||
		!strings.HasPrefix(back.Content, "That answer cannot be used:\n- /actions/0/pattern: ") || !strings.HasSuffix(back.Content, "Answer again with corrected JSON.") {
		t.Errorf("sent back: %+v", turns[len(turns)-2:])
	}

	// A second answer with errors is the end of it.
	model = &Scripted{Answers: []string{bad}}
	_, err = Suggest(context.Background(), model, Request{Text: "small letters"})
	var refused *Refused
	if !errors.As(err, &refused) || len(model.Asked()) != 2 || refused.Problems[0].Path != "/actions/0/pattern" {
		t.Errorf("after two answers with errors: %v, asked %d times", err, len(model.Asked()))
	}
	if !strings.HasPrefix(err.Error(), "The model's answer could not be used: ") {
		t.Errorf("it says %q", err)
	}
}

// secondFails is a stand-in whose second request gets no answer.
type secondFails struct{ *Scripted }

func (s secondFails) Complete(ctx context.Context, prompt Prompt) (string, error) {
	if len(s.Asked()) == 1 {
		s.Scripted.Fails = errors.New("no more requests for now")
	}
	return s.Scripted.Complete(ctx, prompt)
}

// An answer without errors is tried on the names the model was shown. An
// action that looks for something and finds it in none of them goes back
// to the model once, and the first answer stays the result where the
// second is no better.
func TestAnActionThatFindsNothingGoesBackOnce(t *testing.T) {
	const (
		pattern = `{"actions":[{"type":"numbering","at":"start","target":"full"},{"type":"replace","find":".*","with":"foo"}]}`
		whole   = `{"actions":[{"type":"template","text":"foo_{counter}"}]}`
		late    = `{"actions":[{"type":"add_prefix","text":"IMG_"},{"type":"remove_prefix","text":"DSC_"}]}`
		early   = `{"actions":[{"type":"remove_prefix","text":"DSC_"},{"type":"add_prefix","text":"IMG_"}]}`
		none    = `{"actions":[{"type":"add_prefix","text":"x_","only_if":"\\.png$"}]}`
		worse   = `{"actions":[{"type":"remove","text":"zz"},{"type":"replace","find":".*","with":"foo"}]}`
		broken  = `{"actions":[{"type":"regex","pattern":"(","with":""}]}`
	)
	names := []string{"DSC_0012.jpg", "DSC_0458.jpg"}
	for name, c := range map[string]struct {
		answers []string
		asked   int
		gives   []string
		back    string // what the model is told after its first answer
	}{
		"a pattern where exact text is read":         {[]string{pattern, whole}, 2, []string{"foo_1.jpg", "foo_2.jpg"}, "- /actions/1 (replace) changes none of them"},
		"an action after the one that took its text": {[]string{late, early}, 2, []string{"IMG_0012.jpg", "IMG_0458.jpg"}, "- /actions/1 (remove_prefix) changes none of them"},
		"a condition that picks no name":             {[]string{none, lower}, 2, []string{"dsc_0012.jpg", "dsc_0458.jpg"}, "- /actions/0 (add_prefix) changes none of them"},
		"a model that says the same again":           {[]string{pattern}, 2, []string{"1_DSC_0012.jpg", "2_DSC_0458.jpg"}, "- /actions/1 (replace)"},
		"a second answer with errors":                {[]string{pattern, broken}, 2, []string{"1_DSC_0012.jpg", "2_DSC_0458.jpg"}, "- /actions/1 (replace)"},
		"a second answer that finds less":            {[]string{pattern, worse}, 2, []string{"1_DSC_0012.jpg", "2_DSC_0458.jpg"}, "- /actions/1 (replace)"},
		"a first answer with errors":                 {[]string{broken, pattern}, 2, []string{"1_DSC_0012.jpg", "2_DSC_0458.jpg"}, "That answer cannot be used:"},
		"an answer whose actions all find something": {[]string{early, whole}, 1, []string{"IMG_0012.jpg", "IMG_0458.jpg"}, ""},
		// An action that tidies changes nothing where the names are tidy.
		"an action that tidies": {[]string{`{"actions":[{"type":"add_prefix","text":"x"},{"type":"case","to":"upper"},{"type":"sanitize"},{"type":"strip","class":"spaces"}]}`, whole}, 1, []string{"XDSC_0012.jpg", "XDSC_0458.jpg"}, ""},
	} {
		model := &Scripted{Answers: c.answers}
		got, err := Suggest(context.Background(), model, Request{Text: "x", Names: names})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		asked := model.Asked()
		if gives := renamed(t, got.Chain, names...); len(asked) != c.asked || got.Attempts != c.asked || !slices.Equal(gives, c.gives) {
			t.Errorf("%s: asked %d times, attempts %d, the names become %v", name, len(asked), got.Attempts, gives)
		}
		if c.back == "" {
			continue
		}
		turns := asked[1].Messages
		if told := turns[len(turns)-1]; told.Role != "user" || !strings.Contains(told.Content, c.back) ||
			turns[len(turns)-2] != (Message{"assistant", c.answers[0]}) {
			t.Errorf("%s: the model is told %q", name, told.Content)
		}
	}

	// It is said in full once: what was tried, why, and that the same answer may stand.
	model := &Scripted{Answers: []string{pattern, whole}}
	if _, err := Suggest(context.Background(), model, Request{Text: "x", Names: names}); err != nil {
		t.Fatal(err)
	}
	turns := model.Asked()[1].Messages
	if told := turns[len(turns)-1].Content; !strings.HasPrefix(told, "That answer was tried on the example names:\n- /actions/1 (replace) changes none of them: ") ||
		!strings.Contains(told, "a pattern where exact text is read") || !strings.HasSuffix(told, "give the same answer again.") {
		t.Errorf("the model is told %q", told)
	}

	// The names are names only: an action that fails for want of the file
	// is not judged. One that fails on no name is.
	tags, _ := read(`{"actions":[{"type":"replace","find":"a","with":"{audio.title}"}]}`)
	if failed, found := idle(tags, []string{"a.mp3", "b.mp3"}), idle(tags, []string{"b.mp3"}); len(failed) != 0 || !slices.Equal(found, []int{0}) {
		t.Errorf("an action that needs a song's tags: %v, and where no name needs them %v", failed, found)
	}

	// Without names there is nothing to try an answer on.
	model = &Scripted{Answers: []string{pattern, whole}}
	if got, err := Suggest(context.Background(), model, Request{Text: "x"}); err != nil || got.Attempts != 1 || len(model.Asked()) != 1 {
		t.Errorf("without names: %v, asked %d times", err, len(model.Asked()))
	}

	// A second request that gets no answer leaves the first answer, which runs.
	failing := secondFails{&Scripted{Answers: []string{pattern}}}
	got, err := Suggest(context.Background(), failing, Request{Text: "x", Names: names})
	if err != nil || len(failing.Asked()) != 2 || !slices.Equal(renamed(t, got.Chain, names...), []string{"1_DSC_0012.jpg", "2_DSC_0458.jpg"}) {
		t.Errorf("a second request that fails: %v, asked %d times", err, len(failing.Asked()))
	}
	// Unless it was stopped: then nothing is the result.
	stopped, stop := context.WithCancel(context.Background())
	stop()
	failing = secondFails{&Scripted{Answers: []string{pattern}}}
	failing.Scripted.asked = []Prompt{{}} // as after a first answer
	if _, err := Suggest(stopped, failing, Request{Text: "x", Names: names}); err == nil {
		t.Error("a request that was stopped gave an answer")
	}

	for typ := range seekers {
		if _, ok := offer(typ); !ok {
			t.Errorf("%s looks for a text, and is not on the menu", typ)
		}
	}
}

func TestAnswersThatAreRefused(t *testing.T) {
	for name, c := range map[string]struct{ answer, code, path string }{
		"no JSON":             {"I would add a prefix.", "ai.no_json", ""},
		"no actions":          {`{"actions":[]}`, "ai.empty", "/actions"},
		"not a chain":         {`{"rules":[]}`, "field.unknown", "/rules"},
		"an unknown type":     {`{"actions":[{"type":"shout"}]}`, "ai.not_offered", "/actions/0/type"},
		"an unknown field":    {`{"actions":[{"type":"case","to":"lower","loudly":true}]}`, "field.unknown", "/actions/0/loudly"},
		"a value out of list": {`{"actions":[{"type":"case","to":"shouting"}]}`, "field.enum", "/actions/0/to"},
		"a missing value":     {`{"actions":[{"type":"add_prefix"}]}`, "field.required", "/actions/0/text"},
		"an unknown token":    {`{"actions":[{"type":"add_prefix","text":"{nothing}"}]}`, "token.unknown", "/actions/0/text"},
		// These read a file the chain names: a model gets neither.
		"a list file":  {`{"actions":[{"type":"names_from_list","file":"/etc/hosts"}]}`, "ai.not_offered", "/actions/0/type"},
		"a pairs file": {`{"actions":[{"type":"rename_pairs","file":"/etc/hosts"}]}`, "ai.not_offered", "/actions/0/type"},
	} {
		_, problems := read(c.answer)
		found := false
		for _, p := range problems {
			found = found || p.Code == c.code && p.Path == c.path && p.Severity == core.SeverityError
		}
		if !found {
			t.Errorf("%s: %v, not %s at %s", name, problems, c.code, c.path)
		}
	}
}

// A model writes actions. Which files they are for is not its to say.
func TestAnAnswerHoldsOnlyActions(t *testing.T) {
	chain, problems := read(`{"version":1,"select":{"recursive":true,"hidden":true},"order_by":"size","group_by_stem":true,"actions":[{"type":"case","to":"upper"}]}`)
	if core.HasErrors(problems) {
		t.Fatal(problems)
	}
	if chain.Select != nil || chain.OrderBy != "" || chain.GroupByStem || len(chain.Actions) != 1 {
		t.Errorf("the chain: %+v", chain)
	}
}

func TestTheJSONOfAnAnswer(t *testing.T) {
	for raw, want := range map[string]string{
		lower:                                   lower,
		"<think>\n{no}\n</think>\n\n" + lower:   lower,
		lower + " [end of text]":                lower,
		"Here it is: {not json} " + lower + ".": lower,
		"```json\n" + lower + "\n```":           lower,
	} {
		if got, ok := jsonIn(raw); !ok || got != want {
			t.Errorf("%q: %q, %v", raw, got, ok)
		}
	}
	if got, ok := jsonIn("no braces"); ok {
		t.Errorf("found %q", got)
	}
}

func TestSample(t *testing.T) {
	var names []string
	for i := 0; i < 100; i++ {
		names = append(names, strings.Repeat("x", i+1))
	}
	names = append(names, strings.Repeat("y", maxNameLength+1), "", "two\nlines")
	got := Sample(names)
	if len(got) != MaxNames || got[0] != "x" || len(got[MaxNames-1]) != 100 || len(got[1]) < 5 {
		t.Errorf("%d names, from %q to one of %d characters", len(got), got[0], len(got[len(got)-1]))
	}
	if got := Sample([]string{"a", "", "b"}); !slices.Equal(got, []string{"a", "b"}) {
		t.Errorf("%v", got)
	}
}

func TestNothingAsked(t *testing.T) {
	model := &Scripted{Answers: []string{lower}}
	if _, err := Suggest(context.Background(), model, Request{Text: "  "}); err == nil || len(model.Asked()) != 0 {
		t.Errorf("an empty request: %v, asked %d times", err, len(model.Asked()))
	}
	model.Fails = errors.New("out of memory")
	if _, err := Suggest(context.Background(), model, Request{Text: "x"}); err == nil || err.Error() != "out of memory" || len(model.Asked()) != 1 {
		t.Errorf("a model that fails: %v, asked %d times", err, len(model.Asked()))
	}
}

func TestPick(t *testing.T) {
	needs := &Scripted{ID: "a", Download: &Download{Bytes: 1}}
	ready := &Scripted{ID: "b"}
	all := []Provider{needs, ready}
	if got := Pick(all, ""); got != ready {
		t.Errorf("with none used before: %v", got.Info().ID)
	}
	if got := Pick(all, "a"); got != needs {
		t.Errorf("with a used before: %v", got.Info().ID)
	}
	if got := Pick(all, "gone"); got != ready {
		t.Errorf("with one that is no longer listed: %v", got.Info().ID)
	}
	if Pick(nil, "a") != nil || Find(all, "c") != nil {
		t.Error("found a provider that is not there")
	}
}
