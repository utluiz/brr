package gui

import (
	"errors"
	"net/http"
	"strings"
	"testing"

	"brr/ai"
	"brr/core"
	"brr/regexlib"
)

type tryRequest struct {
	Pattern    string `json:"pattern"`
	Target     string `json:"target"`
	IgnoreCase bool   `json:"ignore_case"`
}

// shown writes the names a try lists, with what was found between [ and ]
// and what the pattern is not tried on between < and >.
func shown(tried Tried) string {
	parts := make([]string, len(tried.Names))
	for i, name := range tried.Names {
		var b strings.Builder
		if name.Before != "" {
			b.WriteString("<" + name.Before + ">")
		}
		for _, piece := range name.Pieces {
			if piece.Match {
				b.WriteString("[" + piece.Text + "]")
			} else {
				b.WriteString(piece.Text)
			}
		}
		if name.After != "" {
			b.WriteString("<" + name.After + ">")
		}
		parts[i] = b.String()
	}
	return strings.Join(parts, " ")
}

// The editor tries a pattern on the names as a rule would: on the part of
// the name the rule edits, with the names it finds something in first.
func TestThePatternEditorTriesAPatternOnTheNames(t *testing.T) {
	_, server, _, _ := session(t, "IMG_0042.JPG", "notes.txt", "trip 2024-01-05.jpg")
	try := func(pattern, target string, ignoreCase bool) Tried {
		t.Helper()
		var tried Tried
		if status := call(t, server, "/api/regex/try", tryRequest{pattern, target, ignoreCase}, &tried); status != http.StatusOK {
			t.Fatalf("%s: status %d", pattern, status)
		}
		return tried
	}

	tried := try(`\d+`, "name", false)
	if shown(tried) != "IMG_[0042]<.JPG> trip [2024]-[01]-[05]<.jpg> notes<.txt>" || tried.Total != 3 || tried.Found != 2 || tried.Problem != "" || tried.All || tried.Truncated {
		t.Errorf(`\d+ on the names: %s; %+v`, shown(tried), tried)
	}
	// The whole name, without regard to case; and the extension alone.
	if tried = try(`\.jpg$`, "full", true); shown(tried) != "IMG_0042[.JPG] trip 2024-01-05[.jpg] notes.txt" || tried.Found != 2 {
		t.Errorf(`\.jpg$ on the whole names: %s`, shown(tried))
	}
	if tried = try(`\.jpg$`, "full", false); tried.Found != 1 {
		t.Errorf(`\.jpg$ with regard to case finds %d`, tried.Found)
	}
	if tried = try(`^j`, "extension", true); shown(tried) != "<IMG_0042.>[J]PG <trip 2024-01-05.>[j]pg <notes.>txt" {
		t.Errorf(`^j on the extensions: %s`, shown(tried))
	}
	// A match of no characters is a match: it is a piece with no text.
	if tried = try(`^`, "name", false); shown(tried) != "[]IMG_0042<.JPG> []notes<.txt> []trip 2024-01-05<.jpg>" || tried.Found != 3 {
		t.Errorf(`^ on the names: %s`, shown(tried))
	}
	// The capturing groups of the pattern are counted, named ones too: none in one that cannot be read.
	for pattern, want := range map[string]int{`\d+`: 0, `(IMG)_(\d+)`: 2, `(?<year>\d{4})-(?:\d\d)-(\d\d)`: 2, `(\d+`: 0} {
		if tried = try(pattern, "name", false); tried.Groups != want {
			t.Errorf("%s has %d capturing groups, not %d", pattern, tried.Groups, want)
		}
	}
	// Without a pattern the names are listed as they are.
	if tried = try("", "name", false); shown(tried) != "IMG_0042<.JPG> notes<.txt> trip 2024-01-05<.jpg>" || tried.Found != 0 || tried.Problem != "" {
		t.Errorf("no pattern: %s; %+v", shown(tried), tried)
	}
	// A pattern that cannot be read says so in the engine's words, and finds nothing.
	_, problem := core.ReadPattern(`(\d`, false)
	if tried = try(`(\d`, "name", false); problem == nil || tried.Problem != said(*problem) || tried.Problem == "" || tried.Found != 0 ||
		shown(tried) != "IMG_0042<.JPG> notes<.txt> trip 2024-01-05<.jpg>" {
		t.Errorf("a pattern that cannot be read: %q; %s", tried.Problem, shown(tried))
	}

	// With items selected, only they are tried; with none, all are.
	var state State
	call(t, server, "/api/state", nil, &state)
	call(t, server, "/api/select", map[string]any{"op": "set", "ids": []int{1}, "scan": state.Preview.Scan}, nil)
	if tried = try(`\w+`, "name", false); shown(tried) != "[notes]<.txt>" || tried.Total != 1 || tried.All {
		t.Errorf("with one item selected: %s; %+v", shown(tried), tried)
	}
	call(t, server, "/api/select", map[string]any{"op": "none"}, nil)
	if tried = try(`\d+`, "name", false); tried.Total != 3 || !tried.All {
		t.Errorf("with nothing selected: %+v", tried)
	}
}

// More names than the editor lists are counted all the same.
func TestThePatternEditorListsSoManyNames(t *testing.T) {
	var files []string
	for i := 0; i < maxTried+20; i++ {
		files = append(files, "file "+strings.Repeat("x", i%7)+string(rune('a'+i%26))+string(rune('a'+i/26))+".txt")
	}
	_, server, _, _ := session(t, files...)
	var tried Tried
	call(t, server, "/api/regex/try", tryRequest{Pattern: `^file`}, &tried)
	if tried.Total != maxTried+20 || tried.Found != maxTried+20 || len(tried.Names) != maxTried || !tried.Truncated {
		t.Errorf("%d names: %d listed, %d found, truncated %v", tried.Total, len(tried.Names), tried.Found, tried.Truncated)
	}
}

// The library is the program's own: it is searched without the internet,
// and says which collections it is made from.
func TestThePatternEditorSearchesTheLibrary(t *testing.T) {
	_, server, _, _ := session(t, "a.txt")
	var state RegexState
	if status := call(t, server, "/api/regex", nil, &state); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if state.Patterns < 400 || len(state.Sources) < 10 || state.Sources[0].ID != regexlib.Own || state.Online == nil {
		t.Errorf("the library: %d patterns of %d sources; online %v", state.Patterns, len(state.Sources), state.Online)
	}
	for _, source := range state.Sources {
		if source.Name == "" || source.Licence == "" || source.Count == 0 {
			t.Errorf("a source says too little of itself: %+v", source)
		}
	}

	var found struct {
		Entries []LibraryEntry
		Total   int
	}
	call(t, server, "/api/regex/library?q=date+start", nil, &found)
	if len(found.Entries) == 0 || found.Total != len(found.Entries) || found.Entries[0].From != "brr" || found.Entries[0].Pattern == "" {
		t.Errorf("date start: %+v", found)
	}
	call(t, server, "/api/regex/library?q=", nil, &found)
	if len(found.Entries) != maxFound || found.Total != state.Patterns {
		t.Errorf("everything: %d of %d listed", len(found.Entries), found.Total)
	}
	call(t, server, "/api/regex/library?q=email", nil, &found)
	froms := map[string]bool{}
	for _, e := range found.Entries {
		froms[e.From] = true
	}
	if len(froms) < 3 || froms[""] {
		t.Errorf("email comes from %v", froms)
	}
	var none struct{ Entries *[]LibraryEntry }
	call(t, server, "/api/regex/library?q=zzzzqq", nil, &none)
	if none.Entries == nil || len(*none.Entries) != 0 {
		t.Errorf("a search that finds nothing answers %v", none.Entries)
	}
}

type patternAsk struct {
	Text   string `json:"text"`
	Model  string `json:"model"`
	Use    string `json:"use"`
	Target string `json:"target"`
}

// A model writes a pattern from a request: it sees the request and names
// of the folder, and its pattern is one the engine reads. The model is the
// one both dialogs offer first from then on.
func TestAModelWritesAPattern(t *testing.T) {
	app, server, _, stateDir := session(t, "trip 2024.jpg", "notes 1999.txt")
	model := standIn(`{"pattern":"\\d{4}","explanation":"Four digits in a row."}`)
	other := &ai.Scripted{ID: "other", Name: "Other", Answers: []string{`{"pattern":"x"}`}}
	app.Models = []ai.Provider{other, model}

	var got WrittenPattern
	if status := call(t, server, "/api/regex/suggest", patternAsk{"the year", "stand-in", "replace", "name"}, &got); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if got != (WrittenPattern{Pattern: `\d{4}`, Says: "Four digits in a row.", Attempts: 1, Model: "Stand-in"}) {
		t.Errorf("the pattern: %+v", got)
	}
	asked := model.Asked()
	if len(asked) != 1 {
		t.Fatalf("the model was asked %d times", len(asked))
	}
	last := asked[0].Messages[len(asked[0].Messages)-1].Content
	for _, want := range []string{"the year", "trip 2024.jpg", "notes 1999.txt"} {
		if !strings.Contains(last, want) {
			t.Errorf("the model did not see %q: %s", want, last)
		}
	}
	var picker AssistState
	call(t, server, "/api/assist", nil, &picker)
	if picker.Model != "stand-in" || New(stateDir).settings.Assist != "stand-in" {
		t.Errorf("the model offered first is %s, and kept is %s", picker.Model, New(stateDir).settings.Assist)
	}

	var refused struct{ Error string }
	if status := call(t, server, "/api/regex/suggest", patternAsk{"  ", "stand-in", "", ""}, &refused); status != http.StatusBadRequest || refused.Error != "Say first what the pattern should find." {
		t.Errorf("an empty request: status %d, %q", status, refused.Error)
	}
	if status := call(t, server, "/api/regex/suggest", patternAsk{"the year", "nobody", "", ""}, &refused); status != http.StatusBadRequest {
		t.Errorf("a model that is not there: status %d, %q", status, refused.Error)
	}
}

// What a model answers is used only if it is a pattern the engine reads:
// the model gets its answer back once, and then the dialog says why not.
func TestAPatternThatAModelGetsWrong(t *testing.T) {
	app, server, _, _ := session(t, "a1.txt")
	_, problem := core.ReadPattern(`(\d`, false)
	if problem == nil {
		t.Fatal(`(\d is read`)
	}
	unread := standIn(`{"pattern":"(\\d","explanation":"x"}`, `{"pattern":"(\\d","explanation":"x"}`)
	app.Models = []ai.Provider{unread}
	var refused struct{ Error string }
	want := "The model wrote a pattern that cannot be used: " + strings.TrimSuffix(said(*problem), ".") + ". Say it another way, or try another model."
	if status := call(t, server, "/api/regex/suggest", patternAsk{"a digit", "stand-in", "replace", "name"}, &refused); status != http.StatusUnprocessableEntity || refused.Error != want {
		t.Errorf("a pattern that is not read: status %d, %q, want %q", status, refused.Error, want)
	}
	if asked := unread.Asked(); len(asked) != 2 {
		t.Errorf("the model was asked %d times", len(asked))
	}

	app.Models = []ai.Provider{standIn("I cannot help with that.", "Sorry.")}
	if status := call(t, server, "/api/regex/suggest", patternAsk{"a digit", "stand-in", "replace", "name"}, &refused); status != http.StatusUnprocessableEntity ||
		refused.Error != "The model's answer held no pattern. Say it another way, or try another model." {
		t.Errorf("an answer that is no pattern: status %d, %q", status, refused.Error)
	}

	// A second answer that works is the one taken.
	app.Models = []ai.Provider{standIn(`{"pattern":"(\\d","explanation":"x"}`, `{"pattern":"\\d","explanation":"A digit."}`)}
	var got WrittenPattern
	if status := call(t, server, "/api/regex/suggest", patternAsk{"a digit", "stand-in", "replace", "name"}, &got); status != http.StatusOK || got.Pattern != `\d` || got.Attempts != 2 {
		t.Errorf("the second answer: status %d, %+v", status, got)
	}
}

// A service that is not ready is asked nothing; a model that works can be
// stopped as in the other dialog.
func TestAPatternIsAskedOnlyOfAModelThatIsReady(t *testing.T) {
	noKeysAround(t)
	app, server, _, _ := session(t, "a.txt")
	w := &wire{}
	app.Models = ai.Remote(w.send, memory{})
	var refused struct{ Error string }
	if status := call(t, server, "/api/regex/suggest", patternAsk{"a digit", "groq", "replace", "name"}, &refused); status != http.StatusConflict || refused.Error != "This model needs a key first." {
		t.Errorf("without a key: status %d, %q", status, refused.Error)
	}
	if asked := w.requests(); len(asked) != 0 {
		t.Errorf("the service was asked: %v", asked)
	}
}

// "Charges may apply" is for a model that is asked over the internet, and
// comes with what a request takes: measured on the prompts themselves.
func TestAServiceSaysThatChargesMayApply(t *testing.T) {
	noKeysAround(t)
	app, server, _, _ := session(t, "a.txt")
	w := &wire{}
	app.Models = append([]ai.Provider{standIn()}, ai.Remote(w.send, memory{})...)
	var picker AssistState
	call(t, server, "/api/assist", nil, &picker)
	if local := entry(t, picker, "stand-in"); local.Service != nil {
		t.Errorf("a model on this computer is a service: %+v", local.Service)
	}
	groq := entry(t, picker, "groq").Service
	if !groq.Charges || groq.Usage == nil {
		t.Fatalf("Groq: %+v", groq)
	}
	for name, usage := range map[string]ai.Usage{"rules": groq.Usage.Rules, "pattern": groq.Usage.Pattern} {
		if usage.BuiltIn < 500 || usage.BuiltIn > 20000 || usage.Request < 50 || usage.Request > 1000 || usage.Answer < 10 || usage.Answer > 1000 {
			t.Errorf("what a request for %s takes: %+v", name, usage)
		}
	}
	if groq.Usage.Rules != ai.RulesUsage(ai.Find(app.Models, "groq")) || groq.Usage.Pattern != ai.PatternUsage() {
		t.Errorf("the usage is not the one measured: %+v", groq.Usage)
	}
	if groq.Usage.Pattern.BuiltIn >= groq.Usage.Rules.BuiltIn {
		t.Errorf("a pattern takes more than rules: %+v", groq.Usage)
	}

	// A server of the user's own: one on this computer costs nothing, one elsewhere may.
	if own := entry(t, picker, "server").Service; own.Charges || own.Usage != nil {
		t.Errorf("a server that is not set: %+v", own)
	}
	for address, charges := range map[string]bool{
		"http://localhost:11434/v1": false, "http://127.0.0.1:1234/v1": false, "http://[::1]:8080/v1": false, "https://models.example.com/v1": true,
	} {
		var now AssistState // a new one: decoding into the last one keeps what this answer leaves out
		if status := call(t, server, "/api/assist/choose", chosen{"server", "llama3", address}, &now); status != http.StatusOK {
			t.Fatalf("%s: status %d", address, status)
		}
		if own := entry(t, now, "server").Service; own.Charges != charges || (own.Usage != nil) != charges {
			t.Errorf("%s: charges %v, usage %v", address, own.Charges, own.Usage)
		}
	}
}

// A library on the internet is searched on its own page: the app opens it
// in the browser with the words in its address, and asks the library
// nothing. Where no page can be opened there is no library to offer.
func TestALibraryOnTheInternetOpensInTheBrowser(t *testing.T) {
	app, server, _, _ := session(t, "notes.txt")
	var opened []string
	app.OpenURL = func(address string) error { opened = append(opened, address); return nil }

	var state RegexState
	if status := call(t, server, "/api/regex", nil, &state); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	var listed []string
	for _, library := range state.Online {
		listed = append(listed, library.ID+" "+library.Host)
		if library.Name == "" || len(strings.Fields(library.About)) < 5 {
			t.Errorf("%s says too little of itself: %+v", library.ID, library)
		}
	}
	if got := strings.Join(listed, ", "); got != "regex101 regex101.com, regexlib regexlib.com, ihateregex ihateregex.io" {
		t.Errorf("the libraries: %s", got)
	}

	open := func(library, query string) (int, map[string]string) {
		t.Helper()
		var reply map[string]string
		status := call(t, server, "/api/regex/online/open", map[string]string{"library": library, "query": query}, &reply)
		return status, reply
	}
	for _, c := range []struct{ library, query, want string }{
		{"regex101", "  date &  time ", "https://regex101.com/library?search=date+%26+time"},
		{"regex101", "", "https://regex101.com/library"},
		{"regexlib", "año", "https://regexlib.com/Search.aspx?c=-1&m=-1&ps=20&k=a%C3%B1o"},
		{"ihateregex", "ip#x", "https://ihateregex.io/?q=ip%23x"},
	} {
		status, reply := open(c.library, c.query)
		if status != http.StatusOK || reply["opened"] != c.want || len(opened) == 0 || opened[len(opened)-1] != c.want {
			t.Errorf("%s, %q: status %d, %v; the browser was asked for %v", c.library, c.query, status, reply, opened)
		}
	}
	// Every address goes to the host the tab names.
	for _, address := range opened {
		ok := false
		for _, library := range state.Online {
			ok = ok || strings.HasPrefix(address, "https://"+library.Host+"/")
		}
		if !ok {
			t.Errorf("%s is not at a library's host", address)
		}
	}

	asked := len(opened)
	if status, reply := open("elsewhere", "date"); status != http.StatusBadRequest || reply["error"] == "" || len(opened) != asked {
		t.Errorf("a library that is not listed: status %d, %v; the browser was asked %d times", status, reply, len(opened)-asked)
	}
	app.OpenURL = func(string) error { return errors.New("no browser is set up") }
	if status, reply := open("regex101", "date"); status != http.StatusInternalServerError || !strings.Contains(reply["error"], "no browser is set up") {
		t.Errorf("a page that does not open: status %d, %v", status, reply)
	}

	app.OpenURL = nil
	state = RegexState{}
	if status := call(t, server, "/api/regex", nil, &state); status != http.StatusOK || state.Online == nil || len(state.Online) != 0 {
		t.Errorf("without a browser: status %d, the libraries %+v", status, state.Online)
	}
	if status, _ := open("regex101", "date"); status != http.StatusBadRequest {
		t.Errorf("without a browser a page is asked for: status %d", status)
	}
}
