package gui

import (
	"embed"
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"unicode"

	"brr/core"
)

// The app speaks the language of the system, or one that is chosen:
// Language of the View menu. The words are English in the code and in the
// pages. Every text is a message, written where it is used: its id, its
// English words, and what it is, for whoever translates it.
//
//   - This package: say("session.places.home", "Home", "Name of …"), and
//     said(problem) for what the engine reports.
//   - The shell: tr, which is T of the session.
//   - The engine: a core.Message in each problem.
//   - Pages: data-i18n="id: what it is" on an element, and
//     t({ id, defaultMessage, description }) in a script. /locale.js hands
//     them the words of the language. See frontend/shell.js.
//   - The lists (actions, tokens, modes, themes, date formats): messages.go.
//
// The words of another language are in a file of its own, by the id of the
// message: locales/es.json, locales/pt-BR.json. What a file lacks stays
// English. Nothing is looked up by its English words.
//
//	"window.toolbar.up.tip": "Subir un nivel"
//
// locales/en.reference.json is for whoever translates: the English words
// of every message and what it is, by its id. It is written from the code
// ("mise run messages"). It is no catalogue: the app does not hold it, and
// English is said from the code.
//
// A new language is one more file and an entry in Languages. locale_test.go
// reads every message where it is written, and fails for a text that is no
// message, for an id that is two texts, and for a message a language lacks.

// One file for each language but English: its words for each message, by
// the message's id.
//
//go:embed locales/es.json locales/pt-BR.json
var localeFiles embed.FS

// translations holds, for each language but English, its words for each
// message, by the message's id.
var translations = func() map[string]map[string]string {
	all := map[string]map[string]string{}
	for _, language := range Languages[2:] {
		file := "locales/" + language.ID + ".json"
		of := map[string]string{}
		raw, err := localeFiles.ReadFile(file)
		if err == nil {
			err = json.Unmarshal(raw, &of)
		}
		if err != nil {
			panic(fmt.Sprintf("%s cannot be read: %v", file, err)) // a broken file is caught by the first test
		}
		all[language.ID] = of
	}
	return all
}()

// Words returns the words of a message in a language: the ones its
// catalogue has for the message's id, or the English ones the code has.
func Words(lang, id, text string) string {
	if out := translations[lang][id]; out != "" {
		return out
	}
	if translations[lang] != nil && worded(text) {
		untranslated.Store(lang+"\t"+id, true)
	}
	return text
}

const (
	// LanguageSystem follows the system and is not written down.
	LanguageSystem = ""
	// English is the language of the code: it has no catalogue.
	English = "en"
)

// Languages lists the languages as a menu shows them, each named in its
// own words.
var Languages = []Choice{{LanguageSystem, "System Default"}, {English, "English"}, {"es", "Español"}, {"pt-BR", "Português (Brasil)"}}

// untranslated collects the ids a catalogue was asked for and lacks.
var untranslated sync.Map

// worded reports whether a text has words to translate: "{error}" and
// "{file}: {error}" have none.
func worded(text string) bool {
	return strings.IndexFunc(valueName.ReplaceAllString(text, ""), unicode.IsLetter) >= 0
}

// valueName is a value in the words of a message: {name}.
var valueName = regexp.MustCompile(`\{\w+\}`)

// Untranslated lists the ids of the messages that were asked for in a
// language and are not in its catalogue. The checks read it.
func Untranslated(lang string) (texts []string) {
	untranslated.Range(func(key, _ any) bool {
		if of, text, _ := strings.Cut(key.(string), "\t"); of == lang {
			texts = append(texts, text)
		}
		return true
	})
	sort.Strings(texts)
	return texts
}

// spoken is the language the session speaks, for the code of this package
// that writes a text without the session at hand. A process runs one
// session; tests that start several do so one after the other.
var spoken atomic.Value

func speaking() string {
	lang, _ := spoken.Load().(string)
	return lang
}

// say returns a message in the language the session speaks. A message is
// written where it is said: its id, its English words, what it is (for
// whoever translates it), and then its values, as "name", value pairs for
// the {name} of the words.
//
//	say("session.folder.missing", "There is no folder {path}", "Error when …; {path} is the folder", "path", dir)
func say(id, text, about string, values ...any) string {
	return phrase(message(id, text, about), values...)
}

// said is what the engine reports, in the language the session speaks:
// the words that language has for the id of the engine's message, with the
// problem's values in them.
func said(p core.Problem) string {
	return p.In(wordsOf(speaking()))
}

// matchLanguage returns the language of the app that suits a tag of the
// system, such as "pt-BR", "pt_PT" or "en-GB": the one of the same
// language, whatever its region. It returns "" when there is none.
func matchLanguage(tag string) string {
	base := func(tag string) string {
		base, _, _ := strings.Cut(strings.ToLower(strings.ReplaceAll(tag, "_", "-")), "-")
		return base
	}
	for _, language := range Languages[1:] {
		if base(language.ID) == base(tag) {
			return language.ID
		}
	}
	return ""
}

// Language returns the language that is kept: LanguageSystem, or the tag
// of one of Languages.
func (a *App) Language() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.language()
}

// language is the language that is kept. A settings file may say anything.
func (a *App) language() string {
	for _, language := range Languages {
		if language.ID == a.settings.Language {
			return language.ID
		}
	}
	return LanguageSystem
}

// SetLanguage keeps a language for this run and the next ones, and reports
// whether there is such a language. The caller shows it.
func (a *App) SetLanguage(id string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	known := false
	for _, language := range Languages {
		known = known || language.ID == id
	}
	if !known {
		return false
	}
	if id != a.language() {
		a.settings.Language = id
		a.saveSettings()
		a.speak()
	}
	return true
}

// SetSystemLanguages tells the session which languages the system prefers,
// the first one first, as tags such as "pt-BR". The shell does, once.
func (a *App) SetSystemLanguages(tags []string) {
	a.mu.Lock()
	defer a.mu.Unlock()
	a.systemLanguages = tags
	a.speak()
}

// speak makes the session's language the one this package writes in.
func (a *App) speak() { spoken.Store(a.lang()) }

// Lang returns the language the app speaks now: the one that is kept, or
// the system's language. A system in a language the app does not have
// gets English, whatever else the system would rather read.
func (a *App) Lang() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.lang()
}

func (a *App) lang() string {
	if kept := a.language(); kept != LanguageSystem {
		return kept
	}
	return LanguageFor(a.systemLanguages)
}

// LanguageFor returns the language of the app for a system that prefers
// these languages, the first one first, as tags such as "pt-BR": the one
// that suits the first of them, or English.
func LanguageFor(tags []string) string {
	if len(tags) > 0 {
		if language := matchLanguage(tags[0]); language != "" {
			return language
		}
	}
	return English
}

// T returns a message in the language the app speaks: the shell's menus
// and dialogs are written with it, as this package's are with say.
func (a *App) T(id, text, about string, values ...any) string {
	return In(a.Lang(), message(id, text, about), values...)
}

// serveLocale serves /locale.js: the language the app speaks and its
// words for each message, by the message's id, for the scripts of a page.
// English has none: a message says its own words. It is never cached: a
// page loads again when the language changes.
func (a *App) serveLocale(w http.ResponseWriter, r *http.Request) {
	lang := a.Lang()
	words := translations[lang]
	if words == nil {
		words = map[string]string{}
	}
	body, _ := json.Marshal(struct {
		Lang     string            `json:"lang"`
		Messages map[string]string `json:"messages"`
	}{lang, words})
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	fmt.Fprintf(w, "window.brrLocale = %s;\n", body)
}
