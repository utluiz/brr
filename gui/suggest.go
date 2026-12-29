package gui

import (
	"bytes"
	"encoding/json"
	"slices"
	"strings"
	"unicode"

	"brr/core"
)

// Suggestions are steps that would tidy the names as they stand: a start
// they all share, numbers of uneven length, a date written another way.
// A mode that shows steps offers each as one click.
//
// What to offer is a guess from the names; whether it is worth offering
// is the engine's call. Each guess is run on the names, and only one that
// changes a name, and breaks none, is kept. So a suggestion that was
// taken, or that no longer applies, goes away by itself.

// Suggestion is a step that is ready to add to the chain.
type Suggestion struct {
	Label string `json:"label"`
	// Example is what the step does to the first name it changes.
	Example string `json:"example"`
	// Step is the step, as in a config file.
	Step map[string]any `json:"step"`
}

// suggestFrom is how many names the suggestions are made from.
const suggestFrom = 300

// suggestions looks at the names the chain gives the selected items, or
// every item while none is selected.
//
// A suggestion never undoes a step. It deals with something the names on
// disk have, and that no step of the chain deals with yet: a start that a
// step added is not offered for removal, nor lower case after a step that
// sets the case.
func (a *App) suggestions() []Suggestion {
	var names, disk []core.FileEntry
	for i := range a.plan.Items {
		it := &a.plan.Items[i]
		if len(a.selected) > 0 && !a.input.Selected[it.Source] {
			continue
		}
		entry := a.input.Files[it.Source]
		disk = append(disk, entry)
		entry.Name = it.To
		if names = append(names, entry); len(names) == suggestFrom {
			break
		}
	}
	out := suggest(names, a.input.Rules)
	if len(a.chain.Actions) == 0 || len(out) == 0 {
		return out
	}
	there := map[string]string{} // the kind of step, and the text it removes from the names on disk
	for _, s := range suggest(disk, a.input.Rules) {
		there[kind(s)] = words(s)
	}
	for _, step := range a.chain.Actions {
		if step.Action != nil {
			delete(there, step.Action.Type())
		}
	}
	return slices.DeleteFunc(out, func(s Suggestion) bool {
		text, ok := there[kind(s)]
		return !ok || text != words(s)
	})
}

// kind is the type of the step a suggestion adds.
func kind(s Suggestion) string {
	name, _ := s.Step["type"].(string)
	return name
}

// words is the text a suggestion removes, as its letters and digits in
// lower case: IMG_ is still there after a step made it img-.
func words(s Suggestion) string {
	text, _ := s.Step["text"].(string)
	return strings.Map(func(r rune) rune {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			return unicode.ToLower(r)
		}
		return -1
	}, text)
}

// suggest returns the steps worth offering for these names.
func suggest(files []core.FileEntry, rules core.NameRules) []Suggestion {
	out := []Suggestion{}
	for _, guess := range guesses(files) {
		if example, ok := try(guess.Step, files, rules); ok {
			guess.Example = example
			out = append(out, guess)
		}
	}
	return out
}

// try runs one step on the names. It reports the first change, and
// whether the step is worth offering.
func try(step map[string]any, files []core.FileEntry, rules core.NameRules) (example string, ok bool) {
	data, err := json.Marshal(map[string]any{"version": core.Version, "actions": []any{step}})
	if err != nil {
		return "", false
	}
	p, _, problems := core.Load(bytes.NewReader(data), core.JSON, "")
	if core.HasErrors(problems) {
		return "", false
	}
	chain, _ := core.Compile(p)
	if chain == nil {
		return "", false
	}
	plan := chain.Preview(core.Input{Files: slices.Clone(files), Rules: rules})
	for i := range plan.Items {
		it := &plan.Items[i]
		if core.HasErrors(it.Issues) {
			return "", false // two names would become one, or a name would not be allowed
		}
		if it.Changed() && example == "" {
			example = it.From + " → " + it.To
		}
	}
	return example, example != ""
}

// literal writes a text for a field that reads {tokens}.
var literal = strings.NewReplacer("{", "{{", "}", "}}")

// guesses lists what may be worth doing, the most telling first.
func guesses(files []core.FileEntry) []Suggestion {
	stems := make([][]rune, len(files))
	for i, f := range files {
		stems[i] = []rune(stemOf(f))
	}
	var out []Suggestion
	add := func(label string, step map[string]any) {
		out = append(out, Suggestion{Label: label, Step: step})
	}
	if start := sharedStart(stems); start != "" {
		add(say("session.suggest.remove_prefix", "Remove “{text}” from the start", "Suggested step, a button in the Recipe mode; a click adds a step that removes what every name starts with; {text} is that text.", "text", short(start)),
			map[string]any{"type": "remove_prefix", "text": literal.Replace(start)})
	}
	if end := sharedEnd(stems); end != "" {
		add(say("session.suggest.remove_suffix", "Remove “{text}” from the end", "Suggested step, a button in the Recipe mode; a click adds a step that removes what every name ends with; {text} is that text.", "text", short(end)),
			map[string]any{"type": "remove_suffix", "text": literal.Replace(end)})
	}
	if which, width := unevenNumbers(stems); width > 0 {
		step := map[string]any{"type": "renumber", "width": width}
		if which != "first" {
			step["occurrence"] = which
		}
		add(say("session.suggest.renumber", "Numbers with {digits} digits", "Suggested step, a button in the Recipe mode; a click adds a step that pads numbers with zeros; {digits} is the number of digits.", "digits", width), step)
	}
	add(say("session.suggest.reformat_date", "Dates as YYYY-MM-DD", "Suggested step, a button in the Suggested row of the Recipe mode; a click adds a step that writes dates as year-month-day."),
		map[string]any{"type": "reformat_date", "to": "YYYY-MM-DD"})
	add(say("session.suggest.extension", "Extensions in lower case", "Suggested step, a button in the Suggested row of the Recipe mode; a click adds a step that puts every extension in small letters."),
		map[string]any{"type": "extension", "mode": "lower"})
	if mixedCase(stems) {
		add(say("session.suggest.case", "Names in lower case", "Suggested step, a button in the Suggested row of the Recipe mode; a click adds a step that puts every name in small letters."),
			map[string]any{"type": "case", "to": "lower"})
	}
	add(say("session.suggest.clean", "Tidy up spaces", "Suggested step, a button in the Recipe mode; a click adds a step that removes spaces at the ends and doubled spaces."),
		map[string]any{"type": "clean", "trim": true, "collapse_spaces": true})
	add(say("session.suggest.decode", "%20 and the like as characters", "Suggested step in Recipe, offered when names hold web codes such as %20: a click turns them back into the characters they stand for."),
		map[string]any{"type": "decode"})
	return out
}

// stemOf is a name without its extension.
func stemOf(f core.FileEntry) string {
	if dot := strings.LastIndex(f.Name, "."); dot > 0 && !f.IsDir {
		return f.Name[:dot]
	}
	return f.Name
}

// short keeps a label short.
func short(text string) string {
	if r := []rune(text); len(r) > 24 {
		return string(r[:23]) + "…"
	}
	return text
}

// sameRun reports whether two characters next to each other belong to one
// word or one number.
func sameRun(a, b rune) bool {
	return unicode.IsDigit(a) && unicode.IsDigit(b) || unicode.IsLetter(a) && unicode.IsLetter(b)
}

// sharedStart is what every name begins with, or "". It never ends inside
// a word or a number: IMG_0001 and IMG_0002 share IMG_, not IMG_000. It
// is at least two characters, and leaves something of every name.
func sharedStart(names [][]rune) string {
	if len(names) < 2 {
		return ""
	}
	shared := names[0]
	for _, name := range names[1:] {
		i := 0
		for i < len(shared) && i < len(name) && shared[i] == name[i] {
			i++
		}
		shared = shared[:i]
	}
	for cut := true; cut && len(shared) > 0; {
		cut = false
		for _, name := range names {
			if len(name) > len(shared) && sameRun(shared[len(shared)-1], name[len(shared)]) {
				cut = true
				shared = shared[:len(shared)-1]
				break
			}
		}
	}
	if len(shared) < 2 {
		return ""
	}
	for _, name := range names {
		if len(name) == len(shared) {
			return ""
		}
	}
	return string(shared)
}

// sharedEnd is what every name ends with, under the rules of sharedStart.
func sharedEnd(names [][]rune) string {
	turned := make([][]rune, len(names))
	for i, name := range names {
		turned[i] = slices.Clone(name)
		slices.Reverse(turned[i])
	}
	end := []rune(sharedStart(turned))
	slices.Reverse(end)
	return string(end)
}

// unevenNumbers finds a number that the names write with more or fewer
// digits, as in photo 7 and photo 12. It gives which number of the name
// that is (first, last or its place) and the digits to write it with; a
// width of 0 means there is none. The names that hold numbers must be
// alike but for their digits, so that the day of a date in one name is not
// taken for the counter of another.
func unevenNumbers(names [][]rune) (which any, width int) {
	var shape string
	var lengths [][]int // for each name with numbers: how long each one is
	for _, name := range names {
		var own strings.Builder
		var runs []int
		for i := 0; i < len(name); i++ {
			if !unicode.IsDigit(name[i]) {
				own.WriteRune(name[i])
				continue
			}
			start := i
			for i+1 < len(name) && unicode.IsDigit(name[i+1]) {
				i++
			}
			own.WriteByte(0) // stands for a number
			runs = append(runs, i+1-start)
		}
		if len(runs) == 0 {
			continue
		}
		if len(lengths) > 0 && (own.String() != shape || len(runs) != len(lengths[0])) {
			return nil, 0
		}
		shape = own.String()
		lengths = append(lengths, runs)
	}
	if len(lengths) < 2 {
		return nil, 0
	}
	for k := range lengths[0] {
		least, most := lengths[0][k], lengths[0][k]
		for _, runs := range lengths {
			least, most = min(least, runs[k]), max(most, runs[k])
		}
		if least == most || most > 9 {
			continue
		}
		switch k {
		case 0:
			return "first", most
		case len(lengths[0]) - 1:
			return "last", most
		}
		return k + 1, most
	}
	return nil, 0
}

// mixedCase reports whether some names have capital letters and others
// have none.
func mixedCase(names [][]rune) bool {
	var some, none bool
	for _, name := range names {
		letters, capitals := false, false
		for _, r := range name {
			letters = letters || unicode.IsLetter(r)
			capitals = capitals || unicode.IsUpper(r)
		}
		if letters {
			some, none = some || capitals, none || !capitals
		}
	}
	return some && none
}
