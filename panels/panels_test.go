package panels

import (
	"reflect"
	"strings"
	"testing"

	"brr/core"
)

// chainOf writes the chain of a state as a command, the shortest notation.
func chainOf(t *testing.T, s State) string {
	t.Helper()
	p, _, invalid := ToChain(s)
	if len(invalid) > 0 {
		t.Fatalf("invalid: %+v", invalid)
	}
	if _, ps := core.Compile(p); core.HasErrors(ps) {
		t.Fatalf("the panels wrote a chain that does not run: %v", ps)
	}
	return strings.TrimPrefix(core.ToCommandLine(p, core.Sh), "brr")
}

// Every panel, one setting at a time: the chain it writes, and that the
// chain reads back into exactly the same panels.
func TestEveryPanel(t *testing.T) {
	cases := []struct {
		name string
		set  func(s *State)
		want string
	}{
		{"nothing set", func(s *State) {}, ""},
		{"regex", func(s *State) { s.Regex.Match, s.Regex.Replace = `(\d+)`, "n$1" }, ` --regex '(\d+)' --with 'n$1'`},
		{"regex with the extension", func(s *State) { s.Regex.Match, s.Regex.IncludeExt = "x", true }, ` --regex x --target full`},
		{"simple regex", func(s *State) { s.Regex.Match, s.Regex.Replace, s.Regex.Simple = "IMG_*", "$1", true }, ` --replace 'IMG_*' --with '$1' --wildcards`},
		{"name removed", func(s *State) { s.Name.Mode = "remove" }, ` --template ''`},
		{"name fixed", func(s *State) { s.Name.Mode, s.Name.Text = "fixed", "{date}_{counter:3}" }, ` --template '{date}_{counter:3}'`},
		{"replace", func(s *State) { s.Replace.Find, s.Replace.With = "a", "b" }, ` --replace a --with b --ignore-case`},
		{"replace first, matching case", func(s *State) { s.Replace.Find, s.Replace.MatchCase, s.Replace.First = "a", true, true }, ` --replace a --occurrence first`},
		{"case", func(s *State) { s.Case.Mode, s.Case.Except = "title", "CD, iPad" }, ` --case title --exceptions 'CD, iPad'`},
		{"remove first and last", func(s *State) { s.Remove.First, s.Remove.Last = 2, 3 }, ` --remove-chars 2 --remove-chars 3 --from end`},
		{"remove a range", func(s *State) { s.Remove.From, s.Remove.To = 3, 5 }, ` --remove-chars 3 --at 2`},
		{"remove first and a range from 1", func(s *State) { s.Remove.First, s.Remove.From, s.Remove.To = 1, 1, 2 }, ` --remove-chars 1 --remove-chars 2`},
		{"remove kinds of characters", func(s *State) { s.Remove.Digits, s.Remove.Symbols, s.Remove.Chars = true, true, "xy" }, ` --strip digits,symbols,custom --chars xy`},
		{"remove words", func(s *State) { s.Remove.Words = "copy  final" }, ` --remove copy --remove final`},
		{"crop", func(s *State) { s.Remove.Crop, s.Remove.CropMode = " - ", "after" }, ` --crop --after ' - ' --keep-marker`},
		{"accents, trim, double spaces", func(s *State) { s.Remove.Accents, s.Remove.Trim, s.Remove.DoubleSpaces = true, true, true }, ` --transliterate diacritics --clean`},
		{"trim only", func(s *State) { s.Remove.Trim = true }, ` --clean --trim`},
		{"leading dots", func(s *State) { s.Remove.LeadDots = ".." }, ` --remove-prefix ..`},
		{"move the first characters to the end", func(s *State) { s.Move.Mode, s.Move.Count = "first", 4 }, ` --move-part --count 4 --to end`},
		{"move the last characters to a position", func(s *State) { s.Move.Mode, s.Move.Count, s.Move.To, s.Move.Position = "last", 2, "position", 3 }, ` --move-part --count 2 --at -2 --to 3`},
		{"add", func(s *State) {
			s.Add.Prefix, s.Add.Insert, s.Add.At, s.Add.Suffix, s.Add.WordSpace = "p_", "-", -2, "_s", true
		},
			` --add-prefix p_ --insert - --at -2 --add-suffix _s --clean --split-camel-case`},
		{"date", func(s *State) { s.Date.Mode, s.Date.Type, s.Date.Offset = "suffix", "created", "+1h" }, ` --add-date YYYY-MM-DD --source created --at end --offset +1h`},
		{"date with its own format", func(s *State) { s.Date.Mode, s.Date.Format, s.Date.Separator = "prefix", "YYYYMMDD", " " }, ` --add-date YYYYMMDD --separator ' '`},
		{"folder name", func(s *State) { s.Folder.Mode, s.Folder.Levels, s.Folder.Separator = "prefix", 2, "-" }, ` --add-folder-name --levels 2 --separator -`},
		{"numbering", func(s *State) { s.Numbering.Mode = "suffix" }, ` --numbering`},
		{"numbering with everything", func(s *State) {
			s.Numbering = Numbering{On: true, Mode: "insert", At: 3, Start: 10, Step: 5, Pad: "4", Separator: "", PerFolder: true, Type: "hex", Upper: true}
		}, ` --numbering --start 10 --step 5 --width 4 --format hex --uppercase --reset-per folder --at 3 --separator ''`},
		{"extension", func(s *State) { s.Extension.Mode = "lower" }, ` --extension lower`},
		{"extension fixed", func(s *State) { s.Extension.Mode, s.Extension.Text = "fixed", "jpg" }, ` --extension set --text jpg`},
		{"filters and order", func(s *State) {
			s.Filters.Mask, s.Filters.Kind, s.Filters.Hidden, s.Filters.Subfolders, s.Filters.Group, s.Sort = "*.jpg;*.png", "files", true, true, true, "-modified"
		}, ` --include '*.jpg;*.png' --kind files --hidden --recursive --order-by -modified --group-by-stem`},
		{"a panel switched off keeps its rule", func(s *State) { s.Replace.Find, s.Replace.On = "a", false }, ` --replace a --ignore-case --enabled=false`},
		{"panels run in their own order", func(s *State) {
			s.Extension.Mode, s.Numbering.Mode, s.Add.Suffix, s.Case.Mode, s.Regex.Match = "upper", "prefix", "_x", "lower", "a"
		}, ` --regex a --case lower --add-suffix _x --numbering --at start --extension upper`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			state := Default()
			c.set(&state)
			if got := chainOf(t, state); got != c.want {
				t.Errorf("\n got:  %s\n want: %s", got, c.want)
			}
			p, _, _ := ToChain(state)
			back, ok := FromChain(p)
			if !ok {
				t.Fatalf("the panels cannot read their own chain")
			}
			if again, _, _ := ToChain(back); canonical(again) != canonical(p) {
				t.Errorf("read back as another chain:\n%s", canonical(again))
			}
		})
	}
}

// What the panels read back is what was set, not merely an equal chain.
func TestStateSurvivesTheChain(t *testing.T) {
	state := Default()
	state.Regex = Regex{On: true, Match: "a+", Replace: "b", IncludeExt: true}
	state.Name = Name{On: true, Mode: "fixed", Text: "x"}
	state.Replace = Replace{On: false, Find: "c", With: "d", MatchCase: true, First: true}
	state.Case = Case{On: true, Mode: "upper", Except: "Mr"}
	state.Remove = Remove{On: true, First: 1, Last: 2, From: 3, To: 4, Chars: "!", Words: "the of", CropMode: "after", Crop: "#",
		Digits: true, Letters: true, Symbols: true, Accents: true, Trim: true, DoubleSpaces: true, LeadDots: "."}
	state.Move = Move{On: true, Mode: "last", Count: 3, To: "position", Position: 2}
	state.Add = Add{On: true, Prefix: "p", Insert: "i", At: 5, Suffix: "s", WordSpace: true}
	state.Date = Date{On: true, Mode: "suffix", Type: "now", Format: "DD-MM-YYYY", Separator: " ", Offset: "-1d"}
	state.Folder = Folder{On: false, Mode: "suffix", Separator: ".", Levels: 3}
	state.Numbering = Numbering{On: true, Mode: "prefix", At: 0, Start: 7, Step: -1, Pad: "3", Separator: "-", PerFolder: true, Type: "roman", Upper: true}
	state.Extension = Extension{On: true, Mode: "extra", Text: "bak"}
	state.Filters = Filters{On: true, Mask: "*.txt", Exclude: "~*", Kind: "files", Hidden: true, Subfolders: true, Group: true}
	state.Sort = "name"

	p, fields, invalid := ToChain(state)
	if len(invalid) > 0 {
		t.Fatalf("invalid: %+v", invalid)
	}
	if _, ps := core.Compile(p); core.HasErrors(ps) {
		t.Fatalf("does not run: %v", ps)
	}
	back, ok := FromChain(p)
	if !ok || back != state {
		t.Errorf("ok=%v\n got:  %+v\n want: %+v", ok, back, state)
	}

	// Every step and attribute leads back to a control.
	for path, want := range map[string]string{
		"/actions/0":         "regex",
		"/actions/0/pattern": "regex.match",
		"/actions/2/find":    "replace.find",
		"/actions/2/nothing": "replace",
		"/select/include":    "filters.mask",
		"/order_by":          "sort",
	} {
		if got := fields.Find(path); got != want {
			t.Errorf("%s leads to %q, want %q", path, got, want)
		}
	}
}

// A chain the panels cannot show exactly is refused, never half shown.
func TestChainsThePanelsCannotShow(t *testing.T) {
	for name, command := range map[string]string{
		"two of a kind":             `--add-prefix a --add-prefix b`,
		"another order":             `--add-suffix a --replace b --ignore-case`,
		"an option without a panel": `--replace a --ignore-case --whole-words`,
		"only_if":                   `--add-prefix a --only-if x`,
		"within":                    `--case upper --within x`,
		"an action without a panel": `--swap -`,
		"a target the panel lacks":  `--add-prefix a --target extension`,
		"half a panel switched off": `--add-prefix a --add-suffix b --enabled=false`,
		"numbering per extension":   `--numbering --reset-per extension`,
		"a case with small words":   `--case title --small-words of`,
	} {
		p, _, ps := core.FromCommandLine("brr "+command, core.Sh)
		if core.HasErrors(ps) {
			t.Fatalf("%s: %v", name, ps)
		}
		if state, ok := FromChain(p); ok {
			t.Errorf("%s: read as %+v", name, state)
		}
	}
}

// A chain typed by hand that happens to fit comes into the panels.
func TestHandWrittenChains(t *testing.T) {
	p, _, ps := core.FromCommandLine(`brr --replace " " --with _ --case lower --numbering --at start --width 3 --kind files`, core.Sh)
	if core.HasErrors(ps) {
		t.Fatal(ps)
	}
	state, ok := FromChain(p)
	if !ok {
		t.Fatal("not read")
	}
	if state.Replace.Find != " " || !state.Replace.MatchCase || state.Case.Mode != "lower" || state.Numbering.Mode != "prefix" || state.Numbering.Pad != "3" || state.Filters.Kind != "files" {
		t.Errorf("read as %+v", state)
	}

	// A value the engine has no text for is reported on its control.
	bad := Default()
	bad.Numbering.Mode, bad.Numbering.Pad = "suffix", "lots"
	if _, _, invalid := ToChain(bad); len(invalid) != 1 || invalid[0].Control != "numbering.pad" {
		t.Errorf("invalid: %+v", invalid)
	}
}

// The controls a page completes {tokens} in are the ones the engine reads
// tokens from: no more, no fewer.
func TestTokenControls(t *testing.T) {
	want := map[string]string{
		"regex.match": "regex.simple", "regex.replace": "", "name.text": "", "replace.find": "", "replace.with": "",
		"remove.words": "", "remove.crop": "", "add.prefix": "", "add.insert": "", "add.suffix": "",
		"date.separator": "", "folder.separator": "", "numbering.separator": "", "extension.text": "",
	}
	got := TokenControls()
	for control, when := range want {
		if has, ok := got[control]; !ok || has != when {
			t.Errorf("%s: got %q (listed: %v), want %q", control, has, ok, when)
		}
	}
	for control := range got {
		if _, ok := want[control]; !ok {
			t.Errorf("%s is listed, and should not be", control)
		}
	}

	// A text the probe leaves empty writes no step, and would never be
	// listed: a new control must be filled in there too.
	state := reflect.ValueOf(probe(false))
	for i := 0; i < state.NumField(); i++ {
		panel := state.Field(i)
		if panel.Kind() != reflect.Struct || state.Type().Field(i).Name == "Filters" {
			continue
		}
		for j := 0; j < panel.NumField(); j++ {
			if f := panel.Field(j); f.Kind() == reflect.String && f.String() == "" {
				t.Errorf("the probe leaves %s.%s empty", state.Type().Field(i).Name, panel.Type().Field(j).Name)
			}
		}
	}

	// What is listed does read tokens: a token in the control runs.
	for control := range got {
		s := probe(control == "regex.match")
		panel, name, _ := strings.Cut(control, ".")
		field := reflect.ValueOf(&s).Elem().FieldByNameFunc(func(n string) bool { return strings.EqualFold(n, panel) }).
			FieldByNameFunc(func(n string) bool { return strings.EqualFold(n, strings.ReplaceAll(name, "_", "")) })
		if !field.IsValid() {
			t.Errorf("%s is not a control of the panels", control)
			continue
		}
		field.SetString("{name}")
		p, _, invalid := ToChain(s)
		if _, ps := core.Compile(p); len(invalid) > 0 || core.HasErrors(ps) {
			t.Errorf("{name} in %s does not run: %v %v", control, invalid, ps)
		}
	}
}
