// Package claude asks Claude for the rules, through Anthropic's API and
// its own Go client.
//
// Claude does not speak the dialect of the other services (ai.Remote), so
// it is a provider of its own. It is a package of its own so that a
// program with no use for it, the command line, does not carry the client.
package claude

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/anthropics/anthropic-sdk-go/v2"
	"github.com/anthropics/anthropic-sdk-go/v2/option"
	"github.com/anthropics/anthropic-sdk-go/v2/packages/param"

	"brr/ai"
)

// Service is Anthropic's API. The model is the one asked when the user
// names none.
var Service = ai.Service{ID: "claude", Name: "Claude", Base: "https://api.anthropic.com", Model: "claude-opus-5-6",
	KeysAt: "https://platform.claude.com/settings/keys", Env: "ANTHROPIC_API_KEY"}

// answerBudget bounds an answer, its thinking included. The answer is a
// few lines; the rest is room for a model that thinks first.
const answerBudget = 16000

// asked is what a model's requests leave out: what it refused before.
// Every model on offer takes all three; an older one may not.
type asked struct {
	schema, effort, fallbacks bool // true: left out
}

type provider struct {
	client *http.Client // the app's, or nil for the client's own
	key    *ai.Holder

	mu      sync.Mutex
	model   string
	learned map[string]asked // by model
}

// New is Claude as a provider. Its requests go out through client, and
// its key is the one that keys keeps, or else the one of the environment:
// no other sign-in of this computer is used, since a request may only go
// out with a key the user gave for it (D22).
func New(client *http.Client, keys ai.Keys) ai.Provider {
	return &provider{client: client, key: ai.Hold(Service, keys)}
}

func (p *provider) Service() ai.Service { return Service }

func (p *provider) Info() ai.Info {
	return ai.Info{ID: Service.ID, Name: Service.Name, Full: true,
		Note: "A service on the internet: the request and up to " + strconv.Itoa(ai.MaxNames) + " names are sent to it."}
}

func (p *provider) Key() ai.KeyState {
	_, state := p.key.Secret()
	return state
}

func (p *provider) Status() ai.Status {
	if key, _ := p.key.Secret(); key == "" {
		return ai.Status{State: ai.NeedsKey}
	}
	return ai.Status{State: ai.Ready}
}

func (p *provider) Install(ctx context.Context, progress func(done, total int64)) error { return nil }

func (p *provider) Model() string {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.model != "" {
		return p.model
	}
	return Service.Model
}

func (p *provider) Base() string { return Service.Base }

func (p *provider) Choose(model, base string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.model = strings.TrimSpace(model)
	return nil
}

// with is a client that sends one key, and takes nothing else from the
// environment.
func (p *provider) with(key string) anthropic.Client {
	// No retries: the window says what went wrong, and how long to wait.
	options := []option.RequestOption{option.WithoutEnvironmentDefaults(), option.WithAPIKey(key), option.WithMaxRetries(0)}
	if p.client != nil {
		options = append(options, option.WithHTTPClient(p.client))
	}
	return anthropic.NewClient(options...)
}

func (p *provider) SetKey(ctx context.Context, key string) error {
	key = strings.TrimSpace(key)
	if key == "" {
		return ai.ErrNoKey
	}
	// Listing the models costs nothing and tells whether the key is one of
	// Anthropic's. A key may be good and still not allowed to list them,
	// so only a plain no stops it.
	var failed *ai.Failed
	if _, err := p.list(ctx, key); ctx.Err() != nil {
		return ctx.Err()
	} else if errors.As(err, &failed) && (failed.Kind == ai.KeyRefused || failed.Kind == ai.Unreachable) {
		return err
	}
	return p.key.Keep(key)
}

func (p *provider) ForgetKey() error { return p.key.Forget() }

func (p *provider) Models(ctx context.Context) ([]string, error) {
	key, _ := p.key.Secret()
	if key == "" {
		return nil, ai.ErrNoKey
	}
	offers, err := p.list(ctx, key)
	if err != nil {
		return nil, err
	}
	return ai.Few(offers, Service.Model, p.Model()), nil
}

// list asks Anthropic for its models. Its list says when each came out
// and where it stands: one that is deprecated is on its way out, and one
// that is retired answers no more.
func (p *provider) list(ctx context.Context, key string) ([]ai.Offer, error) {
	client := p.with(key)
	page, err := client.Models.List(ctx, anthropic.ModelListParams{Limit: param.NewOpt(int64(100))})
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, p.failed(err, "")
	}
	offers := make([]ai.Offer, 0, len(page.Data))
	for _, model := range page.Data {
		offer := ai.Offer{ID: model.ID,
			Ends:     model.Lifecycle == anthropic.ModelInfoLifecycleDeprecated,
			Inactive: model.Lifecycle == anthropic.ModelInfoLifecycleRetired}
		if at := model.CreatedAt.Unix(); at > 0 { // the first second of 1970 stands for "not known"
			offer.Created = at
		}
		offers = append(offers, offer)
	}
	return offers, nil
}

func (p *provider) Complete(ctx context.Context, prompt ai.Prompt) (string, error) {
	key, _ := p.key.Secret()
	if key == "" {
		return "", ai.ErrNoKey
	}
	client, model := p.with(key), p.Model()
	p.mu.Lock()
	how := p.learned[model]
	p.mu.Unlock()
	if len(prompt.Strict) == 0 {
		how.schema = true
	}
	// A request that is refused for how it is written is written again
	// without what was refused. An answer that broke the schema is asked
	// for once more: the same request can succeed.
	broke := false
	for try := 0; ; try++ {
		message, err := client.Beta.Messages.New(ctx, p.request(prompt, model, how))
		if ctx.Err() != nil {
			return "", ctx.Err() // the user stopped it
		}
		if err != nil {
			failed := p.failed(err, model)
			next, changed := how.without(failed)
			if !changed || try == 4 {
				return "", failed
			}
			how = next
			continue
		}
		if message.StopReason == anthropic.BetaStopReasonSchemaEnforcementFailed && !broke {
			broke = true
			continue
		}
		answer, failed := p.answer(message)
		if failed != nil {
			return "", failed
		}
		p.mu.Lock()
		if p.learned == nil {
			p.learned = map[string]asked{}
		}
		p.learned[model] = how
		p.mu.Unlock()
		return answer, nil
	}
}

// request writes a request. The instructions are the system prompt, the
// worked examples earlier turns.
//
// Thinking is left to the model, at low effort: the task is small and the
// window waits for the answer. If Claude declines a request, the service
// may answer it with another of its models (fallbacks).
func (p *provider) request(prompt ai.Prompt, model string, how asked) anthropic.BetaMessageNewParams {
	params := anthropic.BetaMessageNewParams{Model: anthropic.Model(model), MaxTokens: answerBudget}
	for _, turn := range prompt.Messages {
		block := anthropic.NewBetaTextBlock(turn.Content)
		switch turn.Role {
		case "system":
			params.System = append(params.System, anthropic.BetaTextBlockParam{Text: turn.Content})
		case "assistant":
			params.Messages = append(params.Messages, anthropic.BetaMessageParam{
				OfAssistant: &anthropic.BetaAssistantMessageParam{Content: []anthropic.BetaContentBlockParamUnion{block}}})
		default:
			params.Messages = append(params.Messages, anthropic.NewBetaUserMessage(block))
		}
	}
	if !how.effort {
		params.OutputConfig.Effort = anthropic.BetaOutputConfigEffortLow
	}
	if !how.schema {
		params.OutputConfig.Format = anthropic.BetaJSONOutputFormatParam{Schema: json.RawMessage(prompt.Strict)}
	}
	if !how.fallbacks {
		params.Fallbacks = anthropic.BetaFallbacksParamOfDefault()
		params.Betas = []anthropic.AnthropicBeta{anthropic.AnthropicBetaServerSideFallback2026_07_01}
	}
	return params
}

// without is how to write a request again after the API refused it: one
// thing less. It reports whether there was a thing to leave out.
func (a asked) without(failed *ai.Failed) (asked, bool) {
	if failed.Kind != ai.OtherFailure {
		return a, false
	}
	said := strings.ToLower(failed.Detail)
	switch {
	case !a.fallbacks && strings.Contains(said, "fallback"):
		a.fallbacks = true
	case !a.effort && strings.Contains(said, "effort"):
		a.effort = true
	case !a.schema && (strings.Contains(said, "schema") || strings.Contains(said, "output_config") || strings.Contains(said, "format")):
		a.schema = true
	default:
		return a, false
	}
	return a, true
}

// answer reads a reply: the model's JSON, or why there is none.
func (p *provider) answer(message *anthropic.BetaMessage) (string, *ai.Failed) {
	var text strings.Builder
	for _, block := range message.Content {
		if block, ok := block.AsAny().(anthropic.BetaTextBlock); ok {
			text.WriteString(block.Text)
		}
	}
	switch message.StopReason {
	case anthropic.BetaStopReasonRefusal:
		return "", &ai.Failed{Service: Service.Name, Kind: ai.Declined, Detail: brief(message.StopDetails.Explanation)}
	case anthropic.BetaStopReasonMaxTokens, anthropic.BetaStopReasonModelContextWindowExceeded:
		return "", &ai.Failed{Service: Service.Name, Kind: ai.CutShort}
	case anthropic.BetaStopReasonSchemaEnforcementFailed:
		return "", &ai.Failed{Service: Service.Name, Kind: ai.Unreadable}
	}
	if strings.TrimSpace(text.String()) == "" {
		return "", &ai.Failed{Service: Service.Name, Kind: ai.Unreadable}
	}
	return ai.WithoutNulls(text.String()), nil
}

// failed is why a request got no answer, in the terms of package ai.
func (p *provider) failed(err error, model string) *ai.Failed {
	failed := &ai.Failed{Service: Service.Name, Kind: ai.OtherFailure, Model: model}
	var refused *anthropic.Error
	if !errors.As(err, &refused) {
		failed.Kind, failed.Detail = ai.Unreachable, brief(err.Error()) // no reply at all
		return failed
	}
	failed.Detail = brief(refused.Message)
	switch kind := refused.Type(); {
	case refused.StatusCode == 401, kind == anthropic.ErrorTypeAuthenticationError:
		failed.Kind = ai.KeyRefused
	case refused.StatusCode == 402, kind == anthropic.ErrorTypeBillingError, strings.Contains(strings.ToLower(refused.Message), "credit balance"):
		failed.Kind = ai.NoCredit
	case refused.StatusCode == 429, refused.StatusCode == 529:
		failed.Kind = ai.LimitReached
		if refused.Response != nil {
			if wait, err := strconv.Atoi(refused.Response.Header.Get("retry-after")); err == nil && wait > 0 {
				failed.Wait = wait
			}
		}
	case refused.StatusCode == 404:
		failed.Kind = ai.NoModel
	}
	if failed.Detail == "" && failed.Kind == ai.OtherFailure {
		failed.Status = refused.StatusCode
	}
	return failed
}

// brief is the API's own words, cut to what a line of the window holds.
func brief(text string) string {
	text = strings.Join(strings.Fields(text), " ")
	if len(text) > 300 {
		text = text[:300] + "…"
	}
	return text
}
