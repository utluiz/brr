package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"brr/gui"
)

// The check loads the pages in the system's web view and uses them as a
// person would: it selects items, edits a rule, renames, undoes, asks for
// the context menus and switches mode, on a few files of its own in a
// temporary folder, and looks at the settings that are left for the next
// run. No window shows, no menu opens and the application stays in the
// background, so it can run at any time.
//
// It exists because the web view is stricter than a browser: it does not
// follow redirects, for one. Pages that work in a browser can fail in the
// window, and only this notices.

// step is one thing the check does and then looks for.
type step struct {
	name string
	// do runs first, in Go: what a menu or the shell would do.
	do func()
	// page is the body of a script run in the page until it returns
	// [true, detail]; [false, detail] means "not yet", and why.
	page string
	// then, if set, is asked in Go until it agrees: what the shell saw.
	then func() (bool, string)
	// disk, if set, is how the folder must look afterwards.
	disk []string
	wait time.Duration
	// apart says that the check goes on when this step fails: it uses the
	// window as it finds it, where a step that scripts the page builds on
	// the script before it.
	apart bool
}

type result struct {
	Step   string `json:"step"`
	OK     bool   `json:"ok"`
	Detail string `json:"detail"`
}

type checker struct {
	mu       sync.Mutex
	requests []string // what the web view asked for, shown when a step fails
	begun    int      // how many requests the web view made so far
	flying   int      // how many of them are not answered yet
	gate     *held    // the answer a step keeps back
	results  chan result
	menus    chan gui.MenuRequest // the context menus the page asked for
	helpers  string               // what every step's script can use
}

// wrap notes every request of the web view and takes the page's results.
func (c *checker) wrap(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/check/result" {
			var got result
			if json.Unmarshal([]byte(r.URL.Query().Get("d")), &got) == nil {
				select {
				case c.results <- got:
				default: // nobody is waiting any more
				}
			}
			w.WriteHeader(http.StatusNoContent)
			return
		}
		// A request that a dialog of the system keeps waiting is not one the
		// page is busy with: see traffic.
		waits := r.URL.Path == "/api/browse" || r.URL.Path == "/api/pick-file"
		if !waits {
			c.mu.Lock()
			c.begun++
			c.flying++
			c.mu.Unlock()
		}
		if gate := c.gated(r.URL.Path); gate != nil {
			close(gate.sent)
			<-gate.release
		}
		seen := &statusWriter{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			c.mu.Lock()
			if !waits {
				c.flying--
			}
			c.requests = append(c.requests, fmt.Sprintf("%s %s → %d", r.Method, r.URL.Path, seen.status))
			c.mu.Unlock()
		}()
		next.ServeHTTP(seen, r)
	})
}

// held is an answer that a step keeps back: see hold.
type held struct {
	path          string
	sent, release chan struct{}
}

// hold keeps back the answer to the next request for a path, as a folder
// that is slow to read does, so that a step can use the window while the
// answer is on its way. sent closes when the request is there, and release
// lets its answer through.
func (c *checker) hold(path string) (sent <-chan struct{}, release func()) {
	gate := &held{path: path, sent: make(chan struct{}), release: make(chan struct{})}
	c.mu.Lock()
	c.gate = gate
	c.mu.Unlock()
	return gate.sent, sync.OnceFunc(func() { close(gate.release) })
}

// gated returns what keeps the answer to this request back, once.
func (c *checker) gated(path string) *held {
	c.mu.Lock()
	defer c.mu.Unlock()
	gate := c.gate
	if gate == nil || gate.path != path {
		return nil
	}
	c.gate = nil
	return gate
}

// traffic is how many requests the web view made so far, and how many of
// them are still on their way. A page with none on its way, and none begun
// since it was last asked, is at rest: see settle.
func (c *checker) traffic() (begun, flying int) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.begun, c.flying
}

type statusWriter struct {
	http.ResponseWriter
	status int
}

func (w *statusWriter) WriteHeader(status int) {
	w.status = status
	w.ResponseWriter.WriteHeader(status)
}

// helpers are available to every step's script, with the folder of the
// check as "folder".
const helpers = `
const files = () => document.querySelector("#files")?.textContent ?? "";
const where = () => location.pathname + ", " + document.querySelectorAll("[data-panel]").length + " panels, " +
  document.querySelectorAll("#files tr").length + " files";
const shows = (mode) => location.pathname === "/modes/" + mode + "/" &&
  (mode === "recipe" || document.querySelectorAll("[data-panel]").length > 0) && document.querySelectorAll("#files tr").length === 3;
const prefix = () => document.querySelector('[data-field="add.prefix"]');
const rows = () => [...document.querySelectorAll("#files tr[data-id]")];
const picked = () => rows().filter((row) => row.classList.contains("sel")).map((row) => row.textContent.split(".")[0]).join("+") || "nothing";
// What the engine says is selected; the rows are marked before it answers.
const counted = (n) => document.querySelector("#counts").textContent.includes(n + " selected");
const once = (key, fn) => { if (!window[key]) { window[key] = true; fn(); } };
const mouse = (node, type, more = {}) => {
  const e = new MouseEvent(type, { bubbles: true, cancelable: true, button: 0, clientX: 40, clientY: 40, ...more });
  node.dispatchEvent(e);
  return e.defaultPrevented;
};
const folders = () => [...document.querySelectorAll("#tree summary")];
const marked = () => document.querySelector("#tree summary.sel")?.dataset.path;
const inner = () => folders().some((row) => /[\\/]other[\\/]inner$/.test(row.dataset.path));
const treeWidth = () => getComputedStyle(document.documentElement).getPropertyValue("--tree-w").trim();
// The fields that a screen reader has no name for: no label is tied to them, and they carry none.
const unnamed = () => [...document.querySelectorAll("input, select, textarea")]
  .filter((field) => field.type !== "hidden" && !field.labels.length && !(field.getAttribute("aria-label") || "").trim() && !field.getAttribute("aria-labelledby"))
  .map((field) => field.dataset.field || field.dataset.name || field.id || field.outerHTML.slice(0, 60));
`

func runCheck(pages fs.FS) int {
	fmt.Printf("brr %s: trying the pages in the system's web view. No window opens.\n", version)
	if engine := webEngine(); engine != "" {
		fmt.Println("      " + engine)
	}
	dir, err := os.MkdirTemp("", "brr-check-")
	if err != nil {
		fmt.Println("FAIL  cannot make a temporary folder:", err)
		return 1
	}
	defer os.RemoveAll(dir)
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	folder := filepath.Join(dir, "files")
	before := []string{"IMG_0001.jpg", "IMG_0002.jpg", "notes.txt"}
	after := []string{"new_IMG_0001.jpg", "new_IMG_0002.jpg", "notes.txt"} // only the two that get selected
	_ = os.MkdirAll(folder, 0o755)
	_ = os.MkdirAll(filepath.Join(dir, "other", "inner"), 0o755) // for the tree
	for _, name := range before {
		_ = os.WriteFile(filepath.Join(folder, name), []byte(name), 0o644)
	}

	// The session keeps its settings and journals in the temporary folder,
	// so the check leaves the user's own untouched.
	stateDir := filepath.Join(dir, "state")
	os.Setenv("BRR_STATE_DIR", stateDir) // the engine's lock goes there too
	session := gui.New(stateDir)
	session.Open(folder)
	forget := ownInstance() // the check is not the app that a start hands its folder to: check_arrive.go
	defer forget()
	if *shots != "" {
		// The folder of the pictures is there before the app starts, in a
		// first run as in a later one: macOS would hand a value of the
		// command line that is a folder to the app as the folder to show, if
		// the app let it, and the first step then finds another list of files.
		_ = os.MkdirAll(*shots, 0o755) // a folder that cannot be made is told of when a picture is kept
	}
	session.Models = assistStandIns() // AI assist is tried without a model or a download: check_assist.go
	c := &checker{results: make(chan result, 64), menus: make(chan gui.MenuRequest, 16)}
	s := newShell(session, pages, true, c.wrap, "")
	session.Keys, session.OpenURL = nil, assistPages.open // the check keeps no key and opens no browser: check_assist.go
	session.Releases = checkReleases.answer               // nor does it ask GitHub for the latest release: check_update.go
	if checkCLI = newCheckTool(filepath.Join(dir, "tool")); checkCLI != nil {
		session.CLI = checkCLI // and the command line tool is made known in a place of the check's own: check_cli.go
	}
	s.checkBar() // on Windows the window has its menu bar from the start: check_explorer_windows.go
	// The menus are built as in the window, but not opened: a menu on the
	// screen would be in the user's way.
	session.Menu = func(req gui.MenuRequest) { c.menus <- req }
	asked := func(kind string, paths ...string) func() (bool, string) {
		seen := "the page asked for no menu"
		return func() (bool, string) {
			select {
			case req := <-c.menus:
				if req.Kind != kind || strings.Join(req.Paths, "|") != strings.Join(paths, "|") {
					seen = fmt.Sprintf("the page asked for the menu %q of %v", req.Kind, req.Paths)
					return false, seen
				}
				if !s.menus.fill(req) {
					seen = "the menu has nothing in it"
					return false, seen
				}
				return true, fmt.Sprintf("the shell built the menu %q", kind)
			default:
				return false, seen
			}
		}
	}
	// What the session keeps of the tree: its width, and whether the folder
	// "other" is among the open ones.
	tree := func(width int) func() (bool, string) {
		return func() (bool, string) {
			kept := session.Layout().Tree
			other := false
			for _, key := range kept.Open {
				other = other || strings.HasSuffix(key, string(filepath.Separator)+"other")
			}
			return kept.Width == width && other, fmt.Sprintf("the session keeps a tree %d wide with %d open folders", kept.Width, len(kept.Open))
		}
	}
	// nextRules is the chain a run that started now would begin with, on one line.
	nextRules := func() string { return strings.Join(strings.Fields(gui.New(stateDir).Rules()), " ") }
	folderJS, _ := json.Marshal(folder)
	c.helpers = helpers + "const folder = " + string(folderJS) + ";\n"

	steps := []step{
		{name: "the page of the mode loads", wait: 30 * time.Second, page: `
			return [shows("classic"), where() + "; secure context: " + isSecureContext + ", clipboard: " + !!navigator.clipboard];`},
		{name: "every field has a name that a screen reader can say, and a label is tied to its field", page: `
			const fields = document.querySelectorAll("input, select, textarea").length;
			const label = document.querySelector('label[for="' + prefix().id + '"]');
			return [fields > 40 && unnamed().length === 0 && label?.control === prefix(),
				fields + " fields; without a name: " + (unnamed().join(", ") || "none") + "; the label of the prefix is " + (label ? "tied to it" : "not in the page")];`},
		{name: "the window's size and place are kept",
			do: func() {
				s.window.SetSize(1200, 800)
				s.window.SetPosition(60, 80)
				if runtime.GOOS == "linux" {
					// GTK tells of a new size only for a window that is on the
					// screen, so the place is kept as it is when a window closes.
					s.savePlace()
				}
			},
			then: func() (bool, string) {
				kept, ok := session.Window()
				x, y := s.window.Position()
				width, height := s.window.Size()
				var screens []rect
				for _, screen := range s.app.Screen.GetAll() {
					screens = append(screens, rect{screen.Bounds.X, screen.Bounds.Y, screen.Bounds.Width, screen.Bounds.Height})
				}
				seen := fmt.Sprintf("the window is %d by %d at %d, %d; kept: %+v; screens: %v", width, height, x, y, kept, screens)
				return ok && kept == (gui.Window{X: x, Y: y, Width: width, Height: height}) && width == 1200 && height == 800 &&
					reachable(kept, screens) && !reachable(gui.Window{X: -30000, Y: -30000, Width: 1200, Height: 800}, screens), seen
			}},
		{name: "the engine answers a request with a body", page: `
			const r = await fetch("/api/preview", { method: "POST", headers: { "Content-Type": "application/json" },
				body: JSON.stringify({ only_changes: false }) });
			const text = await r.text();
			let total = -1; try { total = JSON.parse(text).total; } catch {}
			return [r.status === 200 && total === 3, "status " + r.status + ", " + total + " files" + (r.ok ? "" : ": " + text.slice(0, 120))];`},
		{name: "the items show the system's icons", page: `
			const img = document.querySelector("#files img.icon");
			if (!img) return [false, "the list has no icons"];
			const kind = (await fetch(img.src)).headers.get("Content-Type");
			return [kind === "image/png" && img.naturalWidth > 0, kind + ", " + img.naturalWidth + " pixels wide"];`},
		{name: "a click selects the item, not its text", page: `
			once("checkClick", () => mouse(rows()[0], "mousedown"));
			const style = getComputedStyle(document.querySelector("#list"));
			return [picked() === "IMG_0001" && counted(1) && style.webkitUserSelect === "none", picked() + " selected; user-select: " + style.webkitUserSelect];`},
		{name: "an edit gives a new name to the selected item only", page: `
			if (prefix().value !== "new_") { prefix().value = "new_"; prefix().dispatchEvent(new Event("input", { bubbles: true })); }
			return [files().includes("new_IMG_0001.jpg") && !files().includes("new_IMG_0002.jpg"), files().slice(0, 60)];`},
		{name: "the list marks what changes in a name, and not the letters that two names share by chance", page: `
			// [gone] of the old name → {new} of the new one.
			const marked = (from, to) => {
				const parts = panelsUI.diff(from, to);
				return parts.filter(([, kind]) => kind !== "+").map(([text, kind]) => kind === "-" ? "[" + text + "]" : text).join("") + " → " +
					parts.filter(([, kind]) => kind !== "-").map(([text, kind]) => kind === "+" ? "{" + text + "}" : text).join("");
			};
			const cases = [
				// A new name with a number: the 4 of the time is not the 4 of the number.
				["Screen Shot 2016-04-12 at 3.15.04 PM.png", "a 1.png", "[Screen Shot 2016-04-12 at 3.15.04 PM].png → {a 1}.png"],
				["Screen Shot 2016-05-05 at 4.31.12 PM (2).png", "a 4.png", "[Screen Shot 2016-05-05 at 4.31.12 PM (2)].png → {a 4}.png"],
				["Screen Shot 2016-05-05 at 12.31.12 PM.png", "a 12.png", "[Screen Shot 2016-05-05 at 12.31.12 PM].png → {a 12}.png"],
				["IMG_0012.jpg", "a 12.jpg", "[IMG_0012].jpg → {a 12}.jpg"],
				["Screen Shot 2016-05-05 at 4.31.12 PM.png", "Screen Shot 4.png", "Screen Shot [2016-05-05 at 4.31.12 PM].png → Screen Shot {4}.png"],
				// One piece added or removed: only that piece.
				["IMG_0001.jpg", "new_IMG_0001.jpg", "IMG_0001.jpg → {new_}IMG_0001.jpg"],
				["IMG_0001.jpg", "IMG_0001_v2.jpg", "IMG_0001.jpg → IMG_0001{_v2}.jpg"],
				["IMG_0001.jpg", "G_0001.jpg", "[IM]G_0001.jpg → G_0001.jpg"],
				["IMG_0001.jpg", "1.jpg", "[IMG_000]1.jpg → 1.jpg"],
				["notes", "notes.txt", "notes → notes{.txt}"],
				// A word replaced: the words beside it stay.
				["trip_1.jpg", "holiday_1.jpg", "[trip]_1.jpg → {holiday}_1.jpg"],
				["IMG_0001.jpg", "PIC_0001_1.jpg", "[IMG]_0001.jpg → {PIC}_0001{_1}.jpg"],
				["Artist - 01 - Title.mp3", "Artist_01_Title.mp3", "Artist[ - ]01[ - ]Title.mp3 → Artist{_}01{_}Title.mp3"],
				["Screen Shot 2016-05-05 at 4.31.12 PM.png", "2016.png", "[Screen Shot ]2016[-05-05 at 4.31.12 PM].png → 2016.png"],
				// Names that are alike: letter by letter.
				["my_file_name.txt", "my file name.txt", "my[_]file[_]name.txt → my{ }file{ }name.txt"],
				["the quick brown fox.txt", "The Quick Brown Fox.txt", "[t]he [q]uick [b]rown [f]ox.txt → {T}he {Q}uick {B}rown {F}ox.txt"],
				["IMG_0001.jpg", "G_00.jpg", "[IM]G_00[01].jpg → G_00.jpg"],
				["Screen Shot.png", "Scream Shot.png", "Scre[en] Shot.png → Scre{am} Shot.png"],
				// The extension.
				["IMG_0001.JPG", "IMG_0001.jpg", "IMG_0001.[JPG] → IMG_0001.{jpg}"],
				["café.txt", "cafe.txt", "caf[é].txt → caf{e}.txt"],
			];
			const wrong = cases.filter(([from, to, want]) => marked(from, to) !== want).map(([from, to]) => marked(from, to));
			// In the list itself: the edit of the step before added a prefix to the first item.
			const row = rows()[0], added = [...row.querySelectorAll("ins")].map((ins) => ins.textContent).join("|");
			return [wrong.length === 0 && added === "new_" && !row.querySelector("del"),
				wrong.length ? "wrong: " + wrong.join("; ") : cases.length + " pairs of names; the list marks " + JSON.stringify(added) + " as new"];`},
		{name: "Shift and a click select up to the item", page: `
			once("checkShift", () => mouse(rows()[1], "mousedown", { shiftKey: true }));
			return [picked() === "IMG_0001+IMG_0002" && counted(2) && files().includes("new_IMG_0002.jpg") && !files().includes("new_notes"), picked() + " selected"];`},
		{name: "Rename renames the selected items", disk: after, page: `
			const button = document.querySelector("#rename");
			if (!window.checkRenamed && !button.disabled) { window.checkRenamed = true; button.click(); }
			return [!!window.checkRenamed, "Rename is " + (button.disabled ? "disabled" : "enabled")];`},
		{name: "the Undo Rename menu puts the names back", disk: before,
			do: func() { s.app.Event.Emit("undo-rename") }, page: `
			return [picked() === "IMG_0001+IMG_0002" && counted(2), picked() + " selected"];`},
		{name: "a right click selects the item and asks for its menu",
			then: asked("files", filepath.Join(folder, "notes.txt")), page: `
			once("checkMenu", () => { window.checkOwnMenu = mouse(rows()[2], "contextmenu", { button: 2 }); });
			return [window.checkOwnMenu && picked() === "notes" && counted(1), picked() + " selected; the browser's menu is " + (window.checkOwnMenu ? "off" : "on")];`},
		{name: "the tree shows the folder, and a right click asks for its menu",
			then: asked("folder", folder), page: `
			const row = document.querySelector("#tree summary.sel");
			if (marked() !== folder) return [false, "the tree marks " + marked()];
			once("checkTreeMenu", () => mouse(row, "contextmenu", { button: 2 }));
			return [true, folders().length + " folders on show"];`},
		{name: "a right click in a text field asks for cut, copy and paste",
			then: asked("edit"), page: `
			once("checkEditMenu", () => mouse(prefix(), "contextmenu", { button: 2 }));
			return [true, ""];`},
		{name: "the Format field lists the date formats, in full", page: `
			const field = document.querySelector('[data-field="date.format"]');
			const list = document.querySelector(".choices:not(.token-list)");
			if (!list) return [false, "the field has no list"];
			once("checkFormats", () => mouse(field.parentElement.querySelector("button"), "mousedown"));
			const formats = [...list.querySelectorAll(".choice")];
			const longest = formats.reduce((a, b) => (b.dataset.value.length > a.dataset.value.length ? b : a));
			const cut = list.scrollWidth > list.clientWidth + 1 ? "; the list is cut off"
				: field.scrollWidth > field.clientWidth + 1 ? "; the field is too narrow" : "";
			if (!list.hidden && formats.length >= 20 && !cut) once("checkFormat", () => mouse(longest, "mousedown"));
			return [list.hidden && field.value === longest.dataset.value && !cut,
				formats.length + " formats; the field holds " + field.value + cut];`},
		{name: "a { in a field lists the tokens, and a click on one writes it", page: `
			const list = document.querySelector("#token-list");
			if (!list) return [false, "the page has no list of tokens"];
			const shown = () => (list.hidden ? [] : [...list.querySelectorAll(".choice")].map((row) => row.firstChild.textContent));
			once("checkTokens", () => { prefix().focus(); prefix().value = "{cou"; prefix().dispatchEvent(new Event("input", { bubbles: true })); });
			const found = shown().join(" ");
			if (found.startsWith("{counter}")) once("checkToken", () => mouse(list.querySelector(".choice"), "mousedown"));
			return [list.hidden && prefix().value === "{counter}" && files().includes("notes.txt1notes.txt"), // the name, then its new name: "1notes.txt" alone is also in "23:21" + "notes.txt"
				"the list shows " + (found || "nothing") + "; the field holds " + JSON.stringify(prefix().value) + "; the names: " + files().slice(-40)];`},
		{name: "the button after a field for a regular expression opens the pattern editor: it marks in the names what the pattern finds, counts its capturing groups and lists its library; " +
			"the Online tab asks the browser for a library's page with the search; in the AI tab a model writes a pattern, its words stand under a label, and a service says that charges may apply; " +
			"Use This Pattern writes the pattern into the field", page: `
			const field = document.querySelector('[data-field="regex.match"]'), open = field.parentElement.querySelector("button");
			if (!open) return [false, "the field Match has no button"];
			const d = () => document.querySelector("dialog.regex"), part = (id) => document.querySelector("#regex-" + id);
			const set = (el, value, type = "input") => { el.value = value; el.dispatchEvent(new Event(type, { bubbles: true })); };
			once("checkRegexOpen", () => open.click());
			if (!window.checkRegexTake) {
				if (!d()?.open) return [false, "nothing opened"];
				if (!window.checkRegexOnline) {
					once("checkRegexType", () => set(part("pattern"), "(\\w)(\\w*)"));
					// Every name of the check has letters or digits before its extension: each one listed has its mark.
					const marks = [...d().querySelectorAll("#regex-names mark")].map((m) => m.textContent), names = d().querySelectorAll("#regex-names .name").length;
					const entries = d().querySelectorAll("#regex-found .entry").length;
					if (!names || marks.length !== names || !marks.every((m) => /^\w+$/.test(m)) || entries < 10 || part("take").disabled
						|| !/^Found in (\d+) of \1 [a-z ]+\. The pattern has 2 capturing groups\.$/.test(part("status").textContent))
						return [false, "it marks " + (marks.join(" ") || "nothing") + " in " + names + " names, lists " + entries + " patterns and says: " + part("status").textContent];
				}
				// Online: the tab says where the search goes, and the browser is asked for that page.
				once("checkRegexOnline", () => { part("tab-online").click(); set(part("online-search"), "year"); part("online-open").click(); });
				if (!window.checkRegexAI) {
					const sites = [...part("site").options].map((o) => o.textContent).join(" | ");
					if (part("online").hidden || sites !== "regex101 | RegExLib | iHateRegex" || !part("online-note").textContent.startsWith("The browser opens regex101.com with the search you typed.")
						|| part("online-says").textContent !== "")
						return [false, "the Online tab lists " + sites + " and says: " + part("online-note").textContent + " " + part("online-says").textContent];
					if (![...part("model").options].some((o) => o.value === "stand-in")) return [false, "the models are not listed yet"];
				}
				// AI: a model writes the pattern, and what it says of it stands under a label that says whose words they are.
				once("checkRegexAI", () => { part("tab-ai").click(); set(part("model"), "stand-in", "change"); set(part("ask"), "four digits"); part("create").click(); });
				if (!window.checkRegexCharges && (part("ai").hidden || part("pattern").value !== "\\d{4}" || part("says").textContent !== "Four digits in a row." || part("explained").hidden
					|| part("says-label").textContent !== "Explanation from the model for the last pattern it wrote:" || !part("charges").hidden || !part("working").hidden || part("take").disabled))
					return [false, "the AI tab: the pattern is " + JSON.stringify(part("pattern").value) + "; it says: " + part("says").textContent + " " + part("ai-problem").textContent
						+ "; the notice is " + (part("charges").hidden ? "hidden" : "shown")];
				// A service that bills says so beside the picker; a model on this computer does not.
				once("checkRegexCharges", () => set(part("model"), "google", "change"));
				if (!window.checkRegexLeft && (part("charges").hidden || part("charges").textContent !== "Charges may apply" || !part("create").disabled))
					return [false, "with a service chosen the notice is " + (part("charges").hidden ? "hidden" : "shown, and says: " + part("charges").textContent)];
				// The editor is left as it was found, but for the pattern.
				once("checkRegexLeft", () => { set(part("model"), "stand-in", "change"); set(part("ask"), ""); set(part("online-search"), ""); part("tab-library").click(); });
				if (!part("charges").hidden || part("library").hidden) return [false, "back on the stand-in the notice is " + (part("charges").hidden ? "hidden" : "shown")];
				once("checkRegexTake", () => part("take").click());
			}
			return [!d().open && field.value === "\\d{4}" && document.activeElement === field,
				"the editor is " + (d().open ? "open" : "closed") + "; the field holds " + JSON.stringify(field.value)];`,
			then: func() (bool, string) {
				asked := assistPages.last()
				return asked == "https://regex101.com/library?search=year", "the browser was asked for " + asked
			}},
		{name: "the Reset All Rules menu clears the rules",
			do: func() { s.app.Event.Emit("reset-rules") }, page: `
			return [prefix().value === "" && !files().includes("new_") && !files().includes("notes.txt1notes") && document.querySelector('[data-field="regex.match"]').value === "",
				"prefix is " + JSON.stringify(prefix().value)];`},
		{name: "a folder opened in the tree shows its folders, and the session keeps the tree",
			then: tree(301), page: `
			const other = folders().find((row) => /[\\/]other$/.test(row.dataset.path));
			if (!other) return [false, "the folder next to the open one does not show"];
			other.parentElement.open = true;
			document.documentElement.style.setProperty("--tree-w", "301px");
			return [inner(), folders().length + " folders on show"];`},
		{name: "the View menu switches mode and keeps the folder, the selection and the tree",
			do: func() { s.switchMode("recipe") }, page: `
			if (shows("recipe")) window.checkOldPage = true;
			return [shows("recipe") && picked() === "notes" && counted(1) && marked() === folder && inner() && treeWidth() === "301px",
				where() + "; " + picked() + " selected; the tree marks " + marked() + ", is " + treeWidth() + " wide and " + (inner() ? "kept" : "lost") + " its open folder"];`},
		{name: "in Recipe every field has a name too", page: `
			return [shows("recipe") && unnamed().length === 0, "without a name: " + (unnamed().join(", ") || "none")];`},
		{name: "a change made just before the page is left is kept too",
			do: func() {
				s.window.ExecJS(`document.documentElement.style.setProperty("--tree-w", "302px"); document.querySelector("#tree").dispatchEvent(new Event("scroll"));`)
				time.Sleep(60 * time.Millisecond)
				s.switchMode("classic")
			},
			then: tree(302), page: `
			if (shows("classic")) window.checkOldPage = true;
			return [shows("classic") && treeWidth() === "302px" && inner(), where() + "; the tree is " + treeWidth() + " wide"];`},
		{name: "the start page leads to the mode",
			do: func() { s.window.SetURL("/") }, page: `
			return [shows("classic") && !window.checkOldPage, where()];`},
		{name: "a rule is kept for the next run", page: `
			if (prefix().value !== "kept_") { prefix().value = "kept_"; prefix().dispatchEvent(new Event("input", { bubbles: true })); }
			return [true, "prefix is " + JSON.stringify(prefix().value)];`,
			then: func() (bool, string) {
				rules := nextRules()
				return strings.Contains(rules, "kept_"), "the next run starts with: " + rules
			}},
		{name: "the Reset All Rules menu clears the rules of the next run too",
			do: func() { s.app.Event.Emit("reset-rules") }, page: `
			return [prefix().value === "", "prefix is " + JSON.stringify(prefix().value)];`,
			then: func() (bool, string) {
				rules := nextRules()
				return !strings.Contains(rules, "kept_"), "the next run starts with: " + rules
			}},
		{name: "the next run finds the settings",
			then: func() (bool, string) {
				next := gui.New(stateDir)
				place, placed := next.Window()
				ok, _ := tree(302)()
				seen := fmt.Sprintf("mode %s, tree %d wide with %d open folders, window %d by %d", next.Mode(), next.Layout().Tree.Width, len(next.Layout().Tree.Open), place.Width, place.Height)
				return ok && next.Mode() == "classic" && next.Layout().Tree.Width == 302 && placed && place.Width == 1200, seen
			}},
	}

	h := &hands{c: c, s: s, folder: folder, did: make(chan string, 16)}
	steps = append(steps, h.arriveSteps()...)     // a folder is handed over from outside the window: check_arrive.go
	steps = append(steps, h.watchStep())          // the folder changes on disk: check_watch.go
	steps = append(steps, h.contentsStep())       // a photo's date and camera in its name: check_contents.go
	steps = append(steps, h.tagsStep())           // a step that writes the tags of songs, and the question before it: check_tags.go
	steps = append(steps, h.incompleteSteps()...) // a subfolder that cannot be read, and the question before a rename: check_incomplete.go
	steps = append(steps, h.pagesStep())          // scanned pages are named after their page numbers: check_pages.go
	steps = append(steps, h.cliPageStep())        // the command line tool's dialog, as each system has it: check_cli.go
	steps = append(steps, h.explorerSteps()...)   // on Windows, the entry of the File menu for Explorer's menu: check_explorer_windows.go
	steps = append(steps, c.nativeSteps(h)...)    // real clicks, keys and menus: check_native.go
	if runtime.GOOS == "linux" {
		steps = append(steps, linuxSteps(s)...) // what GTK is told: check_gtk.go
	}

	// The result is the exit status. The process ends here rather than after
	// Run: on macOS, quitting the application ends the process by itself,
	// with status 0 whatever the steps found.
	go func() {
		// A failure says all it can, since it may happen on a machine that nobody sits at: what the
		// web view asked for, how the page stands, a picture. And the check goes on after a step of
		// real clicks and keys fails, up to three of them, so that one run says all that is wrong
		// there and not only the first of it.
		failed, tried := 0, 0
		for n, st := range steps {
			h.settle() // a step starts on a page that is done with the one before
			ok, detail := c.run(s, st, folder)
			tried++
			if ok {
				fmt.Printf("ok    %s%s\n", st.name, detail)
				continue
			}
			said := []string{fmt.Sprintf("FAIL  %s%s", st.name, detail)}
			if failed > 0 {
				said = append(said, "      This step ran after another failed, which may be why.")
			}
			c.mu.Lock()
			said = append(said, "      The web view asked for:")
			for _, line := range c.requests[max(0, len(c.requests)-25):] {
				said = append(said, "        "+line)
			}
			if len(c.requests) == 0 {
				said = append(said, "        nothing")
			}
			c.mu.Unlock()
			h.evidence(n+1, said)
			failed++
			if !st.apart || failed == 3 {
				break // the later steps build on this one, or enough is wrong
			}
			h.tidy()
		}
		os.RemoveAll(dir)
		forget()
		if failed > 0 {
			fmt.Printf("      %d of the %d steps tried failed; %d were not tried.\n", failed, tried, len(steps)-tried)
			os.Exit(1)
		}
		fmt.Println("The window's pages work in this system's web view.")
		os.Exit(0)
	}()
	// If the web view cannot start at all, nothing above ever finishes. The
	// limit is far above what the steps take, on a slow machine too.
	time.AfterFunc(10*time.Minute, func() {
		fmt.Println("FAIL  the check did not finish in ten minutes")
		os.RemoveAll(dir)
		forget()
		os.Exit(1)
	})
	if err := s.app.Run(); err != nil {
		fmt.Println("FAIL  the application did not run:", err)
	} else {
		fmt.Println("FAIL  the application stopped before the check finished")
	}
	return 1
}

// run does one step and waits for what it expects.
func (c *checker) run(s *shell, st step, folder string) (ok bool, detail string) {
	if st.wait == 0 {
		st.wait = 12 * time.Second
	}
	if st.do != nil {
		st.do()
	}
	deadline := time.Now().Add(st.wait)
	last := "the page never answered"
	for pageOK := st.page == ""; !pageOK; {
		if time.Now().After(deadline) {
			return false, ": " + last
		}
		// The script runs once the page has loaded; until then nothing answers.
		s.window.ExecJS(`(async () => {
			const out = { step: ` + fmt.Sprintf("%q", st.name) + `, ok: false, detail: "" };
			try {` + c.helpers + `
				const [ok, detail] = await (async () => {` + st.page + `})();
				out.ok = !!ok; out.detail = String(detail ?? "");
			} catch (e) { out.detail = "script failed: " + e; }
			fetch("/check/result?d=" + encodeURIComponent(JSON.stringify(out)));
		})();`)
		timeout := time.After(500 * time.Millisecond)
	collect:
		for {
			select {
			case got := <-c.results:
				if got.Step != st.name {
					continue // a late answer to an earlier step
				}
				last = got.Detail
				if got.OK {
					pageOK = true
					detail = ": " + got.Detail
					break collect
				}
			case <-timeout:
				break collect
			}
		}
	}
	for st.then != nil {
		ok, seen := st.then()
		if ok {
			detail = strings.TrimSuffix(detail, ": ") + "; " + seen
			break
		}
		if time.Now().After(deadline) {
			return false, ": " + seen
		}
		time.Sleep(100 * time.Millisecond)
	}
	for st.disk != nil {
		got := listing(folder)
		if got == strings.Join(st.disk, " ") {
			break
		}
		if time.Now().After(deadline) {
			return false, ": the folder holds " + got
		}
		time.Sleep(100 * time.Millisecond)
	}
	return true, detail
}

func listing(folder string) string {
	entries, _ := os.ReadDir(folder)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return strings.Join(names, " ")
}
