package ai

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
)

// Models on the internet, reached with the user's own key.
//
// Most services speak one dialect, the chat completions of OpenAI, so one
// provider serves them all: OpenAI, Google AI Studio, Groq, OpenRouter,
// and a server of the user's own such as Ollama or LM Studio. They differ
// in details: how the answer is bounded, how thinking is kept short, which
// schemas they hold a model to, how they say what went wrong. A service's
// entry says where it starts from, and a request that a service refuses
// for one of these details is sent again without it. Claude has an API of
// its own: package ai/claude.
//
// A model on the internet sees the request and the sample names (D22), so
// such a provider is never Ready before the user gave it a key: that is
// when the window says what is sent, and where to.
//
// This package has no network code. The app hands the provider a Send,
// and a Keys that keeps the keys where the system keeps secrets.

// Service is a company's API, or a server of the user's own.
type Service struct {
	// ID is kept in the settings, and names the key: "openai".
	ID   string `json:"id"`
	Name string `json:"name"`
	// Base is where the API is: "https://api.openai.com/v1". A server of
	// the user's own has none: the user gives its address.
	Base string `json:"base,omitempty"`
	// Model is the model that is asked when the user names none.
	Model string `json:"model,omitempty"`
	// KeysAt is the page where a key is made.
	KeysAt string `json:"keys_at,omitempty"`
	// Env is the environment variable that may hold the key instead.
	Env string `json:"env,omitempty"`
	// Free says that the service can be used without paying, within limits.
	Free bool `json:"free,omitempty"`
	// Trains says that what is sent without paying may be used to improve
	// the service's models: the window says so before a key is given.
	Trains bool `json:"trains,omitempty"`
	// Own is a server of the user's own: its address is theirs to give,
	// and it may need no key.
	Own bool `json:"own,omitempty"`

	// How its requests start out. limit is the field that bounds the
	// answer, effort what reasoning_effort is set to, more what else every
	// request with a schema carries.
	limit, effort string
	more          map[string]any
}

// Host is where a service's requests go: "api.openai.com".
func (s Service) Host() string { return hostOf(s.Base) }

func hostOf(address string) string {
	if u, err := url.Parse(address); err == nil {
		return u.Host
	}
	return ""
}

// Services are the ones on offer, in the order of the picker. The models
// named are each service's small, fast one, and for a service with a free
// tier one that the free tier has (docs/reference/ai.md).
var Services = []Service{
	{ID: "openai", Name: "OpenAI", Base: "https://api.openai.com/v1", Model: "gpt-6-luna",
		KeysAt: "https://platform.openai.com/api-keys", Env: "OPENAI_API_KEY",
		limit: "max_completion_tokens", effort: "none"},
	{ID: "google", Name: "Google AI Studio", Base: "https://generativelanguage.googleapis.com/v1beta/openai", Model: "gemini-3.5-flash-lite",
		KeysAt: "https://aistudio.google.com/apikey", Env: "GEMINI_API_KEY", Free: true, Trains: true,
		limit: "max_tokens"},
	{ID: "groq", Name: "Groq", Base: "https://api.groq.com/openai/v1", Model: "openai/gpt-oss-20b",
		KeysAt: "https://console.groq.com/keys", Env: "GROQ_API_KEY", Free: true,
		limit: "max_completion_tokens", effort: "low"},
	// Without require_parameters OpenRouter drops a schema that the model's
	// host cannot keep, and says nothing.
	{ID: "openrouter", Name: "OpenRouter", Base: "https://openrouter.ai/api/v1", Model: "openrouter/free",
		KeysAt: "https://openrouter.ai/keys", Env: "OPENROUTER_API_KEY", Free: true, Trains: true,
		limit: "max_tokens", more: map[string]any{"provider": map[string]any{"require_parameters": true}}},
	{ID: "server", Name: "Another server", Own: true, limit: "max_tokens"},
}

// Reply is a service's answer to one request.
type Reply struct {
	Status int
	Header map[string]string // the names in lower case
	Body   []byte
}

// Send makes one request to a service and returns its answer, whatever
// its status. The app gives it: it is where the network is.
type Send func(ctx context.Context, method, address string, header map[string]string, body []byte) (Reply, error)

// Keys keeps the keys of the services where the system keeps secrets.
type Keys interface {
	// Key returns the key kept for a service, or "" when there is none.
	Key(service string) (string, error)
	SetKey(service, key string) error
	ForgetKey(service string) error
}

// Keyed is a provider that is reached with a key: a service on the
// internet. The window sets it up through these.
type Keyed interface {
	Provider
	Service() Service
	// Key says whether a key is kept, or comes from the environment.
	Key() KeyState
	// SetKey asks the service whether it takes the key, and keeps it then.
	SetKey(ctx context.Context, key string) error
	ForgetKey() error
	// Model and Base are what is asked, and where: the user's choice, or
	// else the service's own.
	Model() string
	Base() string
	// Choose sets them; "" is the service's own again.
	Choose(model, base string) error
	// Models lists the few of the service's models worth offering (Few);
	// a server of the user's own lists all it holds.
	Models(ctx context.Context) ([]string, error)
}

// Server is a provider at an address that the user gives: a server of
// their own.
type Server interface {
	Keyed
	// SetServer sets the address, the model and, where one is given, the
	// key: all of them, or none. The server at the address is asked
	// whether it takes the key before anything changes.
	SetServer(ctx context.Context, model, base, key string) error
}

// KeyState is where a provider's key is.
type KeyState struct {
	Kept        bool `json:"kept"`
	Environment bool `json:"environment,omitempty"`
}

// Failure is why a service did not answer.
type Failure string

const (
	KeyRefused   Failure = "key"         // the service does not take the key
	LimitReached Failure = "limit"       // too many requests for now
	NoCredit     Failure = "credit"      // the account cannot pay for the request
	NoModel      Failure = "model"       // the service has no such model
	CutShort     Failure = "cut"         // the answer ended before it was whole
	Declined     Failure = "declined"    // the model would not answer
	Unreachable  Failure = "unreachable" // no answer from the service at all
	Unreadable   Failure = "unreadable"  // an answer that is not what was asked for: empty, or not JSON
	OtherFailure Failure = "other"
)

// Failed is a request that a service did not answer. The window words it
// in the user's language; Error words it in English.
type Failed struct {
	Service string // its name
	Kind    Failure
	Detail  string // the service's own words, where it gave any
	Wait    int    // seconds until another try, where the service says
	Status  int    // the HTTP status of its reply, where that is all it gave
	Model   string
}

func (f *Failed) Error() string {
	say := map[Failure]string{
		KeyRefused:   f.Service + " did not accept the key.",
		LimitReached: f.Service + " takes no more requests for now.",
		NoCredit:     "The account at " + f.Service + " has no credit for this.",
		NoModel:      f.Service + " has no model called " + f.Model + ".",
		CutShort:     "The answer of " + f.Service + " was cut short.",
		Declined:     "The model declined to answer.",
		Unreachable:  f.Service + " could not be reached.",
		Unreadable:   "The answer of " + f.Service + " could not be used.",
	}[f.Kind]
	if say == "" {
		say = f.Service + " did not answer the request."
	}
	if f.Wait > 0 {
		say += " Try again in " + strconv.Itoa(f.Wait) + " seconds."
	}
	if f.Status > 0 {
		say += " It answered with status " + strconv.Itoa(f.Status) + "."
	}
	if f.Detail != "" {
		say += " It says: " + f.Detail
	}
	return say
}

// What a service lacks before it can be asked. The window tells them
// apart by these values, not by their words.
var (
	// ErrNoKeyStore is a key that cannot be kept: the program has nowhere to.
	ErrNoKeyStore = errors.New("There is nowhere to keep a key on this computer.")
	// ErrNoKey is a service that is asked, or given a key, without one.
	ErrNoKey = errors.New("This model needs a key first.")
	// ErrNoAddress is a server of the user's own without its address.
	ErrNoAddress = errors.New("Give the server's address first.")
	// ErrAddressExtras is an address that carries more than the address: a
	// name and a password, or what follows a ? or a #. The settings keep
	// the address as it is written, and a key has the password store.
	ErrAddressExtras = errors.New("Leave names, passwords, ? and # out of the address.")
)

// KeyError is a key that the system did not keep, or did not remove.
type KeyError struct {
	Removing bool // it was to be removed
	Err      error
}

func (e *KeyError) Error() string {
	if e.Removing {
		return "The key could not be removed: " + e.Err.Error()
	}
	return "The key could not be kept: " + e.Err.Error()
}

func (e *KeyError) Unwrap() error { return e.Err }

// answerBudget bounds an answer of a service, its thinking included: a
// model that thinks first needs room for it.
const answerBudget = 2000

// How far a model is held to the shape of an answer.
const (
	bySchema = iota // to the schema
	byObject        // to JSON
	byPrompt        // by the examples alone: the engine checks every answer anyway
)

// asked is how a model's requests are written: what the service starts
// with, less what it refused.
type asked struct {
	shape         int
	limit, effort string
}

// remote is a service that speaks the chat completions of OpenAI.
type remote struct {
	service Service
	send    Send

	keys Keys
	key  *Holder

	mu          sync.Mutex
	model, base string
	learned     map[string]asked // by model
}

// Remote lists the services on the internet as providers, each asked
// through send with the key that keys keeps for it.
func Remote(send Send, keys Keys) []Provider {
	out := make([]Provider, len(Services))
	for i, service := range Services {
		r := &remote{service: service, send: send, keys: keys, key: Hold(service, keys)}
		if service.Own {
			r.key = r.keyAt("")
		}
		out[i] = r
	}
	return out
}

func (r *remote) Service() Service { return r.service }

func (r *remote) Info() Info {
	note := "A service on the internet: the request and up to " + strconv.Itoa(MaxNames) + " names are sent to it."
	if r.service.Own {
		note = "A server you name, such as Ollama or LM Studio: the request and up to " + strconv.Itoa(MaxNames) + " names are sent to it."
	}
	// A server of the user's own gets the short prompt: its model is as
	// likely a small one, and such a server cuts off a prompt that is
	// longer than the few thousand tokens it is set up for.
	return Info{ID: r.service.ID, Name: r.service.Name, Note: note, Full: !r.service.Own}
}

// target snapshots the address, model and key together. A change of
// server during a request must never pair a key with another address.
func (r *remote) target() (base, model string, key *Holder) {
	r.mu.Lock()
	defer r.mu.Unlock()
	base, model = r.service.Base, r.service.Model
	if r.service.Own {
		base = r.base
	}
	if r.model != "" {
		model = r.model
	}
	return base, model, r.key
}

func (r *remote) Model() string {
	_, model, _ := r.target()
	return model
}

func (r *remote) Base() string {
	base, _, _ := r.target()
	return base
}

func (r *remote) Choose(model, base string) error {
	model, base = strings.TrimSpace(model), strings.TrimRight(strings.TrimSpace(base), "/")
	if r.service.Own && base != "" {
		if err := ownAddress(base); err != nil {
			return err
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.model = model
	if r.service.Own && r.base != base {
		r.key = r.keyAt(base)
		r.learned = nil
		r.base = base
	}
	return nil
}

func (r *remote) SetServer(ctx context.Context, model, base, key string) error {
	model, base, key = strings.TrimSpace(model), strings.TrimRight(strings.TrimSpace(base), "/"), strings.TrimSpace(key)
	if base == "" {
		return ErrNoAddress
	}
	if err := ownAddress(base); err != nil {
		return err
	}
	r.mu.Lock()
	holder := r.key
	if r.base != base {
		holder = r.keyAt(base)
	}
	r.mu.Unlock()
	if key != "" {
		// As SetKey asks, but at the address that is being set: the one
		// before it never sees this key.
		var failed *Failed
		if _, err := r.list(ctx, base, key); errors.As(err, &failed) && (failed.Kind == KeyRefused || failed.Kind == Unreachable) {
			return err
		}
		if err := holder.Keep(key); err != nil {
			return err
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.model = model
	if r.base != base {
		r.key, r.learned, r.base = holder, nil, base
	}
	return nil
}

// keyAt holds the key of a server of the user's own at one address. A key
// belongs to the address it was given for, and is never sent to another:
// it is kept under a name made of the whole address, path included, since
// two servers can share a host. The name is a digest, which is short and
// of characters that every password store takes. Without an address
// there is no key.
func (r *remote) keyAt(base string) *Holder {
	if base == "" {
		return Hold(r.service, nil)
	}
	service := r.service
	sum := sha256.Sum256([]byte(base))
	service.ID += "-" + hex.EncodeToString(sum[:])
	return Hold(service, r.keys)
}

// ownAddress checks the address of a server of the user's own: HTTPS, or
// plain HTTP on this computer, where nothing leaves it, and nothing but
// the address (see ErrAddressExtras).
func ownAddress(address string) error {
	u, err := url.Parse(address)
	if err != nil || u.Hostname() == "" {
		return errors.New("That is not the address of a server.")
	}
	if u.User != nil || strings.ContainsAny(address, "?#") {
		return ErrAddressExtras
	}
	local := u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"
	if u.Scheme != "https" && !(u.Scheme == "http" && local) {
		return errors.New("The address must start with https://, or with http:// for a server on this computer.")
	}
	return nil
}

// Holder holds the key of one service: the one that is kept or, where
// none is, the one of the environment.
type Holder struct {
	service Service
	keys    Keys

	mu  sync.Mutex
	key *string // as the keys gave it last: asking them runs a program
}

// Hold is the holder of a service's key, kept in keys.
func Hold(service Service, keys Keys) *Holder { return &Holder{service: service, keys: keys} }

// Secret is the key to send, and where it is from.
func (h *Holder) Secret() (string, KeyState) {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.key == nil {
		kept := ""
		if h.keys != nil {
			kept, _ = h.keys.Key(h.service.ID)
		}
		h.key = &kept
	}
	if *h.key != "" {
		return *h.key, KeyState{Kept: true}
	}
	if h.service.Env != "" {
		if key := strings.TrimSpace(os.Getenv(h.service.Env)); key != "" {
			return key, KeyState{Environment: true}
		}
	}
	return "", KeyState{}
}

// Keep keeps a key where the system keeps secrets.
func (h *Holder) Keep(key string) error {
	if h.keys == nil {
		return ErrNoKeyStore
	}
	if err := h.keys.SetKey(h.service.ID, key); err != nil {
		return &KeyError{Err: err}
	}
	h.mu.Lock()
	h.key = &key
	h.mu.Unlock()
	return nil
}

// Forget removes the key that is kept.
func (h *Holder) Forget() error {
	if h.keys != nil {
		if err := h.keys.ForgetKey(h.service.ID); err != nil {
			return &KeyError{Removing: true, Err: err}
		}
	}
	none := ""
	h.mu.Lock()
	h.key = &none
	h.mu.Unlock()
	return nil
}

func (r *remote) Key() KeyState {
	_, _, holder := r.target()
	_, state := holder.Secret()
	return state
}

func (r *remote) Status() Status {
	if r.send == nil {
		return Status{State: Unavailable, Why: "This program does not reach the internet."}
	}
	base, model, holder := r.target()
	if r.service.Own {
		if base == "" || model == "" {
			return Status{State: NeedsKey}
		}
		return Status{State: Ready}
	}
	if key, _ := holder.Secret(); key == "" {
		return Status{State: NeedsKey}
	}
	return Status{State: Ready}
}

func (r *remote) Install(ctx context.Context, progress func(done, total int64)) error { return nil }

func (r *remote) SetKey(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return ErrNoKey
	}
	// The service is asked for its models: a call that costs nothing and
	// tells whether the key is one of its own. A key may be good and still
	// not allowed to list models, so only a plain no stops it.
	base, _, holder := r.target()
	if base == "" {
		return ErrNoAddress
	}
	var failed *Failed
	if _, err := r.list(ctx, base, key); errors.As(err, &failed) && (failed.Kind == KeyRefused || failed.Kind == Unreachable) {
		return err
	}
	return holder.Keep(key)
}

func (r *remote) ForgetKey() error { _, _, holder := r.target(); return holder.Forget() }

func (r *remote) header(key string) map[string]string {
	header := map[string]string{"Content-Type": "application/json", "Accept": "application/json"}
	if key != "" {
		header["Authorization"] = "Bearer " + key
	}
	return header
}

func (r *remote) Models(ctx context.Context) ([]string, error) {
	base, model, holder := r.target()
	if base == "" {
		return nil, ErrNoAddress
	}
	key, _ := holder.Secret()
	offers, err := r.list(ctx, base, key)
	if err != nil {
		return nil, err
	}
	if r.service.Own {
		return named(offers), nil
	}
	return Few(offers, r.service.Model, model), nil
}

// list asks a service for its models, and reads what its list says about
// each. The services agree on little more than the name, so the rest is
// read where it is found and one that is not as expected is passed over.
func (r *remote) list(ctx context.Context, base, key string) ([]Offer, error) {
	reply, err := r.send(ctx, "GET", base+"/models", r.header(key), nil)
	if err != nil {
		return nil, r.unreachable(ctx, err)
	}
	if reply.Status != 200 {
		return nil, r.failed(reply, "")
	}
	var listed struct {
		Data []struct {
			ID           string          `json:"id"`
			Created      json.RawMessage `json:"created"`
			Shutdown     json.RawMessage `json:"shutdown_date"`   // OpenAI
			Expires      json.RawMessage `json:"expiration_date"` // OpenRouter
			Active       json.RawMessage `json:"active"`          // Groq
			Takes        json.RawMessage `json:"supported_parameters"`
			Architecture json.RawMessage `json:"architecture"`
		} `json:"data"`
		Models []struct {
			Name string `json:"name"`
		} `json:"models"`
	}
	if err := json.Unmarshal(reply.Body, &listed); err != nil {
		return nil, &Failed{Service: r.service.Name, Kind: Unreadable}
	}
	set := func(raw json.RawMessage) bool { return len(raw) > 0 && string(raw) != "null" && string(raw) != `""` }
	var offers []Offer
	for _, m := range listed.Data {
		offer := Offer{ID: m.ID, Ends: set(m.Shutdown) || set(m.Expires), Inactive: string(m.Active) == "false",
			Free: strings.HasSuffix(m.ID, ":free") || strings.HasSuffix(m.ID, "/free")}
		var created float64
		if json.Unmarshal(m.Created, &created) == nil {
			offer.Created = int64(created)
		}
		var gives struct {
			Output []string `json:"output_modalities"`
		}
		if json.Unmarshal(m.Architecture, &gives) == nil {
			offer.Output = gives.Output
		}
		var takes []string
		if json.Unmarshal(m.Takes, &takes) == nil {
			offer.Takes = takes
		}
		offers = append(offers, offer)
	}
	for _, m := range listed.Models {
		offers = append(offers, Offer{ID: m.Name})
	}
	return offers, nil
}

func (r *remote) Complete(ctx context.Context, prompt Prompt) (string, error) {
	base, model, holder := r.target()
	key, _ := holder.Secret()
	if base == "" || model == "" || (key == "" && !r.service.Own) {
		return "", ErrNoKey
	}
	r.mu.Lock()
	how, known := r.learned[model]
	known = known && holder == r.key
	r.mu.Unlock()
	if !known {
		how = asked{shape: bySchema, limit: r.service.limit, effort: r.service.effort}
		if len(prompt.Strict) == 0 {
			how.shape = byObject
		}
	}
	// A request that is refused for how it is written is written again
	// without what was refused: a few times at most, as there are few such things.
	for try := 0; ; try++ {
		reply, err := r.send(ctx, "POST", base+"/chat/completions", r.header(key), r.body(prompt, model, how))
		if err != nil {
			return "", r.unreachable(ctx, err)
		}
		answer, failed := r.answer(reply, model)
		if failed == nil {
			r.mu.Lock()
			if r.learned == nil {
				r.learned = map[string]asked{}
			}
			if holder == r.key {
				r.learned[model] = how
			}
			r.mu.Unlock()
			return answer, nil
		}
		next, changed := how.without(failed, r.service)
		if !changed || try == 5 {
			return "", failed
		}
		how = next
	}
}

// body writes a request.
func (r *remote) body(prompt Prompt, model string, how asked) []byte {
	turns := make([]map[string]string, len(prompt.Messages))
	for i, turn := range prompt.Messages {
		turns[i] = map[string]string{"role": turn.Role, "content": turn.Content}
	}
	body := map[string]any{"model": model, "messages": turns}
	if how.limit != "" {
		body[how.limit] = answerBudget
	}
	if how.effort != "" {
		body["reasoning_effort"] = how.effort
	}
	switch how.shape {
	case bySchema:
		name := prompt.Name
		if name == "" {
			name = "rename_actions"
		}
		body["response_format"] = map[string]any{"type": "json_schema", "json_schema": map[string]any{
			"name": name, "strict": true, "schema": json.RawMessage(prompt.Strict)}}
		for name, value := range r.service.more {
			body[name] = value
		}
	case byObject:
		body["response_format"] = map[string]string{"type": "json_object"}
	}
	out, _ := json.Marshal(body)
	return out
}

// without is how to write a request again after a service refused it: one
// thing less each time. It reports whether there was a thing to leave out.
func (a asked) without(failed *Failed, service Service) (asked, bool) {
	if failed.Kind != OtherFailure && failed.Kind != NoModel {
		return a, false
	}
	said := strings.ToLower(failed.Detail)
	says := func(words ...string) bool {
		for _, word := range words {
			if strings.Contains(said, word) {
				return true
			}
		}
		return false
	}
	switch {
	case a.effort != "" && says("reasoning"):
		a.effort = ""
	case a.limit != "" && says("max_tokens", "max_completion_tokens"):
		// The other name first, then none.
		switch {
		case a.limit != service.limit:
			a.limit = ""
		case a.limit == "max_tokens":
			a.limit = "max_completion_tokens"
		default:
			a.limit = "max_tokens"
		}
	case a.shape != byPrompt && says("response_format", "json_schema", "schema", "structured", "json_object", "json mode", "no endpoints", "require_parameters"):
		a.shape++
	default:
		return a, false
	}
	return a, true
}

// answer reads a reply to a request: the model's JSON, or why there is none.
func (r *remote) answer(reply Reply, model string) (string, *Failed) {
	if reply.Status != 200 {
		return "", r.failed(reply, model)
	}
	var got struct {
		Choices []struct {
			Message struct {
				Content json.RawMessage `json:"content"`
				Refusal string          `json:"refusal"`
			} `json:"message"`
			Finish string `json:"finish_reason"`
		} `json:"choices"`
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(reply.Body, &got); err != nil {
		return "", &Failed{Service: r.service.Name, Kind: Unreadable}
	}
	// A service may report an error under a status of 200.
	if len(got.Error) > 0 && string(got.Error) != "null" {
		return "", r.failed(reply, model)
	}
	if len(got.Choices) == 0 {
		return "", &Failed{Service: r.service.Name, Kind: Unreadable}
	}
	choice := got.Choices[0]
	var text string
	if json.Unmarshal(choice.Message.Content, &text) != nil {
		// Some write the content in parts.
		var parts []struct {
			Text string `json:"text"`
		}
		_ = json.Unmarshal(choice.Message.Content, &parts)
		for _, part := range parts {
			text += part.Text
		}
	}
	switch {
	case strings.TrimSpace(text) != "":
		return withoutNulls(text), nil
	case choice.Message.Refusal != "":
		return "", &Failed{Service: r.service.Name, Kind: Declined, Detail: brief(choice.Message.Refusal)}
	case choice.Finish == "length":
		return "", &Failed{Service: r.service.Name, Kind: CutShort}
	}
	return "", &Failed{Service: r.service.Name, Kind: Unreadable}
}

// unreachable is a request that got no answer.
func (r *remote) unreachable(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	return &Failed{Service: r.service.Name, Kind: Unreachable, Detail: brief(err.Error())}
}

// failed reads why a service refused a request. The services agree on an
// "error" in the reply, and on little else: it is an object or a text, by
// itself or in a list, with a code that is a word or a number.
func (r *remote) failed(reply Reply, model string) *Failed {
	failed := &Failed{Service: r.service.Name, Kind: OtherFailure, Model: model}
	body := bytes.TrimSpace(reply.Body)
	if len(body) > 0 && body[0] == '[' {
		var list []json.RawMessage
		if json.Unmarshal(body, &list) == nil && len(list) > 0 {
			body = list[0]
		}
	}
	var wrapped struct {
		Error json.RawMessage `json:"error"`
	}
	var is struct {
		Message string          `json:"message"`
		Code    json.RawMessage `json:"code"`
		Type    string          `json:"type"`
		Status  string          `json:"status"`
	}
	if json.Unmarshal(body, &wrapped) == nil && len(wrapped.Error) > 0 {
		if json.Unmarshal(wrapped.Error, &is) != nil {
			_ = json.Unmarshal(wrapped.Error, &is.Message) // a text by itself
		}
	}
	failed.Detail = brief(is.Message)
	about := strings.ToLower(is.Message + " " + string(is.Code) + " " + is.Type + " " + is.Status)
	says := func(words ...string) bool {
		for _, word := range words {
			if strings.Contains(about, word) {
				return true
			}
		}
		return false
	}
	// An error under a status of 200 carries the status as its code.
	status := reply.Status
	if code, err := strconv.Atoi(string(is.Code)); err == nil && status == 200 && code >= 400 {
		status = code
	}
	switch {
	case status == 401, says("api key", "api_key", "invalid_api_key", "authentication", "unauthenticated"):
		failed.Kind = KeyRefused
	case status == 402, says("insufficient_quota", "insufficient credits", "credit_balance", "spend_limit"):
		failed.Kind = NoCredit
	case status == 429:
		failed.Kind = LimitReached
		if wait, err := strconv.Atoi(strings.TrimSpace(reply.Header["retry-after"])); err == nil && wait > 0 {
			failed.Wait = wait
		}
	case says("model_not_found"), status == 404 && !says("endpoint", "parameter"):
		failed.Kind = NoModel
	}
	if failed.Detail == "" && failed.Kind == OtherFailure {
		failed.Status = status
	}
	return failed
}

// brief is a service's own words, cut to what a line of the window holds.
func brief(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > 300 {
		text = text[:300] + "…"
	}
	return text
}

// withoutNulls takes the attributes that are null out of an answer. A
// service that holds a model to a schema wants every attribute given, so
// the ones a chain leaves out arrive as null (Prompt.Strict).
func withoutNulls(text string) string {
	found, ok := jsonIn(text)
	if !ok {
		return text
	}
	decoder := json.NewDecoder(strings.NewReader(found))
	decoder.UseNumber()
	var value any
	if decoder.Decode(&value) != nil {
		return text
	}
	out, err := json.Marshal(dropNulls(value))
	if err != nil {
		return text
	}
	return string(out)
}

func dropNulls(value any) any {
	switch v := value.(type) {
	case map[string]any:
		for name, inner := range v {
			if inner == nil {
				delete(v, name)
			} else {
				v[name] = dropNulls(inner)
			}
		}
	case []any:
		for i := range v {
			v[i] = dropNulls(v[i])
		}
	}
	return value
}

// WithoutNulls is withoutNulls for the providers of other packages.
func WithoutNulls(text string) string { return withoutNulls(text) }
