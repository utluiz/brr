package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"

	"brr/core"
	"brr/panels"
)

// must stops the test when a step of its setup fails.
func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// session starts an app on a folder of its own with a few files in it,
// all of them selected.
func session(t *testing.T, names ...string) (app *App, server http.Handler, dir, stateDir string) {
	t.Helper()
	dir, stateDir = t.TempDir(), t.TempDir()
	t.Setenv("BRR_STATE_DIR", stateDir) // the engine's lock goes there too, not to the folder of the real app
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	for _, name := range names {
		path := filepath.Join(dir, name)
		if strings.HasSuffix(name, "/") {
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}
		} else if err := os.WriteFile(path, []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	app = New(stateDir)
	app.Open(dir)
	app.selectFiles(SelectRequest{Op: "all"})
	return app, app.Handler(Frontend()), dir, stateDir
}

// call sends a request to the handler, without a network, and decodes
// the answer into out.
func call(t *testing.T, server http.Handler, path string, body, out any) int {
	t.Helper()
	request := httptest.NewRequest("GET", path, nil)
	if body != nil {
		data, _ := json.Marshal(body)
		request = httptest.NewRequest("POST", path, bytes.NewReader(data))
		request.Header.Set("Content-Type", "application/json")
	}
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if out != nil {
		if err := json.Unmarshal(response.Body.Bytes(), out); err != nil {
			t.Fatalf("%s: %v in %s", path, err, response.Body)
		}
	}
	return response.Code
}

// landing follows "/" to the page of the current mode. "/" is a page
// that moves on by itself, since the window does not follow a redirect.
func landing(t *testing.T, server http.Handler) (path, page string) {
	t.Helper()
	response := httptest.NewRecorder()
	server.ServeHTTP(response, httptest.NewRequest("GET", "/", nil))
	found := regexp.MustCompile(`location\.replace\("([^"]+)"\)`).FindStringSubmatch(response.Body.String())
	if response.Code != http.StatusOK || found == nil {
		t.Fatalf("/ answered %d: %s", response.Code, response.Body)
	}
	path = found[1]
	if !strings.Contains(response.Body.String(), `url=`+path+`"`) {
		t.Errorf("/ has no fallback for a page without scripts: %s", response.Body)
	}
	response = httptest.NewRecorder()
	server.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
	return path, response.Body.String()
}

func names(p Preview) string {
	parts := make([]string, len(p.Items))
	for i, item := range p.Items {
		parts[i] = item.From + ">" + item.To
	}
	return strings.Join(parts, " ")
}

func onDisk(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		out = append(out, e.Name())
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

type panelsRequest struct {
	State       panels.State `json:"state"`
	OnlyChanges bool         `json:"only_changes"`
}

func TestPagesAndState(t *testing.T) {
	_, server, dir, _ := session(t, "a.txt", "b.txt", "sub/")

	if path, page := landing(t, server); path != "/modes/classic/" || !strings.Contains(page, "panelsUI.start") {
		t.Errorf("/ led to %s", path)
	}
	for _, path := range []string{"/shell.js", "/panels.js", "/shell.css", "/modes/classic/", "/modes/classic/style.css", "/modes/recipe/", "/modes/recipe/style.css"} {
		if status := call(t, server, path, nil, nil); status != http.StatusOK {
			t.Errorf("%s: status %d", path, status)
		}
	}
	// Every mode has its page.
	for _, mode := range Modes {
		if status := call(t, server, "/modes/"+mode.ID+"/", nil, nil); status != http.StatusOK {
			t.Errorf("mode %s has no page", mode.ID)
		}
	}

	var state State
	call(t, server, "/api/state", nil, &state)
	if state.Mode != "classic" || !state.PanelsOK || state.Preview.Folder != dir || state.Preview.Total != 3 {
		t.Errorf("state: %+v", state)
	}
	if state.Defaults != panels.Default() || state.Panels != panels.Default() {
		t.Errorf("an empty chain should show untouched panels")
	}

	var folders []Place
	call(t, server, "/api/folders?path="+dir, nil, &folders)
	if len(folders) != 1 || folders[0].Name != "sub" {
		t.Errorf("folders: %+v", folders)
	}
	var roots []Place
	call(t, server, "/api/places", nil, &roots)
	if len(roots) == 0 {
		t.Errorf("no places")
	}
}

// The web view of the app window does not follow redirects: it shows the
// redirect's body ("Found.") instead of the page. So no address a page
// can ask for may answer with one, and everything a page loads must exist.
func TestNothingRedirects(t *testing.T) {
	_, server, _, _ := session(t, "a.txt")
	get := func(path string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		server.ServeHTTP(response, httptest.NewRequest("GET", path, nil))
		if response.Code >= 300 && response.Code < 400 {
			t.Errorf("%s redirects to %s", path, response.Header().Get("Location"))
		}
		return response
	}

	// Every file of the frontend, by its own address.
	var pages []string
	err := fs.WalkDir(Frontend(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		if response := get("/" + path); response.Code != http.StatusOK {
			t.Errorf("/%s: status %d", path, response.Code)
		}
		if d.Name() == "index.html" {
			pages = append(pages, "/"+strings.TrimSuffix(path, "index.html"))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != len(Modes) {
		t.Errorf("pages %v, but %d modes", pages, len(Modes))
	}

	// Every page, and every file it loads. /wails/ belongs to the window.
	loads := regexp.MustCompile(`(?:src|href)="([^"#]+)"`)
	for _, page := range pages {
		response := get(page)
		if response.Code != http.StatusOK || !strings.Contains(response.Header().Get("Content-Type"), "text/html") {
			t.Errorf("%s: status %d, type %s", page, response.Code, response.Header().Get("Content-Type"))
		}
		for _, found := range loads.FindAllStringSubmatch(response.Body.String(), -1) {
			address, err := url.Parse(found[1])
			if err != nil || address.Host != "" {
				t.Errorf("%s loads %s, which is not a file of the app", page, found[1])
				continue
			}
			target := (&url.URL{Path: page}).ResolveReference(address).Path
			if response := get(target); response.Code != http.StatusOK {
				t.Errorf("%s loads %s: status %d", page, target, response.Code)
			}
		}
	}

	// A browser's file server would redirect these; here they are not found.
	for path, want := range map[string]int{
		"/":                http.StatusOK,
		"/modes/classic":   http.StatusNotFound,
		"/modes":           http.StatusNotFound,
		"/modes/":          http.StatusNotFound,
		"/missing.js":      http.StatusNotFound,
		"/modes/nowhere/":  http.StatusNotFound,
		"/../api_test.go":  http.StatusNotFound,
		"//":               http.StatusNotFound,
		"/modes//classic/": http.StatusNotFound,
		"/./shell.js":      http.StatusNotFound,
		"/shell.js/":       http.StatusNotFound,
		"/api/nonexistent": http.StatusNotFound,
	} {
		if response := get(path); response.Code != want {
			t.Errorf("%s: status %d, want %d", path, response.Code, want)
		}
	}

	// The window may ask for its address with no path at all.
	bare := httptest.NewRequest("GET", "/", nil)
	bare.URL.Path = ""
	response := httptest.NewRecorder()
	server.ServeHTTP(response, bare)
	if response.Code != http.StatusOK || !strings.Contains(response.Body.String(), "location.replace") {
		t.Errorf("no path: status %d", response.Code)
	}
}

func TestPreviewRenameUndo(t *testing.T) {
	_, server, dir, _ := session(t, "a1.txt", "a2.txt", "b.txt")

	state := panels.Default()
	state.Replace.Find, state.Replace.With = "a", "x"
	state.Numbering.Mode = "suffix"
	var preview Preview
	call(t, server, "/api/panels", panelsRequest{State: state}, &preview)
	if got := names(preview); got != "a1.txt>x1_1.txt a2.txt>x2_2.txt b.txt>b_3.txt" {
		t.Errorf("preview: %s", got)
	}
	if !preview.CanRename || preview.Changes != 3 || preview.Conflicts != 0 || len(preview.Problems) != 0 {
		t.Errorf("preview: %+v", preview)
	}
	if len(preview.Steps) != 2 || preview.Steps[0].Label != "replace “a”" || preview.Steps[0].Panel != "replace" || preview.Steps[1].Panel != "numbering" {
		t.Errorf("steps: %+v", preview.Steps)
	}

	// Only the changed rows, but the counts still cover everything.
	state.Numbering.Mode = "none"
	call(t, server, "/api/panels", panelsRequest{State: state, OnlyChanges: true}, &preview)
	if got := names(preview); got != "a1.txt>x1.txt a2.txt>x2.txt" || preview.Total != 3 {
		t.Errorf("only changes: %s of %d", got, preview.Total)
	}

	// A page that is a step behind may not rename.
	if status := call(t, server, "/api/rename", map[string]any{"revision": preview.Revision - 1}, nil); status != http.StatusConflict {
		t.Errorf("stale rename: status %d", status)
	}
	if got := onDisk(t, dir); got != "a1.txt a2.txt b.txt" {
		t.Errorf("a refused rename changed the folder: %s", got)
	}

	var done struct {
		Report  struct{ Renamed int }
		Preview Preview
	}
	call(t, server, "/api/panels", panelsRequest{State: state}, &preview)
	call(t, server, "/api/rename", map[string]any{"revision": preview.Revision}, &done)
	if done.Report.Renamed != 2 || !done.Preview.CanUndo {
		t.Errorf("rename: %+v", done)
	}
	if got := onDisk(t, dir); got != "b.txt x1.txt x2.txt" {
		t.Errorf("after rename: %s", got)
	}
	call(t, server, "/api/undo", map[string]any{}, &done)
	if got := onDisk(t, dir); got != "a1.txt a2.txt b.txt" || done.Preview.CanUndo {
		t.Errorf("after undo: %s", got)
	}
	if status := call(t, server, "/api/undo", map[string]any{}, nil); status != http.StatusConflict {
		t.Errorf("nothing to undo: status %d", status)
	}
}

func TestProblemsPointAtControls(t *testing.T) {
	_, server, _, _ := session(t, "a.txt", "b.txt")

	state := panels.Default()
	state.Regex.Match = "(" // not a regular expression
	state.Numbering.Mode, state.Numbering.Pad = "suffix", "wide"
	var preview Preview
	call(t, server, "/api/panels", panelsRequest{State: state}, &preview)
	fields := map[string]string{}
	for _, p := range preview.Problems {
		fields[p.Field] = p.Code
	}
	if fields["regex.match"] != "regex.invalid" || fields["numbering.pad"] != "field.type" {
		t.Errorf("problems: %+v", preview.Problems)
	}
	if preview.CanRename || names(preview) != "a.txt>a.txt b.txt>b.txt" {
		t.Errorf("a chain with errors must change nothing: %s", names(preview))
	}

	// Two files that end with the same name: a conflict on the rows.
	state = panels.Default()
	state.Name.Mode, state.Name.Text = "fixed", "same"
	call(t, server, "/api/panels", panelsRequest{State: state}, &preview)
	if preview.Conflicts != 2 || preview.CanRename || preview.Items[0].Code != "name.duplicate" {
		t.Errorf("conflicts: %+v", preview)
	}
}

func TestModesKeepTheChain(t *testing.T) {
	_, server, dir, stateDir := session(t, "a.txt")

	state := panels.Default()
	state.Add.Prefix = "new_"
	call(t, server, "/api/panels", panelsRequest{State: state}, nil)

	var after State
	if status := call(t, server, "/api/mode", map[string]string{"id": "recipe"}, &after); status != http.StatusOK {
		t.Fatalf("mode: status %d", status)
	}
	if after.Mode != "recipe" || after.Panels.Add.Prefix != "new_" || names(after.Preview) != "a.txt>new_a.txt" {
		t.Errorf("switching modes lost the chain: %+v", after.Panels.Add)
	}
	if status := call(t, server, "/api/mode", map[string]string{"id": "nope"}, nil); status != http.StatusBadRequest {
		t.Errorf("unknown mode: status %d", status)
	}
	if path, _ := landing(t, server); path != "/modes/recipe/" {
		t.Errorf("/ led to %s", path)
	}

	// The mode and the folder are remembered for the next run.
	again := New(stateDir)
	if again.Mode() != "recipe" || again.folder != dir {
		t.Errorf("not remembered: %s %s", again.Mode(), again.folder)
	}
}

func TestImportExport(t *testing.T) {
	_, server, _, _ := session(t, "a b.txt")

	state := panels.Default()
	state.Replace.Find, state.Replace.With, state.Replace.MatchCase = " ", "_", true
	call(t, server, "/api/panels", panelsRequest{State: state}, nil)
	var texts map[string]string
	call(t, server, "/api/export", nil, &texts)
	if texts["sh"] != "brr --replace ' ' --with _" || !strings.Contains(texts["yaml"], "type: replace") || !strings.Contains(texts["json"], `"find": " "`) {
		t.Errorf("export: %q", texts)
	}

	// What was exported comes back into the panels, from any notation.
	for _, kind := range []string{"sh", "powershell", "yaml", "json"} {
		call(t, server, "/api/reset", map[string]any{}, nil)
		var back State
		if status := call(t, server, "/api/import", map[string]string{"text": texts[kind]}, &back); status != http.StatusOK {
			t.Fatalf("import %s: status %d", kind, status)
		}
		if !back.PanelsOK || back.Panels != state {
			t.Errorf("import %s: %+v", kind, back.Panels.Replace)
		}
	}

	// A chain the panels cannot show is kept whole and listed read-only.
	var imported State
	call(t, server, "/api/import", map[string]string{"text": `brr --replace a --with b --replace b --with c --only-if "^b"`}, &imported)
	if imported.PanelsOK || len(imported.Preview.Steps) != 2 || names(imported.Preview) != "a b.txt>c c.txt" {
		t.Errorf("imported: ok=%v %+v %s", imported.PanelsOK, imported.Preview.Steps, names(imported.Preview))
	}
	call(t, server, "/api/export", nil, &texts)
	if !strings.Contains(texts["sh"], "--only-if '^b'") {
		t.Errorf("the imported chain lost a step: %s", texts["sh"])
	}

	// Text that is not a chain is refused, and the chain stays.
	var refused struct{ Problems []Problem }
	if status := call(t, server, "/api/import", map[string]string{"text": "brr --no-such-action x"}, &refused); status != http.StatusUnprocessableEntity || len(refused.Problems) == 0 {
		t.Errorf("bad import: status %d %+v", status, refused)
	}
	call(t, server, "/api/state", nil, &imported)
	if len(imported.Preview.Steps) != 2 {
		t.Errorf("a refused import replaced the chain")
	}

	var reset State
	call(t, server, "/api/reset", map[string]any{}, &reset)
	if !reset.PanelsOK || len(reset.Preview.Steps) != 0 {
		t.Errorf("reset: %+v", reset.Preview.Steps)
	}
}

func TestOtherPagesMayNotCallTheAPI(t *testing.T) {
	_, server, _, _ := session(t, "a.txt")
	request := httptest.NewRequest("POST", "/api/reset", strings.NewReader("{}"))
	request.Header.Set("Origin", "https://elsewhere.test") // the request itself is for example.com
	response := httptest.NewRecorder()
	server.ServeHTTP(response, request)
	if response.Code != http.StatusForbidden {
		t.Errorf("cross-origin request: status %d", response.Code)
	}
}

type selectRequest struct {
	Op   string `json:"op"`
	IDs  []int  `json:"ids"`
	Scan int    `json:"scan"`
}

// Only the selected files are renamed, and the selection follows them
// through the rename and its undo.
func TestOnlySelectedFilesAreRenamed(t *testing.T) {
	_, server, dir, _ := session(t, "a.txt", "b.txt", "c.txt")
	state := panels.Default()
	state.Add.Prefix = "new_"
	state.Numbering.Mode = "suffix"

	var p Preview
	call(t, server, "/api/select", selectRequest{Op: "none"}, &p)
	call(t, server, "/api/panels", panelsRequest{State: state}, &p)
	if p.Selected != 0 || p.Changes != 0 || p.CanRename {
		t.Errorf("nothing selected: %d selected, %d changes, can rename %v", p.Selected, p.Changes, p.CanRename)
	}

	// Rows are named by id. The numbers count the selected files only.
	ids := map[string]int{}
	for _, item := range p.Items {
		ids[item.From] = item.ID
	}
	call(t, server, "/api/select", selectRequest{Op: "set", IDs: []int{ids["a.txt"], ids["c.txt"]}, Scan: p.Scan}, &p)
	if got := names(p); got != "a.txt>new_a_1.txt b.txt>b.txt c.txt>new_c_2.txt" || p.Selected != 2 || p.Changes != 2 {
		t.Errorf("two selected: %s (%d selected, %d changes)", got, p.Selected, p.Changes)
	}
	call(t, server, "/api/select", selectRequest{Op: "remove", IDs: []int{ids["c.txt"]}, Scan: p.Scan}, &p)
	call(t, server, "/api/select", selectRequest{Op: "add", IDs: []int{ids["b.txt"]}, Scan: p.Scan}, &p)
	if got := names(p); got != "a.txt>new_a_1.txt b.txt>new_b_2.txt c.txt>c.txt" {
		t.Errorf("after remove and add: %s", got)
	}
	// Rows of an older reading of the folder are not trusted.
	call(t, server, "/api/select", selectRequest{Op: "set", IDs: []int{ids["c.txt"]}, Scan: p.Scan - 1}, &p)
	if p.Selected != 2 || !p.Items[0].Selected || p.Items[2].Selected {
		t.Errorf("a stale request changed the selection: %+v", p.Items)
	}

	var done struct {
		Preview Preview `json:"preview"`
	}
	call(t, server, "/api/rename", map[string]int{"revision": p.Revision}, &done)
	if got := onDisk(t, dir); got != "c.txt new_a_1.txt new_b_2.txt" {
		t.Errorf("after rename: %s", got)
	}
	selected := func(p Preview) string {
		var out []string
		for _, item := range p.Items {
			if item.Selected {
				out = append(out, item.From)
			}
		}
		return strings.Join(out, " ")
	}
	if got := selected(done.Preview); got != "new_a_1.txt new_b_2.txt" {
		t.Errorf("selected after rename: %s", got)
	}
	call(t, server, "/api/undo", map[string]bool{}, &done)
	if got := onDisk(t, dir) + " | " + selected(done.Preview); got != "a.txt b.txt c.txt | a.txt b.txt" {
		t.Errorf("after undo: %s", got)
	}

	call(t, server, "/api/select", selectRequest{Op: "all"}, &p)
	if p.Selected != 3 || p.Changes != 3 {
		t.Errorf("all: %d selected, %d changes", p.Selected, p.Changes)
	}
	// Another folder starts with nothing selected.
	sub := filepath.Join(dir, "sub")
	must(t, os.Mkdir(sub, 0o755))
	must(t, os.WriteFile(filepath.Join(sub, "x.txt"), nil, 0o644))
	call(t, server, "/api/open", map[string]string{"path": sub}, &p)
	if p.Selected != 0 || p.Total != 1 {
		t.Errorf("new folder: %d selected of %d", p.Selected, p.Total)
	}
}

func TestIcons(t *testing.T) {
	app, server, _, _ := session(t, "a.txt")
	get := func(query string) (string, string) {
		response := httptest.NewRecorder()
		server.ServeHTTP(response, httptest.NewRequest("GET", "/api/icon?"+query, nil))
		if response.Code != http.StatusOK {
			t.Errorf("%s: status %d", query, response.Code)
		}
		return response.Header().Get("Content-Type"), response.Body.String()
	}
	// Without the system's icons, a plain one of each kind.
	if mime, body := get("ext=txt"); mime != "image/svg+xml" || body != plainFile {
		t.Errorf("file: %s %s", mime, body)
	}
	if mime, body := get("kind=folder"); mime != "image/svg+xml" || body != plainFolder {
		t.Errorf("folder: %s %s", mime, body)
	}

	// With them: asked once for each kind, and never with an odd extension.
	var asked []string
	app.icons = nil
	app.Icon = func(ext string, folder bool, size int) ([]byte, error) {
		asked = append(asked, fmt.Sprintf("%s %v %d", ext, folder, size))
		if ext == "bad" {
			return nil, os.ErrNotExist
		}
		return []byte("png:" + ext), nil
	}
	for _, query := range []string{"ext=JPG", "ext=jpg", "kind=folder", "ext=bad", "ext=../x", "ext=", "ext=jpg&kind=folder"} {
		get(query)
	}
	if mime, body := get("ext=jpg"); mime != "image/png" || body != "png:jpg" {
		t.Errorf("system icon: %s %s", mime, body)
	}
	if mime, _ := get("ext=bad"); mime != "image/svg+xml" {
		t.Errorf("a failure should fall back to the plain icon, got %s", mime)
	}
	if got, want := strings.Join(asked, ", "), "jpg false 64,  true 64, bad false 64,  false 64"; got != want {
		t.Errorf("asked the system for %q, want %q", got, want)
	}
}

func TestMenuRequests(t *testing.T) {
	app, server, dir, _ := session(t, "a.txt", "b.txt")
	if status := call(t, server, "/api/menu", map[string]any{"kind": "files"}, nil); status != http.StatusNotImplemented {
		t.Errorf("without system menus: status %d", status)
	}
	var state State
	call(t, server, "/api/state", nil, &state)
	if state.Menus {
		t.Error("the state promises menus that are not there")
	}

	shown := make(chan MenuRequest, 1)
	app.Menu = func(req MenuRequest) { shown <- req }
	ask := func(body map[string]any) (MenuRequest, int) {
		status := call(t, server, "/api/menu", body, nil)
		if status != http.StatusOK {
			return MenuRequest{}, status
		}
		return <-shown, status
	}
	if req, _ := ask(map[string]any{"kind": "files", "x": 10, "y": 20}); strings.Join(req.Paths, " ") != filepath.Join(dir, "a.txt")+" "+filepath.Join(dir, "b.txt") || req.X != 10 || req.Y != 20 {
		t.Errorf("files menu: %+v", req)
	}
	if req, _ := ask(map[string]any{"kind": "folder", "path": dir}); len(req.Paths) != 1 || req.Paths[0] != dir {
		t.Errorf("folder menu: %+v", req)
	}
	// Beside the items, the menu is for the folder that is shown, whatever the page names.
	if req, _ := ask(map[string]any{"kind": "list", "path": "/elsewhere"}); req.Kind != "list" || len(req.Paths) != 1 || req.Paths[0] != dir {
		t.Errorf("list menu: %+v", req)
	}
	if req, _ := ask(map[string]any{"kind": "text", "text": "hello"}); req.Text != "hello" || req.Paths != nil {
		t.Errorf("text menu: %+v", req)
	}
	var p Preview
	call(t, server, "/api/select", selectRequest{Op: "none"}, &p)
	if _, status := ask(map[string]any{"kind": "files"}); status != http.StatusConflict {
		t.Errorf("files menu with nothing selected: status %d", status)
	}
	if _, status := ask(map[string]any{"kind": "other"}); status != http.StatusBadRequest {
		t.Errorf("unknown menu: status %d", status)
	}
}

// What a run leaves is there for the next: the mode, the folder, the layout
// of the pages and the place of the window. The rules and the selection are
// not kept.
func TestSettingsLastBetweenRuns(t *testing.T) {
	app, server, dir, stateDir := session(t, "a.txt", "b.txt")
	sub := filepath.Join(dir, "sub")
	must(t, os.Mkdir(sub, 0o755))
	must(t, os.WriteFile(filepath.Join(sub, "c.txt"), nil, 0o644))

	state := panels.Default()
	state.Add.Prefix = "new_"
	var p Preview
	call(t, server, "/api/panels", panelsRequest{State: state}, &p)
	call(t, server, "/api/mode", map[string]string{"id": "recipe"}, nil)
	call(t, server, "/api/open", map[string]string{"path": sub}, &p)
	layout := Layout{Tree: TreeLayout{Open: []string{"/\n/", "/\n/Users"}, Width: 300, Top: 40, Left: 2}, OnlyChanges: true, TransferAs: "yaml"}
	var kept Layout
	if status := call(t, server, "/api/layout", layout, &kept); status != http.StatusOK || fmt.Sprint(kept) != fmt.Sprint(layout) {
		t.Errorf("layout: status %d, kept %+v", status, kept)
	}
	if _, ok := app.Window(); ok {
		t.Error("a window place before any was set")
	}
	app.SetWindow(Window{X: 10, Y: 20, Width: 1200, Height: 800, Maximised: true})

	// The next run, on the same state folder.
	next := New(stateDir)
	var s State
	call(t, next.Handler(Frontend()), "/api/state", nil, &s)
	if s.Mode != "recipe" || s.Preview.Folder != sub {
		t.Errorf("mode %q, folder %q", s.Mode, s.Preview.Folder)
	}
	if fmt.Sprint(s.Layout) != fmt.Sprint(layout) {
		t.Errorf("layout: got %+v, want %+v", s.Layout, layout)
	}
	if w, ok := next.Window(); !ok || w != (Window{X: 10, Y: 20, Width: 1200, Height: 800, Maximised: true}) {
		t.Errorf("window: %+v %v", w, ok)
	}
	// The rules come back. The selection does not, so nothing is renamed
	// until items are chosen.
	if s.Panels.Add.Prefix != "new_" || len(s.Preview.Steps) != 1 || !s.PanelsOK {
		t.Errorf("the rules did not come back: prefix %q, %d steps, panels ok %v", s.Panels.Add.Prefix, len(s.Preview.Steps), s.PanelsOK)
	}
	if names(s.Preview) != "c.txt>c.txt" || s.Preview.Selected != 0 || s.Preview.CanRename {
		t.Errorf("a run starts with nothing to rename: %s, %d selected, can rename %v", names(s.Preview), s.Preview.Selected, s.Preview.CanRename)
	}
	if left, _ := filepath.Glob(filepath.Join(stateDir, "*.new")); len(left) != 0 {
		t.Errorf("half-written settings left behind: %v", left)
	}
}

func TestRulesLastBetweenRuns(t *testing.T) {
	_, server, _, stateDir := session(t, "a.txt")
	rules := filepath.Join(stateDir, "rules.json")
	steps := func(app *App) []Step {
		var s State
		if status := call(t, app.Handler(Frontend()), "/api/state", nil, &s); status != http.StatusOK || len(s.Preview.Problems) != 0 {
			t.Errorf("status %d, problems %+v", status, s.Preview.Problems)
		}
		return s.Preview.Steps
	}

	// A run that sets no rule writes none.
	steps(New(stateDir))
	if _, err := os.Stat(rules); err == nil {
		t.Error("rules.json was written before any rule was set")
	}

	// Reset All clears the rules of the next run too.
	state := panels.Default()
	state.Add.Prefix = "new_"
	call(t, server, "/api/panels", panelsRequest{State: state}, nil)
	if next := New(stateDir); !strings.Contains(next.Rules(), "new_") || len(steps(next)) != 1 {
		t.Errorf("the next run starts with:\n%s", next.Rules())
	}

	// A panel that is switched off comes back off, with its values. One
	// that is off and empty holds nothing to keep: it comes back on.
	state.Replace = panels.Replace{On: false, Find: "a", With: "b"}
	state.Case.On = false
	call(t, server, "/api/panels", panelsRequest{State: state}, nil)
	var s State
	call(t, New(stateDir).Handler(Frontend()), "/api/state", nil, &s)
	if s.Panels.Replace != state.Replace || s.Panels.Add != state.Add || !s.Panels.Case.On || !s.PanelsOK {
		t.Errorf("the panels came back as replace %+v, add %+v, case %+v", s.Panels.Replace, s.Panels.Add, s.Panels.Case)
	}

	call(t, server, "/api/reset", struct{}{}, nil)
	if next := New(stateDir); len(steps(next)) != 0 {
		t.Errorf("after Reset All the next run starts with:\n%s", next.Rules())
	}

	// A chain built as steps comes back as it was left: a step that lacks
	// a value still waits for it. The file is a config file like any other.
	call(t, server, "/api/chain", chainOf(stepList{{"type": "add_prefix", "text": "x_"}, {"type": "replace"}}), nil)
	got := steps(New(stateDir))
	if len(got) != 2 || !got[0].Enabled || got[1].Enabled || got[1].Waiting != "find" {
		t.Errorf("the steps came back as %+v", got)
	}
	data, _ := os.ReadFile(rules)
	if p, _, problems := core.Load(bytes.NewReader(data), core.JSON, ""); len(problems) != 0 || len(p.Actions) != 2 {
		t.Errorf("rules.json does not read as a config file: %+v\n%s", problems, data)
	}
	if left, _ := filepath.Glob(filepath.Join(stateDir, "*.new")); len(left) != 0 {
		t.Errorf("half-written rules left behind: %v", left)
	}

	// A rules file that is broken, or holds what this version cannot read,
	// is not fatal: the run starts with no rules and no complaint.
	for name, content := range map[string]string{
		"broken": `{"version": 1, "actions": [`,
		"odd":    `{"version": 1, "actions": [{"type": "no_such_action"}]}`,
		"other":  `[1, 2]`,
	} {
		stateDir := t.TempDir()
		must(t, os.WriteFile(filepath.Join(stateDir, "rules.json"), []byte(content), 0o644))
		if got := steps(New(stateDir)); len(got) != 0 {
			t.Errorf("%s: the run starts with %+v", name, got)
		}
	}
}

func TestSettingsThatCannotBeTrusted(t *testing.T) {
	// A page cannot make the settings grow without end, or odd.
	_, server, _, _ := session(t, "a.txt")
	var many []string
	for i := 0; i < maxOpenFolders+50; i++ {
		many = append(many, fmt.Sprint("/\n/folder", i))
	}
	many = append(many, "", strings.Repeat("x", maxKeyLength+1))
	var kept Layout
	call(t, server, "/api/layout", Layout{Tree: TreeLayout{Open: many, Width: 9999, Top: -5}, TransferAs: "exe"}, &kept)
	if len(kept.Tree.Open) != maxOpenFolders || kept.Tree.Width != maxTreeWidth || kept.Tree.Top != 0 || kept.TransferAs != "" {
		t.Errorf("kept %d open folders, width %d, top %d, transfer %q", len(kept.Tree.Open), kept.Tree.Width, kept.Tree.Top, kept.TransferAs)
	}
	call(t, server, "/api/layout", Layout{Tree: TreeLayout{Width: 20}}, &kept)
	if kept.Tree.Width != minTreeWidth || kept.Tree.Open == nil {
		t.Errorf("narrow tree: width %d, open %v", kept.Tree.Width, kept.Tree.Open)
	}

	// A settings file that is broken, or from another version, is not fatal.
	for name, content := range map[string]string{
		"broken":  `{"mode": "recipe", "layout": {`,
		"odd":     `{"mode": "gone", "folder": "/no/such/folder", "layout": {"tree": {"open": "yes"}}, "window": 3}`,
		"partial": `{"mode": "recipe"}`,
	} {
		stateDir := t.TempDir()
		must(t, os.WriteFile(filepath.Join(stateDir, "settings.json"), []byte(content), 0o644))
		app := New(stateDir)
		var s State
		if status := call(t, app.Handler(Frontend()), "/api/state", nil, &s); status != http.StatusOK {
			t.Errorf("%s: status %d", name, status)
		}
		if _, ok := modeByID(s.Mode); !ok || s.Layout.Tree.Open == nil || s.Preview.Folder == "" {
			t.Errorf("%s: mode %q, open %v, folder %q", name, s.Mode, s.Layout.Tree.Open, s.Preview.Folder)
		}
		if name == "partial" && s.Mode != "recipe" {
			t.Errorf("partial: the mode was lost: %q", s.Mode)
		}
	}
}

// The list of date formats: enough of them, each one the engine can write,
// each example fit for a file name, the default first.
func TestDateFormats(t *testing.T) {
	_, server, _, _ := session(t, "a.txt")
	var s State
	call(t, server, "/api/state", nil, &s)
	seen := map[string]bool{}
	var all []DateFormat
	for _, group := range s.DateFormats {
		if group.Title == "" || len(group.Formats) == 0 {
			t.Errorf("odd group: %+v", group)
		}
		all = append(all, group.Formats...)
	}
	if len(all) < 20 || len(all) > 30 {
		t.Errorf("%d formats, want 20 to 30", len(all))
	}
	if all[0].Format != panels.Default().Date.Format {
		t.Errorf("the first format is %q, not the default %q", all[0].Format, panels.Default().Date.Format)
	}
	sample := sampleDate(2026)
	for _, f := range all {
		if seen[f.Format] {
			t.Errorf("%q is listed twice", f.Format)
		}
		seen[f.Format] = true
		layout, err := core.ParseDateLayout(f.Format)
		if err != nil {
			t.Errorf("%q: %v", f.Format, err)
			continue
		}
		if f.Example == "" || strings.ContainsAny(f.Example, `/\:*?"<>|`) || f.Example != strings.TrimSpace(f.Example) {
			t.Errorf("%q: the example %q does not fit in a file name", f.Format, f.Example)
		}
		// The engine finds the date again in what it wrote.
		if _, _, _, ok := layout.Find(layout.Format(sample)); !ok {
			t.Errorf("%q: the date is not found again in %q", f.Format, layout.Format(sample))
		}
	}
	examples := map[string]string{}
	for _, group := range dateFormats(sample) {
		for _, f := range group.Formats {
			examples[f.Format] = f.Example
		}
	}
	for format, want := range map[string]string{
		"YYYY-MM-DD":          "2026-03-25",
		"MMM D, YYYY":         "Mar 25, 2026",
		"D MMMM YYYY":         "25 March 2026",
		"M-D-YY":              "3-25-26",
		"YYYY-MM-DD hh.mm.ss": "2026-03-25 14.05.09",
		"YYYYMMDD_hhmmss":     "20260325_140509",
		"YYYY年M月D日":           "2026年3月25日",
	} {
		if examples[format] != want {
			t.Errorf("%s: example %q, want %q", format, examples[format], want)
		}
	}
}
