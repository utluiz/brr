package ai

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"time"
)

// The system's own model. On a Mac that is Apple Intelligence, reached
// through fm, the command for Apple's Foundation Models that macOS 27
// ships: nothing to download, nothing of ours to build or to sign.
//
// fm refuses every command until an administrator accepts its terms once,
// with "sudo fm license": until then the model is listed with those words.
// Run for real on macOS 27.2 (29 Dec 2026).
//
// Windows has a built-in model on some computers only, and Microsoft is
// replacing it (D25): there the picker lists the llama.cpp models.

const fmPath = "/usr/bin/fm"

// system returns the provider of the system's own model, or nil where
// the system has no model that this program can reach.
func system() Provider {
	if runtime.GOOS != "darwin" {
		return nil
	}
	if info, err := os.Stat(fmPath); err != nil || info.IsDir() {
		return nil
	}
	return &apple{fm: fmPath}
}

type apple struct{ fm string }

func (a *apple) Info() Info {
	return Info{ID: "apple", Name: "Apple Intelligence", Local: true, Note: "Built into this Mac. Nothing to download."}
}

// call runs fm and returns what it printed, without the colours a
// terminal would show.
func (a *apple) call(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, a.fm, args...)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	cmd.Env = append(os.Environ(), "NO_COLOR=1", "TERM=dumb")
	err := cmd.Run()
	return strings.TrimSpace(colours.ReplaceAllString(out.String(), "")), err
}

var colours = regexp.MustCompile("\x1b\\[[0-9;]*[A-Za-z]")

func (a *apple) Status() Status {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	// "fm license --status" ends with 0 once the terms are accepted.
	if _, err := a.call(ctx, "license", "--status"); err != nil {
		return Status{State: Unavailable, Why: "Its terms are not accepted on this Mac yet.",
			Fix: "An administrator accepts them once, in Terminal: sudo fm license"}
	}
	// "fm models" has a line for each model: "✓ system ()" for the one on
	// this Mac when it can be used, "✗ system (why not)" when it cannot. The
	// other line, pcc, is Apple's model in the cloud, which is not used; fm
	// ends with an error when either is missing, so that says nothing.
	said, _ := a.call(ctx, "models")
	return modelStatus(said)
}

// modelStatus reads what "fm models" printed.
func modelStatus(said string) Status {
	for _, line := range strings.Split(said, "\n") {
		words := strings.Fields(line)
		if len(words) < 2 || words[1] != "system" {
			continue
		}
		if words[0] == "✓" {
			return Status{State: Ready}
		}
		why := strings.TrimSpace(strings.Trim(strings.Join(words[2:], " "), "()"))
		if why == "" {
			return Status{State: Unavailable, Why: "macOS says that it cannot be used on this Mac."}
		}
		// What macOS says to do about it is part of its sentence.
		status := Status{State: Unavailable, Why: why}
		if lower := strings.ToLower(why); strings.Contains(lower, "settings") || strings.Contains(lower, "try again") {
			status.Fix = "Then choose Check Again."
		}
		return status
	}
	return Status{State: Unavailable, Why: lastLine(said, "macOS does not say whether its model can be used.")}
}

func (a *apple) Install(context.Context, func(done, total int64)) error { return nil }

func (a *apple) Complete(ctx context.Context, prompt Prompt) (string, error) {
	if len(prompt.Messages) == 0 {
		return "", errors.New("There is nothing to ask.")
	}
	// fm takes instructions and one prompt: the earlier turns go with the
	// instructions, as examples.
	var rules strings.Builder
	last := prompt.Messages[len(prompt.Messages)-1]
	for i, turn := range prompt.Messages[:len(prompt.Messages)-1] {
		switch turn.Role {
		case "system":
			rules.WriteString(turn.Content + "\n\nAnswer with the JSON only.\n")
		case "user":
			if i == 1 {
				rules.WriteString("\nExamples:\n")
			}
			rules.WriteString("\n" + turn.Content + "\n")
		default:
			rules.WriteString("Answer: " + turn.Content + "\n")
		}
	}
	args := []string{"respond", "--no-stream", "--greedy", "--instructions", rules.String()}
	work, err := os.MkdirTemp("", "brr-ai-")
	if err != nil {
		return "", err
	}
	defer os.RemoveAll(work)
	schema := filepath.Join(work, "schema.json")
	written, err := appleSchema(prompt.Schema)
	if err == nil {
		err = os.WriteFile(schema, written, 0o600)
	}
	if err != nil {
		return "", err
	}
	said, err := a.call(ctx, append(args, "--schema", schema, last.Content)...)
	if err != nil && ctx.Err() == nil && strings.Contains(strings.ToLower(said), "schema") {
		// fm did not read the schema. The instructions describe the answer
		// too, and the engine checks whatever comes back.
		said, err = a.call(ctx, append(args, last.Content)...)
	}
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", errors.New("Apple Intelligence did not answer: " + lastLine(said, err.Error()))
	}
	return said, nil
}

// appleSchema writes a JSON Schema the way fm reads one, which is the way
// Apple's framework writes its own (see "fm schema object"): every object
// has a name ("title") and the order of its properties ("x-order"), the
// choices of an anyOf are named types under $defs, and a fixed value is an
// enum of one. A plain JSON Schema is refused as invalid.
func appleSchema(schema []byte) ([]byte, error) {
	root, err := ordered(json.NewDecoder(bytes.NewReader(schema)))
	if err != nil {
		return nil, err
	}
	var defs object
	out, ok := appleType(root, "Rules", &defs).(object)
	if !ok {
		return nil, errors.New("the schema is not an object")
	}
	return json.Marshal(append(out, pair{"$defs", defs}))
}

// appleType converts one type of a schema. name is what to call it; the
// named types it holds are added to defs.
func appleType(node any, name string, defs *object) any {
	in, ok := node.(object)
	if !ok {
		return node
	}
	if value, ok := in.get("const"); ok {
		return object{{"type", "string"}, {"enum", []any{value}}}
	}
	if choices, ok := in.get("anyOf"); ok {
		var refs []any
		for i, choice := range choices.([]any) {
			// A choice is named after the value of its "type", which tells the choices apart.
			called := name + strconv.Itoa(i+1)
			if props, ok := choice.(object).get("properties"); ok {
				if kind, ok := props.(object).get("type"); ok {
					if value, ok := kind.(object).get("const"); ok {
						called, _ = value.(string)
					}
				}
			}
			*defs = append(*defs, pair{called, appleType(choice, called, defs)})
			refs = append(refs, object{{"$ref", "#/$defs/" + called}})
		}
		*defs = append(*defs, pair{name, object{{"title", name}, {"anyOf", refs}}})
		return object{{"$ref", "#/$defs/" + name}}
	}
	var out object
	if _, typed := in.get("type"); !typed {
		if _, ok := in.get("enum"); ok {
			out = append(out, pair{"type", "string"})
		}
	}
	for _, p := range in {
		switch p.key {
		case "properties":
			var props object
			var order []any
			for _, prop := range p.value.(object) {
				props = append(props, pair{prop.key, appleType(prop.value, prop.key, defs)})
				order = append(order, prop.key)
			}
			out = append(out, pair{"title", name}, pair{"properties", props}, pair{"x-order", order})
		case "items":
			out = append(out, pair{"items", appleType(p.value, "Action", defs)})
		default:
			out = append(out, p)
		}
	}
	return out
}

func (o object) get(key string) (any, bool) {
	for _, p := range o {
		if p.key == key {
			return p.value, true
		}
	}
	return nil, false
}

// ordered reads JSON and keeps the order of the keys of its objects.
func ordered(dec *json.Decoder) (any, error) {
	token, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch token {
	case json.Delim('{'):
		out := object{}
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, err
			}
			value, err := ordered(dec)
			if err != nil {
				return nil, err
			}
			out = append(out, pair{key.(string), value})
		}
		_, err = dec.Token()
		return out, err
	case json.Delim('['):
		out := []any{}
		for dec.More() {
			value, err := ordered(dec)
			if err != nil {
				return nil, err
			}
			out = append(out, value)
		}
		_, err = dec.Token()
		return out, err
	}
	return token, nil
}
