package ai

import (
	"context"
	"os"
	"reflect"
	"strings"
	"testing"
)

// shortlist is what a service offers for a list it answers with: a file of
// testdata, which is what the real service listed, cut to the fields read.
func shortlist(t *testing.T, id, file string) []string {
	t.Helper()
	body, err := os.ReadFile("testdata/" + file)
	if err != nil {
		t.Fatal(err)
	}
	p, _ := service(t, id, Reply{Status: 200, Body: body})
	got, err := p.Models(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestAFewModelsOfOpenAI(t *testing.T) {
	// 95 are listed: the ones that speak, listen, draw, search or judge go,
	// and so do the dated copies and the ones with a day to be switched off.
	got := strings.Join(shortlist(t, "openai", "models-openai.json"), " ")
	want := "gpt-6-luna gpt-6.3-astra gpt-6.2-sol gpt-6.2-astra gpt-6.1-terra gpt-6.1-sol gpt-6-sol gpt-6-astra gpt-5.6-luna gpt-5.6-terra"
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestAFewModelsOfOpenRouter(t *testing.T) {
	got := shortlist(t, "openrouter", "models-openrouter.json")
	if len(got) != Shown || got[0] != "openrouter/free" {
		t.Fatalf("got %v", got)
	}
	for _, id := range got[1:] {
		if !strings.HasSuffix(id, ":free") {
			t.Errorf("%s comes before the ones without cost", id)
		}
	}
	// Its list says what a model gives and takes: one that cannot be held
	// to a schema is left out, though it is free.
	for _, id := range got {
		if id == "scaledown/toolcall:free" || id == "nvidia/nemotron-3.5-lightning:free" {
			t.Errorf("%s is offered and takes no schema", id)
		}
	}
}

func TestTheFewModels(t *testing.T) {
	few := func(offers []Offer, keep ...string) string { return strings.Join(Few(offers, keep...), " ") }
	ids := func(names ...string) (out []Offer) {
		for _, name := range names {
			out = append(out, Offer{ID: name})
		}
		return out
	}
	for _, c := range []struct {
		says   string
		offers []Offer
		keep   []string
		want   string
	}{
		{"not for text", ids("gemini-3.5-pro", "gemini-3.5-flash-tts", "gemini-embedding-001", "imagen-5", "veo-4", "whisper-large-v3",
			"meta-llama/llama-guard-4-12b", "text-embedding-3-small", "rerank-v4", "gemini-3.5-flash-image", "gemini-live-3"), nil, "gemini-3.5-pro"},
		{"a dated copy of one listed", ids("gpt-5.5", "gpt-5.5-2026-04-23", "claude-haiku-4-5", "claude-haiku-4-5-20251001", "gemini-3-flash", "gemini-3-flash-001"),
			nil, "gpt-5.5 gemini-3-flash claude-haiku-4-5"},
		{"a dated one alone stays", ids("claude-haiku-4-5-20251001"), nil, "claude-haiku-4-5-20251001"},
		{"on its way out", []Offer{{ID: "a", Ends: true}, {ID: "b", Inactive: true}, {ID: "c"}}, nil, "c"},
		{"the newest first", []Offer{{ID: "old", Created: 1}, {ID: "new", Created: 3}, {ID: "mid", Created: 2}}, nil, "new mid old"},
		{"the ones without cost first", []Offer{{ID: "paid", Created: 9}, {ID: "free", Free: true}}, nil, "free paid"},
		{"what is kept comes first, whatever it is", []Offer{{ID: "new", Created: 3}, {ID: "own"}, {ID: "chosen-tts", Ends: true}},
			[]string{"own", "chosen-tts"}, "own chosen-tts new"},
		{"what is kept is not made up", ids("a"), []string{"own", "own"}, "a"},
		{"the family of the service's own", ids("gemma-4-31b-it", "gemini-3.5-pro", "gemini-3.5-flash-lite", "gemini-2.5-flash"), []string{"gemini-3.5-flash-lite"},
			"gemini-3.5-flash-lite gemini-3.5-pro gemini-2.5-flash gemma-4-31b-it"},
		{"gives more than text", []Offer{{ID: "a", Output: []string{"text", "image"}}, {ID: "b", Output: []string{"text"}}}, nil, "b"},
		{"cannot be held to a schema", []Offer{{ID: "a", Takes: []string{"tools"}}, {ID: "b", Takes: []string{"response_format"}}, {ID: "c", Takes: []string{}}}, nil, "b"},
		{"listed twice, and as Google does", ids("models/gemini-3.5-pro", "gemini-3.5-pro", ""), nil, "gemini-3.5-pro"},
	} {
		if got := few(c.offers, c.keep...); got != c.want {
			t.Errorf("%s: got %q, want %q", c.says, got, c.want)
		}
	}
	var many []Offer
	for i := 0; i < 3*Shown; i++ {
		many = append(many, Offer{ID: "m" + string(rune('a'+i))})
	}
	if got := Few(many); len(got) != Shown {
		t.Errorf("%d are offered of %d", len(got), len(many))
	}
}

func TestAServerOfTheUsersOwnListsAllItHolds(t *testing.T) {
	var body strings.Builder
	var want []string
	body.WriteString(`{"object":"list","data":[`)
	for i := 0; i < 2*Shown; i++ {
		id := "model-" + string(rune('a'+i))
		want = append(want, id)
		if i > 0 {
			body.WriteString(",")
		}
		body.WriteString(`{"id":"` + id + `","object":"model","created":"not a number","owned_by":"library"}`)
	}
	body.WriteString(`,{"id":"nomic-embed-text"}]}`)
	want = append(want, "nomic-embed-text")
	p, _ := service(t, "server", Reply{Status: 200, Body: []byte(body.String())})
	if err := p.Choose("", "http://localhost:11434/v1"); err != nil {
		t.Fatal(err)
	}
	if got, err := p.Models(context.Background()); err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("got %v, %v", got, err)
	}
}
