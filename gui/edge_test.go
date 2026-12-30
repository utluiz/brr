package gui

import (
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"brr/panels"
)

// 1. Fifteen bytes of YAML fill the memory.
func TestEdgeAliases(t *testing.T) {
	_, server, _, _ := session(t, "a.txt")
	done := make(chan int, 1)
	go func() { done <- call(t, server, "/api/import", map[string]string{"text": "x: &a [*a, *a]\n"}, nil) }()
	select {
	case code := <-done:
		t.Logf("answered %d", code)
	case <-time.After(5 * time.Second):
		var m runtime.MemStats
		runtime.ReadMemStats(&m)
		t.Fatalf("no answer after 5s; heap %d MB and growing", m.HeapAlloc>>20)
	}
}

// 2. A handler that panics leaves the session locked.
func TestEdgePanicLocksSession(t *testing.T) {
	_, server, _, _ := session(t, "a1b2.txt", "a1bX.txt")
	call(t, server, "/api/mode", map[string]string{"id": "recipe"}, nil)
	func() {
		defer func() { t.Logf("POST /api/chain: panic: %v", recover()) }()
		body := `{"chain":{"actions":[{"type":"replace","find":"X","with":"\u0000"}]}}`
		server.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("POST", "/api/chain", strings.NewReader(body)))
	}()
	done := make(chan int, 1)
	go func() { done <- call(t, server, "/api/state", nil, nil) }()
	select {
	case code := <-done:
		t.Logf("GET /api/state afterwards: %d", code)
	case <-time.After(3 * time.Second):
		t.Fatal("GET /api/state afterwards: no answer after 3s: the session is still locked")
	}
}

// 3. The PowerShell notation the app exports does not import as the same rules.
func TestEdgePowerShellImport(t *testing.T) {
	_, server, _, _ := session(t, "a.txt")
	state := panels.Default()
	state.Add.Prefix = "it's "
	call(t, server, "/api/panels", panelsRequest{State: state}, nil)
	var texts map[string]string
	call(t, server, "/api/export", nil, &texts)
	var back State
	code := call(t, server, "/api/import", map[string]string{"text": texts["powershell"]}, &back)
	if back.Panels.Add.Prefix != "it's " {
		t.Errorf("exported %q; imported with status %d as prefix %q, want %q", strings.TrimSpace(texts["powershell"]), code, back.Panels.Add.Prefix, "it's ")
	}
}

// 4. The selection does not follow a file whose folder is renamed in the same run.
func TestEdgeSelectionInRenamedFolder(t *testing.T) {
	_, server, dir, _ := session(t, "sub/")
	must(t, os.WriteFile(filepath.Join(dir, "sub", "in.txt"), nil, 0o644))
	state := panels.Default()
	state.Add.Prefix, state.Filters.Subfolders = "x_", true
	var p Preview
	call(t, server, "/api/panels", panelsRequest{State: state}, &p)
	call(t, server, "/api/select", selectRequest{Op: "all"}, &p)
	var done struct{ Preview Preview }
	call(t, server, "/api/rename", map[string]int{"revision": p.Revision}, &done)
	if done.Preview.Selected != 2 {
		t.Errorf("after the rename %d of 2 items are selected: %s", done.Preview.Selected, names(done.Preview))
	}
	call(t, server, "/api/undo", map[string]bool{}, &done)
	if done.Preview.Selected != 2 {
		t.Errorf("after the undo %d of 2 items are selected", done.Preview.Selected)
	}
}

// 5. An undo that fails for one file forgets the selection of the files it did put back.
func TestEdgePartialUndo(t *testing.T) {
	_, server, dir, _ := session(t, "a.txt", "b.txt")
	state := panels.Default()
	state.Add.Prefix = "x_"
	var p Preview
	call(t, server, "/api/panels", panelsRequest{State: state}, &p)
	var done struct{ Preview Preview }
	call(t, server, "/api/rename", map[string]int{"revision": p.Revision}, &done)
	must(t, os.WriteFile(filepath.Join(dir, "b.txt"), nil, 0o644)) // someone takes the old name of x_b.txt
	call(t, server, "/api/undo", map[string]bool{}, &done)
	var selected []string
	for _, item := range done.Preview.Items {
		if item.Selected {
			selected = append(selected, item.From)
		}
	}
	if fmt.Sprint(selected) != "[a.txt x_b.txt]" {
		t.Errorf("disk %q; selected %v, want [a.txt x_b.txt]", onDisk(t, dir), selected)
	}
}

// 5b. Not fixed by the patch: after that undo the rest cannot be tried again.
func TestEdgeUndoAgain(t *testing.T) {
	_, server, dir, _ := session(t, "a.txt", "b.txt")
	state := panels.Default()
	state.Add.Prefix = "x_"
	var p Preview
	call(t, server, "/api/panels", panelsRequest{State: state}, &p)
	call(t, server, "/api/rename", map[string]int{"revision": p.Revision}, nil)
	must(t, os.WriteFile(filepath.Join(dir, "b.txt"), nil, 0o644)) // someone takes the old name of x_b.txt
	call(t, server, "/api/undo", map[string]bool{}, nil)
	os.Remove(filepath.Join(dir, "b.txt")) // and gives it back
	if again := call(t, server, "/api/undo", map[string]bool{}, nil); again != 200 {
		t.Errorf("disk %q; a second undo answers %d, want 200", onDisk(t, dir), again)
	}
}

// 6. A value the chain could not take keeps blocking after the page shows another.
func TestEdgeStaleProblem(t *testing.T) {
	_, server, _, _ := session(t, "a.txt")
	state := panels.Default()
	state.Numbering.Mode, state.Numbering.Pad = "suffix", "" // the Pad field, emptied
	call(t, server, "/api/panels", panelsRequest{State: state}, nil)
	var s State
	call(t, server, "/api/mode", map[string]string{"id": "classic"}, &s)
	if len(s.Preview.Problems) > 0 || !s.Preview.CanRename {
		t.Errorf("the page now shows pad %q, yet: problems %+v, can rename %v", s.Panels.Numbering.Pad, s.Preview.Problems, s.Preview.CanRename)
	}
}

// 8. A path that is no folder leaves the session where it is, with its selection.
func TestEdgeOpen(t *testing.T) {
	app, server, dir, _ := session(t, "a.txt")
	home, _ := os.UserHomeDir()
	var first Preview
	call(t, server, "/api/preview", map[string]bool{}, &first)
	call(t, server, "/api/select", SelectRequest{Op: "all", Scan: first.Scan}, nil)
	for _, path := range []string{"", "~nobody", filepath.Join(dir, "a.txt"), filepath.Join(dir, "no such folder")} {
		var p Preview
		status := call(t, server, "/api/open", map[string]string{"path": path}, nil)
		call(t, server, "/api/preview", map[string]bool{}, &p)
		if (path != "" && status != 422) || p.Folder != dir || p.Selected != 1 || app.settings.Folder != dir {
			t.Errorf("open %q: status %d; the folder is %q with %d selected, kept as %q; want %q with 1 selected", path, status, p.Folder, p.Selected, app.settings.Folder, dir)
		}
	}
	var p Preview
	if call(t, server, "/api/open", map[string]string{"path": "~"}, &p); p.Folder != home {
		t.Errorf("open ~: the folder is %q, want %q", p.Folder, home)
	}
}

// 9. Rules and recipes of a later version are taken for this one's.
func TestEdgeLaterVersion(t *testing.T) {
	stateDir := t.TempDir()
	later := "version: 2\nactions:\n  - type: case\n    to: upper\n"
	must(t, os.MkdirAll(filepath.Join(stateDir, "recipes"), 0o755))
	must(t, os.WriteFile(filepath.Join(stateDir, "recipes", "later.yaml"), []byte(later), 0o644))
	must(t, os.WriteFile(filepath.Join(stateDir, "rules.json"), []byte(`{"version":2,"actions":[{"type":"case","to":"upper"}]}`), 0o644))
	server := New(stateDir).Handler(Frontend())
	var list struct{ Recipes []Recipe }
	call(t, server, "/api/recipes", nil, &list)
	if list.Recipes[0].Problem == "" {
		t.Errorf("the recipe of version 2 is offered, as %s", strings.Join(strings.Fields(string(list.Recipes[0].Chain)), ""))
	}
	var s State
	call(t, server, "/api/state", nil, &s)
	if len(s.Preview.Steps) != 0 {
		t.Errorf("the rules of version 2 were loaded: %d step, problems %+v", len(s.Preview.Steps), s.Preview.Problems)
	}
}

// 10. Not fixed by the patch: a request without its chain clears the rules, for the next run too.
func TestEdgeChainWiped(t *testing.T) {
	_, server, _, stateDir := session(t, "a.txt")
	call(t, server, "/api/chain", chainOf(stepList{{"type": "add_prefix", "text": "x_"}}), nil)
	response := httptest.NewRecorder()
	server.ServeHTTP(response, httptest.NewRequest("POST", "/api/chain", strings.NewReader(`{}`)))
	rules, _ := os.ReadFile(filepath.Join(stateDir, "rules.json"))
	if !strings.Contains(string(rules), "add_prefix") {
		t.Errorf("POST /api/chain {} answered %d and rules.json is now %s", response.Code, strings.Join(strings.Fields(string(rules)), ""))
	}
}

// 11. What the import box takes a text for.
func TestEdgeImportGuess(t *testing.T) {
	for _, text := range []string{"{actions: [{type: case, to: upper}]}", "./brr --add-prefix x", `C:\tools\brr.exe --add-prefix x`, "BRR --add-prefix x"} {
		if p, problems := importText(text); len(p.Actions) != 1 {
			t.Errorf("%q: %d steps, %v", text, len(p.Actions), problems)
		}
	}
}

// After a rename the rules stay set. Renaming again would use them twice,
// so it waits for a change, in whichever mode the window then shows.
func TestRenameWaitsForAChangeInEveryMode(t *testing.T) {
	_, server, dir, _ := session(t, "a.txt", "b.txt")
	state := panels.Default()
	state.Add.Prefix = "x_"
	var p Preview
	call(t, server, "/api/panels", panelsRequest{State: state}, &p)
	if p.Spent {
		t.Fatal("spent before any rename")
	}
	var done struct{ Preview Preview }
	call(t, server, "/api/rename", map[string]int{"revision": p.Revision}, &done)
	if !done.Preview.Spent || onDisk(t, dir) != "x_a.txt x_b.txt" {
		t.Fatalf("after the rename: spent %v, the folder holds %s", done.Preview.Spent, onDisk(t, dir))
	}
	// Another mode starts from the session: it is told too.
	var other State
	call(t, server, "/api/mode", map[string]string{"id": "recipe"}, &other)
	call(t, server, "/api/panels", panelsRequest{State: state}, &p) // the page sends its panels as it loads: the same rules
	if !other.Preview.Spent || !p.Spent {
		t.Errorf("after a change of mode: spent %v, then %v", other.Preview.Spent, p.Spent)
	}
	// A change of a rule, or of the selection, and Rename is there again.
	state.Add.Prefix = "y_"
	if call(t, server, "/api/panels", panelsRequest{State: state}, &p); p.Spent {
		t.Error("still spent after a rule changed")
	}
	call(t, server, "/api/rename", map[string]int{"revision": p.Revision}, &done)
	if call(t, server, "/api/select", SelectRequest{Op: "none", Scan: done.Preview.Scan}, &p); !done.Preview.Spent || p.Spent {
		t.Errorf("after a second rename spent %v; after a change of selection %v", done.Preview.Spent, p.Spent)
	}
}

// A path typed in another case opens the folder under the name the disk
// gives it: the tree must not grow a second branch for the same folder.
func TestATypedPathIsSpelledAsOnDisk(t *testing.T) {
	_, server, dir, _ := session(t, "a.txt")
	if err := os.Mkdir(filepath.Join(dir, "Photos"), 0o755); err != nil {
		t.Fatal(err)
	}
	typed := filepath.Join(dir, "photos")
	if _, err := os.Stat(typed); err != nil {
		t.Skip("this disk tells photos from Photos")
	}
	var p Preview
	call(t, server, "/api/open", map[string]any{"path": typed, "typed": true}, &p)
	if p.Folder != filepath.Join(dir, "Photos") {
		t.Errorf("the folder is %s, want %s", p.Folder, filepath.Join(dir, "Photos"))
	}
}

// A command pasted with a comment above it, or the way PowerShell starts
// a program whose name is quoted, is still read as a command.
func TestAPastedCommandWithACommentOrAnAmpersand(t *testing.T) {
	for _, text := range []string{
		"# what I ran last week\nbrr --add-prefix x_",
		"& 'C:\\tools\\brr.exe' --add-prefix x_",
	} {
		_, server, _, _ := session(t, "a.txt")
		var s State
		if status := call(t, server, "/api/import", map[string]string{"text": text}, &s); status != 200 {
			t.Errorf("%q: status %d", text, status)
			continue
		}
		var rules struct {
			Actions []map[string]any `json:"actions"`
		}
		must(t, json.Unmarshal(s.Chain, &rules))
		if len(rules.Actions) != 1 || rules.Actions[0]["type"] != "add_prefix" || rules.Actions[0]["text"] != "x_" {
			t.Errorf("%q gave the rules %s", text, s.Chain)
		}
	}
}
