package gui

import (
	"encoding/json"
	"net/http"
	"os"
	"testing"

	"brr/ai"
)

// The window's own way to a service on the internet, asked for real: the
// key is checked and kept as the dialog does it, and the request for rules
// goes out through the app's HTTPS client. Like TestLiveService of package
// ai, it runs only when it is asked to, and costs one small request:
//
//	BRR_AI_LIVE=openai OPENAI_API_KEY=… go test ./gui -run LiveService -v
//
// It sends the request and the names of two made-up files, and never logs the key.
func TestLiveService(t *testing.T) {
	id := os.Getenv("BRR_AI_LIVE")
	if id == "" {
		t.Skip("set BRR_AI_LIVE to the id of a service, and its key in the environment, to ask it for real")
	}
	variable := ""
	for _, service := range ai.Services {
		if service.ID == id {
			variable = service.Env
		}
	}
	key := os.Getenv(variable)
	if variable == "" || key == "" {
		t.Fatalf("there is no key for %q: its variable is %q", id, variable)
	}
	t.Setenv(variable, "") // the key is typed into the dialog, not found in the environment

	app, server, _, _ := session(t, "holiday 01.jpg", "notes.txt")
	kept := memory{}
	app.Keys = kept

	var raw json.RawMessage
	if status := call(t, server, "/api/assist/key", keyOf{id, key}, &raw); status != http.StatusOK {
		t.Fatalf("Save Key: status %d, %s", status, raw)
	}
	var picker AssistState
	_ = json.Unmarshal(raw, &picker)
	if of := entry(t, picker, id); of.State != ai.Ready || of.Service.Key != "kept" || kept[id] != key {
		t.Fatalf("after Save Key the service is %s, its key %q", of.State, of.Service.Key)
	}
	t.Logf("%s took the key; it is asked for %s at %s", entry(t, picker, id).Name, entry(t, picker, id).Service.Model, entry(t, picker, id).Service.Host)

	if status := call(t, server, "/api/assist/suggest", ask{"Add new_ to the start", id}, &raw); status != http.StatusOK {
		t.Fatalf("Create Rules: status %d, %s", status, raw)
	}
	var got Proposal
	_ = json.Unmarshal(raw, &got)
	t.Logf("it proposes %s", proposed(got))
	if proposed(got) != "holiday 01.jpg>new_holiday 01.jpg notes.txt>new_notes.txt" {
		t.Errorf("its rules give %s", proposed(got))
	}
}
