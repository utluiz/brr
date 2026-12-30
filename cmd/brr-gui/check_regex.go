package main

import (
	"fmt"
	"math"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"brr/ai"
	"brr/gui"
)

// The check of the pattern editor (gui/regex.go, gui/frontend/regex.js).
// Its models are the stand-ins of check_assist.go, which answer a request
// for a pattern with patternAnswer; the browser is the one that notes
// what it was asked for and opens nothing.

// regexStep uses the pattern editor as a person would. It starts and ends
// in the first mode, with no rules and nothing selected.
func (h *hands) regexStep(names, modes []string) step {
	return h.step("the button with three dots after a field for a regular expression opens the pattern editor: it lists the names of the folder and marks in them what the pattern finds, as it is typed, and counts its capturing groups; "+
		"a pattern that cannot be read says why, and cannot be taken; the library is searched as words are typed, and a click on a pattern writes it; "+
		"the Online tab opens a library's own search page in the browser, with the words typed, and says where they go; "+
		"the AI tab has the models of Create with AI and offers the one asked last: a model writes a pattern and says what it finds, under a label that says whose words they are; the empty request field does not scroll sideways, at any size of the page; a service on the internet says that charges may apply and, under the pointer or after a click, what a request takes; "+
		"Set Up… opens Create with AI on that service; Escape leaves the field as it was, and Use This Pattern writes the pattern into it; with Simple the button is gone; a step of a recipe has it too", func(t *trial) {
		dialog := `document.querySelector("dialog.regex")`
		part := func(id string) string { return `document.querySelector("#regex-` + id + `")` }
		match := `document.querySelector('[data-field="regex.match"]')`
		dots := func(field string) string { return field + `.parentElement.querySelector("button")` }
		marks := `[...document.querySelectorAll("#regex-names mark")].map((m) => m.textContent).join(" ")`
		// The names as they are listed: one that the pattern finds nothing in ends in a dash here.
		listed := `[...document.querySelectorAll("#regex-names .name")].map((r) => r.textContent + (r.classList.contains("none") ? "-" : "")).join(" ")`
		seen := `"the pattern: " + JSON.stringify(` + part("pattern") + `.value) + "; it says: " + ` + part("status") + `.textContent + "; marked: " + ` + marks + ` + "; the names: " + ` + listed
		tabs := `[...document.querySelectorAll("#regex-tabs .tab")].filter((b) => !b.hidden).map((b) => b.textContent + (b.getAttribute("aria-selected") === "true" ? "*" : "")).join(" ")`
		inside := `const box = ` + dialog + `.getBoundingClientRect(), inside = (el) => { const r = el.getBoundingClientRect(); return r.width > 0 && r.left >= box.left && r.right <= box.right && r.top >= box.top && r.bottom <= box.bottom; };`
		pick := func(id string) string {
			return `once("checkRegexPick-` + id + `", () => { const m = ` + part("model") + `; m.value = "` + id + `"; m.dispatchEvent(new Event("change", { bubbles: true })); });`
		}
		// What a pattern finds in the names without their extensions, as the editor shows it.
		finds := func(pattern string) (found, rows, says string) {
			var hits, list []string
			in := 0
			for _, name := range names {
				got := regexp.MustCompile(pattern).FindAllString(strings.TrimSuffix(name, filepath.Ext(name)), -1)
				hits = append(hits, got...)
				if len(got) == 0 {
					name += "-"
				} else {
					in++
				}
				list = append(list, name)
			}
			// The names it finds something in come first.
			var first, rest []string
			for _, name := range list {
				if strings.HasSuffix(name, "-") {
					rest = append(rest, name)
				} else {
					first = append(first, name)
				}
			}
			return strings.Join(hits, " "), strings.Join(append(first, rest...), " "), fmt.Sprintf("Found in %d of %d names in the folder.", in, len(names))
		}
		rules := func() string { return strings.Join(strings.Fields(t.s.session.Rules()), " ") }
		before := rules()
		unchanged := func(when string) {
			if now := rules(); now != before {
				t.fail("%s the rules are %s, not %s", when, now, before)
			}
		}
		typed := func(text string) {
			for _, ch := range text {
				t.press(keyPress{string(ch), 0, 0}, 0)
			}
		}

		// The button stands after the field, and opens the editor on what the field holds.
		t.click(t.at(dots(match), 0.5), 0)
		t.expect("a click on the button after Match", fmt.Sprintf(inside+`const d = `+dialog+`;
			if (!d?.open) return [false, "nothing opened"];
			const page = d.getBoundingClientRect(), patterns = d.querySelectorAll("#regex-found .entry").length;
			return [document.activeElement === `+part("pattern")+` && `+part("pattern")+`.value === "" && `+listed+` === %q
				&& `+part("status")+`.textContent.startsWith("Type a pattern, or pick one below") && `+part("for")+`.textContent === "The pattern is tried on each name without its extension."
				&& `+part("take")+`.disabled && `+tabs+` === "Library* Online AI" && patterns >= 20 && /^Search \d+ patterns: /.test(`+part("search")+`.placeholder)
				&& /^The first \d+ of \d+ are listed/.test(`+part("library-says")+`.textContent) && inside(`+part("take")+`) && inside(`+part("found")+`) && inside(`+part("names")+`)
				&& page.top >= 0 && page.bottom <= innerHeight && page.left >= 0 && page.right <= innerWidth && d.scrollWidth <= d.clientWidth && d.scrollHeight <= d.clientHeight + 1,
				"the cursor is in " + (document.activeElement.id || document.activeElement.tagName) + "; the tabs: " + `+tabs+` + "; " + patterns + " patterns listed, under: " + `+part("library-says")+`.textContent.slice(0, 60)
				+ "; the dialog is " + d.clientWidth + " by " + d.clientHeight + " and holds " + d.scrollWidth + " by " + d.scrollHeight + "; " + `+seen+`];`, strings.Join(names, " ")))

		// Typing: what the pattern finds is marked, and what it is not tried on recedes.
		typed(`\d+`)
		found, rows, says := finds(`\d+`)
		t.expect(`typing \d+`, fmt.Sprintf(`const rest = [...document.querySelectorAll("#regex-names .rest")].map((r) => r.textContent).join(" ");
			const mark = document.querySelector("#regex-names mark"), under = mark && getComputedStyle(mark).backgroundColor;
			return [`+part("pattern")+`.value === "\\d+" && `+marks+` === %q && `+listed+` === %q && rest.startsWith(".") && !/\d/.test(rest)
				&& `+part("status")+`.textContent === %q && !`+part("status")+`.classList.contains("bad") && !`+part("take")+`.disabled
				&& !!under && under !== getComputedStyle(`+part("names")+`).backgroundColor && under !== "rgba(0, 0, 0, 0)",
				"what recedes: " + rest + "; a mark is " + under + "; " + `+seen+`];`, found, rows, says))
		t.picture("regex.png")

		// One that the engine cannot read says why, in the line of the count, and is not taken.
		typed("(")
		t.expect("a pattern that cannot be read", `const says = `+part("status")+`;
			return [says.classList.contains("bad") && says.textContent.length > 10 && !says.textContent.startsWith("Found") && `+marks+` === "" && `+part("take")+`.disabled, `+seen+`];`)
		t.note("a pattern that cannot be read says: %s", t.read(part("status")+`.textContent`))
		t.press(keyReturn, 0)
		t.expect("Return with a pattern that cannot be read", `return [`+dialog+`.open && `+match+`.value === "", "the editor is " + (`+dialog+`.open ? "open" : "closed") + "; the field holds " + JSON.stringify(`+match+`.value)];`)
		unchanged("with the editor open")

		// The capturing groups of a pattern are counted in the same line.
		for _, with := range []struct{ typed, pattern, groups string }{
			{")", `\d+()`, "The pattern has 1 capturing group."},
			{"()", `\d+()()`, "The pattern has 2 capturing groups."},
		} {
			typed(with.typed)
			t.expect("typing a capturing group", fmt.Sprintf(`return [`+part("pattern")+`.value === %q && `+marks+` === %q && `+part("status")+`.textContent === %q && !`+part("status")+`.classList.contains("bad") && !`+part("take")+`.disabled,
				`+seen+`];`, with.pattern, found, says+" "+with.groups))
		}

		// The library: the words narrow the list, the app's own patterns first; a click writes the pattern.
		first := `document.querySelector("#regex-found .entry")`
		entry := `(() => { const e = ` + first + `; return e ? e.querySelector(".title").textContent + " | " + e.querySelector(".from").textContent + " | " + e.querySelector("code").textContent + " | " + e.getAttribute("aria-pressed") : "nothing"; })()`
		t.click(t.at(part("search"), 0.5), 0)
		typed("every number")
		t.expect("typing in the search of the library", `const n = document.querySelectorAll("#regex-found .entry").length;
			return [`+part("search")+`.value === "every number" && `+entry+` === "Every number | brr | \\d+ | false" && n >= 1,
				"the first of " + n + ": " + `+entry+` + "; under the list: " + `+part("library-says")+`.textContent];`)
		t.click(t.at(first, 0.5), 0)
		t.expect("a click on a pattern of the library", fmt.Sprintf(`return [`+part("pattern")+`.value === "\\d+" && `+entry+`.endsWith("| true") && `+marks+` === %q && `+part("status")+`.textContent === %q && !`+part("take")+`.disabled,
			"the first: " + `+entry+` + "; " + `+seen+`];`, found, says))
		t.picture("regex-library.png")

		// Online: the library's own page, in the browser, with the words. The app asks the library nothing.
		t.click(t.at(part("tab-online"), 0.5), 0)
		t.expect("a click on the Online tab", inside+`const sites = [...`+part("site")+`.options].map((o) => o.textContent).join(" | "), note = `+part("online-note")+`.textContent;
			return [`+tabs+` === "Library Online* AI" && !`+part("online")+`.hidden && `+part("library")+`.hidden && document.activeElement === `+part("online-search")+`
				&& sites === "regex101 | RegExLib | iHateRegex" && `+part("site")+`.value === "regex101" && `+part("online-about")+`.textContent.startsWith("A large library of patterns")
				&& note === "The browser opens regex101.com with the search you typed. A pattern you find there can be pasted into the Pattern field above, to try it on the names. Some results may be written for another kind of regular expression." && `+part("online-says")+`.textContent === ""
				&& inside(`+part("online-open")+`) && inside(`+part("online-note")+`) && `+dialog+`.scrollWidth <= `+dialog+`.clientWidth,
				"the tabs: " + `+tabs+` + "; the libraries: " + sites + "; it says: " + `+part("online-about")+`.textContent + " " + note + "; the cursor is in " + (document.activeElement.id || document.activeElement.tagName)];`)
		t.picture("regex-online.png")
		typed("date & time")
		t.press(keyReturn, 0)
		for deadline := time.Now().Add(patience); assistPages.last() != "https://regex101.com/library?search=date+%26+time"; time.Sleep(50 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.fail("Return in the words for a library: the browser was asked for %q", assistPages.last())
			}
		}
		t.expect("Return in the words for a library", `return [`+dialog+`.open && `+part("online-says")+`.textContent === "" && `+part("pattern")+`.value === "\\d+", "the editor is " + (`+dialog+`.open ? "open" : "closed") + " and says: " + `+part("online-says")+`.textContent];`)
		t.expect("choosing another library", `const s = `+part("site")+`;
			once("checkRegexSite", () => { s.value = "ihateregex"; s.dispatchEvent(new Event("change", { bubbles: true })); });
			return [`+part("online-note")+`.textContent.includes("The browser opens ihateregex.io with") && `+part("online-about")+`.textContent.startsWith("A small set"), `+part("online-about")+`.textContent + " " + `+part("online-note")+`.textContent];`)

		// AI: the models of Create with AI, on the one that was asked last there.
		t.click(t.at(part("tab-ai"), 0.5), 0)
		notice, tip := part("charges"), part("charges-tip")
		t.expect("a click on the AI tab", inside+`const offered = [...`+part("model")+`.options].map((o) => o.textContent).join(" | ");
			return [`+tabs+` === "Library Online AI*" && !`+part("ai")+`.hidden && `+part("online")+`.hidden && document.activeElement === `+part("ask")+`
				&& offered === "Stand-in | Stand-in to fetch (1.1 GB download) | Stand-in built in | Google AI Studio (needs a key) | Another server (not set up)" && `+part("model")+`.value === "built-in"
				&& `+part("create")+`.disabled && `+notice+`.hidden && `+part("setup")+`.hidden && inside(`+part("create")+`) && inside(`+part("model")+`),
				"the tabs: " + `+tabs+` + "; the models: " + offered + "; chosen: " + `+part("model")+`.value + "; the cursor is in " + (document.activeElement.id || document.activeElement.tagName)];`)
		// The empty request field shows an example, which wraps: the field does
		// not scroll sideways. Nor with the page shown larger, where WebKit
		// gives the example of a field of several lines more width than the field has.
		const steady = `const ask = document.querySelector("#regex-ask"), steady = ask.value === "" && ask.placeholder.startsWith("Say what the pattern should find.") && ask.scrollWidth <= ask.clientWidth + 1;
			const holds = "the field holds " + ask.scrollWidth + " in " + ask.clientWidth + " wide, in a window that shows " + innerWidth;`
		t.expect("the empty request field", steady+`return [steady && `+part("explained")+`.hidden, holds];`)
		full := t.read(`String(innerWidth)`)
		zoom := func(entry string, want float64) {
			t.inBar(entry)
			for deadline := time.Now().Add(patience); math.Abs(t.s.window.GetZoom()-want) > 0.001 || t.s.session.Zoom() != want; time.Sleep(20 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.fail("%s: the web view is at %.3f and the session at %v, not %v", entry, t.s.window.GetZoom(), t.s.session.Zoom(), want)
				}
			}
		}
		defer func() {
			if t.s.session.Zoom() != 1 { // the step failed with the page larger: the next one starts at the actual size
				chooseInMenuBar("Actual Size")
			}
		}()
		zoom("Zoom In", 1.1)
		zoom("Zoom In", 1.25)
		t.expect("the empty request field with the page at 125%", steady+`return [Math.abs(innerWidth * 1.25 - `+full+`) < 3 && `+dialog+`.open && steady, holds];`)
		t.picture("regex-ai-125.png")
		zoom("Actual Size", 1)
		t.expect("the page at its actual size again", steady+`return [String(innerWidth) === "`+full+`" && steady, holds];`)

		// What says that a model works has the app's mark before it, as in Create with AI.
		t.expect("the mark beside Working…", `const mark = `+part("working")+`.querySelector(".busy-mark");
			return [`+part("working")+`.hidden && mark?.querySelectorAll(".file").length === 8 && mark === `+part("working")+`.firstChild,
				mark ? "a mark of " + mark.querySelectorAll(".file").length + " files" : "no mark"];`)
		typed("four digits")
		t.expect("typing the request", `return [`+part("ask")+`.value === "four digits" && !`+part("create")+`.disabled, "the request: " + `+part("ask")+`.value];`)
		t.press(keyReturn, 0)
		found, _, says = finds(`\d{4}`)
		t.expect("Return in the request", fmt.Sprintf(`return [`+part("pattern")+`.value === "\\d{4}" && `+part("says")+`.textContent === "Four digits in a row." && `+marks+` === %q && `+part("status")+`.textContent === %q
			&& !`+part("create")+`.hidden && `+part("working")+`.hidden && `+part("stop")+`.hidden && `+part("ai-problem")+`.textContent === "" && !`+part("take")+`.disabled && `+part("ask")+`.value === "four digits",
			"it says: " + `+part("says")+`.textContent + " " + `+part("ai-problem")+`.textContent + "; " + `+seen+`];`, found, says))
		t.expect("the model's explanation", `const label = `+part("says-label")+`, says = `+part("says")+`;
			return [!`+part("explained")+`.hidden && label.textContent === "Explanation from the model for the last pattern it wrote:" && says.getAttribute("aria-labelledby") === label.id
				&& label.getBoundingClientRect().bottom <= says.getBoundingClientRect().top + 1 && getComputedStyle(label).color !== getComputedStyle(says).color,
				"the label " + (`+part("explained")+`.hidden ? "is hidden" : "says: " + label.textContent) + ", in " + getComputedStyle(label).color + " over " + getComputedStyle(says).color];`)
		asked := t.s.session.Models[2].(*ai.Scripted).Asked()
		if last := asked[len(asked)-1]; last.Name != "pattern" || !strings.Contains(last.Messages[len(last.Messages)-1].Content, "four digits") || !strings.Contains(last.Messages[len(last.Messages)-1].Content, names[0]) {
			t.fail("the model was asked for %q: %.300s", last.Name, last.Messages[len(last.Messages)-1].Content)
		}
		unchanged("with a pattern of a model in the editor")
		t.picture("regex-ai.png")

		// A service on the internet bills its use: the tab says so beside the model, and what a request takes.
		t.expect("choosing a service on the internet", pick("google")+inside+`const n = `+notice+`, sign = getComputedStyle(n, "::before");
			return [!n.hidden && n.textContent === "Charges may apply" && inside(n) && `+tip+`.hidden && /path/.test(sign.webkitMaskImage || sign.maskImage || "")
				&& !`+part("setup")+`.hidden && `+part("setup-says")+`.textContent === "Google AI Studio is not ready to use yet. It is set up in Create with AI." && inside(`+part("setup-open")+`)
				&& `+part("create")+`.disabled && `+dialog+`.scrollWidth <= `+dialog+`.clientWidth,
				"the notice is " + (n.hidden ? "hidden" : "shown") + " and says " + n.textContent + "; the line: " + `+part("setup-says")+`.textContent];`)
		t.rests(notice, "mouseenter")
		t.expect("the pointer on the notice", `const says = [...`+tip+`.querySelectorAll("p")].map((p) => p.textContent), box = `+tip+`.getBoundingClientRect();
			return [!`+tip+`.hidden && says.length === 3 && says[0] === "Using Google AI Studio is likely to consume credits of your account."
				&& says[1].startsWith("Each request sends the app's own instructions on how a pattern is written, followed by what you typed and a few file names from the folder.") && says[1].endsWith("as a short JSON text.")
				&& /^One request takes about [\d,]+ tokens sent, [\d,]+ of them the app's own instructions, and about \d+ received\.$/.test(says[2])
				&& box.left >= 8 && box.right <= innerWidth - 8 && box.top >= 8 && box.bottom <= innerHeight - 8 && `+notice+`.getAttribute("aria-expanded") === "true"
				&& parseFloat(getComputedStyle(`+tip+`.querySelectorAll("p")[1]).marginTop) >= 4, // the paragraphs stand apart
				"it says: " + says.join(" / ") + "; at " + Math.round(box.left) + "," + Math.round(box.top) + " to " + Math.round(box.right) + "," + Math.round(box.bottom)];`)
		t.note("the notice says: %s", t.read(`[...`+tip+`.querySelectorAll("p")].map((p) => p.textContent).join(" / ")`))
		t.picture("regex-charges.png")
		t.rests(notice, "mouseleave")
		t.expect("the pointer off the notice", `return [`+tip+`.hidden, "its words are still shown"];`)
		// A click keeps the words on show, also once the pointer is gone; Escape puts them away, and not the editor.
		t.click(t.at(notice, 0.5), 0)
		t.expect("a click on the notice", `return [!`+tip+`.hidden && `+notice+`.getAttribute("aria-expanded") === "true", "its words are hidden"];`)
		t.rests(notice, "mouseleave")
		t.press(keyEscape, 0)
		t.expect("Escape, with the words of the notice on show", `return [`+tip+`.hidden && `+dialog+`.open, "the words are " + (`+tip+`.hidden ? "hidden" : "shown") + "; the editor is " + (`+dialog+`.open ? "open" : "closed")];`)

		// A model is set up where it always is: Create with AI opens on it, over the editor.
		assist := `document.querySelector("dialog.assist")`
		t.click(t.at(part("setup-open"), 0.5), 0)
		t.expect("a click on Set Up…", `const a = `+assist+`;
			return [!!a?.open && document.querySelector("#assist-model").value === "google" && !document.querySelector("#assist-service").hidden && !document.querySelector("#assist-charges").hidden && `+dialog+`.open,
				a?.open ? "Create with AI is on " + document.querySelector("#assist-model").value : "Create with AI did not open"];`)
		t.picture("regex-setup.png")
		t.press(keyEscape, 0)
		t.expect("Escape in Create with AI", `return [!`+assist+`.open && `+dialog+`.open && `+part("model")+`.value === "google" && `+part("pattern")+`.value === "\\d{4}",
			"Create with AI is " + (`+assist+`.open ? "open" : "closed") + "; the editor is " + (`+dialog+`.open ? "open" : "closed") + ", on " + `+part("model")+`.value];`)

		// Escape leaves the field as it was.
		t.press(keyEscape, 0)
		t.expect("Escape in the editor", `return [!`+dialog+`.open && `+match+`.value === "", "the editor is " + (`+dialog+`.open ? "open" : "closed") + "; the field holds " + JSON.stringify(`+match+`.value)];`)
		unchanged("after Escape")

		// Opened again it has what the field holds, the tab, the request and the search it had, and the model asked last.
		t.click(t.at(dots(match), 0.5), 0)
		t.expect("the editor, opened again", `return [!!`+dialog+`.open && `+part("pattern")+`.value === "" && `+tabs+` === "Library Online AI*" && `+part("ask")+`.value === "four digits" && `+part("search")+`.value === "every number"
			&& `+part("says")+`.textContent === "" && `+part("explained")+`.hidden && `+part("model")+`.value === "built-in" && `+notice+`.hidden && `+part("take")+`.disabled,
			"the tabs: " + `+tabs+` + "; the request: " + `+part("ask")+`.value + "; the model: " + `+part("model")+`.value + "; " + `+seen+`];`)
		typed(`\d+`)
		found, _, says = finds(`\d+`)
		t.expect(`typing \d+ again`, fmt.Sprintf(`return [`+marks+` === %q && `+part("status")+`.textContent === %q && !`+part("take")+`.disabled, `+seen+`];`, found, says))
		t.click(t.at(part("take"), 0.5), 0)
		t.expect("a click on Use This Pattern", `return [!`+dialog+`.open && `+match+`.value === "\\d+" && document.activeElement === `+match+`,
			"the editor is " + (`+dialog+`.open ? "open" : "closed") + "; the field holds " + JSON.stringify(`+match+`.value) + "; the cursor is in " + (document.activeElement.dataset.field || document.activeElement.tagName)];`)
		for deadline := time.Now().Add(patience); !strings.Contains(rules(), `\d+`); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.fail("after Use This Pattern the rules are %s", rules())
			}
		}
		t.disk("after Use This Pattern", names) // a rule only: Rename is the user's

		// With Simple the field takes wildcards, and there is no pattern to edit.
		t.click(t.field("regex.simple"), 0)
		t.expect("a click on Simple", `return [document.querySelector('[data-field="regex.simple"]').checked && !`+dots(match)+`.offsetParent, "the button is " + (`+dots(match)+`.offsetParent ? "shown" : "hidden")];`)
		t.click(t.field("regex.simple"), 0)
		t.expect("a second click on Simple", `return [!document.querySelector('[data-field="regex.simple"]').checked && !!`+dots(match)+`.offsetParent, "the button is " + (`+dots(match)+`.offsetParent ? "shown" : "hidden")];`)
		t.inBar("Reset All Rules")
		t.expect("Reset All Rules", `return [`+match+`.value === "", "the field holds " + JSON.stringify(`+match+`.value)];`)

		// A step of a recipe that takes a pattern has the button, and the editor writes into its field.
		recipe := gui.Modes[1]
		steps := `[...document.querySelectorAll("#steps .step")].map((li) => li.querySelector(".sentence b").textContent + (li.classList.contains("active") ? "*" : "")).join(" ")`
		pattern := `document.querySelector('#steps .step.active [data-name="pattern"]')`
		t.inBar(modes[1])
		t.expect("View, "+recipe.Title, `return [location.pathname === "/modes/`+recipe.ID+`/" && `+steps+` === "" && rows().length === 3, location.pathname + "; the steps: " + `+steps+`];`)
		t.click(t.at(`document.querySelector('.chip[data-group="Replace"]')`, 0.5), 0)
		t.click(t.at(`[...document.querySelectorAll("#steps .step.active .kinds button")].find((b) => b.textContent === "A pattern")`, 0.5), 0)
		t.expect("a Replace step for a pattern", `const f = `+pattern+`, b = f && `+dots(pattern)+`;
			if (!b) return [false, "the field has no button; the steps: " + `+steps+`];
			const at = b.getBoundingClientRect(), field = f.getBoundingClientRect();
			return [`+steps+` === "Replace*" && Math.round(at.width) === 22 && at.left >= field.right && !!b.title && !!b.getAttribute("aria-label"),
				"the steps: " + `+steps+` + "; the button is " + Math.round(at.width) + " wide, at " + Math.round(at.left) + " after a field that ends at " + Math.round(field.right)];`)
		t.picture(recipe.ID + "-pattern.png")
		t.click(t.at(dots(pattern), 0.5), 0)
		t.expect("a click on the button of the step's field", fmt.Sprintf(`return [!!`+dialog+`?.open && `+part("pattern")+`.value === "" && `+listed+` === %q && `+tabs+` === "Library* Online AI" && document.activeElement === `+part("pattern")+`,
			`+dialog+`?.open ? "the tabs: " + `+tabs+` + "; " + `+seen+` : "nothing opened"];`, strings.Join(names, " ")))
		t.click(t.at(part("search"), 0.5), 0)
		typed("number at the end")
		t.expect("searching the library from a step", `return [`+entry+` === "Number at the end | brr | \\d+$ | false", "the first: " + `+entry+`];`)
		t.click(t.at(first, 0.5), 0)
		found, _, says = finds(`\d+$`)
		t.expect("a click on the pattern", fmt.Sprintf(`return [`+part("pattern")+`.value === "\\d+$" && `+marks+` === %q && `+part("status")+`.textContent === %q && !`+part("take")+`.disabled, `+seen+`];`, found, says))
		t.click(t.at(part("take"), 0.5), 0)
		t.expect("a click on Use This Pattern, for a step", `return [!`+dialog+`.open && `+pattern+`?.value === "\\d+$" && `+steps+` === "Replace*",
			"the editor is " + (`+dialog+`.open ? "open" : "closed") + "; the field holds " + JSON.stringify(`+pattern+`?.value) + "; the steps: " + `+steps+`];`)
		for deadline := time.Now().Add(patience); !strings.Contains(rules(), `\d+$`); time.Sleep(50 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.fail("after Use This Pattern in a step the rules are %s", rules())
			}
		}
		t.disk("after the pattern editor", names)

		t.click(t.at(`document.getElementById("reset-all")`, 0.5), 0)
		t.expect("a click on Clear Steps", `return [`+steps+` === "", "the steps: " + `+steps+`];`)
		t.inBar(modes[0])
		t.expect("View, "+modes[0], fmt.Sprintf(`return [shows(%q) && `+match+`.value === "", where()];`, gui.Modes[0].ID))
		if now := rules(); now != before {
			t.fail("at the end the rules are %s, not %s", now, before)
		}
		t.inBar("Select None")
		t.selected("Select None")
	})
}
