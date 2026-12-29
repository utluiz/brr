package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

// A service on the internet, asked for real: the one thing the tests with
// a stand-in cannot show. It runs only when it is asked to:
//
//	BRR_AI_LIVE=openai OPENAI_API_KEY=… go test ./ai -run LiveService -v
//
// BRR_AI_LIVE is the id of one of Services, and the key is read from that
// service's environment variable. BRR_AI_LIVE_MODEL asks another of its
// models; BRR_AI_LIVE_ADDRESS is the address of a server of the user's
// own ("server"). The test lists the service's models and sends one short
// request with two made-up names: it costs what one small request costs.
// It logs what each request carried and how it was answered, never the key.
func TestLiveService(t *testing.T) {
	id := os.Getenv("BRR_AI_LIVE")
	if id == "" {
		t.Skip("set BRR_AI_LIVE to the id of a service, and its key in the environment, to ask it for real")
	}
	client := &http.Client{Timeout: 2 * time.Minute, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	send := func(ctx context.Context, method, address string, header map[string]string, body []byte) (Reply, error) {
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
		// Which of the things a service may refuse the request carried.
		var asked map[string]json.RawMessage
		_ = json.Unmarshal(body, &asked)
		var carried []string
		for name, value := range asked {
			switch name {
			case "messages":
			case "response_format":
				var format struct{ Type string }
				_ = json.Unmarshal(value, &format)
				carried = append(carried, name+"="+format.Type)
			default:
				carried = append(carried, name+"="+string(value))
			}
		}
		sort.Strings(carried)
		t.Logf("%s %s → %d  %s", method, address, reply.Status, strings.Join(carried, " "))
		if reply.Status != http.StatusOK {
			t.Logf("  it says: %.400s", strings.Join(strings.Fields(string(answer)), " "))
		}
		return reply, nil
	}
	service, _ := Find(Remote(send, nil), id).(Keyed)
	if service == nil {
		t.Fatalf("there is no service called %q", id)
	}
	if err := service.Choose(os.Getenv("BRR_AI_LIVE_MODEL"), os.Getenv("BRR_AI_LIVE_ADDRESS")); err != nil {
		t.Fatal(err)
	}
	if status := service.Status(); status.State != Ready {
		t.Fatalf("%s is not ready (%s): set %s, or BRR_AI_LIVE_ADDRESS and BRR_AI_LIVE_MODEL for a server", service.Service().Name, status.State, service.Service().Env)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Minute)
	defer cancel()

	if models, err := service.Models(ctx); err != nil {
		t.Errorf("its models: %v", err)
	} else {
		t.Logf("it lists %d models; %s, the one that is asked, is among them: %v", len(models), service.Model(), slices.Contains(models, service.Model()))
	}

	names := []string{"holiday 01.jpg", "notes.txt"}
	got, err := Suggest(ctx, service, Request{Text: "Add new_ to the start", Names: names})
	if err != nil {
		t.Fatal(err)
	}
	gives := renamed(t, got.Chain, names...)
	t.Logf("in %d attempt(s) it answered %s", got.Attempts, strings.Join(strings.Fields(got.Raw), " "))
	if strings.Join(gives, " | ") != "new_holiday 01.jpg | new_notes.txt" {
		t.Errorf("its rules give %v", gives)
	}
}
