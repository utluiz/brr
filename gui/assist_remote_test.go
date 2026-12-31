package gui

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"brr/ai"
	"brr/core"
)

// wire is a service on the internet for a test: it takes one key, lists
// two models and answers every request with the same rules.
type wire struct {
	mu     sync.Mutex
	asked  []string // each request: its method, its address and the key it came with
	bodies []string
	limit  bool // answer that there were too many requests
	spent  bool // answer that the account has no credit, as OpenAI does
}

const goodKey = "gsk-good"

func (w *wire) send(ctx context.Context, method, address string, header map[string]string, body []byte) (ai.Reply, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.asked = append(w.asked, method+" "+address+" "+header["Authorization"])
	switch {
	case header["Authorization"] != "Bearer "+goodKey:
		return ai.Reply{Status: 401, Body: []byte(`{"error":{"message":"Invalid API Key","code":"invalid_api_key"}}`)}, nil
	case method == "GET":
		return ai.Reply{Status: 200, Body: []byte(`{"data":[{"id":"openai/gpt-oss-20b"},{"id":"other-model"}]}`)}, nil
	case w.limit:
		return ai.Reply{Status: 429, Header: map[string]string{"retry-after": "12"}, Body: []byte(`{"error":{"message":"Rate limit reached for requests"}}`)}, nil
	case w.spent:
		return ai.Reply{Status: 429, Body: []byte(`{"error":{"message":"You have no credits remaining.","type":"insufficient_quota","code":"credit_balance_exhausted"}}`)}, nil
	}
	w.bodies = append(w.bodies, string(body))
	answer, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"finish_reason": "stop",
		"message": map[string]any{"content": `{"actions":[{"type":"add_prefix","text":"new_","target":null}]}`}}}})
	return ai.Reply{Status: 200, Body: answer}, nil
}

func (w *wire) requests() []string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return append([]string(nil), w.asked...)
}

type memory map[string]string

func (m memory) Key(service string) (string, error) { return m[service], nil }
func (m memory) SetKey(service, key string) error   { m[service] = key; return nil }
func (m memory) ForgetKey(service string) error     { delete(m, service); return nil }

// noKeysAround clears the keys of the environment for a test.
func noKeysAround(t *testing.T) {
	t.Helper()
	for _, name := range []string{"ANTHROPIC_API_KEY", "OPENAI_API_KEY", "GEMINI_API_KEY", "GROQ_API_KEY", "OPENROUTER_API_KEY"} {
		t.Setenv(name, "")
	}
}

func entry(t *testing.T, state AssistState, id string) AssistModel {
	t.Helper()
	for _, model := range state.Models {
		if model.ID == id {
			return model
		}
	}
	t.Fatalf("the picker has no %s: %+v", id, state.Models)
	return AssistModel{}
}

type keyOf struct {
	Model string `json:"model"`
	Key   string `json:"key,omitempty"`
}

type chosen struct {
	Model   string `json:"model"`
	Name    string `json:"name"`
	Address string `json:"address,omitempty"`
}

// A service on the internet gets nothing before the user gave it a key:
// the picker says where the request and the names would go, a key is
// checked with the service before it is kept, and it is kept by the
// system, not in the settings or in a reply.
func TestAServiceIsUsedOnlyWithAKey(t *testing.T) {
	noKeysAround(t)
	app, server, _, stateDir := session(t, "a.txt", "b.txt")
	w, kept := &wire{}, memory{}
	app.Models = append([]ai.Provider{standIn(`{"actions":[{"type":"add_suffix","text":"_x"}]}`)}, ai.Remote(w.send, kept)...)
	var opened []string
	app.OpenURL = func(address string) error { opened = append(opened, address); return nil }

	var picker AssistState
	call(t, server, "/api/assist", nil, &picker)
	groq := entry(t, picker, "groq")
	if groq.Service == nil {
		t.Fatalf("Groq is no service: %+v", groq)
	}
	// What a request takes is measured: see TestAServiceSaysThatChargesMayApply.
	said := *groq.Service
	said.Usage = nil
	if picker.Model != "stand-in" || groq.State != ai.NeedsKey || groq.Local || groq.Service.Usage == nil ||
		said != (Service{Host: "api.groq.com", Names: ai.MaxNames, KeysAt: "https://console.groq.com/keys", Opens: true,
			Model: "openai/gpt-oss-20b", Default: "openai/gpt-oss-20b", Free: true, Charges: true}) {
		t.Fatalf("the picker offers %s first; Groq is %+v, %+v", picker.Model, groq, groq.Service)
	}
	if entry(t, picker, "stand-in").Service != nil {
		t.Errorf("a model on this computer is listed as a service")
	}

	var refused struct{ Error string }
	if status := call(t, server, "/api/assist/suggest", ask{"add new_ at the start", "groq"}, &refused); status != http.StatusConflict || refused.Error != "This model needs a key first." {
		t.Errorf("without a key: status %d, %q", status, refused.Error)
	}
	if status := call(t, server, "/api/assist/key", keyOf{"groq", "  "}, &refused); status != http.StatusBadRequest || refused.Error != "Give the key first." {
		t.Errorf("an empty key: status %d, %q", status, refused.Error)
	}
	if asked := w.requests(); len(asked) != 0 {
		t.Fatalf("the service was asked before it had a key: %v", asked)
	}

	if status := call(t, server, "/api/assist/key", keyOf{"groq", "gsk-wrong"}, &refused); status != http.StatusBadGateway || refused.Error != "Groq did not accept the key. It says: Invalid API Key" {
		t.Errorf("a wrong key: status %d, %q", status, refused.Error)
	}
	if len(kept) != 0 {
		t.Errorf("a key that the service refused is kept: %v", kept)
	}

	var raw json.RawMessage
	if status := call(t, server, "/api/assist/key", keyOf{"groq", goodKey}, &raw); status != http.StatusOK {
		t.Fatalf("the right key: status %d, %s", status, raw)
	}
	_ = json.Unmarshal(raw, &picker)
	settings, _ := os.ReadFile(filepath.Join(stateDir, "settings.json"))
	if groq = entry(t, picker, "groq"); groq.State != ai.Ready || groq.Service.Key != "kept" || kept["groq"] != goodKey ||
		strings.Contains(string(raw), goodKey) || strings.Contains(string(settings), goodKey) {
		t.Fatalf("after the key: %+v, %+v; kept %v; the reply %s; the settings %s", groq, groq.Service, kept, raw, settings)
	}

	// Now a request goes out: with the request and the names, and nothing else of the folder.
	var got Proposal
	if status := call(t, server, "/api/assist/suggest", ask{"add new_ at the start", "groq"}, &got); status != http.StatusOK || proposed(got) != "a.txt>new_a.txt b.txt>new_b.txt" {
		t.Fatalf("status %d, %s", status, proposed(got))
	}
	if len(w.bodies) != 1 || !strings.Contains(w.bodies[0], "a.txt") || !strings.Contains(w.bodies[0], "add new_ at the start") || strings.Contains(w.bodies[0], stateDir) {
		t.Errorf("the service got %v", w.bodies)
	}
	if last := w.requests(); last[len(last)-1] != "POST https://api.groq.com/openai/v1/chat/completions Bearer "+goodKey {
		t.Errorf("the request: %s", last[len(last)-1])
	}

	// What went wrong is said in the app's words, with the service's own after them.
	w.limit = true
	if status := call(t, server, "/api/assist/suggest", ask{"add new_ at the start", "groq"}, &refused); status != http.StatusBadGateway ||
		refused.Error != "Groq takes no more requests for now. Try again in 12 seconds. It says: Rate limit reached for requests" {
		t.Errorf("at the limit: status %d, %q", status, refused.Error)
	}
	w.limit = false
	// A key may work with one model and not with another: the error names
	// the model that was asked and says to try another.
	w.spent = true
	if status := call(t, server, "/api/assist/suggest", ask{"add new_ at the start", "groq"}, &refused); status != http.StatusBadGateway ||
		refused.Error != "The account at Groq has no credit for this. It says: You have no credits remaining. Try another model than openai/gpt-oss-20b: some models do not work with every key." {
		t.Errorf("without credit: status %d, %q", status, refused.Error)
	}
	w.spent = false

	// The models it offers, and the one to ask: kept in the settings.
	var offers struct{ Models []string }
	if status := call(t, server, "/api/assist/models", keyOf{Model: "groq"}, &offers); status != http.StatusOK || strings.Join(offers.Models, " ") != "openai/gpt-oss-20b other-model" {
		t.Errorf("its models: status %d, %v", status, offers.Models)
	}
	if status := call(t, server, "/api/assist/choose", chosen{Model: "groq", Name: " other-model "}, &picker); status != http.StatusOK || entry(t, picker, "groq").Service.Model != "other-model" {
		t.Errorf("choosing a model: status %d, %+v", status, entry(t, picker, "groq").Service)
	}
	call(t, server, "/api/assist/suggest", ask{"add new_ at the start", "groq"}, &got)
	if len(w.bodies) != 2 || !strings.Contains(w.bodies[1], `"model":"other-model"`) {
		t.Errorf("the model that was chosen is not the one asked: %v", w.bodies)
	}
	again := New(stateDir)
	if choice := again.assist.choices["groq"]; choice != (ServiceChoice{Model: "other-model"}) {
		t.Errorf("the next run starts with %+v", again.assist.choices)
	}
	for _, model := range again.remoteModels(again.assist.choices) {
		if keyed := model.(ai.Keyed); keyed.Service().ID == "groq" && keyed.Model() != "other-model" {
			t.Errorf("the next run asks Groq for %s", keyed.Model())
		}
	}
	if status := call(t, server, "/api/assist/choose", chosen{Model: "groq"}, &picker); status != http.StatusOK || entry(t, picker, "groq").Service.Model != "openai/gpt-oss-20b" {
		t.Errorf("no model chosen: %+v", entry(t, picker, "groq").Service)
	}
	if settings, _ := os.ReadFile(filepath.Join(stateDir, "settings.json")); strings.Contains(string(settings), `"services"`) {
		t.Errorf("the settings still keep a choice: %s", settings)
	}

	// The page for a key is the service's own, whatever the page asks for.
	var page struct{ Opened string }
	if status := call(t, server, "/api/assist/keys", keyOf{Model: "groq", Key: "https://example.com"}, &page); status != http.StatusOK || len(opened) != 1 || opened[0] != "https://console.groq.com/keys" {
		t.Errorf("the page for a key: status %d, opened %v", status, opened)
	}
	app.OpenURL = nil
	if status := call(t, server, "/api/assist/keys", keyOf{Model: "groq"}, &refused); status != http.StatusNotImplemented {
		t.Errorf("without a browser: status %d", status)
	}
	if status := call(t, server, "/api/assist/keys", keyOf{Model: "stand-in"}, &refused); status != http.StatusBadRequest {
		t.Errorf("the page for a key of a model on this computer: status %d", status)
	}

	if status := call(t, server, "/api/assist/forget", keyOf{Model: "groq"}, &picker); status != http.StatusOK || entry(t, picker, "groq").State != ai.NeedsKey || len(kept) != 0 {
		t.Errorf("forgetting the key: status %d, %+v, kept %v", status, entry(t, picker, "groq"), kept)
	}
}

// A service that was used last is offered first again; one that is merely
// ready, by a key in the environment, is not.
func TestAServiceIsNotOfferedFirstUnasked(t *testing.T) {
	noKeysAround(t)
	app, server, _, _ := session(t, "a.txt")
	w := &wire{}
	app.Models = append(ai.Remote(w.send, memory{"groq": goodKey}), standIn(`{"actions":[{"type":"add_suffix","text":"_x"}]}`))

	var picker AssistState
	call(t, server, "/api/assist", nil, &picker)
	if picker.Model != "stand-in" || entry(t, picker, "groq").State != ai.Ready {
		t.Errorf("the picker offers %s first", picker.Model)
	}
	t.Setenv("OPENAI_API_KEY", "sk-env")
	call(t, server, "/api/assist", nil, &picker)
	if openai := entry(t, picker, "openai"); picker.Model != "stand-in" || openai.State != ai.Ready || openai.Service.Key != "environment" || openai.Service.Variable != "OPENAI_API_KEY" {
		t.Errorf("with a key in the environment the picker offers %s first; OpenAI is %+v", picker.Model, openai.Service)
	}
	var got Proposal
	call(t, server, "/api/assist/suggest", ask{"add new_", "groq"}, &got)
	call(t, server, "/api/assist", nil, &picker)
	if picker.Model != "groq" {
		t.Errorf("after it was used, the picker offers %s first", picker.Model)
	}
}

// A server of the user's own is set with its address and its model. It
// needs no key, and plain HTTP reaches this computer only.
func TestAServerOfTheUsersOwn(t *testing.T) {
	noKeysAround(t)
	app, server, _, stateDir := session(t, "a.txt")
	w := &wire{}
	app.Models = ai.Remote(w.send, memory{})

	var picker AssistState
	call(t, server, "/api/assist", nil, &picker)
	if own := entry(t, picker, "server"); own.State != ai.NeedsKey || !own.Service.Own || own.Service.Host != "" || own.Service.KeysAt != "" {
		t.Fatalf("before it is set: %+v, %+v", own, own.Service)
	}
	var refused struct{ Error string }
	for _, c := range []struct{ name, address, says string }{
		{"llama3", "", "Give the server's address first."},
		{"", "http://localhost:11434/v1", "Name the model to ask."},
		{"llama3", "http://example.com/v1", "The address must start with https://, or with http:// for a server on this computer."},
		{"llama3", "localhost:11434", "The address must start with https://, or with http:// for a server on this computer."},
		{"llama3", "https://me:secret@example.com/v1", "Leave names, passwords, ? and # out of the address."},
		{"llama3", "https://example.com/v1?key=secret", "Leave names, passwords, ? and # out of the address."},
	} {
		if status := call(t, server, "/api/assist/choose", chosen{"server", c.name, c.address}, &refused); status != http.StatusBadRequest || refused.Error != c.says {
			t.Errorf("%q at %q: status %d, %q", c.name, c.address, status, refused.Error)
		}
	}
	if status := call(t, server, "/api/assist/choose", chosen{"server", "llama3", "http://localhost:11434/v1/"}, &picker); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if own := entry(t, picker, "server"); own.State != ai.Ready || own.Service.Host != "localhost:11434" || own.Service.Address != "http://localhost:11434/v1" || own.Service.Model != "llama3" {
		t.Errorf("once it is set: %+v, %+v", own, own.Service)
	}
	if again := New(stateDir); again.assist.choices["server"] != (ServiceChoice{Model: "llama3", Address: "http://localhost:11434/v1"}) {
		t.Errorf("the next run starts with %+v", again.assist.choices)
	}
}

// A server of the user's own is saved with its key, or not at all: a key
// that the server refuses leaves the address, the model and the key that
// were saved before, in the session and in the settings.
func TestAServerIsSavedWithItsKeyOrNotAtAll(t *testing.T) {
	noKeysAround(t)
	app, server, _, stateDir := session(t, "a.txt")
	w := &wire{}
	keys := memory{}
	app.Models = ai.Remote(w.send, keys)
	type own struct {
		Model   string `json:"model"`
		Name    string `json:"name"`
		Address string `json:"address"`
		Key     string `json:"key"`
	}
	const first, wrongKey = "https://models.example/v1", "sk-wrong"
	var picker AssistState
	var refused struct{ Error string }
	saved := func(what string, want ServiceChoice, key string, stored int) {
		t.Helper()
		call(t, server, "/api/assist", nil, &picker)
		if is := entry(t, picker, "server").Service; is.Address != want.Address || is.Model != want.Model || is.Key != key {
			t.Errorf("%s: the server is %+v", what, is)
		}
		if len(keys) != stored {
			t.Errorf("%s: the keys kept are %v", what, keys)
		}
		if again := New(stateDir); again.assist.choices["server"] != want {
			t.Errorf("%s: the next run starts with %+v", what, again.assist.choices)
		}
	}

	// What cannot be saved is said before the server is asked anything.
	for _, c := range []struct{ name, address, says string }{
		{"llama3", "", "Give the server's address first."},
		{"", first, "Name the model to ask."},
		{"llama3", "http://example.com/v1", "The address must start with https://, or with http:// for a server on this computer."},
		{"llama3", "https://me:secret@example.com/v1", "Leave names, passwords, ? and # out of the address."},
	} {
		if status := call(t, server, "/api/assist/server", own{"server", c.name, c.address, goodKey}, &refused); status != http.StatusBadRequest || refused.Error != c.says {
			t.Errorf("%q at %q: status %d, %q", c.name, c.address, status, refused.Error)
		}
	}
	if status := call(t, server, "/api/assist/server", own{"groq", "llama3", first, goodKey}, &refused); status != http.StatusBadRequest {
		t.Errorf("a service that is no server of the user's own: status %d, %q", status, refused.Error)
	}
	if asked := w.requests(); len(asked) != 0 {
		t.Errorf("what could not be saved was asked about: %v", asked)
	}
	saved("before it is set", ServiceChoice{}, "", 0)

	// A key that the server refuses saves nothing: not the server either.
	if status := call(t, server, "/api/assist/server", own{"server", "llama3", first, wrongKey}, &refused); status != http.StatusBadGateway || refused.Error != "Another server did not accept the key. It says: Invalid API Key" {
		t.Errorf("a key that the server refuses: status %d, %q", status, refused.Error)
	}
	if asked := w.requests(); len(asked) != 1 || asked[0] != "GET "+first+"/models Bearer "+wrongKey {
		t.Errorf("the key was asked about with %v", asked)
	}
	saved("after a key that the server refused", ServiceChoice{}, "", 0)

	// With a key that it takes, all three are saved.
	if status := call(t, server, "/api/assist/server", own{"server", " llama3 ", first + "/", " " + goodKey + " "}, &picker); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if is := entry(t, picker, "server"); is.State != ai.Ready || is.Service.Host != "models.example" {
		t.Errorf("once it is set: %+v, %+v", is, is.Service)
	}
	saved("once it is set", ServiceChoice{Model: "llama3", Address: first}, "kept", 1)
	for _, key := range keys {
		if key != goodKey {
			t.Errorf("the key kept is %q", key)
		}
	}

	// Another server with a key that it refuses: the first one stays, and its key.
	if status := call(t, server, "/api/assist/server", own{"server", "mistral", "https://other.example/v1", wrongKey}, &refused); status != http.StatusBadGateway {
		t.Errorf("another server that refuses the key: status %d, %q", status, refused.Error)
	}
	if asked := w.requests(); asked[len(asked)-1] != "GET https://other.example/v1/models Bearer "+wrongKey {
		t.Errorf("the key was asked about with %s", asked[len(asked)-1])
	}
	saved("after another server refused the key", ServiceChoice{Model: "llama3", Address: first}, "kept", 1)

	// Without a key the server is asked nothing.
	asked := len(w.requests())
	if status := call(t, server, "/api/assist/server", own{"server", "mistral", "http://localhost:11434/v1", ""}, &picker); status != http.StatusOK || len(w.requests()) != asked {
		t.Errorf("a server without a key: status %d, %d requests", status, len(w.requests())-asked)
	}
	saved("a server without a key", ServiceChoice{Model: "mistral", Address: "http://localhost:11434/v1"}, "", 1)
}

// The services of the app: each needs a key, none is a model on this
// computer, and listing them asks nobody.
func TestTheServicesOfTheApp(t *testing.T) {
	noKeysAround(t)
	app, _, _, _ := session(t)
	var ids []string
	for _, model := range app.remoteModels(map[string]ServiceChoice{"openai": {Model: "gpt-x"}, "server": {Address: "ftp://nowhere"}}) {
		keyed, ok := model.(ai.Keyed)
		if !ok || model.Info().Local || model.Status().State != ai.NeedsKey {
			t.Errorf("%s: keyed %v, local %v, %s", model.Info().ID, ok, model.Info().Local, model.Status().State)
			continue
		}
		ids = append(ids, keyed.Service().ID+"="+keyed.Model())
		if host := app.service(model).Host; keyed.Service().ID != "server" && (host == "" || strings.Contains(host, "/")) {
			t.Errorf("%s is at %q", model.Info().ID, host)
		}
	}
	if got := strings.Join(ids, " "); got != "claude=claude-opus-5-6 openai=gpt-x google=gemini-3.5-flash-lite groq=openai/gpt-oss-20b openrouter=openrouter/free server=" {
		t.Errorf("the services: %s", got)
	}
}

// A request with a key goes out over HTTPS, or to this computer.
func TestWhereARequestMayGo(t *testing.T) {
	for address, want := range map[string]bool{
		"https://api.openai.com/v1/models": true, "http://localhost:1234/v1": true, "http://127.0.0.1:11434/v1": true, "http://[::1]:8080/v1": true,
		"http://api.openai.com/v1": false, "http://localhost.example.com/v1": false, "ftp://localhost/v1": false, "file:///etc/hosts": false,
	} {
		u, err := url.Parse(address)
		if err != nil || safeAddress(u) != want {
			t.Errorf("%s: allowed %v, want %v (%v)", address, !want, want, err)
		}
	}
	if _, err := sendHTTPS(context.Background(), "GET", "http://example.com/v1/models", map[string]string{"Authorization": "Bearer x"}, nil); err == nil {
		t.Errorf("a request went out over plain HTTP")
	}
}

// stubborn is a store of keys that can refuse to keep or to remove one.
type stubborn struct {
	memory
	refuses error
}

func (s *stubborn) SetKey(service, key string) error {
	if s.refuses != nil {
		return s.refuses
	}
	return s.memory.SetKey(service, key)
}

func (s *stubborn) ForgetKey(service string) error {
	if s.refuses != nil {
		return s.refuses
	}
	return s.memory.ForgetKey(service)
}

// What goes wrong with a service or with its key is said in the language
// the session speaks, and a server of the user's own is named in it. What
// the service or the system said itself stays as it is.
func TestAnotherModelIsSuggested(t *testing.T) {
	const hint = " Try another model than gpt-x: some models do not work with every key."
	for _, c := range []struct {
		failed ai.Failed
		want   string
	}{
		{ai.Failed{Service: "OpenAI", Kind: ai.NoCredit, Model: "gpt-x"}, "The account at OpenAI has no credit for this." + hint},
		{ai.Failed{Service: "OpenAI", Kind: ai.NoModel, Model: "gpt-x"}, "OpenAI has no model called gpt-x." + hint},
		{ai.Failed{Service: "OpenAI", Kind: ai.LimitReached, Model: "gpt-x"}, "OpenAI takes no more requests for now." + hint},
		// A limit with a time to wait is one that passes.
		{ai.Failed{Service: "OpenAI", Kind: ai.LimitReached, Model: "gpt-x", Wait: 5}, "OpenAI takes no more requests for now. Try again in 5 seconds."},
		// No model was asked: the key was checked, or the models were listed.
		{ai.Failed{Service: "OpenAI", Kind: ai.NoCredit}, "The account at OpenAI has no credit for this."},
		// Another model does not help with these.
		{ai.Failed{Service: "OpenAI", Kind: ai.KeyRefused, Model: "gpt-x"}, "OpenAI did not accept the key."},
		{ai.Failed{Service: "OpenAI", Kind: ai.Unreachable, Model: "gpt-x"}, "OpenAI could not be reached."},
	} {
		if got := whyNot(&c.failed); got != c.want {
			t.Errorf("got  %q\nwant %q", got, c.want)
		}
	}
}

func TestTheServicesSpeakTheLanguage(t *testing.T) {
	noKeysAround(t)
	t.Cleanup(func() { spoken.Store(English) })
	app, server, _, _ := session(t, "a.txt")
	var answer func(method string) (ai.Reply, error)
	send := func(ctx context.Context, method, address string, header map[string]string, body []byte) (ai.Reply, error) {
		return answer(method)
	}
	with := func(status int, body string) func(string) (ai.Reply, error) {
		return func(string) (ai.Reply, error) { return ai.Reply{Status: status, Body: []byte(body)}, nil }
	}
	models := with(200, `{"data":[{"id":"openai/gpt-oss-20b"}]}`)
	locked := errors.New("the keychain is locked")
	kept := &stubborn{memory: memory{}}
	withStore, withoutStore := ai.Remote(send, kept), ai.Remote(send, nil)
	app.Models = withStore

	// The words come from the catalogue: this test knows which text is
	// said, with what in it, and that it is not said in English.
	for _, language := range Languages[2:] {
		lang := language.ID
		in := func(id string, values ...any) string {
			t.Helper()
			words := translations[lang][id]
			if words == "" {
				t.Errorf("%s has no words of its own for %s", lang, id)
			}
			return core.Fill(words, values...)
		}
		c := struct {
			language, name, wrongKey, notKept, noStore, status, unusable, unreachable, notRemoved, ownServer string
		}{
			language:    lang,
			name:        in("session.assist.service.own"),
			wrongKey:    in("session.assist.service.key_refused", "service", "Groq") + " " + in("session.assist.service.says", "message", "Invalid API Key"),
			notKept:     in("session.assist.key.not_kept", "reason", "the keychain is locked"),
			noStore:     in("session.assist.key.no_store"),
			status:      in("session.assist.service.failed", "service", "Groq") + " " + in("session.assist.service.status", "status", 502),
			unusable:    in("session.assist.service.unreadable", "service", "Groq"),
			unreachable: in("session.assist.service.unreachable.reason", "service", "Groq", "reason", "no such host"),
			notRemoved:  in("session.assist.key.not_removed", "reason", "the keychain is locked"),
			ownServer:   in("session.assist.service.unreachable.reason", "service", in("session.assist.service.own"), "reason", "no such host"),
		}
		app.SetLanguage(c.language)
		says := func(what, path string, body any, want string) {
			t.Helper()
			var refused struct{ Error string }
			if status := call(t, server, path, body, &refused); status < 400 || refused.Error != want {
				t.Errorf("%s, %s: status %d, %q, not %q", c.language, what, status, refused.Error, want)
			}
		}
		var picker AssistState
		call(t, server, "/api/assist", nil, &picker)
		if got := entry(t, picker, "server").Name; got != c.name || entry(t, picker, "groq").Name != "Groq" {
			t.Errorf("%s: the server of the user's own is called %q, and Groq %q", c.language, got, entry(t, picker, "groq").Name)
		}

		answer = with(401, `{"error":{"message":"Invalid API Key","code":"invalid_api_key"}}`)
		says("a wrong key", "/api/assist/key", keyOf{"groq", "gsk-wrong"}, c.wrongKey)
		answer, kept.refuses = models, locked
		says("a key that the system does not keep", "/api/assist/key", keyOf{"groq", goodKey}, c.notKept)
		app.Models = withoutStore
		says("nowhere to keep a key", "/api/assist/key", keyOf{"groq", goodKey}, c.noStore)
		app.Models, kept.refuses = withStore, nil
		if status := call(t, server, "/api/assist/key", keyOf{"groq", goodKey}, &picker); status != http.StatusOK {
			t.Fatalf("%s: the key is not kept: status %d", c.language, status)
		}

		answer = with(502, `<html>Bad gateway</html>`)
		says("a reply without words", "/api/assist/suggest", ask{"add new_ at the start", "groq"}, c.status)
		answer = with(200, `{"choices":[]}`)
		says("an empty answer", "/api/assist/suggest", ask{"add new_ at the start", "groq"}, c.unusable)
		answer = func(string) (ai.Reply, error) { return ai.Reply{}, errors.New("no such host") }
		says("no connection", "/api/assist/suggest", ask{"add new_ at the start", "groq"}, c.unreachable)

		kept.refuses = locked
		says("a key that the system does not remove", "/api/assist/forget", keyOf{Model: "groq"}, c.notRemoved)
		kept.refuses = nil

		if status := call(t, server, "/api/assist/choose", chosen{Model: "server", Name: "llama3", Address: "http://localhost:11434/v1"}, &picker); status != http.StatusOK {
			t.Fatalf("%s: the server is not set: status %d", c.language, status)
		}
		says("no connection to the server of the user's own", "/api/assist/suggest", ask{"add new_ at the start", "server"}, c.ownServer)
		if lacks := Untranslated(c.language); len(lacks) > 0 {
			t.Errorf("%s has no words for %q", c.language, lacks)
		}
	}
}
