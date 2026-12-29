package gui

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"brr/ai"
	"brr/core"
)

// AI assist: a request in plain language becomes rules, with the help of
// a model (package ai), and the page shows what they would do before
// anything is taken. The model is one on this computer or, with a key of
// the user's own, one on the internet: see assist_remote.go.
//
// A proposal is only tried, as a glimpse is: the session, its chain, its
// plan and what Rename does stay as they are. Taking the proposal is an
// import of its chain. The model never renames anything (D24).

// assistTimeout bounds one request to a model, its second answer included.
const assistTimeout = 3 * time.Minute

// maxProposed caps the names a proposal lists. Its counts cover them all.
const maxProposed = 200

// assist is what the session keeps for AI assist.
type assist struct {
	mu      sync.Mutex // its own lock: a download is followed while the session is busy
	models  []ai.Provider
	choices map[string]ServiceChoice // what the settings kept for the services, as the run began
	install *Install
	// stopInstall and stopRequest end the download, and the request to a
	// model, that is under way.
	stopInstall, stopRequest context.CancelFunc
}

// Install is a download: how far it is, or how it ended.
type Install struct {
	Provider string `json:"provider"`
	Done     int64  `json:"done"`
	Total    int64  `json:"total"`
	Running  bool   `json:"running"`
	Error    string `json:"error,omitempty"`
}

// AssistModel is one entry of the model picker.
type AssistModel struct {
	ai.Info
	State ai.State `json:"state"`
	// Why the model cannot be used, and with Fix what the user can do
	// about it: the picker lists such a model, and says both when it is chosen.
	Why string `json:"why,omitempty"`
	Fix string `json:"fix,omitempty"`
	// What choosing the model would download first: how much, and from where.
	Download string   `json:"download,omitempty"`
	From     []string `json:"from,omitempty"`
	// Service is set for a model on the internet: where it is, and its key.
	Service *Service `json:"service,omitempty"`
	// Kept is what a downloaded model takes on this computer, such as
	// "1.1 GB": it can be deleted. See assist_delete.go.
	Kept string `json:"kept,omitempty"`
}

// AssistState is what the dialog needs when it opens.
type AssistState struct {
	Models []AssistModel `json:"models"`
	// Model is the one to offer first: the one used last, or one that is ready.
	Model   string   `json:"model"`
	Install *Install `json:"install,omitempty"`
	// Saves says that the system's dialog for saving a file is there: a
	// proposal can be saved as a config file.
	Saves bool `json:"saves"`
}

// Proposal is what a model proposed, and what it would do to the items
// that are selected, or to all of them when none is.
type Proposal struct {
	// Chain is the rules as a config file in JSON: importing it takes them.
	Chain string `json:"chain"`
	// Rules says each rule in plain words, in order. Config is the same
	// rules as a config file in YAML, for a person to read, copy or save.
	Rules  []Rule `json:"rules"`
	Config string `json:"config"`
	Names  []Name `json:"names"`
	// Total is how many items the rules were tried on; Changes and
	// Conflicts count among them, listed or not.
	Total     int  `json:"total"`
	Changes   int  `json:"changes"`
	Conflicts int  `json:"conflicts"`
	Truncated bool `json:"truncated,omitempty"`
	// All says that nothing is selected, so every item was tried.
	All bool `json:"all,omitempty"`
	// Replaces is how many rules are set now: taking the proposal replaces them.
	Replaces int `json:"replaces"`
	// Attempts is 2 when the model's first answer had errors and went back to it.
	Attempts int    `json:"attempts"`
	Model    string `json:"model"`
}

// Rule is one rule of a proposal, as a sentence.
type Rule struct {
	Says string `json:"says"`
	// Changes is how many of the names it was tried on it changed.
	Changes int `json:"changes"`
}

// Name is one item's name under a proposal.
type Name struct {
	Dir     string `json:"dir,omitempty"`
	From    string `json:"from"`
	To      string `json:"to"`
	Problem string `json:"problem,omitempty"`
}

// models lists the providers of the picker. A.Models replaces them, for
// tests and for the check of the window.
func (a *App) models() []ai.Provider {
	if a.Models != nil {
		return a.Models
	}
	a.assist.mu.Lock()
	defer a.assist.mu.Unlock()
	if a.assist.models == nil {
		a.assist.models = append(ai.Providers(ai.Dir(a.stateDir), fetchHTTPS), a.remoteModels(a.assist.choices)...)
	}
	return a.assist.models
}

// unlocked runs fn with the session unlocked: a model takes seconds, and
// the window goes on being used meanwhile.
func (a *App) unlocked(fn func()) {
	a.mu.Unlock()
	defer a.mu.Lock()
	fn()
}

func (a *App) assistState(models []ai.Provider, last string) AssistState {
	out := AssistState{Models: []AssistModel{}, Saves: a.SaveFile != nil}
	// The download first, then the models: one that ends in between shows
	// as still under way, and the page asks again. The other way round, it
	// would show as ended with its model not there yet.
	a.assist.mu.Lock()
	if a.assist.install != nil {
		job := *a.assist.install
		out.Install = &job
		if !job.Running {
			a.assist.install = nil // how it ended is said once
		}
	}
	a.assist.mu.Unlock()
	ready := ""
	for _, model := range models {
		status := model.Status()
		entry := AssistModel{Info: model.Info(), State: status.State, Why: status.Why, Fix: status.Fix, Service: a.service(model), Kept: keptSize(model)}
		entry.Name = named(entry.Name)
		if status.Download != nil {
			entry.Download = ai.Size(status.Download.Bytes)
			for _, f := range status.Download.Files {
				if u, err := url.Parse(f.Address()); err == nil && u.Host != "" && !slices.Contains(entry.From, u.Host) {
					entry.From = append(entry.From, u.Host)
				}
			}
		}
		// A model on the internet is offered first only if it was used last:
		// the user chooses to send names away, the picker does not.
		if status.State == ai.Ready && ready == "" && entry.Service == nil {
			ready = entry.ID
		}
		if entry.ID == last {
			out.Model = last
		}
		out.Models = append(out.Models, entry)
	}
	if out.Model == "" {
		out.Model = ready
	}
	if out.Model == "" && len(out.Models) > 0 {
		out.Model = out.Models[0].ID
	}
	return out
}

// sampleNames are the names a model sees: those of the selected items, or
// of every item when none is selected.
func (a *App) sampleNames() []string {
	var names []string
	for i := range a.input.Files {
		if len(a.selected) == 0 || a.input.Selected[i] {
			names = append(names, a.input.Files[i].Name)
		}
	}
	return ai.Sample(names)
}

// propose tries a chain that a model wrote on the items of the folder.
// Which items there are, and in which order, stays the session's: the
// model writes actions only.
func (a *App) propose(got *ai.Suggestion, model string) (Proposal, string) {
	p := &core.Protocol{Version: core.Version, Select: a.chain.Select, OrderBy: a.chain.OrderBy,
		GroupByStem: a.chain.GroupByStem, Actions: got.Chain.Actions}
	chain, problems := core.Compile(p)
	if chain == nil {
		return Proposal{}, firstError(problems)
	}
	var text, config bytes.Buffer
	_ = core.Save(&text, p, core.JSON)
	_ = core.Save(&config, p, core.YAML)
	out := Proposal{Chain: text.String(), Config: config.String(), Names: []Name{}, Replaces: len(a.chain.Actions), Attempts: got.Attempts, Model: model}

	a.scan(false)
	a.markSelected()
	input := a.input
	if len(a.selected) == 0 {
		input.Selected, out.All = nil, true
	}
	chain.Prepare(context.Background(), &input)
	plan := chain.Preview(input)
	for i, step := range p.Actions {
		rule := Rule{Says: ai.Describe(step)}
		if i < len(plan.Edits) {
			rule.Changes = plan.Edits[i]
		}
		out.Rules = append(out.Rules, rule)
	}
	for i := range plan.Items {
		it := &plan.Items[i]
		if !out.All && !input.Selected[it.Source] {
			continue
		}
		out.Total++
		name := Name{From: it.From, To: it.To}
		if rel, err := filepath.Rel(a.folder, it.Dir); err == nil && rel != "." {
			name.Dir = rel
		}
		for _, issue := range it.Issues {
			if issue.Severity == core.SeverityError {
				name.Problem = said(issue)
				out.Conflicts++
				break
			}
		}
		if it.Changed() {
			out.Changes++
		}
		if len(out.Names) < maxProposed {
			out.Names = append(out.Names, name)
		} else {
			out.Truncated = true
		}
	}
	return out, ""
}

// saveRules writes rules to the file the user chooses, as a config file.
// text is a config file as a proposal has it: it is read and written anew,
// so the file holds what the engine understood, and nothing else.
func (a *App) saveRules(text string) (any, int) {
	if a.SaveFile == nil {
		return fail(say("session.assist.save.no_dialog", "No file dialog here; copy the text instead", "Shown beside Save… in the AI dialog where the system has no save dialog to offer; the config file's text is copied instead.")), http.StatusNotImplemented
	}
	chain, _, problems := core.Load(strings.NewReader(text), core.JSON, "")
	if core.HasErrors(problems) {
		return fail(firstError(problems)), http.StatusUnprocessableEntity
	}
	a.mu.Unlock() // the dialog may stay open for a long time
	path, ok := a.SaveFile("rules.yaml")
	a.mu.Lock()
	if !ok {
		return map[string]string{"path": ""}, 0
	}
	format := core.YAML
	if strings.EqualFold(filepath.Ext(path), ".json") {
		format = core.JSON
	}
	var out bytes.Buffer
	if err := core.Save(&out, chain, format); err != nil {
		return fail(say("session.assist.save.unwritable", "The rules could not be written: {reason}", "Shown beside Save… in the AI dialog when the rules cannot be put into a config file; {reason} is the reason, in English.", "reason", err)), http.StatusInternalServerError
	}
	if err := os.WriteFile(path, out.Bytes(), 0o644); err != nil {
		return fail(say("session.assist.save.failed", "The file could not be saved: {reason}", "Shown beside Save… in the AI dialog when the config file cannot be written to disk; {reason} is the system's reason.", "reason", err)), http.StatusInternalServerError
	}
	return map[string]string{"path": path}, 0
}

// suggest asks a model for rules and tries them. The session is unlocked
// while the model works.
func (a *App) suggest(text, id string) (any, int) {
	models := a.models()
	model := ai.Find(models, id)
	if model == nil {
		return fail("There is no model called " + id), http.StatusBadRequest
	}
	if strings.TrimSpace(text) == "" {
		return fail(say("session.assist.request.empty", "Say first what the names should become.", "Shown in the AI dialog when rules are asked for while the request field is empty.")), http.StatusBadRequest
	}
	a.scan(false)
	a.markSelected()
	names := a.sampleNames()
	if a.settings.Assist != id {
		a.settings.Assist = id // the picker offers it first next time
		a.saveSettings()
	}
	ctx, cancel := context.WithTimeout(context.Background(), assistTimeout)
	defer cancel()
	a.assist.mu.Lock()
	a.assist.stopRequest = cancel
	a.assist.mu.Unlock()

	var got *ai.Suggestion
	var err error
	var missing string
	a.unlocked(func() {
		if status := model.Status(); status.State != ai.Ready {
			missing = notReady(status)
			return
		}
		got, err = ai.Suggest(ctx, model, ai.Request{Text: text, Names: names})
	})
	var refused *ai.Refused
	var failed *ai.Failed
	switch {
	case missing != "":
		return fail(missing), http.StatusConflict
	case errors.Is(err, context.Canceled):
		return fail(say("session.assist.stopped", "Stopped.", "Shown in the AI dialog after the Stop button ends the model's work before it answers.")), http.StatusConflict
	case errors.Is(err, context.DeadlineExceeded):
		return fail(say("session.assist.model.timeout", "The model took too long to answer.", "Shown in the AI dialog when the model has not answered within three minutes.")), http.StatusGatewayTimeout
	case errors.As(err, &refused):
		return fail(err.Error() + ". " + say("session.assist.refused.advice", "Say it another way, or try another model.", "Advice in the AI dialog, added after the reason why the model's answer was refused; “it” is the user's request.")), http.StatusUnprocessableEntity
	case errors.As(err, &failed):
		return fail(whyNot(err)), http.StatusBadGateway
	case err != nil:
		return fail(err.Error()), http.StatusBadGateway
	}
	proposal, problem := a.propose(got, model.Info().Name)
	if problem != "" {
		return fail(say("session.assist.answer.unusable", "The model's answer could not be used: {problem}", "Shown in the AI dialog when the rules the model wrote cannot run; {problem} is what is wrong with them, in the app's language.", "problem", problem)), http.StatusUnprocessableEntity
	}
	return proposal, 0
}

func notReady(status ai.Status) string {
	switch status.State {
	case ai.NeedsDownload:
		return say("session.assist.model.needs_download", "This model is not on this computer yet. Download it first.", "Shown in the AI dialog when rules are asked of a model whose files are not downloaded yet.")
	case ai.NeedsKey:
		return say("session.assist.model.needs_key", "This model needs a key first.", "Shown in the AI dialog when rules are asked of a model on the internet before its key is given; key: an access code.")
	}
	if status.Why != "" {
		return strings.TrimSpace(status.Why + " " + status.Fix)
	}
	return say("session.assist.model.unusable", "This model cannot be used here.", "Shown in the AI dialog when rules are asked of a model that cannot work on this computer and gives no reason.")
}

// startInstall begins the download a model needs. It is only called for
// a click on the button that names the download: nothing is fetched
// before the user agreed.
func (a *App) startInstall(id string) (any, int) {
	model := ai.Find(a.models(), id)
	if model == nil {
		return fail("There is no model called " + id), http.StatusBadRequest
	}
	status := model.Status()
	if status.State != ai.NeedsDownload {
		return fail(say("session.assist.download.unneeded", "This model needs no download.", "Shown in the AI dialog when a download is asked for a model that has nothing to download.")), http.StatusConflict
	}
	a.assist.mu.Lock()
	defer a.assist.mu.Unlock()
	if a.assist.install != nil && a.assist.install.Running {
		return fail(say("session.assist.download.running", "A download is under way already.", "Shown in the AI dialog when Download is chosen while the download of a model is still running.")), http.StatusConflict
	}
	ctx, cancel := context.WithCancel(context.Background())
	job := &Install{Provider: id, Total: status.Download.Bytes, Running: true}
	a.assist.install, a.assist.stopInstall = job, cancel
	go func() {
		defer cancel()
		err := model.Install(ctx, func(done, total int64) {
			a.assist.mu.Lock()
			job.Done, job.Total = done, total
			a.assist.mu.Unlock()
		})
		a.assist.mu.Lock()
		defer a.assist.mu.Unlock()
		job.Running = false
		switch {
		case errors.Is(err, context.Canceled):
			job.Error = say("session.assist.download.stopped", "The download was stopped.", "Shown in the AI dialog after the Cancel button ends the download of a model.")
		case err != nil:
			job.Error = sentence(err.Error())
		}
	}()
	started := *job
	return started, 0
}

// sentence starts a message with a capital letter.
func sentence(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

func (a *App) assistRoutes(mux *http.ServeMux) {
	a.remoteRoutes(mux)
	// The state of the models is asked of the system and the disk, which
	// can take a moment: not under the session's lock.
	mux.HandleFunc("GET /api/assist", func(w http.ResponseWriter, r *http.Request) {
		a.mu.Lock()
		last := a.settings.Assist
		a.mu.Unlock()
		reply(w, a.assistState(a.models(), last), 0)
	})
	post(mux, "/api/assist/suggest", a, func(in struct {
		Text  string `json:"text"`
		Model string `json:"model"`
	}) (any, int) {
		return a.suggest(in.Text, in.Model)
	})
	// The rules of a proposal as a config file, where the user says.
	post(mux, "/api/assist/save", a, func(in struct {
		Chain string `json:"chain"`
	}) (any, int) {
		return a.saveRules(in.Chain)
	})
	// A downloaded model is deleted from this computer: assist_delete.go.
	post(mux, "/api/assist/remove", a, func(in struct {
		Model string `json:"model"`
	}) (any, int) {
		return a.removeModel(in.Model)
	})
	// These two do not wait for the session: they are asked while it works.
	mux.HandleFunc("POST /api/assist/install", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model string `json:"model"`
		}
		if err := decodeBody(r, &in); err != nil {
			reply(w, fail("The request could not be read: "+err.Error()), http.StatusBadRequest)
			return
		}
		value, status := a.startInstall(in.Model)
		reply(w, value, status)
	})
	mux.HandleFunc("POST /api/assist/stop", func(w http.ResponseWriter, r *http.Request) {
		a.assist.mu.Lock()
		stops := []context.CancelFunc{a.assist.stopInstall, a.assist.stopRequest}
		a.assist.mu.Unlock()
		for _, stop := range stops {
			if stop != nil {
				stop() // one that has ended already does nothing
			}
		}
		reply(w, map[string]bool{"stopped": true}, 0)
	})
}

func decodeBody(r *http.Request, into any) error {
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(into)
}

// fetchHTTPS downloads over HTTPS only, redirects included. What arrives
// is checked against a pinned checksum by package ai.
func fetchHTTPS(ctx context.Context, address string) (io.ReadCloser, int64, error) {
	u, err := url.Parse(address)
	if err != nil || u.Scheme != "https" {
		return nil, 0, fmt.Errorf("%q is not an HTTPS address", address)
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return nil, 0, err
	}
	request.Header.Set("User-Agent", core.ProgramName)
	response, err := downloads.Do(request)
	if err != nil {
		var failed *url.Error
		if errors.As(err, &failed) {
			err = failed.Err // without the address: the message names the file
		}
		return nil, 0, err
	}
	if response.StatusCode != http.StatusOK {
		response.Body.Close()
		return nil, 0, fmt.Errorf("%s answered %s", response.Request.URL.Host, response.Status)
	}
	return response.Body, response.ContentLength, nil
}

var downloads = &http.Client{
	Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, ResponseHeaderTimeout: 30 * time.Second},
	CheckRedirect: func(next *http.Request, via []*http.Request) error {
		if next.URL.Scheme != "https" {
			return errors.New("the download was sent on to an address that is not HTTPS")
		}
		if len(via) >= 10 {
			return errors.New("the download was sent on too many times")
		}
		return nil
	},
}
