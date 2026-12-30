package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"brr/core"
)

// The accuracy test, with a real model: the requests of spikes/ai-accuracy,
// each answered by Suggest and judged by the engine. A request passes when
// its chain gives exactly the expected names.
//
// It needs the helper and a model file, so it runs only when asked:
//
//	BRR_AI_EVAL=<ai folder> [BRR_AI_EVAL_MODEL=qwen3-0.6b] [BRR_AI_EVAL_SET=dev|more|fresh|order] go test ./ai -run Accuracy -v
//
// BRR_AI_EVAL_MODEL=apple asks the model built into macOS instead, which
// needs no file. BRR_AI_EVAL_ONLY=<id> asks one request of the set.
//
// BRR_AI_EVAL_MODEL=<file>.gguf asks a model file that is not on offer,
// in the folder's models/, as a Qwen model. BRR_AI_EVAL_WHOLE=menu tells
// the model the whole menu whatever the request says, and =examples every
// worked example as well.
//
// BRR_AI_EVAL_MODEL=<service> asks a service on the internet, by its id
// in Services, with the key in that service's environment variable; it
// needs no folder, and each request costs what a small request costs.
// <service>:<model> asks another of its models, and BRR_AI_EVAL_ADDRESS
// is the address of a server of the user's own ("server"). A service gets
// the full prompt; BRR_AI_EVAL_PROMPT=short asks it with the short one,
// to compare the two. BRR_AI_EVAL_EVERY=7s waits that long between two
// requests, for a service that takes only so many a minute; a limit that
// is reached all the same is waited out when the wait is short.
//
// BRR_AI_EVAL_TRY=off measures a model whose answers are not tried on the
// names: an action that finds nothing does not go back to it.
//
// The folder is laid out as the app keeps it: llama-<build>/ and models/.
func TestAccuracy(t *testing.T) {
	dir := os.Getenv("BRR_AI_EVAL")
	id, set := os.Getenv("BRR_AI_EVAL_MODEL"), os.Getenv("BRR_AI_EVAL_SET")
	if dir == "" && id == "" {
		t.Skip("set BRR_AI_EVAL to the folder that holds the helper and the models, or BRR_AI_EVAL_MODEL to a service")
	}
	if id == "" {
		id = Models[0].ID
	}
	if set == "" {
		set = "test"
	}
	var model Provider
	for _, m := range Models {
		if m.ID == id {
			model = &llama{dir: dir, model: m, platform: runtime.GOOS + "/" + runtime.GOARCH}
		}
	}
	if id == "apple" { // the system's own model: the folder is not used
		model = system()
	}
	if strings.HasSuffix(id, ".gguf") { // a model file that is not on offer
		file := File{Name: id}
		if info, err := os.Stat(filepath.Join(dir, "models", id)); err == nil {
			file.Bytes = info.Size()
		}
		model = &llama{dir: dir, model: Model{ID: id, Name: id, Template: chatML, File: file},
			platform: runtime.GOOS + "/" + runtime.GOARCH}
	}
	if service, named, _ := strings.Cut(id, ":"); model == nil {
		if remote, ok := Find(Remote(overHTTP(), nil), service).(Keyed); ok {
			if err := remote.Choose(named, os.Getenv("BRR_AI_EVAL_ADDRESS")); err != nil {
				t.Fatal(err)
			}
			model, id = remote, service+":"+remote.Model()
		}
	}
	everything = os.Getenv("BRR_AI_EVAL_WHOLE")
	untried = os.Getenv("BRR_AI_EVAL_TRY") == "off"
	defer func() { everything, untried = "", false }()
	if model == nil {
		t.Fatalf("there is no model %q", id)
	}
	if os.Getenv("BRR_AI_EVAL_PROMPT") == "short" {
		model, id = shortly{model}, id+", short prompt"
	}
	if status := model.Status(); status.State != Ready {
		t.Fatalf("%s is not ready in %s: %+v", id, dir, status)
	}
	sets := cases(t)
	passed, byLevel, total := 0, map[string][2]int{}, 0
	var slowest time.Duration
	started := time.Now()
	only := os.Getenv("BRR_AI_EVAL_ONLY") // one request, by its id
	// A pause between two requests, such as 7s, for a service that takes
	// only so many a minute.
	every, _ := time.ParseDuration(os.Getenv("BRR_AI_EVAL_EVERY"))
	for _, c := range sets[set] {
		if only != "" && c.ID != only {
			continue
		}
		total++
		level := byLevel[c.Level]
		level[1]++
		if every > 0 && total > 1 {
			time.Sleep(every)
		}
		asked := time.Now()
		got, err := Suggest(context.Background(), model, Request{Text: c.Request, Names: c.Names})
		// A service that takes no more requests for now says how long to
		// wait: a short wait is waited out, a long one ends the test.
		for try := 0; try < 5; try++ {
			var failed *Failed
			if !errors.As(err, &failed) || failed.Kind != LimitReached {
				break
			}
			if failed.Wait <= 0 || failed.Wait > 90 {
				t.Fatalf("%s: %v", c.ID, err)
			}
			time.Sleep(time.Duration(failed.Wait+1) * time.Second)
			asked = time.Now()
			got, err = Suggest(context.Background(), model, Request{Text: c.Request, Names: c.Names})
		}
		took := time.Since(asked)
		slowest = max(slowest, took)
		result := "invalid"
		var shown string
		if err != nil {
			shown = err.Error()
		} else {
			var out json.RawMessage
			out, _ = json.Marshal(json.RawMessage(answerOf(got.Raw)))
			shown = string(out)
			result = "wrong"
			if names := renamed(t, got.Chain, c.Names...); slices.Equal(names, c.Expected) {
				result = "pass"
				passed++
				level[0]++
			} else {
				shown += "  got " + toJSON(names) + " expected " + toJSON(c.Expected)
			}
			if got.Attempts > 1 {
				shown += "  (second answer)"
			}
		}
		byLevel[c.Level] = level
		t.Logf("%s %-6s %-7s %5.1fs  %s", c.ID, c.Level, result, took.Seconds(), shown)
	}
	if everything != "" {
		id += ", whole " + everything
	}
	if untried {
		id += ", answers not tried"
	}
	t.Logf("%s, %s set: %d/%d correct (easy %v, medium %v, hard %v); %.1fs per request, slowest %.1fs",
		id, set, passed, total, byLevel["easy"], byLevel["medium"], byLevel["hard"],
		time.Since(started).Seconds()/float64(max(total, 1)), slowest.Seconds())
}

// shortly is a model that is asked with the short prompt, whatever it is.
type shortly struct{ Provider }

func (s shortly) Info() Info {
	info := s.Provider.Info()
	info.Full = false
	return info
}

// overHTTP sends a request to a service, as the app does: it follows no
// redirect, and reads a few megabytes of the answer at most.
func overHTTP() Send {
	client := &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	return func(ctx context.Context, method, address string, header map[string]string, body []byte) (Reply, error) {
		request, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
		if err != nil {
			return Reply{}, err
		}
		for name, value := range header {
			request.Header.Set(name, value)
		}
		response, err := client.Do(request)
		if err != nil {
			return Reply{}, err
		}
		defer response.Body.Close()
		answer, err := io.ReadAll(io.LimitReader(response.Body, 4<<20))
		if err != nil {
			return Reply{}, err
		}
		reply := Reply{Status: response.StatusCode, Header: map[string]string{}, Body: answer}
		for name := range response.Header {
			reply.Header[strings.ToLower(name)] = response.Header.Get(name)
		}
		return reply, nil
	}
}

// request is one request of the accuracy test.
type request struct {
	ID, Level, Request string
	Names, Expected    []string
	// Answer is a chain that does it, where the file gives one.
	Answer json.RawMessage
}

// cases reads the requests: the dev and test sets of the spike, and two
// sets that ask for what the first menu could not do: "more", which the
// menu was tuned on, and "fresh", written before that and kept apart.
// "order" asks for what the full prompt is for: actions whose order is
// not the order of the request's words, and patterns.
func cases(t *testing.T) map[string][]request {
	sets := map[string][]request{}
	for _, file := range []string{"../spikes/ai-accuracy/cases.json", "testdata/cases.json"} {
		data, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		var read map[string][]request
		if err := json.Unmarshal(data, &read); err != nil {
			t.Fatal(file, err)
		}
		for set, requests := range read {
			sets[set] = append(sets[set], requests...)
		}
	}
	return sets
}

// Every request of the sets "more", "fresh" and "order" can be done: the
// answer given with it is one the menu allows, and gives the expected names.
func TestTheExtraRequestsCanBeDone(t *testing.T) {
	sets := cases(t)
	for _, c := range slices.Concat(sets["more"], sets["fresh"], sets["order"]) {
		chain, problems := read(string(c.Answer))
		if core.HasErrors(problems) {
			t.Errorf("%s: %v", c.ID, problems)
			continue
		}
		if names := renamed(t, chain, c.Names...); !slices.Equal(names, c.Expected) {
			t.Errorf("%s: %v, expected %v", c.ID, names, c.Expected)
		}
	}
}

func toJSON(v any) string {
	out, _ := json.Marshal(v)
	return string(out)
}
