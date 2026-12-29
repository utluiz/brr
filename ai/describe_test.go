package ai

import (
	"strings"
	"testing"

	"brr/core"
)

// said is the sentence of a chain's first step.
func said(t *testing.T, answer string) string {
	t.Helper()
	chain, _, problems := core.Load(strings.NewReader(answer), core.JSON, "")
	if core.HasErrors(problems) || len(chain.Actions) == 0 {
		t.Fatalf("%s: %v", answer, problems)
	}
	return Describe(chain.Actions[0])
}

// The wording of the rules a request most often gets.
func TestRulesInPlainWords(t *testing.T) {
	for answer, want := range map[string]string{
		`{"type":"add_prefix","text":"new_"}`:                                   `Add “new_” at the start.`,
		`{"type":"add_suffix","text":"_{counter:3}"}`:                           `Add “_{counter:3}” at the end. Here {counter:3} is a number that counts up, written with 3 digits.`,
		`{"type":"insert","text":"-","at":4}`:                                   `Add “-” after the first 4 characters.`,
		`{"type":"insert","text":"-","before":"2024"}`:                          `Add “-” before the first “2024”.`,
		`{"type":"replace","find":" ","with":"_"}`:                              `Replace every space with “_”.`,
		`{"type":"replace","find":"a","with":"b","occurrence":"first"}`:         `Replace the first “a” with “b”.`,
		`{"type":"replace","find":"txt","with":"TXT","target":"extension"}`:     `Replace every “txt” with “TXT”. This is done to the extension, not to the name.`,
		`{"type":"remove","text":"copy","ignore_case":true}`:                    `Remove every “copy”. Capital and small letters count as the same.`,
		`{"type":"remove_prefix","text":"IMG-"}`:                                `Remove “IMG-” from the start of the names that begin with it.`,
		`{"type":"remove_chars","count":3,"from":"start"}`:                      `Remove the first 3 characters.`,
		`{"type":"remove_chars","count":1,"from":"end"}`:                        `Remove the last 1 character.`,
		`{"type":"truncate","max":8}`:                                           `Shorten the names that are longer than 8 characters by cutting off the end.`,
		`{"type":"case","to":"upper"}`:                                          `Write the name in capital letters.`,
		`{"type":"strip","class":"digits"}`:                                     `Remove the digits.`,
		`{"type":"strip","class":"digits","keep_only":true}`:                    `Keep only the digits, and remove everything else.`,
		`{"type":"strip","class":"digits","where":"leading"}`:                   `Remove the digits that the name begins with.`,
		`{"type":"clean","trim":true,"remove_bracketed":true}`:                  `Tidy up: remove the spaces at the start and at the end; remove brackets with the text inside them.`,
		`{"type":"crop","before":"@"}`:                                          `Remove everything up to the first “@”, and that “@” too.`,
		`{"type":"crop","after":"_"}`:                                           `Remove the first “_” and everything after it.`,
		`{"type":"crop","after":"_","occurrence":"last","keep_marker":true}`:    `Remove everything after the last “_”.`,
		`{"type":"move_part","find":"FINAL","to":"end"}`:                        `Move “FINAL” to the end.`,
		`{"type":"move_part","count":4,"at":-4}`:                                `Move the last 4 characters to the start.`,
		`{"type":"swap","separator":" - "}`:                                     `Swap what comes before the first “ - ” with what comes after it.`,
		`{"type":"rearrange","split":", ","to":"$2 $1"}`:                        `Cut the name into parts at every “, ” and write “$2 $1” instead, where $1 is the first part, $2 the second and so on.`,
		`{"type":"renumber","width":3}`:                                         `Change the first number in the name: write it with at least 3 digits, with zeros in front.`,
		`{"type":"renumber","add":100,"occurrence":"all"}`:                      `Change every number in the name: add 100 to it.`,
		`{"type":"pad","width":3}`:                                              `Make the names that are shorter than 3 characters that long, by adding “0” at the front.`,
		`{"type":"extension","mode":"set","text":"html"}`:                       `Make the extension “html”.`,
		`{"type":"transliterate"}`:                                              `Take the accents off letters, so that é becomes e.`,
		`{"type":"reformat_date","to":"YYYY-MM-DD"}`:                            `Write the date that is in the name as YYYY-MM-DD.`,
		`{"type":"reformat_date","to":"YYYY-MM-DD","from":"MM-DD-YYYY"}`:        `Write the date that is in the name as YYYY-MM-DD. It is read as MM-DD-YYYY.`,
		`{"type":"numbering","width":2,"at":"start","separator":"-"}`:           `Add a number that counts up (01, 02, 03…) at the start, with “-” after it.`,
		`{"type":"numbering","start":10,"step":10,"separator":" "}`:             `Add a number that counts up (10, 20, 30…) at the end, with a space before it.`,
		`{"type":"add_date","source":"created","at":"end"}`:                     `Add the date the file was made, written as YYYY-MM-DD, at the end, with “_” before it.`,
		`{"type":"add_folder_name"}`:                                            `Add the name of the folder the file is in at the start, with “_” after it.`,
		`{"type":"template","text":"Trip_{counter:3}"}`:                         `Give every file the name “Trip_{counter:3}”. Here {counter:3} is a number that counts up, written with 3 digits.`,
		`{"type":"regex","pattern":"^(\\d+)-","with":"$1_","ignore_case":true}`: `Replace every match of the pattern “^(\d+)-” with “$1_”. Capital and small letters count as the same.`,
	} {
		if got := said(t, `{"actions":[`+answer+`]}`); got != want {
			t.Errorf("%s\n   says %s\n   want %s", answer, got, want)
		}
	}
}

// Every action of the engine has its own sentence: none is named by its
// type, and none shows an attribute's name.
func TestEveryRuleIsSaid(t *testing.T) {
	for _, info := range core.Actions() {
		got := Describe(core.NewStep(info.New()))
		if got == "" || !strings.HasSuffix(got, ".") || strings.Contains(got, "Apply the rule") || strings.Contains(got, "Also set") ||
			strings.Contains(info.Type, "_") && strings.Contains(got, info.Type) {
			t.Errorf("%s says %q", info.Type, got)
		}
	}
	if got := Describe(core.Step{Enabled: true, Action: &core.Unknown{TypeName: "fold"}}); !strings.Contains(got, "fold") {
		t.Errorf("an action of another version says %q", got)
	}
}

// Whatever is set shows: giving any attribute of any action another value
// than its default changes what the rule says. So a proposal cannot do
// something that its sentence leaves out.
func TestNoAttributeGoesUnsaid(t *testing.T) {
	for _, info := range core.Actions() {
		plain := Describe(core.NewStep(info.New()))
		for i := range info.Fields {
			f := &info.Fields[i]
			action := info.New()
			if !other(f, action) {
				continue // it has one value only
			}
			if got := Describe(core.NewStep(action)); got == plain {
				t.Errorf("%s: with %s set to %q it still says %q", info.Type, f.Name, f.Get(action), got)
			}
		}
	}
	// What every step has: the part of the name, and the two patterns.
	step := core.NewStep(&core.Unknown{TypeName: "x"})
	plain := Describe(step)
	for _, change := range []func(*core.Step){
		func(s *core.Step) { s.Target = core.TargetExtension },
		func(s *core.Step) { s.Target = core.TargetFull },
		func(s *core.Step) { s.OnlyIf = "^a" },
		func(s *core.Step) { s.Within = "[0-9]+" },
		func(s *core.Step) { s.Enabled = false },
	} {
		changed := step
		change(&changed)
		if Describe(changed) == plain {
			t.Errorf("%+v says nothing more than %q", changed, plain)
		}
	}
}

// other gives an attribute a value that is not its default, and reports
// whether there is one.
func other(f *core.Field, action core.Action) bool {
	if f.Kind == core.KindPairs {
		f.SetPairs(action, []core.Pair{{From: "a", To: "b"}})
		return true
	}
	values := []string{"true", "3", "last", "end", "x"}
	if len(f.Enum) > 0 {
		values = f.Enum
	}
	for _, value := range values {
		if f.Set(action, value) == nil && !f.IsDefault(action) {
			return true
		}
	}
	return false
}
