package core

import (
	"reflect"
	"strings"
	"testing"
)

func TestFromArgs(t *testing.T) {
	args := []string{"--replace", "IMG_", "--with", "Photo_", "--ignore-case", "--add-prefix", "2026_", "--remove-chars", "3", "--from", "end", "--enabled=false"}
	p, origins, ps := FromArgs(args)
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	want := "version: 1\nactions:\n  - type: replace\n    find: IMG_\n    with: Photo_\n    ignore_case: true\n  - type: add_prefix\n    text: \"2026_\"\n  - type: remove_chars\n    count: 3\n    from: end\n    enabled: false\n"
	if got := save(t, p, YAML); got != want {
		t.Errorf("got:\n%s", got)
	}
	if got := ToArgs(p); !reflect.DeepEqual(got, args) {
		t.Errorf("ToArgs: %q", got)
	}
	for path, arg := range map[string]int{"/actions/0": 1, "/actions/0/find": 1, "/actions/0/with": 3, "/actions/0/ignore_case": 5, "/actions/1/text": 6, "/actions/2/from": 10, "/actions/2/enabled": 12} {
		if o := origins[path]; o.Arg != arg {
			t.Errorf("%s came from argument %d, want %d", path, o.Arg, arg)
		}
	}
}

func TestParseArgsRunOptionsAndPaths(t *testing.T) {
	inv, ps := ParseArgs([]string{"--add-suffix=_x", "a.txt", "--apply", "--in", "photos", "--hidden", "--include", "*.jpg", "--print", "yaml", "--", "--odd name", "b"}, nil)
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	if !reflect.DeepEqual(inv.Paths, []string{"a.txt", "--odd name", "b"}) {
		t.Errorf("paths: %q", inv.Paths)
	}
	if !inv.Run.Apply || inv.Run.Print != "yaml" || !reflect.DeepEqual(inv.Run.In, []string{"photos"}) {
		t.Errorf("run options: %+v", inv.Run)
	}
	if s := inv.Protocol.Select; s == nil || !s.Hidden || s.Include != "*.jpg" {
		t.Errorf("select: %+v", s)
	}
	if len(inv.Protocol.Actions) != 1 {
		t.Errorf("actions: %d", len(inv.Protocol.Actions))
	}
}

func TestParseArgsValuesThatLookLikeFlags(t *testing.T) {
	p, _, ps := FromArgs([]string{"--add-prefix", "--replace", "--insert", "x", "--at", "-2", "--replace", "--with", "--with", "--where"})
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	want := "version: 1\nactions:\n  - type: add_prefix\n    text: --replace\n  - type: insert\n    text: x\n    at: -2\n  - type: replace\n    find: --with\n    with: --where\n"
	if got := save(t, p, YAML); got != want {
		t.Errorf("got:\n%s", got)
	}
}

func TestParseArgsProblems(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
		arg  int // Params["arg"] of the first problem, or 0
	}{
		{"unknown option", []string{"--add-prefix", "x", "--frobnicate"}, "flag.unknown@", 3},
		{"unknown short option", []string{"-x"}, "flag.unknown@", 1},
		{"attribute before any action", []string{"--with", "x"}, "flag.no_action@", 1},
		{"attribute of another action", []string{"--add-prefix", "x", "--with", "y"}, "flag.unknown@", 3},
		{"missing value", []string{"--add-prefix"}, "flag.value_missing@", 1},
		{"missing attribute value", []string{"--replace", "a", "--with"}, "flag.value_missing@", 3},
		{"wrong type", []string{"--remove-chars", "three"}, "field.type@/actions/0/count", 0},
		{"wrong attribute type", []string{"--insert", "x", "--at", "left"}, "field.type@/actions/0/at", 0},
		{"bad boolean", []string{"--replace", "a", "--ignore-case=maybe"}, "flag.value@", 3},
		{"common attribute before any action", []string{"--target", "full"}, "flag.no_action@", 1},
		{"config file where none can be read", []string{"-c", "job.yaml"}, "flag.config@", 1},
		{"every problem is reported", []string{"--nope", "--remove-chars", "x", "--at"}, "flag.unknown@ field.type@/actions/0/count flag.value_missing@", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			_, ps := ParseArgs(c.args, nil)
			if got := codes(ps); got != c.want {
				t.Fatalf("got %s, want %s: %v", got, c.want, ps)
			}
			if c.arg != 0 && ps[0].Params["arg"] != c.arg {
				t.Errorf("problem points at argument %v, want %d", ps[0].Params["arg"], c.arg)
			}
		})
	}
}

func TestConfigFlagSplicesTheFileIn(t *testing.T) {
	read := func(path string) (*Protocol, Origins, []Problem) {
		p := &Protocol{Version: Version, Actions: []Step{NewStep(&AddSuffix{Text: "_s"})}}
		return p, Origins{"/actions/0/text": {File: path, Line: 3, Column: 11}}, []Problem{problem("x", "/actions/0/text", Message{Text: "y"})}
	}
	inv, ps := ParseArgs([]string{"--add-prefix", "p_", "-c", "job.yaml", "--remove", "z"}, read)
	if got := codes(ps); got != "x@/actions/1/text" {
		t.Errorf("problem path was not renumbered: %s", got)
	}
	if o := inv.Origins["/actions/1/text"]; o.File != "job.yaml" || o.Line != 3 {
		t.Errorf("origin was not renumbered: %+v", inv.Origins)
	}
	if got := ToArgs(inv.Protocol); !reflect.DeepEqual(got, []string{"--add-prefix", "p_", "--add-suffix", "_s", "--remove", "z"}) {
		t.Errorf("chain: %q", got)
	}
}

func TestCommandLines(t *testing.T) {
	p := &Protocol{Version: Version, Actions: []Step{
		NewStep(&Replace{Find: "it's", With: `a "b" $c`, Where: "anywhere"}),
		NewStep(&AddPrefix{Text: "plain"}),
	}}
	if got, want := ToCommandLine(p, Sh), `brr --replace 'it'\''s' --with 'a "b" $c' --add-prefix plain`; got != want {
		t.Errorf("sh:\n got %s\nwant %s", got, want)
	}
	if got, want := ToCommandLine(p, PowerShell), `brr --replace 'it''s' --with 'a "b" $c' --add-prefix plain`; got != want {
		t.Errorf("powershell:\n got %s\nwant %s", got, want)
	}
	// Hand-written commands use more of the shell's syntax than we emit.
	for _, c := range []struct {
		sh   Shell
		line string
	}{
		{Sh, "brr --replace \"it's\" --with \"a \\\"b\\\" \\$c\" \\\n  --add-prefix plain -- *.jpg"},
		{Sh, `./brr --replace it\'s --with 'a "b" $c' --add-prefix "plain" --apply`},
		{PowerShell, "brr.exe --replace \"it's\" --with \"a `\"b`\" `$c\" `\n  --add-prefix plain"},
		{PowerShell, `brr --replace 'it''s' --with "a ""b"" ` + "`$c\"" + ` --add-prefix 'plain' -- a.txt`},
	} {
		back, _, ps := FromCommandLine(c.line, c.sh)
		if len(ps) > 0 {
			t.Errorf("%s: %v", c.line, ps)
			continue
		}
		if got, want := save(t, back, JSON), save(t, p, JSON); got != want {
			t.Errorf("%s gave:\n%s", c.line, got)
		}
	}
	if _, _, ps := FromCommandLine(`brr --add-prefix 'open`, Sh); codes(ps) != "command.syntax@" {
		t.Errorf("unclosed quote: %v", ps)
	}
}

// An action takes the next word as its value, also when the value has a
// default. "--" ends the options, so after such an action it is not the value.
func TestTheDoubleDashAfterAnActionWithADefault(t *testing.T) {
	inv, ps := ParseArgs([]string{"--transliterate", "--", "a.txt", "--b.txt"}, nil)
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	if got := ToArgs(inv.Protocol); !reflect.DeepEqual(got, []string{"--transliterate", "diacritics"}) {
		t.Errorf("chain: %q", got)
	}
	if !reflect.DeepEqual(inv.Paths, []string{"a.txt", "--b.txt"}) {
		t.Errorf("paths: %q", inv.Paths)
	}
	// Without it the next word is the value, as before.
	if _, ps := ParseArgs([]string{"--transliterate", "a.txt"}, nil); codes(ps) != "" || codes(Validate(mustArgs(t, "--transliterate", "a.txt"))) != "field.enum@/actions/0/mode" {
		t.Errorf("--transliterate a.txt: %v", ps)
	}
	// An action with no default still takes "--" as its value.
	if got := ToArgs(mustArgs(t, "--add-prefix", "--", "a.txt")); !reflect.DeepEqual(got, []string{"--add-prefix", "--"}) {
		t.Errorf("--add-prefix --: %q", got)
	}
	// A value that is "--" is written so that it reads back.
	p := &Protocol{Version: Version, Actions: []Step{NewStep(&AddDate{Format: "--", Source: "modified", Separator: "_", Timezone: "local"})}}
	args := ToArgs(p)
	back, _, ps := FromArgs(args)
	if len(ps) > 0 || save(t, back, JSON) != save(t, p, JSON) {
		t.Errorf("%q reads back as:\n%s%v", args, save(t, back, JSON), ps)
	}
}

func mustArgs(t *testing.T, args ...string) *Protocol {
	t.Helper()
	p, _, ps := FromArgs(args)
	if len(ps) > 0 {
		t.Fatalf("%q: %v", args, ps)
	}
	return p
}

// What a pasted command may hold beyond what this program writes.
func TestPastedCommands(t *testing.T) {
	for _, c := range []struct {
		name string
		sh   Shell
		line string
		want []string // the chain, as arguments
	}{
		{"the quote that reads escapes", Sh, `brr --add-prefix $'a\tb\'c\\d\x41\u00e9\101\q' --add-suffix x$'\n'y`,
			[]string{"--add-prefix", "a\tb'c\\dAéA\\q", "--add-suffix", "x\ny"}},
		{"in double quotes it is no quote", Sh, `brr --add-prefix "$'a'"`, []string{"--add-prefix", "$'a'"}},
		{"comments", Sh, "# Photos of 2026\nbrr --add-prefix x # the year\n  --add-suffix '#y' --insert a#b\n#",
			[]string{"--add-prefix", "x", "--add-suffix", "#y", "--insert", "a#b"}},
		{"comments in PowerShell", PowerShell, "brr --add-prefix x # the year\n  --add-suffix '#y'", []string{"--add-prefix", "x", "--add-suffix", "#y"}},
		{"the signs of a shell, in quotes or escaped", Sh, `brr --add-prefix 'a;b|c' --add-suffix "d&e>f<g" --insert \;`,
			[]string{"--add-prefix", "a;b|c", "--add-suffix", "d&e>f<g", "--insert", ";"}},
		{"PowerShell's call operator", PowerShell, `& 'C:\Program Files\brr\brr.exe' --add-prefix 'a;b'`, []string{"--add-prefix", "a;b"}},
	} {
		p, _, ps := FromCommandLine(c.line, c.sh)
		if len(ps) > 0 {
			t.Errorf("%s: %v", c.name, ps)
			continue
		}
		if got := ToArgs(p); !reflect.DeepEqual(got, c.want) {
			t.Errorf("%s: got %q, want %q", c.name, got, c.want)
		}
	}
	// More than the one command: the rest would be read as file names.
	for _, c := range []struct {
		sh   Shell
		line string
	}{
		{Sh, "brr --add-prefix x -- *.jpg; ls"},
		{Sh, "brr --add-prefix x && brr --add-suffix y"},
		{Sh, "ls | brr --add-prefix x --files-from -"},
		{Sh, "brr --add-prefix x > out.txt"},
		{Sh, "brr --add-prefix x < names.txt"},
		{Sh, "brr --add-prefix x &"},
		{PowerShell, "brr --add-prefix x; brr --add-suffix y"},
		{PowerShell, "brr --add-prefix x | Out-File log.txt"},
	} {
		p, _, ps := FromCommandLine(c.line, c.sh)
		if codes(ps) != "command.syntax@" || !strings.HasPrefix(ps[0].Message, "Only one brr command can be read") || len(p.Actions) != 0 {
			t.Errorf("%s: %v", c.line, ps)
		}
	}
	if _, _, ps := FromCommandLine(`brr --add-prefix $'open`, Sh); codes(ps) != "command.syntax@" {
		t.Errorf("an unclosed $' quote: %v", ps)
	}
}
