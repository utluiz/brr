package main

import (
	"flag"
	"fmt"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"

	"brr/core"
	"brr/gui"
	"brr/platform"
)

// The last steps of the check use the hidden window itself, as a person
// would. Real mouse and key events go to the web view; the shell opens its
// real menus, which are caught before they are drawn, and an entry is
// chosen in them; the menu bar is used the same way. The steps before these
// only script the page. macOS only: see native_darwin.go.
//
// Nothing here may reach the user. The entries of a file menu get tools
// that only note what was asked (no Finder, no clipboard). Never chosen:
// "Open Folder…" (a dialog), Cut, Copy and Paste (the user's clipboard).

// shots is where --check leaves pictures of the hidden window.
var shots = flag.String("shots", "", "with --check: save pictures of the hidden window in this folder")

// point is a place in the page, in its own pixels.
type point [2]float64

// shownMenu is a menu the application opened: where ("x,y" in the page, or
// "own" for the web view's own menu) and what it holds.
type shownMenu struct{ where, outline string }

// AppKit's numbers for mouse events and modifier keys.
const (
	leftDown, leftUp, rightDown, rightUp, moved, dragged = 1, 2, 3, 4, 5, 6
	shift, command, numericPad, function                 = 1 << 17, 1 << 20, 1 << 21, 1 << 23
)

// keyPress is a key: its characters, AppKit's code for it, and its own flags.
type keyPress struct {
	chars string
	code  uint16
	flags uint
}

var (
	keyDown   = keyPress{"\uF701", 125, function | numericPad}
	keyEscape = keyPress{"\x1b", 53, 0}
	keyReturn = keyPress{"\r", 36, 0}
	keyTakers = []string{"nobody", "the web view, as a shortcut", "the menu bar", "the web view"}
)

// hands uses the window: it looks at the page, and clicks and types in it.
type hands struct {
	c      *checker
	s      *shell
	folder string
	did    chan string // what the entries of the file menus were asked to do
	asked  int
	reads  int
}

// patience is how long a step waits for the page, the disk or a menu to
// show what it expects. Nothing in a step is looked at once and judged: it
// is looked at again until it is as expected, or this long has passed. A
// slow machine only makes a step take longer.
const patience = 10 * time.Second

// look runs a script in the page, as a step's script runs, once, and
// returns its [ok, detail]. A page that is loading answers nothing: the
// script is sent again until it does.
func (h *hands) look(script string) (bool, string) { return h.lookFor(script, patience) }

// lookFor is look with a limit of its own.
func (h *hands) lookFor(script string, limit time.Duration) (bool, string) {
	for deadline := time.Now().Add(limit); time.Now().Before(deadline); {
		h.asked++
		name := fmt.Sprintf("native %d", h.asked)
		h.s.window.ExecJS(`(async () => {
			const out = { step: "` + name + `", ok: false, detail: "" };
			try {` + h.c.helpers + `
				const [ok, detail] = await (async () => {` + script + `})();
				out.ok = !!ok; out.detail = String(detail ?? "");
			} catch (e) { out.detail = "script failed: " + e; }
			fetch("/check/result?d=" + encodeURIComponent(JSON.stringify(out)));
		})();`)
		timeout := time.After(700 * time.Millisecond)
	wait:
		for {
			select {
			case got := <-h.c.results:
				if got.Step == name {
					return got.OK, got.Detail
				}
			case <-timeout:
				break wait // the page is loading: ask again
			}
		}
	}
	return false, "the page never answered"
}

// see looks until the page agrees, as long as patience says.
func (h *hands) see(script string) (ok bool, detail string) {
	for deadline := time.Now().Add(patience); ; time.Sleep(100 * time.Millisecond) {
		if ok, detail = h.look(script); ok || time.Now().After(deadline) {
			return ok, detail
		}
	}
}

// settle waits for the page to come to rest, as a person waits for the
// window to show what they did before they do more: the page that answers
// is the one the app is on, and it has loaded; no request of the web view
// is on its way; and the page has had its turn since the last one was
// answered, so that what an answer started has left too. Whatever is done
// to the page starts here: a click, a key, an entry of the menu bar, and a
// look that those follow. A click made while an answer is on its way lands
// on a list that is about to be drawn again, and an entry chosen while the
// page is still starting is lost. So is one chosen while another page is
// on its way: the page that is leaving still answers, with nothing on its
// way, and what it asks for then is dropped with it.
//
// It fails no step. After a while it lets the step go on, and what the
// step expects decides.
func (h *hands) settle() {
	// One turn of the page: what waited for an answer has run by the time a
	// task that was queued after it runs. The page says which page it is.
	const turn = `await new Promise((done) => { const c = new MessageChannel(); c.port1.onmessage = done; c.port2.postMessage(0); }); return [true, location.pathname + " " + document.readyState];`
	busy := "the page was still asking for things"
	for deadline := time.Now().Add(patience); time.Now().Before(deadline); {
		begun, flying := h.c.traffic()
		if flying > 0 {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		ok, page := h.lookFor(turn, time.Until(deadline))
		if !ok {
			return
		}
		if on := gui.ModeURL(h.s.session.Mode()); page != on+" complete" {
			busy = fmt.Sprintf("the page was %s while the app was on %s", page, on)
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if again, flying := h.c.traffic(); flying == 0 && again == begun {
			return
		}
	}
	fmt.Printf("      (%s after %s; the check went on)\n", busy, patience)
}

func (h *hands) mouse(kind int, at point, flags uint, clicks int) {
	nativeMouse(h.s.window, kind, at, flags, clicks)
}

func (h *hands) click(at point, flags uint) {
	h.mouse(moved, at, flags, 0)
	h.mouse(leftDown, at, flags, 1)
	h.mouse(leftUp, at, flags, 1)
	time.Sleep(100 * time.Millisecond)
}

// rests tells the page that the pointer came to rest on an element, or
// with "pointerleave" that it left. This one event comes from a script:
// the web view shows a window in the background nothing of a pointer
// that only moves, and the check's window stays hidden.
func (t *trial) rests(element, event string) {
	t.read(fmt.Sprintf(`((%s).dispatchEvent(new PointerEvent(%q, { clientX: 1, clientY: 1 })), "")`, element, event))
}

// colours looks at what is selected in the page, as the theme colours it:
// a tint under the list's own text, never a fill of the accent, with the
// text readable on it (a contrast of 4.5 to 1), and with marks true the
// characters that arrive in a name still in their own colour.
func (t *trial) colours(mode string, marks bool) {
	t.expect("the colours of what is selected in "+mode, fmt.Sprintf(`
		const rgb = (c) => { const n = (c.match(/[\d.]+/g) || []).slice(0, 3).map(Number); return c.startsWith("color(") ? n : n.map((v) => v / 255); };
		const light = (c) => rgb(c).reduce((sum, v, i) => sum + [0.2126, 0.7152, 0.0722][i] * (v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4), 0);
		const ratio = (a, b) => { const [hi, lo] = [light(a), light(b)].sort((x, y) => y - x); return (hi + 0.05) / (lo + 0.05); };
		const of = (el) => getComputedStyle(el);
		const row = rows().find((r) => r.classList.contains("sel")), plain = rows().find((r) => !r.classList.contains("sel"));
		if (!row || !plain) return [false, "it takes a selected row and one that is not"];
		const page = of(document.body).backgroundColor, fill = of(document.querySelector("button.primary")).backgroundColor;
		const under = of(row.cells[0]).backgroundColor, text = of(row.cells[0]).color;
		const said = ["the page " + page + ", the accent " + fill + ", a selected row " + text + " on " + under + ": " + ratio(text, under).toFixed(1) + " to 1"];
		let ok = under !== fill && under !== page && ratio(under, page) < 2 && text === of(plain.cells[0]).color && ratio(text, under) >= 4.5;
		const mark = row.querySelector("ins");
		if (%t) {
			if (!mark) return [false, "no name of a selected row shows what arrives in it"];
			const colour = of(mark).color;
			said.push("what arrives " + colour + " on " + of(mark).backgroundColor + ": " + ratio(colour, of(mark).backgroundColor).toFixed(1) + " to 1");
			ok = ok && colour !== text && ratio(colour, of(mark).backgroundColor) >= 4.5 && ratio(colour, under) >= 4.5;
		}
		const folder = document.querySelector(".tree .sel");
		if (folder && folder.offsetParent) {
			said.push("the folder " + of(folder).color + " on " + of(folder).backgroundColor);
			ok = ok && of(folder).backgroundColor === under && ratio(of(folder).color, under) >= 4.5;
		}
		return [ok, said.join("; ")];`, marks))
}

// parts looks at the parts every mode is built from, as the design system
// (theme.css) makes them: the page's type, a field, a plain button, the
// button that commits and the list measure and look the same in each mode.
func (t *trial) parts(mode string) {
	t.expect("the parts of the design system in "+mode, `
		const of = (el) => getComputedStyle(el);
		const token = (name, property = "background-color") => { const probe = document.body.appendChild(document.createElement("i"));
			probe.style.setProperty(property, "var(" + name + ")"); const value = of(probe).getPropertyValue(property); probe.remove(); return value; };
		const size = (name) => { const probe = document.body.appendChild(document.createElement("i")); probe.style.cssText = "position:absolute;height:var(" + name + ")";
			const value = of(probe).height; probe.remove(); return value; };
		const field = document.getElementById("path"), plain = document.getElementById("undo"), commit = document.getElementById("rename");
		const list = document.querySelector(".files"), cell = rows()[0].cells[0], head = list.querySelector("th");
		const wrong = [];
		const same = (what, got, want) => { if (got !== want) wrong.push(what + " is " + got + ", not " + want); };
		same("the page's type", of(document.body).fontFamily, token("--font", "font-family"));
		same("the page's type size", of(document.body).fontSize, "12px");
		same("the page", of(document.body).backgroundColor, token("--bg"));
		same("a field's type", of(field).fontFamily, of(document.body).fontFamily);
		same("a field's height", of(field).height, size("--h"));
		same("a field's corner", of(field).borderRadius, size("--r-2"));
		same("a field", of(field).backgroundColor, token("--bg"));
		same("a plain button's height", of(plain).height, size("--h-2"));
		same("a plain button's corner", of(plain).borderRadius, size("--r-2"));
		same("a plain button", of(plain).backgroundColor, token("--bg-2"));
		same("the button that commits", of(commit).backgroundColor, token("--accent"));
		same("the words on it", of(commit).color, token("--on-accent", "color"));
		same("its height", of(commit).height, size("--h-2"));
		same("the list's corner", of(list).borderRadius, size("--r-2"));
		same("a row's height", Math.round(cell.getBoundingClientRect().height) + "px", size("--h"));
		same("the list's head", Math.round(head.getBoundingClientRect().height) + "px", "24px");
		same("the system's checkboxes", of(document.documentElement).accentColor, token("--accent"));
		// A colour that lets through what is under it is the text or the accent, in part: this web view reads it.
		const digits = (colour) => (colour.match(/[\d.]+/g) || []).map(Number);
		for (const [name, of] of [["--line", "--text"], ["--edge", "--text"], ["--stripe", "--text"], ["--hover", "--text"], ["--accent-bg", "--accent"], ["--mark", "--accent"], ["--accent-edge", "--accent"]]) {
			const [r, g, b, a = 1] = digits(token(name)), [R, G, B] = digits(token(of));
			if (r !== R || g !== G || b !== B || !(a > 0 && a < 1)) wrong.push(name + " is " + token(name) + ", not " + of + " (" + token(of) + ") let through");
		}
		// The arrow that opens and folds is drawn, at one size: two lines that meet, not a filled
		// triangle and not a character. It is turned down on what is open, and on the button of a list.
		const arrow = (el) => { const drawn = getComputedStyle(el, "::before"); return drawn.width + " by " + drawn.height; };
		const shape = (el) => getComputedStyle(el, "::before").transform; // of what is on show: what is not has no turn to tell
		// An arrow turns in a moment, and a window that is not on show draws no frame for it: the turns are ended here.
		for (const turning of document.getAnimations?.() || []) turning.finish();
		const down = (el) => (shape(el).match(/-?[\d.]+(e-?\d+)?/g) || []).map(Number)[1] > 0.99;
		const lines = (what, el) => { const drawn = getComputedStyle(el, "::before");
			if (!/stroke-linecap/.test(drawn.webkitMaskImage || drawn.maskImage || "") || drawn.clipPath !== "none" || !/^(none|"")$/.test(drawn.content))
				wrong.push(what + " is not drawn as two lines: mask " + (drawn.webkitMaskImage || drawn.maskImage).slice(0, 40) + ", clip-path " + drawn.clipPath + ", content " + drawn.content); };
		const shut = document.querySelector(".tree details:not([open]) > summary"), open = document.querySelector(".tree details[open] > summary");
		same("the arrow's size", size("--arrow"), "10px");
		if (shut && shut.offsetParent) { same("the arrow of a folder", arrow(shut), "10px by 10px"); lines("the arrow of a folder", shut); }
		if (shut && open && shut.offsetParent && open.offsetParent && shape(shut) === shape(open)) wrong.push("the arrow of an open folder points as that of a shut one");
		if (open && open.offsetParent && !down(open)) wrong.push("the arrow of an open folder is not turned down: " + shape(open));
		const steps = [...document.querySelectorAll("#steps .open")];
		if (steps.length) { same("the arrow of a step", arrow(steps[0]), "10px by 10px"); lines("the arrow of a step", steps[0]); }
		const turned = steps.find((b) => b.getAttribute("aria-expanded") === "true"), flat = steps.find((b) => b.getAttribute("aria-expanded") === "false");
		if (turned && flat && shape(turned) === shape(flat)) wrong.push("the arrow of an open step points as that of a shut one");
		if (turned && !down(turned)) wrong.push("the arrow of an open step is not turned down: " + shape(turned));
		for (const button of [...document.querySelectorAll(".combo button")].filter((b) => b.offsetParent)) {
			same("the arrow of a list's button", arrow(button), "10px by 10px");
			lines("the arrow of a list's button", button);
			if (!down(button) || button.textContent !== "") wrong.push("the button of a list does not show the arrow turned down, and nothing else: " + JSON.stringify(button.textContent));
		}
		// A field that reads a regular expression or wildcards says so at its end.
		for (const box of document.querySelectorAll(".reads")) {
			const drawn = getComputedStyle(box, "::after").content, mark = drawn.startsWith('"') ? drawn : "none", field = box.firstElementChild;
			const want = { regex: '".*"', wildcards: '"*?"' }[box.dataset.reads] || "none";
			const simple = box.closest("fieldset")?.querySelector('[data-field="regex.simple"]')?.checked;
			if (mark !== (simple ? '"*?"' : want)) wrong.push("the field " + (field.dataset.field || field.dataset.name) + " reads " + (box.dataset.reads || "plain text") + " and shows " + mark);
			if (want !== "none" && parseFloat(getComputedStyle(field).paddingRight) < 20) wrong.push("the mark of " + (field.dataset.field || field.dataset.name) + " stands on its text");
			// A regular expression has the pattern editor: a button with three dots after the field, and nothing where the field takes wildcards.
			const editor = box.querySelector("button"), named = field.dataset.field || field.dataset.name;
			if (want === '".*"' && !editor) wrong.push("the field " + named + " has no button for the pattern editor");
			if (editor && box.offsetParent && (want !== '".*"' || simple) && editor.offsetParent) wrong.push("the field " + named + " takes no regular expression and shows the button of the pattern editor");
			if (editor && box.offsetParent && want === '".*"' && !simple) {
				const dots = getComputedStyle(editor, "::before"), b = editor.getBoundingClientRect(), f = field.getBoundingClientRect();
				same("the button of the pattern editor after " + named, Math.round(b.width) + " by " + Math.round(b.height), "22 by 22");
				if (!/circle/.test(dots.webkitMaskImage || dots.maskImage || "") || editor.textContent !== "") wrong.push("the button after " + named + " does not show three dots, and nothing else");
				if (!editor.getAttribute("aria-label") || !editor.title) wrong.push("the button after " + named + " has no name");
				if (b.left < f.right || b.right > box.getBoundingClientRect().right + 0.5) wrong.push("the button after " + named + " stands on the field, or out of its box");
			}
		}
		if (steps.some((b) => (b.getAttribute("aria-expanded") === "true") !== b.closest(".step").classList.contains("active"))) wrong.push("a step does not say whether it is open");
		return [wrong.length === 0, wrong.join("; ") || "all as the system has them"];`)
}

// rightClick presses the right button. A menu on the screen takes the
// release of the button, so the web view never sees it: release says
// whether it sees this one.
func (h *hands) rightClick(at point, release bool) {
	h.mouse(moved, at, 0, 0)
	h.mouse(rightDown, at, 0, 1)
	if release {
		h.mouse(rightUp, at, 0, 1)
	}
	time.Sleep(100 * time.Millisecond)
}

func (h *hands) doubleClick(at point) {
	h.mouse(moved, at, 0, 0)
	for clicks := 1; clicks <= 2; clicks++ {
		h.mouse(leftDown, at, 0, clicks)
		h.mouse(leftUp, at, 0, clicks)
	}
	time.Sleep(200 * time.Millisecond)
}

// slowDoubleClick is a double click as a hand makes it: the button stays
// down a moment each time, long enough for the list to be drawn again.
func (h *hands) slowDoubleClick(at point) {
	h.mouse(moved, at, 0, 0)
	for clicks := 1; clicks <= 2; clicks++ {
		h.mouse(leftDown, at, 0, clicks)
		time.Sleep(90 * time.Millisecond)
		h.mouse(leftUp, at, 0, clicks)
		time.Sleep(60 * time.Millisecond)
	}
	time.Sleep(200 * time.Millisecond)
}

// drag presses the left button at one point and lets go at another.
func (h *hands) drag(from, to point) {
	h.hold(from, to)
	h.mouse(leftUp, to, 0, 1)
	time.Sleep(200 * time.Millisecond)
}

// hold presses the left button at one point and moves to another, the
// button still down.
func (h *hands) hold(from, to point) {
	h.mouse(moved, from, 0, 0)
	h.mouse(leftDown, from, 0, 1)
	for i := 1.0; i <= 10; i++ {
		h.mouse(dragged, point{from[0] + (to[0]-from[0])*i/10, from[1] + (to[1]-from[1])*i/10}, 0, 1)
		time.Sleep(15 * time.Millisecond)
	}
}

// press presses a key, with more modifier keys held, and says who took it.
func (h *hands) press(key keyPress, flags uint) string {
	h.settle()
	who := nativeKey(h.s.window, key.chars, key.code, key.flags|flags)
	time.Sleep(100 * time.Millisecond)
	return keyTakers[who]
}

// noted are the tools of the file menus for the check: each notes what it
// was asked and does nothing. The list of apps is the system's own: asking
// for it shows nothing.
func (h *hands) noted() *fileTools {
	note := func(what string) func([]string) error {
		return func(paths []string) error {
			h.did <- what + ": " + strings.Join(paths, ", ")
			return nil
		}
	}
	return &fileTools{
		open: note("open"), reveal: note("show"), look: note("look at"), info: note("tell about"), chooseApp: note("choose an app for"),
		copyFiles: func(paths []string, cut bool) error {
			return note(map[bool]string{false: "copy", true: "cut"}[cut])(paths)
		},
		copyText: func(text string) error { return note("copy the text")([]string{text}) },
		apps:     platform.Apps,
		openWith: func(app string, paths []string) error { return note("open with " + filepath.Base(app))(paths) },
	}
}

// trial is one step under way: what it found, and what went wrong. The
// first thing that goes wrong ends it.
type trial struct {
	*hands
	notes []string
	wrong string
}

type stopped struct{}

func (t *trial) note(format string, args ...any) {
	t.notes = append(t.notes, fmt.Sprintf(format, args...))
}

func (t *trial) fail(format string, args ...any) {
	t.wrong = fmt.Sprintf(format, args...)
	panic(stopped{})
}

// step makes a step of the check out of what a person would do.
func (h *hands) step(name string, do func(t *trial)) step {
	t := &trial{hands: h}
	return step{name: name, apart: true, wait: time.Nanosecond, // do waits by itself
		do: func() {
			defer func() {
				if r := recover(); r != nil && r != (stopped{}) {
					panic(r)
				}
			}()
			do(t)
			t.unnoticed()
		},
		then: func() (bool, string) {
			if t.wrong != "" {
				return false, t.wrong
			}
			return true, strings.Join(t.notes, "; ")
		}}
}

// unnoticed fails the step if the check got in the user's way.
func (t *trial) unnoticed() {
	if bits := windowState(t.s.window); bits != 0 {
		var how []string
		for bit, text := range map[int]string{1: "the application came to the front", 2: "the window shows", 4: "the window took the keyboard"} {
			if bits&bit != 0 {
				how = append(how, text)
			}
		}
		sort.Strings(how)
		t.fail("the check got in the way: %s", strings.Join(how, ", "))
	}
}

// expect waits for the page to agree.
func (t *trial) expect(what, script string) {
	if ok, detail := t.see(script); !ok {
		t.fail("%s: %s", what, detail)
	}
}

// read returns what a script says about the page, once the page is at
// rest. Like expect it waits: a script that fails, as one that names an
// element the page has not made yet, is tried again. What the script does
// to the page is done once all the same: asked again, the page gives the
// answer it gave.
func (t *trial) read(expression string) string {
	t.settle()
	t.reads++
	key := fmt.Sprintf("%q", fmt.Sprintf("read %d", t.reads))
	ok, detail := t.see(`
		if (window.checkRead?.key === ` + key + `) return [true, window.checkRead.said];
		const said = ` + expression + `;
		window.checkRead = { key: ` + key + `, said };
		return [true, said];`)
	if !ok {
		t.fail("the page did not say %s: %s", expression, detail)
	}
	return detail
}

// at finds a point of an element of the page that a pointer can reach:
// along is 0 for its left end, 1 for its right end. element is a script
// for the element, or for a range of text.
func (t *trial) at(element string, along float64) (at point) {
	t.settle()
	ok, detail := t.see(fmt.Sprintf(`
		const el = %s;
		if (!el) return [false, "it is not in the page"];
		const node = el.nodeType ? el : el.commonAncestorContainer.parentElement;
		node.scrollIntoView({ block: "nearest", inline: "nearest" });
		const r = el.getBoundingClientRect();
		const x = r.left + 4 + (r.width - 8) * %f, y = r.top + r.height / 2;
		const hit = document.elementFromPoint(x, y);
		return [!!hit && node.contains(hit), hit ? x + " " + y : "it is out of sight"];`, element, along))
	if !ok {
		t.fail("nothing to click for %s: %s", element, detail)
	}
	if _, err := fmt.Sscan(detail, &at[0], &at[1]); err != nil {
		t.fail("no place to click for %s: the page said %q", element, detail)
	}
	return at
}

// row is a point of an item of the list, counted from 0.
func (t *trial) row(i int) point { return t.at(fmt.Sprintf("rows()[%d].cells[3]", i), 0.5) }

// field is a point of the control of a rule.
func (t *trial) field(name string) point {
	return t.at(`document.querySelector('[data-field="`+name+`"]')`, 0.5)
}

// unfold opens a folder of the tree, as its arrow would, once the tree
// holds it: a page that has just loaded puts its tree back one folder at a
// time, after the list.
func (t *trial) unfold(path string) {
	t.expect("the folder "+filepath.Base(path)+" of the tree", fmt.Sprintf(`
		const d = folders().find((row) => row.dataset.path === %q)?.parentElement;
		if (d) d.open = true;
		return [!!d, "the tree does not hold it; it marks " + marked()];`, path))
}

const footer = `document.querySelector("#counts").textContent`

// selected waits until the items with these names, and no others, are selected.
func (t *trial) selected(what string, names ...string) {
	want, count := "nothing", `!/\d selected/.test(`+footer+`)`
	if len(names) > 0 {
		for i, name := range names {
			names[i] = strings.Split(name, ".")[0]
		}
		want, count = strings.Join(names, "+"), fmt.Sprintf("counted(%d)", len(names))
	}
	t.expect(what, fmt.Sprintf(`return [picked() === %q && %s, "expected %s selected, found " + picked() + "; the footer says: " + %s];`, want, count, want, footer))
}

// menu waits for the one menu a right click at a point opened, and returns
// what it holds.
func (t *trial) menu(what string, at point) string {
	var seen []shownMenu
	for deadline := time.Now().Add(patience); len(seen) == 0 && time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		seen = menusSeen()
	}
	time.Sleep(100 * time.Millisecond)
	seen = append(seen, menusSeen()...)
	if len(seen) != 1 {
		t.fail("%s opened %d menus: %v", what, len(seen), seen)
	}
	if seen[0].where == "own" {
		t.fail("%s opened the web view's own menu: %s", what, seen[0].outline)
	}
	// The page rounds the place of the pointer to whole pixels.
	var x, y float64
	_, _ = fmt.Sscanf(seen[0].where, "%f,%f", &x, &y) // a place that cannot be read stays 0,0, and fails below
	if math.Abs(x-at[0]) > 1 || math.Abs(y-at[1]) > 1 {
		t.fail("%s opened its menu at %s, not at the pointer, %.0f,%.0f", what, seen[0].where, at[0], at[1])
	}
	return seen[0].outline
}

// noMenu waits a moment and fails if a menu opened.
func (t *trial) noMenu(what string) {
	time.Sleep(400 * time.Millisecond)
	if seen := menusSeen(); len(seen) > 0 {
		t.fail("%s opened a menu: %v", what, seen)
	}
}

// does waits for the entry chosen in a file menu to ask for its work.
func (t *trial) does(what, want string) {
	select {
	case got := <-t.did:
		if got != want {
			t.fail("%s asked to %q, not to %q", what, got, want)
		}
	case <-time.After(patience):
		t.fail("%s did nothing", what)
	}
}

// choose names the entry to choose in the menu that opens next.
func (t *trial) choose(entry string) {
	for len(t.did) > 0 {
		<-t.did
	}
	chooseNext(entry)
}

// inBar chooses an entry of the menu bar. The app takes an entry a moment
// after the menu lets go of it. For the entry of a mode inBar waits until
// the app is in that mode: from then on settle waits for the mode's page.
func (t *trial) inBar(entry string) {
	t.settle()
	if !chooseInMenuBar(entry) {
		t.fail("the menu bar has no entry %q: %s", entry, menuBar())
	}
	for _, mode := range gui.Modes {
		for deadline := time.Now().Add(patience); mode.Title == entry && t.s.session.Mode() != mode.ID; time.Sleep(time.Millisecond) {
			if time.Now().After(deadline) {
				t.fail("View, %s: the app stayed in %s", entry, t.s.session.Mode())
			}
		}
	}
}

// disk waits for the folder to hold these names.
func (t *trial) disk(what string, want []string) {
	for deadline := time.Now().Add(patience); listing(t.folder) != strings.Join(want, " "); time.Sleep(100 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.fail("%s: the folder holds %s", what, listing(t.folder))
		}
	}
}

// pageState is a script that says how the page stands, a fact a line: the
// window, where the keyboard is, and each thing that floats over the page
// with its place, what it holds and what reaches out of it.
const pageState = `
	const place = (e) => { const b = e.getBoundingClientRect(); return [b.left, b.top, b.right, b.bottom].map(Math.round).join(","); };
	const name = (e) => e.tagName.toLowerCase() + (e.id ? "#" + e.id : "") + [...e.classList].map((c) => "." + c).join("") + (e.dataset.field ? " (" + e.dataset.field + ")" : "");
	const probe = document.body.appendChild(document.createElement("div"));
	probe.style.cssText = "position: fixed; top: -200px; width: 100px; height: 100px; overflow: scroll";
	const bar = probe.offsetWidth - probe.clientWidth;
	probe.remove();
	const says = [location.pathname + " in a window " + innerWidth + " by " + innerHeight + ", " + devicePixelRatio + " pixels a point; a scroll bar takes " + bar + " px"];
	const focus = document.activeElement;
	says.push("the keyboard is in " + (!focus || focus === document.body ? "nothing" : name(focus) + ("value" in focus ? ", which holds " + JSON.stringify(String(focus.value).slice(0, 80)) : "")));
	const over = [...document.querySelectorAll("body *")].filter((e) => e.getClientRects().length && (getComputedStyle(e).position === "fixed" || e.matches("dialog[open]")));
	for (const e of over) {
		const b = e.getBoundingClientRect(), style = getComputedStyle(e);
		let line = "over the page: " + name(e) + " at " + place(e) + ", holding " + e.scrollWidth + " by " + e.scrollHeight + " in " + e.clientWidth + " by " + e.clientHeight;
		if (b.left < 0 || b.top < 0 || b.right > innerWidth || b.bottom > innerHeight) line += "; it reaches out of the window";
		if (e.scrollWidth > e.clientWidth + 1) {
			const edge = b.left + e.clientLeft + e.clientWidth - parseFloat(style.paddingRight);
			const out = [...e.querySelectorAll("*")].map((c) => [name(c), Math.round((c.getBoundingClientRect().right - edge) * 10) / 10])
				.filter((c) => c[1] > 0.5).sort((x, y) => y[1] - x[1]).slice(0, 3);
			line += "; it scrolls sideways" + (out.length ? ": " + out.map((c) => c[0] + " reaches " + c[1] + " px into its padding of " + style.paddingRight).join(", ") : "");
		}
		says.push(line);
	}
	if (!over.length) says.push("nothing floats over the page");
	const page = document.scrollingElement;
	if (page.scrollWidth > page.clientWidth + 1 || page.scrollHeight > page.clientHeight + 1)
		says.push("the page scrolls: it holds " + page.scrollWidth + " by " + page.scrollHeight + " in " + page.clientWidth + " by " + page.clientHeight);
	says.push("the footer says: " + (document.querySelector("footer")?.textContent.replace(/\s+/g, " ").trim().slice(0, 240) ?? "no footer"));
	return [true, says.join("\n")];`

// evidence prints what a failed step said and how it left the page, and
// keeps it where --shots says: the words in a file, and a picture of the
// window as it stands. n is the step's number.
func (h *hands) evidence(n int, said []string) {
	_, state := h.lookFor(pageState, 3*time.Second)
	said = append(said, "      The page, as the step left it:")
	for _, line := range strings.Split(state, "\n") {
		said = append(said, "        "+line)
	}
	fmt.Println(strings.Join(said, "\n"))
	if *shots == "" {
		return
	}
	dir, err := filepath.Abs(*shots)
	if err == nil {
		err = os.MkdirAll(dir, 0o755)
	}
	if err != nil {
		return
	}
	name := fmt.Sprintf("failed-step-%02d", n)
	kept := []string{name + ".txt"}
	if engine := webEngine(); engine != "" {
		said = append([]string{engine}, said...)
	}
	_ = os.WriteFile(filepath.Join(dir, name+".txt"), []byte(strings.Join(said, "\n")+"\n"), 0o644)
	if nativeInput {
		file := filepath.Join(dir, name+".png")
		_ = os.Remove(file)
		_ = os.Remove(file + ".err")
		snapshot(h.s.window, file)
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
			if _, err := os.Stat(file); err == nil {
				kept = append(kept, name+".png")
				break
			}
		}
	}
	fmt.Printf("      Kept in %s: %s\n", *shots, strings.Join(kept, ", "))
}

// tidy does what a step does as it ends, for one that failed halfway: what
// is open is put away and the rules are reset, so that the step after it
// meets the window it expects.
func (h *hands) tidy() {
	h.press(keyEscape, 0)
	h.settle()
	chooseInMenuBar("Reset All Rules")
}

// picture saves what the hidden window shows, for a person or an agent to
// look at, when --shots says where and the system gives a picture of its
// window: macOS alone does, so a step that runs on every system asks for
// one freely. What is worth a picture is worth a look at its fields: each
// has a name that a screen reader can say, those that a script made
// included.
func (t *trial) picture(name string) {
	t.expect("the fields on show for "+name, `const none = unnamed(); return [none.length === 0, "these have no name: " + none.join(", ")];`)
	if *shots == "" || !nativeInput {
		return
	}
	dir, err := filepath.Abs(*shots)
	if err == nil {
		err = os.MkdirAll(dir, 0o755)
	}
	if err != nil {
		t.fail("no folder for the pictures: %v", err)
	}
	file := filepath.Join(dir, name)
	_ = os.Remove(file)
	_ = os.Remove(file + ".err")
	snapshot(t.s.window, file)
	for deadline := time.Now().Add(patience); time.Now().Before(deadline); time.Sleep(100 * time.Millisecond) {
		if why, err := os.ReadFile(file + ".err"); err == nil {
			_ = os.Remove(file + ".err")
			t.fail("no picture of the window: %s", why)
		}
		f, err := os.Open(file)
		if err != nil {
			continue
		}
		img, err := png.Decode(f)
		f.Close()
		if err != nil {
			t.fail("the picture %s cannot be read: %v", file, err)
		}
		// A page that did not draw is one colour.
		colours, b := map[[3]uint32]bool{}, img.Bounds()
		for y := 0; y < 40; y++ {
			for x := 0; x < 40; x++ {
				r, g, bl, _ := img.At(b.Min.X+b.Dx()*x/40, b.Min.Y+b.Dy()*y/40).RGBA()
				colours[[3]uint32{r, g, bl}] = true
			}
		}
		if len(colours) < 8 {
			t.fail("the picture %s is all but blank: %d colours", file, len(colours))
		}
		t.note("picture: %s", filepath.Join(*shots, name))
		return
	}
	t.fail("no picture of the window appeared")
}

// entries splits the outline of a menu into its entries, submenus kept whole.
func entries(outline string) (out []string) {
	depth, start := 0, 0
	for i := 0; i < len(outline); i++ {
		switch {
		case outline[i] == '[':
			depth++
		case outline[i] == ']':
			depth--
		case depth == 0 && strings.HasPrefix(outline[i:], " | "):
			out = append(out, outline[start:i])
			start = i + 3
		}
	}
	return append(out, outline[start:])
}

// submenu returns the entries of the submenu with this title.
func submenu(outline, title string) []string {
	for _, e := range entries(outline) {
		if rest, ok := strings.CutPrefix(e, title+" > ["); ok {
			return entries(strings.TrimSuffix(rest, "]"))
		}
	}
	return nil
}

// repeated returns the entries that a menu shows more than once.
func repeated(entries []string) (out []string) {
	seen := map[string]int{}
	for _, e := range entries {
		if seen[e]++; e != "-" && seen[e] == 2 {
			out = append(out, e)
		}
	}
	return out
}

// nativeSteps are the steps that use the window itself. They follow the
// scripted ones, and start where those end: the first mode, three files.
func (c *checker) nativeSteps(h *hands) []step {
	if !nativeInput {
		fmt.Println("      (real clicks, keys and menus are tried on macOS only)")
		return nil
	}
	s, folder := h.s, h.folder
	names := strings.Fields(listing(folder))
	if len(names) != 3 {
		return []step{h.step("the folder of the check holds three files", func(t *trial) { t.fail("it holds %v", names) })}
	}
	first, second, third := names[0], names[1], names[2]
	renamed := []string{"new_" + first, "new_" + second, third}
	path := func(name string) string { return filepath.Join(folder, name) }
	other := filepath.Join(filepath.Dir(folder), "other")
	treeRow := func(path string) string {
		return fmt.Sprintf("folders().find((row) => row.dataset.path === %q)?.querySelector(\"span\")", path)
	}
	// The word of a panel's title: a range, as the title is bare text.
	title := func(panel string) string {
		return `(() => { const r = document.createRange(); r.selectNodeContents([...document.querySelector('fieldset[data-panel="` + panel +
			`"] legend label').childNodes].find((n) => n.nodeType === 3 && n.textContent.trim())); return r; })()`
	}
	fileEntries := " | - | Show in Finder | Quick Look | Get Info | - | Copy | "
	modes := make([]string, len(gui.Modes))
	for i, mode := range gui.Modes {
		modes[i] = mode.Title
	}
	var byKey []string // as the View menu lists them
	for _, mode := range gui.ModesByKey() {
		byKey = append(byKey, mode.Title)
	}

	// The menu bar, as the window has it. An application in the background
	// shows none, so it is only there to be used below.
	s.addMenus()

	return []step{
		h.step("real clicks select: one item, with Shift up to an item, with Command one more or less", func(t *trial) {
			hideMenus()
			s.menus.instead = h.noted()
			s.session.Menu = s.menus.show // until here the page's requests were only noted
			t.expect("the page", `
				once("checkReal", () => { window.checkReal = []; document.addEventListener("mousedown", (e) => window.checkReal.push(e.isTrusted), true); });
				return [shows("classic"), where()];`)
			t.click(t.row(0), 0)
			t.selected("a click", first)
			t.click(t.row(2), shift)
			t.selected("Shift and a click", first, second, third)
			t.click(t.row(1), command)
			t.selected("Command and a click", first, third)
			t.expect("the clicks", `return [window.checkReal.length === 3 && window.checkReal.every(Boolean), "the page saw " + window.checkReal.length + " presses; all real: " + window.checkReal.every(Boolean)];`)
			t.note("the page took them for a person's")
		}),
		h.step("a drag and a double click in the list select no text; in the footer a drag does", func(t *trial) {
			const none = `return [String(getSelection()) === "", "the text " + JSON.stringify(String(getSelection())) + " is selected"];`
			t.drag(t.at("rows()[0].cells[0]", 0.1), t.at("rows()[2].cells[3]", 0.6))
			t.expect("a drag over three items", none)
			t.selected("a drag over three items", first)
			t.doubleClick(t.at("rows()[1].cells[0]", 0.3))
			t.expect("a double click on a name", none)
			// The same drag elsewhere does select text: only the list is different.
			spot := `document.querySelector("#counts")`
			t.drag(t.at(spot, 0), t.at(spot, 1))
			t.expect("a drag along the footer", `return [String(getSelection()).trim() !== "", "no text is selected"];`)
			t.note("the footer's text: %s", t.read(`JSON.stringify(String(getSelection()))`))
			t.read(`(getSelection().removeAllRanges(), "")`)
		}),
		h.step("the arrow keys move the selection, Shift stretches it, Command+A selects all, Escape none", func(t *trial) {
			t.click(t.row(0), 0)
			t.selected("a click", first)
			t.press(keyDown, 0)
			t.selected("Down", second)
			t.press(keyDown, shift)
			t.selected("Shift and Down", second, third)
			who := t.press(keyPress{"a", 0, 0}, command)
			t.selected("Command+A", first, second, third)
			t.expect("Command+A", `return [String(getSelection()) === "", "it selected the text of the page too"];`)
			t.press(keyEscape, 0)
			t.selected("Escape")
			t.note("Command+A went to %s", who)
		}),
		h.step("a right click selects the item and opens the system's menu for it; the entry chosen does its work", func(t *trial) {
			t.choose("Copy Name")
			at := t.row(2)
			t.rightClick(at, false)
			t.selected("a right click", third)
			got := t.menu("a right click on an item", at)
			// One file: its menu also lists what the file holds inside.
			oneFile := strings.Replace(fileEntries, "Get Info", "Get Info | Show File Tags", 1)
			if !strings.HasPrefix(got, "Open | Open With > [") || !strings.HasSuffix(got, " | Other…]"+oneFile+"Copy Name | Copy Path | - | Select All") {
				t.fail("the menu of one item holds: %s", got)
			}
			t.does("Copy Name", "copy the text: "+third)
			if apps := submenu(got, "Open With"); len(apps) < 3 || !strings.HasSuffix(apps[0], " (default)") {
				t.fail("Open With holds: %v", apps)
			}

			// Inside a selection of two, the menu is for both.
			t.click(t.row(0), 0)
			t.click(t.row(1), shift)
			t.selected("Shift and a click", first, second)
			t.choose("Show in Finder")
			at = t.row(1)
			t.rightClick(at, false)
			got = t.menu("a right click in the selection", at)
			if !strings.HasSuffix(got, fileEntries+"Copy Names | Copy Paths | - | Select All") {
				t.fail("the menu of two items holds: %s", got)
			}
			t.does("Show in Finder", "show: "+path(first)+", "+path(second))
			t.selected("a right click in the selection", first, second)
			t.choose("Other…")
			t.rightClick(at, false)
			t.menu("a right click in the selection", at)
			t.does("Open With, Other…", "choose an app for: "+path(first)+", "+path(second))

			// Show File Tags opens the list of what the one file holds inside: nothing here, as it is no song.
			t.click(t.row(2), 0)
			t.selected("a click", third)
			t.choose("Show File Tags")
			at = t.row(2)
			t.rightClick(at, false)
			t.menu("a right click on an item", at)
			t.expect("Show File Tags", fmt.Sprintf(`const d = document.querySelector("dialog.file-tags");
				return [!!d?.open && d.querySelector("h2").textContent === "Tags of " + %q && d.querySelector("#tags-says").textContent === "Only supported tags are shown." &&
					d.querySelector(".none")?.textContent === "No supported tags were found in this file.", d?.open ? "it says: " + d.textContent.replace(/\s+/g, " ").slice(0, 300) : "no dialog"];`, third))
			t.read(`(document.querySelector("#tags-close").click(), "")`)
			t.expect("a click on Close", `return [!document.querySelector("dialog.file-tags").open, "the dialog is open"];`)
			t.choose("")
			t.note("the menu: %s", got)
		}),
		h.step("a right click on a folder of the tree opens the folder's menu; a click opens the folder", func(t *trial) {
			t.choose("Get Info")
			at := t.at(treeRow(other), 0.5)
			t.rightClick(at, false)
			got := t.menu("a right click on a folder", at)
			if got != "Open | - | Show in Finder | Get Info | - | Copy | Copy Name | Copy Path" {
				t.fail("the menu of a folder holds: %s", got)
			}
			t.note("the menu: %s", got)
			t.does("Get Info", "tell about: "+other)
			t.choose("")
			t.expect("after the menu", `return [shows("classic") && marked() === folder, "the tree marks " + marked() + "; " + where()];`)

			t.click(at, 0)
			t.expect("a click on the folder next door", fmt.Sprintf(`return [rows().length === 1 && files().includes("inner") && marked() === %q, "the tree marks " + marked() + "; the list shows " + rows().length + " items"];`, other))
			t.click(t.at(treeRow(folder), 0.5), 0)
			t.expect("a click on the first folder", `return [shows("classic") && marked() === folder, "the tree marks " + marked() + "; " + where()];`)
		}),
		h.step("a right click in a text field opens Cut, Copy and Paste; on a word of the window, Copy", func(t *trial) {
			at := t.field("add.prefix")
			t.rightClick(at, false)
			if got := t.menu("a right click in a text field", at); got != "Cut | Copy | Paste | - | Select All" {
				t.fail("the menu of a text field holds: %s", got)
			}
			at = t.at(title("regex"), 0.5)
			t.rightClick(at, false)
			if got := t.menu("a right click on a word", at); got != "Copy" {
				t.fail("the menu of a word holds: %s", got)
			}
			t.note("the word: %s", t.read(`JSON.stringify(String(getSelection()))`))
			t.read(`(getSelection().removeAllRanges(), "")`)
		}),
		h.step("a right click does not switch a panel on or off", func(t *trial) {
			on := func() string {
				return t.read(`["regex.on", "replace.on"].map((f) => f + " " + document.querySelector('[data-field="' + f + '"]').checked).join(", ")`)
			}
			was := on()
			// With no menu on the screen to take it, the web view sees the button let go.
			t.rightClick(t.field("replace.on"), true)
			t.noMenu("a right click on a checkbox")
			// A right click on a title selects its word and asks for the
			// word's Copy: the step waits for that menu, however long its
			// answer takes, so that no later step finds it.
			at := t.at(title("regex"), 0.5)
			t.rightClick(at, true)
			if got := t.menu("a right click on a title", at); got != "Copy" {
				t.fail("the menu of a title holds: %s", got)
			}
			t.read(`(getSelection().removeAllRanges(), "")`)
			if is := on(); is != was {
				t.fail("the panels were %s; after two right clicks they are %s", was, is)
			}
			t.note("on a checkbox and on a title, with the button let go: %s", was)
		}),
		h.step("a click on the label of a field puts the cursor in the field, and typing there gives the selected items new names", func(t *trial) {
			t.click(t.row(0), 0)
			t.click(t.row(1), shift)
			t.selected("Shift and a click", first, second)
			t.click(t.at(`document.querySelector('label[for="' + prefix().id + '"]')`, 0.5), 0)
			t.expect("a click on the label Prefix", `return [document.activeElement === prefix(), "the cursor is in " + (document.activeElement.dataset.field || document.activeElement.tagName)];`)
			for _, ch := range "new_" {
				t.press(keyPress{string(ch), 0, 0}, 0)
			}
			t.expect("typing new_", fmt.Sprintf(`return [prefix().value === "new_" && files().includes(%q) && files().includes(%q) && !files().includes(%q),
				"the field holds " + JSON.stringify(prefix().value) + "; the list: " + files().slice(0, 80)];`, renamed[0], renamed[1], "new_"+third))
			t.colours(modes[0], true)
			t.parts(modes[0])
			t.picture("classic.png")
		}),
		h.step("Command+Return renames and Command+Z undoes; so do Rename and Undo Rename of the Actions menu", func(t *trial) {
			ready := func(button string) {
				t.expect("the button "+button, `return [!document.querySelector("#`+button+`").disabled, "it is disabled"];`)
			}
			ready("rename")
			who := t.press(keyReturn, command)
			t.disk("Command+Return", renamed)
			ready("undo")
			t.inBar("Undo Rename")
			t.disk("Undo Rename", names)
			ready("rename")
			t.inBar("Rename")
			t.disk("Rename", renamed)
			ready("undo")
			t.click(t.row(2), 0) // out of the text field, where Command+Z undoes typing
			t.press(keyPress{"z", 6, 0}, command)
			t.disk("Command+Z", names)
			// The disk has the old names before the window has the answer: a click
			// made meanwhile is on a list that is about to be drawn again.
			t.expect("Command+Z, in the window", `const says = document.querySelector("#chain").textContent; return [says.includes("Rename undone"), "the footer says " + JSON.stringify(says)];`)
			t.note("Command+Return went to %s", who)
		}),
		h.step("a rename takes the edit typed just before it, also one that has left and is not answered yet, runs once when asked twice, and never behind a dialog; a slow double click opens a folder of the list", func(t *trial) {
			button := func(id string) {
				t.expect("the button "+id, `return [!document.querySelector("#`+id+`").disabled, "it is disabled"];`)
			}
			undone := func(what string) {
				button("undo")
				t.inBar("Undo Rename")
				t.disk(what, names)
			}
			t.click(t.row(0), 0)
			t.click(t.row(1), shift)
			t.selected("Shift and a click", first, second)

			// An edit waits a moment before it is sent: the rename must not leave before it.
			t.click(t.field("add.prefix"), 0)
			nativeKey(t.s.window, "x", 0, 0)
			nativeKey(t.s.window, keyReturn.chars, keyReturn.code, command)
			typed := t.read(`prefix().value`)
			if typed == "new_" || !strings.Contains(typed, "x") {
				t.fail("a letter typed in the field left it as %q", typed)
			}
			again := []string{typed + first, typed + second, third}
			sort.Strings(again)
			t.disk("Command+Return right after a letter", again)
			undone("Undo Rename")

			// The edit may have left when Rename is asked, its answer not back yet, as
			// in a folder that is slow to read: the rename waits for the names it gives.
			button("rename")
			sent, release := t.c.hold("/api/panels")
			defer release()
			nativeKey(t.s.window, "y", 0, 0)
			select {
			case <-sent:
			case <-time.After(patience):
				t.fail("the edit of a letter never left")
			}
			nativeKey(t.s.window, keyReturn.chars, keyReturn.code, command)
			t.look(`return [true, ""];`) // the page has had the key by the time it answers
			release()
			if typed = t.read(`prefix().value`); !strings.Contains(typed, "y") {
				t.fail("a second letter typed in the field left it as %q", typed)
			}
			again = []string{typed + first, typed + second, third}
			sort.Strings(again)
			t.disk("Command+Return after an edit that had left", again)
			undone("Undo Rename")

			// Asked twice before the first answer is back, it renames once and says so.
			button("rename")
			nativeKey(t.s.window, keyReturn.chars, keyReturn.code, command)
			nativeKey(t.s.window, keyReturn.chars, keyReturn.code, command)
			t.disk("Command+Return twice", again)
			t.expect("Command+Return twice", `
				const says = document.querySelector("#chain").textContent;
				return [says.includes("Renamed 2 items") && document.querySelector("#rename").disabled && !document.querySelector("#undo").disabled, "the footer says " + JSON.stringify(says)];`)
			// The rules were just used: in another mode Rename waits for a change as well.
			for _, to := range []int{1, 0} {
				t.read(`(() => { const list = document.querySelector("#mode"); list.value = "` + gui.Modes[to].ID + `"; list.dispatchEvent(new Event("change")); return ""; })()`)
				t.expect("Rename after a rename, in "+modes[to], `
					const rename = document.querySelector("#rename");
					return [shows("`+gui.Modes[to].ID+`") && !!rename && rename.disabled, where() + "; Rename is " + (rename?.disabled ? "off" : "on")];`)
			}
			undone("Undo Rename again")

			// Behind a dialog nothing is renamed, by the keys or by the menu bar.
			button("rename")
			t.inBar("Import / Export Rules…")
			t.expect("Import / Export Rules…", `return [!!document.querySelector("dialog.transfer")?.open, "nothing opened"];`)
			t.click(t.at(`document.querySelector("#transfer-text")`, 0.5), 0)
			t.press(keyReturn, command)
			t.inBar("Rename")
			time.Sleep(500 * time.Millisecond)
			t.disk("Command+Return and Rename behind the dialog", names)
			t.click(t.at(`document.querySelector("#transfer-close")`, 0.5), 0)
			t.expect("a click on Close", `return [!document.querySelector("dialog.transfer").open, "it is still open"];`)

			// The first press of a double click selects, and the list is drawn again under the pointer.
			t.click(t.at(treeRow(other), 0.5), 0)
			t.expect("a click on the folder next door", fmt.Sprintf(`return [rows().length === 1 && files().includes("inner") && marked() === %q, "the tree marks " + marked() + "; the list shows " + rows().length + " items"];`, other))
			t.slowDoubleClick(t.row(0))
			t.expect("a slow double click on a folder of the list", fmt.Sprintf(`return [marked() === %q && rows().length === 0, "the tree marks " + marked() + "; the list shows " + rows().length + " items"];`, filepath.Join(other, "inner")))
			t.click(t.at(treeRow(folder), 0.5), 0)
			t.expect("a click on the first folder", `return [shows("classic") && marked() === folder, "the tree marks " + marked() + "; " + where()];`)

			// The window's own list of the modes: the View menu marks what it chose.
			for _, to := range []int{1, 0} {
				t.read(`(() => { const list = document.querySelector("#mode"); list.value = "` + gui.Modes[to].ID + `"; list.dispatchEvent(new Event("change")); return ""; })()`)
				t.expect("the list of modes, "+modes[to], `return [shows("`+gui.Modes[to].ID+`"), where()];`)
				// Of the modes, the one on show and no other.
				marked := func() (of []string) {
					for _, entry := range entries(menuMarks()) {
						if slices.Contains(modes, entry) {
							of = append(of, entry)
						}
					}
					return of
				}
				for deadline := time.Now().Add(2 * time.Second); !slices.Equal(marked(), modes[to:to+1]) && time.Now().Before(deadline); {
					time.Sleep(50 * time.Millisecond)
				}
				if got := marked(); !slices.Equal(got, modes[to:to+1]) {
					t.fail("the window shows %s; the menu bar marks %v", modes[to], got)
				}
			}
			t.note("the field held %q", typed)
		}),
		h.step("in the tree only the arrow folds a folder; a number field left empty means the panel's own number", func(t *trial) {
			row := fmt.Sprintf("folders().find((row) => row.dataset.path === %q)", other)
			open := func(what string, want bool) {
				t.expect(what, fmt.Sprintf(`const d = %s?.parentElement; return [!!d && d.open === %t && marked() === %q, "the folder is " + (d?.open ? "open" : "folded") + "; the tree marks " + marked()];`, row, want, other))
			}
			// The arrow is drawn before the icon: its middle is halfway from the row's edge to the icon.
			arrow := func() (at point) {
				if _, err := fmt.Sscanf(t.read(fmt.Sprintf(`(() => { const r = %s, a = r.getBoundingClientRect(), i = r.firstElementChild.getBoundingClientRect(); return (a.left + i.left) / 2 + " " + (a.top + a.bottom) / 2; })()`, row)), "%g %g", &at[0], &at[1]); err != nil {
					t.fail("the page gave no place for the arrow of %s: %v", row, err)
				}
				return at
			}
			t.unfold(other)
			t.click(t.at(treeRow(other), 0.5), 0)
			open("a click on the name of an open folder", true)
			t.click(arrow(), 0)
			open("a click on its arrow", false)
			t.click(arrow(), 0)
			open("a click on its arrow again", true)
			t.click(t.at(treeRow(folder), 0.5), 0)
			t.expect("a click on the first folder", `return [marked() === folder, "the tree marks " + marked()];`)

			// The name, then its new name: the number of the first item.
			ext := filepath.Ext(first)
			numbered := func(what, number string) {
				t.expect(what, fmt.Sprintf(`return [files().includes(%q), "the list: " + files().slice(0, 60)];`, first+strings.TrimSuffix(first, ext)+"_"+number+ext))
			}
			set := func(field, value string) {
				t.read(`(() => { const c = document.querySelector('[data-field="` + field + `"]'); c.value = "` + value + `"; c.dispatchEvent(new Event("input", { bubbles: true })); return ""; })()`)
			}
			t.inBar("Reset All Rules") // the steps before left a prefix
			t.expect("Reset All Rules", `return [prefix().value === "", "the prefix is " + JSON.stringify(prefix().value)];`)
			t.click(t.row(0), 0)
			t.selected("a click", first)
			set("numbering.mode", "suffix")
			numbered("Numbering as a suffix", "1")
			set("numbering.start", "5")
			numbered("Start 5", "5")
			set("numbering.start", "")
			numbered("Start left empty", "1")
			t.read(`(() => { document.querySelector('[data-field="numbering.start"]').dispatchEvent(new FocusEvent("focusout", { bubbles: true })); return ""; })()`)
			t.expect("the empty field, once left", `const c = document.querySelector('[data-field="numbering.start"]'); return [c.value === "1", "it holds " + JSON.stringify(c.value)];`)
			t.inBar("Reset All Rules")
			t.expect("Reset All Rules again", `return [document.querySelector('[data-field="numbering.mode"]').value === "none", "Numbering is still on"];`)

			// A filter that hides selected items says how many left the selection.
			t.click(t.row(0), 0)
			t.click(t.row(1), shift)
			t.selected("Shift and a click", first, second)
			set("filters.mask", "*"+filepath.Ext(third))
			t.expect("a mask that hides the two selected items", `const says = document.querySelector("#chain").textContent;
				return [rows().length === 1 && says.includes("2 selected items are no longer in the list"), rows().length + " items; the footer says " + JSON.stringify(says)];`)
			t.inBar("Reset All Rules")
			t.expect("Reset All Rules, a third time", `return [rows().length === 3, rows().length + " items"];`)
		}),
		h.step("with Subfolders on, a long folder path is cut and the name beside it stays whole", func(t *trial) {
			// A file six folders down, under the folder next door: its path is far longer than the column.
			top := filepath.Join(other, "inner", "a-folder-with-a-long-name")
			deep := filepath.Join(top, strings.Repeat("a-folder-with-a-long-name"+string(filepath.Separator), 5))
			const name = "kept-whole.txt"
			if err := os.MkdirAll(deep, 0o755); err != nil {
				t.fail("the folders: %v", err)
			}
			if err := os.WriteFile(filepath.Join(deep, name), []byte("x"), 0o644); err != nil {
				t.fail("the file: %v", err)
			}
			defer os.RemoveAll(top)
			subfolders := `document.querySelector('[data-field="filters.subfolders"]')`
			t.click(t.at(treeRow(other), 0.5), 0)
			t.expect("a click on the folder next door", fmt.Sprintf(`return [marked() === %q && rows().length === 1, "the tree marks " + marked() + "; the list shows " + rows().length + " items"];`, other))
			t.click(t.at(subfolders, 0.5), 0)
			t.expect("a click on Subfolders", fmt.Sprintf(`const row = rows().find((r) => r.cells[0].textContent.endsWith(%q));
				if (!row) return [false, "the list shows " + rows().length + " items, the file not among them"];
				const dir = row.querySelector(".dir"), whole = row.querySelector(".fname .head") || row.querySelector(".cell span:last-child");
				// What a text needs and what it has, to a hundredth of a pixel: a name that lacks less than one is cut as well.
				const needs = (el) => { const all = document.createRange(); all.selectNodeContents(el); return all.getBoundingClientRect().width; };
				const has = (el) => el.getBoundingClientRect().width;
				const cut = (el) => needs(el) > has(el) + 0.01;
				const said = (el) => has(el).toFixed(2) + " of " + needs(el).toFixed(2) + "px";
				// No item loses the end of its name, a folder with a long name among them.
				const lost = rows().filter((r) => r.cells[0].querySelector(".cell").lastElementChild.getBoundingClientRect().right > r.cells[0].getBoundingClientRect().right + 0.01);
				return [!!dir && cut(dir) && getComputedStyle(dir).textOverflow === "ellipsis" && has(dir) > 20 && !cut(whole) && !lost.length,
					dir ? "the path shows " + said(dir) + "; the name " + said(whole) + "; " + lost.length + " items lose the end of their name" : "the item shows no folder"];`, name))
			t.picture("subfolders.png")
			t.click(t.at(subfolders, 0.5), 0)
			t.expect("a click on Subfolders again", `return [rows().length === 1, "the list shows " + rows().length + " items"];`)
			t.click(t.at(treeRow(folder), 0.5), 0)
			t.expect("a click on the first folder", `return [marked() === folder && rows().length === 3, "the tree marks " + marked() + "; the list shows " + rows().length + " items"];`)
		}),
		h.step("a double click on a folder of the tree folds it or opens it; on a folder of the list it shows what is in it", func(t *trial) {
			row := fmt.Sprintf("folders().find((row) => row.dataset.path === %q)", other)
			is := func(what string, open bool) {
				t.expect(what, fmt.Sprintf(`const d = %s?.parentElement; return [!!d && d.open === %t && marked() === %q, "the folder is " + (d?.open ? "open" : "folded") + "; the tree marks " + marked()];`, row, open, other))
			}
			name := func() point { return t.at(treeRow(other), 0.5) }
			t.unfold(other)
			t.doubleClick(name())
			is("a double click on the name of an open folder", false)
			t.doubleClick(name())
			is("a double click on the name of a folded folder", true)
			t.click(name(), 0)
			is("a click on its name", true)
			t.expect("the folder next door", `return [rows().length === 1 && files().includes("inner"), "the list shows " + rows().length + " items"];`)
			t.doubleClick(t.at("rows()[0].cells[0]", 0.3))
			t.expect("a double click on a folder of the list", fmt.Sprintf(`return [marked() === %q && rows().length === 0, "the tree marks " + marked() + "; the list shows " + rows().length + " items"];`, filepath.Join(other, "inner")))
			t.click(t.at(treeRow(folder), 0.5), 0)
			t.expect("a click on the first folder", `return [marked() === folder && rows().length === 3, "the tree marks " + marked() + "; the list shows " + rows().length + " items"];`)
		}),
		h.step("a drag of the edge between two headings gives a column more room and its neighbour less, in every mode and for the next run; a double click on the edge takes the widths back", func(t *trial) {
			widths := `[...document.querySelectorAll(".files th")].map((th) => Math.round(th.getBoundingClientRect().width))`
			edge := `document.querySelector(".files th .col-edge")`
			var name, renamed int
			var rest string
			if n, _ := fmt.Sscanf(t.read(widths+`.slice(0, 2).join(" ") + " " + `+widths+`.slice(2).join()`), "%d %d %s", &name, &renamed, &rest); n != 3 {
				t.fail("the widths of the columns could not be read")
			}
			sorted := t.read(`String(document.querySelectorAll(".files th[aria-sort]").length)`)
			are := func(what string, first, second int, kept bool) {
				t.expect(what, fmt.Sprintf(`const w = %s, kept = (await (await fetch("/api/state")).json()).layout.columns || [];
					const near = (a, b) => Math.abs(a - b) <= 1;
					return [near(w[0], %d) && near(w[1], %d) && w.slice(2).join() === %q && (%t ? kept[0] === w[0] && !kept[1] : kept.length === 0) &&
						String(document.querySelectorAll(".files th[aria-sort]").length) === %q,
						"the columns are " + w.join(", ") + "; kept: " + (kept.join(", ") || "none") + "; " + document.querySelectorAll(".files th[aria-sort]").length + " headings sort the list"];`,
					widths, first, second, rest, kept, sorted))
			}
			from := t.at(edge, 0.5)
			t.drag(from, point{from[0] + 60, from[1]})
			are("a drag of the first edge, 60 to the right", name+60, renamed-60, true)
			t.picture("columns.png")
			// Let go while a real button is down, the left button is a move that names it: see the Recipe step.
			from = t.at(edge, 0.5)
			t.hold(from, point{from[0] - 20, from[1]})
			t.read(`(` + edge + `.dispatchEvent(new PointerEvent("pointermove", { bubbles: true, button: 0, buttons: 2 })), "told")`)
			are("the edge let go, 20 to the left, while another button is down", name+40, renamed-40, true)
			t.mouse(leftUp, point{from[0] - 20, from[1]}, 0, 1)
			time.Sleep(200 * time.Millisecond)
			t.inBar(modes[1])
			t.expect("View, "+modes[1], `return [shows("`+gui.Modes[1].ID+`"), where()];`)
			// Another mode has other widths of its own: the Name column is as wide there, and New Name takes what is left.
			t.expect("the columns in "+modes[1], fmt.Sprintf(`const w = %s, kept = (await (await fetch("/api/state")).json()).layout.columns || [];
				const list = document.querySelector("#list");
				return [Math.abs(w[0] - %d) <= 1 && kept[0] === w[0] && w[1] >= 120 && list.scrollWidth <= list.clientWidth, "the columns are " + w.join(", ") + "; kept: " + kept.join(", ") +
					"; the list is " + list.clientWidth + " wide and holds " + list.scrollWidth];`, widths, name+40))
			t.inBar(modes[0])
			t.expect("View, "+modes[0], `return [shows("`+gui.Modes[0].ID+`"), where()];`)
			t.doubleClick(t.at(edge, 0.5))
			are("a double click on the edge", name, renamed, false)
		}),
		h.step("Command with 1 and 2 shows Recipe and Classic, as the View menu says", func(t *trial) {
			for _, to := range []struct {
				key  keyPress
				mode string
			}{{keyPress{"1", 18, 0}, "recipe"}, {keyPress{"2", 19, 0}, "classic"}} {
				who := t.press(to.key, command)
				t.expect("Command+"+to.key.chars, `return [location.pathname === "/modes/`+to.mode+`/" && rows().length === 3, where()];`)
				t.note("Command+%s went to %s", to.key.chars, who)
			}
		}),
		h.step("the tree lists hidden folders while the Filters panel shows hidden items, takes a backslash for a character of a name, marks the folder on show also when the answer that opened it was overtaken, and a drag of its edge makes it wider, for the next run too", func(t *trial) {
			parent := filepath.Dir(folder)
			odd, secret := filepath.Join(parent, `back\slash`), filepath.Join(parent, ".secret")
			deep := filepath.Join(odd, "deep")
			deeper := filepath.Join(deep, "deeper")
			for _, dir := range []string{deeper, secret} {
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.fail("cannot make %s: %v", dir, err)
					return
				}
			}
			defer os.RemoveAll(odd)
			defer os.RemoveAll(secret)
			tree := `"the tree shows " + folders().map((row) => row.dataset.path.slice(` + fmt.Sprint(len(parent)+1) + `)).join(", ") + " and marks " + [...document.querySelectorAll("#tree summary.sel")].map((row) => row.dataset.path.slice(` + fmt.Sprint(len(parent)+1) + `)).join(" and ") + "; the list shows " + rows().length + " items of " + document.getElementById("path")?.value`
			count := func(path string) string {
				return fmt.Sprintf(`folders().filter((row) => row.dataset.path === %q).length`, path)
			}
			hidden := func(on bool) {
				t.read(fmt.Sprintf(`(() => { const c = document.querySelector('[data-field="filters.hidden"]'); c.checked = %t; c.dispatchEvent(new Event("input", { bubbles: true })); return ""; })()`, on))
			}
			t.expect("before", `return [`+count(secret)+` === 0 && marked() === folder, `+tree+`];`)
			hidden(true)
			t.expect("Hidden of the Filters panel", `return [`+count(secret)+` === 1 && `+count(odd)+` === 1 && marked() === folder, `+tree+`];`)
			hidden(false)
			t.expect("Hidden switched off", `return [`+count(secret)+` === 0 && `+count(odd)+` === 1 && marked() === folder, `+tree+`];`)

			// A folder two levels under the one with the backslash, reached through the list: the tree
			// has no row for it yet, and finds its way down by the parts of the path.
			t.click(t.at(treeRow(odd), 0.5), 0)
			t.expect("a click on the folder with a backslash", fmt.Sprintf(`return [marked() === %q && rows().length === 1 && files().includes("deep"), `+tree+`];`, odd))
			t.doubleClick(t.at("rows()[0].cells[0]", 0.3))
			t.expect("a double click on its folder in the list", fmt.Sprintf(`return [marked() === %q && rows().length === 1 && files().includes("deeper"), `+tree+`];`, deep))
			t.doubleClick(t.at("rows()[0].cells[0]", 0.3))
			t.expect("a double click on the folder in that one", fmt.Sprintf(`return [marked() === %q && rows().length === 0 && `+count(odd)+` === 1 && `+count(filepath.Join(parent, "back"))+` === 0
				&& folders().every((row) => row.dataset.path.startsWith(%q) || !row.dataset.path.includes("slash")), `+tree+`];`, deeper, odd))
			t.click(t.at(treeRow(folder), 0.5), 0)
			t.expect("a click on the first folder", `return [marked() === folder && rows().length === 3, `+tree+`];`)

			// A folder is opened and, before the answer is back, a switch asks for the list again: the first
			// answer is dropped as out of date, and the tree still marks the folder that the second one brings.
			if said := t.read(fmt.Sprintf(`(() => {
				const row = folders().find((row) => row.dataset.path === %q), again = document.getElementById("only-changes");
				if (!row || !again) return "the page lacks the folder or the switch";
				row.click();
				again.dispatchEvent(new Event("input", { bubbles: true }));
				return "";
			})()`, other)); said != "" {
				t.fail("%s", said)
			}
			t.expect("a folder opened just before another request", fmt.Sprintf(`return [marked() === %q && rows().length === 1 && document.querySelectorAll("#tree summary.sel").length === 1, `+tree+`];`, other))
			t.click(t.at(treeRow(folder), 0.5), 0)
			t.expect("a click on the first folder again", `return [marked() === folder && rows().length === 3, `+tree+`];`)

			// The edge between the tree and the list.
			var was int
			if n, _ := fmt.Sscanf(t.read(`treeWidth()`), "%dpx", &was); n != 1 {
				t.fail("the width of the tree could not be read")
				return
			}
			wide := func(what string, want int) {
				t.expect(what, fmt.Sprintf(`const kept = (await (await fetch("/api/state")).json()).layout.tree.width;
					return [treeWidth() === "%dpx" && kept === %d && Math.abs(document.getElementById("tree").getBoundingClientRect().width - %d) <= 1,
						"the tree is " + treeWidth() + " wide, " + Math.round(document.getElementById("tree").getBoundingClientRect().width) + " on screen; kept: " + kept];`, want, want, want))
			}
			const splitter = `document.getElementById("splitter")`
			edge := t.at(splitter, 0.5)
			t.drag(edge, point{edge[0] + 40, edge[1]})
			wide("a drag of the tree's edge, 40 to the right", was+40)
			// Let go while a real button is down, the left button is a move that names it: the drag ends there.
			edge = t.at(splitter, 0.5)
			t.hold(edge, point{edge[0] - 20, edge[1]})
			t.read(`(` + splitter + `.dispatchEvent(new PointerEvent("pointermove", { bubbles: true, button: 0, buttons: 2 })), "told")`)
			t.mouse(dragged, point{edge[0] - 90, edge[1]}, 0, 1)
			time.Sleep(60 * time.Millisecond)
			wide("the edge let go, 20 to the left, while another button is down, and the pointer moved on", was+20)
			t.mouse(leftUp, point{edge[0] - 90, edge[1]}, 0, 1)
			time.Sleep(200 * time.Millisecond)
			edge = t.at(splitter, 0.5)
			t.drag(edge, point{edge[0] - 20, edge[1]})
			wide("a drag back", was)

			t.inBar("Reset All Rules")
			t.expect("Reset All Rules", `return [rows().length === 3 && !document.querySelector('[data-field="filters.hidden"]').checked, `+tree+`];`)
		}),
		h.step("the menu bar holds the window's menus; Reset All Rules, Select All, Select None and the modes of View work", func(t *trial) {
			bar := menuBar()
			for _, menu := range []string{
				"File > [Open Folder… | Import / Export Rules… | Create Rules with AI…]",
				"Edit > [Undo | Redo | - | Cut | Copy | Paste | ",
				"View > [" + strings.Join(byKey, " | ") + " | - | Actual Size | Zoom In | Zoom Out | - | Theme > [System Default | Light | Dark] | Language > [System Default | English | Español | Português (Brasil)] | Highlight Changes > [By Rule | By Comparing Names] | - | Refresh]",
				"Actions > [Rename | Undo Rename | - | Reset All Rules]",
			} {
				if !strings.Contains(bar, menu) {
					t.fail("the menu bar lacks %q: %s", menu, bar)
				}
			}
			for _, menu := range entries(bar) {
				title, inside, _ := strings.Cut(menu, " > [")
				if twice := repeated(entries(strings.TrimSuffix(inside, "]"))); len(twice) > 0 {
					t.fail("the %s menu shows more than once: %s", title, strings.Join(twice, ", "))
				}
			}
			// What changes the window itself is in the Window menu, full screen among it: the system
			// may add entries of its own there, and View holds none of it.
			window, next := submenu(bar, "Window"), 0
			for _, want := range []string{"Minimize", "Zoom", "Enter Full Screen", "Bring All to Front"} {
				i := slices.Index(window[next:], want)
				if i < 0 {
					t.fail("the Window menu lacks %q, or has it out of place: %s", want, strings.Join(window, " | "))
				}
				next += i + 1
			}
			t.note("the Window menu: %s", strings.Join(window, " | "))
			t.inBar("Reset All Rules")
			t.expect("Reset All Rules", `return [prefix().value === "" && !files().includes("new_"), "the prefix is " + JSON.stringify(prefix().value)];`)
			t.inBar("Select All")
			t.selected("Select All", first, second, third)
			t.inBar("Select None")
			t.selected("Select None")
			t.inBar(modes[1])
			t.expect("View, "+modes[1], `return [shows("`+gui.Modes[1].ID+`"), where()];`)
			t.click(t.row(1), 0)
			t.selected("a click in "+modes[1], second)
			t.colours(modes[1], false)
			t.parts(modes[1])
			t.picture(gui.Modes[1].ID + ".png")
			t.inBar(modes[0])
			t.expect("View, "+modes[0], `return [shows("`+gui.Modes[0].ID+`") && picked() === "`+strings.Split(second, ".")[0]+`", where() + "; " + picked() + " selected"];`)
		}),
		h.step("the menu bar shows the keys of its entries; a right click beside the items offers Select All, which selects every item; Shift+Command+A selects none", func(t *trial) {
			keys := menuKeys()
			for title, want := range map[string]string{
				"Select All": "cmd+a", "Select None": "shift+cmd+a", "Undo": "cmd+z", "Redo": "shift+cmd+z", "Rename": "cmd+return",
				"Actual Size": "cmd+0", "Zoom In": "cmd++", "Zoom Out": "cmd+-", "Refresh": "cmd+r",
				"Open Folder…": "cmd+o", "Import / Export Rules…": "cmd+e", "Create Rules with AI…": "cmd+k",
				"Recipe": "cmd+1", "Classic": "cmd+2", "Minimize": "cmd+m",
				"Enter Full Screen": "", // the system has its own ways to it
			} {
				if keys[title] != want {
					t.fail("%s shows the key %q, not %q; the keys: %v", title, keys[title], want, keys)
				}
			}
			t.note("the entries show %d keys", len(keys))

			// With the keyboard in a text field, Select All and Undo are the field's, not the list's.
			t.inBar("Select None")
			t.selected("Select None")
			t.click(t.field("add.prefix"), 0)
			nativeKey(t.s.window, "q", 12, 0)
			took := t.press(keyPress{"a", 0, 0}, command)
			t.expect("Command+A in a text field", `
				const field = prefix();
				return [field.value === "q" && field.selectionStart === 0 && field.selectionEnd === 1, "the field holds " + JSON.stringify(field.value) + ", selected from " + field.selectionStart + " to " + field.selectionEnd];`)
			t.selected("Command+A in a text field")
			t.press(keyPress{"z", 6, 0}, command)
			t.expect("Command+Z in a text field", `return [prefix().value === "", "the field holds " + JSON.stringify(prefix().value)];`)
			t.note("Command+A in a text field went to %s", took)

			t.choose("Select All")
			at := t.at(`document.querySelector("#list")`, 0.5) // below the three items
			t.rightClick(at, false)
			if got := t.menu("a right click beside the items", at); got != "Open | - | Show in Finder | Get Info | - | Copy | Copy Name | Copy Path | - | Select All" {
				t.fail("the menu beside the items holds: %s", got)
			}
			t.selected("Select All of the menu", first, second, third)
			t.choose("")
			who := t.press(keyPress{"A", 0, 0}, command|shift)
			t.selected("Shift+Command+A")
			t.note("Shift+Command+A went to %s", who)
		}),
		h.step("Zoom In of the View menu shows the page larger, as a browser does, and the size is kept; a right click then still opens its menu at the pointer; Command with −, = and 0 change the size too", func(t *trial) {
			stateDir := filepath.Join(filepath.Dir(folder), "state")
			wide := func() (width float64) {
				if _, err := fmt.Sscan(t.read(`String(innerWidth)`), &width); err != nil {
					t.fail("the page gave no width: %v", err)
				}
				return width
			}
			full := wide()
			// The web view, the session, the settings for the next run and the page agree on the size.
			size := func(what string, want float64) {
				var seen string
				for deadline := time.Now().Add(patience); ; time.Sleep(100 * time.Millisecond) {
					view, kept, next, page := s.window.GetZoom(), s.session.Zoom(), gui.New(stateDir).Zoom(), wide()
					if math.Abs(view-want) < 0.001 && kept == want && next == want && math.Abs(page-full/want) < 2 {
						return
					}
					seen = fmt.Sprintf("the web view is at %.3f, the session at %v, the next run at %v, and the page is %.0f wide of %.0f", view, kept, next, page, full)
					if time.Now().After(deadline) {
						t.fail("%s, for %v: %s", what, want, seen)
					}
				}
			}
			t.inBar("Zoom In")
			size("Zoom In", 1.1)
			t.inBar("Zoom In")
			size("Zoom In again", 1.25)
			// The window now shows less than the layout needs: the page keeps
			// its smallest size, with nothing cut, and scrolls.
			t.expect("the page at 125%", `
				const page = document.documentElement, body = document.body.getBoundingClientRect();
				const last = document.querySelector("footer").getBoundingClientRect(), first = document.querySelector('[data-field="remove.first"]');
				scrollTo(200, 200);
				const moved = [scrollX, scrollY];
				scrollTo(0, 0);
				return [rows().length === 3 && innerWidth < 1100 && body.width === 1100 && body.height === 672 && page.scrollWidth === 1100 && page.scrollHeight === 672
					&& last.bottom <= body.bottom && first.clientWidth >= 36 && moved[0] > 0 && moved[1] > 0,
					"the window shows " + innerWidth + " by " + innerHeight + ", the page is " + body.width + " by " + body.height + ", its footer ends at " + Math.round(last.bottom)
					+ ", First n is " + (first && first.clientWidth) + " wide, and the page scrolled by " + moved];`)
			t.picture("zoom-125.png")

			// The page counts in its own pixels, now 1.25 of the window's. A
			// point on a multiple of four is a whole number in both.
			in := t.row(0)
			in = point{math.Round(in[0]/4) * 4, math.Round(in[1]/4) * 4}
			at := point{in[0] * 1.25, in[1] * 1.25}
			t.choose("Select All")
			t.rightClick(at, false)
			if got := t.menu("a right click at 125%", at); !strings.HasSuffix(got, " | Copy Name | Copy Path | - | Select All") {
				t.fail("the menu of an item at 125%% holds: %s", got)
			}
			t.selected("Select All of the menu", first, second, third)
			t.choose("")

			minus := t.press(keyPress{"-", 27, 0}, command)
			size("Command+−", 1.1)
			equals := t.press(keyPress{"=", 24, 0}, command)
			size("Command+=", 1.25)
			zero := t.press(keyPress{"0", 29, 0}, command)
			size("Command+0", 1)
			t.inBar("Zoom Out")
			size("Zoom Out", 0.9)
			t.picture("zoom-90.png")
			t.inBar("Actual Size")
			size("Actual Size", 1)
			t.inBar("Select None")
			t.selected("Select None")
			t.click(t.row(1), 0)
			t.selected("a click at the actual size", second)
			t.note("the page was %.0f wide, and %.0f at 125%%; Command+−, = and 0 went to %s, %s and %s", full, full/1.25, minus, equals, zero)
		}),
		h.step("Dark and Light of View → Theme show the window so whatever the system's theme is, the choice is kept, and System Default follows the system again", func(t *trial) {
			stateDir := filepath.Join(filepath.Dir(folder), "state")
			// The page's background, and whether the web view is asked for dark.
			const page = `getComputedStyle(document.documentElement).getPropertyValue("--bg").trim() + " " + matchMedia("(prefers-color-scheme: dark)").matches`
			const light, dark = "#ffffff", "#202124" // --bg of theme.css
			system := t.read(page)
			if system != light+" false" && system != dark+" true" {
				t.fail("before a theme is chosen the page shows %q", system)
			}
			// The page, the app's own look (title bar, menus), the mark in the menu, the session and the next run agree.
			shows := func(entry, theme, want string, isDark bool) {
				t.inBar(entry)
				var seen string
				for deadline := time.Now().Add(patience); ; time.Sleep(100 * time.Millisecond) {
					// System Default is marked in Language too: the check follows the system there.
					marks := 0
					for _, mark := range entries(menuMarks()) {
						if mark == entry {
							marks++
						}
					}
					marked := marks == 1
					if entry == "System Default" {
						marked = marks == 2
					}
					got, looks, kept, next := t.read(page), appearanceIsDark(), s.session.Theme(), gui.New(stateDir).Theme()
					if got == want && looks == isDark && marked && kept == theme && next == theme {
						return
					}
					seen = fmt.Sprintf("the page shows %q, the app looks dark: %v, the entry is marked: %v, the session keeps %q and the next run %q", got, looks, marked, kept, next)
					if time.Now().After(deadline) {
						t.fail("%s: want %q: %s", entry, want, seen)
					}
				}
			}
			shows("Dark", gui.ThemeDark, dark+" true", true)
			t.picture("theme-dark.png")
			shows("Light", gui.ThemeLight, light+" false", false)
			t.picture("theme-light.png")
			shows("System Default", gui.ThemeSystem, system, strings.HasSuffix(system, "true"))
			t.note("the system's theme shows %s; Dark shows %s and Light %s", strings.Fields(system)[0], dark, light)
		}),
		h.step("By Rule of View → Highlight Changes marks what each rule did to a name, what is written another way and what is moved in colours of their own; By Comparing Names marks what the two names do not share; the choice is kept", func(t *trial) {
			stateDir := filepath.Join(filepath.Dir(folder), "state")
			set := func(field, value string) {
				t.read(`(() => { const c = document.querySelector('[data-field="` + field + `"]'); c.value = "` + value + `"; c.dispatchEvent(new Event("input", { bubbles: true })); return ""; })()`)
			}
			t.inBar("Reset All Rules")
			t.click(t.row(1), 0)
			t.selected("a click", second)
			// Three rules, one of each kind: IMG_0002.jpg becomes new_02img_00.jpg.
			set("case.mode", "lower")
			set("move.mode", "last")
			set("move.count", "2")
			set("move.to", "start")
			set("add.prefix", "new_")
			// The selected row as the page marks it: [gone] {new} ~changed~ <moved>, each with its
			// tooltip where it has one, then whether the marks have the colours of theme.css.
			const row = `(() => {
				const tr = document.querySelector("#files tr.sel");
				if (!tr) return "no row is selected";
				const around = { DEL: "[]", INS: "{}", MARK: "~~" };
				// A name is shown in two halves, so that a long one is cut in its middle: a mark
				// that crosses the halves is read as the one mark it is.
				const name = (td) => {
					const runs = [];
					for (const node of [...td.querySelectorAll(".head, .tail")].flatMap((span) => [...span.childNodes])) {
						const kind = node.nodeType !== 1 ? "" : node.classList.contains("moved") ? "<>" : around[node.tagName];
						const title = node.title ? "(" + node.title.split(":")[0] + ")" : "";
						const last = runs[runs.length - 1];
						if (last && last.kind === kind && last.title === title) last.text += node.textContent;
						else runs.push({ kind, title, text: node.textContent });
					}
					return runs.map((run) => (run.kind ? run.kind[0] + run.text + run.kind[1] + run.title : run.text)).join("");
				};
				const token = (name) => {
					const probe = document.body.appendChild(document.createElement("i"));
					probe.style.color = "var(--" + name + ")";
					const colour = getComputedStyle(probe).color;
					probe.remove();
					return colour;
				};
				const look = (node) => node && getComputedStyle(node);
				const cells = tr.cells, text = getComputedStyle(cells[0]).color;
				const is = cells[1].querySelector("mark:not(.moved)"), moved = cells[1].querySelector("mark.moved");
				const was = cells[0].querySelector("mark:not(.moved)"), wasMoved = cells[0].querySelector("mark.moved");
				const coloured = !is ? "no marks" : [
					look(is).backgroundColor === token("change-bg") && look(is).color === token("change"),
					look(moved)?.backgroundColor === token("move-bg") && look(moved)?.color === token("move"),
					look(was)?.backgroundColor === token("change-bg") && look(was)?.color === text,
					look(wasMoved)?.backgroundColor === token("move-bg") && look(wasMoved)?.color === text,
				].join(" ");
				return name(cells[0]) + " → " + name(cells[1]) + " | " + coloured;
			})()`
			shows := func(entry, way, want string) {
				t.inBar(entry)
				var seen string
				for deadline := time.Now().Add(patience); ; time.Sleep(100 * time.Millisecond) {
					marks := 0
					for _, mark := range entries(menuMarks()) {
						if mark == entry {
							marks++
						}
					}
					got, kept, next := t.read(row), s.session.Highlight(), gui.New(stateDir).Highlight()
					if got == want && marks == 1 && kept == way && next == way {
						return
					}
					seen = fmt.Sprintf("the row shows %q, %d entries are marked, the session keeps %q and the next run %q", got, marks, kept, next)
					if time.Now().After(deadline) {
						t.fail("%s: want %q: %s", entry, want, seen)
					}
				}
			}
			const byRule = "~IMG~(Changed by)_00<02>(Moved by).jpg → {new_}(Added by)<02>(Moved by)~img~(Changed by)_00.jpg | true true true true"
			shows("By Comparing Names", gui.HighlightCompare, "[IMG_0002].jpg → {new_02img_00}.jpg | no marks")
			t.picture("highlight-compare.png")
			shows("By Rule", gui.HighlightRules, byRule)
			t.picture("highlight-rules.png")
			t.note("by rule the row shows %s", strings.Split(byRule, " | ")[0])
			t.inBar("Reset All Rules")
			t.expect("Reset All Rules", `return [prefix().value === "" && !files().includes("new_"), "the prefix is " + JSON.stringify(prefix().value)];`)
		}),
		h.step("Português and Español of View → Language show the menu bar and the page in that language with no text left in English, a reason the engine gives included, the choice is kept, and English and System Default bring English back", func(t *trial) {
			stateDir := filepath.Join(filepath.Dir(folder), "state")
			// The words of an entry of the menu bar, by the id main.go writes it with.
			openFolder := func(lang string) string { return gui.Words(lang, "menu.file.open_folder", "Open Folder…") }
			// The menu bar, the page, the mark in the menu, the session and the next run agree.
			speaks := func(entry, kept, lang string) {
				// The page loads again, also where the words stay the same: wait for that one.
				loaded := t.read(`String(performance.timeOrigin)`)
				marked, marks := entry, 1
				if entry == "" {
					// System Default is an entry of Theme too, and that one is found first: do what the entry does.
					// Theme follows the system as well here, so its entry is marked too where the two read the same.
					s.language(kept)
					marked = gui.In(lang, gui.SystemLanguage)
					if gui.In(lang, gui.ThemeTitle(gui.Themes[0])) == marked {
						marks = 2
					}
				} else {
					t.inBar(entry)
				}
				file := gui.Words(lang, "menu.file", "File") + " > [" + openFolder(lang)
				var seen string
				for deadline := time.Now().Add(patience); ; time.Sleep(100 * time.Millisecond) {
					bar, found := menuBar(), 0
					for _, mark := range entries(menuMarks()) {
						if mark == marked {
							found++
						}
					}
					written := strings.Contains(bar, file) && (lang == gui.English) == strings.Contains(bar, "File > [Open Folder…")
					keeps, speaks, next := s.session.Language(), s.session.Lang(), gui.New(stateDir).Language()
					if written && found == marks && keeps == kept && speaks == lang && next == kept {
						break
					}
					seen = fmt.Sprintf("%d entries %q are marked, the session keeps %q and speaks %q, the next run keeps %q, and the menu bar is %s", found, marked, keeps, speaks, next, bar)
					if time.Now().After(deadline) {
						t.fail("%s: want %q in the menu bar: %s", marked, file, seen)
					}
				}
				// The page loaded again: it is in the language, a button that the page's file names reads as the
				// catalogue has it, and no text was looked up that the catalogue lacks.
				t.expect(marked, fmt.Sprintf(`
					const words = Object.values(window.brrLocale.messages || {}), lacking = [...shell.untranslated];
					const undo = document.getElementById("undo").textContent.trim();
					const again = String(performance.timeOrigin) !== %q && document.readyState === "complete";
					return [again && document.documentElement.lang === %q && shell.lang === %q && (shell.lang === "en" || words.includes(undo)) && !lacking.length,
						"the page loaded again: " + again + ", it is in " + document.documentElement.lang + ", Undo reads " + undo + ", and it lacks " + JSON.stringify(lacking)];`, loaded, lang, lang))
				if lacking := gui.Untranslated(lang); len(lacking) > 0 {
					t.fail("%s: the catalogue lacks %q", marked, lacking)
				}
				if lang == gui.English {
					return
				}
				// What the engine reports names a reason, here of a value written in quotes: that is in the language too.
				reason := gui.Words(lang, "reason.value.unquoted_bool", "must be true or false without quotes")
				t.inBar(gui.Words(lang, "menu.file.import_export", "Import / Export Rules…"))
				t.expect("the rules as text", `return [!!document.querySelector("dialog.transfer")?.open, "nothing opened"];`)
				t.read(`(document.querySelector("#transfer-text").value = "actions:\n  - type: replace\n    find: a\n    ignore_case: \"true\"\n", "")`)
				t.click(t.at(`document.querySelector("#transfer-import")`, 0.5), 0)
				t.expect("a reason the engine gives", fmt.Sprintf(`
					const says = document.querySelector("#transfer-problems").textContent;
					return [says.includes(%q) && !says.includes("without quotes"), "it says: " + JSON.stringify(says)];`, reason))
				t.click(t.at(`document.querySelector("#transfer-close")`, 0.5), 0)
				t.expect("a click on Close", `return [!document.querySelector("dialog.transfer").open, "it is still open"];`)
			}
			speaks("Português (Brasil)", "pt-BR", "pt-BR")
			t.picture("language-pt-BR.png")
			speaks("Español", "es", "es")
			t.picture("language-es.png")
			speaks("English", gui.English, gui.English)
			speaks("", gui.LanguageSystem, gui.English) // the check tells the session nothing of the system's language
			t.note("the menu bar and the page were in Português (%s…) and in Español (%s…)", openFolder("pt-BR"), openFolder("es"))
		}),
		h.step("Command+R, the shortcut of Refresh, shows a file that was just made", func(t *trial) {
			extra := path("zz_just_made.txt")
			if err := os.WriteFile(extra, nil, 0o644); err != nil {
				t.fail("cannot make a file: %v", err)
			}
			who := t.press(keyPress{"r", 15, 0}, command)
			t.expect("Command+R", `return [rows().length === 4 && files().includes("zz_just_made"), "the list shows " + rows().length + " items"];`)
			_ = os.Remove(extra)
			t.press(keyPress{"r", 15, 0}, command)
			t.expect("Command+R again", `return [rows().length === 3, "the list shows " + rows().length + " items"];`)
			t.note("Command+R went to %s", who)
		}),
		h.step("Import / Export Rules… of the File menu shows the rules as text, and a click on Close puts it away; rules that no command can say are written as no command, with the reason", func(t *trial) {
			t.inBar("Import / Export Rules…")
			t.expect("the entry", `
				const dialog = document.querySelector("dialog.transfer");
				return [!!dialog?.open && dialog.querySelector("#transfer-text").value.includes("brr"), dialog?.open ? "the text is " + JSON.stringify(dialog.querySelector("#transfer-text").value.slice(0, 60)) : "nothing opened"];`)
			t.note("the text starts: %s", t.read(`document.querySelector("#transfer-text").value.split("\n")[0].slice(0, 40)`))
			t.click(t.at(`document.querySelector("#transfer-close")`, 0.5), 0)
			t.expect("a click on Close", `return [!document.querySelector("dialog.transfer").open, "it is still open"];`)

			// Rules that no command can say, here an action of a later version: the dialog writes no command and says why.
			const said = `"the text is " + JSON.stringify(document.querySelector("#transfer-text").value.slice(0, 60)) + "; it says: " + document.querySelector("#transfer-problems").textContent`
			t.inBar("Import / Export Rules…")
			t.expect("the entry again", `return [!!document.querySelector("dialog.transfer")?.open, "nothing opened"];`)
			t.read(`(document.querySelector("#transfer-text").value = "actions:\n  - type: fly\n    speed: 3\n", "")`)
			t.click(t.at(`document.querySelector("#transfer-import")`, 0.5), 0)
			t.expect("a click on Import", `return [!document.querySelector("dialog.transfer").open, `+said+`];`)
			t.inBar("Import / Export Rules…")
			t.expect("rules that no command can say", `
				const says = document.querySelector("#transfer-problems").textContent;
				return [document.querySelector("dialog.transfer").open && document.querySelector("#transfer-text").value === "" && says.includes("fly") && says.includes("YAML"), `+said+`];`)
			t.click(t.at(`document.querySelector("#transfer-close")`, 0.5), 0)
			t.expect("a click on Close", `return [!document.querySelector("dialog.transfer").open, "it is still open"];`)
			t.inBar("Reset All Rules")
			t.expect("Reset All Rules", `return [!document.body.classList.contains("imported") && rows().length === 3, where()];`)
			t.note("all along the window stayed hidden and the application in the background")
		}),
		h.step("About brr of the application menu shows the logo, the title with the name set apart, the version and the time of the build in UTC; a click on Close puts it away", func(t *trial) {
			about := "About " + core.ProgramName
			if bar := menuBar(); !strings.Contains(bar, core.ProgramName+" > ["+about+" | ") {
				t.fail("the application menu does not start with %q: %s", about, bar)
			}
			t.inBar(about)
			// The logo's own width says only that it loaded: for a drawing, one web
			// view gives the width its file states, 1024, and another the width it
			// is shown at. Its address says that it is the artwork.
			t.expect("the entry", `
				const dialog = document.querySelector("dialog.about"), logo = dialog?.querySelector("img");
				const text = dialog?.open ? dialog.innerText.replace(/\s+/g, " ").trim() : "nothing opened";
				return [!!dialog?.open && logo.complete && logo.naturalWidth > 0 && logo.currentSrc.endsWith("/logo.svg") && logo.getBoundingClientRect().width >= 256
					&& dialog.querySelector("h2").textContent === "`+gui.Tagline+`" && dialog.querySelector("h2 b.brr")?.textContent === "`+core.ProgramName+`"
					&& /Version \S+ · built \d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ( |$)/.test(text) && document.title === "`+gui.Tagline+`",
					text + "; the logo " + (logo?.complete && logo.naturalWidth > 0 ? "loaded" : "did not load") + " from " + JSON.stringify(logo?.currentSrc ?? "")
						+ " and is shown " + (logo ? logo.getBoundingClientRect().width : 0) + " px wide; the page is titled " + JSON.stringify(document.title)];`)
			t.note("it says: %s", t.read(`document.querySelector("dialog.about").innerText.replace(/\s+/g, " ").trim()`))
			t.picture("about.png")
			t.click(t.at(`document.querySelector("#about-close")`, 0.5), 0)
			t.expect("a click on Close", `return [!document.querySelector("dialog.about").open, "it is still open"];`)
		}),
		h.updateStep(), // check_update.go
		h.cliStep(),    // check_cli.go
		h.step("a { typed in a field lists the tokens at the cursor: letters narrow the list, Return writes the token, a colon lists the date formats or the ways to keep part of a name, a { in a fallback lists the tokens too, and Escape puts the list away", func(t *trial) {
			const list = `document.querySelector("#token-list")`
			const shown = `(` + list + `.hidden ? [] : [...` + list + `.querySelectorAll(".choice")].map((row) => row.firstChild.textContent))`
			const seen = `(` + list + `.hidden ? "no list" : ` + shown + `.length + " entries, the keyboard on " + (` + list + `.querySelector(".choice.at")?.firstChild.textContent ?? "none")) + "; the field holds " + JSON.stringify(prefix().value) + "; the names: " + files().slice(0, 80)`
			typed := func(text string) {
				for _, ch := range text {
					t.press(keyPress{string(ch), 0, 0}, 0)
				}
			}
			t.click(t.row(1), 0)
			t.selected("a click", second)
			t.click(t.field("add.prefix"), 0)
			t.note("the empty field says %s", t.read(`JSON.stringify(prefix().placeholder)`))

			typed("{")
			t.expect("typing {", `const box = `+list+`.getBoundingClientRect(), field = prefix().getBoundingClientRect();
				return [`+shown+`.length >= 12 && `+shown+`[0] === "{name}" && `+shown+`.includes("{audio.title}") && `+list+`.querySelectorAll(".group").length >= 4
					&& `+shown+`.includes("{random.number}") && !`+shown+`.includes("{column}") // {column} has no value without a list file: see the step of Recipe below
					&& box.left >= 0 && box.top >= 0 && box.right <= innerWidth && box.bottom <= innerHeight && `+list+`.scrollWidth <= `+list+`.clientWidth + 1
					&& (box.top >= field.bottom || box.bottom <= field.top),
					`+seen+` + "; the list is at " + [box.left, box.top, box.right, box.bottom].map(Math.round) + " in " + innerWidth + " by " + innerHeight +
						", and holds " + `+list+`.scrollWidth + " in " + `+list+`.clientWidth];`)
			t.picture("tokens.png")
			// A list can be wider when it is drawn than when the page placed it: where the system draws scroll
			// bars beside the text, one that scrolls gains a bar, and a web view may count it late. It stays in the window.
			t.read(`(` + list + `.style.paddingRight = "60px", "")`)
			t.expect("the list made wider after it was placed", `const box = `+list+`.getBoundingClientRect();
				return [box.width > 300 && box.left >= 8 && box.right <= innerWidth - 7, "the list is at " + [box.left, box.right].map(Math.round) + " in a window " + innerWidth + " wide"];`)
			t.read(`(` + list + `.style.paddingRight = "", "")`)
			typed("cou")
			t.expect("typing cou", `return [`+shown+`.join(" ") === "{counter} {count}" && `+list+`.querySelector(".choice.at")?.firstChild.textContent === "{counter}"
				&& `+list+`.querySelector(".foot").textContent.includes("number of digits"), `+seen+` + "; under the list: " + `+list+`.querySelector(".foot").textContent];`)
			who := t.press(keyReturn, 0)
			t.expect("Return", fmt.Sprintf(`return [`+list+`.hidden && prefix().value === "{counter}" && files().includes(%q), `+seen+`];`, second+"1"+second)) // the name, then its new name: "1"+name alone is also in a date ending in 1 and the next name

			typed("{da")
			t.expect("typing {da", `return [`+shown+`[0] === "{date}", `+seen+`];`)
			typed(":")
			t.expect("typing :", `return [prefix().value === "{counter}{date:}" && prefix().selectionStart === 15 && `+shown+`.length >= 20 && `+shown+`[0] === "YYYY-MM-DD", `+seen+`];`)
			t.picture("tokens-dates.png")
			t.press(keyDown, 0)
			t.press(keyReturn, 0)
			t.expect("Down and Return on a date format", fmt.Sprintf(`return [`+list+`.hidden && prefix().value === "{counter}{date:MM-DD-YYYY}" && /1\d\d-\d\d-\d{4}%s/.test(files()), `+seen+`];`, second))

			// The ways to keep part of a text show how it is written, and take no key until an arrow key.
			typed("{name:")
			t.expect("typing {name:", `return [`+shown+`.join(" ") === "5 -3 2: :-3 2:5" && !`+list+`.querySelector(".choice.at"), `+seen+`];`)
			typed("-4}") // the list wrote the } already: the one typed goes over it
			t.expect("typing -4}", fmt.Sprintf(`return [`+list+`.hidden && prefix().value.endsWith("{name:-4}") && prefix().selectionStart === prefix().value.length && /\d{4}%s%s/.test(files()), `+seen+`];`,
				strings.TrimSuffix(second, filepath.Ext(second))[len(second)-len(filepath.Ext(second))-4:], second))

			typed("{")
			t.expect("typing { again", `return [`+shown+`.length >= 12, `+seen+`];`)
			t.press(keyEscape, 0)
			t.expect("Escape", `return [`+list+`.hidden && document.activeElement === prefix() && prefix().value.endsWith("}{"), `+seen+`];`)
			t.selected("Escape", second) // it went to the list, not to the items
			typed("n")
			t.expect("typing on after Escape", `return [`+list+`.hidden && prefix().value.endsWith("{n"), `+seen+`];`)
			// The text after | stands in for an empty value, and may hold tokens: a { there lists them too.
			typed("ame|{e")
			t.expect("typing { in a fallback", `return [`+shown+`[0] === "{ext}" && prefix().value.endsWith("{name|{e"), `+seen+`];`)
			t.press(keyReturn, 0)
			t.expect("Return in a fallback", `return [`+list+`.hidden && prefix().value.endsWith("{name|{ext}"), `+seen+`];`)

			t.inBar("Reset All Rules")
			t.expect("Reset All Rules", `return [prefix().value === "" && `+list+`.hidden && !files().includes("`+second+`1`+second+`"), `+seen+`];`)
			t.note("Return went to %s", who)
		}),
		h.step("Recipe of the View menu: the pointer on a suggestion shows in the list what it would do, a click on a suggestion or an action adds a step, typing in it renames the selected items, a drag moves a step up, also when another button of the mouse is down, a click on what a step says keeps the names as they are after that step, and the other modes get the steps", func(t *trial) {
			recipe := gui.Modes[1]
			steps := `[...document.querySelectorAll("#steps .step")].map((li) => li.querySelector(".sentence b").textContent + (li.classList.contains("active") ? "*" : "")).join(" ")`
			said := `document.querySelector("#steps .step .result").textContent`
			chip := func(group string) point { return t.at(`document.querySelector('.chip[data-group="`+group+`"]')`, 0.5) }
			lower := []string{"new_" + strings.ToLower(first), "new_" + strings.ToLower(second), third}

			t.inBar(recipe.Title)
			t.expect("View, "+recipe.Title, `return [location.pathname === "/modes/`+recipe.ID+`/" && document.querySelectorAll("#chips .chip").length === 12 && rows().length === 3,
				location.pathname + ", " + document.querySelectorAll("#chips .chip").length + " actions, " + rows().length + " files"];`)
			t.click(t.row(0), 0)
			t.click(t.row(1), shift)
			t.selected("Shift and a click", first, second)

			// What the two selected names share is suggested; a click takes it.
			ideas := `[...document.querySelectorAll("#ideas .chip")].map((c) => c.textContent).join(" | ")`
			shared := `[...document.querySelectorAll("#ideas .chip")].find((c) => c.textContent.includes("from the start"))`
			// The pointer rests on the suggestion: the list shows what a click would do, and nothing changes.
			tried := `"the first row: " + rows()[0].cells[1].textContent + (rows()[0].classList.contains("tried") ? ", tried" : "") + "; the footer: " + document.getElementById("chain").textContent`
			t.rests(shared, "pointerenter")
			t.expect("the pointer on a suggestion", fmt.Sprintf(`return [rows()[0].classList.contains("tried") && rows()[0].cells[1].textContent === %q &&
				document.getElementById("chain").textContent.includes("2 names would change") && `+steps+` === "", `+tried+`];`, strings.TrimPrefix(first, "IMG_")))
			t.picture(recipe.ID + "-suggested.png")
			t.rests(shared, "pointerleave")
			t.expect("the pointer off the suggestion", fmt.Sprintf(`return [!document.querySelector("#files tr.tried") && rows()[0].cells[1].textContent === %q, `+tried+`];`, first))
			t.click(t.at(shared, 0.5), 0)
			t.expect("a click on a suggestion", fmt.Sprintf(`return [`+steps+` === "Remove" && rows()[0].cells[1].textContent === %q && `+said+` === "2 changed" && !`+shared+`,
				"the steps: " + `+steps+` + "; the step says " + `+said+` + "; still suggested: " + `+ideas+` + "; the list: " + files().slice(0, 80)];`, strings.TrimPrefix(first, "IMG_")))
			t.click(t.at(`document.querySelector("#steps .step .x")`, 0.5), 0)
			t.expect("a click on the step's ✕", `return [`+steps+` === "" && !!`+shared+`, "the steps: " + `+steps+` + "; suggested: " + `+ideas+`];`)

			t.click(chip("Add"), 0)
			t.expect("a click on Add", `const step = document.querySelector("#steps .step");
				return [!!step && step.classList.contains("active") && document.activeElement.dataset.name === "text" && `+said+` === "not used yet",
					step ? "the cursor is in " + (document.activeElement.dataset.name || document.activeElement.tagName) + "; the step says " + `+said+` : "no step"];`)
			for _, ch := range "new_" {
				t.press(keyPress{string(ch), 0, 0}, 0)
			}
			t.expect("typing new_", fmt.Sprintf(`return [files().includes(%q) && files().includes(%q) && !files().includes(%q) && `+said+` === "2 changed",
				"the step says " + `+said+` + "; the list: " + files().slice(0, 80)];`, renamed[0], renamed[1], "new_"+third))
			// A suggestion never undoes a step: what the step added is not offered for removal.
			t.expect("the suggestions with new_ at the start", `return [!`+shared+`, "suggested: " + `+ideas+`];`)

			t.click(chip("Case"), 0)
			t.expect("a click on Case", fmt.Sprintf(`return [`+steps+` === "Add Change*" && files().includes(%q), "the steps: " + `+steps+` + "; the list: " + files().slice(0, 80)];`, lower[0]))
			// The second step, by its number, to the upper half of the first.
			// What the page is told of a drag, with the button that changed and the buttons held, for the day one fails.
			t.read(`(window.dragSeen = [], ["pointerdown", "pointermove", "pointerup", "pointercancel"].forEach((type) =>
				document.addEventListener(type, (e) => window.dragSeen.push(type.slice(7) + " " + e.button + "/" + e.buttons), true)), "listening")`)
			moved := func(what, order, rules string) {
				t.expect(what, `const sh = (await (await fetch("/api/export")).json()).sh;
					return [`+steps+` === "`+order+`" && /`+rules+`$/.test(sh) && !document.querySelector("#steps .dragging"), "the steps: " + `+steps+` + "; the rules: " + sh +
						"; the page saw: " + window.dragSeen.join(", ") + (document.querySelector("#steps .dragging") ? "; the step is still held" : "")];`)
			}
			second := `document.querySelectorAll("#steps .grip")[1]`
			above := func() point {
				first := t.at(`document.querySelectorAll("#steps .grip")[0]`, 0.5)
				return point{first[0], first[1] - 10}
			}
			to := above()
			t.drag(t.at(second, 0.5), to)
			moved("a drag of the second step", "Change* Add", "--case lower --add-prefix new_")
			// The web view reads the buttons from the real mouse. With one of them down, as a person at this
			// machine may have it, the left button let go is no pointerup: it is a move that names the button.
			to = above()
			t.hold(t.at(second, 0.5), to)
			t.read(`(document.dispatchEvent(new PointerEvent("pointermove", { bubbles: true, button: 0, buttons: 2 })), "told")`)
			moved("a step let go while another button is down", "Add Change*", "--add-prefix new_ --case lower")
			t.mouse(leftUp, to, 0, 1)
			time.Sleep(200 * time.Millisecond)
			to = above()
			t.drag(t.at(second, 0.5), to)
			moved("a drag back", "Change* Add", "--case lower --add-prefix new_")
			if waits := nativeWaits(); waits > 0 {
				t.note("so far %d releases waited for a button of the real mouse", waits)
			}
			t.colours(recipe.Title, true)
			t.parts(recipe.Title)
			t.picture(recipe.ID + ".png")

			// The names as they are after one step. The pointer on what the step says shows them;
			// a click keeps them, and Rename waits: it gives the final names.
			result := `document.querySelector("#steps .step .result")`
			asOf := `"the first row: " + rows()[0].cells[1].textContent + (rows()[0].classList.contains("tried") ? ", tried" : "") + "; the footer: " + document.getElementById("chain").textContent +
				"; Rename " + (document.getElementById("rename").disabled ? "waits" : "is ready")`
			halfway := strings.ToLower(first)
			t.rests(result, "pointerenter")
			t.expect("the pointer on what the first step says", fmt.Sprintf(`return [rows()[0].classList.contains("tried") && rows()[0].cells[1].textContent === %q &&
				document.getElementById("chain").textContent.includes("The names after step 1 of 2") && !document.getElementById("rename").disabled, `+asOf+`];`, halfway))
			t.rests(result, "pointerleave")
			t.expect("the pointer off it", fmt.Sprintf(`return [!document.querySelector("#files tr.tried") && rows()[0].cells[1].textContent === %q, `+asOf+`];`, lower[0]))
			t.click(t.at(result, 0.5), 0)
			t.expect("a click on what the first step says", fmt.Sprintf(`const all = [...document.querySelectorAll("#steps .step")];
				return [rows()[0].classList.contains("tried") && rows()[0].cells[1].textContent === %q && all[0].classList.contains("upto") && all[1].classList.contains("later") &&
					document.getElementById("rename").disabled && !!document.querySelector("#chain .link"), `+asOf+`];`, halfway))
			t.picture(recipe.ID + "-step.png")
			t.press(keyReturn, command)
			time.Sleep(400 * time.Millisecond)
			t.disk("Command+Return while the list shows the names of one step", names)
			t.click(t.at(`document.querySelector("#chain .link")`, 0.5), 0)
			t.expect("a click on Show the final names", fmt.Sprintf(`return [!document.querySelector("#files tr.tried") && rows()[0].cells[1].textContent === %q &&
				!document.getElementById("rename").disabled && !document.querySelector("#steps .upto"), `+asOf+`];`, lower[0]))

			who := t.press(keyReturn, command)
			t.disk("Command+Return", lower)
			t.inBar("Undo Rename")
			t.disk("Undo Rename", names)

			t.inBar(modes[0])
			t.expect("View, "+modes[0], fmt.Sprintf(`return [shows(%q) && files().includes(%q), where() + "; the list: " + files().slice(0, 80)];`, gui.Modes[0].ID, lower[0]))
			t.inBar("Reset All Rules")
			t.expect("Reset All Rules", `return [!files().includes("new_"), "the list: " + files().slice(0, 80)];`)
			t.inBar("Select None")
			t.selected("Select None")
			t.note("Command+Return went to %s", who)
		}),
		h.step("Recipe keeps steps under a name: Save these steps…, a name and Return make a config file of them, the pointer on the name shows what they would do, a click brings them back, and its ✕ deletes it", func(t *trial) {
			recipe := gui.Modes[1]
			steps := `[...document.querySelectorAll("#steps .step")].map((li) => li.querySelector(".sentence b").textContent).join(" ")`
			kept := `[...document.querySelectorAll("#saved .kept")].map((p) => p.dataset.name + (p.classList.contains("current") ? "*" : "")).join(" ")`
			file := filepath.Join(filepath.Dir(t.folder), "state", "recipes", "tidy.yaml")
			lower := strings.ToLower(first)

			t.inBar(recipe.Title)
			t.expect("View, "+recipe.Title, `return [location.pathname === "/modes/`+recipe.ID+`/" && `+steps+` === "" && document.getElementById("saved").hidden,
				location.pathname + "; the steps: " + `+steps+` + "; the recipes: " + `+kept+`];`)
			t.click(t.row(0), 0)
			t.click(t.row(1), shift)
			t.selected("Shift and a click", first, second)
			t.click(t.at(`document.querySelector('.chip[data-group="Case"]')`, 0.5), 0)
			t.expect("a click on Case", fmt.Sprintf(`return [`+steps+` === "Change" && files().includes(%q) && !document.querySelector("#saved .save").hidden,
				"the steps: " + `+steps+` + "; the list: " + files().slice(0, 80)];`, lower))

			t.click(t.at(`document.querySelector("#saved .save")`, 0.5), 0)
			t.expect("a click on Save these steps…", `return [document.activeElement.placeholder === "Name of the recipe",
				"the cursor is in " + (document.activeElement.placeholder || document.activeElement.tagName)];`)
			for _, ch := range "tidy" {
				t.press(keyPress{string(ch), 0, 0}, 0)
			}
			t.press(keyReturn, 0)
			t.expect("a name and Return", `return [`+kept+` === "tidy*" && document.querySelector("#saved .naming").hidden,
				"the recipes: " + `+kept+` + "; " + document.querySelector("#saved .said").textContent];`)
			if data, err := os.ReadFile(file); err != nil || !strings.Contains(string(data), "type: case") {
				t.fail("the recipe's file: %v %s", err, data)
			}

			t.click(t.at(`document.getElementById("reset-all")`, 0.5), 0)
			t.expect("a click on Clear Steps", fmt.Sprintf(`return [`+steps+` === "" && `+kept+` === "tidy" && !files().includes(%q),
				"the steps: " + `+steps+` + "; the recipes: " + `+kept+` + "; the list: " + files().slice(0, 80)];`, lower))
			t.rests(`document.querySelector("#saved .kept .chip")`, "pointerenter")
			t.expect("the pointer on the recipe", fmt.Sprintf(`return [rows()[0].classList.contains("tried") && rows()[0].cells[1].textContent === %q && `+steps+` === "",
				"the first row: " + rows()[0].cells[1].textContent + "; the footer: " + document.getElementById("chain").textContent];`, lower))
			t.click(t.at(`document.querySelector("#saved .kept .chip")`, 0.5), 0)
			t.expect("a click on the recipe", fmt.Sprintf(`return [`+steps+` === "Change" && `+kept+` === "tidy*" && files().includes(%q),
				"the steps: " + `+steps+` + "; the recipes: " + `+kept+` + "; the list: " + files().slice(0, 80)];`, lower))
			// Steps that changed are saved again under the name they came from: a click on Replace.
			t.click(t.at(`document.querySelector('.chip[data-group="Extension"]')`, 0.5), 0)
			t.expect("a click on Extension", `return [document.querySelectorAll("#steps .step").length === 2 && `+kept+` === "tidy" && !document.querySelector("#saved .save").hidden,
				"the steps: " + `+steps+` + "; the recipes: " + `+kept+`];`)
			t.click(t.at(`document.querySelector("#saved .save")`, 0.5), 0)
			t.expect("a click on Save these steps…, with a recipe of that name", `const form = document.querySelector("#saved .naming");
				return [!form.hidden && form.querySelector("input").value === "tidy" && form.querySelector("button").textContent === "Replace",
					"the name: " + form.querySelector("input").value + "; the button: " + form.querySelector("button").textContent];`)
			t.click(t.at(`document.querySelector("#saved .naming button")`, 0.5), 0)
			t.expect("a click on Replace", `return [`+kept+` === "tidy*" && document.querySelector("#saved .naming").hidden,
				"the recipes: " + `+kept+` + "; " + document.querySelector("#saved .said").textContent];`)
			if data, err := os.ReadFile(file); err != nil || !strings.Contains(string(data), "type: extension") {
				t.fail("the recipe's file after Replace: %v %s", err, data)
			}
			t.picture(recipe.ID + "-saved.png")

			t.click(t.at(`document.querySelector("#saved .forget")`, 0.5), 0)
			t.expect("a click on the recipe's ✕", `const back = document.querySelector("#saved .back");
				return [`+kept+` === "" && !back.hidden && back.textContent.includes("tidy"), "the recipes: " + `+kept+` + "; the way back: " + back.textContent];`)
			if _, err := os.Stat(file); err == nil {
				t.fail("the recipe's file is still there")
			}

			t.inBar(modes[0])
			t.inBar("Reset All Rules")
			t.expect("Reset All Rules", fmt.Sprintf(`return [shows(%q) && !files().includes(%q), where() + "; the list: " + files().slice(0, 80)];`, gui.Modes[0].ID, lower))
			t.inBar("Select None")
			t.selected("Select None")
		}),
		h.step("in Recipe the file of a list step has a Browse… button that asks the system for the file, and {column}, a column of the file's line, is listed in a step after it and nowhere else", func(t *trial) {
			recipe := gui.Modes[1]
			steps := `[...document.querySelectorAll("#steps .step")].map((li) => li.querySelector(".sentence b").textContent).join(" ")`
			file := `document.querySelector('#steps .step [data-name="file"]')`
			list := `document.querySelector("#token-list")`
			shown := `(` + list + `.hidden ? [] : [...` + list + `.querySelectorAll(".choice")].map((row) => row.firstChild.textContent))`
			seen := `"the steps: " + ` + steps + ` + "; the list of tokens: " + ` + shown + `.join(" ") + "; the list: " + files().slice(0, 80)`
			typed := func(text string) {
				for _, ch := range text {
					t.press(keyPress{string(ch), 0, 0}, 0)
				}
			}
			names := filepath.Join(filepath.Dir(t.folder), "names.csv")
			if err := os.WriteFile(names, []byte("alpha,red\nbeta,blue\n"), 0o644); err != nil {
				t.fail("the list file: %v", err)
				return
			}
			defer os.Remove(names)
			// The system's dialog would take the keyboard: the check answers in its place, and notes where it would open.
			var asked []string
			dialog := s.session.PickFile
			s.session.PickFile = func(dir string) (string, bool) { asked = append(asked, dir); return names, true }
			defer func() { s.session.PickFile = dialog }()

			t.inBar(recipe.Title)
			t.expect("View, "+recipe.Title, `return [location.pathname === "/modes/`+recipe.ID+`/" && `+steps+` === "", location.pathname + "; " + `+seen+`];`)
			t.click(t.row(0), 0)
			t.click(t.row(1), shift)
			t.selected("Shift and a click", first, second)

			t.click(t.at(`document.getElementById("find")`, 0.5), 0)
			typed("take")
			t.press(keyReturn, 0)
			t.expect("take and Return in Find an action", `const browse = `+file+`?.nextElementSibling;
				return [`+steps+` === "Take" && document.activeElement === `+file+` && browse?.textContent === "Browse…", `+seen+` + "; beside the file: " + (browse?.textContent ?? "nothing")];`)
			t.click(t.at(file+`.nextElementSibling`, 0.5), 0)
			t.expect("a click on Browse…", fmt.Sprintf(`return [`+file+`.value === %q && files().includes("alpha.jpg") && files().includes("beta.jpg"), "the file: " + `+file+`.value + "; " + `+seen+`];`, names))
			if len(asked) != 1 || filepath.Base(asked[0]) != filepath.Base(t.folder) {
				t.fail("the dialog was asked for in %q, want once in the folder on show, %q", asked, t.folder)
			}

			t.click(t.at(`document.querySelector('.chip[data-group="Add"]')`, 0.5), 0)
			t.expect("a click on Add", `return [`+steps+` === "Take Add" && document.activeElement.dataset.name === "text", `+seen+`];`)
			typed("{")
			t.expect("typing { in the step after the list", `return [`+shown+`.includes("{column}") && [...`+list+`.querySelectorAll(".group")].some((g) => g.textContent === "List file"), `+seen+`];`)
			typed("col")
			t.expect("typing col", `return [`+shown+`.join(" ") === "{column}", `+seen+`];`)
			typed(":2")
			t.expect("typing :2", `return [document.activeElement.value === "{column:2}" && files().includes("redalpha.jpg") && files().includes("bluebeta.jpg"),
				"the field holds " + document.activeElement.value + "; " + `+seen+`];`)
			t.picture(recipe.ID + "-list.png")

			// With the list step switched off nothing gives {column} a value: it is not offered.
			t.click(t.at(`document.querySelector("#steps .step .on")`, 0.5), 0)
			t.click(t.at(`document.querySelectorAll('#steps .step [data-name="text"]')[0]`, 0.9), 0)
			typed("{")
			t.expect("typing { with the list step off", `return [`+shown+`.length >= 12 && !`+shown+`.includes("{column}"), `+seen+`];`)
			// The list of every token reaches down over the buttons under the steps: Escape puts it away.
			t.press(keyEscape, 0)
			t.expect("Escape with the list of tokens open", `return [`+list+`.hidden, `+seen+`];`)

			t.click(t.at(`document.getElementById("reset-all")`, 0.5), 0)
			t.expect("a click on Clear Steps", `return [`+steps+` === "" && !files().includes("alpha"), `+seen+`];`)
			t.inBar(modes[0])
			t.expect("View, "+modes[0], fmt.Sprintf(`return [shows(%q), where()];`, gui.Modes[0].ID))
			t.inBar("Select None")
			t.selected("Select None")
		}),
		h.step("in Recipe the format of a date step has the list of date formats that Format has in Classic: a click on its button shows the list under the field, also when the click opens the step, a click on a format writes it, the arrow keys and Return pick another, and Escape puts the list away and leaves the step open; a field shows at its end what it reads, .* or *?, and while it is empty an example of what it takes", func(t *trial) {
			recipe := gui.Modes[1]
			steps := `[...document.querySelectorAll("#steps .step")].map((li) => li.querySelector(".sentence b").textContent + (li.classList.contains("active") ? "*" : "")).join(" ")`
			field := func(name string) string {
				return `document.querySelector('#steps .step.active [data-name="` + name + `"]')`
			}
			format, list := field("format"), `document.querySelector(".choices:not(.token-list)")`
			// The list starts right under its field, at the field's left edge.
			under := func(input string) string {
				return `(() => { const f = ` + input + `.parentElement.getBoundingClientRect(), l = ` + list + `.getBoundingClientRect();
					return !` + list + `.hidden && Math.abs(l.top - f.bottom - 2) < 1.5 && Math.abs(l.left - f.left) < 1.5; })()`
			}
			name := `rows()[0].cells[1].textContent`
			seen := `"the steps: " + ` + steps + ` + "; the list of formats is " + (` + list + `.hidden ? "hidden" : "at " + Math.round(` + list + `.getBoundingClientRect().top) + ", on " + ` + list + `.querySelector(".at")?.dataset.value) +
				"; the cursor is in " + (document.activeElement.dataset.name || document.activeElement.tagName) + "; the first name: " + ` + name
			chip := func(group string) point { return t.at(`document.querySelector('.chip[data-group="`+group+`"]')`, 0.5) }
			button := func(input string) point { return t.at(input+`.parentElement.querySelector("button")`, 0.5) }
			choice := func(value string) point {
				return t.at(`[...`+list+`.querySelectorAll(".choice")].find((row) => row.dataset.value === "`+value+`")`, 0.3)
			}
			// What a field shows: the mark at its end, what it holds while empty, and its tooltip.
			shows := func(input string) string {
				return `(() => { const f = ` + input + `; const drawn = f && getComputedStyle(f.parentElement, "::after").content;
					return !f ? "no field" : (!f.parentElement.classList.contains("reads") ? "no mark" : drawn.startsWith('"') ? drawn : "none") + " | " + f.placeholder + " | " + f.title; })()`
			}

			t.inBar(recipe.Title)
			t.expect("View, "+recipe.Title, `return [location.pathname === "/modes/`+recipe.ID+`/" && `+steps+` === "" && !!`+list+` && `+list+`.hidden, location.pathname + "; " + `+steps+`];`)
			t.click(t.row(0), 0)
			t.selected("a click", first)

			// A step above the date step: while it is open, a click in the date step shuts it and the date step moves up.
			t.click(chip("Add"), 0)
			t.press(keyPress{"x", 0, 0}, 0)
			t.click(chip("Date"), 0)
			t.expect("a click on Add, an x, and a click on Date", `const f = `+format+`;
				return [`+steps+` === "Add Add*" && document.activeElement === f && f.value === "YYYY-MM-DD" && f.parentElement.classList.contains("combo") && `+list+`.hidden && /\d{4}-\d\d-\d\d/.test(`+name+`), `+seen+`];`)
			t.click(t.at(`document.querySelector('#steps .step [data-name="text"]')`, 0.5), 0)
			t.expect("a click in the step above", `return [`+steps+` === "Add* Add", `+seen+`];`)
			t.click(t.at(`document.querySelectorAll('#steps .step [data-name="format"]')[0].parentElement.querySelector("button")`, 0.5), 0)
			t.expect("a click on the button of Format, in the step that is shut", `return [`+steps+` === "Add Add*" && `+under(format)+` && document.activeElement === `+format+` &&
				`+list+`.querySelector(".at")?.dataset.value === "YYYY-MM-DD" && `+list+`.querySelectorAll(".choice").length >= 20, `+seen+`];`)
			t.picture(recipe.ID + "-formats.png")
			t.click(choice("YYYYMMDD"), 0)
			t.expect("a click on YYYYMMDD", `return [`+list+`.hidden && `+format+`.value === "YYYYMMDD" && document.activeElement === `+format+` && /\d{8}/.test(`+name+`) && !/\d{4}-\d\d/.test(`+name+`), `+seen+`];`)

			// The keyboard: ↓ shows the list on the format the field holds, ↓ again goes to the next one, Return takes it.
			t.press(keyDown, 0)
			t.expect("the down arrow in the field", `return [`+under(format)+` && `+list+`.querySelector(".at")?.dataset.value === "YYYYMMDD", `+seen+`];`)
			t.press(keyDown, 0)
			t.press(keyReturn, 0)
			t.expect("the down arrow again and Return", `return [`+list+`.hidden && `+format+`.value === "M-D-YY" && /\d+-\d+-\d\d_/.test(`+name+`), `+seen+`];`)
			t.press(keyDown, 0)
			t.expect("the down arrow once more", `return [`+under(format)+`, `+seen+`];`)
			t.press(keyEscape, 0)
			t.expect("Escape", `return [`+list+`.hidden && `+steps+` === "Add Add*" && `+format+`.value === "M-D-YY", `+seen+`];`)

			// The amount a date is moved by says what it is, and shows an example.
			t.expect("the field that moves the date", `const f = `+field("offset")+`, said = `+shows(field("offset"))+`;
				return [f?.closest("label").querySelector(".caption").textContent === "Move the date by" && f.placeholder === "+1d" && /\+1d is a day later.*units are y, mo, w, d, h, m and s/.test(f.title), said];`)

			// Rewrite a date: the format it writes has the list too; the formats it reads are several, and have none.
			t.click(t.at(`[...document.querySelectorAll("#steps .step.active .kinds button")].find((b) => b.textContent === "Rewrite a date")`, 0.5), 0)
			to := field("to")
			t.expect("a click on Rewrite a date", `const to = `+to+`, from = `+field("from")+`;
				return [!!to && to.parentElement.classList.contains("combo") && !!from && !from.parentElement.classList.contains("combo") && `+field("shift")+`.placeholder === "+1d", `+seen+`];`)
			t.click(button(to), 0)
			t.expect("a click on the button of the format to write", `return [`+under(to)+`, `+seen+`];`)
			t.click(choice("D MMM YYYY"), 0)
			t.expect("a click on D MMM YYYY", `return [`+list+`.hidden && `+to+`.value === "D MMM YYYY", `+seen+` + "; the field holds " + `+to+`.value];`)

			// What a field reads. A regular expression: .* at its end, and words in it while it is empty.
			t.expect("the field Only for names that match", `const said = `+shows(field("only_if"))+`;
				return [said.startsWith('".*" | regular expression | The step runs only for the names that this regular expression matches') && said.includes("\n.* marks a regular expression"), said];`)
			// A text to find: plain text, until the step's option makes * and ? wildcards.
			t.click(chip("Replace"), 0)
			find := field("find")
			t.expect("a click on Replace", `const said = `+shows(find)+`;
				return [`+steps+` === "Add Write Replace*" && said.startsWith("none | ") && said.includes(" | Text to find\nRead as typed. For * and ?, switch on “Wildcards * and ?”"), `+steps+` + "; " + said];`)
			t.click(t.at(`document.querySelector('#steps .step.active [data-name="wildcards"] input')`, 0.5), 0)
			t.expect("a click on Wildcards * and ?", `const said = `+shows(find)+`;
				return [said.startsWith('"*?" | ') && said.includes(" | Text to find\n*? marks wildcards") && !said.includes("Read as typed"), said];`)
			// A list of words: an example in the empty field shows how it is written.
			t.click(chip("Case"), 0)
			t.expect("a click on Case", `const small = `+shows(field("small_words"))+`, kept = `+shows(field("exceptions"))+`;
				return [small.startsWith("no mark | a, an, of, the | ") && small.includes("separated by commas") && kept.startsWith("no mark | CD, iPad | ") && kept.includes("separated by commas"), small + "; " + kept];`)
			t.parts(recipe.Title)
			t.picture(recipe.ID + "-hints.png")

			t.click(t.at(`document.getElementById("reset-all")`, 0.5), 0)
			t.expect("a click on Clear Steps", `return [`+steps+` === "", `+seen+`];`)
			t.inBar(modes[0])
			t.expect("View, "+modes[0], fmt.Sprintf(`return [shows(%q), where()];`, gui.Modes[0].ID))
			// Classic: Match reads a regular expression, and wildcards while Simple is on; the filters read wildcards.
			t.expect("the marks of the fields in "+modes[0], `
				const mark = (name) => getComputedStyle(document.querySelector('[data-field="' + name + '"]').parentElement, "::after").content;
				const simple = document.querySelector('[data-field="regex.simple"]'), was = simple.checked;
				simple.checked = false; const match = mark("regex.match");
				simple.checked = true; const wild = mark("regex.match");
				simple.checked = was;
				const said = "Match " + match + ", with Simple " + wild + ", Mask " + mark("filters.mask") + ", Except " + mark("filters.exclude") + "; Offset holds " + document.querySelector('[data-field="date.offset"]').placeholder;
				return [said === 'Match ".*", with Simple "*?", Mask "*?", Except "*?"; Offset holds +1d', said];`)
			t.parts(modes[0])
			t.picture(gui.Modes[0].ID + "-hints.png")
			t.inBar("Select None")
			t.selected("Select None")
		}),
		h.step("a click on a heading orders the list by it, and the heading shows the arrow that opens and folds, turned up and then down; a third click takes the order back", func(t *trial) {
			head := `document.querySelector('.files th[data-sort="name"]')`
			// What the heading shows after its word: nothing, or the arrow and where it points.
			mark := `(() => { const th = ` + head + `, drawn = getComputedStyle(th, "::after"), said = th.getAttribute("aria-sort");
				if (!drawn.content.startsWith('"')) return said + ", no arrow";
				if (drawn.content !== '""' || !/stroke-linecap/.test(drawn.webkitMaskImage || drawn.maskImage || "") || drawn.width !== "10px" || drawn.height !== "10px")
					return said + ", not the arrow: " + drawn.content + " " + drawn.width + " by " + drawn.height;
				const turn = (drawn.transform.match(/-?[\d.]+(e-?\d+)?/g) || []).map(Number)[1];
				return said + ", the arrow points " + (turn < -0.99 ? "up" : turn > 0.99 ? "down" : "at " + drawn.transform); })()`
			order := `rows().map((r) => r.cells[0].textContent).join(" | ")`
			seen := `"the heading: " + ` + mark + ` + "; the list: " + ` + order
			click := func() { t.click(t.at(head, 0.3), 0) }

			was := t.read(order)
			t.expect("the heading before a click", `return [`+mark+` === "none, no arrow", `+seen+`];`)
			click()
			t.expect("a click on Name", `return [`+mark+` === "ascending, the arrow points up", `+seen+`];`)
			up := strings.Split(t.read(order), " | ")
			down := make([]string, len(up))
			for i, name := range up {
				down[len(up)-1-i] = name
			}
			click()
			t.expect("a second click on Name", fmt.Sprintf(`return [`+mark+` === "descending, the arrow points down" && `+order+` === %q, `+seen+`];`, strings.Join(down, " | ")))
			t.picture("sorted.png")
			click()
			t.expect("a third click on Name", fmt.Sprintf(`return [`+mark+` === "none, no arrow" && `+order+` === %q, `+seen+`];`, was))
		}),
		h.assistStep(names, modes), // check_assist.go
		h.regexStep(names, modes),  // check_regex.go
		h.assistKeyStep(names),
	}
}
