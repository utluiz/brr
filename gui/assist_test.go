package gui

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"brr/ai"
)

// standIn answers as a model would, without one.
func standIn(answers ...string) *ai.Scripted {
	return &ai.Scripted{ID: "stand-in", Name: "Stand-in", Answers: answers}
}

func proposed(p Proposal) string {
	parts := make([]string, len(p.Names))
	for i, n := range p.Names {
		parts[i] = n.From + ">" + n.To
		if n.Problem != "" {
			parts[i] += "!"
		}
	}
	return strings.Join(parts, " ")
}

type ask struct {
	Text  string `json:"text"`
	Model string `json:"model"`
}

// A request becomes a proposal that says what its rules would do. The
// session, and what Rename does, stay as they are until it is taken, and
// taking it is an import.
func TestAssistProposesAndNothingChangesUntilTaken(t *testing.T) {
	app, server, dir, _ := session(t, "IMG_1.JPG", "IMG_2.JPG", "notes.txt")
	model := standIn(`{"actions":[{"type":"remove_prefix","text":"IMG_"},{"type":"extension","mode":"lower"}]}`)
	app.Models = []ai.Provider{model}

	var picker AssistState
	if status := call(t, server, "/api/assist", nil, &picker); status != http.StatusOK {
		t.Fatalf("the picker: status %d", status)
	}
	if len(picker.Models) != 1 || picker.Models[0].ID != "stand-in" || picker.Models[0].State != ai.Ready || picker.Model != "stand-in" || picker.Install != nil {
		t.Fatalf("the picker: %+v", picker)
	}

	// The rules that are set: the proposal says it would replace them.
	var now Preview
	call(t, server, "/api/chain", chainOf(stepList{{"type": "add_prefix", "text": "new_"}}), &now)
	rules, disk := app.Rules(), onDisk(t, dir)

	var got Proposal
	if status := call(t, server, "/api/assist/suggest", ask{"drop IMG_ and make the extension small", "stand-in"}, &got); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if proposed(got) != "IMG_1.JPG>1.jpg IMG_2.JPG>2.jpg notes.txt>notes.txt" || got.Total != 3 || got.Changes != 2 || got.Conflicts != 0 ||
		got.Replaces != 1 || got.Attempts != 1 || got.Model != "Stand-in" || got.All || got.Truncated {
		t.Errorf("the proposal: %s; %+v", proposed(got), got)
	}
	// Its rules are said in plain words, not as attributes or a command.
	if len(got.Rules) != 2 || got.Rules[0] != (Rule{"Remove “IMG_” from the start of the names that begin with it.", 2}) ||
		got.Rules[1] != (Rule{"Write the extension in small letters.", 2}) {
		t.Errorf("its rules: %+v", got.Rules)
	}
	// The config file is there for who wants it.
	if !strings.Contains(got.Config, "- type: remove_prefix\n") || !strings.Contains(got.Config, "text: IMG_") || strings.Contains(got.Config, "{") {
		t.Errorf("its config file: %s", got.Config)
	}
	// The model saw the request and the names, and nothing else of the folder.
	asked := model.Asked()
	if len(asked) != 1 {
		t.Fatalf("the model was asked %d times", len(asked))
	}
	last := asked[0].Messages[len(asked[0].Messages)-1].Content
	if !strings.Contains(last, "drop IMG_") || !strings.Contains(last, "- IMG_1.JPG") || strings.Contains(last, dir) {
		t.Errorf("the model was told: %s", last)
	}
	if app.Rules() != rules || onDisk(t, dir) != disk {
		t.Errorf("a proposal changed the session or the folder: %s; %s", app.Rules(), onDisk(t, dir))
	}
	var same Preview
	call(t, server, "/api/preview", map[string]any{}, &same)
	// One revision on: the one this question made, and none for the proposal.
	if names(same) != names(now) || same.Revision != now.Revision+1 {
		t.Errorf("the list changed under a proposal: %s, revision %d after %d", names(same), same.Revision, now.Revision)
	}

	// Taken: its chain is imported, and is the rules from then on.
	var state State
	if status := call(t, server, "/api/import", map[string]string{"text": got.Chain}, &state); status != http.StatusOK {
		t.Fatalf("taking it: status %d", status)
	}
	if names(state.Preview) != "IMG_1.JPG>1.jpg IMG_2.JPG>2.jpg notes.txt>notes.txt" || !strings.Contains(app.Rules(), "remove_prefix") || strings.Contains(app.Rules(), "add_prefix") {
		t.Errorf("taken: %s; %s", names(state.Preview), app.Rules())
	}
	if onDisk(t, dir) != disk {
		t.Errorf("taking a proposal renamed: %s", onDisk(t, dir))
	}
}

// A proposal can be saved as a config file, where the user says: the
// system's dialog asks, and the session stays as it is.
func TestAssistSavesTheConfigFile(t *testing.T) {
	app, server, _, _ := session(t, "IMG_1.JPG")
	app.Models = []ai.Provider{standIn(`{"actions":[{"type":"case","to":"upper"}]}`)}
	var got Proposal
	call(t, server, "/api/assist/suggest", ask{"capitals", "stand-in"}, &got)
	save := map[string]string{"chain": got.Chain}
	var reply struct{ Path, Error string }

	// Without the dialog there is nothing to save with, and the dialog says so.
	var picker AssistState
	call(t, server, "/api/assist", nil, &picker)
	if status := call(t, server, "/api/assist/save", save, &reply); picker.Saves || status != http.StatusNotImplemented || reply.Error == "" {
		t.Fatalf("without a dialog: saves %v, status %d, %+v", picker.Saves, status, reply)
	}

	folder, name, offered := t.TempDir(), "my rules.yaml", ""
	app.SaveFile = func(suggested string) (string, bool) {
		offered = suggested
		return filepath.Join(folder, name), name != ""
	}
	rules := app.Rules()
	call(t, server, "/api/assist", nil, &picker)
	if status := call(t, server, "/api/assist/save", save, &reply); !picker.Saves || status != http.StatusOK || reply.Path != filepath.Join(folder, name) || offered != "rules.yaml" {
		t.Fatalf("saving: saves %v, status %d, %+v, the dialog offered %q", picker.Saves, status, reply, offered)
	}
	if saved, _ := os.ReadFile(reply.Path); string(saved) != got.Config || !strings.Contains(got.Config, "to: upper") {
		t.Errorf("the file holds %q, the proposal shows %q", saved, got.Config)
	}
	// A name that ends in .json gets JSON.
	name = "rules.JSON"
	call(t, server, "/api/assist/save", save, &reply)
	if saved, _ := os.ReadFile(reply.Path); !strings.HasPrefix(string(saved), "{") || !strings.Contains(string(saved), `"to": "upper"`) {
		t.Errorf("as JSON the file holds %q", saved)
	}
	// The dialog was cancelled: nothing is written, and nothing is wrong.
	name, reply.Error = "", ""
	if status := call(t, server, "/api/assist/save", save, &reply); status != http.StatusOK || reply.Path != "" || reply.Error != "" {
		t.Errorf("cancelled: status %d, %+v", status, reply)
	}
	if files, _ := os.ReadDir(folder); len(files) != 2 {
		t.Errorf("the folder holds %d files", len(files))
	}
	// Only rules are saved: other text is refused before the dialog opens.
	name, offered = "x.yaml", ""
	if status := call(t, server, "/api/assist/save", map[string]string{"chain": "not rules"}, &reply); status != http.StatusUnprocessableEntity || offered != "" {
		t.Errorf("other text: status %d, the dialog offered %q", status, offered)
	}
	if app.Rules() != rules {
		t.Errorf("saving changed the rules to %s", app.Rules())
	}
}

// With items selected, the model sees their names only and the proposal is
// tried on them only; the session's own filter stays in the proposal.
func TestAssistKeepsToTheSelection(t *testing.T) {
	app, server, _, _ := session(t, "a.txt", "b.txt", "c.md")
	model := standIn(`{"select":{"include":"*.md"},"order_by":"-name","actions":[{"type":"add_suffix","text":"_x"}]}`)
	app.Models = []ai.Provider{model}
	var state State
	call(t, server, "/api/state", nil, &state)
	call(t, server, "/api/select", map[string]any{"op": "set", "ids": []int{1}, "scan": state.Preview.Scan}, nil)

	var got Proposal
	status := call(t, server, "/api/assist/suggest", ask{"add _x", "stand-in"}, &got)
	if status != http.StatusOK || proposed(got) != "b.txt>b_x.txt" || got.Total != 1 || got.Changes != 1 || got.All {
		t.Errorf("with one item selected: status %d, %s; %+v", status, proposed(got), got)
	}
	if last := model.Asked()[0].Messages; strings.Contains(last[len(last)-1].Content, "a.txt") {
		t.Errorf("the model saw a name that is not selected: %s", last[len(last)-1].Content)
	}
	// What a model says of filters and order is not taken: only its actions are.
	if strings.Contains(got.Chain, "select") || strings.Contains(got.Chain, "order_by") {
		t.Errorf("the proposal holds more than actions: %s", got.Chain)
	}

	call(t, server, "/api/select", map[string]any{"op": "none"}, nil)
	got = Proposal{}
	call(t, server, "/api/assist/suggest", ask{"add _x", "stand-in"}, &got)
	if proposed(got) != "a.txt>a_x.txt b.txt>b_x.txt c.md>c_x.md" || !got.All {
		t.Errorf("with nothing selected: %s; %+v", proposed(got), got)
	}
}

// Names that would collide show as conflicts: the engine says so, as for
// any rules.
func TestAssistShowsConflicts(t *testing.T) {
	app, server, _, _ := session(t, "a1.txt", "a2.txt")
	app.Models = []ai.Provider{standIn(`{"actions":[{"type":"strip","class":"digits"}]}`)}
	var got Proposal
	call(t, server, "/api/assist/suggest", ask{"no digits", "stand-in"}, &got)
	if got.Conflicts != 2 || got.Names[0].Problem == "" {
		t.Errorf("two names become one: %s; %+v", proposed(got), got)
	}
}

// An answer the engine refuses goes back to the model once; a second one
// is refused in words, and nothing changes.
func TestAssistRefusesWhatTheEngineRefuses(t *testing.T) {
	app, server, _, _ := session(t, "a.txt")
	model := standIn(`{"actions":[{"type":"regex","pattern":"(","with":""}]}`, `{"actions":[{"type":"add_prefix","text":"x_"}]}`)
	app.Models = []ai.Provider{model}
	rules := app.Rules()

	var got Proposal
	if status := call(t, server, "/api/assist/suggest", ask{"prefix x_", "stand-in"}, &got); status != http.StatusOK || got.Attempts != 2 || proposed(got) != "a.txt>x_a.txt" {
		t.Errorf("corrected at the second answer: status %d, %+v", status, got)
	}

	app.Models = []ai.Provider{standIn("I cannot help with that.")}
	var refusal map[string]string
	if status := call(t, server, "/api/assist/suggest", ask{"prefix x_", "stand-in"}, &refusal); status != http.StatusUnprocessableEntity || !strings.Contains(refusal["error"], "could not be used") || !strings.Contains(refusal["error"], "another way") {
		t.Errorf("an answer that is no rules: status %d, %q", status, refusal)
	}
	if app.Rules() != rules {
		t.Errorf("a refused answer changed the rules: %s", app.Rules())
	}

	for _, wrong := range []ask{{"", "stand-in"}, {"   ", "stand-in"}, {"prefix x_", "nobody"}} {
		refusal = nil
		if status := call(t, server, "/api/assist/suggest", wrong, &refusal); status != http.StatusBadRequest || refusal["error"] == "" {
			t.Errorf("%+v: status %d, %q", wrong, status, refusal)
		}
	}
}

// A model that is not on the computer says what it would download, and is
// not asked anything, nor fetched, until the download is asked for.
func TestAssistDownloadsOnlyWhenAsked(t *testing.T) {
	app, server, _, _ := session(t, "a.txt")
	model := standIn(`{"actions":[{"type":"add_prefix","text":"x_"}]}`)
	model.Download = &ai.Download{Bytes: 1_107_409_472 + 17_629_551, Files: []ai.File{
		{Name: "helper.tar.gz", URL: "https://github.com/x/helper.tar.gz", Bytes: 17_629_551},
		{Name: "model.gguf", URL: "https://huggingface.co/x/model.gguf", Bytes: 1_107_409_472},
	}}
	app.Models = []ai.Provider{model, &ai.Scripted{ID: "second", Name: "Second", Answers: model.Answers}}

	var picker AssistState
	call(t, server, "/api/assist", nil, &picker)
	first := picker.Models[0]
	if first.State != ai.NeedsDownload || first.Download != "1.1 GB" || strings.Join(first.From, " ") != "github.com huggingface.co" {
		t.Errorf("the picker: %+v", first)
	}
	// The one that is ready is offered first.
	if picker.Model != "second" {
		t.Errorf("the picker offers %q first", picker.Model)
	}

	var refusal map[string]string
	if status := call(t, server, "/api/assist/suggest", ask{"prefix x_", "stand-in"}, &refusal); status != http.StatusConflict || !strings.Contains(refusal["error"], "Download it first") {
		t.Errorf("asked before the download: status %d, %q", status, refusal)
	}
	if len(model.Asked()) != 0 || model.Status().State != ai.NeedsDownload {
		t.Errorf("the model was asked, or fetched, unasked")
	}
	if status := call(t, server, "/api/assist/install", map[string]string{"model": "second"}, &refusal); status != http.StatusConflict {
		t.Errorf("a download for a model that needs none: status %d", status)
	}

	var job Install
	if status := call(t, server, "/api/assist/install", map[string]string{"model": "stand-in"}, &job); status != http.StatusOK || job.Provider != "stand-in" || !job.Running {
		t.Fatalf("the download: status %d, %+v", status, job)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		picker = AssistState{}
		call(t, server, "/api/assist", nil, &picker)
		if picker.Install == nil || !picker.Install.Running {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the download did not end")
		}
		time.Sleep(5 * time.Millisecond)
	}
	if picker.Install == nil || picker.Install.Error != "" || picker.Install.Done != model.Download.Bytes || picker.Models[0].State != ai.Ready {
		t.Errorf("after the download: %+v, %+v", picker.Install, picker.Models[0])
	}
	// How it ended is said once.
	picker = AssistState{}
	call(t, server, "/api/assist", nil, &picker)
	if picker.Install != nil {
		t.Errorf("the download is told again: %+v", picker.Install)
	}
	var got Proposal
	if status := call(t, server, "/api/assist/suggest", ask{"prefix x_", "stand-in"}, &got); status != http.StatusOK || proposed(got) != "a.txt>x_a.txt" {
		t.Errorf("after the download: status %d, %s", status, proposed(got))
	}
	// The model used last is the one offered first, in the next run too.
	picker = AssistState{}
	call(t, New(app.stateDir).withModels(app.Models).Handler(Frontend()), "/api/assist", nil, &picker)
	if picker.Model != "stand-in" {
		t.Errorf("the next run offers %q first", picker.Model)
	}
}

// A model the user can set up, as the system's own before its terms are
// accepted, is listed with what is missing and what to do, and is not
// asked anything until that is done.
func TestAssistListsAModelThatIsNotSetUp(t *testing.T) {
	app, server, _, _ := session(t, "a.txt")
	builtIn := &ai.Scripted{ID: "built-in", Name: "Built in", Answers: []string{`{"actions":[{"type":"add_prefix","text":"x_"}]}`},
		NotSetUp: &ai.Status{Why: "Its terms are not accepted yet.", Fix: "Accept them in Terminal."}}
	app.Models = []ai.Provider{builtIn}

	var picker AssistState
	call(t, server, "/api/assist", nil, &picker)
	if got := picker.Models[0]; got.State != ai.Unavailable || got.Why != "Its terms are not accepted yet." || got.Fix != "Accept them in Terminal." || picker.Model != "built-in" {
		t.Errorf("the picker: %+v, offering %q", got, picker.Model)
	}
	var refusal map[string]string
	if status := call(t, server, "/api/assist/suggest", ask{"prefix x_", "built-in"}, &refusal); status != http.StatusConflict || refusal["error"] != "Its terms are not accepted yet. Accept them in Terminal." {
		t.Errorf("asked before it is set up: status %d, %q", status, refusal)
	}
	if len(builtIn.Asked()) != 0 {
		t.Error("the model was asked before it was set up")
	}

	builtIn.SetUp()
	picker = AssistState{}
	call(t, server, "/api/assist", nil, &picker)
	var got Proposal
	if status := call(t, server, "/api/assist/suggest", ask{"prefix x_", "built-in"}, &got); status != http.StatusOK || picker.Models[0].State != ai.Ready || proposed(got) != "a.txt>x_a.txt" {
		t.Errorf("once set up: status %d, %+v, %s", status, picker.Models[0], proposed(got))
	}
}

func (a *App) withModels(models []ai.Provider) *App {
	a.Models = models
	return a
}

// waits is a model that answers only when it is stopped.
type waits struct{ started chan struct{} }

func (w *waits) Info() ai.Info     { return ai.Info{ID: "waits", Name: "Waits", Local: true} }
func (w *waits) Status() ai.Status { return ai.Status{State: ai.Ready} }
func (w *waits) Install(context.Context, func(done, total int64)) error {
	return nil
}
func (w *waits) Complete(ctx context.Context, _ ai.Prompt) (string, error) {
	close(w.started)
	<-ctx.Done()
	return "", ctx.Err()
}

// While a model works the session answers, and Stop ends the request.
func TestAssistStops(t *testing.T) {
	app, server, _, _ := session(t, "a.txt")
	model := &waits{started: make(chan struct{})}
	app.Models = []ai.Provider{model}

	type answer struct {
		status int
		said   map[string]string
	}
	done := make(chan answer)
	go func() {
		var said map[string]string
		status := call(t, server, "/api/assist/suggest", ask{"anything", "waits"}, &said)
		done <- answer{status, said}
	}()
	select {
	case <-model.started:
	case <-time.After(5 * time.Second):
		t.Fatal("the model was not asked")
	}
	// The session is not held while the model works.
	var now Preview
	if status := call(t, server, "/api/preview", map[string]any{}, &now); status != http.StatusOK || names(now) != "a.txt>a.txt" {
		t.Errorf("the list while a model works: status %d, %s", status, names(now))
	}
	call(t, server, "/api/assist/stop", map[string]any{}, nil)
	select {
	case got := <-done:
		if got.status != http.StatusConflict || got.said["error"] != "Stopped." {
			t.Errorf("stopped: status %d, %q", got.status, got.said)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Stop did not end the request")
	}
}

// Every mode has the button and loads the dialog.
func TestEveryModeOffersAssist(t *testing.T) {
	_, server, _, _ := session(t)
	for _, mode := range Modes {
		response := httptest.NewRecorder()
		server.ServeHTTP(response, httptest.NewRequest("GET", ModeURL(mode.ID), nil))
		page := response.Body.String()
		if !strings.Contains(page, `<button id="assist"`) || !strings.Contains(page, `<script src="/assist.js">`) {
			t.Errorf("%s has no AI assist", mode.Title)
		}
	}
}

// A model that was downloaded says what it takes on the disk, and can be
// deleted: it is a download again, and nothing else of the session
// changes. A model with nothing to delete says so, and what the system
// does not let go of stays, with the system's reason.
func TestADownloadedModelCanBeDeleted(t *testing.T) {
	app, server, _, _ := session(t, "a.txt")
	model := standIn(`{"actions":[{"type":"add_prefix","text":"x_"}]}`)
	model.Download = &ai.Download{Bytes: 1_107_409_472, Files: []ai.File{{Name: "model.gguf", URL: "https://huggingface.co/x/model.gguf", Bytes: 1_107_409_472}}}
	app.Models = []ai.Provider{model, &ai.Scripted{ID: "second", Name: "Second", Answers: model.Answers}}
	remove := func(id string, out any) int {
		t.Helper()
		return call(t, server, "/api/assist/remove", map[string]string{"model": id}, out)
	}
	rules := app.Rules()

	var picker AssistState
	call(t, server, "/api/assist", nil, &picker)
	if picker.Models[0].Kept != "" || picker.Models[1].Kept != "" {
		t.Errorf("before a download the models keep %q and %q", picker.Models[0].Kept, picker.Models[1].Kept)
	}
	var refusal map[string]string
	for _, id := range []string{"stand-in", "second", "nobody"} {
		if status := remove(id, &refusal); status != http.StatusConflict || refusal["error"] != "This model keeps nothing on this computer." {
			t.Errorf("deleting %s, which keeps nothing: status %d, %q", id, status, refusal)
		}
	}

	if err := model.Install(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	var got Proposal
	if status := call(t, server, "/api/assist/suggest", ask{"prefix x_", "stand-in"}, &got); status != http.StatusOK {
		t.Fatalf("asking the model: status %d", status)
	}
	call(t, server, "/api/assist", nil, &picker)
	if first := picker.Models[0]; first.State != ai.Ready || first.Kept != "1.1 GB" || picker.Models[1].Kept != "" || picker.Model != "stand-in" {
		t.Fatalf("after the download: %+v; the other keeps %q; %s is offered first", first, picker.Models[1].Kept, picker.Model)
	}

	model.NotRemoved = errors.New("the file is in use")
	if status := remove("stand-in", &refusal); status != http.StatusInternalServerError || refusal["error"] != "The model could not be deleted: the file is in use" {
		t.Errorf("a model the system does not let go of: status %d, %q", status, refusal)
	}
	if model.Kept() == 0 {
		t.Error("it is gone all the same")
	}
	model.NotRemoved = nil

	picker = AssistState{}
	if status := remove("stand-in", &picker); status != http.StatusOK {
		t.Fatalf("deleting the model: status %d", status)
	}
	if first := picker.Models[0]; first.State != ai.NeedsDownload || first.Download != "1.1 GB" || first.Kept != "" || model.Kept() != 0 || picker.Model != "stand-in" {
		t.Errorf("after it was deleted: %+v; %s is offered first", first, picker.Model)
	}
	if status := call(t, server, "/api/assist/suggest", ask{"prefix x_", "stand-in"}, &refusal); status != http.StatusConflict || !strings.Contains(refusal["error"], "Download it first") {
		t.Errorf("asked after it was deleted: status %d, %q", status, refusal)
	}
	if now := app.Rules(); now != rules {
		t.Errorf("deleting a model changed the rules: %s", now)
	}
}
