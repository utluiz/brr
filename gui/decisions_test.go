package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"brr/core"
	"brr/panels"
)

// The edge cases of the app in docs/reference/audit.md, one test each. G1,
// C3 and the like only number the cases.

// G1. The chain cannot say a filter that is switched off. The settings
// keep what the Filters panel held, and it comes back, still off.
func TestFiltersSwitchedOffKeepTheirValues(t *testing.T) {
	_, server, _, stateDir := session(t, "a.txt", "b.md")
	state := panels.Default()
	state.Add.Prefix = "x_"
	state.Filters = panels.Filters{On: false, Mask: "*.txt", Exclude: "z*", Kind: "files", Hidden: true, Subfolders: true, Group: true}
	var p Preview
	call(t, server, "/api/panels", panelsRequest{State: state}, &p)
	if p.Total != 2 {
		t.Errorf("a filter that is off hides items: %d of 2 are listed", p.Total)
	}
	var s State
	call(t, server, "/api/state", nil, &s)
	if !s.PanelsOK || s.Panels.Filters != state.Filters {
		t.Errorf("the next read: panels ok %v, filters %+v", s.PanelsOK, s.Panels.Filters)
	}
	// The next run.
	call(t, New(stateDir).Handler(Frontend()), "/api/state", nil, &s)
	if !s.PanelsOK || s.Panels.Filters != state.Filters || s.Panels.Add.Prefix != "x_" || s.Preview.Total != 2 {
		t.Errorf("the next run: panels ok %v, filters %+v, %d items", s.PanelsOK, s.Panels.Filters, s.Preview.Total)
	}
	// Another mode edits a step: the panel is still what it was.
	call(t, server, "/api/mode", map[string]string{"id": "recipe"}, nil)
	call(t, server, "/api/chain", chainOf(stepList{{"type": "add_prefix", "text": "y_"}}), nil)
	call(t, server, "/api/mode", map[string]string{"id": "classic"}, &s)
	if s.Panels.Filters != state.Filters || s.Panels.Add.Prefix != "y_" {
		t.Errorf("after another mode: filters %+v, prefix %q", s.Panels.Filters, s.Panels.Add.Prefix)
	}

	// Switched on, the filter is in the chain, and nothing is kept beside it.
	state.Filters.On = true
	call(t, server, "/api/panels", panelsRequest{State: state}, &p)
	call(t, server, "/api/state", nil, &s)
	if p.Total != 1 || s.Panels.Filters != state.Filters || New(stateDir).settings.Filters != nil {
		t.Errorf("switched on: %d items, filters %+v, kept %+v", p.Total, s.Panels.Filters, New(stateDir).settings.Filters)
	}
	// Off with nothing set, there is nothing to keep: it comes back on, as the other panels do.
	state.Filters = panels.Default().Filters
	state.Filters.On = false
	call(t, server, "/api/panels", panelsRequest{State: state}, nil)
	if call(t, server, "/api/state", nil, &s); s.Panels.Filters != panels.Default().Filters {
		t.Errorf("off and unset: %+v", s.Panels.Filters)
	}
	// Reset All resets this panel too.
	state.Filters = panels.Filters{On: false, Mask: "*.txt", Kind: core.KindBoth}
	call(t, server, "/api/panels", panelsRequest{State: state}, nil)
	if call(t, server, "/api/reset", struct{}{}, &s); s.Panels.Filters != panels.Default().Filters {
		t.Errorf("after Reset All: %+v", s.Panels.Filters)
	}
}

// G2. Rules that this run cannot read are not replaced for good by the
// first edit: the file is kept beside the new one.
func TestRulesThatCannotBeReadAreKept(t *testing.T) {
	prefix := func(t *testing.T, server http.Handler, text string) {
		state := panels.Default()
		state.Add.Prefix = text
		call(t, server, "/api/panels", panelsRequest{State: state}, nil)
	}
	for name, content := range map[string]string{
		"broken": `{"version": 1, "actions": [`,
		"later":  `{"version": 2, "actions": [{"type": "case", "to": "upper"}]}`,
		"odd":    `{"version": 1, "actions": [{"type": "no_such_action"}]}`,
	} {
		stateDir := t.TempDir()
		rules := filepath.Join(stateDir, "rules.json")
		must(t, os.WriteFile(rules, []byte(content), 0o644))
		app := New(stateDir)
		app.Open(t.TempDir())
		server := app.Handler(Frontend())
		// A run that only looks leaves the file alone.
		call(t, server, "/api/state", nil, nil)
		if now, _ := os.ReadFile(rules); string(now) != content || files(t, stateDir) != "rules.json settings.json" {
			t.Errorf("%s: before any edit the state folder holds %s, rules.json %s", name, files(t, stateDir), now)
		}
		prefix(t, server, "x_")
		kept, _ := os.ReadFile(rules + ".bak")
		if now, _ := os.ReadFile(rules); string(kept) != content || !strings.Contains(string(now), "x_") {
			t.Errorf("%s: after the first edit rules.json.bak holds %q, want %q; rules.json %s", name, kept, content, now)
		}
		// The copy is of the file that could not be read, not of the rules written since.
		prefix(t, server, "y_")
		if kept, _ := os.ReadFile(rules + ".bak"); string(kept) != content {
			t.Errorf("%s: after the second edit rules.json.bak holds %q", name, kept)
		}
	}
	// Rules that read are simply replaced.
	_, server, _, stateDir := session(t, "a.txt")
	prefix(t, server, "x_")
	prefix(t, server, "y_")
	prefix(t, New(stateDir).Handler(Frontend()), "z_")
	if got := files(t, stateDir); got != "rules.json settings.json" {
		t.Errorf("rules that read left %s", got)
	}
}

// G3. Text that holds no rules is not a chain to import: the rules stay.
func TestImportOfNoRulesIsRefused(t *testing.T) {
	_, server, _, stateDir := session(t, "a.txt")
	state := panels.Default()
	state.Add.Prefix = "x_"
	call(t, server, "/api/panels", panelsRequest{State: state}, nil)
	for _, text := range []string{"", "  \n", "{}", "brr", "brr a.txt", "version: 1", "actions: []"} {
		var refused struct{ Error string }
		status := call(t, server, "/api/import", map[string]string{"text": text}, &refused)
		var s State
		call(t, server, "/api/state", nil, &s)
		if status != http.StatusUnprocessableEntity || refused.Error == "" || len(s.Preview.Steps) != 1 || s.Panels.Add.Prefix != "x_" {
			t.Errorf("import of %q: status %d, message %q, %d steps left", text, status, refused.Error, len(s.Preview.Steps))
		}
	}
	if rules, _ := os.ReadFile(filepath.Join(stateDir, "rules.json")); !strings.Contains(string(rules), "add_prefix") {
		t.Errorf("rules.json is now %s", rules)
	}
	// A filter alone is a rule.
	var s State
	if status := call(t, server, "/api/import", map[string]string{"text": "select:\n  include: '*.txt'\n"}, &s); status != http.StatusOK || s.Panels.Filters.Mask != "*.txt" || len(s.Preview.Steps) != 0 {
		t.Errorf("import of a filter: status %d, mask %q, %d steps", status, s.Panels.Filters.Mask, len(s.Preview.Steps))
	}
}

// G4. The pages in a browser (--serve) answer only the browser that was
// given the token of the run.
func TestServeNeedsTheToken(t *testing.T) {
	_, window, _, _ := session(t, "a.txt")
	token := NewToken()
	if len(token) < 20 || token == NewToken() {
		t.Fatalf("the token %q is short, or the same every time", token)
	}
	server := WithToken(token, window)
	ask := func(server http.Handler, method, path string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader("{}"))
		for _, cookie := range cookies {
			request.AddCookie(cookie)
		}
		response := httptest.NewRecorder()
		server.ServeHTTP(response, request)
		return response
	}
	for _, path := range []string{"/", "/api/state", "/shell.js", "/?token=", "/?token=wrong", "/api/state?token=" + token[1:]} {
		if response := ask(server, "GET", path); response.Code != http.StatusForbidden || len(response.Result().Cookies()) != 0 {
			t.Errorf("GET %s without the token: status %d, cookies %v", path, response.Code, response.Result().Cookies())
		}
	}
	wrong := &http.Cookie{Name: tokenCookie, Value: "wrong"}
	for _, path := range []string{"/api/reset", "/api/menu"} {
		if response := ask(server, "POST", path); response.Code != http.StatusForbidden {
			t.Errorf("POST %s without the cookie: status %d", path, response.Code)
		}
		if response := ask(server, "POST", path, wrong); response.Code != http.StatusForbidden {
			t.Errorf("POST %s with another cookie: status %d", path, response.Code)
		}
	}

	// The address that was printed: a cookie no script reads and no other
	// site sends, and a page that moves on to "/" without the token.
	response := ask(server, "GET", "/?token="+token)
	cookies := response.Result().Cookies()
	if response.Code != http.StatusOK || len(cookies) != 1 {
		t.Fatalf("GET /?token=…: status %d, cookies %v", response.Code, cookies)
	}
	if c := cookies[0]; c.Value != token || !c.HttpOnly || c.SameSite != http.SameSiteStrictMode || c.Path != "/" {
		t.Errorf("the cookie: %+v", c)
	}
	if body := response.Body.String(); !strings.Contains(body, `location.replace("/")`) || strings.Contains(body, token) {
		t.Errorf("the page does not move on to /, or names the token: %s", body)
	}
	for _, path := range []string{"/", "/api/state", "/shell.js"} {
		if response := ask(server, "GET", path, cookies[0]); response.Code != http.StatusOK {
			t.Errorf("GET %s with the cookie: status %d", path, response.Code)
		}
	}
	if response := ask(server, "POST", "/api/reset", cookies[0]); response.Code != http.StatusOK {
		t.Errorf("POST /api/reset with the cookie: status %d", response.Code)
	}

	// No token at all is never the right one. The window has no such gate.
	if response := ask(WithToken("", window), "GET", "/?token="); response.Code != http.StatusForbidden {
		t.Errorf("an empty token opens the pages: status %d", response.Code)
	}
	if response := ask(window, "GET", "/api/state"); response.Code != http.StatusOK {
		t.Errorf("the window's own handler: status %d", response.Code)
	}
}

// G4. The menu of a folder is shown for a full path to a folder that is
// there, and for nothing else a page may send.
func TestMenuOfAFolderThatIsNotThere(t *testing.T) {
	app, server, dir, _ := session(t, "a.txt", "sub/")
	shown := make(chan MenuRequest, 8)
	app.Menu = func(req MenuRequest) { shown <- req }
	t.Chdir(dir)
	for _, path := range []string{"sub", "./sub", filepath.Join(dir, "a.txt"), filepath.Join(dir, "gone"), "~"} {
		var refused struct{ Error string }
		if status := call(t, server, "/api/menu", map[string]any{"kind": "folder", "path": path}, &refused); status != http.StatusUnprocessableEntity || refused.Error == "" {
			t.Errorf("the menu of %q: status %d, message %q", path, status, refused.Error)
		}
	}
	sub := filepath.Join(dir, "sub")
	if status := call(t, server, "/api/menu", map[string]any{"kind": "folder", "path": sub}, nil); status != http.StatusOK {
		t.Fatalf("the menu of %s: status %d", sub, status)
	}
	// The one menu that was shown is that of the folder.
	if req := <-shown; len(req.Paths) != 1 || req.Paths[0] != sub || len(shown) != 0 {
		t.Errorf("shown: %+v, and %d more", req, len(shown))
	}
}

// G6. Selected items that a filter hides leave the selection, and the
// answer that found them gone says how many.
func TestSelectedItemsHiddenByAFilterAreCounted(t *testing.T) {
	_, server, dir, _ := session(t, "a.txt", "b.txt", "c.md", "d.md", "sub/")
	state := panels.Default()
	var p Preview
	call(t, server, "/api/panels", panelsRequest{State: state}, &p)
	if p.Selected != 5 || p.Dropped != 0 {
		t.Fatalf("at the start: %d selected, %d dropped", p.Selected, p.Dropped)
	}
	state.Filters.Mask = "*.txt"
	call(t, server, "/api/panels", panelsRequest{State: state}, &p)
	if p.Selected != 2 || p.Dropped != 3 || p.Total != 2 {
		t.Errorf("with the filter: %d selected of %d, %d dropped; want 2 of 2, and 3", p.Selected, p.Total, p.Dropped)
	}
	// It is said once, and the items do not come back with the filter gone.
	if call(t, server, "/api/preview", map[string]bool{}, &p); p.Dropped != 0 {
		t.Errorf("the next answer: %d dropped", p.Dropped)
	}
	state.Filters.Mask = ""
	if call(t, server, "/api/panels", panelsRequest{State: state}, &p); p.Selected != 2 || p.Dropped != 0 || p.Total != 5 {
		t.Errorf("without the filter: %d selected of %d, %d dropped", p.Selected, p.Total, p.Dropped)
	}
	// An item that is deleted is gone from the list too.
	os.Remove(filepath.Join(dir, "a.txt"))
	if call(t, server, "/api/preview", map[string]bool{"rescan": true}, &p); p.Selected != 1 || p.Dropped != 1 {
		t.Errorf("after a file was deleted: %d selected, %d dropped", p.Selected, p.Dropped)
	}
	// Another folder has a selection of its own: nothing was dropped from it.
	if call(t, server, "/api/open", map[string]string{"path": filepath.Join(dir, "sub")}, &p); p.Selected != 0 || p.Dropped != 0 {
		t.Errorf("another folder: %d selected, %d dropped", p.Selected, p.Dropped)
	}
}

// G8. A step that Recipe added and nobody filled in yet does nothing: the
// panels show the rest of the chain, and are not read-only for it.
func TestUnfilledStepsAreSkippedByThePanels(t *testing.T) {
	_, server, _, _ := session(t, "a.txt")
	actions := func(s State) int {
		var chain struct{ Actions []json.RawMessage }
		must(t, json.Unmarshal(s.Chain, &chain))
		return len(chain.Actions)
	}
	call(t, server, "/api/mode", map[string]string{"id": "recipe"}, nil)
	call(t, server, "/api/chain", chainOf(stepList{{"type": "replace"}, {"type": "add_prefix", "text": "x_"}, {"type": "add_suffix", "enabled": false}}), nil)
	var s State
	call(t, server, "/api/mode", map[string]string{"id": "classic"}, &s)
	want := panels.Default()
	want.Add.Prefix = "x_"
	if !s.PanelsOK || s.Panels != want || names(s.Preview) != "a.txt>x_a.txt" {
		t.Fatalf("panels ok %v, add %+v, replace %+v; the list: %s", s.PanelsOK, s.Panels.Add, s.Panels.Replace, names(s.Preview))
	}
	// The steps are all still there, and the one that a panel shows leads to its panel.
	if steps := s.Preview.Steps; len(steps) != 3 || steps[0].Panel != "" || steps[1].Panel != "add" || steps[2].Panel != "" {
		t.Errorf("the steps: %+v", s.Preview.Steps)
	}
	if call(t, server, "/api/mode", map[string]string{"id": "recipe"}, &s); actions(s) != 3 || s.Preview.Steps[0].Waiting != "find" {
		t.Errorf("back in Recipe: %d steps: %+v", actions(s), s.Preview.Steps)
	}

	// A problem of a step that is filled in is still shown at its control.
	call(t, server, "/api/chain", chainOf(stepList{{"type": "replace"}, {"type": "regex", "pattern": "("}}), nil)
	call(t, server, "/api/mode", map[string]string{"id": "classic"}, &s)
	if !s.PanelsOK || s.Panels.Regex.Match != "(" || len(s.Preview.Problems) != 1 || s.Preview.Problems[0].Field != "regex.match" {
		t.Errorf("panels ok %v, match %q, problems %+v", s.PanelsOK, s.Panels.Regex.Match, s.Preview.Problems)
	}
	// A chain that the panels cannot show for another reason is still read-only.
	call(t, server, "/api/mode", map[string]string{"id": "recipe"}, nil)
	call(t, server, "/api/chain", chainOf(stepList{{"type": "replace"}, {"type": "swap", "separator": "-"}}), nil)
	if call(t, server, "/api/mode", map[string]string{"id": "classic"}, &s); s.PanelsOK {
		t.Errorf("a step without a panel is shown as %+v", s.Panels)
	}
}

// G9. A recipe's name has 100 characters at most, and a name that is too
// long is refused in plain words, not the system's.
func TestRecipeNameLength(t *testing.T) {
	_, server, _, stateDir := session(t)
	dir := filepath.Join(stateDir, "recipes")
	one := chainOf(stepList{{"type": "add_prefix", "text": "a"}}).Chain
	var list recipeList
	fits := strings.Repeat("a", 100)
	if status := call(t, server, "/api/recipes/save", saveRequest{fits, one}, &list); status != http.StatusOK || list.Name != fits {
		t.Fatalf("a name of 100 characters: status %d, %s", status, list.Error)
	}
	for _, name := range []string{strings.Repeat("a", 101), strings.Repeat("a", 247), strings.Repeat("a", 250), strings.Repeat("名", 101)} {
		list = recipeList{}
		status := call(t, server, "/api/recipes/save", saveRequest{name, one}, &list)
		if status != http.StatusUnprocessableEntity || list.Error == "" || strings.Contains(list.Error, stateDir) || strings.Contains(list.Error, name) {
			t.Errorf("a name of %d characters, %d bytes: status %d, message %q", len([]rune(name)), len(name), status, list.Error)
		}
	}
	if got := files(t, dir); got != fits+".yaml" {
		t.Errorf("the files: %s", got)
	}
}

// C3. A command has no words for an action that this version does not
// know. The export says so and writes none; a config file keeps it whole.
func TestExportToACommandRefusesWhatItCannotSay(t *testing.T) {
	_, server, _, _ := session(t, "a.txt")
	later := "actions:\n  - type: fly\n    speed: 3\n  - type: add_prefix\n    text: x_\n"
	if status := call(t, server, "/api/import", map[string]string{"text": later}, nil); status != http.StatusOK {
		t.Fatalf("import: status %d", status)
	}
	var texts map[string]string
	call(t, server, "/api/export", nil, &texts)
	if texts["sh"] != "" || texts["powershell"] != "" || !strings.Contains(texts["problem"], "fly") || !strings.Contains(texts["problem"], "YAML") {
		t.Errorf("as a command: sh %q, powershell %q, problem %q", texts["sh"], texts["powershell"], texts["problem"])
	}
	if !strings.Contains(texts["yaml"], "type: fly") || !strings.Contains(texts["yaml"], "speed: 3") || !strings.Contains(texts["json"], `"speed": 3`) {
		t.Errorf("as a config file the action is not whole:\n%s\n%s", texts["yaml"], texts["json"])
	}
	// Rules that a command can say are written as one, with no complaint.
	call(t, server, "/api/reset", struct{}{}, nil)
	state := panels.Default()
	state.Add.Prefix = "x_"
	call(t, server, "/api/panels", panelsRequest{State: state}, nil)
	texts = nil
	call(t, server, "/api/export", nil, &texts)
	if _, refused := texts["problem"]; refused || texts["sh"] != "brr --add-prefix x_" || texts["powershell"] != "brr --add-prefix x_" {
		t.Errorf("rules a command can say: %q", texts)
	}
}

// song puts a song of the engine's test files in a folder.
func song(t *testing.T, dir, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "core", "testdata", "audio", name))
	if err == nil {
		err = os.WriteFile(filepath.Join(dir, name), data, 0o644)
	}
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// tagsRead names the items of the list whose tags are there.
func tagsRead(app *App) string {
	var out []string
	for _, file := range app.input.Files {
		if file.Audio != nil {
			out = append(out, file.Name)
		}
	}
	return strings.Join(out, " ")
}

// D3. The tags of a song are kept by path, size and date: a new reading
// of the folder does not open the file again, unless it changed, and the
// tags follow the file through a rename and its undo.
func TestSongTagsAreKeptBetweenScans(t *testing.T) {
	_, server, dir, _ := session(t)
	data := song(t, dir, "lame-v1.mp3")
	path := filepath.Join(dir, "lame-v1.mp3")
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	// put writes the song with another artist in its tags, pad bytes longer, dated when.
	put := func(artist string, pad int, when time.Time) {
		t.Helper()
		changed := append(make([]byte, pad), bytes.Replace(data, []byte("Miles Davis"), []byte(artist), 1)...)
		if err := os.WriteFile(path, changed, 0o644); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(path, when, when); err != nil {
			t.Fatal(err)
		}
	}
	state := panels.Default()
	state.Name.Mode, state.Name.Text = "fixed", "{audio.artist}"
	var p Preview
	call(t, server, "/api/preview", map[string]bool{"rescan": true}, &p)
	call(t, server, "/api/select", selectRequest{Op: "all"}, &p)
	call(t, server, "/api/panels", panelsRequest{State: state}, &p)
	if names(p) != "lame-v1.mp3>Miles Davis.mp3" {
		t.Fatalf("at the start: %s", names(p))
	}

	// The file is opened again only if the names show what it holds now.
	// A new reading of the folder, as for another filter: the same size and
	// date, so the file is not opened.
	put("Miles Xavis", 0, info.ModTime())
	state.Filters.Hidden = true
	scan := p.Scan
	call(t, server, "/api/panels", panelsRequest{State: state}, &p)
	if p.Scan == scan || names(p) != "lame-v1.mp3>Miles Davis.mp3" {
		t.Errorf("after another reading of the folder (%d, then %d): %s", scan, p.Scan, names(p))
	}
	// A rename, and its undo: the tags go with the file.
	var done struct{ Preview Preview }
	call(t, server, "/api/rename", map[string]int{"revision": p.Revision}, &done)
	if onDisk(t, dir) != "Miles Davis.mp3" || names(done.Preview) != "Miles Davis.mp3>Miles Davis.mp3" {
		t.Errorf("after the rename: on disk %s, the list %s", onDisk(t, dir), names(done.Preview))
	}
	call(t, server, "/api/undo", map[string]bool{}, &done)
	if names(done.Preview) != "lame-v1.mp3>Miles Davis.mp3" {
		t.Errorf("after the undo: %s", names(done.Preview))
	}

	// Another date, or another size: the file is read again.
	put("Miles Yavis", 0, info.ModTime().Add(time.Hour))
	state.Filters.Hidden = false
	if call(t, server, "/api/panels", panelsRequest{State: state}, &p); names(p) != "lame-v1.mp3>Miles Yavis.mp3" {
		t.Errorf("after the date changed: %s", names(p))
	}
	put("Miles Zavis", 1, info.ModTime().Add(time.Hour))
	state.Filters.Hidden = true
	if call(t, server, "/api/panels", panelsRequest{State: state}, &p); names(p) != "lame-v1.mp3>Miles Zavis.mp3" {
		t.Errorf("after the size changed: %s", names(p))
	}
	// Refresh reads every song again, whatever its size and date say.
	put("Miles Wavis", 1, info.ModTime().Add(time.Hour))
	if call(t, server, "/api/preview", map[string]bool{"rescan": true}, &p); names(p) != "lame-v1.mp3>Miles Wavis.mp3" {
		t.Errorf("after Refresh: %s", names(p))
	}
}

// D4. A glimpse reads the tags of the selected songs only, and of none
// when nothing is selected: it must not open every song of a folder.
func TestGlimpseReadsTheSelectedSongsOnly(t *testing.T) {
	app, server, dir, _ := session(t, "notes.txt")
	song(t, dir, "ffmpeg-v23.mp3")
	song(t, dir, "lame-v1.mp3")
	var p Preview
	call(t, server, "/api/preview", map[string]bool{"rescan": true}, &p)
	call(t, server, "/api/select", selectRequest{Op: "none"}, &p)
	call(t, server, "/api/mode", map[string]string{"id": "recipe"}, nil)
	tried := chainOf(stepList{{"type": "add_prefix", "text": "{audio.artist} - "}})

	var got Glimpse
	call(t, server, "/api/glimpse", tried, &got)
	if !got.All || tagsRead(app) != "" {
		t.Errorf("nothing selected: tried on all %v, tags read of %q", got.All, tagsRead(app))
	}
	ids := map[string]int{}
	for _, item := range p.Items {
		ids[item.From] = item.ID
	}
	call(t, server, "/api/select", selectRequest{Op: "set", IDs: []int{ids["lame-v1.mp3"], ids["notes.txt"]}, Scan: p.Scan}, &p)
	got = Glimpse{}
	call(t, server, "/api/glimpse", tried, &got)
	if got.All || tagsRead(app) != "lame-v1.mp3" || !strings.Contains(glimpsed(got), ">Miles Davis - lame-v1.mp3") || got.Problem != "" {
		t.Errorf("one song selected: tags read of %q; %s; %+v", tagsRead(app), glimpsed(got), got)
	}
}

// A rename that fails puts back the names it changed. Where it cannot,
// the session keeps the run, so that Undo can finish the job.
func TestUndoAfterARollbackThatFailed(t *testing.T) {
	app, server, dir, _ := session(t, "a.txt", "b.txt")
	state := panels.Default()
	state.Add.Prefix = "x_"
	var p Preview
	call(t, server, "/api/panels", panelsRequest{State: state}, &p)

	// After the first of the two renames, someone takes the old name of
	// that file and the new name of the other: the second rename fails,
	// and the first cannot be put back.
	var taken []string
	app.renaming = func(done, total int) {
		if done != 1 {
			return
		}
		first, second := "a.txt", "b.txt"
		if _, err := os.Lstat(filepath.Join(dir, "x_b.txt")); err == nil {
			first, second = second, first
		}
		taken = []string{filepath.Join(dir, first), filepath.Join(dir, "x_"+second)}
		for _, path := range taken {
			must(t, os.WriteFile(path, []byte("another"), 0o644))
		}
	}
	var done struct {
		Report  core.ApplyReport
		Preview Preview
	}
	call(t, server, "/api/rename", map[string]int{"revision": p.Revision}, &done)
	app.renaming = nil
	if done.Report.OK() || done.Report.RolledBack || len(taken) != 2 {
		t.Fatalf("the rename was to fail halfway and not be put back: %+v; on disk %s", done.Report, onDisk(t, dir))
	}
	if !done.Preview.CanUndo || done.Preview.Selected != 2 || done.Preview.Spent {
		t.Errorf("after the rename: can undo %v, %d selected, spent %v; on disk %s", done.Preview.CanUndo, done.Preview.Selected, done.Preview.Spent, onDisk(t, dir))
	}

	// The names are free again: Undo puts the rest back.
	for _, path := range taken {
		os.Remove(path)
	}
	var undone struct {
		Report  core.ApplyReport
		Preview Preview
	}
	status := call(t, server, "/api/undo", map[string]bool{}, &undone)
	if status != http.StatusOK || !undone.Report.OK() || onDisk(t, dir) != "a.txt b.txt" {
		t.Errorf("the undo: status %d, %+v; on disk %s", status, undone.Report, onDisk(t, dir))
	}
	if undone.Preview.CanUndo || undone.Preview.Selected != 2 {
		t.Errorf("after the undo: can undo %v, %d selected", undone.Preview.CanUndo, undone.Preview.Selected)
	}
}

// The bare address, opened by a person and not by a page, gets the cookie
// too: the dev tasks and the README name it without a token.
func TestServeTakesAnAddressThatAPersonOpened(t *testing.T) {
	_, window, _, _ := session(t, "a.txt")
	server := WithToken(NewToken(), window)
	ask := func(method, path, site, mode string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(method, path, strings.NewReader("{}"))
		request.Header.Set("Sec-Fetch-Site", site)
		request.Header.Set("Sec-Fetch-Mode", mode)
		response := httptest.NewRecorder()
		server.ServeHTTP(response, request)
		return response
	}
	if response := ask("GET", "/", "none", "navigate"); response.Code != http.StatusOK || len(response.Result().Cookies()) != 1 {
		t.Errorf("GET / opened by a person: status %d, cookies %v", response.Code, response.Result().Cookies())
	}
	for _, c := range []struct{ method, path, site, mode string }{
		{"GET", "/", "cross-site", "navigate"},    // a link on a page of another site
		{"GET", "/", "same-site", "navigate"},     // or of another port of this computer
		{"GET", "/", "none", "no-cors"},           // not a page being opened
		{"GET", "/api/state", "none", "navigate"}, // only the start page
		{"POST", "/", "none", "navigate"},
	} {
		if response := ask(c.method, c.path, c.site, c.mode); response.Code != http.StatusForbidden || len(response.Result().Cookies()) != 0 {
			t.Errorf("%s %s from %s as %s: status %d, cookies %v", c.method, c.path, c.site, c.mode, response.Code, response.Result().Cookies())
		}
	}
}

func TestFailedRulesBackupPreservesOriginalAndRetries(t *testing.T) {
	state := t.TempDir()
	path := filepath.Join(state, "rules.json")
	must(t, os.WriteFile(path, []byte("unreadable"), 0o600))
	must(t, os.Mkdir(path+".bak", 0o700))
	app := New(state)
	app.Open(t.TempDir())
	settings := panels.Default()
	settings.Add.Prefix = "new_"
	call(t, app.Handler(Frontend()), "/api/panels", panelsRequest{State: settings}, nil)
	if data, err := os.ReadFile(path); err != nil || string(data) != "unreadable" {
		t.Fatalf("original lost: %s (%v)", data, err)
	}
	must(t, os.Remove(path+".bak"))
	app.keepRules()
	if data, err := os.ReadFile(path + ".bak"); err != nil || string(data) != "unreadable" {
		t.Fatalf("backup: %s (%v)", data, err)
	}
	if data, err := os.ReadFile(path); err != nil || !strings.Contains(string(data), "new_") {
		t.Fatalf("retry: %s (%v)", data, err)
	}
}
