package gui

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"brr/core"
)

// chainRequest is what a page of the steps projection sends.
type chainRequest struct {
	Chain any `json:"chain"`
}

type stepList = []map[string]any

func chainOf(steps stepList) chainRequest {
	return chainRequest{map[string]any{"version": 1, "actions": steps}}
}

// The catalogue names every action and token of the engine, so a page can
// offer them all without a list of its own. The tokens that read the text
// of a picture are for a session with a reader: see pages_test.go.
func TestCatalogue(t *testing.T) {
	_, server, _, _ := session(t)
	var got Catalogue
	if status := call(t, server, "/api/actions", nil, &got); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if len(got.Actions) != len(core.Actions()) || len(got.Tokens) != tokensWithoutReader() {
		t.Fatalf("%d actions and %d tokens, the engine has %d and %d", len(got.Actions), len(got.Tokens), len(core.Actions()), tokensWithoutReader())
	}
	byType := map[string]ActionSpec{}
	for _, action := range got.Actions {
		byType[action.Type] = action
	}
	field := func(action, name string) FieldSpec {
		for _, f := range byType[action].Fields {
			if f.Name == name {
				return f
			}
		}
		t.Fatalf("%s has no %s", action, name)
		return FieldSpec{}
	}
	if f := field("replace", "find"); f.Kind != "text" || !f.Primary || !f.Required || !f.Tokens || f.Help == "" {
		t.Errorf("replace.find: %+v", f)
	}
	if f := field("replace", "where"); strings.Join(f.Enum, " ") != "anywhere start end" || f.Default != "anywhere" {
		t.Errorf("replace.where: %+v", f)
	}
	if f := field("pad", "width"); f.Kind != "number" || f.Min == nil || *f.Min != 1 || f.Max == nil || *f.Max != 255 {
		t.Errorf("pad.width: %+v", f)
	}
	for name, want := range map[string]string{"ignore_case": "switch false", "occurrence": "value all"} {
		if f := field("replace", name); f.Kind+" "+f.Default != want {
			t.Errorf("replace.%s is a %s that defaults to %q, want %s", name, f.Kind, f.Default, want)
		}
	}
	if f := field("add_date", "at"); f.Default != "start" {
		t.Errorf("add_date.at defaults to %q, want start", f.Default)
	}
	if f := field("replace_list", "pairs"); f.Kind != "pairs" {
		t.Errorf("replace_list.pairs: %+v", f)
	}
}

// A page sends the chain as steps and gets the new names back, with what
// each step changed. The chain it reads later is the one it sent, in the
// form of a config file.
func TestChainAsSteps(t *testing.T) {
	_, server, _, _ := session(t, "IMG_1.jpg", "IMG_2.jpg", "notes.txt")
	var preview Preview
	steps := stepList{
		{"type": "replace", "find": "IMG", "with": "Trip"},
		{"type": "case", "to": "upper", "enabled": false},
		{"type": "numbering", "start": 5, "at": "start"},
	}
	if status := call(t, server, "/api/chain", chainOf(steps), &preview); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if got, want := names(preview), "IMG_1.jpg>5_Trip_1.jpg IMG_2.jpg>6_Trip_2.jpg notes.txt>7_notes.txt"; got != want {
		t.Errorf("names %q, want %q", got, want)
	}
	var changes, types []string
	for _, step := range preview.Steps {
		changes = append(changes, itoa(step.Changes))
		types = append(types, step.Type)
	}
	if got := strings.Join(changes, " "); got != "2 0 3" {
		t.Errorf("each step changed %s names, want 2 0 3", got)
	}
	if got := strings.Join(types, " "); got != "replace case numbering" {
		t.Errorf("types %q", got)
	}
	if !preview.CanRename || len(preview.Problems) != 0 {
		t.Errorf("can rename %v, problems %+v", preview.CanRename, preview.Problems)
	}

	var state struct {
		Chain struct {
			Actions stepList `json:"actions"`
		} `json:"chain"`
		PanelsOK bool `json:"panels_ok"`
	}
	call(t, server, "/api/state", nil, &state)
	sent, _ := json.Marshal(steps)
	kept, _ := json.Marshal(state.Chain.Actions)
	if string(kept) != string(sent) {
		t.Errorf("the chain came back as %s, sent %s", kept, sent)
	}
}

// The engine checks the steps. What it refuses comes back with the place
// in the chain, so the page can mark the step and the field.
func TestStepProblemsPointAtTheStep(t *testing.T) {
	_, server, _, _ := session(t, "a.txt")
	var preview Preview
	call(t, server, "/api/chain", chainOf(stepList{
		{"type": "add_prefix", "text": "x_"},
		{"type": "remove_chars", "count": "many"},
		{"type": "regex", "pattern": "("},
	}), &preview)
	found := map[string]string{}
	for _, p := range preview.Problems {
		if p.Severity == "error" && found[p.Path] == "" {
			found[p.Path] = p.Code
		}
	}
	if found["/actions/1/count"] != "field.type" || found["/actions/2/pattern"] != "regex.invalid" {
		t.Errorf("problems %+v", preview.Problems)
	}
	if preview.CanRename || names(preview) != "a.txt>a.txt" {
		t.Errorf("a chain with errors must change nothing: can rename %v, %s", preview.CanRename, names(preview))
	}
}

// A step that only lacks a value is being filled in: it waits, and the
// other steps go on. Once it has the value it runs.
func TestAStepThatLacksAValueWaits(t *testing.T) {
	_, server, _, _ := session(t, "a.txt")
	var preview Preview
	steps := stepList{
		{"type": "add_prefix", "text": "x_"},
		{"type": "replace"},
		{"type": "crop"},
		{"type": "replace", "enabled": false},
	}
	call(t, server, "/api/chain", chainOf(steps), &preview)
	if names(preview) != "a.txt>x_a.txt" || !preview.CanRename || len(preview.Problems) != 0 {
		t.Fatalf("names %s, can rename %v, problems %+v", names(preview), preview.CanRename, preview.Problems)
	}
	var got []string
	for _, step := range preview.Steps {
		got = append(got, step.Waiting)
	}
	if strings.Join(got, ",") != ",find,before," {
		t.Errorf("waiting for %q, want find and before for the second and third steps only", got)
	}
	if preview.Steps[1].Enabled || preview.Steps[1].Why == "" {
		t.Errorf("a waiting step is off and says why: %+v", preview.Steps[1])
	}

	// It still waits when the page is loaded again, and in the exported
	// chain it is a step that is switched off.
	var state struct {
		Preview Preview `json:"preview"`
	}
	call(t, server, "/api/state", nil, &state)
	if state.Preview.Steps[1].Waiting != "find" {
		t.Errorf("after a reload: %+v", state.Preview.Steps[1])
	}
	var texts map[string]string
	call(t, server, "/api/export", nil, &texts)
	if !strings.Contains(texts["yaml"], "type: crop\n    enabled: false") {
		t.Errorf("exported:\n%s", texts["yaml"])
	}

	steps[1]["find"] = "a"
	steps[1]["with"] = "b"
	var filled Preview
	call(t, server, "/api/chain", chainOf(steps), &filled)
	if names(filled) != "a.txt>x_b.txt" || filled.Steps[1].Waiting != "" || !filled.Steps[1].Enabled {
		t.Errorf("filled in: %s, %+v", names(filled), filled.Steps[1])
	}
}

// Another mode shows the chain that was built as steps, and the steps
// show the chain that panels built.
func TestStepsAndPanelsShareTheChain(t *testing.T) {
	_, server, _, _ := session(t, "a.txt")
	call(t, server, "/api/chain", chainOf(stepList{{"type": "add_prefix", "text": "x_"}}), nil)
	var state State
	call(t, server, "/api/mode", map[string]string{"id": "classic"}, &state)
	if !state.PanelsOK || state.Panels.Add.Prefix != "x_" {
		t.Errorf("the panels show %+v, ok %v", state.Panels.Add, state.PanelsOK)
	}
	state.Panels.Add.Suffix = "_y"
	call(t, server, "/api/panels", panelsRequest{State: state.Panels}, nil)
	var back struct {
		Chain struct {
			Actions stepList `json:"actions"`
		} `json:"chain"`
	}
	call(t, server, "/api/mode", map[string]string{"id": "recipe"}, &back)
	var types []string
	for _, step := range back.Chain.Actions {
		types = append(types, step["type"].(string))
	}
	if got := strings.Join(types, " "); got != "add_prefix add_suffix" {
		t.Errorf("the steps are %q", got)
	}
}

// Whether the Recipe mode shows the folder tree is kept like the rest of
// the layout.
func TestRecipeLayoutIsKept(t *testing.T) {
	app, server, _, stateDir := session(t)
	var kept Layout
	call(t, server, "/api/layout", Layout{RecipeTree: true}, &kept)
	if !kept.RecipeTree || !New(stateDir).Layout().RecipeTree || !app.Layout().RecipeTree {
		t.Errorf("layout %+v", kept)
	}
}
