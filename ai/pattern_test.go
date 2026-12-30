package ai

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"brr/core"
)

// The worked examples of a request for a pattern are patterns the engine
// reads, and each finds something in every name of its example.
func TestThePatternExamplesWork(t *testing.T) {
	if len(patternShots) < 4 {
		t.Fatalf("%d examples", len(patternShots))
	}
	uses := map[PatternUse]bool{}
	for _, s := range patternShots {
		uses[s.req.Use] = true
		found, tried := finds(s.pattern, s.req.Names, s.req.Target)
		wanted := tried
		if s.req.Use == UseOnlyIf {
			wanted = tried - 1 // one name of the example is not picked
		}
		if tried == 0 || found != wanted {
			t.Errorf("%q finds something in %d of %d names of %v, want %d", s.pattern, found, tried, s.req.Names, wanted)
		}
		if s.says == "" || !strings.HasSuffix(s.says, ".") {
			t.Errorf("%q is explained as %q", s.pattern, s.says)
		}
		// An example is an answer as a model is to write one.
		got, problems := readPattern(patternAnswer(s.pattern, s.says))
		if len(problems) > 0 || got.Pattern != s.pattern || got.Says != s.says {
			t.Errorf("the example %q reads as %+v, %v", s.pattern, got, problems)
		}
	}
	if !uses[UseOnlyIf] || !uses[UseWithin] || !uses[""] {
		t.Errorf("the examples show the uses %v only", uses)
	}
}

func TestARequestForAPattern(t *testing.T) {
	model := &Scripted{Answers: []string{`{"pattern":"^\\d+","explanation":"The digits at the start."}`}}
	names := make([]string, 30)
	for i := range names {
		names[i] = strings.Repeat("1", i+1) + " song.mp3"
	}
	got, err := WritePattern(context.Background(), model, PatternRequest{Text: "  the track number ", Names: names})
	if err != nil {
		t.Fatal(err)
	}
	if got.Pattern != `^\d+` || got.Says != "The digits at the start." || got.Attempts != 1 || got.Found != MaxNames || got.Tried != MaxNames {
		t.Errorf("got %+v", got)
	}
	asked := model.Asked()
	if len(asked) != 1 {
		t.Fatalf("the model was asked %d times", len(asked))
	}
	prompt := asked[0]
	turns := prompt.Messages
	if turns[0].Role != "system" || len(turns) != 2+2*len(patternShots) {
		t.Fatalf("%d turns, the first one %s's", len(turns), turns[0].Role)
	}
	// The instructions say how a pattern is written, and list the common ones of the full prompt.
	for _, part := range []string{`{"pattern":"...","explanation":"..."}`, "as in .NET", "no slashes around it", `JSON doubles every backslash`, "20 names at most", `- a year: (19|20)\d{2}`, `(?i)\.(jpg|png)$`} {
		if !strings.Contains(turns[0].Content, part) {
			t.Errorf("the instructions lack %q", part)
		}
	}
	last := turns[len(turns)-1]
	want := "Find: the track number\nTried on: the name without its extension (\"photo\" of \"photo.jpg\")\nUsed to: replace or delete what matches\nExample file names:\n- 1 song.mp3\n"
	if last.Role != "user" || !strings.HasPrefix(last.Content, want) || strings.Count(last.Content, "\n- ") != MaxNames {
		t.Errorf("the request reads %q", last.Content)
	}
	// The answer is held to its shape, the same for a service; nothing of the request is in what comes before it.
	var schema struct {
		Required []string `json:"required"`
	}
	if json.Unmarshal(prompt.Schema, &schema) != nil || strings.Join(schema.Required, ",") != "pattern,explanation" || string(prompt.Strict) != string(prompt.Schema) || prompt.Name != "pattern" {
		t.Errorf("the schema: %s, called %q", prompt.Schema, prompt.Name)
	}
	for _, turn := range turns[:len(turns)-1] {
		if strings.Contains(turn.Content, "track number") || strings.Contains(turn.Content, "song.mp3") {
			t.Errorf("an earlier turn holds the request: %q", turn.Content)
		}
	}

	// What the pattern is tried on and what it is used to do are said as the request has them.
	model = &Scripted{Answers: []string{`{"pattern":"\\.mp3$","explanation":"Names that end in .mp3."}`}}
	got, err = WritePattern(context.Background(), model, PatternRequest{Text: "the songs", Names: []string{"a.mp3", "b.txt"}, Use: UseOnlyIf, Target: core.TargetFull})
	if err != nil || got.Found != 1 || got.Tried != 2 {
		t.Fatalf("for only_if: %+v, %v", got, err)
	}
	turns = model.Asked()[0].Messages
	if said := turns[len(turns)-1].Content; !strings.Contains(said, "Tried on: the whole name with its extension") || !strings.Contains(said, "Used to: pick the files a rule is for") {
		t.Errorf("the request reads %q", said)
	}
}

// A pattern the engine cannot read goes back to the model once, with the
// engine's words; so does one that finds nothing in the names.
func TestAPatternGoesBackOnce(t *testing.T) {
	const bad, good = `{"pattern":"(\\d+","explanation":"Digits."}`, `{"pattern":"(\\d+)","explanation":"Digits."}`
	model := &Scripted{Answers: []string{bad, good}}
	got, err := WritePattern(context.Background(), model, PatternRequest{Text: "the digits", Names: []string{"a1.txt"}})
	if err != nil || got.Pattern != `(\d+)` || got.Attempts != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	turns := model.Asked()[1].Messages
	if back := turns[len(turns)-1]; turns[len(turns)-2] != (Message{"assistant", bad}) || !strings.HasPrefix(back.Content, "That answer cannot be used:\n- /pattern: Invalid pattern: ") {
		t.Errorf("sent back: %+v", turns[len(turns)-2:])
	}

	// Twice unreadable is the end of it.
	model = &Scripted{Answers: []string{bad}}
	_, err = WritePattern(context.Background(), model, PatternRequest{Text: "the digits"})
	var refused *Refused
	if !errors.As(err, &refused) || len(model.Asked()) != 2 || refused.Problems[0].Path != "/pattern" {
		t.Errorf("after two unreadable patterns: %v, asked %d times", err, len(model.Asked()))
	}

	// A pattern that finds nothing in the names goes back; a better one is the result.
	const none, some = `{"pattern":"\\d+\\.txt$","explanation":"Digits before .txt."}`, `{"pattern":"\\d+$","explanation":"Digits at the end."}`
	model = &Scripted{Answers: []string{none, some}}
	got, err = WritePattern(context.Background(), model, PatternRequest{Text: "the digits at the end", Names: []string{"a1.txt", "b22.txt"}})
	if err != nil || got.Pattern != `\d+$` || got.Attempts != 2 || got.Found != 2 {
		t.Fatalf("got %+v, %v", got, err)
	}
	turns = model.Asked()[1].Messages
	if back := turns[len(turns)-1].Content; !strings.Contains(back, "it matches in none of them") {
		t.Errorf("sent back: %q", back)
	}
	// The same answer again stays: the request may ask for it. So does the first one where the second is worse.
	for _, second := range []string{none, bad} {
		model = &Scripted{Answers: []string{none, second}}
		got, err = WritePattern(context.Background(), model, PatternRequest{Text: "the digits at the end", Names: []string{"a1.txt"}})
		if err != nil || got.Pattern != `\d+\.txt$` || got.Attempts != 2 || got.Found != 0 || len(model.Asked()) != 2 {
			t.Errorf("after %s: %+v, %v", second, got, err)
		}
	}
	// And where asking again fails.
	failing := secondFails{&Scripted{Answers: []string{none}}}
	got, err = WritePattern(context.Background(), failing, PatternRequest{Text: "the digits at the end", Names: []string{"a1.txt"}})
	if err != nil || got.Pattern != `\d+\.txt$` {
		t.Errorf("when the second request fails: %+v, %v", got, err)
	}
	// Without names there is nothing to try it on: once is enough.
	model = &Scripted{Answers: []string{none}}
	if got, err = WritePattern(context.Background(), model, PatternRequest{Text: "the digits at the end"}); err != nil || got.Attempts != 1 || len(model.Asked()) != 1 {
		t.Errorf("without names: %+v, %v", got, err)
	}
}

func TestAnswersThatAreNoPattern(t *testing.T) {
	for raw, code := range map[string]string{
		"I cannot help with that.":                  "ai.no_json",
		`{"pattern":"","explanation":"Nothing."}`:   "ai.no_pattern",
		`{"regex":"\\d+"}`:                          "ai.no_pattern",
		`{"pattern":["\\d+"]}`:                      "ai.no_pattern",
		`{"pattern":"a\nb","explanation":"Lines."}`: "ai.pattern.lines",
		`{"pattern":"[a-","explanation":"Broken."}`: "regex.invalid",
	} {
		got, problems := readPattern(raw)
		if got != nil || len(problems) != 1 || problems[0].Code != code {
			t.Errorf("%s: %+v, %+v; want %s", raw, got, problems, code)
		}
	}
	// A pattern written between slashes, as some models do, is the pattern inside; its i is (?i).
	for raw, want := range map[string]string{
		`{"pattern":"/\\d+/g","explanation":""}`:                     `\d+`,
		`{"pattern":"/img_/i","explanation":""}`:                     `(?i)img_`,
		`<think>hm</think> {"pattern":"a/b","explanation":"x"} done`: `a/b`,
	} {
		got, problems := readPattern(raw)
		if len(problems) > 0 || got.Pattern != want {
			t.Errorf("%s: %+v, %v; want %q", raw, got, problems, want)
		}
	}
	if _, err := WritePattern(context.Background(), &Scripted{}, PatternRequest{Text: "  "}); err == nil {
		t.Error("an empty request was asked")
	}
}

// What a request takes is measured on the prompts themselves: the full
// prompt of a service's large model is the longest, a pattern's the shortest.
func TestUsageIsMeasuredOnThePrompts(t *testing.T) {
	short, full, pattern := RulesUsage(&Scripted{}), RulesUsage(large{&Scripted{}}), PatternUsage()
	t.Logf("rules, short prompt: %+v; full prompt: %+v; a pattern: %+v", short, full, pattern)
	for name, u := range map[string]Usage{"short": short, "full": full, "pattern": pattern} {
		if u.BuiltIn < 300 || u.Request < 100 || u.Request > 600 || u.Answer < 10 || u.Answer > 400 {
			t.Errorf("%s: %+v", name, u)
		}
	}
	if !(pattern.BuiltIn < short.BuiltIn && short.BuiltIn < full.BuiltIn) {
		t.Errorf("built in: a pattern %d, the short prompt %d, the full one %d", pattern.BuiltIn, short.BuiltIn, full.BuiltIn)
	}
	// The usual answer is one the engine takes, off the full menu.
	if _, problems := read(WithoutNulls(usualAnswer)); core.HasErrors(problems) {
		t.Errorf("the usual answer: %v", problems)
	}
	// The built-in part is what the prompt holds before the request: its turns and its schema.
	prompt := askFull(usual)
	sum := tokensOf(prompt.Strict)
	for _, turn := range prompt.Messages[:len(prompt.Messages)-1] {
		sum += tokensIn(turn.Content)
	}
	if full.BuiltIn != sum || full.Request != tokensIn(prompt.Messages[len(prompt.Messages)-1].Content) {
		t.Errorf("the full prompt: %+v, measured %d", full, sum)
	}
}
