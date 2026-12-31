// Package gui is the application behind the window: the session (chain,
// folder, preview, undo) and the HTTP API the pages call. It has no window
// of its own, so the same handler runs inside the native shell, in a
// browser during development, and in tests.
//
// The shell owns the chain. A mode is a page that shows it through a
// projection, so switching modes never loses a rule.
package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"brr/ai"
	"brr/core"
	"brr/panels"

	"golang.org/x/text/unicode/norm"
)

// Mode is one way to show and edit the chain, like the basic and
// scientific modes of a calculator.
type Mode struct {
	ID          string `json:"id"`
	Title       string `json:"title"`
	Description string `json:"description"`
	// Projection names how the mode maps its controls to the chain.
	Projection string `json:"projection"`
	// Key is the digit that, with Cmd or Ctrl, switches to the mode. The
	// menu and the list of modes show the modes in the order of their keys.
	Key string `json:"key"`
}

// Modes lists the modes, the default first. Adding one means adding an
// entry here and a folder under frontend/modes.
var Modes = []Mode{
	{"classic", "Classic", "Every rule in a panel, all on one screen: rules in use stand out, changes are marked, conflicts are caught first", "panels", "2"},
	{"recipe", "Recipe", "Steps added one at a time: every action is a click away, and only the steps in use show their options", "steps", "1"},
}

// ModesByKey lists the modes as a menu shows them: by their keys.
func ModesByKey() []Mode {
	out := slices.Clone(Modes)
	slices.SortStableFunc(out, func(a, b Mode) int { return strings.Compare(a.Key, b.Key) })
	return out
}

func modeByID(id string) (Mode, bool) {
	for _, m := range Modes {
		if m.ID == id {
			return m, true
		}
	}
	return Mode{}, false
}

// settings are remembered between runs, in settings.json of the state
// folder. The rules are kept beside it, in rules.json: see keepRules. The
// selection is not kept: a run starts with nothing selected.
type settings struct {
	Mode   string  `json:"mode"`
	Folder string  `json:"folder"`
	Layout Layout  `json:"layout"`
	Window *Window `json:"window,omitempty"`
	// Zoom is how large the pages are shown; 0 is their actual size. See zoom.go.
	Zoom float64 `json:"zoom,omitempty"`
	// Theme is "light" or "dark"; empty follows the system. See themes.go.
	Theme string `json:"theme,omitempty"`
	// Language is the tag of a language, such as "pt-BR"; empty follows
	// the system. See locale.go.
	Language string `json:"language,omitempty"`
	// Highlight is how the list finds what changes in a name: "compare",
	// or empty for what each rule did. See highlight.go.
	Highlight string `json:"highlight,omitempty"`
	// Filters is the Filters panel as it was switched off, with what it
	// held: see keepFilters.
	Filters *panels.Filters `json:"filters,omitempty"`
	// Assist is the model that AI assist used last: the picker offers it first. See assist.go.
	Assist string `json:"assist,omitempty"`
	// Services is, for each AI service on the internet, the model to ask
	// and the address of a server of the user's own. Their keys are not
	// here: see assist_remote.go.
	Services map[string]ServiceChoice `json:"services,omitempty"`
}

// Layout is how the pages were left. It is the same in every mode.
type Layout struct {
	Tree TreeLayout `json:"tree"`
	// OnlyChanges is the "Show changes only" switch.
	OnlyChanges bool `json:"only_changes"`
	// TransferAs is the notation last chosen in the import/export dialog.
	TransferAs string `json:"transfer_as,omitempty"`
	// RecipeTree says that the Recipe mode shows the folder tree, which it
	// keeps out of the way until asked.
	RecipeTree bool `json:"recipe_tree,omitempty"`
	// Columns is the width of each column of the list, in pixels, from the
	// left; 0 is the width the mode gives the column.
	Columns []int `json:"columns,omitempty"`
	// SkipUpdateWarning says that a run which writes into the files starts
	// without the question that warns of it: "Do not ask again" was ticked.
	SkipUpdateWarning bool `json:"skip_update_warning,omitempty"`
}

// TreeLayout is the state of the folder tree.
type TreeLayout struct {
	// Open names the folders that are open, as the pages name them.
	Open []string `json:"open"`
	// Width is in pixels; 0 is the width the mode gives the tree.
	Width int `json:"width,omitempty"`
	// Top and Left say how far the tree is scrolled.
	Top  int `json:"top,omitempty"`
	Left int `json:"left,omitempty"`
}

// Window is where the window was on the screen, and how large.
type Window struct {
	X         int  `json:"x"`
	Y         int  `json:"y"`
	Width     int  `json:"width"`
	Height    int  `json:"height"`
	Maximised bool `json:"maximised,omitempty"`
}

// Limits on what a page may ask to keep.
const (
	maxOpenFolders = 400
	maxKeyLength   = 8192
	minTreeWidth   = 140
	maxColumns     = 12
	minColumnWidth = 24
	maxColumnWidth = 4000
	maxTreeWidth   = 520
)

// tidy brings a layout within the limits, whatever a page sent.
func (l Layout) tidy() Layout {
	open := []string{}
	for _, key := range l.Tree.Open {
		if key != "" && len(key) <= maxKeyLength && len(open) < maxOpenFolders {
			open = append(open, key)
		}
	}
	l.Tree.Open = open
	if l.Tree.Width != 0 {
		l.Tree.Width = min(maxTreeWidth, max(minTreeWidth, l.Tree.Width))
	}
	l.Tree.Top, l.Tree.Left = max(0, l.Tree.Top), max(0, l.Tree.Left)
	switch l.TransferAs {
	case "sh", "powershell", "yaml", "json":
	default:
		l.TransferAs = ""
	}
	columns, set := []int{}, false
	for i, width := range l.Columns {
		if i == maxColumns {
			break
		}
		if width != 0 {
			width, set = min(maxColumnWidth, max(minColumnWidth, width)), true
		}
		columns = append(columns, width)
	}
	if l.Columns = nil; set {
		l.Columns = columns
	}
	return l
}

// maxItems caps the rows sent to the page. The counts cover every file.
const maxItems = 3000

// App is one session.
type App struct {
	// Browse, if set, asks the user for a folder with the system's dialog.
	Browse func() (string, bool)
	// PickFile, if set, asks the user for a file with the system's dialog,
	// which opens in dir.
	PickFile func(dir string) (string, bool)
	// SaveFile, if set, asks the user where to save a file, with the
	// system's dialog, which offers name.
	SaveFile func(name string) (string, bool)
	// Icon, if set, gives the system's icon for a kind of file, as a PNG of
	// size by size pixels. ext is the extension without its dot. Without
	// it, or when it fails, the pages get a plain icon that is built in.
	Icon func(ext string, folder bool, size int) ([]byte, error)
	// Menu, if set, shows the system's context menu that a page asked for.
	Menu func(MenuRequest)
	// ModeChanged, if set, is told when a page switched the mode, so that
	// the menu bar can mark the same one.
	ModeChanged func(id string)
	// UndoChanged, if set, is told when Undo comes to take back another
	// kind of run: one that wrote into files, or one that only renamed.
	// The menu bar names its entry after it: see UndoUpdates.
	UndoChanged func()
	// ShowZoom, if set, shows the pages at the size Zoom returns: the
	// window's web view does. A page asks for another size with its keys.
	ShowZoom func()
	// systemLanguages are the languages the system prefers, the first one
	// first: see SetSystemLanguages in locale.go.
	systemLanguages []string
	// About is what the About screen shows of the program: see about.go.
	About About
	// Models, if set, are the models that AI assist offers, in place of
	// the ones of this computer: see assist.go.
	Models []ai.Provider
	// Keys, if set, keeps the keys of the AI services on the internet
	// where the system keeps secrets. Without it a key cannot be kept, and
	// only one in the environment serves. See assist_remote.go.
	Keys ai.Keys
	// OpenURL, if set, opens a page in the user's browser.
	OpenURL func(address string) error
	// Releases, if set, answers in place of GitHub when the page of the
	// app's latest release is asked for, with the status of the answer and
	// the address it sends on to. The tests and the window check set it.
	// See update.go.
	Releases func(ctx context.Context) (status int, location string, err error)
	// ReadText, if set, reads the text printed in a picture, quickly, and
	// ReadTextWell, if set, does so slower and better: the page numbers of
	// scanned pages are read with them. Without ReadText the pages do not
	// offer the tokens that need it. See pages.go.
	ReadText, ReadTextWell core.TextReader
	// CLI, if set, is the command line tool that came with the app: the
	// menu's Command Line Tool… has a terminal find it. See cli.go.
	CLI CLI

	mu       sync.Mutex
	stateDir string
	settings settings

	chain   *core.Protocol
	fields  panels.Fields    // where each part of the chain came from, when panels wrote it
	invalid []panels.Invalid // panel values that could not be put in the chain
	// unread is what could not be read in a chain that a page sent as
	// steps; waiting names its steps that still lack a value. See steps.go.
	unread  []core.Problem
	waiting map[int]waiting
	rules   []byte   // the chain as rules.json has it
	saved   []Recipe // the saved recipes, as their folder was last read: see recipes.go
	// strange is true while rules.json holds what this run could not read,
	// rules of a later version perhaps: see keepRules.
	strange bool

	folder       string
	input        core.Input
	scanProblems []core.Problem
	scanned      string // what input was read for: folder and selection; watch.go reads the same again
	scans        int    // how often the folder was read: the ids of rows hold for one reading
	cancelScan   context.CancelFunc
	tags         map[string]songTags // the tags of the songs read so far, by full path: see tags.go
	pages        map[string]pageRead // what was read of the scanned pages so far, by full path: see pages.go
	work         working             // what takes a while, for the loader of the pages: see working.go

	// reading is held while the folder is read to see whether it changed, and
	// while a rename or an undo changes it: see watch.go.
	reading sync.Mutex

	// selected holds the files to rename, by full path. Only they get new
	// names; the selection follows a file through a rename and its undo.
	selected map[string]bool

	plan      core.Plan
	planValid bool
	revision  int
	journals  []string            // renames of this session that can be undone, oldest first
	renamed   []map[string]string // for each journal: what it renamed, new path → old path
	wrote     []bool              // for each journal: whether files still hold what its run wrote into them
	undoTold  bool                // what UndoChanged was last told of: see undoKind
	// spent is true from a rename until a rule or the selection changes.
	// The rules stay set after a rename, so renaming again would add a
	// prefix twice: every mode's Rename waits while this is true.
	spent bool
	// renaming, if set, is told after each step of a rename: how many are
	// done, of how many. Tests change the folder halfway with it.
	renaming func(done, total int)

	iconMu sync.Mutex
	icons  map[string]icon

	assist assist // AI assist: its models, and a download under way
}

// New starts a session. stateDir is where settings and journals are kept.
func New(stateDir string) *App {
	a := &App{stateDir: stateDir, chain: &core.Protocol{Version: core.Version}}
	if data, err := os.ReadFile(a.settingsFile()); err == nil {
		// A file that cannot be read is like no file: the defaults apply.
		if json.Unmarshal(data, &a.settings) != nil {
			a.settings = settings{}
		}
	}
	if _, ok := modeByID(a.settings.Mode); !ok {
		a.settings.Mode = Modes[0].ID
	}
	a.assist.choices = maps.Clone(a.settings.Services)
	a.speak()
	a.settings.Layout = a.settings.Layout.tidy()
	if info, err := os.Stat(a.settings.Folder); err == nil && info.IsDir() {
		a.folder = a.settings.Folder
	} else if home, err := os.UserHomeDir(); err == nil {
		a.folder = home
	}
	// The rules of the last run. A file that cannot be read is like no
	// file: the run starts with no rules.
	if data, err := os.ReadFile(a.rulesFile()); err == nil && readable(data) {
		a.readChain(data)
	} else if err == nil && len(bytes.TrimSpace(data)) > 0 {
		a.strange = true
	}
	a.rules = a.rulesJSON()
	return a
}

// readable reports whether rules that another run kept can be shown by
// this one: the file reads, and no step is of a type unknown here, as a
// step of a later version would be.
func readable(rules []byte) bool {
	p, _, problems := core.Load(bytes.NewReader(rules), core.JSON, "")
	if core.HasErrors(problems) || later(p) {
		return false
	}
	for _, step := range p.Actions {
		if step.Action == nil {
			return false
		}
		if _, ok := core.Lookup(step.Action.Type()); !ok {
			return false
		}
	}
	return true
}

// later reports whether a chain says it is of another version than this
// program reads. Its steps may mean something else, whatever they look like.
func later(p *core.Protocol) bool { return p.Version != 0 && p.Version != core.Version }

func (a *App) settingsFile() string { return filepath.Join(a.stateDir, "settings.json") }
func (a *App) rulesFile() string    { return filepath.Join(a.stateDir, "rules.json") }

// write stages a private file in the destination directory. Each writer
// gets its own temporary name, even when two windows save at once.
func (a *App) write(file string, data []byte) error {
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	next, err := os.CreateTemp(dir, ".brr-*.tmp")
	if err != nil {
		return err
	}
	if _, err = next.Write(data); err == nil {
		err = next.Close()
	} else {
		next.Close()
	}
	if err == nil {
		err = os.Rename(next.Name(), file)
	}
	if err != nil {
		_ = os.Remove(next.Name())
	}
	return err
}

// saveSettings writes the settings to settings.json.
func (a *App) saveSettings() {
	a.settings.Folder = a.folder
	data, _ := json.MarshalIndent(a.settings, "", "  ")
	_ = a.write(a.settingsFile(), append(data, '\n'))
}

// rulesJSON is the chain as it is kept between runs: a config file in
// JSON, which the command line runs too. A step that waits for a value is
// written as the page has it, switched on: readChain switches it off again.
func (a *App) rulesJSON() []byte {
	kept := *a.chain
	if len(a.waiting) > 0 {
		kept.Actions = slices.Clone(a.chain.Actions)
		for i := range a.waiting {
			if i < len(kept.Actions) {
				kept.Actions[i].Enabled = true
			}
		}
	}
	var out bytes.Buffer
	_ = core.Save(&out, &kept, core.JSON)
	return out.Bytes()
}

// keepRules writes the chain to rules.json when it changed, so that the
// next run starts with the same rules.
//
// A file that this run could not read may hold the rules of a later
// version, or ones that a slip of the hand broke. The first write would
// replace them for good, so the file is kept first, as rules.json.bak.
func (a *App) keepRules() {
	if data := a.rulesJSON(); !bytes.Equal(data, a.rules) {
		if a.strange {
			original, err := os.ReadFile(a.rulesFile())
			if err != nil || a.write(a.rulesFile()+".bak", original) != nil {
				return // keep the only copy and retry on the next preview
			}
			a.strange = false
		}
		if a.write(a.rulesFile(), data) == nil {
			a.rules = data
		}
	}
}

// keepFilters remembers the Filters panel while it is switched off. The
// chain then holds no filter, so it cannot say what the panel holds: the
// settings do, and state gives it back to the panel, still off. A panel
// that is on is in the chain, and one that is off with nothing set holds
// nothing to keep: for those, what was kept is forgotten.
func (a *App) keepFilters(f panels.Filters) {
	unset := panels.Default().Filters
	unset.On = false
	var kept *panels.Filters
	if !f.On && f != unset {
		kept = &f
	}
	if was := a.settings.Filters; (kept == nil) != (was == nil) || kept != nil && *kept != *was {
		a.settings.Filters = kept
		a.saveSettings()
	}
}

// forgetFilters drops the Filters panel that was kept switched off: other
// rules took the place of the ones it belonged to.
func (a *App) forgetFilters() { a.keepFilters(panels.Filters{On: true}) }

// Rules returns the chain as a config file in YAML.
func (a *App) Rules() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	var out bytes.Buffer
	_ = core.Save(&out, a.chain, core.YAML)
	return out.String()
}

// Window returns where the window was when it was last moved or resized.
func (a *App) Window() (Window, bool) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.settings.Window == nil {
		return Window{}, false
	}
	return *a.settings.Window, true
}

// SetWindow remembers where the window is.
func (a *App) SetWindow(w Window) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.settings.Window != nil && *a.settings.Window == w {
		return
	}
	a.settings.Window = &w
	a.saveSettings()
}

// Layout returns how the pages were left.
func (a *App) Layout() Layout {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings.Layout
}

// setLayout remembers how the pages look.
func (a *App) setLayout(l Layout) Layout {
	a.settings.Layout = l.tidy()
	a.saveSettings()
	return a.settings.Layout
}

// Mode returns the id of the current mode.
func (a *App) Mode() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.settings.Mode
}

// SetMode switches mode. The chain is untouched.
func (a *App) SetMode(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if _, ok := modeByID(id); !ok {
		return false
	}
	a.settings.Mode = id
	a.saveSettings()
	return true
}

// Open makes a folder the one whose contents are renamed.
func (a *App) Open(folder string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.open(folder, false)
}

// open shows another folder, and says why not when it cannot: a path that
// is no folder leaves the session where it is, with its selection, and is
// not kept for the next run.
func (a *App) open(folder string, typed bool) (problem string) {
	if strings.TrimSpace(folder) == "" {
		return "" // nothing was typed: not the folder the program was started in
	}
	// "~" is the home folder; "~name" is a folder of that name.
	if folder == "~" || strings.HasPrefix(folder, "~/") || strings.HasPrefix(folder, "~"+string(filepath.Separator)) {
		if home, err := os.UserHomeDir(); err == nil {
			folder = home + folder[1:]
		}
	}
	if abs, err := filepath.Abs(folder); err == nil {
		folder = abs
	}
	switch info, err := os.Stat(folder); {
	case os.IsNotExist(err):
		return say("session.folder.missing", "There is no folder {path}", "Answer when the folder asked for, by a typed path or a right click in the folder tree, is not on disk; {path} is the folder's full path.", "path", folder)
	case err != nil:
		if failed := (*os.PathError)(nil); errors.As(err, &failed) {
			err = failed.Err
		}
		return say("session.folder.unreadable", "Cannot open {path}: {reason}",
			"Answer when the folder asked for cannot be opened; {path} is the folder's full path, {reason} what the system said, left as it is.",
			"path", folder, "reason", err)
	case !info.IsDir():
		return say("session.folder.is_file", "{path} is a file, not a folder",
			"Answer when the path asked for as a folder is a file; {path} is the full path.", "path", folder)
	}
	if typed {
		folder = spelled(folder)
	}
	if folder != a.folder {
		a.selected = nil // the selection belongs to the folder it was made in
		a.spent = false
		a.forgetPages() // and so do the pages that were read: see pages.go
	}
	a.folder = folder
	a.saveSettings()
	return ""
}

// spelled returns a path with each of its names written the way its
// folder lists it. A disk that ignores case opens "/users/me" as well, and
// the tree would then show the same folder twice, under two spellings.
func spelled(path string) string {
	root := filepath.VolumeName(path) + string(filepath.Separator)
	out := root
	for _, name := range strings.Split(strings.TrimPrefix(path, root), string(filepath.Separator)) {
		if name != "" {
			out = filepath.Join(out, listed(out, name))
		}
	}
	return out
}

// listed is a name as its folder lists it: the name itself, or the one
// that differs from it only in case or in the form of its accents.
func listed(folder, name string) string {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return name
	}
	found := name
	for _, e := range entries {
		if e.Name() == name {
			return name
		}
		if found == name && strings.EqualFold(norm.NFC.String(e.Name()), norm.NFC.String(name)) {
			found = e.Name()
		}
	}
	return found
}

// setChain replaces the chain. fields and invalid come from the panels
// when they wrote it, and are nil for an imported chain.
func (a *App) setChain(p *core.Protocol, fields panels.Fields, invalid []panels.Invalid) {
	if a.spent && written(a.chain) != written(p) {
		a.spent = false // other rules: renaming again is no repeat
	}
	a.chain, a.fields, a.invalid = p, fields, invalid
	a.unread, a.waiting = nil, nil
	if p.Select != nil || p.GroupByStem {
		a.forgetFilters() // the chain has a filter in use now
	}
}

// written is a chain as text, to tell whether two are the same.
func written(p *core.Protocol) string {
	if p == nil {
		return ""
	}
	var out bytes.Buffer
	_ = core.Save(&out, p, core.JSON)
	return out.String()
}

// scan reads the folder, unless nothing that decides its result changed.
func (a *App) scan(force bool) {
	sel, _ := json.Marshal(a.chain.Select)
	key := a.folder + "\x00" + string(sel)
	if !force && key == a.scanned {
		return
	}
	if a.cancelScan != nil {
		a.cancelScan()
	}
	ctx, cancel := context.WithCancel(context.Background())
	a.cancelScan = cancel
	a.input, a.scanProblems = core.Scan(ctx, core.ScanOptions{In: []string{a.folder}, Select: a.chain.Select})
	a.scanned = key
	a.scans++
	a.giveTags()
	a.givePages()
}

// markSelected tells the engine which files are selected, and forgets the
// selected files that are no longer there, as when a filter hides them. It
// returns how many it forgot.
func (a *App) markSelected() (gone int) {
	a.input.Selected = make([]bool, len(a.input.Files))
	kept := make(map[string]bool, len(a.selected))
	for i := range a.input.Files {
		f := &a.input.Files[i]
		if path := filepath.Join(f.Dir, f.Name); a.selected[path] {
			a.input.Selected[i], kept[path] = true, true
		}
	}
	gone = len(a.selected) - len(kept)
	a.selected = kept
	return gone
}

// SelectRequest changes which files are to be renamed.
type SelectRequest struct {
	// Op is set, add, remove, all or none.
	Op string `json:"op"`
	// IDs are ids of rows. They hold for one reading of the folder, which
	// Scan names; a request about an older reading changes nothing.
	IDs  []int `json:"ids"`
	Scan int   `json:"scan"`
}

func (a *App) selectFiles(req SelectRequest) {
	a.spent = false
	a.scan(false)
	path := func(i int) string { return filepath.Join(a.input.Files[i].Dir, a.input.Files[i].Name) }
	switch req.Op {
	case "all":
		a.selected = make(map[string]bool, len(a.input.Files))
		for i := range a.input.Files {
			a.selected[path(i)] = true
		}
		return
	case "none":
		a.selected = nil
		return
	}
	if req.Scan != a.scans {
		return
	}
	if req.Op == "set" || a.selected == nil {
		a.selected = map[string]bool{}
	}
	for _, id := range req.IDs {
		if id < 0 || id >= len(a.input.Files) {
			continue
		}
		if req.Op == "remove" {
			delete(a.selected, path(id))
		} else {
			a.selected[path(id)] = true
		}
	}
}

// moveSelection follows files to their new names: moved maps the paths of
// a plan to the ones it gives them, or the other way round for its undo.
func (a *App) moveSelection(moved map[string]string, undo bool) {
	next := make(map[string]bool, len(a.selected))
	for path := range a.selected {
		next[follow(path, moved, undo)] = true
	}
	a.selected = next
}

// follow gives the path of an item after a rename: its name may be
// another, and so may those of the folders above it. A plan names every
// item under its folder as that was called before the rename, so an undo
// looks an item up under the name its folder has again.
func follow(path string, moved map[string]string, undo bool) string {
	dir := filepath.Dir(path)
	if dir == path {
		return path
	}
	folder := follow(dir, moved, undo)
	key := path
	if undo {
		key = filepath.Join(folder, filepath.Base(path))
	}
	if to, ok := moved[key]; ok {
		return filepath.Join(folder, filepath.Base(to))
	}
	return filepath.Join(folder, filepath.Base(path))
}

// Item is one row of the file list.
type Item struct {
	// ID names the row in a SelectRequest.
	ID  int    `json:"id"`
	Dir string `json:"dir,omitempty"` // relative to the folder, when in a subfolder
	// Selected items are the ones that are renamed.
	Selected bool   `json:"selected"`
	From     string `json:"from"`
	To       string `json:"to"`
	IsDir    bool   `json:"is_dir"`
	Size     int64  `json:"size"`
	Modified string `json:"modified"`
	Created  string `json:"created"`
	// Problem is why the item cannot be renamed, or a warning about its
	// new name. Severity is "error" or "warning".
	Problem  string `json:"problem,omitempty"`
	Code     string `json:"code,omitempty"`
	Severity string `json:"severity,omitempty"`
	// FromMarks and ToMarks are the two names in runs of characters, each
	// with what the rules did to it and the step that did: for an item
	// that changes, when the marks are made by rule. See highlight.go.
	FromMarks []core.Mark `json:"from_marks,omitempty"`
	ToMarks   []core.Mark `json:"to_marks,omitempty"`
	// Tags is what the rules write into the file: each tag with the value
	// it holds and the one it gets. The page names the tags in words.
	Tags []core.TagChange `json:"tags,omitempty"`
}

// Problem is a problem with the chain or the folder, with the control it
// belongs to when a panel wrote that part of the chain.
type Problem struct {
	Code     string `json:"code"`
	Severity string `json:"severity"`
	Message  string `json:"message"`
	Path     string `json:"path,omitempty"`
	Field    string `json:"field,omitempty"`
}

// Step is one step of the chain, in words and as a command.
type Step struct {
	Type    string `json:"type"`
	Label   string `json:"label"`
	Command string `json:"command"`
	Enabled bool   `json:"enabled"`
	Panel   string `json:"panel,omitempty"`
	// Changes is how many names the step changed.
	Changes int `json:"changes"`
	// Waiting names the attribute a step still lacks: it is on, and does
	// nothing until that is filled in. Why says so in the engine's words.
	Waiting string `json:"waiting,omitempty"`
	Why     string `json:"why,omitempty"`
}

// Preview is what the list shows.
type Preview struct {
	Revision  int       `json:"revision"`
	Scan      int       `json:"scan"` // the reading of the folder that the ids of the items belong to
	Folder    string    `json:"folder"`
	Parent    string    `json:"parent"`
	Items     []Item    `json:"items"`
	Total     int       `json:"total"`
	Selected  int       `json:"selected"` // how many items are selected, shown or not
	Dropped   int       `json:"dropped"`  // how many selected items this answer found gone from the list, as when a filter hides them
	Changes   int       `json:"changes"`
	Updates   int       `json:"updates"` // how many files the rules write into: Rename is Update then, and asks first
	Touched   int       `json:"touched"` // how many items get a new name, are written into, or both
	Conflicts int       `json:"conflicts"`
	Truncated bool      `json:"truncated"`
	Problems  []Problem `json:"problems"`
	Steps     []Step    `json:"steps"`
	CanRename bool      `json:"can_rename"`
	CanUndo   bool      `json:"can_undo"`
	// UndoUpdates says that the run Undo would take back wrote into files:
	// the button is Undo Update then, not Undo Rename.
	UndoUpdates bool `json:"undo_updates"`
	// Spent says that these rules and this selection were just used for a
	// rename: renaming again waits for a change of either.
	Spent bool `json:"spent"`
	// Incomplete says why the list is not whole, where it is not: the
	// first folder, or item in one, that could not be read, in the
	// language the session speaks. What is listed can be renamed all the
	// same, on the user's word: Rename asks first, since the items that
	// are missing get no new name and take no number.
	Incomplete string `json:"incomplete,omitempty"`

	// Suggestions are steps that would tidy the names as they stand, for a
	// mode that shows the chain as steps. See suggest.go.
	Suggestions []Suggestion `json:"suggestions,omitempty"`
	// Recipe names the saved recipe that the chain is, for such a mode.
	Recipe string `json:"recipe,omitempty"`
}

const timeLayout = "2006-01-02 15:04"

// preview rebuilds the plan and describes it. onlyChanges leaves the
// unchanged items out of the rows, not out of the counts. With nothing
// selected nothing changes, and every item is shown, to select from.
//
// Every change of the chain comes through here, so this is also where the
// rules are kept for the next run.
func (a *App) preview(rescan, onlyChanges bool) Preview {
	a.keepRules()
	a.scan(rescan)
	dropped := a.markSelected()
	a.revision++
	out := Preview{Revision: a.revision, Scan: a.scans, Folder: a.folder, Items: []Item{}, Problems: []Problem{}, Steps: a.steps(),
		Selected: len(a.selected), Dropped: dropped, CanUndo: len(a.journals) > 0, UndoUpdates: a.undoUpdates(), Spent: a.spent}
	if parent := filepath.Dir(a.folder); parent != a.folder {
		out.Parent = parent
	}
	for _, p := range a.invalid {
		out.Problems = append(out.Problems, Problem{Code: "field.type", Severity: string(core.SeverityError), Message: p.Message, Field: p.Control})
	}
	for _, p := range a.unread {
		out.Problems = append(out.Problems, Problem{Code: p.Code, Severity: string(p.Severity), Message: said(p), Path: p.Path})
	}
	for _, p := range a.scanProblems {
		out.Problems = append(out.Problems, Problem{Code: p.Code, Severity: string(p.Severity), Message: said(p)})
		if out.Incomplete == "" && p.Severity == core.SeverityError {
			out.Incomplete = said(p)
		}
	}
	chain, problems := core.Compile(a.chain)
	for _, p := range problems {
		out.Problems = append(out.Problems, Problem{Code: p.Code, Severity: string(p.Severity), Message: said(p), Path: p.Path, Field: a.fields.Find(p.Path)})
	}
	a.planValid = chain != nil && len(a.invalid) == 0 && !core.HasErrors(a.unread)
	if a.planValid {
		// What tokens read from inside the selected files, such as a song's
		// tags or the page number of a scanned page: read once for each
		// file, and kept for the next reading of the folder.
		a.prepare(chain, &a.input)
		a.keepTags()
		a.keepPages()
		a.track(&a.input)
		a.plan = chain.Preview(a.input)
		for _, p := range a.plan.Warnings {
			out.Problems = append(out.Problems, Problem{Code: p.Code, Severity: string(p.Severity), Message: said(p), Path: p.Path, Field: a.fields.Find(p.Path)})
		}
	} else {
		// A chain that cannot run changes nothing: show the names as they are.
		a.plan = core.Plan{Items: make([]core.PlanItem, len(a.input.Files))}
		for i, f := range a.input.Files {
			a.plan.Items[i] = core.PlanItem{Dir: f.Dir, From: f.Name, To: f.Name, IsDir: f.IsDir, Source: i}
		}
	}
	for i := range out.Steps {
		if i < len(a.plan.Edits) {
			out.Steps[i].Changes = a.plan.Edits[i]
		}
		// A step that writes a tag changes no name: it counts the files
		// whose tag it writes.
		if tag, ok := a.chain.Actions[i].Action.(*core.SetTag); ok && a.chain.Actions[i].Enabled {
			for n := range a.plan.Items {
				for _, change := range a.plan.Items[n].Tags {
					if change.Field == tag.Field {
						out.Steps[i].Changes++
					}
				}
			}
		}
	}
	out.Total = len(a.plan.Items)
	for i := range a.plan.Items {
		it := &a.plan.Items[i]
		entry := &a.input.Files[it.Source]
		item := Item{ID: it.Source, Selected: a.input.Selected[it.Source], From: it.From, To: it.To, IsDir: it.IsDir,
			Size: entry.Size, Modified: entry.ModTime.Format(timeLayout), FromMarks: it.FromMarks, ToMarks: it.ToMarks, Tags: it.Tags}
		if !entry.Created.IsZero() {
			item.Created = entry.Created.Format(timeLayout)
		}
		if rel, err := filepath.Rel(a.folder, it.Dir); err == nil && rel != "." {
			item.Dir = rel
		}
		for _, p := range it.Issues {
			if item.Problem == "" || (p.Severity == core.SeverityError && item.Severity != string(core.SeverityError)) {
				item.Problem, item.Code, item.Severity = said(p), p.Code, string(p.Severity)
			}
		}
		if it.Changed() {
			out.Changes++
		}
		if it.Updated() {
			out.Updates++
		}
		if it.Changed() || it.Updated() {
			out.Touched++
		}
		if item.Severity == string(core.SeverityError) {
			out.Conflicts++
		}
		if onlyChanges && out.Selected > 0 && !it.Changed() && !it.Updated() && item.Problem == "" {
			continue
		}
		if len(out.Items) < maxItems {
			out.Items = append(out.Items, item)
		} else {
			out.Truncated = true
		}
	}
	out.CanRename = a.planValid && out.Touched > 0 && out.Conflicts == 0
	if mode, _ := modeByID(a.settings.Mode); mode.Projection == "steps" {
		out.Recipe = a.recipeNow()
		if a.planValid {
			out.Suggestions = a.suggestions()
		}
	}
	return out
}

// steps describes the chain step by step.
func (a *App) steps() []Step {
	out := make([]Step, len(a.chain.Actions))
	for i, step := range a.chain.Actions {
		one := &core.Protocol{Version: core.Version, Actions: []core.Step{step}}
		command := strings.TrimPrefix(core.ToCommandLine(one, core.DefaultShell()), core.ProgramName+" ")
		out[i] = Step{Label: describe(step), Command: command, Enabled: step.Enabled, Panel: a.fields[pointer(i)]}
		if step.Action != nil {
			out[i].Type = step.Action.Type()
		}
		if w, ok := a.waiting[i]; ok {
			out[i].Waiting, out[i].Why = w.field, w.why
		}
	}
	return out
}

func pointer(step int) string { return "/actions/" + itoa(step) }

func itoa(n int) string {
	data, _ := json.Marshal(n)
	return string(data)
}

// stepName is the words for a type of step: "remove prefix" for
// remove_prefix.
func stepName(kind string) string { return strings.ReplaceAll(kind, "_", " ") }

// modesSaid is the modes in the language the session speaks.
func modesSaid() []Mode {
	out := slices.Clone(Modes)
	for i := range out {
		out[i].Title, out[i].Description = phrase(ModeTitle(out[i])), phrase(modeDescription(out[i]))
	}
	return out
}

// describe names a step in a few words: its type and its main value.
func describe(step core.Step) string {
	if step.Action == nil {
		return "?"
	}
	label := phrase(actionName(step.Action.Type()))
	if info, ok := core.Lookup(step.Action.Type()); ok {
		if primary := info.PrimaryField(); primary != nil {
			if value := primary.Get(step.Action); value != "" {
				label += " “" + value + "”"
			}
		}
	}
	return label
}

// State is everything a page needs when it loads.
type State struct {
	Mode     string `json:"mode"`
	Modes    []Mode `json:"modes"`
	Platform string `json:"platform"`
	Native   bool   `json:"native"` // a system folder dialog is available
	Menus    bool   `json:"menus"`  // the system's context menus are available
	Zooms    bool   `json:"zooms"`  // the window shows the pages larger or smaller when asked
	Layout   Layout `json:"layout"` // how the pages were left, last run included
	// DateFormats is the list of ways to write a date that a page offers.
	DateFormats []DateFormatGroup `json:"date_formats"`
	// Tokens is what a page offers where a text reads {tokens}, and
	// TokenFields the controls of the panels that do: "" for always, or the
	// switch that must be on. See panels.TokenControls.
	Tokens      []TokenSpec       `json:"tokens"`
	TokenFields map[string]string `json:"token_fields"`
	Panels      panels.State      `json:"panels"`
	Defaults    panels.State      `json:"defaults"` // the state of untouched panels
	// PanelsOK is false when the panels cannot show the chain exactly. The
	// page then lists the steps read-only, so that none is lost.
	PanelsOK bool `json:"panels_ok"`
	// Chain is the chain as steps: the JSON of a config file. See steps.go.
	Chain   json.RawMessage `json:"chain"`
	Preview Preview         `json:"preview"`
}

func (a *App) state() State {
	s := State{Mode: a.settings.Mode, Modes: modesSaid(), Platform: runtime.GOOS, Native: a.Browse != nil, Menus: a.Menu != nil,
		Layout: a.settings.Layout, DateFormats: dateFormats(sampleDate(time.Now().Year())), Defaults: panels.Default(),
		Tokens: a.tokenSpecs(), TokenFields: panels.TokenControls()}
	s.Zooms = a.ShowZoom != nil
	// The page starts from the chain. What the page before it sent, and
	// the chain could not take, is not on show any more.
	a.invalid, a.unread = nil, nil
	// A step that is not filled in yet does nothing, and no panel can show
	// it: the panels show the chain without it. It stays in the chain, for
	// a page of steps, until a panel is edited.
	shown, at := filled(a.chain)
	s.Panels, s.PanelsOK = panels.FromChain(shown)
	if s.PanelsOK && a.fields == nil {
		// An imported chain the panels can show: from now on they own it.
		_, fields, _ := panels.ToChain(s.Panels)
		a.fields = placed(fields, at)
	}
	if kept := a.settings.Filters; kept != nil && s.PanelsOK && a.chain.Select == nil && !a.chain.GroupByStem {
		// The panel was switched off with this in it: see keepFilters.
		s.Panels.Filters = *kept
		s.Panels.Filters.On = false
	}
	s.Chain = a.chainJSON()
	s.Preview = a.preview(false, false)
	return s
}

// rename applies the plan the page last saw. revision guards against a
// page that is a step behind. A list that is not whole is renamed only
// when incomplete says that the user was asked and said yes: a page that
// did not ask saw a list that was whole, and is a step behind too.
func (a *App) rename(revision int, incomplete bool) (core.ApplyReport, bool) {
	if revision != a.revision || !a.planValid || (core.HasErrors(a.scanProblems) && !incomplete) {
		return core.ApplyReport{}, false
	}
	defer a.alone()()
	a.work.say("rename", 0, 0)
	defer a.work.idle()
	report := core.Apply(context.Background(), &a.plan, core.ApplyOptions{JournalDir: filepath.Join(a.stateDir, "history"), Progress: a.work.renaming("rename", a.renaming)})
	if report.Journal == "" || report.RolledBack {
		return report, true // no name changed, or every one was put back
	}
	// A rename that failed puts back the names it had changed. Where it
	// could not, those items keep their new names, and the run is kept like
	// one that worked: Undo tries again to put them back.
	stuck := map[int]bool{}
	for _, p := range report.Problems {
		if p.Code == "rollback.failed" {
			stuck[p.File] = true
		}
	}
	forward, back := map[string]string{}, map[string]string{}
	for i := range a.plan.Items {
		if it := &a.plan.Items[i]; it.Changed() && (report.OK() || stuck[i]) {
			from, to := filepath.Join(it.Dir, it.From), filepath.Join(it.Dir, it.To)
			forward[from], back[to] = to, from
		}
	}
	// What was written into a file is read again: neither its size nor its
	// date need show that it changed.
	for i := range a.plan.Items {
		if it := &a.plan.Items[i]; it.Updated() {
			delete(a.tags, filepath.Join(it.Dir, it.From))
		}
	}
	// So does a run that failed and left a file with what it wrote.
	wrote := report.Updated > 0 || unrestored(report)
	if len(back) == 0 && !wrote {
		return report, true
	}
	a.journals = append(a.journals, report.Journal)
	a.renamed = append(a.renamed, back)
	a.wrote = append(a.wrote, wrote)
	a.undoKind()
	a.moveSelection(forward, false)
	a.moveTags(forward, false)
	a.movePages(forward, false)
	if report.OK() {
		a.spent = true
	}
	return report, true
}

// undo puts back the names of the last rename of this session.
func (a *App) undo() (core.ApplyReport, bool) {
	if len(a.journals) == 0 {
		return core.ApplyReport{}, false
	}
	defer a.alone()()
	last := a.journals[len(a.journals)-1]
	a.work.say("undo", 0, 0)
	defer a.work.idle()
	report := core.Undo(context.Background(), last, core.ApplyOptions{})
	// A busy engine or an unreadable journal changed nothing. Keep the
	// whole run, including tag-only updates, available for a retry.
	if !report.OK() && report.Renamed == 0 && report.Updated == 0 {
		return report, true
	}
	a.journals = a.journals[:len(a.journals)-1]
	back := a.renamed[len(a.renamed)-1]
	a.renamed = a.renamed[:len(a.renamed)-1]
	if a.undoUpdates() {
		// An in-place edit can leave both the size and timestamp unchanged.
		a.forgetTags()
	}
	a.wrote = a.wrote[:len(a.wrote)-1]
	defer a.undoKind()
	a.spent = false
	if !report.OK() {
		// Some items did not go back: follow only those that did.
		// One did if its old name is there again, and its new name is not,
		// or is the same file: a change of case.
		rest := map[string]string{}
		for now, was := range back {
			old, err := os.Lstat(was)
			if left, leftErr := os.Lstat(now); err != nil || leftErr == nil && !os.SameFile(old, left) {
				rest[now] = was
				delete(back, now)
			}
		}
		// The run stays, to be undone again once the cause is gone: the
		// journal says which of its steps are still to put back. A file
		// that did not get back what it held is such a step.
		if stuck := unrestored(report); len(rest) > 0 || stuck {
			a.journals = append(a.journals, last)
			a.renamed = append(a.renamed, rest)
			a.wrote = append(a.wrote, stuck)
		}
	}
	a.moveSelection(back, true)
	a.moveTags(back, true)
	a.movePages(back, true)
	return report, true
}

// unrestored says whether a run or its undo left a file with what was
// written into it: the engine found that the file would not come out as
// it was, and did not touch it.
func unrestored(report core.ApplyReport) bool {
	return slices.ContainsFunc(report.Problems, func(p core.Problem) bool { return p.Code == "tags.unrestored" })
}

// UndoUpdates says whether the run that Undo would take back wrote into
// files. Undo gives them back what they held, and is named Undo Update.
func (a *App) UndoUpdates() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.undoUpdates()
}

func (a *App) undoUpdates() bool { return len(a.wrote) > 0 && a.wrote[len(a.wrote)-1] }

// undoKind tells the shell when Undo has come to take back another kind
// of run. Not under the session's lock: the menu bar has its own thread.
func (a *App) undoKind() {
	if now := a.undoUpdates(); now != a.undoTold {
		if a.undoTold = now; a.UndoChanged != nil {
			go a.UndoChanged()
		}
	}
}

// MenuRequest asks the shell for a context menu at a point of the page.
type MenuRequest struct {
	// Kind is files (the selected items of the list), list (the folder the
	// list shows, for a click beside the items), folder (one folder of the
	// tree), edit (a text field) or text (text that is selected).
	Kind string `json:"kind"`
	X    int    `json:"x"`
	Y    int    `json:"y"`
	// Paths are the items the menu is about, as full paths.
	Paths []string `json:"paths,omitempty"`
	// Text is the selected text.
	Text string `json:"text,omitempty"`
	// Tags says that the menu is about one file, whose tags the window
	// can list: see filetags.go.
	Tags bool `json:"tags,omitempty"`
}

// selectedPaths lists the selected items in the order of the list.
func (a *App) selectedPaths() []string {
	var out []string
	for i := range a.plan.Items {
		if it := &a.plan.Items[i]; a.input.Selected != nil && a.input.Selected[it.Source] {
			out = append(out, filepath.Join(it.Dir, it.From))
		}
	}
	return out
}

type icon struct {
	data []byte
	mime string
}

// iconSize is in pixels: enough for a small icon on a dense screen.
const iconSize = 64

// The icons used when the system gives none.
const (
	plainFile   = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><path d="M3.5 1.5h6l3 3v10h-9z" fill="#f4f6f9" stroke="#7d8a9c"/><path d="M9.5 1.5v3h3" fill="none" stroke="#7d8a9c"/></svg>`
	plainFolder = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 16 16"><path d="M1.5 3.5h4.3l1.4 1.6h7.3v8.4h-13z" fill="#f2c14e" stroke="#c9952a"/></svg>`
)

var plainExt = regexp.MustCompile(`^[a-z0-9_+-]{1,16}$`)

// fileIcon returns the icon of a kind of file: the system's, or a plain one.
func (a *App) fileIcon(ext string, folder bool) icon {
	ext = strings.ToLower(ext)
	if folder || !plainExt.MatchString(ext) {
		ext = ""
	}
	key := ext
	if folder {
		key = "/"
	}
	a.iconMu.Lock()
	defer a.iconMu.Unlock()
	if found, ok := a.icons[key]; ok {
		return found
	}
	found := icon{[]byte(plainFile), "image/svg+xml"}
	if folder {
		found.data = []byte(plainFolder)
	}
	if a.Icon != nil {
		if png, err := a.Icon(ext, folder, iconSize); err == nil && len(png) > 0 {
			found = icon{png, "image/png"}
		}
	}
	if a.icons == nil {
		a.icons = map[string]icon{}
	}
	a.icons[key] = found
	return found
}

// noRules reports whether a chain holds nothing at all: no step, no filter,
// no order. It is what empty text reads as, or a command without flags.
func noRules(p *core.Protocol) bool {
	return len(p.Actions) == 0 && p.Select == nil && p.OrderBy == "" && !p.GroupByStem
}

// importText reads a chain from pasted text: a command line, YAML or JSON.
func importText(text string) (*core.Protocol, []core.Problem) {
	trimmed := strings.TrimSpace(text)
	switch {
	case trimmed == "":
		return &core.Protocol{Version: core.Version}, nil
	case strings.HasPrefix(trimmed, "{"):
		p, _, ps := core.Load(strings.NewReader(text), core.JSON, "")
		if core.HasErrors(ps) {
			// YAML writes a mapping in braces too: {actions: [...]}.
			if p2, _, ps2 := core.Load(strings.NewReader(text), core.YAML, ""); !core.HasErrors(ps2) {
				return p2, ps2
			}
		}
		return p, ps
	}
	// A command may come with comment lines above it, as in a script, and
	// PowerShell starts one with "&" when the program's name is quoted.
	first := trimmed
	for strings.HasPrefix(first, "#") {
		_, rest, _ := strings.Cut(first, "\n")
		first = strings.TrimSpace(rest)
	}
	first = strings.TrimSpace(strings.TrimPrefix(first, "& "))
	if strings.HasPrefix(first, "-") && !strings.HasPrefix(first, "- ") && !strings.HasPrefix(first, "---") || program(first) != "" {
		return importCommand(trimmed)
	}
	p, _, ps := core.Load(strings.NewReader(text), core.YAML, "")
	return p, ps
}

// program is the first word of a text if that is this program, however it
// is written: brr, ./brr, C:\tools\BRR.exe. Otherwise it is "".
func program(text string) string {
	words := strings.Fields(text)
	if len(words) == 0 {
		return ""
	}
	word := strings.Trim(words[0], `'"`)
	name := strings.ToLower(word[strings.LastIndexAny(word, `/\`)+1:])
	if strings.TrimSuffix(name, ".exe") != core.ProgramName {
		return ""
	}
	return words[0]
}

// importCommand reads a chain from a pasted command. The shell it was
// written for is not known, and each shell reads the other's quotes
// without complaint, as other text: PowerShell writes an apostrophe twice
// inside quotes, which sh reads as no apostrophe at all. So a command this
// program wrote is told by reading back as itself.
func importCommand(text string) (*core.Protocol, []core.Problem) {
	other := core.PowerShell
	if core.DefaultShell() == core.PowerShell {
		other = core.Sh
	}
	flags := func(command string) string { return strings.TrimSpace(strings.TrimPrefix(command, program(command))) }
	for _, shell := range []core.Shell{core.DefaultShell(), other} {
		if p, _, ps := core.FromCommandLine(text, shell); !core.HasErrors(ps) && flags(core.ToCommandLine(p, shell)) == flags(text) {
			return p, ps
		}
	}
	// One typed by hand: take the reading without problems.
	p, _, ps := core.FromCommandLine(text, core.DefaultShell())
	if core.HasErrors(ps) {
		if p2, _, ps2 := core.FromCommandLine(text, other); !core.HasErrors(ps2) {
			return p2, ps2
		}
	}
	return p, ps
}
