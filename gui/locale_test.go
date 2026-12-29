package gui

import (
	"bytes"
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"html"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"brr/core"
)

// The messages of the app, found where the code writes them: the English
// catalogue is made from them, and the catalogue of each language is
// checked against it. A text that is no message fails here, and not in
// front of someone who reads another language.
//
// locales/en.reference.json is written again by
//
//	BRR_MESSAGES=write go test ./gui/ -run TestTheEnglishCatalogueIsCurrent
//
// which is what "mise run messages" does.

var (
	pageComment = regexp.MustCompile(`(?s)<!--.*?-->`)
	pageCode    = regexp.MustCompile(`(?s)<(script|style)\b.*?</(script|style)>`)
	pageTag     = regexp.MustCompile(`<(?:[^>"']|"[^"]*"|'[^']*')*>`)
	tagName     = regexp.MustCompile(`^<(/?)([a-zA-Z][a-zA-Z0-9-]*)`)
	tagAttr     = regexp.MustCompile(`\s([a-zA-Z][a-zA-Z0-9-]*)="([^"]*)"`)
	// Elements that hold nothing, so that no text is written in them.
	emptyTags = map[string]bool{"area": true, "base": true, "br": true, "col": true, "embed": true, "hr": true, "img": true,
		"input": true, "link": true, "meta": true, "source": true, "track": true, "wbr": true}
	// Elements that end where the next of their kind starts.
	endsItself = map[string]bool{"option": true, "li": true, "tr": true, "td": true, "th": true, "dt": true, "dd": true}
	// What a page says outside its text.
	saidAttributes = []string{"title", "placeholder", "aria-label", "alt"}

	// An id: parts in lower case, joined by dots.
	messageID = regexp.MustCompile(`^[a-z][a-z0-9_]*(\.[a-z0-9_]+)+$`)
	// What data-i18n holds: the id, a colon, and what the text is.
	idAndAbout = regexp.MustCompile(`^(\S+): (.+)$`)

	quoted = `"((?:[^"\\]|\\.)*)"`
	// A message in a script: { id: "…", defaultMessage: "…", description: "…" }.
	descriptor    = regexp.MustCompile(`\{\s*id:\s*` + quoted + `,\s*defaultMessage:\s*` + quoted + `,\s*description:\s*` + quoted + `,?\s*\}`)
	descriptorKey = regexp.MustCompile(`\bdefaultMessage:`)
	scriptComment = regexp.MustCompile(`(?m)^\s*(//|/\*|\*).*$`)
	// A text that is handed to t, label or plural as it is, without an id.
	bareText = regexp.MustCompile("\\b(?:t|label)\\(\\s*[\"'`]|\\bplural\\(\\s*[^,()]+,\\s*[\"'`]")

	slot = regexp.MustCompile(`\{\w+\}`)
)

// foundMessage is a message and where the code writes it.
type foundMessage struct {
	Message
	where string
	// names are the values a call gives the message, when it gives them
	// by name there; given says whether the place can give values at all.
	names []string
	given bool
}

func read(t *testing.T, file string) string {
	t.Helper()
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// goFiles lists the Go files of a folder, tests left out.
func goFiles(t *testing.T, dir string) []string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(dir, "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no Go files in %s: %v", dir, err)
	}
	return slices.DeleteFunc(files, func(file string) bool { return strings.HasSuffix(file, "_test.go") })
}

func lettered(text string) bool { return strings.IndexFunc(text, unicode.IsLetter) >= 0 }

// blank keeps the lines of what a pattern finds and nothing else, so that
// what follows stays on its line.
func blank(pattern *regexp.Regexp, text string) string {
	return pattern.ReplaceAllStringFunc(text, func(found string) string { return strings.Repeat("\n", strings.Count(found, "\n")) })
}

// pageMessages reads the messages of a page: the text of each element that
// names one with data-i18n, and what its title, placeholder, aria-label
// and alt say, named by data-i18n-title and so on. A text with letters
// that names no message is an error, unless it stands under
// translate="no".
func pageMessages(t *testing.T, file string) []foundMessage {
	t.Helper()
	page := blank(pageCode, blank(pageComment, read(t, file)))
	var all []foundMessage
	line := func(at int) string { return file + ":" + strconv.Itoa(1+strings.Count(page[:at], "\n")) }
	message := func(where, value, text string) {
		parts := idAndAbout.FindStringSubmatch(value)
		if parts == nil {
			t.Errorf("%s: %q is not an id, a colon, a space and what the text is", where, value)
			return
		}
		all = append(all, foundMessage{Message: Message{ID: parts[1], Text: text, About: parts[2]}, where: where})
	}
	type element struct {
		name, where, message string
		named                bool
		silent               bool     // under translate="no"
		texts                []string // its own texts that have letters
	}
	var open []*element // the elements a text is in, the innermost last
	end := func(e *element) {
		switch {
		case e.silent:
		case e.named && len(e.texts) != 1:
			t.Errorf("%s: <%s data-i18n> has %d texts of its own (%q); it names the message of exactly one", e.where, e.name, len(e.texts), e.texts)
		case e.named:
			message(e.where, e.message, e.texts[0])
		case len(e.texts) > 0:
			t.Errorf("%s: <%s> holds the text %q and names no message for it: give it data-i18n=\"id: what the text is\"", e.where, e.name, e.texts)
		}
	}
	text := func(from, to int) {
		words := strings.Join(strings.Fields(html.UnescapeString(page[from:to])), " ")
		if !lettered(words) {
			return
		}
		if len(open) == 0 {
			t.Errorf("%s: the text %q is in no element", line(from), words)
			return
		}
		open[len(open)-1].texts = append(open[len(open)-1].texts, words)
	}
	at := 0
	for _, place := range pageTag.FindAllStringIndex(page, -1) {
		text(at, place[0])
		at = place[1]
		tag := page[place[0]:place[1]]
		found := tagName.FindStringSubmatch(tag)
		if found == nil {
			continue // <!doctype html>
		}
		name := strings.ToLower(found[2])
		if found[1] == "/" {
			for i := len(open) - 1; i >= 0; i-- {
				if open[i].name == name {
					for _, e := range open[i:] {
						end(e)
					}
					open = open[:i]
					break
				}
			}
			continue
		}
		if endsItself[name] && len(open) > 0 && open[len(open)-1].name == name {
			end(open[len(open)-1])
			open = open[:len(open)-1]
		}
		attrs := map[string]string{}
		for _, attr := range tagAttr.FindAllStringSubmatch(tag, -1) {
			attrs[strings.ToLower(attr[1])] = html.UnescapeString(attr[2])
		}
		where := line(place[0])
		silent := attrs["translate"] == "no" || len(open) > 0 && open[len(open)-1].silent
		for attr := range attrs {
			if strings.HasPrefix(attr, "data-context") {
				t.Errorf("%s: <%s %s>: a message is named by its id, in data-i18n", where, name, attr)
			}
		}
		for _, attr := range saidAttributes {
			said, id := attrs[attr], attrs["data-i18n-"+attr]
			switch {
			case silent:
			case lettered(said) && id == "":
				t.Errorf("%s: <%s %s=%q> names no message: give it data-i18n-%s=\"id: what the text is\"", where, name, attr, said, attr)
			case id != "" && !lettered(said):
				t.Errorf("%s: <%s data-i18n-%s> has no %s to name", where, name, attr, attr)
			case id != "":
				message(where, id, said)
			}
		}
		_, isNamed := attrs["data-i18n"]
		e := &element{name: name, where: where, message: attrs["data-i18n"], named: isNamed, silent: silent}
		if emptyTags[name] || strings.HasSuffix(tag, "/>") {
			end(e)
			continue
		}
		open = append(open, e)
	}
	text(at, len(page))
	for _, e := range open {
		end(e)
	}
	return all
}

// scriptMessages reads the messages of a script: each object written as
// { id: "…", defaultMessage: "…", description: "…" }, which is what t,
// label and plural take.
func scriptMessages(t *testing.T, file string) []foundMessage {
	t.Helper()
	code := blank(scriptComment, read(t, file))
	line := func(at int) string { return file + ":" + strconv.Itoa(1+strings.Count(code[:at], "\n")) }
	var all []foundMessage
	for _, found := range descriptor.FindAllStringSubmatchIndex(code, -1) {
		var fields [3]string
		for i := range fields {
			text, err := strconv.Unquote(`"` + code[found[2+2*i]:found[3+2*i]] + `"`)
			if err != nil {
				t.Errorf("%s: %s cannot be read: %v", line(found[0]), code[found[2+2*i]:found[3+2*i]], err)
			}
			fields[i] = text
		}
		all = append(all, foundMessage{Message: Message{ID: fields[0], Text: fields[1], About: fields[2]}, where: line(found[0])})
	}
	if keys := len(descriptorKey.FindAllString(code, -1)); keys != len(all) {
		t.Errorf("%s: %d of %d messages are not written as { id: \"…\", defaultMessage: \"…\", description: \"…\" }, in that order and in double quotes",
			file, keys-len(all), keys)
	}
	for _, found := range bareText.FindAllStringIndex(code, -1) {
		t.Errorf("%s: a text is given as it is; write it as a message: { id, defaultMessage, description }", line(found[0]))
	}
	if !strings.HasSuffix(file, "shell.js") { // which reads them
		for _, attribute := range []string{"data-i18n", "data-context"} {
			if at := strings.Index(code, attribute); at >= 0 {
				t.Errorf("%s: %s in a script's markup; a script writes its texts with t", line(at), attribute)
			}
		}
	}
	return all
}

// textOf reads a text written between double quotes or backquotes.
func textOf(node ast.Expr) (string, bool) {
	text, ok := node.(*ast.BasicLit)
	if !ok || text.Kind != token.STRING {
		return "", false
	}
	out, err := strconv.Unquote(text.Value)
	return out, err == nil
}

// valueNames reads the names of the values that follow a message in a
// call: "name", value, "name", value. It reports false when a name is not
// written there.
func valueNames(args []ast.Expr) ([]string, bool) {
	var names []string
	for i := 0; i < len(args); i += 2 {
		name, ok := textOf(args[i])
		if !ok || i+1 >= len(args) {
			return nil, false
		}
		names = append(names, name)
	}
	return names, true
}

// goMessages reads the messages of the Go files of a folder. In this
// package and in the shell a message is the first three arguments of say,
// tr or T: its id, its words and what it is. In the engine it is a
// Message{…}. Both are written out where they are said, so that they can
// be read here.
func goMessages(t *testing.T, dir string) []foundMessage {
	t.Helper()
	var all []foundMessage
	files := token.NewFileSet()
	for _, file := range goFiles(t, dir) {
		tree, err := parser.ParseFile(files, file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(tree, func(n ast.Node) bool {
			call, ok := n.(*ast.CallExpr)
			if !ok {
				return true
			}
			where := files.Position(call.Pos()).String()
			name := ""
			switch fn := call.Fun.(type) {
			case *ast.Ident:
				name = fn.Name
			case *ast.SelectorExpr:
				name = "." + fn.Sel.Name
			}
			if name == "say" || name == "tr" || name == ".T" {
				if heldElsewhere(call.Args) {
					return true // a message of a list, written where the list is: see listMessages
				}
				var fields [3]string
				written3 := len(call.Args) >= 3
				for i := 0; written3 && i < 3; i++ {
					fields[i], written3 = textOf(call.Args[i])
				}
				if !written3 {
					t.Errorf("%s: %s takes a message written out: its id, its words and what it is, each between quotes", where, strings.TrimPrefix(name, "."))
					return true
				}
				names, given := valueNames(call.Args[3:])
				if !given {
					t.Errorf("%s: after the message come its values, as \"name\", value", where)
				}
				all = append(all, foundMessage{Message: Message{ID: fields[0], Text: fields[1], About: fields[2]}, where: where, names: names, given: true})
				return true
			}
			// The engine: a Message{…} among the arguments, then its values.
			for i, arg := range call.Args {
				m, ok := engineMessage(t, files, arg)
				if !ok {
					continue
				}
				names, given := valueNames(call.Args[i+1:])
				if !given {
					t.Errorf("%s: after the message come its values, as \"name\", value", where)
				}
				m.names, m.given = names, true
				all = append(all, m)
			}
			return true
		})
		// A Message{…} that is no argument of a call: one kept in a variable.
		inCalls := map[token.Pos]bool{}
		ast.Inspect(tree, func(n ast.Node) bool {
			if call, ok := n.(*ast.CallExpr); ok {
				for _, arg := range call.Args {
					inCalls[arg.Pos()] = true
				}
			}
			return true
		})
		ast.Inspect(tree, func(n ast.Node) bool {
			if node, ok := n.(ast.Expr); ok && !inCalls[node.Pos()] {
				if m, ok := engineMessage(t, files, node); ok {
					all = append(all, m)
				}
			}
			return true
		})
	}
	return all
}

// heldElsewhere reports whether the arguments of a call are the three parts of a
// message that something else holds: m.ID, m.Text, m.About.
func heldElsewhere(args []ast.Expr) bool {
	if len(args) != 3 {
		return false
	}
	for i, part := range []string{"ID", "Text", "About"} {
		if field, ok := args[i].(*ast.SelectorExpr); !ok || field.Sel.Name != part {
			return false
		}
	}
	return true
}

// engineMessage reads a Message{"id", "words", "what it is"} of the engine.
func engineMessage(t *testing.T, files *token.FileSet, node ast.Expr) (foundMessage, bool) {
	t.Helper()
	made, ok := node.(*ast.CompositeLit)
	if !ok {
		return foundMessage{}, false
	}
	if kind, ok := made.Type.(*ast.Ident); !ok || kind.Name != "Message" {
		return foundMessage{}, false
	}
	where := files.Position(made.Pos()).String()
	var fields [3]string
	keys := map[string]int{"ID": 0, "Text": 1, "About": 2}
	for i, element := range made.Elts {
		at, value := i, element
		if pair, ok := element.(*ast.KeyValueExpr); ok {
			key, _ := pair.Key.(*ast.Ident)
			if key == nil {
				return foundMessage{}, false
			}
			at, value = keys[key.Name], pair.Value
		}
		text, ok := textOf(value)
		if !ok || at > 2 {
			if value == element && len(made.Elts) == 3 {
				t.Errorf("%s: a Message is written out: its id, its words and what it is, each between quotes", where)
			}
			return foundMessage{}, false // one that is put together from its parts, as those of the session's lists are
		}
		fields[at] = text
	}
	if len(made.Elts) != 3 {
		return foundMessage{}, false
	}
	return foundMessage{Message: Message{ID: fields[0], Text: fields[1], About: fields[2]}, where: where}, true
}

// appMessages finds every message of the app, by its id.
func appMessages(t *testing.T) map[string]foundMessage {
	t.Helper()
	var all []foundMessage

	pages, _ := filepath.Glob("frontend/modes/*/index.html")
	if len(pages) < 2 {
		t.Fatalf("found %d pages", len(pages))
	}
	for _, page := range pages {
		all = append(all, pageMessages(t, page)...)
	}
	scripts, _ := filepath.Glob("frontend/*.js")
	more, _ := filepath.Glob("frontend/modes/*/*.js")
	for _, script := range append(scripts, more...) {
		all = append(all, scriptMessages(t, script)...)
	}
	for _, dir := range []string{".", "../cmd/brr-gui", "../core"} {
		found := goMessages(t, dir)
		if len(found) < 40 {
			t.Errorf("found only %d messages in %s", len(found), dir)
		}
		for _, m := range found {
			// A problem of the engine, or a reason that one of them names.
			if engine := strings.HasPrefix(m.ID, "problem.") || strings.HasPrefix(m.ID, "reason."); engine != (dir == "../core") {
				t.Errorf("%s: the id %q: the ids of the engine's messages, and only those, start with problem. or reason.", m.where, m.ID)
			}
		}
		all = append(all, found...)
	}
	for _, m := range listMessages() {
		all = append(all, foundMessage{Message: m, where: "a list of the app (gui/messages.go)"})
	}

	byID := map[string]foundMessage{}
	for _, m := range all {
		switch {
		case !messageID.MatchString(m.ID):
			t.Errorf("%s: %q is no id: parts in lower case letters, digits and _, joined by dots", m.where, m.ID)
		case m.Text == "":
			t.Errorf("%s: %s has no words", m.where, m.ID)
		case len(strings.Fields(m.About)) < 3 || strings.TrimSpace(m.About) != m.About:
			t.Errorf("%s: %s does not say what it is: %q", m.where, m.ID, m.About)
		}
		if m.given {
			want, got := sorted(slices.Compact(sorted(slot.FindAllString(m.Text, -1)))), []string{}
			for _, name := range m.names {
				got = append(got, "{"+name+"}")
			}
			if got = sorted(got); !slices.Equal(want, got) {
				t.Errorf("%s: %s names %v in its words and is given %v", m.where, m.ID, want, got)
			}
		}
		if first, twice := byID[m.ID]; twice && first.Message != m.Message {
			t.Errorf("%s: the id %s is another message at %s:\n%q (%s)\n%q (%s)\nan id is one text and one explanation",
				m.where, m.ID, first.where, m.Text, m.About, first.Text, first.About)
		}
		byID[m.ID] = m
	}
	if len(byID) < 900 {
		t.Errorf("found only %d messages", len(byID))
	}
	return byID
}

// Every text of the app is a message with an id of its own and a line that
// says what it is, written where the text is used.
func TestEveryTextIsAMessage(t *testing.T) {
	appMessages(t)
}

// englishCatalogue writes the messages as locales/en.reference.json has
// them.
func englishCatalogue(t *testing.T, all map[string]foundMessage) []byte {
	t.Helper()
	type entry struct {
		DefaultMessage string `json:"defaultMessage"`
		Description    string `json:"description"`
	}
	entries := map[string]entry{}
	for id, m := range all {
		entries[id] = entry{m.Text, m.About}
	}
	var out bytes.Buffer
	file := json.NewEncoder(&out)
	file.SetEscapeHTML(false)
	file.SetIndent("", "  ")
	if err := file.Encode(entries); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// locales/en.reference.json is the messages of the code, for whoever
// translates them: the words of each and what it is, by its id. It is made
// from the code, never written by hand, and the app does not load it.
func TestTheEnglishCatalogueIsCurrent(t *testing.T) {
	want := englishCatalogue(t, appMessages(t))
	if t.Failed() {
		return
	}
	const file = "locales/en.reference.json"
	if os.Getenv("BRR_MESSAGES") == "write" {
		if err := os.WriteFile(file, want, 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	if got, _ := os.ReadFile(file); !bytes.Equal(got, want) {
		t.Errorf("%s is not what the code says; write it again with: mise run messages", file)
	}
}

// Each language but English has a file of its own, locales/<tag>.json: its
// words for each message, by the message's id. It has every message that
// has words, no other, and keeps what a message names.
func TestEveryLanguageHasEveryMessage(t *testing.T) {
	all := appMessages(t)
	if len(translations) != len(Languages[2:]) {
		t.Fatalf("%d catalogues for %d languages besides English", len(translations), len(Languages[2:]))
	}
	for _, language := range Languages[2:] {
		words := translations[language.ID]
		var missing, stale []string
		for id, m := range all {
			said := words[id]
			if said == "" {
				if worded(m.Text) {
					missing = append(missing, fmt.Sprintf("%s: %q (%s)", id, m.Text, m.where))
				}
				continue
			}
			if a, b := sorted(slot.FindAllString(m.Text, -1)), sorted(slot.FindAllString(said, -1)); !slices.Equal(a, b) {
				t.Errorf("%s: %s names %v and its translation %q names %v", language.ID, id, a, said, b)
			}
			if strings.TrimSpace(said) != said {
				t.Errorf("%s: the translation of %s starts or ends with a space", language.ID, id)
			}
			// A script writes a message into its markup as it is.
			for _, sign := range []string{"<", ">", "&", `"`} {
				if strings.Contains(said, sign) && !strings.Contains(m.Text, sign) {
					t.Errorf("%s: the translation of %s holds %s, which its English words do not: in a page's markup it would be read as markup", language.ID, id, sign)
				}
			}
		}
		for id := range words {
			if _, ok := all[id]; !ok {
				stale = append(stale, id)
			}
		}
		sort.Strings(missing)
		sort.Strings(stale)
		if len(missing) > 0 {
			t.Errorf("locales/%s.json lacks %d messages:\n%s", language.ID, len(missing), strings.Join(missing, "\n"))
		}
		if len(stale) > 0 {
			t.Errorf("locales/%s.json has %d ids that are no message of the app:\n%s", language.ID, len(stale), strings.Join(stale, "\n"))
		}
	}
}

func sorted(list []string) []string {
	sort.Strings(list)
	return list
}

func TestTheSystemsLanguageIsFollowedUntilOneIsChosen(t *testing.T) {
	t.Cleanup(func() { spoken.Store(English) })
	for tag, want := range map[string]string{
		"pt-BR": "pt-BR", "pt_PT": "pt-BR", "pt": "pt-BR", "es-MX": "es", "es": "es", "en-GB": "en", "en": "en",
		"fr-FR": "", "": "", "ptx": "",
	} {
		if got := matchLanguage(tag); got != want {
			t.Errorf("matchLanguage(%q) = %q, want %q", tag, got, want)
		}
	}

	app, _, _, stateDir := session(t, "a.txt")
	speaks := func(want, why string) {
		t.Helper()
		if got := app.Lang(); got != want {
			t.Errorf("the app speaks %q, want %q: %s", got, want, why)
		}
	}
	speaks("en", "nothing is known of the system")
	app.SetSystemLanguages([]string{"pt-BR", "en-US"})
	speaks("pt-BR", "the system's first language is Portuguese")
	app.SetSystemLanguages([]string{"es-419", "pt-BR"})
	speaks("es", "the system's first language is Spanish")
	// A system in a language the app does not have gets English, whatever
	// comes second.
	app.SetSystemLanguages([]string{"fr-FR", "pt-BR"})
	speaks("en", "the system's first language is French")

	if app.SetLanguage("tlh") {
		t.Error("a language the app does not have was taken")
	}
	if !app.SetLanguage("pt-BR") || app.Language() != "pt-BR" {
		t.Fatalf("Português was not kept: %q", app.Language())
	}
	speaks("pt-BR", "it was chosen")
	if again := New(stateDir); again.Language() != "pt-BR" || again.Lang() != "pt-BR" {
		t.Errorf("the next run speaks %q (kept %q), want pt-BR", again.Lang(), again.Language())
	}
	if !app.SetLanguage(English) {
		t.Fatal("English was refused")
	}
	speaks("en", "English was chosen, on a system in French")
	app.SetSystemLanguages([]string{"es-ES"})
	speaks("en", "English was chosen, on a system in Spanish")
	if !app.SetLanguage(LanguageSystem) {
		t.Fatal("System Default was refused")
	}
	speaks("es", "the system is followed again")
	if again := New(stateDir); again.Language() != LanguageSystem {
		t.Errorf("the next run keeps %q, want the system's", again.Language())
	}
}

func TestThePagesAndTheRepliesAreInTheLanguage(t *testing.T) {
	t.Cleanup(func() { spoken.Store(English) })
	app, handler, _, _ := session(t, "a.txt")
	get := func(path string) string {
		t.Helper()
		answer := httptest.NewRecorder()
		handler.ServeHTTP(answer, httptest.NewRequest(http.MethodGet, path, nil))
		if answer.Code != http.StatusOK {
			t.Fatalf("GET %s: %d", path, answer.Code)
		}
		return answer.Body.String()
	}
	modes := func() string {
		var state struct {
			Modes []Mode `json:"modes"`
		}
		if err := json.Unmarshal([]byte(get("/api/state")), &state); err != nil {
			t.Fatal(err)
		}
		titles := []string{}
		for _, mode := range state.Modes {
			titles = append(titles, mode.Title)
		}
		return strings.Join(titles, ", ")
	}

	if script := get("/locale.js"); !strings.HasPrefix(script, `window.brrLocale = {"lang":"en","messages":{}}`) {
		t.Errorf("in English /locale.js is %.80q", script)
	}
	if got := modes(); got != "Classic, Recipe" {
		t.Errorf("in English the modes are %q", got)
	}

	for _, language := range Languages[2:] {
		app.SetLanguage(language.ID)
		script := get("/locale.js")
		if !strings.HasPrefix(script, `window.brrLocale = {"lang":"`+language.ID+`","messages":{`) {
			t.Errorf("%s: /locale.js is %.80q", language.ID, script)
		}
		if got := modes(); got == "Classic, Recipe" || strings.Count(got, ", ") != 1 {
			t.Errorf("%s: the modes are %q", language.ID, got)
		}
		// What the engine reports is said in the language too, with what
		// it names left as it is.
		problems := core.CheckName("CON", core.NameRules{Windows: true})
		if len(problems) == 0 {
			t.Fatal("the engine took a name that Windows keeps for itself")
		}
		english := problems[0].Message
		if got := said(problems[0]); got == english || !strings.Contains(got, "CON") {
			t.Errorf("%s: %q is said as %q", language.ID, english, got)
		}
		// So is a reason that a problem names: it is a message of its own.
		problems = core.CheckName("a\x01b", core.NameRules{Windows: true})
		if len(problems) == 0 {
			t.Fatal("the engine took a name with a control character in it")
		}
		reason := translations[language.ID]["reason.name.control_char"]
		if got := said(problems[0]); reason == "" || !strings.Contains(got, reason) || strings.Contains(got, "a control character") {
			t.Errorf("%s: %q is said as %q", language.ID, problems[0].Message, got)
		}
	}
	app.SetLanguage(English)
	if lacking := append(Untranslated("pt-BR"), Untranslated("es")...); len(lacking) > 0 {
		t.Errorf("texts were asked for that a catalogue lacks: %q", lacking)
	}
}
