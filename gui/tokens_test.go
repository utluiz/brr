package gui

import (
	"io/fs"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"brr/core"
)

// A page completes {tokens} from what the state says: the engine's tokens,
// and the controls of the panels whose text reads them. The pages have no
// list of either.
func TestTokenHelp(t *testing.T) {
	_, server, _, _ := session(t)
	var state State
	if status := call(t, server, "/api/state", nil, &state); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}

	if len(state.Tokens) != tokensWithoutReader() {
		t.Fatalf("%d tokens, the engine has %d", len(state.Tokens), tokensWithoutReader())
	}
	byName := map[string]TokenSpec{}
	for _, token := range state.Tokens {
		byName[token.Name] = token
		if token.Group == "" || token.Help == "" {
			t.Errorf("{%s} has no group or no help: %+v", token.Name, token)
		}
	}
	if got := byName["counter"]; got.Group != "Counting" || got.Option == "" || got.OptionKind != "" {
		t.Errorf("{counter}: %+v", got)
	}
	if got := byName["created"]; got.Group != "Dates" || got.OptionKind != core.OptionDate {
		t.Errorf("{created}: %+v", got)
	}
	if got := byName["audio.title"]; got.Group != "Song tags" {
		t.Errorf("{audio.title}: %+v", got)
	}
	// The ways to keep part of a text come with the token, and a page lists
	// {column} only after the step that gives it a value.
	if got := byName["name"]; len(got.Examples) < 4 || got.Examples[1].Value != "-3" || got.Examples[1].Help == "" {
		t.Errorf("{name}: %+v", got)
	}
	if got := byName["random.number"]; got.Group != byName["random.string"].Group || got.Group != "Random" || got.After != "" {
		t.Errorf("{random.number}: %+v", got)
	}
	if got := byName["column"]; got.After != "names_from_list" || got.Group != "List file" {
		t.Errorf("{column}: %+v", got)
	}
	// The date formats a page offers after {date: are ones the token takes.
	for _, group := range state.DateFormats {
		for _, f := range group.Formats {
			if strings.ContainsAny(f.Format, "{}|") {
				t.Errorf("the date format %q cannot be the option of a token", f.Format)
			}
		}
	}

	if when, ok := state.TokenFields["name.text"]; !ok || when != "" {
		t.Errorf("name.text: %q, listed: %v", when, ok)
	}
	if when := state.TokenFields["regex.match"]; when != "regex.simple" {
		t.Errorf("regex.match reads tokens when %q is on, want regex.simple", when)
	}
	if _, ok := state.TokenFields["date.format"]; ok {
		t.Error("date.format is listed, and reads no tokens")
	}

	// Every mode loads the script that completes them, and in the modes
	// with panels each of the controls, and the switch it waits for, is there.
	pages := Frontend()
	for _, mode := range Modes {
		page, err := fs.ReadFile(pages, "modes/"+mode.ID+"/index.html")
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(page), `<script src="/tokens.js"></script>`) {
			t.Errorf("%s does not load /tokens.js", mode.ID)
		}
		if mode.Projection != "panels" {
			continue
		}
		for control, when := range state.TokenFields {
			if !regexp.MustCompile(`<input type="text"[^>]* data-field="` + regexp.QuoteMeta(control) + `"`).Match(page) {
				t.Errorf("%s has no text field %s", mode.ID, control)
			}
			if when != "" && !regexp.MustCompile(`<input type="checkbox"[^>]* data-field="`+regexp.QuoteMeta(when)+`"`).Match(page) {
				t.Errorf("%s has no switch %s", mode.ID, when)
			}
		}
	}
	if _, err := fs.Stat(pages, "tokens.js"); err != nil {
		t.Error(err)
	}
}
