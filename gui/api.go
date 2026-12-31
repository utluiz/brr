package gui

import (
	"bytes"
	"embed"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"

	"brr/core"
	"brr/panels"
)

//go:embed frontend
var embedded embed.FS

// Frontend is the pages: the shared scripts and one folder per mode.
func Frontend() fs.FS {
	sub, err := fs.Sub(embedded, "frontend")
	if err != nil {
		panic(err)
	}
	return sub
}

// ModeURL is the address of a mode's page.
func ModeURL(id string) string { return "/modes/" + id + "/" }

// Handler serves the API under /api/ and the pages, which are the files
// of the frontend.
//
// It never answers with an HTTP redirect. The web view of the app window
// does not follow one: it shows the redirect's body instead. So "/" is a
// small page that moves on to the current mode by itself.
func (a *App) Handler(pages fs.FS) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("/", servePages(pages))
	mux.HandleFunc("GET /theme.css", a.serveTheme(pages)) // themes.go
	mux.HandleFunc("GET /locale.js", a.serveLocale)       // locale.go
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) { moveOn(w, ModeURL(a.Mode())) })
	mux.HandleFunc("GET /api/state", a.locked(func(r *http.Request) (any, int) { return a.state(), 0 }))
	mux.HandleFunc("GET /api/about", func(w http.ResponseWriter, r *http.Request) { reply(w, a.about(), 0) })
	mux.HandleFunc("GET /api/places", func(w http.ResponseWriter, r *http.Request) { reply(w, places(), 0) })
	mux.HandleFunc("GET /api/folders", func(w http.ResponseWriter, r *http.Request) {
		reply(w, subfolders(r.URL.Query().Get("path"), r.URL.Query().Get("hidden") == "true"), 0)
	})
	mux.HandleFunc("GET /api/export", a.locked(func(r *http.Request) (any, int) { return a.export(), 0 }))
	post(mux, "/api/mode", a, func(in struct {
		ID string `json:"id"`
	}) (any, int) {
		if _, ok := modeByID(in.ID); !ok {
			return fail("There is no mode called " + in.ID), http.StatusBadRequest
		}
		a.settings.Mode = in.ID
		a.saveSettings()
		if a.ModeChanged != nil {
			go a.ModeChanged(in.ID) // not under the session's lock: the menu bar has its own thread
		}
		return a.state(), 0
	})
	post(mux, "/api/layout", a, func(in Layout) (any, int) { return a.setLayout(in), 0 })
	post(mux, "/api/open", a, func(in struct {
		Path  string `json:"path"`
		Typed bool   `json:"typed"` // a person wrote the path: its spelling may not be the disk's
	}) (any, int) {
		if problem := a.open(in.Path, in.Typed); problem != "" {
			return fail(problem), http.StatusUnprocessableEntity
		}
		return a.preview(true, false), 0
	})
	post(mux, "/api/browse", a, func(struct{}) (any, int) {
		if a.Browse == nil {
			return fail(say("session.folder.no_dialog", "No folder dialog here; type the path instead", "Shown at the foot of the window when Browse… is asked where the system has no folder dialog to offer; the path is typed instead.")), http.StatusNotImplemented
		}
		a.mu.Unlock() // the dialog may stay open for a long time
		folder, ok := a.Browse()
		a.mu.Lock()
		if ok {
			a.open(folder, false)
		}
		return a.preview(ok, false), 0
	})
	// The file of a step, such as a list of names: the dialog opens where
	// the file named so far is, or in the folder on show.
	post(mux, "/api/pick-file", a, func(in struct {
		From string `json:"from"`
	}) (any, int) {
		if a.PickFile == nil {
			return fail(say("session.file.no_dialog", "No file dialog here; type the path instead", "Answer to the Browse… button of a rule's file field where the system has no file dialog to offer; the path is typed instead.")), http.StatusNotImplemented
		}
		dir := a.folder
		if from := filepath.Dir(in.From); filepath.IsAbs(in.From) {
			if info, err := os.Stat(from); err == nil && info.IsDir() {
				dir = from
			}
		}
		a.mu.Unlock() // the dialog may stay open for a long time
		file, ok := a.PickFile(dir)
		a.mu.Lock()
		if !ok {
			file = ""
		}
		return map[string]string{"path": file}, 0
	})
	post(mux, "/api/panels", a, func(in struct {
		State       *panels.State `json:"state"`
		OnlyChanges bool          `json:"only_changes"`
	}) (any, int) {
		if in.State == nil {
			// Taken for panels that are all off, it would clear the rules.
			return fail(say("session.rules.no_panels", "The request holds no panels", "Refusal of a change of rules that arrives without the rule panels of the Classic mode; seen only if a page is at fault.")), http.StatusBadRequest
		}
		a.setChain(panels.ToChain(*in.State))
		a.keepFilters(in.State.Filters)
		return a.preview(false, in.OnlyChanges), 0
	})
	// The steps projection: the chain itself goes back and forth.
	mux.HandleFunc("GET /api/actions", func(w http.ResponseWriter, r *http.Request) { reply(w, a.catalogue(), 0) })
	post(mux, "/api/chain", a, func(in struct {
		Chain       json.RawMessage `json:"chain"`
		OnlyChanges bool            `json:"only_changes"`
	}) (any, int) {
		if !bytes.HasPrefix(bytes.TrimSpace(in.Chain), []byte("{")) {
			// Taken for an empty chain, it would clear the rules.
			return fail(say("session.rules.no_chain", "The request holds no chain", "Refusal of a change of rules that arrives without the chain, the rules in their order; seen only if a page is at fault.")), http.StatusBadRequest
		}
		a.readChain(in.Chain)
		return a.preview(false, in.OnlyChanges), 0
	})
	a.recipeRoutes(mux)
	a.assistRoutes(mux)
	a.regexRoutes(mux) // the pattern editor: regex.go
	a.updateRoutes(mux)
	a.workingRoutes(mux)
	a.cliRoutes(mux)
	post(mux, "/api/glimpse", a, func(in struct {
		Chain json.RawMessage `json:"chain"`
	}) (any, int) {
		return a.glimpse(in.Chain), 0
	})
	post(mux, "/api/preview", a, func(in struct {
		Rescan      bool `json:"rescan"`
		Changed     bool `json:"changed"` // the folder changed on disk: see watch.go
		OnlyChanges bool `json:"only_changes"`
	}) (any, int) {
		if in.Rescan {
			a.forgetTags() // Refresh reads everything again: see tags.go
			a.forgetPages()
		}
		return a.preview(in.Rescan || in.Changed, in.OnlyChanges), 0
	})
	mux.HandleFunc("GET /api/changed", func(w http.ResponseWriter, r *http.Request) { reply(w, a.changed(r.Context()), 0) })
	post(mux, "/api/select", a, func(in struct {
		SelectRequest
		OnlyChanges bool `json:"only_changes"`
	}) (any, int) {
		a.selectFiles(in.SelectRequest)
		return a.preview(false, in.OnlyChanges), 0
	})
	post(mux, "/api/menu", a, func(in struct {
		MenuRequest
		Path string `json:"path"` // the folder, for a menu of the tree
	}) (any, int) {
		if a.Menu == nil {
			return fail(say("session.menu.unavailable", "No system menus here", "Answer to a right click where the system's context menus cannot be shown.")), http.StatusNotImplemented
		}
		req := in.MenuRequest
		switch req.Kind {
		case "files":
			req.Paths = a.selectedPaths()
			_, req.Tags = a.selectedFile()
		case "folder":
			// The page names the folder. The tree sends a full path that it
			// was given; anything else is not taken to the system.
			if in.Path != "" && !isFolder(in.Path) {
				return fail(say("session.folder.missing", "There is no folder {path}", "Answer when the folder asked for, by a typed path or a right click in the folder tree, is not on disk; {path} is the folder's full path.", "path", in.Path)), http.StatusUnprocessableEntity
			}
			req.Paths = []string{in.Path}
		case "list":
			req.Paths = []string{a.folder}
		case "edit", "text":
			req.Paths = nil
		default:
			return fail("There is no menu called " + req.Kind), http.StatusBadRequest
		}
		if req.Kind != "edit" && req.Kind != "text" && (len(req.Paths) == 0 || req.Paths[0] == "") {
			return fail(say("session.menu.nothing_selected", "Nothing is selected", "Answer to a right click on the list when a context menu has nothing to act on: no item selected, or no folder open.")), http.StatusConflict
		}
		// The menu stays open as long as the user likes: do not wait for it.
		go a.Menu(req)
		return map[string]bool{"shown": true}, 0
	})
	post(mux, "/api/tags", a, func(struct{}) (any, int) { return a.fileTags() }) // what the selected file holds: filetags.go
	post(mux, "/api/zoom", a, func(in struct {
		Change string `json:"change"` // in, out or reset
	}) (any, int) {
		if a.ShowZoom == nil {
			return fail(say("session.zoom.unavailable", "This window does not zoom", "Answer to Zoom In, Zoom Out or Actual Size where the window's contents cannot be shown larger or smaller.")), http.StatusNotImplemented
		}
		if in.Change != ZoomIn && in.Change != ZoomOut && in.Change != ZoomReset {
			return fail("There is no zoom called " + in.Change), http.StatusBadRequest
		}
		level := a.changeZoom(in.Change)
		go a.ShowZoom() // it reads the size itself, so the last change wins
		return map[string]float64{"zoom": level}, 0
	})
	mux.HandleFunc("GET /api/icon", func(w http.ResponseWriter, r *http.Request) {
		found := a.fileIcon(r.URL.Query().Get("ext"), r.URL.Query().Get("kind") == "folder")
		w.Header().Set("Content-Type", found.mime)
		w.Header().Set("Cache-Control", "max-age=3600")
		_, _ = w.Write(found.data)
	})
	post(mux, "/api/import", a, func(in struct {
		Text string `json:"text"`
	}) (any, int) {
		p, ps := importText(in.Text)
		if core.HasErrors(ps) {
			out := []Problem{}
			for _, problem := range ps {
				out = append(out, Problem{Code: problem.Code, Severity: string(problem.Severity), Message: said(problem), Path: problem.Path})
			}
			return map[string]any{"problems": out}, http.StatusUnprocessableEntity
		}
		if noRules(p) {
			// Taken for a chain, it would clear the rules.
			return fail(say("session.import.no_rules", "This text holds no rules. The rules were left as they are", "Shown in the import/export dialog, or in the AI dialog, when the text to import holds no rules; the rules in use stay.")), http.StatusUnprocessableEntity
		}
		a.setChain(p, nil, nil)
		a.forgetFilters()
		return a.state(), 0
	})
	post(mux, "/api/reset", a, func(struct{}) (any, int) {
		a.setChain(&core.Protocol{Version: core.Version}, nil, nil)
		a.forgetFilters()
		return a.state(), 0
	})
	post(mux, "/api/rename", a, func(in struct {
		Revision    int  `json:"revision"`
		OnlyChanges bool `json:"only_changes"`
		// Incomplete is the user's yes to renaming a list that is not
		// whole: see Preview.Incomplete.
		Incomplete bool `json:"incomplete"`
	}) (any, int) {
		report, ok := a.rename(in.Revision, in.Incomplete)
		if !ok {
			return fail(say("session.rename.list_changed", "The list changed in the meantime. Check it and rename again", "Shown at the foot of the window when Rename is refused because the list of names changed after it was last shown.")), http.StatusConflict
		}
		return map[string]any{"report": reported(report), "unrestored": unrestoredFiles(report), "preview": a.preview(true, in.OnlyChanges)}, 0
	})
	post(mux, "/api/undo", a, func(in struct {
		OnlyChanges bool `json:"only_changes"`
	}) (any, int) {
		report, ok := a.undo()
		if !ok {
			return fail(say("session.undo.nothing", "There is nothing to undo", "Shown at the foot of the window when Undo Rename is asked and no rename is left to take back.")), http.StatusConflict
		}
		return map[string]any{"report": reported(report), "unrestored": unrestoredFiles(report), "preview": a.preview(true, in.OnlyChanges)}, 0
	})
	return plainPaths(sameOrigin(mux))
}

// moveOn answers with a small page that goes to another address by itself:
// what a redirect would do, for a web view that follows none.
func moveOn(w http.ResponseWriter, address string) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprintf(w, `<!doctype html><meta charset="utf-8"><title>`+Tagline+`</title>`+
		`<meta http-equiv="refresh" content="0; url=%[1]s"><script>location.replace(%[1]q)</script>`, address)
}

// export writes the chain in every notation of the import/export dialog.
//
// A command has no words for an action that this version does not know, as
// a config file of a later version may hold: it would leave the action's
// settings out, and say nothing. So no command is written then, and
// problem says why. A config file keeps such an action as it is.
func (a *App) export() map[string]string {
	var yaml, js bytes.Buffer
	_ = core.Save(&yaml, a.chain, core.YAML)
	_ = core.Save(&js, a.chain, core.JSON)
	out := map[string]string{"yaml": yaml.String(), "json": js.String()}
	for _, step := range a.chain.Actions {
		if unknown, ok := step.Action.(*core.Unknown); ok {
			out["sh"], out["powershell"] = "", ""
			out["problem"] = say("session.export.unknown_action",
				"This version has no action called {action}, so these rules cannot be written as a command. Show them as a config file (YAML) instead",
				"Shown in the import/export dialog in place of a command when a rule is of a type this version does not have; {action} is the type's name.",
				"action", unknown.TypeName)
			return out
		}
	}
	out["sh"], out["powershell"] = core.ToCommandLine(a.chain, core.Sh), core.ToCommandLine(a.chain, core.PowerShell)
	return out
}

// isFolder reports whether a path that a page sent is a full path to a
// folder that is there.
func isFolder(name string) bool {
	info, err := os.Stat(name)
	return filepath.IsAbs(name) && err == nil && info.IsDir()
}

// plainPaths keeps the mux from redirecting: it would send an address
// with "..", "//" and the like to its plain form. Pages never ask for
// such an address, so it is simply not found. An address with no path at
// all is the start page.
func plainPaths(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "" {
			r = r.Clone(r.Context())
			r.URL.Path = "/"
		}
		plain := path.Clean(r.URL.Path)
		if plain != "/" && strings.HasSuffix(r.URL.Path, "/") {
			plain += "/"
		}
		if plain != r.URL.Path {
			http.NotFound(w, r)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// servePages answers with the files of the frontend. A path that ends in
// "/" is that folder's index.html. Anything else that is not a file is
// simply not found: see Handler for why nothing is redirected.
func servePages(pages fs.FS) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" || strings.HasSuffix(name, "/") {
			name += "index.html"
		}
		if !fs.ValidPath(name) {
			http.NotFound(w, r)
			return
		}
		file, err := pages.Open(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		defer file.Close()
		info, err := file.Stat()
		content, seekable := file.(io.ReadSeeker)
		if err != nil || info.IsDir() || !seekable {
			http.NotFound(w, r)
			return
		}
		// The files are local, so always ask again: an edit shows on reload.
		w.Header().Set("Cache-Control", "no-cache")
		http.ServeContent(w, r, name, info.ModTime(), content)
	})
}

// fail is a refusal. Its message is in the language the session speaks
// when say wrote it; what it quotes from elsewhere stays as it is.
func fail(message string) map[string]string {
	return map[string]string{"error": message}
}

// reported is what a rename or an undo did, with its problems in the
// language the session speaks.
func reported(report core.ApplyReport) core.ApplyReport {
	report.Problems = slices.Clone(report.Problems)
	for i := range report.Problems {
		report.Problems[i].Message = said(report.Problems[i])
	}
	return report
}

// Unrestored is a file that did not get back what it held before a run
// wrote into it: it is as the undo found it.
type Unrestored struct {
	Name string `json:"name"`
	// Reason is why, in the language the session speaks: the end of a
	// sentence, as after a colon.
	Reason string `json:"reason"`
}

// unrestoredFiles lists such files of a run or of its undo, for the dialog
// that names them.
func unrestoredFiles(report core.ApplyReport) []Unrestored {
	files := []Unrestored{}
	for _, p := range report.Problems {
		if p.Code == "tags.unrestored" {
			words := wordsOf(speaking())
			files = append(files, Unrestored{Name: p.Value(words, "name"), Reason: p.Value(words, "reason")})
		}
	}
	return files
}

func reply(w http.ResponseWriter, value any, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	if status != 0 {
		w.WriteHeader(status)
	}
	_ = json.NewEncoder(w).Encode(value)
}

// locked runs a handler with the session locked.
func (a *App) locked(fn func(r *http.Request) (any, int)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		value, status := func() (value any, status int) {
			a.mu.Lock()
			// A handler that fails must not leave the session locked: every
			// later request would wait for ever.
			defer a.mu.Unlock()
			defer func() {
				if failure := recover(); failure != nil {
					value, status = fail(say("session.request.failed", "Something went wrong: {reason}", "Shown where a request's error shows, such as the foot of the window, after an unexpected fault; {reason} is the technical reason, in English.", "reason", failure)), http.StatusInternalServerError
				}
			}()
			return fn(r)
		}()
		reply(w, value, status)
	}
}

// post registers a handler that reads its input from a JSON body.
func post[In any](mux *http.ServeMux, route string, a *App, fn func(In) (any, int)) {
	mux.HandleFunc("POST "+route, a.locked(func(r *http.Request) (any, int) {
		var in In
		if err := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 4<<20)).Decode(&in); err != nil {
			return fail("The request could not be read: " + err.Error()), http.StatusBadRequest
		}
		return fn(in)
	}))
}

// sameOrigin refuses requests that another web page made. The API can
// rename files, so only the app's own pages may call it.
func sameOrigin(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if origin := r.Header.Get("Origin"); origin != "" && strings.HasPrefix(r.URL.Path, "/api/") {
			if u, err := url.Parse(origin); err != nil || u.Host != r.Host {
				http.Error(w, "cross-origin request refused", http.StatusForbidden)
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// Place is a folder offered in the tree.
type Place struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// places lists where a user starts from: the home folders and the disks,
// mounted network shares included.
func places() []Place {
	out := []Place{}
	if home, err := os.UserHomeDir(); err == nil {
		out = append(out, Place{say("session.places.home", "Home", "Name of the user's personal folder, the first entry of the folder tree at the left of the window; not a start page."), home})
		folders := []string{}
		for _, name := range []string{"Desktop", "Documents", "Downloads", "Pictures", "Music", "Movies", "Videos"} {
			folders = append(folders, filepath.Join(home, name))
		}
		if runtime.GOOS == "linux" {
			folders = homeFolders(home, os.Getenv) // named in the system's language
		}
		for _, folder := range folders {
			if info, err := os.Stat(folder); err == nil && info.IsDir() {
				out = append(out, Place{filepath.Base(folder), folder})
			}
		}
	}
	if runtime.GOOS == "windows" {
		for letter := 'A'; letter <= 'Z'; letter++ {
			root := string(letter) + `:\`
			if _, err := os.Stat(root); err == nil {
				out = append(out, Place{root, root})
			}
		}
		return out
	}
	out = append(out, Place{say("session.places.computer", "Computer", "Name of the whole disk in the folder tree at the left of the window, on a Mac and on Linux."), "/"})
	if runtime.GOOS == "linux" {
		return append(out, mounted(mountFolders(os.Getenv))...)
	}
	return append(out, mounted([]string{"/Volumes"})...)
}

// subfolders lists the folders inside a folder, for the tree. It reads
// the folder once and asks nothing about each entry, which keeps it quick
// on a network share.
func subfolders(folder string, hidden bool) []Place {
	out := []Place{}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return out
	}
	for _, e := range entries {
		if !hidden && core.IsHidden(e) { // as the list does: a dot name, or the hidden mark of Windows
			continue
		}
		isDir := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			if info, err := os.Stat(filepath.Join(folder, e.Name())); err == nil {
				isDir = info.IsDir()
			}
		}
		if isDir {
			out = append(out, Place{e.Name(), filepath.Join(folder, e.Name())})
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out
}
