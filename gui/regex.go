package gui

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"brr/ai"
	"brr/core"
	"brr/regexlib"
)

// The pattern editor: the dialog that the button beside a field for a
// regular expression opens. It tries a pattern on the names of the folder
// as the engine reads it, and offers three ways to a pattern: the library
// that the program holds (package regexlib), the libraries on the internet
// (regex_online.go), and a model, the one AI assist uses (assist.go).
//
// Nothing here changes a rule: the page writes the pattern into its field
// when the user takes it, as if it had been typed.

// maxTried caps the names the editor lists. Its counts cover them all.
const maxTried = 200

// maxFound caps the patterns a search of the library lists.
const maxFound = 60

// RegexState is what the editor needs when it opens.
type RegexState struct {
	// Patterns is how many patterns the library holds, from Sources.
	Patterns int               `json:"patterns"`
	Sources  []regexlib.Source `json:"sources"`
	// Online are the libraries on the internet: see regex_online.go.
	Online []OnlineLibrary `json:"online"`
}

// LibraryEntry is a pattern of a library, as the editor lists it.
type LibraryEntry struct {
	Title       string `json:"title"`
	Pattern     string `json:"pattern"`
	Description string `json:"description,omitempty"`
	// From names the collection it came from.
	From string `json:"from"`
}

// Tried is a pattern tried on the names of the folder: the selected
// items, or every item when none is selected.
type Tried struct {
	// Problem is what is wrong with the pattern, when the engine cannot
	// read it, or when it took too long on a name.
	Problem string `json:"problem,omitempty"`
	// Total is how many names the pattern was tried on, Found in how many
	// of them it finds something. Names lists them, the ones it finds
	// something in first.
	Total     int         `json:"total"`
	Found     int         `json:"found"`
	Names     []TriedName `json:"names"`
	Truncated bool        `json:"truncated,omitempty"`
	// Groups is how many capturing groups the pattern has.
	Groups int `json:"groups,omitempty"`
	// All says that nothing is selected, so every item was tried.
	All bool `json:"all,omitempty"`
}

// TriedName is a name as the pattern meets it: the part it is tried on,
// cut where it matches, and what stands before and after that part.
type TriedName struct {
	Before string       `json:"before,omitempty"`
	Pieces []core.Piece `json:"pieces"`
	After  string       `json:"after,omitempty"`
	Found  bool         `json:"found,omitempty"`
}

// WrittenPattern is the pattern a model wrote.
type WrittenPattern struct {
	Pattern string `json:"pattern"`
	// Says is what it finds, in the model's words.
	Says string `json:"says,omitempty"`
	// Attempts is 2 when the model's first answer went back to it.
	Attempts int    `json:"attempts"`
	Model    string `json:"model"`
}

func (a *App) regexState() RegexState {
	lib := regexlib.Load()
	return RegexState{Patterns: len(lib.Entries), Sources: lib.Sources, Online: a.onlineLibraries()}
}

// searchLibrary lists what the library holds for a search.
func searchLibrary(query string) map[string]any {
	lib := regexlib.Load()
	found, total := lib.Search(query, maxFound)
	entries := make([]LibraryEntry, len(found))
	for i, e := range found {
		entries[i] = LibraryEntry{Title: e.Title, Pattern: e.Pattern, Description: e.Description}
		if source, ok := lib.Source(e.Source); ok {
			entries[i].From = source.Name
		}
	}
	return map[string]any{"entries": entries, "total": total}
}

// targetOf reads the part of a name that a page says a pattern is for.
func targetOf(name string) core.Target {
	switch core.Target(name) {
	case core.TargetFull:
		return core.TargetFull
	case core.TargetExtension:
		return core.TargetExtension
	}
	return core.TargetName
}

// tryPattern tries a pattern on the names of the folder. An empty pattern
// lists them as they are.
func (a *App) tryPattern(pattern, target string, ignoreCase bool) Tried {
	a.scan(false)
	a.markSelected()
	out := Tried{Names: []TriedName{}, All: len(a.selected) == 0}
	var read *core.Pattern
	if pattern != "" {
		var problem *core.Problem
		if read, problem = core.ReadPattern(pattern, ignoreCase); problem != nil {
			out.Problem = said(*problem)
		}
	}
	var found, rest []TriedName
	for i := range a.input.Files {
		if !out.All && !a.input.Selected[i] {
			continue
		}
		file := &a.input.Files[i]
		out.Total++
		before, part, after := core.PartOf(file.Name, file.IsDir, targetOf(target))
		name := TriedName{Before: before, Pieces: []core.Piece{{Text: part}}, After: after}
		if read != nil && out.Problem == "" {
			pieces, err := read.Find(part)
			if err != nil {
				// It took too long, or failed: the other names are not tried.
				out.Problem = sentence(reasonOf(err))
			} else if len(pieces) > 0 {
				name.Pieces = pieces
				for _, piece := range pieces {
					name.Found = name.Found || piece.Match
				}
			}
		}
		if name.Found {
			out.Found++
			found = append(found, name)
		} else {
			rest = append(rest, name)
		}
	}
	if read != nil && out.Problem == "" {
		out.Groups = read.Groups()
	}
	if out.Problem != "" {
		// What was found before the pattern failed says nothing of the rest.
		out.Found = 0
		for i := range found {
			found[i].Found = false
			found[i].Pieces = []core.Piece{{Text: joined(found[i].Pieces)}}
		}
	}
	out.Names = append(found, rest...)
	if len(out.Names) > maxTried {
		out.Names, out.Truncated = out.Names[:maxTried], true
	}
	return out
}

func joined(pieces []core.Piece) string {
	var b strings.Builder
	for _, piece := range pieces {
		b.WriteString(piece.Text)
	}
	return b.String()
}

// reasonOf says why the engine failed, in the language the session speaks
// where the engine wrote its reason as a message.
func reasonOf(err error) string {
	var why *core.Phrase
	if errors.As(err, &why) {
		return phrase(why.Message, why.Values...)
	}
	return err.Error()
}

// patternUse reads what a page says a pattern is used for.
func patternUse(name string) ai.PatternUse {
	switch use := ai.PatternUse(name); use {
	case ai.UseOnlyIf, ai.UseWithin, ai.UseSplit:
		return use
	}
	return ai.UseReplace
}

// writePattern asks a model for a pattern. The session is unlocked while
// the model works.
func (a *App) writePattern(text, id, use, target string) (any, int) {
	model := ai.Find(a.models(), id)
	if model == nil {
		return fail("There is no model called " + id), http.StatusBadRequest
	}
	if strings.TrimSpace(text) == "" {
		return fail(say("session.regex.request.empty", "Say first what the pattern should find.", "Shown in the pattern editor when a pattern is asked of a model while the request field is empty.")), http.StatusBadRequest
	}
	a.scan(false)
	a.markSelected()
	names := a.sampleNames()
	if a.settings.Assist != id {
		a.settings.Assist = id // the model that both dialogs offer first next time
		a.saveSettings()
	}
	ctx, cancel := context.WithTimeout(context.Background(), assistTimeout)
	defer cancel()
	a.assist.mu.Lock()
	a.assist.stopRequest = cancel
	a.assist.mu.Unlock()

	var got *ai.WrittenPattern
	var err error
	var missing string
	a.unlocked(func() {
		if status := model.Status(); status.State != ai.Ready {
			missing = notReady(status)
			return
		}
		got, err = ai.WritePattern(ctx, model, ai.PatternRequest{Text: text, Names: names, Use: patternUse(use), Target: targetOf(target)})
	})
	var refused *ai.Refused
	var failed *ai.Failed
	switch {
	case missing != "":
		return fail(missing), http.StatusConflict
	case errors.Is(err, context.Canceled):
		return fail(say("session.assist.stopped", "Stopped.", "Shown in the AI dialog after the Stop button ends the model's work before it answers.")), http.StatusConflict
	case errors.Is(err, context.DeadlineExceeded):
		return fail(say("session.assist.model.timeout", "The model took too long to answer.", "Shown in the AI dialog when the model has not answered within three minutes.")), http.StatusGatewayTimeout
	case errors.As(err, &refused):
		return fail(patternRefused(refused) + " " + say("session.assist.refused.advice", "Say it another way, or try another model.", "Advice in the AI dialog, added after the reason why the model's answer was refused; “it” is the user's request.")), http.StatusUnprocessableEntity
	case errors.As(err, &failed):
		return fail(whyNot(err)), http.StatusBadGateway
	case err != nil:
		return fail(err.Error()), http.StatusBadGateway
	}
	return WrittenPattern{Pattern: got.Pattern, Says: got.Says, Attempts: got.Attempts, Model: named(model.Info().Name)}, 0
}

// patternRefused says why a model's answer was no pattern.
func patternRefused(refused *ai.Refused) string {
	if len(refused.Problems) > 0 && refused.Problems[0].ID != "" {
		// The engine's own words for a pattern it cannot read.
		return say("session.regex.answer.unreadable", "The model wrote a pattern that cannot be used: {problem}.", "Shown in the pattern editor when the pattern a model wrote cannot be read; {problem} is what is wrong with it, in the app's language, without a full stop.", "problem", strings.TrimSuffix(said(refused.Problems[0]), "."))
	}
	return say("session.regex.answer.unusable", "The model's answer held no pattern.", "Shown in the pattern editor when what a model answered is not a pattern at all.")
}

func (a *App) regexRoutes(mux *http.ServeMux) {
	a.onlineRoutes(mux)
	// The library is the program's own: it waits for nothing.
	mux.HandleFunc("GET /api/regex", func(w http.ResponseWriter, r *http.Request) { reply(w, a.regexState(), 0) })
	mux.HandleFunc("GET /api/regex/library", func(w http.ResponseWriter, r *http.Request) {
		reply(w, searchLibrary(r.URL.Query().Get("q")), 0)
	})
	post(mux, "/api/regex/try", a, func(in struct {
		Pattern    string `json:"pattern"`
		Target     string `json:"target"`
		IgnoreCase bool   `json:"ignore_case"`
	}) (any, int) {
		return a.tryPattern(in.Pattern, in.Target, in.IgnoreCase), 0
	})
	post(mux, "/api/regex/suggest", a, func(in struct {
		Text   string `json:"text"`
		Model  string `json:"model"`
		Use    string `json:"use"`
		Target string `json:"target"`
	}) (any, int) {
		return a.writePattern(in.Text, in.Model, in.Use, in.Target)
	})
}
