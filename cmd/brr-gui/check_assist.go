package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"brr/ai"
	"brr/gui"
)

// The check of AI assist (gui/assist.go). Its models are stand-ins, so
// the check needs neither a model nor a download: one that is ready, and
// one that says it must be downloaded first and fetches nothing.
//
// Its services on the internet are the app's own code on a wire that ends
// in the check: nothing leaves this computer, the keys are kept in memory
// and not by the system, and no browser opens.

const assistAnswer = `{"actions":[{"type":"case","to":"upper"},{"type":"add_suffix","text":"_ai"}]}`

// What the stand-ins answer when the pattern editor asks for a pattern: check_regex.go.
var patternAnswer = map[string]string{"pattern": `{"pattern":"\\d{4}","explanation":"Four digits in a row."}`}

func assistStandIns() []ai.Provider {
	// Only the check comes here: a key of the user's own, in the
	// environment, is not the check's to use.
	for _, service := range ai.Services {
		os.Unsetenv(service.Env)
	}
	services := ai.Remote(assistWire.send, assistKeys)
	return []ai.Provider{
		&ai.Scripted{ID: "stand-in", Name: "Stand-in", Answers: []string{assistAnswer}, Named: patternAnswer},
		&ai.Scripted{ID: "to-fetch", Name: "Stand-in to fetch", Answers: []string{assistAnswer}, Named: patternAnswer,
			Download: &ai.Download{Bytes: 1_125_039_023, Files: []ai.File{
				{Name: "helper.tar.gz", URL: "https://github.com/example/helper.tar.gz", Bytes: 17_629_551},
				{Name: "model.gguf", URL: "https://huggingface.co/example/model.gguf", Bytes: 1_107_409_472},
			}}},
		// As the system's own model before its terms are accepted.
		&ai.Scripted{ID: "built-in", Name: "Stand-in built in", Answers: []string{assistAnswer}, Named: patternAnswer,
			NotSetUp: &ai.Status{Why: "Its terms are not accepted on this computer yet.", Fix: "An administrator accepts them once, in Terminal: sudo stand-in license"}},
		// A service with a free plan, and a server of the user's own.
		ai.Find(services, "google"), ai.Find(services, "server"),
	}
}

// assistGoodKey is the one key the wire takes.
const assistGoodKey = "good-key"

var (
	assistWire  = &wire{}
	assistKeys  = &keysInMemory{kept: map[string]string{}}
	assistPages = &pagesAsked{}
)

// wire stands in for the internet: it answers as a service would that
// takes one key, lists its models and writes the same rules for every request.
// Of the five it lists, two are ones to ask for rules.
type wire struct {
	mu    sync.Mutex
	asked []string // each request: its method, its address, its key and its body
}

func (w *wire) send(ctx context.Context, method, address string, header map[string]string, body []byte) (ai.Reply, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asked = append(w.asked, method+" "+address+" "+header["Authorization"]+" "+string(body))
	switch {
	case header["Authorization"] != "Bearer "+assistGoodKey:
		// As Google answers a wrong key: with 400, and the error in a list.
		return ai.Reply{Status: 400, Body: []byte(`[{"error":{"code":400,"message":"API key not valid. Please pass a valid API key.","status":"INVALID_ARGUMENT"}}]`)}, nil
	case method == "GET":
		return ai.Reply{Status: 200, Body: []byte(`{"data":[{"id":"models/gemini-embedding-001"},{"id":"models/gemini-3.5-pro"},{"id":"models/gemini-3.5-pro-001"},
			{"id":"models/gemini-3.5-flash-tts"},{"id":"models/gemini-3.5-flash-lite"}]}`)}, nil
	}
	// The answer of a model that is held to the strict schema: every attribute, null where it has none.
	answer, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop", "message": map[string]any{
		"content": `{"actions":[{"type":"case","to":"upper","target":null},{"type":"add_suffix","text":"_ai","target":null}]}`}}}})
	return ai.Reply{Status: 200, Body: answer}, nil
}

func (w *wire) requests() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.asked...)
}

// keysInMemory keeps the keys of the check: the system's store is the user's.
type keysInMemory struct {
	mu   sync.Mutex
	kept map[string]string
}

func (k *keysInMemory) Key(service string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return k.kept[service], nil
}

func (k *keysInMemory) SetKey(service, key string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	k.kept[service] = key
	return nil
}

func (k *keysInMemory) ForgetKey(service string) error {
	k.mu.Lock()
	defer k.mu.Unlock()
	delete(k.kept, service)
	return nil
}

// pagesAsked notes the pages the session asked the browser for, and opens none.
type pagesAsked struct {
	mu   sync.Mutex
	list []string
}

func (p *pagesAsked) open(address string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.list = append(p.list, address)
	return nil
}

func (p *pagesAsked) asked() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return strings.Join(p.list, " ")
}

// last is the page the browser was asked for last.
func (p *pagesAsked) last() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if len(p.list) == 0 {
		return ""
	}
	return p.list[len(p.list)-1]
}

// assistStep uses the dialog as a person would. It starts and ends in the
// first mode, with no rules and nothing selected.
func (h *hands) assistStep(names, modes []string) step {
	return h.step("Create Rules with AI… of the File menu: a request and Return show the rules a model proposes, in plain words, and the names they would give, and change nothing; "+
		"the config file opens under them and Save… writes it where the system's dialog says; Discard drops them; a model that is not here is fetched only after a click on Download, says then what it takes on the disk, and is deleted with two clicks; one that is not set up is listed and says what to do; Use These Rules makes them the rules; every mode has the button", func(t *trial) {
		dialog := `document.querySelector("dialog.assist")`
		part := func(id string) string { return `document.querySelector("#assist-` + id + `")` }
		proposed := `[...document.querySelectorAll("#assist-names tr")].map((r) => r.cells[0].textContent + ">" + r.cells[1]?.textContent).join(" ")`
		seen := `"the request: " + JSON.stringify(` + part("text") + `.value) + "; the model: " + ` + part("model") + `.value + "; it says: " + ` + part("problem") + `.textContent + "; proposed: " + ` + proposed
		named := func(name string) string {
			ext := filepath.Ext(name)
			return strings.ToUpper(strings.TrimSuffix(name, ext)) + "_ai" + ext
		}
		want := make([]string, len(names))
		for i, name := range names {
			want[i] = name + ">" + named(name)
		}
		rules := func() string { return strings.Join(strings.Fields(t.s.session.Rules()), " ") }
		before := rules()
		unchanged := func(when string) {
			if now := rules(); now != before {
				t.fail("%s the rules are %s, not %s", when, now, before)
			}
			t.disk(when, names)
		}
		models := t.s.session.Models
		// The system's dialog would take the keyboard: the check answers in its place.
		saveAs := filepath.Join(os.TempDir(), fmt.Sprintf("brr-check-rules-%d.yaml", os.Getpid()))
		defer os.Remove(saveAs)
		var offered []string
		saver := t.s.session.SaveFile
		t.s.session.SaveFile = func(name string) (string, bool) { offered = append(offered, name); return saveAs, true }
		defer func() { t.s.session.SaveFile = saver }()

		t.inBar("Create Rules with AI…")
		t.expect("the entry", `const d = `+dialog+`;
			if (!d?.open) return [false, "nothing opened"];
			const offered = [...`+part("model")+`.options].map((o) => o.textContent).join(" | ");
			return [offered === "Stand-in | Stand-in to fetch (1.1 GB download) | Stand-in built in (not set up) | Google AI Studio (needs a key) | Another server (not set up)" && `+part("model")+`.value === "stand-in" && document.activeElement === `+part("text")+
			` && `+part("create")+`.disabled && `+part("preview")+`.hidden && `+part("take")+`.hidden && `+part("charges")+`.hidden,
				"the models: " + offered + "; the cursor is in " + (document.activeElement.id || document.activeElement.tagName) + "; " + `+seen+`];`)
		// What says that a model works has the app's mark before it, as the loader has: eight files round the b.
		t.expect("the mark beside Working…", `const mark = `+part("working")+`.querySelector(".busy-mark");
			return [`+part("working")+`.hidden && mark?.querySelectorAll(".file").length === 8 && !!mark.querySelector(".b") && mark === `+part("working")+`.firstChild,
				mark ? "a mark of " + mark.querySelectorAll(".file").length + " files" : "no mark"];`)

		for _, ch := range "upper then _ai" {
			t.press(keyPress{string(ch), 0, 0}, 0)
		}
		t.expect("typing the request", `return [`+part("text")+`.value === "upper then _ai" && !`+part("create")+`.disabled, `+seen+`];`)
		t.press(keyReturn, 0)
		// The rules are sentences: no attribute, no command. The config file is there, and closed.
		t.expect("Return", fmt.Sprintf(`const steps = [...document.querySelectorAll("#assist-steps li")].map((li) => li.textContent).join(" | ");
			return [!`+part("preview")+`.hidden && `+proposed+` === %q && steps === "Write the name in capital letters. | Add “_ai” at the end."
				&& !document.querySelector("#assist-steps code") && !/--|case|suffix/.test(steps) && /Changes 3 of 3 names · nothing is selected/.test(`+part("counts")+`.textContent)
				&& !`+part("config")+`.open
				&& !`+part("take")+`.hidden && !`+part("discard")+`.hidden && !files().includes("_ai"),
				"the rules: " + steps + "; " + `+part("counts")+`.textContent + "; the config file is " + (`+part("config")+`.open ? "open" : "closed") + "; " + `+seen+` + "; the list behind: " + files().slice(0, 60)];`, strings.Join(want, " ")))
		unchanged("with a proposal on show")
		t.note("it proposes: %s", t.read(`[...document.querySelectorAll("#assist-steps li")].map((li) => li.textContent).join(" ")`))
		t.picture("assist.png")

		// A click on its heading opens the config file: the text, Copy and Save…, all inside the dialog.
		t.click(t.at(`document.querySelector("#assist-config summary")`, 0.5), 0)
		t.expect("a click on Config file", `const text = `+part("config-text")+`, d = `+dialog+`;
			const box = d.getBoundingClientRect(), inside = (el) => { const r = el.getBoundingClientRect(); return r.height > 0 && r.left >= box.left && r.right <= box.right && r.top >= box.top && r.bottom <= box.bottom; };
			// Its arrow is the one of every part that folds: two lines, turned down now that it is open.
			const arrow = getComputedStyle(`+part("config")+`.querySelector("summary"), "::before");
			return [`+part("config")+`.open && text.readOnly && /- type: case\n\s+to: upper\n/.test(text.value) && /- type: add_suffix\n\s+text: _ai\n/.test(text.value)
				&& /stroke-linecap/.test(arrow.webkitMaskImage || arrow.maskImage || "") && arrow.width === "10px" && arrow.transform !== "none"
				&& inside(text) && inside(`+part("copy")+`) && inside(`+part("save")+`) && inside(`+part("take")+`) && d.scrollHeight <= d.clientHeight + 1,
				"the config file is " + (`+part("config")+`.open ? "open" : "closed") + " and reads " + JSON.stringify(text.value) + "; its arrow is " + arrow.width + " wide, turned " + arrow.transform + "; the dialog is " + d.clientHeight + " high and holds " + d.scrollHeight];`)
		t.picture("assist-config.png")
		// Copy is not clicked: the clipboard is the user's.
		t.click(t.at(part("save"), 0.5), 0)
		t.expect("a click on Save…", fmt.Sprintf(`return [`+part("saved")+`.textContent === %q, "it says: " + `+part("saved")+`.textContent + "; " + `+part("problem")+`.textContent];`, "Saved as "+saveAs))
		if saved, err := os.ReadFile(saveAs); err != nil || !strings.Contains(string(saved), "- type: case") || !strings.Contains(string(saved), "text: _ai") || len(offered) != 1 || offered[0] != "rules.yaml" {
			t.fail("the saved config file: %q, %v; the dialog offered %v", saved, err, offered)
		}
		unchanged("after saving the config file")

		t.click(t.at(part("discard"), 0.5), 0)
		t.expect("a click on Discard", `return [`+dialog+`.open && `+part("preview")+`.hidden && `+part("take")+`.hidden && `+part("text")+`.value === "upper then _ai", `+seen+`];`)
		unchanged("after Discard")

		// The other model is not on the computer: it says what it would fetch, and waits for the click.
		t.expect("choosing the model that is not here", `const m = `+part("model")+`;
			once("checkAssistModel", () => { m.value = "to-fetch"; m.dispatchEvent(new Event("change", { bubbles: true })); });
			const says = `+part("download-says")+`.textContent;
			// The sentence wraps: all of it, and the button beside it, are inside the dialog.
			const box = `+dialog+`.getBoundingClientRect(), inside = (el) => { const r = el.getBoundingClientRect(); return r.width > 0 && r.left >= box.left && r.right <= box.right; };
			return [!`+part("download")+`.hidden && /1\.1 GB/.test(says) && says.includes("github.com and huggingface.co") && `+part("create")+`.disabled
				&& inside(`+part("get")+`) && inside(`+part("download-says")+`) && `+dialog+`.scrollWidth <= `+dialog+`.clientWidth,
				"it says: " + says + "; the dialog is " + `+dialog+`.clientWidth + " wide and holds " + `+dialog+`.scrollWidth + "; " + `+seen+`];`)
		if state := models[1].Status().State; state != ai.NeedsDownload {
			t.fail("the model was fetched before the click: it is %s", state)
		}
		t.picture("assist-download.png")
		t.click(t.at(part("get"), 0.5), 0)
		t.expect("a click on Download", `return [`+part("download")+`.hidden && !`+part("create")+`.disabled && `+part("model")+`.value === "to-fetch"
			&& `+part("model")+`.selectedOptions[0].textContent === "Stand-in to fetch", "the picker: " + `+part("model")+`.selectedOptions[0]?.textContent + "; " + `+seen+`];`)
		if state := models[1].Status().State; state != ai.Ready {
			t.fail("after the click the model is %s", state)
		}

		// What was downloaded says what it takes on the disk, and is deleted with two clicks: the first one asks.
		kept := `"the line: " + ` + part("kept-says") + `.textContent + "; its buttons: " + [...` + part("kept") + `.querySelectorAll("button")].filter((b) => !b.hidden).map((b) => b.textContent).join(" | ") + "; " + ` + seen
		within := `const box = ` + dialog + `.getBoundingClientRect(), inside = (el) => { const r = el.getBoundingClientRect(); return r.width > 0 && r.left >= box.left && r.right <= box.right; };`
		offers := `!` + part("kept") + `.hidden && ` + part("kept-says") + `.textContent === "Stand-in to fetch takes 1.1 GB on this computer." && ` + part("delete") + `.textContent === "Delete Model…" && ` + part("delete-no") + `.hidden`
		asks := `!` + part("kept") + `.hidden && ` + part("kept-says") + `.textContent === "Delete Stand-in to fetch from this computer? It can be downloaded again." && ` + part("delete") + `.textContent === "Delete" && !` + part("delete-no") + `.hidden`
		still := func(when string) {
			if state := models[1].Status().State; state != ai.Ready {
				t.fail("%s the model is %s", when, state)
			}
		}
		t.expect("the model that was downloaded", within+`return [`+offers+` && inside(`+part("delete")+`) && inside(`+part("kept-says")+`) && `+dialog+`.scrollWidth <= `+dialog+`.clientWidth, `+kept+`];`)
		t.picture("assist-kept.png")
		t.click(t.at(part("delete"), 0.5), 0)
		t.expect("a click on Delete Model…", within+`return [`+asks+` && inside(`+part("delete")+`) && inside(`+part("delete-no")+`) && inside(`+part("kept-says")+`), `+kept+`];`)
		still("after the first click")
		t.picture("assist-delete.png")
		t.click(t.at(part("delete-no"), 0.5), 0)
		t.expect("a click on Cancel", `return [`+offers+`, `+kept+`];`)
		still("after Cancel")
		t.click(t.at(part("delete"), 0.5), 0)
		t.expect("a second click on Delete Model…", `return [`+asks+`, `+kept+`];`)
		t.click(t.at(part("delete"), 0.5), 0)
		t.expect("a click on Delete", `return [`+part("kept")+`.hidden && !`+part("download")+`.hidden && `+part("create")+`.disabled && `+part("problem")+`.textContent === "" && `+part("model")+`.value === "to-fetch"
			&& `+part("model")+`.selectedOptions[0].textContent === "Stand-in to fetch (1.1 GB download)", "the picker: " + `+part("model")+`.selectedOptions[0]?.textContent + "; " + `+kept+`];`)
		if state := models[1].Status().State; state != ai.NeedsDownload {
			t.fail("after Delete the model is %s", state)
		}
		unchanged("after the model was deleted")

		// The third model needs something of the user first, as the system's own before its terms are accepted:
		// it is in the list, says what is missing and what to do, and Check Again finds it ready afterwards.
		t.expect("choosing the model that is not set up", `const m = `+part("model")+`;
			once("checkAssistSetup", () => { m.value = "built-in"; m.dispatchEvent(new Event("change", { bubbles: true })); });
			const says = `+part("setup-says")+`.textContent;
			const box = `+dialog+`.getBoundingClientRect(), inside = (el) => { const r = el.getBoundingClientRect(); return r.width > 0 && r.left >= box.left && r.right <= box.right; };
			return [!`+part("setup")+`.hidden && says.includes("is not set up") && says.includes("terms are not accepted") && says.includes("sudo stand-in license")
				&& `+part("create")+`.disabled && `+part("download")+`.hidden && inside(`+part("recheck")+`) && inside(`+part("setup-says")+`),
				"it says: " + says + "; " + `+seen+`];`)
		t.picture("assist-setup.png")
		models[2].(*ai.Scripted).SetUp()
		t.click(t.at(part("recheck"), 0.5), 0)
		t.expect("a click on Check Again, once it is set up", `return [`+part("setup")+`.hidden && !`+part("create")+`.disabled && `+part("model")+`.value === "built-in"
			&& `+part("model")+`.selectedOptions[0].textContent === "Stand-in built in", "the picker: " + `+part("model")+`.selectedOptions[0]?.textContent + "; " + `+seen+`];`)

		t.click(t.at(part("create"), 0.5), 0)
		t.expect("a click on Create Rules", fmt.Sprintf(`return [!`+part("preview")+`.hidden && `+proposed+` === %q, `+seen+`];`, strings.Join(want, " ")))
		unchanged("with the second proposal on show")
		t.click(t.at(part("take"), 0.5), 0)
		// The panels show them. Nothing is selected, so the list waits, as with any rules.
		t.expect("a click on Use These Rules", `return [!`+dialog+`.open && document.querySelector('[data-field="add.suffix"]')?.value === "_ai" && !files().includes("_ai"),
			"the dialog is " + (`+dialog+`.open ? "open" : "closed") + "; the suffix is " + JSON.stringify(document.querySelector('[data-field="add.suffix"]')?.value) + "; the list: " + files().slice(0, 80)];`)
		t.inBar("Select All")
		t.expect("Select All", fmt.Sprintf(`return [files().includes(%q) && files().includes(%q), "the list: " + files().slice(0, 120)];`, named(names[0]), named(names[2])))
		if now := rules(); !strings.Contains(now, "type: add_suffix") || !strings.Contains(now, "type: case") {
			t.fail("the rules after Use These Rules: %s", now)
		}
		t.disk("after Use These Rules", names) // rules only: Rename is the user's

		// The other modes have the button; Escape and Close put the dialog away, and the rules stay.
		taken := rules()
		for i, mode := range gui.Modes[1:] {
			t.inBar(modes[i+1])
			t.expect("View, "+mode.Title, fmt.Sprintf(`return [location.pathname === "/modes/%s/" && !!document.getElementById("assist") && rows().length === 3, where()];`, mode.ID))
			t.click(t.at(`document.getElementById("assist")`, 0.5), 0)
			t.expect("a click on Create with AI… in "+mode.Title, `return [!!`+dialog+`?.open && document.activeElement === `+part("text")+` && `+part("replaces")+`.textContent === "",
				`+dialog+`?.open ? "the cursor is in " + (document.activeElement.id || document.activeElement.tagName) : "nothing opened"];`)
			if i == 0 {
				t.press(keyEscape, 0)
			} else {
				t.click(t.at(part("close"), 0.5), 0)
			}
			t.expect("putting it away in "+mode.Title, `return [!`+dialog+`.open, "it is still open"];`)
		}
		if now := rules(); now != taken {
			t.fail("opening and closing the dialog changed the rules: %s", now)
		}

		t.inBar(modes[0])
		t.inBar("Reset All Rules")
		t.expect("Reset All Rules", fmt.Sprintf(`return [shows(%q) && !files().includes("_ai"), where() + "; the list: " + files().slice(0, 80)];`, gui.Modes[0].ID))
		t.inBar("Select None")
		t.selected("Select None")
	})
}

// assistKeyStep sets up a service on the internet as a person would. It
// starts and ends in the first mode, with no rules and nothing selected.
func (h *hands) assistKeyStep(names []string) step {
	return h.step("A service on the internet in Create Rules with AI…: it is listed apart, under what it needs; before a key is saved the dialog says where the request and the names would go, and nothing is sent; "+
		"Get a Key… asks the browser for the service's own page; a key that the service refuses is not kept; the right one is kept, off the page, and the dialog says where the names go while the service is chosen; "+
		"Create Rules sends the request and shows the proposal; the service's models are offered; Forget Key takes the key away; a server of the user's own is set with its address and its model, and with a key that it refuses nothing of it is saved", func(t *trial) {
		dialog := `document.querySelector("dialog.assist")`
		part := func(id string) string { return `document.querySelector("#assist-` + id + `")` }
		pick := func(id string) string {
			return `once("checkAssistPick-` + id + `", () => { const m = ` + part("model") + `; m.value = "` + id + `"; m.dispatchEvent(new Event("change", { bubbles: true })); });`
		}
		write := func(key, id, text string) string {
			return `once("` + key + `", () => { const f = ` + part(id) + `; f.value = ` + fmt.Sprintf("%q", text) + `; f.dispatchEvent(new Event("input", { bubbles: true })); });`
		}
		proposed := `[...document.querySelectorAll("#assist-names tr")].map((r) => r.cells[0].textContent + ">" + r.cells[1]?.textContent).join(" ")`
		seen := `"the picker: " + ` + part("model") + `.selectedOptions[0]?.textContent + "; the panel: " + ` + part("service-says") + `.textContent + " " + ` + part("key-says") + `.textContent + "; the note: " + ` +
			part("note") + `.textContent + "; it says: " + ` + part("problem") + `.textContent`
		inside := `const box = ` + dialog + `.getBoundingClientRect(), inside = (el) => { const r = el.getBoundingClientRect(); return r.width > 0 && r.left >= box.left && r.right <= box.right; };`
		until := func(what string, ok func() bool, state func() string) {
			for deadline := time.Now().Add(patience); !ok(); time.Sleep(50 * time.Millisecond) {
				if time.Now().After(deadline) {
					t.fail("%s: %s", what, state())
				}
			}
		}
		keys := func() string {
			assistKeys.mu.Lock()
			defer assistKeys.mu.Unlock()
			return fmt.Sprint(assistKeys.kept)
		}
		last := func() string {
			if asked := assistWire.requests(); len(asked) > 0 {
				return asked[len(asked)-1]
			}
			return "nothing"
		}
		rules := func() string { return strings.Join(strings.Fields(t.s.session.Rules()), " ") }
		before := rules()
		const host = "generativelanguage.googleapis.com"

		t.inBar("Create Rules with AI…")
		t.expect("the entry", `return [!!`+dialog+`?.open && `+part("model")+`.options.length === 5, `+dialog+`?.open ? "the picker has " + `+part("model")+`.options.length + " entries" : "nothing opened"];`)
		// With a request written, only the key keeps Create Rules from being clicked.
		t.expect("choosing the service", write("checkAssistRequest", "text", "upper then _ai")+pick("google")+inside+`
			const groups = [...`+part("model")+`.querySelectorAll("optgroup")].map((g) => g.label).join(" | "), says = `+part("service-says")+`.textContent;
			return [groups === "On this computer | With a key of your own" && `+part("model")+`.selectedOptions[0].textContent === "Google AI Studio (needs a key)"
				&& !`+part("service")+`.hidden && says.includes("`+host+`") && says.includes("up to 20 names") && says.includes("without paying, within limits")
				&& says.includes("may be used to improve") && says.includes("password store")
				&& `+part("create")+`.disabled && `+part("key-save")+`.disabled && `+part("key")+`.type === "password" && !`+part("key-page")+`.hidden
				&& `+part("engine")+`.hidden && `+part("server")+`.hidden && `+part("key-forget")+`.hidden && `+part("note")+`.textContent === ""
				&& inside(`+part("service-says")+`) && inside(`+part("key")+`) && inside(`+part("key-save")+`) && `+dialog+`.scrollWidth <= `+dialog+`.clientWidth,
				"the groups: " + groups + "; " + `+seen+`];`)
		// A service bills its use: the dialog says so beside the model, and under the pointer what a request takes.
		notice, tip := part("charges"), part("charges-tip")
		t.expect("the notice beside the service", inside+`const n = `+notice+`, sign = getComputedStyle(n, "::before");
			return [!n.hidden && n.textContent === "Charges may apply" && inside(n) && `+tip+`.hidden && n.getAttribute("aria-expanded") === "false"
				&& /path/.test(sign.webkitMaskImage || sign.maskImage || "") && sign.width === "13px",
				"the notice is " + (n.hidden ? "hidden" : "shown") + " and says " + n.textContent + "; its sign is " + sign.width + " wide"];`)
		t.rests(notice, "mouseenter")
		t.expect("the pointer on the notice", `const says = [...`+tip+`.querySelectorAll("p")].map((p) => p.textContent), box = `+tip+`.getBoundingClientRect();
			return [!`+tip+`.hidden && says.length === 3 && says[0] === "Using Google AI Studio is likely to consume credits of your account."
				&& says[1].startsWith("Each request sends the app's own instructions, which list the rules a recipe can use, followed by what you typed and a few file names from the folder.") && says[1].endsWith("as a short JSON text.")
				&& /^One request takes about [\d,]+ tokens sent, [\d,]+ of them the app's own instructions, and about \d+ received\.$/.test(says[2])
				&& box.left >= 8 && box.right <= innerWidth - 8 && box.top >= 8 && box.bottom <= innerHeight - 8 && `+notice+`.getAttribute("aria-expanded") === "true",
				"it says: " + says.join(" / ") + "; at " + Math.round(box.left) + "," + Math.round(box.top) + " to " + Math.round(box.right) + "," + Math.round(box.bottom)];`)
		t.note("the notice says: %s", t.read(`[...`+tip+`.querySelectorAll("p")].map((p) => p.textContent).join(" / ")`))
		t.picture("assist-charges.png")
		t.rests(notice, "mouseleave")
		t.expect("the pointer off the notice", `return [`+tip+`.hidden && `+dialog+`.open, "its words are " + (`+tip+`.hidden ? "hidden" : "shown")];`)
		if asked := assistWire.requests(); len(asked) != 0 || keys() != "map[]" {
			t.fail("before a key was given the service was asked %v, and the keys are %s", asked, keys())
		}
		t.picture("assist-service.png")

		// The page for a key is asked of the browser: the check notes it, and none opens.
		t.click(t.at(part("key-page"), 0.5), 0)
		until("a click on Get a Key…", func() bool { return assistPages.last() == "https://aistudio.google.com/apikey" },
			func() string { return "the browser was asked for " + assistPages.asked() })

		// A key that the service refuses: it says so, and nothing is kept.
		t.click(t.at(part("key"), 0.5), 0)
		t.expect("a click in the key field", `return [document.activeElement === `+part("key")+`, "the cursor is in " + (document.activeElement.id || document.activeElement.tagName)];`)
		for _, ch := range "bad-key" {
			t.press(keyPress{string(ch), 0, 0}, 0)
		}
		t.expect("typing a key", `return [`+part("key")+`.value === "bad-key" && !`+part("key-save")+`.disabled, "the field holds " + `+part("key")+`.value.length + " characters; " + `+seen+`];`)
		t.press(keyReturn, 0)
		t.expect("Return with a key the service refuses", `return [`+part("problem")+`.textContent.startsWith("Google AI Studio did not accept the key.") && `+part("create")+`.disabled
			&& !`+part("key")+`.hidden && `+part("key-forget")+`.hidden, `+seen+`];`)
		if got := last(); !strings.HasPrefix(got, "GET https://"+host+"/v1beta/openai/models Bearer bad-key") || keys() != "map[]" {
			t.fail("the refused key: the service was asked %s, and the keys are %s", got, keys())
		}

		// The right one is kept, and from then on the dialog says where the names go.
		t.expect("clearing the field", write("checkAssistKeyClear", "key", "")+`return [`+part("key")+`.value === "" && `+part("key-save")+`.disabled, `+seen+`];`)
		for _, ch := range assistGoodKey {
			t.press(keyPress{string(ch), 0, 0}, 0)
		}
		t.expect("typing the right key", fmt.Sprintf(`return [`+part("key")+`.value === %q, "the field holds " + `+part("key")+`.value.length + " characters"];`, assistGoodKey))
		t.click(t.at(part("key-save"), 0.5), 0)
		t.expect("a click on Save Key", inside+`const note = `+part("note")+`.textContent;
			const wrong = Object.entries({
				"the picker": `+part("model")+`.selectedOptions[0].textContent === "Google AI Studio" && `+part("problem")+`.textContent === "",
				"the key field is gone": `+part("key")+`.hidden && `+part("key")+`.value === "" && `+part("key-save")+`.hidden && `+part("key-page")+`.hidden,
				"Forget Key shows": !`+part("key-forget")+`.hidden && inside(`+part("key-forget")+`),
				"where the key is": `+part("key-says")+`.textContent.includes("password store") && `+part("service-says")+`.hidden,
				"the field of the model": !`+part("engine")+`.hidden && `+part("engine-name")+`.value === "gemini-3.5-flash-lite" && inside(`+part("engine-name")+`),
				"the note": note.includes("up to 20 names are sent to `+host+`") && note.includes("may be used to improve"),
				"Create Rules can be clicked": !`+part("create")+`.disabled,
				"the dialog holds it all": `+dialog+`.scrollWidth <= `+dialog+`.clientWidth,
				"the key is not in the page": !document.body.innerHTML.includes("`+assistGoodKey+`"),
			}).filter(([, right]) => !right).map(([what]) => what);
			return [!wrong.length, "wrong: " + wrong.join(", ") + "; the model: " + `+part("engine-name")+`.value + "; the request: " + `+part("text")+`.value + "; " + `+seen+`];`)
		if keys() != "map[google:"+assistGoodKey+"]" {
			t.fail("after Save Key the keys are %s", keys())
		}
		t.picture("assist-service-ready.png")

		// The service answers the request.
		want := make([]string, len(names))
		for i, name := range names {
			ext := filepath.Ext(name)
			want[i] = name + ">" + strings.ToUpper(strings.TrimSuffix(name, ext)) + "_ai" + ext
		}
		asked := len(assistWire.requests())
		t.click(t.at(part("create"), 0.5), 0)
		t.expect("a click on Create Rules", fmt.Sprintf(`return [!`+part("preview")+`.hidden && `+proposed+` === %q, "proposed: " + `+proposed+` + "; " + `+seen+`];`, strings.Join(want, " ")))
		if got := assistWire.requests(); len(got) != asked+1 || !strings.HasPrefix(last(), "POST https://"+host+"/v1beta/openai/chat/completions Bearer "+assistGoodKey+" ") ||
			!strings.Contains(last(), names[0]) || !strings.Contains(last(), `"json_schema"`) || !strings.Contains(last(), "gemini-3.5-flash-lite") {
			t.fail("Create Rules made %d requests, the last one %.300s", len(got)-asked, last())
		}
		if now := rules(); now != before {
			t.fail("with the service's proposal on show the rules are %s, not %s", now, before)
		}
		t.disk("with the service's proposal on show", names)
		t.click(t.at(part("discard"), 0.5), 0)
		t.expect("a click on Discard", `return [`+part("preview")+`.hidden, `+seen+`];`)

		// The field for its model offers the few of the service's models that
		// write rules, its own first: not the one that speaks, the one that
		// turns text into numbers or the dated copy.
		t.expect("the models of the service", `once("checkAssistEngines", () => `+part("engine-name")+`.dispatchEvent(new Event("focus")));
			const offered = [...`+part("engines")+`.options].map((o) => o.value).join(" ");
			return [offered === "gemini-3.5-flash-lite gemini-3.5-pro", "offered: " + offered];`)

		t.click(t.at(part("key-forget"), 0.5), 0)
		t.expect("a click on Forget Key", `return [`+part("model")+`.selectedOptions[0].textContent === "Google AI Studio (needs a key)" && !`+part("key")+`.hidden
			&& `+part("key-forget")+`.hidden && `+part("create")+`.disabled && `+part("note")+`.textContent === "", `+seen+`];`)
		if keys() != "map[]" {
			t.fail("after Forget Key the keys are %s", keys())
		}

		// A server of the user's own: its address and its model, and plain HTTP only to this computer.
		t.expect("choosing Another server", pick("server")+inside+`
			return [`+part("model")+`.selectedOptions[0].textContent === "Another server (not set up)" && `+part("service-says")+`.textContent.includes("Ollama")
				&& !`+part("server")+`.hidden && !`+part("engine")+`.hidden && !`+part("key")+`.hidden && `+part("key")+`.placeholder === "Only if the server asks for one"
				&& `+part("key-save")+`.textContent === "Save" && `+part("key-save")+`.disabled && `+part("key-page")+`.hidden && `+part("create")+`.disabled
				&& inside(`+part("address")+`) && inside(`+part("engine-name")+`) && inside(`+part("key-save")+`), `+seen+` + "; the button: " + `+part("key-save")+`.textContent];`)
		t.expect("an address on the internet without HTTPS", write("checkAssistAddress", "address", "http://example.com/v1")+write("checkAssistEngine", "engine-name", "llama3")+
			`return [!`+part("key-save")+`.disabled, `+seen+`];`)
		t.click(t.at(part("key-save"), 0.5), 0)
		t.expect("a click on Save with that address", `return [`+part("problem")+`.textContent.startsWith("The address must start with https://") && `+part("create")+`.disabled, `+seen+`];`)
		t.expect("an address on this computer", write("checkAssistLocal", "address", "http://localhost:11434/v1")+`return [`+part("address")+`.value === "http://localhost:11434/v1", `+seen+`];`)
		asked = len(assistWire.requests())
		t.click(t.at(part("key-save"), 0.5), 0)
		t.expect("a click on Save", `return [`+part("model")+`.selectedOptions[0].textContent === "Another server" && `+part("problem")+`.textContent === ""
			&& `+part("note")+`.textContent.includes("are sent to localhost:11434") && `+part("address")+`.value === "http://localhost:11434/v1" && `+part("engine-name")+`.value === "llama3"
			&& !`+part("create")+`.disabled && `+notice+`.hidden, `+seen+` + "; the notice of charges is " + (`+notice+`.hidden ? "hidden" : "shown")];`) // a server on this computer bills nothing
		if got := assistWire.requests(); len(got) != asked {
			t.fail("setting the server asked it %v", got[asked:])
		}
		t.picture("assist-server.png")
		t.expect("an unsaved server address blocks requests", write("checkAssistUnsaved", "address", "https://other.example/v1")+
			`return [`+part("create")+`.disabled && !`+part("key-save")+`.disabled, `+seen+`];`)

		// A key that the other server refuses saves neither the key nor that server: the one that was saved stays.
		server := func() string {
			own := ai.Find(t.s.session.Models, "server").(ai.Keyed)
			return own.Base() + " " + own.Model()
		}
		asked = len(assistWire.requests())
		t.expect("a key for the other server", write("checkAssistOtherKey", "key", "bad-key")+`return [`+part("key")+`.value === "bad-key" && !`+part("key-save")+`.disabled, `+seen+`];`)
		t.click(t.at(part("key-save"), 0.5), 0)
		t.expect("a click on Save with a key the server refuses", `return [`+part("problem")+`.textContent.startsWith("Another server did not accept the key.")
			&& `+part("address")+`.value === "https://other.example/v1" && `+part("key")+`.value === "bad-key" && `+part("create")+`.disabled && !`+part("key-save")+`.disabled, `+seen+`];`)
		if got := assistWire.requests(); len(got) != asked+1 || !strings.HasPrefix(last(), "GET https://other.example/v1/models Bearer bad-key ") || keys() != "map[]" || server() != "http://localhost:11434/v1 llama3" {
			t.fail("the refused key: the server was asked %v, the keys are %s and the server that is saved is %s", got[asked:], keys(), server())
		}
		t.expect("the saved server typed again", write("checkAssistSavedAgain", "address", "http://localhost:11434/v1")+write("checkAssistNoKey", "key", "")+
			`return [!`+part("create")+`.disabled && `+part("note")+`.textContent.includes("are sent to localhost:11434"), `+seen+`];`)

		t.click(t.at(part("close"), 0.5), 0)
		t.expect("a click on Close", `return [!`+dialog+`.open, "it is still open"];`)
		if now := rules(); now != before {
			t.fail("after the dialog the rules are %s, not %s", now, before)
		}
		t.disk("after the dialog", names)
	})
}
