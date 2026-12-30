package ai

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"brr/core"
)

// A pattern from a request in plain language: the window's pattern editor
// asks for one regular expression, where AI assist asks for a chain.
//
// The engine is the validator here too. A pattern that it cannot read
// goes back to the model once, with the engine's words for what is wrong;
// so does one that finds nothing in the names the model was shown. What
// comes back can be read by the engine; whether it finds what was asked
// for is for the editor to show, on the names of the folder.
//
// A small model writes patterns badly (docs/reference/ai.md). The request
// is the same for every model: it is short, and the large model of a
// service is the one that is expected to answer it well.

// PatternUse is what a rule does with the pattern that is asked for.
type PatternUse string

const (
	// UseReplace: what matches is replaced or deleted.
	UseReplace PatternUse = "replace"
	// UseOnlyIf: a rule is for the files whose name matches.
	UseOnlyIf PatternUse = "only_if"
	// UseWithin: a rule edits what matches, and leaves the rest.
	UseWithin PatternUse = "within"
	// UseSplit: the name is cut into parts where the pattern matches.
	UseSplit PatternUse = "split"
)

// PatternRequest is what the user asked a pattern for.
type PatternRequest struct {
	// Text says what the pattern should find, in plain language.
	Text string
	// Names are a few names of the items the pattern is for. The model
	// sees them (D22); MaxNames of them at most.
	Names []string
	// Use is what the rule does with the pattern; UseReplace when empty.
	Use PatternUse
	// Target is the part of a name that the pattern is tried on: the name
	// without its extension when empty.
	Target core.Target
}

// WrittenPattern is a pattern that a model wrote and the engine can read.
type WrittenPattern struct {
	Pattern string
	// Says is what the pattern finds, in the model's plain words.
	Says string
	// Found is how many of the sample names it finds something in, of Tried.
	Found, Tried int
	// Attempts is 2 when the first answer was sent back.
	Attempts int
	// Raw is the answer the pattern was read from.
	Raw string
}

const maxPatternTokens = 300

// patternSchema is the JSON Schema of an answer: the same for a model
// that is held to a schema loosely and for a service that is held strictly.
var patternSchema = func() []byte {
	out, err := json.Marshal(object{
		{"type", "object"},
		{"properties", object{{"pattern", object{{"type", "string"}}}, {"explanation", object{{"type", "string"}}}}},
		{"required", []any{"pattern", "explanation"}},
		{"additionalProperties", false},
	})
	if err != nil {
		panic(err)
	}
	return out
}()

// patternInstructions is what a request for a pattern starts with. It is
// the same for every request, so a service that keeps the start of a
// prompt it has seen makes use of it.
var patternInstructions = `You write one regular expression for a program that renames files. The user says in plain words what the pattern should find, and shows a sample of the names of their files. You answer with JSON: {"pattern":"...","explanation":"..."}.

THE REQUEST
- "Find" is what the pattern should match, in the user's words.
- "Tried on" is the text that the pattern meets for each file: the name without its extension, the whole name with its extension, or the extension alone. ^ and $ are the start and the end of that text.
- "Used to" is what the program does with the pattern. To replace or delete what matches, or to edit only what matches, the pattern must match all of each part that is meant and nothing more. To pick the files a rule is for, it only has to tell those files from the others. To cut the name into parts, it must match the separator between the parts and nothing more.
- The sample is ` + strconv.Itoa(MaxNames) + ` names at most out of what may be thousands: the pattern must suit names like these, not only these. Answer every request with your best reading of it: a question back cannot be shown.

THE PATTERN
- It is written as in .NET: . \d \w \s \b [a-z] [^_] * + ? {2,4} *? +? ^ $ (group) (?<name>group) a|b (?=ahead) (?<=behind) \1.
- Write it bare: no slashes around it and no flags after it. (?i) at its start makes it ignore the case of letters.
- A character that means something in a pattern needs a backslash to stand for itself: \. \( \[ \+ \$. JSON doubles every backslash: "\\d+".
- .* takes as much as it can and .*? as little as it can.
- Where what matches is replaced, put round brackets around each part the user may want to keep or to move: a replacement names them $1, $2.

THE EXPLANATION
One or two short sentences that say what the pattern finds, in plain words, for someone who does not read patterns. Write it in the language of the request.

COMMON PATTERNS
What requests often ask for, and the pattern that finds it:
` + listed(recipes) + `In the whole name, extension included:
` + listed(picks)

// How a request says what the pattern is tried on, and what it is used to do.
var (
	triedOn = map[core.Target]string{
		core.TargetName:      `the name without its extension ("photo" of "photo.jpg")`,
		core.TargetFull:      `the whole name with its extension ("photo.jpg")`,
		core.TargetExtension: `the extension alone ("jpg" of "photo.jpg")`,
	}
	usedTo = map[PatternUse]string{
		UseReplace: "replace or delete what matches",
		UseOnlyIf:  "pick the files a rule is for: those whose name matches",
		UseWithin:  "edit only what matches, and leave the rest as it is",
		UseSplit:   "cut the name into parts where it matches",
	}
)

// patternShot is a worked example of a request for a pattern.
type patternShot struct {
	req     PatternRequest
	pattern string
	says    string
}

// patternShots are the examples every request carries. Each pattern is
// one the engine reads, and finds something in each of its names (pattern_test.go).
var patternShots = []patternShot{
	{PatternRequest{Text: "the number at the end", Names: []string{"scan_0042.png", "fax_17.png"}},
		`\d+$`, "The digits a name ends with."},
	{PatternRequest{Text: "whatever is in round brackets, and the space in front of it", Names: []string{"report (draft).txt", "photo (1).png"}},
		`\s*\(.*?\)`, "Round brackets and what is in them, with the spaces right before."},
	{PatternRequest{Text: "the artist and the title, which have a dash between them, so that I can swap them", Names: []string{"Queen - Live.mp3", "Blur - Song 2.mp3"}},
		`^(.+) - (.+)$`, `The whole name, as what stands before " - " ($1) and what stands after it ($2).`},
	{PatternRequest{Text: "only the photos", Names: []string{"beach.JPG", "notes.txt", "map.png"}, Use: UseOnlyIf, Target: core.TargetFull},
		`(?i)\.(jpe?g|png|gif|heic)$`, "Names that end in .jpg, .jpeg, .png, .gif or .heic, in capitals or not."},
	{PatternRequest{Text: "the season and episode code", Names: []string{"Pilot S01E02.mkv", "The Trip s02e10.mkv"}, Use: UseWithin},
		`(?i)S\d+E\d+`, "A code such as S01E02: an S, digits, an E and digits, in capitals or not."},
}

// asked writes a request for a pattern as a model reads it.
func (req PatternRequest) asked() string {
	target, use := req.Target, req.Use
	if triedOn[target] == "" {
		target = core.TargetName
	}
	if usedTo[use] == "" {
		use = UseReplace
	}
	var b strings.Builder
	b.WriteString("Find: " + req.Text + "\nTried on: " + triedOn[target] + "\nUsed to: " + usedTo[use])
	if len(req.Names) > 0 {
		b.WriteString("\nExample file names:")
		for _, name := range req.Names {
			b.WriteString("\n- " + name)
		}
	}
	return b.String()
}

func patternAnswer(pattern, says string) string {
	out, _ := json.Marshal(object{{"pattern", pattern}, {"explanation", says}})
	return string(out)
}

// askPattern is the prompt for a pattern: the instructions, the worked
// examples as earlier turns, and the request with its sample names.
func askPattern(req PatternRequest) Prompt {
	if utf8.RuneCountInString(req.Text) > maxRequest {
		req.Text = string([]rune(req.Text)[:maxRequest])
	}
	req.Names = Sample(req.Names)
	turns := []Message{{"system", patternInstructions}}
	for _, s := range patternShots {
		turns = append(turns, Message{"user", s.req.asked()}, Message{"assistant", patternAnswer(s.pattern, s.says)})
	}
	turns = append(turns, Message{"user", req.asked()})
	return Prompt{Messages: turns, Schema: patternSchema, Strict: patternSchema, Name: "pattern", MaxTokens: maxPatternTokens}
}

// WritePattern asks a model for the pattern that finds what the request says.
func WritePattern(ctx context.Context, p Provider, req PatternRequest) (*WrittenPattern, error) {
	req.Text = strings.TrimSpace(req.Text)
	if req.Text == "" {
		return nil, errors.New("Say first what the pattern should find.")
	}
	prompt := askPattern(req)
	names := Sample(req.Names)
	var refused *Refused
	var first *WrittenPattern // a pattern the engine reads that went back all the same
	for attempt := 1; attempt <= attempts; attempt++ {
		raw, err := p.Complete(ctx, prompt)
		if err != nil {
			if first != nil && ctx.Err() == nil {
				return first, nil // asking again failed: the first answer still stands
			}
			return nil, err
		}
		got, problems := readPattern(raw)
		if len(problems) > 0 {
			if first != nil {
				return first, nil
			}
			refused = &Refused{Problems: problems, Raw: raw}
			prompt.Messages = append(prompt.Messages, Message{"assistant", answerOf(raw)}, Message{"user", sentBack(problems)})
			continue
		}
		got.Attempts = attempt
		got.Found, got.Tried = finds(got.Pattern, names, req.Target)
		switch {
		case first != nil && got.Found == 0:
			return first, nil // the second answer finds no more than the first
		case got.Found > 0 || got.Tried == 0 || attempt == attempts:
			return got, nil
		}
		first = got
		first.Attempts = attempts
		prompt.Messages = append(prompt.Messages, Message{"assistant", answerOf(raw)},
			Message{"user", `That pattern was tried on the example names: it matches in none of them. Mind what the pattern is tried on, and that each character of the names stands for itself. Answer again with corrected JSON. If the request does ask for a pattern that finds nothing in these names, give the same answer again.`})
	}
	return nil, refused
}

// slashed is a pattern written as in JavaScript, /…/flags: a model does
// so now and then, whatever it is told.
var slashed = regexp.MustCompile(`^/(.+)/([a-z]*)$`)

// readPattern turns a model's answer into a pattern, and reports what is
// wrong with it in the engine's words.
func readPattern(raw string) (*WrittenPattern, []core.Problem) {
	text, ok := jsonIn(raw)
	if !ok {
		return nil, []core.Problem{wrong("ai.no_json", "", "The answer is not JSON")}
	}
	var answer struct {
		Pattern     string `json:"pattern"`
		Explanation string `json:"explanation"`
	}
	if err := json.Unmarshal([]byte(text), &answer); err != nil {
		return nil, []core.Problem{wrong("ai.no_pattern", "", `The answer is not {"pattern":"...","explanation":"..."}`)}
	}
	pattern := answer.Pattern
	if parts := slashed.FindStringSubmatch(pattern); parts != nil {
		if _, problem := core.ReadPattern(parts[1], false); problem == nil {
			pattern = parts[1]
			if strings.Contains(parts[2], "i") && !strings.HasPrefix(pattern, "(?i)") {
				pattern = "(?i)" + pattern
			}
		}
	}
	if pattern == "" {
		return nil, []core.Problem{wrong("ai.no_pattern", "/pattern", "The answer has no pattern")}
	}
	if strings.ContainsAny(pattern, "\r\n") {
		return nil, []core.Problem{wrong("ai.pattern.lines", "/pattern", "The pattern must be on one line")}
	}
	if _, problem := core.ReadPattern(pattern, false); problem != nil {
		problem.Path = "/pattern"
		return nil, []core.Problem{*problem}
	}
	return &WrittenPattern{Pattern: pattern, Says: strings.TrimSpace(answer.Explanation), Raw: raw}, nil
}

// finds counts the names a pattern finds something in, each read as the
// target says: found of tried. A name the pattern fails on is not counted.
func finds(pattern string, names []string, target core.Target) (found, tried int) {
	read, problem := core.ReadPattern(pattern, false)
	if problem != nil {
		return 0, 0
	}
	for _, name := range names {
		_, part, _ := core.PartOf(name, false, target)
		tried++
		if ok, err := read.Matches(part); err == nil && ok {
			found++
		}
	}
	return found, tried
}

// Usage is about how many tokens one request to a service takes. A
// service charges by them. The numbers are estimates: each service counts
// in its own way.
type Usage struct {
	// BuiltIn is what the app sends with every request: its instructions,
	// its worked examples and the shape of the answer.
	BuiltIn int `json:"built_in"`
	// Request is what a request of usual length adds: its words and the
	// sample names.
	Request int `json:"request"`
	// Answer is an answer of usual length. A model that reasons before it
	// answers is charged for that as well.
	Answer int `json:"answer"`
}

// tokensIn estimates the tokens of a text: four characters to a token, the
// usual measure for English prose.
func tokensIn(text string) int { return (utf8.RuneCountInString(text) + 3) / 4 }

// tokensOf estimates the tokens of the shape of an answer: a schema is
// brackets and quotes, which take more tokens than words do.
func tokensOf(schema []byte) int { return (len(schema) + 2) / 3 }

// usual is a request of usual length, for the estimates: a sentence, and
// MaxNames names as long as names tend to be.
var usual = func() Request {
	req := Request{Text: "Remove the date from the start and put a counter of three digits at the end"}
	for i := 0; i < MaxNames; i++ {
		req.Names = append(req.Names, "2024-03-"+strconv.Itoa(10+i)+" Holiday photo "+strconv.Itoa(i+1)+".jpg")
	}
	return req
}()

// usualAnswer is an answer of usual length: three actions, as a service
// that is held to the strict schema writes them, every attribute given.
const usualAnswer = `{"actions":[{"type":"regex","pattern":"^\\d{4}-\\d{2}-\\d{2}\\s*","with":"","ignore_case":null,"occurrence":null,"target":null,"only_if":null,"within":null},` +
	`{"type":"clean","collapse_spaces":true,"separators_to_spaces":null,"remove_bracketed":null,"trim":true,"split_camel_case":null,"duplicate_words":null,"target":null,"only_if":null,"within":null},` +
	`{"type":"numbering","start":null,"width":3,"at":"end","separator":"_","step":null,"target":null,"only_if":null,"within":null}]}`

// usageOf measures a prompt: all of it but its last turn is built in.
func usageOf(prompt Prompt, answer string) Usage {
	var out Usage
	last := len(prompt.Messages) - 1
	for i, turn := range prompt.Messages {
		if i == last {
			out.Request = tokensIn(turn.Content)
		} else {
			out.BuiltIn += tokensIn(turn.Content)
		}
	}
	out.BuiltIn += tokensOf(prompt.Strict)
	out.Answer = tokensIn(answer)
	return out
}

// RulesUsage estimates what one request for rules takes of a provider:
// the full prompt for a model that gets it, the short one for the others.
func RulesUsage(p Provider) Usage {
	prompt := ask(usual)
	if p.Info().Full {
		prompt = askFull(usual)
	}
	return usageOf(prompt, usualAnswer)
}

// PatternUsage estimates what one request for a pattern takes.
func PatternUsage() Usage {
	return usageOf(askPattern(PatternRequest{Text: "the date at the start of the name, with the space after it", Names: usual.Names}),
		patternAnswer(`^\d{4}-\d{2}-\d{2}\s*`, "A date written as 2024-03-15 at the start of the name, and the spaces after it."))
}
