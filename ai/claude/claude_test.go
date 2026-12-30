package claude

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"

	"brr/ai"
)

// wire is Anthropic's API for a test: it records what it is asked and
// answers from a list, the last answer again when the list ends.
type wire struct {
	t       *testing.T
	replies []reply
	asked   []sent
}

type reply struct {
	status int
	header map[string]string
	body   string
}

type sent struct {
	method, path string
	header       http.Header
	body         map[string]any
}

func (w *wire) RoundTrip(r *http.Request) (*http.Response, error) {
	one := sent{method: r.Method, path: r.URL.Host + r.URL.Path, header: r.Header}
	if r.Body != nil {
		raw, _ := io.ReadAll(r.Body)
		if len(raw) > 0 {
			if err := json.Unmarshal(raw, &one.body); err != nil {
				w.t.Fatalf("the request is not JSON: %v", err)
			}
		}
	}
	w.asked = append(w.asked, one)
	if len(w.replies) == 0 {
		return nil, errors.New("no route to host")
	}
	next := w.replies[0]
	if len(w.replies) > 1 {
		w.replies = w.replies[1:]
	}
	header := http.Header{"Content-Type": {"application/json"}}
	for name, value := range next.header {
		header.Set(name, value)
	}
	return &http.Response{StatusCode: next.status, Header: header, Body: io.NopCloser(bytes.NewBufferString(next.body)), Request: r}, nil
}

type memory map[string]string

func (m memory) Key(service string) (string, error) { return m[service], nil }
func (m memory) SetKey(service, key string) error   { m[service] = key; return nil }
func (m memory) ForgetKey(service string) error     { delete(m, service); return nil }

// said is a reply of Claude's that stopped for a reason.
func said(text, stop string) reply {
	body, _ := json.Marshal(map[string]any{
		"id": "msg_1", "type": "message", "role": "assistant", "model": "claude-opus-5-6",
		"content":     []any{map[string]any{"type": "thinking", "thinking": "", "signature": "s"}, map[string]any{"type": "text", "text": text}},
		"stop_reason": stop, "stop_details": nil,
		"usage": map[string]any{"input_tokens": 10, "output_tokens": 10},
	})
	return reply{status: 200, body: string(body)}
}

func refused(status int, kind, message string) reply {
	body, _ := json.Marshal(map[string]any{"type": "error", "error": map[string]any{"type": kind, "message": message}})
	return reply{status: status, body: string(body)}
}

func claude(t *testing.T, replies ...reply) (ai.Keyed, *wire) {
	t.Helper()
	t.Setenv("ANTHROPIC_API_KEY", "")
	w := &wire{t: t, replies: replies}
	return New(&http.Client{Transport: w}, memory{"claude": "sk-ant-test"}).(ai.Keyed), w
}

const prefixed = `{"actions":[{"type":"add_prefix","text":"new_","target":null}]}`

var request = ai.Request{Text: "Add new_ to the start", Names: []string{"a.txt"}}

func TestClaudeIsHeldToTheSchema(t *testing.T) {
	p, w := claude(t, said(prefixed, "end_turn"))
	got, err := ai.Suggest(context.Background(), p, request)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Chain.Actions) != 1 || got.Chain.Actions[0].Action.Type() != "add_prefix" {
		t.Errorf("the chain is %s", got.Raw)
	}
	if len(w.asked) != 1 {
		t.Fatalf("%d requests, want 1", len(w.asked))
	}
	asked := w.asked[0]
	if asked.method != "POST" || asked.path != "api.anthropic.com/v1/messages" {
		t.Errorf("asked %s %s", asked.method, asked.path)
	}
	if asked.header.Get("Authorization") != "Bearer sk-ant-test" {
		t.Errorf("the key is not sent: %v", asked.header)
	}
	if !strings.Contains(asked.header.Get("Anthropic-Beta"), "server-side-fallback-2026-07-01") || asked.body["fallbacks"] != "default" {
		t.Errorf("no fallbacks: %q, %v", asked.header.Get("Anthropic-Beta"), asked.body["fallbacks"])
	}
	if asked.body["model"] != "claude-opus-5-6" || asked.body["thinking"] != nil || asked.body["temperature"] != nil {
		t.Errorf("the request is for %v, thinking %v", asked.body["model"], asked.body["thinking"])
	}
	output, _ := asked.body["output_config"].(map[string]any)
	format, _ := output["format"].(map[string]any)
	if output["effort"] != "low" || format["type"] != "json_schema" || format["schema"] == nil {
		t.Errorf("the model is not held to the schema: %v", output)
	}
	// The instructions are the system prompt; the examples and the request are turns.
	system, _ := asked.body["system"].([]any)
	turns, _ := asked.body["messages"].([]any)
	if len(system) != 1 || len(turns) < 3 || len(turns)%2 != 1 {
		t.Fatalf("%d system blocks and %d turns", len(system), len(turns))
	}
	for i, turn := range turns {
		want := []string{"user", "assistant"}[i%2]
		if role := turn.(map[string]any)["role"]; role != want {
			t.Errorf("turn %d is of the %v, want %s", i, role, want)
		}
	}
}

func TestWhatClaudeRefusesIsLeftOut(t *testing.T) {
	p, w := claude(t,
		refused(400, "invalid_request_error", "fallbacks: this model does not support fallbacks"),
		refused(400, "invalid_request_error", "output_config.effort is not supported by this model"),
		refused(400, "invalid_request_error", "Schema is too complex for compilation."),
		said(prefixed, "end_turn"))
	if err := p.Choose("claude-haiku-4-5", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := ai.Suggest(context.Background(), p, request); err != nil {
		t.Fatal(err)
	}
	if len(w.asked) != 4 {
		t.Fatalf("%d requests, want 4", len(w.asked))
	}
	last := w.asked[3]
	if last.body["fallbacks"] != nil || last.header.Get("Anthropic-Beta") != "" || last.body["output_config"] != nil || last.body["model"] != "claude-haiku-4-5" {
		t.Errorf("the last request still has %v, %v", last.body["fallbacks"], last.body["output_config"])
	}
	// The next request starts where this one ended.
	if _, err := ai.Suggest(context.Background(), p, request); err != nil || len(w.asked) != 5 {
		t.Errorf("%d requests, %v", len(w.asked), err)
	}
}

func TestWhyClaudeDidNotAnswer(t *testing.T) {
	for _, c := range []struct {
		name     string
		replies  []reply
		kind     ai.Failure
		wait     int
		requests int
	}{
		{"a wrong key", []reply{refused(401, "authentication_error", "invalid x-api-key")}, ai.KeyRefused, 0, 1},
		{"no credit", []reply{refused(400, "invalid_request_error", "Your credit balance is too low to access the Anthropic API.")}, ai.NoCredit, 0, 1},
		{"too many requests", []reply{{status: 429, header: map[string]string{"retry-after": "7"},
			body: `{"type":"error","error":{"type":"rate_limit_error","message":"Rate limited"}}`}}, ai.LimitReached, 7, 1},
		{"overloaded", []reply{refused(529, "overloaded_error", "Overloaded")}, ai.LimitReached, 0, 1},
		{"no such model", []reply{refused(404, "not_found_error", "model: claude-none")}, ai.NoModel, 0, 1},
		{"a request it declines", []reply{said("", "refusal")}, ai.Declined, 0, 1},
		{"an answer cut short", []reply{said(`{"actions":[`, "max_tokens")}, ai.CutShort, 0, 1},
		// An answer that broke the schema is asked for once more.
		{"an answer off the schema", []reply{said("", "schema_enforcement_failed")}, ai.Unreadable, 0, 2},
		{"no answer at all", nil, ai.Unreachable, 0, 1},
	} {
		p, w := claude(t, c.replies...)
		_, err := p.Complete(context.Background(), ai.Prompt{Messages: []ai.Message{{Role: "user", Content: "x"}}})
		var failed *ai.Failed
		if !errors.As(err, &failed) {
			t.Errorf("%s: got %v", c.name, err)
			continue
		}
		if failed.Kind != c.kind || failed.Wait != c.wait || len(w.asked) != c.requests || failed.Service != "Claude" {
			t.Errorf("%s: got %s, wait %d, after %d requests: %v", c.name, failed.Kind, failed.Wait, len(w.asked), failed)
		}
	}

	p, w := claude(t, said("", "schema_enforcement_failed"), said(prefixed, "end_turn"))
	if got, err := p.Complete(context.Background(), ai.Prompt{Messages: []ai.Message{{Role: "user", Content: "x"}}}); err != nil || len(w.asked) != 2 || !strings.Contains(got, "add_prefix") {
		t.Errorf("a second try after a broken schema: %q, %v", got, err)
	}

	stopped, stop := context.WithCancel(context.Background())
	stop()
	if _, err := p.Complete(stopped, ai.Prompt{Messages: []ai.Message{{Role: "user", Content: "x"}}}); !errors.Is(err, context.Canceled) {
		t.Errorf("a request that was stopped: %v", err)
	}
}

func TestTheKey(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "")
	// Another sign-in of this computer is not a key the user gave the app.
	t.Setenv("ANTHROPIC_AUTH_TOKEN", "token-of-something-else")
	kept := memory{}
	w := &wire{t: t, replies: []reply{refused(401, "authentication_error", "invalid x-api-key")}}
	p := New(&http.Client{Transport: w}, kept).(ai.Keyed)
	if p.Status().State != ai.NeedsKey {
		t.Fatalf("without a key Claude is %s", p.Status().State)
	}
	if _, err := p.Complete(context.Background(), ai.Prompt{}); err == nil || len(w.asked) != 0 {
		t.Errorf("a request went out without a key")
	}

	var failed *ai.Failed
	if err := p.SetKey(context.Background(), "sk-ant-wrong"); !errors.As(err, &failed) || failed.Kind != ai.KeyRefused || len(kept) != 0 {
		t.Fatalf("a wrong key: %v, kept %v", err, kept)
	}
	if got := w.asked[0]; got.method != "GET" || got.path != "api.anthropic.com/v1/models" || got.header.Get("Authorization") != "Bearer sk-ant-wrong" {
		t.Errorf("the key is checked with %s %s %v", got.method, got.path, got.header)
	}

	w.replies = []reply{{status: 200, body: `{"data":[{"id":"claude-opus-5-6","type":"model"},{"id":"claude-haiku-5-5","type":"model"}],"has_more":false}`}}
	if err := p.SetKey(context.Background(), " sk-ant-right "); err != nil || kept["claude"] != "sk-ant-right" || p.Status().State != ai.Ready {
		t.Fatalf("a good key: %v, kept %v", err, kept)
	}
	// Its own model first, then the newest. One on its way out, one that
	// answers no more and a dated copy of one listed are not offered.
	w.replies = []reply{{status: 200, body: `{"data":[
		{"id":"claude-haiku-5-5","type":"model","created_at":"2026-09-01T00:00:00Z","lifecycle":"active"},
		{"id":"claude-haiku-5-5-20260901","type":"model","created_at":"2026-09-01T00:00:00Z","lifecycle":"active"},
		{"id":"claude-sonnet-5-6","type":"model","created_at":"2026-11-01T00:00:00Z","lifecycle":"active"},
		{"id":"claude-opus-5-6","type":"model","created_at":"2026-10-01T00:00:00Z","lifecycle":"active"},
		{"id":"claude-opus-4-6","type":"model","created_at":"2026-02-01T00:00:00Z","lifecycle":"deprecated"},
		{"id":"claude-3-haiku-20240307","type":"model","created_at":"2024-03-07T00:00:00Z","lifecycle":"retired"}],"has_more":false}`}}
	if got, err := p.Models(context.Background()); err != nil || strings.Join(got, " ") != "claude-opus-5-6 claude-sonnet-5-6 claude-haiku-5-5" {
		t.Errorf("the models are %v, %v", got, err)
	}
	if err := p.ForgetKey(); err != nil || len(kept) != 0 || p.Status().State != ai.NeedsKey {
		t.Errorf("the key is not forgotten: %v", err)
	}

	t.Setenv("ANTHROPIC_API_KEY", "sk-ant-env")
	if state := p.Key(); !state.Environment || p.Status().State != ai.Ready {
		t.Errorf("the key of the environment is not used: %+v", state)
	}
}
