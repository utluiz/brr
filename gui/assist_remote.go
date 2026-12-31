package gui

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"brr/ai"
	"brr/ai/claude"
	"brr/core"
)

// AI assist with a model on the internet (ai.Remote, ai/claude): Claude,
// OpenAI, Google AI Studio, Groq, OpenRouter, or a server the user names.
//
// Such a model sees the request and the sample names (D22). They leave
// this computer only for a service that the user gave a key to, or named
// the address of: the dialog says what is sent, and where to, where the
// key is asked for, and again under the picker whenever such a model is
// chosen. No service is offered first unless it was used last.
//
// A key is kept where the system keeps secrets (App.Keys), never in the
// settings, and is never sent back to the page.

// Service is what the dialog shows of a model on the internet.
type Service struct {
	// Host is where the request and the names are sent.
	Host string `json:"host"`
	// Names is how many names are sent at most.
	Names int `json:"names"`
	// Key is where the key is: "kept", "environment", or "" when there is none.
	Key string `json:"key"`
	// Variable is the environment variable that holds the key, when it does.
	Variable string `json:"variable,omitempty"`
	// KeysAt is the page where a key is made. Opens says that the app can
	// open it in the browser.
	KeysAt string `json:"keys_at,omitempty"`
	Opens  bool   `json:"opens,omitempty"`
	// Model is the model that is asked; Default is the service's own choice.
	Model   string `json:"model"`
	Default string `json:"default,omitempty"`
	// Free says that the service can be used without paying, within
	// limits; Trains that what is sent then may be used to improve it.
	Free   bool `json:"free,omitempty"`
	Trains bool `json:"trains,omitempty"`
	// Own is a server of the user's own, at Address.
	Own     bool   `json:"own,omitempty"`
	Address string `json:"address,omitempty"`
	// Charges says that a request may cost money: it goes to a service, or
	// to a server that is not on this computer. The dialogs say so beside
	// the model, with Usage: about how many tokens a request takes.
	Charges bool          `json:"charges,omitempty"`
	Usage   *ServiceUsage `json:"usage,omitempty"`
}

// ServiceUsage is about how many tokens one request to a service takes:
// one for rules (assist.go), and one for a pattern (regex.go). They are
// measured on the prompts that the app sends.
type ServiceUsage struct {
	Rules   ai.Usage `json:"rules"`
	Pattern ai.Usage `json:"pattern"`
}

// The prompts are the same for every request but its last turn, so each
// is measured once.
var (
	shortUsage   = sync.OnceValue(func() ai.Usage { return ai.RulesUsage(&ai.Scripted{}) })
	patternUsage = sync.OnceValue(ai.PatternUsage)
	fullUsage    sync.Map // by the id of a model that gets the full prompt
)

// usageOf measures what a request to a model takes.
func usageOf(model ai.Provider) *ServiceUsage {
	rules := shortUsage()
	if info := model.Info(); info.Full {
		kept, ok := fullUsage.Load(info.ID)
		if !ok {
			kept, _ = fullUsage.LoadOrStore(info.ID, ai.RulesUsage(model))
		}
		rules = kept.(ai.Usage)
	}
	return &ServiceUsage{Rules: rules, Pattern: patternUsage()}
}

// onThisComputer reports whether a host, with or without a port, is this
// computer: a server there asks no money for its answers.
func onThisComputer(host string) bool {
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	host = strings.Trim(host, "[]")
	return host == "localhost" || host == "127.0.0.1" || host == "::1"
}

// ServiceChoice is what the settings keep of a service: the model to ask
// and, for a server of the user's own, its address.
type ServiceChoice struct {
	Model   string `json:"model,omitempty"`
	Address string `json:"address,omitempty"`
}

// remoteModels are the services as providers, each with the choices the
// settings keep for it.
func (a *App) remoteModels(choices map[string]ServiceChoice) []ai.Provider {
	models := append([]ai.Provider{claude.New(services, a.Keys)}, ai.Remote(sendHTTPS, a.Keys)...)
	for _, model := range models {
		if keyed, ok := model.(ai.Keyed); ok {
			choice := choices[keyed.Service().ID]
			_ = keyed.Choose(choice.Model, choice.Address) // an address that is refused is like none
		}
	}
	return models
}

// service is what the dialog shows of a provider, or nil for a model on
// this computer.
func (a *App) service(model ai.Provider) *Service {
	keyed, ok := model.(ai.Keyed)
	if !ok {
		return nil
	}
	of := keyed.Service()
	out := &Service{Host: of.Host(), Names: ai.MaxNames, KeysAt: of.KeysAt, Opens: of.KeysAt != "" && a.OpenURL != nil,
		Model: keyed.Model(), Default: of.Model, Free: of.Free, Trains: of.Trains, Own: of.Own}
	if of.Own {
		out.Address = keyed.Base()
		if u, err := url.Parse(out.Address); err == nil {
			out.Host = u.Host
		}
	}
	if out.Charges = out.Host != "" && !onThisComputer(out.Host); out.Charges {
		out.Usage = usageOf(model)
	}
	switch state := keyed.Key(); {
	case state.Kept:
		out.Key = "kept"
	case state.Environment:
		out.Key, out.Variable = "environment", of.Env
	}
	return out
}

// named is the name of a service as the window shows it. The services
// have names of their own, which stay; a server of the user's own is
// called what it is, in the language the session speaks.
func named(name string) string {
	for _, service := range ai.Services {
		if service.Own && service.Name == name {
			return say("session.assist.service.own", "Another server", "Name of the user's own model server, which has none of its own, in the model picker and in place of a service's name in AI assist errors.")
		}
	}
	return name
}

// keyed finds the service with an id.
func (a *App) keyed(id string) (ai.Keyed, map[string]string) {
	if keyed, ok := ai.Find(a.models(), id).(ai.Keyed); ok {
		return keyed, nil
	}
	return nil, fail("There is no service called " + id)
}

// whyNot says why a service did not answer, or why its key was not kept,
// in the language the session speaks. Package ai says which of the things
// it knows went wrong, and the words are written here; what the service or
// the system said itself stays in its own words.
func whyNot(err error) string {
	var failed *ai.Failed
	var key *ai.KeyError
	switch {
	case errors.As(err, &failed):
	case errors.Is(err, context.DeadlineExceeded):
		return say("session.assist.service.timeout", "The service took too long to answer.", "Error of AI assist when an AI service on the internet does not answer in time.")
	case errors.Is(err, ai.ErrNoKeyStore):
		return say("session.assist.key.no_store", "There is nowhere to keep a key on this computer.", "Error of AI assist when the computer has no password store in which the API key could be saved.")
	case errors.As(err, &key) && key.Removing:
		return say("session.assist.key.not_removed", "The key could not be removed: {reason}", "Error of AI assist when the saved API key cannot be deleted from the computer's password store; {reason} is what the system said.", "reason", key.Err)
	case errors.As(err, &key):
		return say("session.assist.key.not_kept", "The key could not be kept: {reason}", "Error of AI assist when the API key cannot be saved in the computer's password store; {reason} is what the system said.", "reason", key.Err)
	case errors.Is(err, ai.ErrNoKey):
		return say("session.assist.model.needs_key", "This model needs a key first.", "Shown in the AI dialog when rules are asked of a model on the internet before its key is given; key: an access code.")
	case errors.Is(err, ai.ErrNoAddress):
		return say("session.assist.address.missing", "Give the server's address first.", "Error of AI assist when the user's own model server is saved or asked without its web address.")
	default:
		return err.Error() // not one of the things above: as it was said
	}
	service := named(failed.Service)
	var says string
	switch failed.Kind {
	case ai.KeyRefused:
		says = say("session.assist.service.key_refused", "{service} did not accept the key.", "Error of AI assist when an AI service refuses the user's API key; {service} is the service's name.", "service", service)
	case ai.LimitReached:
		says = say("session.assist.service.limit", "{service} takes no more requests for now.", "Error of AI assist when an AI service limits how often it may be asked; {service} is the service's name.", "service", service)
	case ai.NoCredit:
		says = say("session.assist.service.no_credit", "The account at {service} has no credit for this.", "Error of AI assist when the user's account at an AI service has no money or quota left; {service} is the service's name.", "service", service)
	case ai.NoModel:
		says = say("session.assist.service.no_model", "{service} has no model called {model}.", "Error of AI assist when an AI service does not know the model asked for; {service} is the service's name, {model} the model's.", "service", service, "model", failed.Model)
	case ai.CutShort:
		says = say("session.assist.service.cut_short", "The answer of {service} was cut short.", "Error of AI assist when an AI service stopped before its answer was complete; {service} is the service's name.", "service", service)
	case ai.Declined:
		says = say("session.assist.model.declined", "The model declined to answer.", "Error of AI assist when the model refuses the request.")
	case ai.Unreachable:
		if failed.Detail != "" {
			return say("session.assist.service.unreachable.reason", "{service} could not be reached: {reason}", "Error of AI assist when no connection to an AI service could be made; {service} is the service's name, {reason} the system's reason, left as it is.", "service", service, "reason", failed.Detail) // the system's words, not the service's
		}
		says = say("session.assist.service.unreachable", "{service} could not be reached.", "Error of AI assist when no connection to an AI service on the internet could be made; {service} is the service's name.", "service", service)
	case ai.Unreadable:
		says = say("session.assist.service.unreadable", "The answer of {service} could not be used.", "Error of AI assist when what an AI service answered cannot be read; {service} is the service's name.", "service", service)
	default:
		says = say("session.assist.service.failed", "{service} did not answer the request.", "Error of AI assist when an AI service fails without a known reason; {service} is the service's name.", "service", service)
	}
	if failed.Wait > 0 {
		says += " " + say("session.assist.service.wait", "Try again in {seconds} seconds.", "Sentence added to an AI assist error when the service says how long to wait; {seconds} is the number of seconds.", "seconds", failed.Wait)
	}
	if failed.Status > 0 {
		says += " " + say("session.assist.service.status", "It answered with status {status}.", "Sentence added to an AI assist error, giving the HTTP status code the service answered with; {status} is that number, such as 500.", "status", failed.Status)
	}
	if failed.Detail != "" {
		says += " " + say("session.assist.service.says", "It says: {message}", "Sentence added to an AI assist error, quoting what the AI service answered; {message} is the service's own message, left as it is.", "message", failed.Detail)
	}
	// A key opens some of a service's models and not others: an account
	// without credit may still ask the cheaper ones, and one that pays
	// nothing only the free ones. The service does not say which.
	if other := failed.Kind == ai.NoCredit || failed.Kind == ai.NoModel || (failed.Kind == ai.LimitReached && failed.Wait == 0); other && failed.Model != "" {
		says += " " + say("session.assist.service.other_model", "Try another model than {model}: some models do not work with every key.", "Sentence added to an AI assist error when a service refuses a model for lack of credit, a limit or because it does not know it; it suggests naming another model in the dialog; {model} is the name of the model that was asked; key: an access code.", "model", failed.Model)
	}
	return says
}

// keyTimeout bounds the question to a service whether it takes a key, and
// the one for its list of models.
const keyTimeout = 30 * time.Second

// setKey asks a service whether it takes a key, and keeps the key then.
func (a *App) setKey(id, key string) (any, int) {
	keyed, missing := a.keyed(id)
	if keyed == nil {
		return missing, http.StatusBadRequest
	}
	if strings.TrimSpace(key) == "" {
		return fail(say("session.assist.key.missing", "Give the key first.", "Error of AI assist when the user saves or uses a service without typing its API key.")), http.StatusBadRequest
	}
	ctx, cancel := context.WithTimeout(context.Background(), keyTimeout)
	defer cancel()
	if err := keyed.SetKey(ctx, key); err != nil {
		return fail(whyNot(err)), http.StatusBadGateway
	}
	return a.assistNow(), 0
}

// assistNow is the state of the models as the dialog asks for it.
func (a *App) assistNow() AssistState {
	a.mu.Lock()
	last := a.settings.Assist
	a.mu.Unlock()
	return a.assistState(a.models(), last)
}

// choose sets the model that a service is asked for and, for a server of
// the user's own, its address. The session is locked: the settings keep both.
func (a *App) choose(id, model, address string) (any, int) {
	keyed, missing := a.keyed(id)
	if keyed == nil {
		return missing, http.StatusBadRequest
	}
	if keyed.Service().Own {
		if problem := ownServer(model, address); problem != "" {
			return fail(problem), http.StatusBadRequest
		}
	}
	if err := keyed.Choose(model, address); err != nil {
		return fail(refusedAddress(err)), http.StatusBadRequest
	}
	return a.chosen(id, keyed, ServiceChoice{Model: strings.TrimSpace(model)}), 0
}

// setServer sets up a server of the user's own: its address, its model
// and, where one is typed, its key. All of it is saved, or none of it: a
// key that the server does not take leaves the server that was set up
// before, with its key. The server is asked about the key, which takes a
// moment, so the session is locked only to keep the choice.
func (a *App) setServer(id, model, address, key string) (any, int) {
	keyed, missing := a.keyed(id)
	if keyed == nil {
		return missing, http.StatusBadRequest
	}
	server, ok := keyed.(ai.Server)
	if !ok || !keyed.Service().Own {
		return fail(id + " is not a server of the user's own"), http.StatusBadRequest
	}
	if problem := ownServer(model, address); problem != "" {
		return fail(problem), http.StatusBadRequest
	}
	ctx, cancel := context.WithTimeout(context.Background(), keyTimeout)
	defer cancel()
	var failed *ai.Failed
	var unkept *ai.KeyError
	switch err := server.SetServer(ctx, model, address, key); {
	case err == nil:
	case errors.As(err, &failed), errors.As(err, &unkept), errors.Is(err, ai.ErrNoKeyStore), errors.Is(err, context.DeadlineExceeded):
		return fail(whyNot(err)), http.StatusBadGateway
	default:
		return fail(refusedAddress(err)), http.StatusBadRequest
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.chosen(id, keyed, ServiceChoice{Model: keyed.Model()}), 0
}

// ownServer says what the address and the model typed for a server of the
// user's own lack, or "" when they can be set.
func ownServer(model, address string) string {
	switch {
	case strings.TrimSpace(address) == "":
		return say("session.assist.address.missing", "Give the server's address first.", "Error of AI assist when the user's own model server is saved or asked without its web address.")
	case strings.TrimSpace(model) == "":
		return say("session.assist.model.missing", "Name the model to ask.", "Error of AI assist when the user's own model server is saved without the name of a model.")
	}
	if u, err := url.Parse(strings.TrimSpace(address)); err != nil || u.Host == "" || !safeAddress(u) {
		return refusedAddress(err)
	}
	return ""
}

// refusedAddress says why the address of a server of the user's own was
// not taken.
func refusedAddress(err error) string {
	if errors.Is(err, ai.ErrAddressExtras) {
		return say("session.assist.address.extras", "Leave names, passwords, ? and # out of the address.", "Error of AI assist when the web address typed for the user's own model server carries a user name and a password, or anything after a question mark or a hash sign; ? and # are typed as shown.")
	}
	return say("session.assist.address.refused", "The address must start with https://, or with http:// for a server on this computer.", "Error of AI assist when the web address typed for the user's own model server is not allowed; https:// and http:// are typed as shown.")
}

// chosen keeps what was chosen for a service in the settings, with the
// address of a server of the user's own, and gives the models as they are
// then. The session is locked.
func (a *App) chosen(id string, keyed ai.Keyed, choice ServiceChoice) AssistState {
	if keyed.Service().Own {
		choice.Address = keyed.Base()
	}
	if a.settings.Services == nil {
		a.settings.Services = map[string]ServiceChoice{}
	}
	if a.settings.Services[id] = choice; choice == (ServiceChoice{}) {
		delete(a.settings.Services, id)
	}
	a.saveSettings()
	return a.assistState(a.models(), a.settings.Assist)
}

func (a *App) remoteRoutes(mux *http.ServeMux) {
	// These ask a service, which takes a moment: not under the session's lock.
	unlocked := func(path string, fn func(in struct{ Model, Key string }) (any, int)) {
		mux.HandleFunc("POST "+path, func(w http.ResponseWriter, r *http.Request) {
			var in struct{ Model, Key string }
			if err := decodeBody(r, &in); err != nil {
				reply(w, fail("The request could not be read: "+err.Error()), http.StatusBadRequest)
				return
			}
			value, status := fn(in)
			reply(w, value, status)
		})
	}
	unlocked("/api/assist/key", func(in struct{ Model, Key string }) (any, int) { return a.setKey(in.Model, in.Key) })
	unlocked("/api/assist/forget", func(in struct{ Model, Key string }) (any, int) {
		keyed, missing := a.keyed(in.Model)
		if keyed == nil {
			return missing, http.StatusBadRequest
		}
		if err := keyed.ForgetKey(); err != nil {
			return fail(whyNot(err)), http.StatusInternalServerError
		}
		return a.assistNow(), 0
	})
	// What a service offers, for the field that names the model.
	unlocked("/api/assist/models", func(in struct{ Model, Key string }) (any, int) {
		keyed, missing := a.keyed(in.Model)
		if keyed == nil {
			return missing, http.StatusBadRequest
		}
		ctx, cancel := context.WithTimeout(context.Background(), keyTimeout)
		defer cancel()
		names, err := keyed.Models(ctx)
		if err != nil {
			return fail(whyNot(err)), http.StatusBadGateway
		}
		return map[string][]string{"models": names}, 0
	})
	// The page where a key is made. The address is the service's own: a
	// page cannot have the app open another.
	unlocked("/api/assist/keys", func(in struct{ Model, Key string }) (any, int) {
		keyed, missing := a.keyed(in.Model)
		if keyed == nil {
			return missing, http.StatusBadRequest
		}
		address := keyed.Service().KeysAt
		if address == "" || a.OpenURL == nil {
			return fail(say("session.assist.keys_page.unavailable", "There is no page to open here.", "Error of AI assist when the app runs without a way to open a web page for making an API key.")), http.StatusNotImplemented
		}
		if err := a.OpenURL(address); err != nil {
			return fail(say("session.assist.keys_page.failed", "The page could not be opened: {reason}", "Error of AI assist when the web page for making an API key cannot be opened in the browser; {reason} is what the system said.", "reason", err)), http.StatusInternalServerError
		}
		return map[string]string{"opened": address}, 0
	})
	// A server of the user's own, with its key: asked about the key like
	// the ones above, and kept whole or not at all.
	mux.HandleFunc("POST /api/assist/server", func(w http.ResponseWriter, r *http.Request) {
		var in struct {
			Model   string `json:"model"`
			Name    string `json:"name"`
			Address string `json:"address"`
			Key     string `json:"key"`
		}
		if err := decodeBody(r, &in); err != nil {
			reply(w, fail("The request could not be read: "+err.Error()), http.StatusBadRequest)
			return
		}
		value, status := a.setServer(in.Model, in.Name, in.Address, in.Key)
		reply(w, value, status)
	})
	post(mux, "/api/assist/choose", a, func(in struct {
		Model   string `json:"model"`
		Name    string `json:"name"`
		Address string `json:"address"`
	}) (any, int) {
		return a.choose(in.Model, in.Name, in.Address)
	})
}

// maxAnswer caps what is read of a service's reply.
const maxAnswer = 4 << 20

// sendHTTPS makes a request to a service: over HTTPS, or over plain HTTP
// to this computer, where a server of the user's own may listen.
func sendHTTPS(ctx context.Context, method, address string, header map[string]string, body []byte) (ai.Reply, error) {
	u, err := url.Parse(address)
	if err != nil || !safeAddress(u) {
		return ai.Reply{}, errors.New(say("session.assist.address.not_https", "the address is not an HTTPS address", "Reason, in lower case because it follows another sentence, why AI assist refuses to send a request: the service's web address is not secure."))
	}
	request, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return ai.Reply{}, err
	}
	for name, value := range header {
		request.Header.Set(name, value)
	}
	request.Header.Set("User-Agent", core.ProgramName)
	response, err := services.Do(request)
	if err != nil {
		var failed *url.Error
		if errors.As(err, &failed) {
			err = failed.Err // without the address: the message names the service
		}
		return ai.Reply{}, err
	}
	defer response.Body.Close()
	answer, err := io.ReadAll(io.LimitReader(response.Body, maxAnswer))
	if err != nil {
		return ai.Reply{}, err
	}
	reply := ai.Reply{Status: response.StatusCode, Header: map[string]string{}, Body: answer}
	for name := range response.Header {
		reply.Header[strings.ToLower(name)] = response.Header.Get(name)
	}
	return reply, nil
}

// safeAddress is HTTPS, or HTTP to this computer.
func safeAddress(u *url.URL) bool {
	host := u.Hostname()
	return u.Scheme == "https" || (u.Scheme == "http" && (host == "localhost" || host == "127.0.0.1" || host == "::1"))
}

// services is the client of the requests to the services. A request
// carries a key, so it is not sent on to another address; how long it may
// take is the caller's to say.
var services = &http.Client{
	Transport: &http.Transport{Proxy: http.ProxyFromEnvironment, TLSHandshakeTimeout: 15 * time.Second},
	CheckRedirect: func(next *http.Request, via []*http.Request) error {
		return errors.New(say("session.assist.service.redirected", "the service sent the request on to another address", "Reason, in lower case because it follows another sentence, why AI assist stops a request: the service redirected it to a different web address."))
	},
}
