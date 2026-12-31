package ai

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"
)

// wire is a service for a test: it records what it is asked and answers
// from a list, the last answer again when the list ends.
type wire struct {
	t       *testing.T
	replies []Reply
	asked   []sent
}

type sent struct {
	method, address string
	header          map[string]string
	body            map[string]any
}

func (w *wire) send(ctx context.Context, method, address string, header map[string]string, body []byte) (Reply, error) {
	one := sent{method: method, address: address, header: header}
	if len(body) > 0 {
		if err := json.Unmarshal(body, &one.body); err != nil {
			w.t.Fatalf("the request is not JSON: %v", err)
		}
	}
	w.asked = append(w.asked, one)
	if len(w.replies) == 0 {
		return Reply{}, errors.New("no route to host")
	}
	reply := w.replies[0]
	if len(w.replies) > 1 {
		w.replies = w.replies[1:]
	}
	return reply, nil
}

// memory keeps keys for a test.
type memory map[string]string

func (m memory) Key(service string) (string, error) { return m[service], nil }
func (m memory) SetKey(service, key string) error   { m[service] = key; return nil }
func (m memory) ForgetKey(service string) error     { delete(m, service); return nil }

// answered is a service's reply with an answer of the model.
func answered(content string) Reply {
	body, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{
		"message": map[string]any{"role": "assistant", "content": content}, "finish_reason": "stop"}}})
	return Reply{Status: 200, Body: body}
}

func refusedWith(status int, body string) Reply { return Reply{Status: status, Body: []byte(body)} }

// service is one of the services with a key, on a wire.
func service(t *testing.T, id string, replies ...Reply) (Keyed, *wire) {
	t.Helper()
	for _, s := range Services {
		if s.Env != "" {
			t.Setenv(s.Env, "")
		}
	}
	w := &wire{t: t, replies: replies}
	p := Find(Remote(w.send, memory{id: "sk-test"}), id)
	if p == nil {
		t.Fatalf("no service %s", id)
	}
	return p.(Keyed), w
}

const prefixed = `{"actions":[{"type":"add_prefix","text":"new_","target":null}]}`

func TestARemoteModelIsHeldToTheSchema(t *testing.T) {
	p, w := service(t, "openai", answered(prefixed))
	got, err := Suggest(context.Background(), p, Request{Text: "Add new_ to the start", Names: []string{"a.txt"}})
	if err != nil {
		t.Fatal(err)
	}
	if names := renamed(t, got.Chain, "a.txt"); names[0] != "new_a.txt" {
		t.Errorf("the chain gives %v", names)
	}
	if len(w.asked) != 1 {
		t.Fatalf("%d requests, want 1", len(w.asked))
	}
	asked := w.asked[0]
	if asked.method != "POST" || asked.address != "https://api.openai.com/v1/chat/completions" {
		t.Errorf("asked %s %s", asked.method, asked.address)
	}
	if asked.header["Authorization"] != "Bearer sk-test" {
		t.Errorf("the key is not sent: %v", asked.header)
	}
	if asked.body["model"] != "gpt-6-luna" || asked.body["reasoning_effort"] != "none" || asked.body["max_completion_tokens"] == nil {
		t.Errorf("the request is %v", asked.body)
	}
	format, _ := asked.body["response_format"].(map[string]any)
	held, _ := format["json_schema"].(map[string]any)
	if format["type"] != "json_schema" || held["strict"] != true || held["schema"] == nil {
		t.Errorf("the model is not held to the schema: %v", format)
	}
	turns, _ := asked.body["messages"].([]any)
	if first, _ := turns[0].(map[string]any); len(turns) < 3 || first["role"] != "system" {
		t.Errorf("the prompt is not sent as it is: %d turns", len(turns))
	}
}

// What a service refuses is left out of the next request, and of the ones
// after it.
func TestWhatAServiceRefusesIsLeftOut(t *testing.T) {
	p, w := service(t, "groq",
		refusedWith(400, `{"error":{"message":"This model does not support response format json_schema","type":"invalid_request_error"}}`),
		refusedWith(400, `{"error":{"message":"reasoning_effort is not supported with this model"}}`),
		refusedWith(400, `{"error":{"message":"Unsupported parameter: 'max_completion_tokens'. Use 'max_tokens' instead."}}`),
		answered(prefixed))
	if _, err := p.Complete(context.Background(), ask(Request{Text: "Add new_ to the start"})); err != nil {
		t.Fatal(err)
	}
	if len(w.asked) != 4 {
		t.Fatalf("%d requests, want 4", len(w.asked))
	}
	shape := func(i int) any {
		format, _ := w.asked[i].body["response_format"].(map[string]any)
		return format["type"]
	}
	if shape(0) != "json_schema" || shape(1) != "json_object" {
		t.Errorf("the schema is not left out: %v then %v", shape(0), shape(1))
	}
	if w.asked[1].body["reasoning_effort"] != "low" || w.asked[2].body["reasoning_effort"] != nil {
		t.Errorf("reasoning_effort is not left out: %v", w.asked[2].body)
	}
	if w.asked[3].body["max_tokens"] == nil || w.asked[3].body["max_completion_tokens"] != nil {
		t.Errorf("the limit is not renamed: %v", w.asked[3].body)
	}
	// The next request starts where this one ended.
	if _, err := p.Complete(context.Background(), ask(Request{Text: "Add new_ to the start"})); err != nil {
		t.Fatal(err)
	}
	if len(w.asked) != 5 || !reflect.DeepEqual(w.asked[4].body, w.asked[3].body) {
		t.Errorf("the service is asked again what it refused")
	}
}

// A service that takes no schema at all is asked by the examples alone,
// and a refusal that is about something else is not tried again.
func TestARefusalIsNotTriedForever(t *testing.T) {
	p, w := service(t, "server", refusedWith(400, `{"error":"response_format is not supported"}`))
	if err := p.Choose("llama3", "http://localhost:11434/v1"); err != nil {
		t.Fatal(err)
	}
	_, err := p.Complete(context.Background(), ask(Request{Text: "Add new_ to the start"}))
	var failed *Failed
	if !errors.As(err, &failed) || failed.Kind != OtherFailure {
		t.Fatalf("got %v", err)
	}
	if len(w.asked) != 3 || w.asked[2].body["response_format"] != nil {
		t.Errorf("%d requests, the last with %v", len(w.asked), w.asked[len(w.asked)-1].body["response_format"])
	}

	p, w = service(t, "openai", refusedWith(500, `{"error":{"message":"The server had an error"}}`))
	if _, err := p.Complete(context.Background(), ask(Request{Text: "Add new_ to the start"})); err == nil || len(w.asked) != 1 {
		t.Errorf("%d requests, %v", len(w.asked), err)
	}
}

func TestWhyAServiceDidNotAnswer(t *testing.T) {
	cut, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": ""}, "finish_reason": "length"}}})
	declined, _ := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"content": nil, "refusal": "I can't help with that."}}}})
	for _, c := range []struct {
		name    string
		service string
		reply   Reply
		kind    Failure
		wait    int
		detail  string
	}{
		{"a wrong key", "openai", refusedWith(401, `{"error":{"message":"Incorrect API key provided","code":"invalid_api_key"}}`), KeyRefused, 0, "Incorrect API key provided"},
		// Google answers a wrong key with 400, and wraps the error in a list.
		{"a wrong key, Google", "google", refusedWith(400, `[{"error":{"code":400,"message":"API key not valid. Please pass a valid API key.","status":"INVALID_ARGUMENT"}}]`), KeyRefused, 0, "API key not valid."},
		{"too many requests", "groq", Reply{Status: 429, Header: map[string]string{"retry-after": "12"}, Body: []byte(`{"error":{"message":"Rate limit reached"}}`)}, LimitReached, 12, "Rate limit reached"},
		{"no credit", "openrouter", refusedWith(402, `{"error":{"message":"Insufficient credits","code":402}}`), NoCredit, 0, ""},
		{"no credit, OpenAI", "openai", refusedWith(429, `{"error":{"message":"You exceeded your current quota","code":"insufficient_quota"}}`), NoCredit, 0, ""},
		{"no such model", "openai", refusedWith(404, `{"error":{"message":"The model gpt-0 does not exist","code":"model_not_found"}}`), NoModel, 0, ""},
		// OpenRouter may report an error under a status of 200.
		{"an error under 200", "openrouter", refusedWith(200, `{"error":{"message":"Rate limit exceeded: free-models-per-day","code":429}}`), LimitReached, 0, ""},
		{"an answer cut short", "openai", Reply{Status: 200, Body: cut}, CutShort, 0, ""},
		{"a model that declines", "openai", Reply{Status: 200, Body: declined}, Declined, 0, "I can't help with that."},
		// What the client says itself is a kind or a number, for the window to word.
		{"a page instead of JSON", "openai", refusedWith(502, `<html>Bad gateway</html>`), OtherFailure, 0, ""},
		{"an answer that is no JSON", "openai", Reply{Status: 200, Body: []byte(`<html>Hello</html>`)}, Unreadable, 0, ""},
		{"an answer with nothing in it", "openai", Reply{Status: 200, Body: []byte(`{"choices":[]}`)}, Unreadable, 0, ""},
	} {
		p, _ := service(t, c.service, c.reply)
		_, err := p.Complete(context.Background(), ask(Request{Text: "Add new_ to the start"}))
		var failed *Failed
		if !errors.As(err, &failed) {
			t.Errorf("%s: got %v", c.name, err)
			continue
		}
		if failed.Kind != c.kind || failed.Wait != c.wait || !strings.Contains(failed.Detail, c.detail) {
			t.Errorf("%s: got %s, wait %d, %q", c.name, failed.Kind, failed.Wait, failed.Detail)
		}
		if status := map[string]int{"a page instead of JSON": 502}[c.name]; failed.Status != status || (c.detail == "" && c.kind != NoCredit && c.kind != NoModel && c.kind != LimitReached && failed.Detail != "") {
			t.Errorf("%s: got status %d and %q", c.name, failed.Status, failed.Detail)
		}
		if failed.Service != p.Service().Name || failed.Error() == "" {
			t.Errorf("%s: the failure does not name the service: %v", c.name, failed)
		}
	}

	// No answer at all.
	p, _ := service(t, "openai")
	_, err := p.Complete(context.Background(), ask(Request{Text: "Add new_ to the start"}))
	var failed *Failed
	if !errors.As(err, &failed) || failed.Kind != Unreachable {
		t.Errorf("got %v", err)
	}
	// A request that the user stopped is not a failure of the service.
	stopped, stop := context.WithCancel(context.Background())
	stop()
	if _, err := p.Complete(stopped, ask(Request{Text: "Add new_ to the start"})); !errors.Is(err, context.Canceled) {
		t.Errorf("got %v", err)
	}
}

func TestAKeyIsCheckedBeforeItIsKept(t *testing.T) {
	for _, s := range Services {
		if s.Env != "" {
			t.Setenv(s.Env, "")
		}
	}
	kept := memory{}
	w := &wire{t: t, replies: []Reply{refusedWith(401, `{"error":{"message":"Invalid API Key"}}`)}}
	p := Find(Remote(w.send, kept), "groq").(Keyed)
	if state := p.Status().State; state != NeedsKey {
		t.Fatalf("without a key the service is %s", state)
	}
	if _, err := p.Complete(context.Background(), ask(Request{Text: "x"})); err == nil || len(w.asked) != 0 {
		t.Errorf("a request went out without a key")
	}

	var failed *Failed
	if err := p.SetKey(context.Background(), " gsk-wrong "); !errors.As(err, &failed) || failed.Kind != KeyRefused {
		t.Fatalf("a wrong key: %v", err)
	}
	if len(kept) != 0 || p.Status().State != NeedsKey {
		t.Errorf("a key that the service refused is kept")
	}
	if got := w.asked[0]; got.method != "GET" || got.address != "https://api.groq.com/openai/v1/models" || got.header["Authorization"] != "Bearer gsk-wrong" {
		t.Errorf("the key is checked with %s %s %v", got.method, got.address, got.header)
	}

	w.replies = []Reply{{Status: 200, Body: []byte(`{"data":[{"id":"openai/gpt-oss-20b"}]}`)}}
	if err := p.SetKey(context.Background(), "gsk-right"); err != nil {
		t.Fatal(err)
	}
	if kept["groq"] != "gsk-right" || p.Status().State != Ready || !p.Key().Kept {
		t.Errorf("the key is not kept: %v, %s", kept, p.Status().State)
	}
	if err := p.ForgetKey(); err != nil || len(kept) != 0 || p.Status().State != NeedsKey {
		t.Errorf("the key is not forgotten: %v %v", err, kept)
	}

	// A key in the environment serves where none is kept.
	t.Setenv("GROQ_API_KEY", "gsk-env")
	if state := p.Key(); !state.Environment || state.Kept || p.Status().State != Ready {
		t.Errorf("the key of the environment is not used: %+v", state)
	}

	// A service that will not list its models may still take the key.
	w.replies = []Reply{refusedWith(403, `{"error":{"message":"Listing models is not allowed"}}`)}
	if err := p.SetKey(context.Background(), "gsk-narrow"); err != nil || kept["groq"] != "gsk-narrow" {
		t.Errorf("a key that cannot list models: %v", err)
	}
}

func TestModelsAreListed(t *testing.T) {
	// The service's own model first, then the ones without cost. What is
	// offered of a long list is in models_test.go.
	p, _ := service(t, "openrouter", Reply{Status: 200, Body: []byte(
		`{"data":[{"id":"openai/gpt-6-luna"},{"id":"meta/llama:free"},{"id":"openrouter/free"},{"id":"openai/gpt-6-luna"}]}`)})
	got, err := p.Models(context.Background())
	if want := []string{"openrouter/free", "meta/llama:free", "openai/gpt-6-luna"}; err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, %v", got, err)
	}
	// Google lists them with a prefix.
	p, _ = service(t, "google", Reply{Status: 200, Body: []byte(`{"data":[{"id":"models/gemini-3.5-flash-lite"}]}`)})
	if got, _ := p.Models(context.Background()); !reflect.DeepEqual(got, []string{"gemini-3.5-flash-lite"}) {
		t.Errorf("got %v", got)
	}
}

func TestAServerOfTheUsersOwn(t *testing.T) {
	p, w := service(t, "server", answered(prefixed))
	if p.Status().State != NeedsKey {
		t.Errorf("a server without an address is %s", p.Status().State)
	}
	for _, address := range []string{"http://example.com/v1", "ftp://localhost", "localhost:1234"} {
		if err := p.Choose("llama3", address); err == nil {
			t.Errorf("%s is taken as an address", address)
		}
	}
	if err := p.Choose("llama3", "http://localhost:11434/v1/"); err != nil {
		t.Fatal(err)
	}
	if p.Status().State != Ready || p.Base() != "http://localhost:11434/v1" || p.Model() != "llama3" {
		t.Errorf("the server is %s at %s with %s", p.Status().State, p.Base(), p.Model())
	}
	if _, err := p.Complete(context.Background(), ask(Request{Text: "Add new_ to the start"})); err != nil {
		t.Fatal(err)
	}
	if got := w.asked[0]; got.address != "http://localhost:11434/v1/chat/completions" || got.body["model"] != "llama3" {
		t.Errorf("asked %s for %v", got.address, got.body["model"])
	}

	// The other services keep their address, whatever is chosen.
	p, _ = service(t, "openai")
	if err := p.Choose("gpt-6", "http://localhost:1/v1"); err != nil {
		t.Fatal(err)
	}
	if p.Base() != "https://api.openai.com/v1" || p.Model() != "gpt-6" {
		t.Errorf("OpenAI is asked at %s for %s", p.Base(), p.Model())
	}
	if err := p.Choose("", ""); err != nil || p.Model() != "gpt-6-luna" {
		t.Errorf("the model is %s, want the service's own", p.Model())
	}
}

// The strict schema asks for every attribute, and for nothing a service
// is known to refuse.
func TestTheStrictSchema(t *testing.T) {
	var schema struct {
		Properties struct {
			Actions struct {
				Items struct {
					AnyOf []struct {
						Properties           map[string]json.RawMessage `json:"properties"`
						Required             []string                   `json:"required"`
						AdditionalProperties *bool                      `json:"additionalProperties"`
					} `json:"anyOf"`
				} `json:"items"`
			} `json:"actions"`
		} `json:"properties"`
	}
	raw := strictSchemaOf(menu)
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatal(err)
	}
	if len(schema.Properties.Actions.Items.AnyOf) != len(menu) {
		t.Fatalf("%d actions, want %d", len(schema.Properties.Actions.Items.AnyOf), len(menu))
	}
	for i, action := range schema.Properties.Actions.Items.AnyOf {
		if len(action.Required) != len(action.Properties) || action.AdditionalProperties == nil || *action.AdditionalProperties {
			t.Errorf("%s: %d of %d attributes are required", menu[i].typ, len(action.Required), len(action.Properties))
		}
	}
	for _, word := range []string{`"const"`, `"minItems"`, `"maxItems"`, `"oneOf"`, `"nullable"`} {
		if strings.Contains(string(raw), word) {
			t.Errorf("the strict schema uses %s", word)
		}
	}
}

// An answer in the strict form is the same chain once its nulls are out.
func TestNullsAreTakenOut(t *testing.T) {
	strict := `Here it is: {"actions":[{"type":"replace","find":" ","with":"_","ignore_case":null,"occurrence":null,"target":null},{"type":"add_prefix","text":"x","target":"name"}]}`
	chain, problems := read(WithoutNulls(strict))
	if len(problems) != 0 {
		t.Fatalf("the answer is refused: %v", problems)
	}
	if got := renamed(t, chain, "a b.txt"); got[0] != "xa_b.txt" {
		t.Errorf("got %v", got)
	}
	if got := WithoutNulls("no JSON here"); got != "no JSON here" {
		t.Errorf("got %q", got)
	}
	// Big numbers stay as they are written.
	if got := WithoutNulls(`{"n":12345678901234567890,"x":null}`); got != `{"n":12345678901234567890}` {
		t.Errorf("got %s", got)
	}
}

func TestCustomKeysStayWithTheirServer(t *testing.T) {
	ctx := context.Background()
	w := &wire{t: t, replies: []Reply{answered("ok")}}
	store := memory{"server": "legacy-unbound"}
	provider := func() Keyed { return Find(Remote(w.send, store), "server").(Keyed) }
	p := provider()
	const first = "https://first.example/v1"
	choose := func(base string) {
		t.Helper()
		if err := p.Choose("model", base); err != nil {
			t.Fatal(err)
		}
	}
	choose(first + "/")
	if p.Key().Kept {
		t.Error("used an unbound legacy key")
	}
	if err := p.SetKey(ctx, "only-first"); err != nil {
		t.Fatal(err)
	}
	for _, base := range []string{"https://other.example/v1", "https://first.example/v2", "http://localhost:11434/v1"} {
		choose(base)
		if p.Key().Kept {
			t.Errorf("another server's key is shown at %s", base)
		}
		_, _ = p.Models(ctx)
		if _, err := p.Complete(ctx, Prompt{}); err != nil {
			t.Fatal(err)
		}
		for _, req := range w.asked[len(w.asked)-2:] {
			if req.header["Authorization"] != "" {
				t.Errorf("sent a key to %s", req.address)
			}
		}
	}
	p = provider()
	choose(first)
	if !p.Key().Kept {
		t.Fatal("lost the key after restart")
	}
	if _, err := p.Complete(ctx, Prompt{}); err != nil {
		t.Fatal(err)
	}
	if w.asked[len(w.asked)-1].header["Authorization"] != "Bearer only-first" {
		t.Fatal("wrong key")
	}
	if err := p.ForgetKey(); err != nil || p.Key().Kept {
		t.Fatalf("forget: %v", err)
	}
}

func TestCustomAddressHoldsNoCredentials(t *testing.T) {
	p, _ := service(t, "server")
	for _, base := range []string{"https://user:secret@host.example/v1", "https://host.example/v1?key=secret", "https://host.example/v1#secret", "https://host.example/v1?", "https://host.example/v1#"} {
		if err := p.Choose("model", base); !errors.Is(err, ErrAddressExtras) || p.Base() != "" {
			t.Errorf("%s: %v, kept as %q", base, err, p.Base())
		}
	}
}

// A server of the user's own is set whole, or not at all: a key that the
// new address refuses, or one that cannot be asked about, leaves the
// address, the model and the key that were set before.
func TestAServerIsSetWholeOrNotAtAll(t *testing.T) {
	ctx := context.Background()
	const first, second = "https://first.example/v1", "https://second.example/v1"
	store := memory{}
	listed := Reply{Status: 200, Body: []byte(`{"data":[{"id":"llama3"}]}`)}
	w := &wire{t: t, replies: []Reply{listed}}
	p := Find(Remote(w.send, store), "server").(Server)
	if err := p.SetServer(ctx, "llama3", first+"/", " first-key "); err != nil {
		t.Fatal(err)
	}
	if p.Base() != first || p.Model() != "llama3" || !p.Key().Kept || len(store) != 1 {
		t.Fatalf("once it is set: %s, %s, key kept %v, the store %v", p.Base(), p.Model(), p.Key().Kept, store)
	}
	unchanged := func(what string, err error) {
		t.Helper()
		if p.Base() != first || p.Model() != "llama3" || !p.Key().Kept || len(store) != 1 {
			t.Errorf("%s (%v) left %s, %s, key kept %v, the store %v", what, err, p.Base(), p.Model(), p.Key().Kept, store)
		}
	}

	// The key is asked about at the address that is being set, not at the one before.
	var failed *Failed
	w.replies = []Reply{refusedWith(401, `{"error":{"message":"Invalid API Key"}}`)}
	err := p.SetServer(ctx, "mistral", second, "wrong-key")
	if !errors.As(err, &failed) || failed.Kind != KeyRefused {
		t.Fatalf("a key that the server refuses: %v", err)
	}
	if got := w.asked[len(w.asked)-1]; got.address != second+"/models" || got.header["Authorization"] != "Bearer wrong-key" {
		t.Errorf("the key was asked about with %s %v", got.address, got.header)
	}
	unchanged("a key that the server refuses", err)

	w.replies = nil
	if err = p.SetServer(ctx, "mistral", second, "any-key"); !errors.As(err, &failed) || failed.Kind != Unreachable {
		t.Fatalf("a server that does not answer: %v", err)
	}
	unchanged("a server that does not answer", err)

	asked := len(w.asked)
	if err = p.SetServer(ctx, "mistral", "https://second.example/v1?key=secret", "any-key"); !errors.Is(err, ErrAddressExtras) || len(w.asked) != asked {
		t.Errorf("an address with more than an address: %v, %d requests", err, len(w.asked)-asked)
	}
	unchanged("an address that is refused", err)
	if err = p.SetServer(ctx, "mistral", " ", "any-key"); !errors.Is(err, ErrNoAddress) {
		t.Errorf("no address: %v", err)
	}
	unchanged("no address", err)

	// A new key for the same address takes the place of the one before.
	w.replies = []Reply{listed, answered("ok")}
	if err = p.SetServer(ctx, "mistral", first, "newer-key"); err != nil || p.Model() != "mistral" || len(store) != 1 {
		t.Fatalf("a new key for the same server: %v, %s, the store %v", err, p.Model(), store)
	}
	if _, err = p.Complete(ctx, Prompt{}); err != nil || w.asked[len(w.asked)-1].header["Authorization"] != "Bearer newer-key" {
		t.Errorf("the server is asked with %v (%v)", w.asked[len(w.asked)-1].header, err)
	}

	// Without a key the server is asked nothing, and the key of its address stays.
	asked = len(w.asked)
	if err = p.SetServer(ctx, "llama3", second, ""); err != nil || p.Base() != second || p.Key().Kept || len(w.asked) != asked {
		t.Errorf("another server without a key: %v, %s, key kept %v, %d requests", err, p.Base(), p.Key().Kept, len(w.asked)-asked)
	}
	if err = p.SetServer(ctx, "llama3", first, ""); err != nil || !p.Key().Kept || len(store) != 1 {
		t.Errorf("back at the first server: %v, key kept %v, the store %v", err, p.Key().Kept, store)
	}
}
