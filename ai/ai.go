// Package ai turns a request in plain language into a chain of actions,
// with the help of a language model: one on this computer or, with the
// user's own key, one on the internet.
//
// The model is one more front end. It writes a chain in the protocol, the
// engine checks it as it checks any other, and the result is only ever
// shown as a preview: nothing here renames a file.
//
// The package is optional. The engine does not know it; the window and
// the command line use it.
package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"brr/core"
)

// Provider is one model that can answer a prompt: the system's own model,
// one that runs in a helper program, or a service on the internet. The
// picker lists providers.
type Provider interface {
	Info() Info
	// Status says whether the model can be used now. It is asked each time
	// the picker is shown, so it must be quick.
	Status() Status
	// Install downloads what the model needs and checks it. It is only
	// called after the user agreed to the download that Status describes.
	Install(ctx context.Context, progress func(done, total int64)) error
	// Complete returns the model's answer to a prompt: text that holds
	// one JSON value in the shape of the prompt's schema.
	Complete(ctx context.Context, prompt Prompt) (string, error)
}

// Kept is a provider with files of its own on this computer once it is
// installed: a model that was downloaded. The window offers to delete it.
type Kept interface {
	// Kept is how many bytes of the model are on this computer: 0 when
	// there is nothing to delete.
	Kept() int64
	// Remove deletes them. The model needs its download again after that.
	Remove() error
}

// Info names a provider.
type Info struct {
	// ID is kept in the settings: "apple", "llama:qwen3-1.7b".
	ID string `json:"id"`
	// Name is what the picker shows: the model's own name.
	Name string `json:"name"`
	// Note says in a few words where the model runs and what it costs.
	Note string `json:"note"`
	// Local models read the request and the sample names on this
	// computer. A remote one sends them away, so it must ask first (D22).
	Local bool `json:"local"`
	// Full is a model that reads a long prompt well, as the large model of
	// a service does: it gets the full prompt (prompt.go), not the short
	// one that the small models are measured with.
	Full bool `json:"-"`
}

// State is whether a provider can be used.
type State string

const (
	Ready         State = "ready"
	NeedsDownload State = "needs_download"
	// NeedsKey is a service on the internet that has no key yet.
	NeedsKey    State = "needs_key"
	Unavailable State = "unavailable"
)

// Status is the state of a provider, and what stands between it and Ready.
type Status struct {
	State State `json:"state"`
	// Why says why the model cannot be used, in words for the user.
	Why string `json:"why,omitempty"`
	// Fix says what the user can do about it. A model with one is listed,
	// though it cannot be used yet; one without is not offered.
	Fix string `json:"fix,omitempty"`
	// Download is what Install would fetch.
	Download *Download `json:"download,omitempty"`
}

// Download is what a provider fetches before its first use.
type Download struct {
	Bytes int64  `json:"bytes"`
	Files []File `json:"files"`
}

// Prompt is what a model is asked.
type Prompt struct {
	// Messages are the turns so far: the instructions first ("system"),
	// then requests ("user") and answers ("assistant") in turn.
	Messages []Message
	// Schema is the JSON Schema of the answer. A provider that can hold
	// its model to a schema does.
	Schema []byte
	// Strict is the same schema in the form that the services on the
	// internet take: every attribute is given, and one that a chain would
	// leave out is null.
	Strict []byte
	// MaxTokens bounds the answer.
	MaxTokens int
	// Name is what the answer is called where a service wants a name for
	// its schema: "rename_actions" when empty.
	Name string
}

// Message is one turn of a prompt.
type Message struct {
	Role    string
	Content string
}

// Request is what the user asked for.
type Request struct {
	// Text is the request, in plain language.
	Text string
	// Names are a few names of the items the rules are for. The model
	// sees them (D22); MaxNames of them at most.
	Names []string
}

// Suggestion is a chain that a model wrote and the engine accepted.
type Suggestion struct {
	Chain *core.Protocol
	// Attempts is 2 when the first answer was sent back: with its errors,
	// or with the actions that found nothing in the names.
	Attempts int
	// Raw is the answer the chain was read from.
	Raw string
}

// Refused is an answer that could not be used, after the one retry.
type Refused struct {
	Problems []core.Problem
	Raw      string
}

func (r *Refused) Error() string {
	if len(r.Problems) == 0 {
		return "The model's answer could not be used."
	}
	return "The model's answer could not be used: " + r.Problems[0].Message
}

// attempts is how often a model is asked for one request: once, and once
// more with what the engine said about its first answer.
const attempts = 2

// Suggest asks a model for the chain that does what the request says.
//
// The engine is the only validator: the answer is decoded and compiled
// like a config file, and an answer with errors goes back to the model
// once, with the engine's words for each. The chain that comes back has
// no errors; whether it does what was asked is for the preview to show.
//
// The engine also tries a first answer on the names the model was shown.
// An action that looks for a text or a pattern and finds it in none of
// them is most often a mistake: a pattern where exact text is read, or
// an action that comes after the one that took its text away. Such an
// answer goes back once as well, and stays the result if the model has
// nothing better to say.
func Suggest(ctx context.Context, p Provider, req Request) (*Suggestion, error) {
	req.Text = strings.TrimSpace(req.Text)
	if req.Text == "" {
		return nil, errors.New("Say first what the names should become.")
	}
	prompt := ask(req)
	if p.Info().Full {
		prompt = askFull(req)
	}
	names := Sample(req.Names)
	var refused *Refused
	var first *Suggestion // an answer without errors that went back all the same
	found := 0            // how many of its actions found nothing
	for attempt := 1; attempt <= attempts; attempt++ {
		raw, err := p.Complete(ctx, prompt)
		if err != nil {
			if first != nil && ctx.Err() == nil {
				return first, nil // asking again failed: the first answer still runs
			}
			return nil, err
		}
		chain, problems := read(raw)
		if core.HasErrors(problems) {
			if first != nil {
				return first, nil
			}
			refused = &Refused{Problems: problems, Raw: raw}
			prompt.Messages = append(prompt.Messages,
				Message{"assistant", answerOf(raw)},
				Message{"user", sentBack(problems)})
			continue
		}
		got := &Suggestion{Chain: chain, Attempts: attempt, Raw: raw}
		nothing := idle(chain, names)
		if untried {
			nothing = nil
		}
		switch {
		case first != nil && len(nothing) > found:
			return first, nil // the second answer finds less than the first
		case len(nothing) == 0 || attempt == attempts:
			return got, nil
		}
		first, found = got, len(nothing)
		first.Attempts = attempts
		prompt.Messages = append(prompt.Messages,
			Message{"assistant", answerOf(raw)},
			Message{"user", foundNothing(chain, nothing)})
	}
	return nil, refused
}

// untried is for the accuracy test, which also measures a model whose
// answers are not tried on the names.
var untried bool

// seekers are the actions that look for a text or a pattern that the
// answer names. One that changes none of the names found nothing. An
// action that tidies (case, clean, sanitize, strip) is not one of them:
// it changes nothing where the names are tidy already.
var seekers = map[string]bool{
	"replace": true, "remove": true, "remove_prefix": true, "remove_suffix": true, "regex": true,
	"crop": true, "rearrange": true, "move_part": true, "reformat_date": true,
}

// idle lists the actions of a chain that looked for something and changed
// none of the names: their places in the chain, from 0. An action with
// "only_if" or "within" looks for something too, whatever its type. One
// that failed on a name is left out: the names here are names only, and
// an action may need the file's dates or tags.
func idle(chain *core.Protocol, names []string) []int {
	if len(names) == 0 {
		return nil
	}
	compiled, _ := core.Compile(chain)
	if compiled == nil {
		return nil
	}
	in := core.Input{}
	for _, name := range names {
		in.Files = append(in.Files, core.FileEntry{Dir: "/", Name: name})
	}
	plan := compiled.Preview(in)
	failed := map[string]bool{}
	for _, p := range plan.Problems() {
		if p.Code == "action.failed" {
			failed[p.Path] = true
		}
	}
	var out []int
	for i, step := range chain.Actions {
		seeks := step.OnlyIf != "" || step.Within != "" || seekers[step.Action.Type()]
		if seeks && i < len(plan.Edits) && plan.Edits[i] == 0 && !failed[fmt.Sprintf("/actions/%d", i)] {
			out = append(out, i)
		}
	}
	return out
}

// foundNothing tells the model which of its actions changed none of the
// names it was shown, and the two usual reasons.
func foundNothing(chain *core.Protocol, nothing []int) string {
	var b strings.Builder
	b.WriteString("That answer was tried on the example names:\n")
	for _, i := range nothing {
		fmt.Fprintf(&b, "- /actions/%d (%s) changes none of them: no name holds what it looks for when its turn comes.\n", i, chain.Actions[i].Action.Type())
	}
	b.WriteString(`Either the text is written as a pattern where exact text is read, or an earlier action has already changed or removed it. Answer again with corrected JSON. If the request does ask for an action that leaves these names as they are, give the same answer again.`)
	return b.String()
}

// read turns a model's answer into a chain, and reports all that is wrong
// with it, as the engine reports it for a config file.
func read(raw string) (*core.Protocol, []core.Problem) {
	text, ok := jsonIn(raw)
	if !ok {
		return nil, []core.Problem{wrong("ai.no_json", "", "The answer is not JSON")}
	}
	chain, _, problems := core.Load(strings.NewReader(text), core.JSON, "")
	if core.HasErrors(problems) {
		return nil, problems
	}
	if len(chain.Actions) == 0 {
		return nil, []core.Problem{wrong("ai.empty", "/actions", "The answer has no actions")}
	}
	// A model is offered some of the engine's actions: see menu. It gets
	// no other, whatever it writes. Those left out include the ones that
	// read a file named in the chain.
	for i, step := range chain.Actions {
		if step.Action == nil {
			continue // the engine says so below
		}
		if !onMenu(step.Action.Type()) {
			problems = append(problems, wrong("ai.not_offered", fmt.Sprintf("/actions/%d/type", i),
				"There is no action type %q", step.Action.Type()))
		}
	}
	// The model writes actions, not which files they are for.
	chain.Select, chain.OrderBy, chain.GroupByStem = nil, "", false
	_, invalid := core.Compile(chain)
	return chain, append(problems, invalid...)
}

func wrong(code, path, format string, args ...any) core.Problem {
	return core.Problem{Code: code, Severity: core.SeverityError, Path: path, Message: fmt.Sprintf(format, args...), File: -1}
}

// jsonIn finds the JSON object in an answer. A model may think aloud
// first, or add a word after it.
func jsonIn(raw string) (string, bool) {
	if _, after, thought := strings.Cut(raw, "</think>"); thought {
		raw = after
	}
	for from := strings.IndexByte(raw, '{'); from >= 0; {
		var value json.RawMessage
		if json.NewDecoder(strings.NewReader(raw[from:])).Decode(&value) == nil {
			return string(value), true
		}
		next := strings.IndexByte(raw[from+1:], '{')
		if next < 0 {
			break
		}
		from += 1 + next
	}
	return "", false
}

// answerOf is an answer as it is shown back to the model: its JSON, or
// what it wrote instead, cut short.
func answerOf(raw string) string {
	if text, ok := jsonIn(raw); ok {
		var compact bytes.Buffer
		if json.Compact(&compact, []byte(text)) == nil {
			return compact.String()
		}
		return text
	}
	raw = strings.TrimSpace(raw)
	if len(raw) > 400 {
		raw = raw[:400]
	}
	return raw
}

// sentBack tells the model what the engine said about its answer: each
// problem with the path of the element that caused it.
func sentBack(problems []core.Problem) string {
	var b strings.Builder
	b.WriteString("That answer cannot be used:\n")
	listed := 0
	for _, p := range problems {
		if p.Severity != core.SeverityError || listed == 5 {
			continue
		}
		listed++
		if p.Path != "" {
			b.WriteString("- " + p.Path + ": " + p.Message + "\n")
		} else {
			b.WriteString("- " + p.Message + "\n")
		}
	}
	b.WriteString("Answer again with corrected JSON.")
	return b.String()
}

// Find returns the provider with an id, or nil.
func Find(providers []Provider, id string) Provider {
	for _, p := range providers {
		if p.Info().ID == id {
			return p
		}
	}
	return nil
}

// Pick chooses the provider to offer first: the one that was used last if
// it is still listed, or else the first that is ready, or else the first.
func Pick(providers []Provider, last string) Provider {
	if p := Find(providers, last); p != nil {
		return p
	}
	for _, p := range providers {
		if p.Status().State == Ready {
			return p
		}
	}
	if len(providers) > 0 {
		return providers[0]
	}
	return nil
}
