package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Inputs at the edges: each of these went wrong once.

func config(t *testing.T, dir, name, text string) string {
	t.Helper()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// An unset variable in a script gives an empty name, which is not "here".
func TestAnEmptyNameIsNotTheCurrentFolder(t *testing.T) {
	dir := folder(t, "p.txt", "q.txt")
	for _, args := range [][]string{
		{"--add-prefix", "x_", "--apply", ""},
		{"--add-prefix", "x_", "--apply", "--in", ""},
	} {
		code, out, errOut := cli(t, dir, "", args...)
		if code != exitUsage || !strings.Contains(errOut, "empty") {
			t.Errorf("%q: exit %d\n%s%s", args, code, out, errOut)
		}
	}
	if got := ls(t, dir); got != "p.txt q.txt" {
		t.Errorf("files changed: %s", got)
	}
}

// Where the disk ignores case, a name typed in another case finds the file:
// the rename and its undo go by the name on disk.
func TestANameTypedInAnotherCase(t *testing.T) {
	dir := folder(t, "a.txt")
	if _, err := os.Stat(filepath.Join(dir, "A.TXT")); err != nil {
		t.Skip("this disk tells a.txt from A.TXT")
	}
	if code, out, errOut := cli(t, dir, "", "--add-prefix", "x_", "--apply", "A.TXT"); code != exitOK || ls(t, dir) != "x_a.txt" {
		t.Fatalf("exit %d, the folder holds %s\n%s%s", code, ls(t, dir), out, errOut)
	}
	if code, _, _ := cli(t, dir, "", "undo"); code != exitOK || ls(t, dir) != "a.txt" {
		t.Errorf("after the undo: exit %d, the folder holds %s", code, ls(t, dir))
	}
}

func TestConfigFilesAtTheEdges(t *testing.T) {
	dir := folder(t, "a.txt")
	for _, c := range []struct {
		name, file string
		args       []string
		code       int
		out, err   string // must be in the output
	}{
		{name: "a number only YAML can write, in an action this version does not know",
			file: "actions: [{type: frobnicate, level: 0x10, enabled: false}]\n", args: []string{"--print", "json"}, code: exitOK, out: `"level": 16`},
		{name: "a later version",
			file: "version: 2\nactions: [{type: add_prefix, text: v2_}]\n", args: []string{"a.txt"}, code: exitUsage, err: "version 2"},
		{name: "a second document",
			file: "actions: [{type: add_prefix, text: one}]\n---\nactions: [{type: add_prefix, text: two}]\n", args: []string{"--print", "cli"}, code: exitUsage, err: "more than one"},
		{name: "a rule of the selection set twice",
			file: "select: {include: \"*.a\", include: \"*.b\"}\nactions: [{type: add_prefix, text: x}]\n", args: []string{"--print", "cli"}, code: exitUsage, err: "set twice"},
		{name: "a text that YAML takes for a boolean keeps its spelling",
			file: "actions: [{type: replace, find: True, with: x}]\n", args: []string{"--print", "cli", "--shell", "sh"}, code: exitOK, out: "--replace True"},
		{name: "aliases that repeat without end",
			file: "a: &a [x, x, x, x, x, x, x, x, x, x]\nb: &b [*a, *a, *a, *a, *a, *a, *a, *a, *a, *a]\nc: &c [*b, *b, *b, *b, *b, *b, *b, *b, *b, *b]\n" +
				"d: &d [*c, *c, *c, *c, *c, *c, *c, *c, *c, *c]\ne: &e [*d, *d, *d, *d, *d, *d, *d, *d, *d, *d]\nactions: [*e, *e, *e, *e, *e, *e, *e, *e, *e, *e]\n",
			args: []string{"--print", "cli"}, code: exitUsage, err: "aliases"},
		{name: "an action this version does not know, switched off, cannot be a command",
			file: "actions: [{type: frobnicate, level: 3, enabled: false}]\n", args: []string{"--print", "cli"}, code: exitUsage, err: "--print yaml"},
		{name: "an action with no type is reported once",
			file: "actions: [{text: x}]\n", args: []string{"a.txt"}, code: exitUsage, err: "no type"},
	} {
		path := config(t, dir, "job.yaml", c.file)
		code, out, errOut := cli(t, dir, "", append([]string{"-c", path}, c.args...)...)
		if code != c.code || !strings.Contains(out, c.out) || !strings.Contains(errOut, c.err) {
			t.Errorf("%s: exit %d, want %d with %q%q\n%s%s", c.name, code, c.code, c.out, c.err, out, errOut)
		}
		if c.err == "no type" && strings.Count(errOut, "no type") != 1 {
			t.Errorf("%s: said %d times\n%s", c.name, strings.Count(errOut, "no type"), errOut)
		}
	}
}

// A flag before -c wins over the file's rule, and the file's other rules stay.
func TestAFlagBeforeTheConfigFile(t *testing.T) {
	dir := folder(t, "a.txt")
	path := config(t, dir, "job.yaml", "select: {exclude: \"*.bak\", recursive: true}\norder_by: name\nactions: [{type: add_prefix, text: x}]\n")
	code, out, errOut := cli(t, dir, "", "--include", "*.txt", "-c", path, "--print", "cli", "--shell", "sh")
	for _, want := range []string{"--include '*.txt'", "--exclude '*.bak'", "--recursive"} {
		if code != exitOK || !strings.Contains(out, want) {
			t.Errorf("exit %d, no %s in: %s%s", code, want, out, errOut)
		}
	}
	// A mistake in a flag is said of the flag, not of a line of the file.
	_, _, errOut = cli(t, dir, "", "--order-by", "sideways", "-c", path, "a.txt")
	if !strings.Contains(errOut, "--order-by") || strings.Contains(errOut, "job.yaml") {
		t.Errorf("the mistake is placed at: %s", errOut)
	}
}

func TestTextThatIsNotUTF8IsRefused(t *testing.T) {
	dir := folder(t, "a.txt")
	code, out, errOut := cli(t, dir, "", "--add-prefix", "a\xffb", "--print", "yaml")
	if code != exitUsage || !strings.Contains(errOut, "UTF-8") {
		t.Errorf("exit %d\n%s%s", code, out, errOut)
	}
}

func TestAPairWrittenAsAList(t *testing.T) {
	dir := folder(t, "a.txt")
	_, _, errOut := cli(t, dir, "", "--replace-list", "--pairs", "a", "b", "a.txt")
	if !strings.Contains(errOut, "--pair FROM TO") {
		t.Errorf("the hint: %s", errOut)
	}
}

// With no journal nothing is renamed, and there is nothing to undo.
func TestAJournalThatCannotBeWritten(t *testing.T) {
	dir := folder(t, "a.txt")
	blocked := filepath.Join(t.TempDir(), "a file, not a folder")
	if err := os.WriteFile(blocked, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("BRR_STATE_DIR", blocked)
	code, out, errOut := cli(t, dir, "", "--add-prefix", "x_", "--apply", "a.txt")
	if code == exitOK || !strings.Contains(out+errOut, "Nothing was renamed") || strings.Contains(out+errOut, "undo") || ls(t, dir) != "a.txt" {
		t.Errorf("exit %d, the folder holds %s\n%s%s", code, ls(t, dir), out, errOut)
	}
	// As JSON the report carries the problem: it is not printed a second time.
	_, out, errOut = cli(t, dir, "", "--add-prefix", "x_", "--apply", "--json", "a.txt")
	if n := strings.Count(out+errOut, `"code":"journal.failed"`); n != 1 {
		t.Errorf("the problem is printed %d times\n%s%s", n, out, errOut)
	}
}

// journalStart is when the only run in the history was made, as its
// journal says.
func journalStart(t *testing.T) time.Time {
	t.Helper()
	journals, _ := filepath.Glob(filepath.Join(os.Getenv("BRR_STATE_DIR"), "history", "*.jsonl"))
	if len(journals) != 1 {
		t.Fatalf("want one journal, found %d", len(journals))
	}
	data, err := os.ReadFile(journals[0])
	if err != nil {
		t.Fatal(err)
	}
	var header struct{ Started time.Time }
	first, _, _ := strings.Cut(string(data), "\n")
	if err := json.Unmarshal([]byte(first), &header); err != nil || header.Started.IsZero() {
		t.Fatalf("the journal's first line: %s", first)
	}
	return header.Started
}

// The newest journal may be one the app wrote, so undo says what it is
// about to put back. More than one journal is a mistake, not a choice.
func TestUndoSaysWhatItWillUndo(t *testing.T) {
	dir := folder(t, "a.txt", "b.txt", "c.txt")
	if code, out, errOut := cli(t, dir, "", "--add-prefix", "x_", "--apply", "a.txt", "b.txt"); code != exitOK {
		t.Fatalf("exit %d\n%s%s", code, out, errOut)
	}
	code, out, errOut := cli(t, dir, "", "undo", "one.jsonl", "two.jsonl")
	if code != exitUsage || !strings.Contains(errOut, "one journal at most") || ls(t, dir) != "c.txt x_a.txt x_b.txt" {
		t.Errorf("two journals: exit %d, the folder holds %s\n%s%s", code, ls(t, dir), out, errOut)
	}
	made := journalStart(t)
	code, out, errOut = cli(t, dir, "", "undo")
	want := "Undoing the rename of 2 items made on " + made.Local().Format("2 Jan 2006 at 15:04") + ".\nPut back 2 names.\n"
	if code != exitOK || out != want || ls(t, dir) != "a.txt b.txt c.txt" {
		t.Errorf("exit %d, the folder holds %s\ngot  %swant %s%s", code, ls(t, dir), out, want, errOut)
	}
}

// As JSON the same facts are in the report, and the words go to standard error.
func TestUndoReportAsJSON(t *testing.T) {
	dir := folder(t, "a.txt", "b.txt")
	if code, out, errOut := cli(t, dir, "", "--add-prefix", "x_", "--apply", "--in", "."); code != exitOK {
		t.Fatalf("exit %d\n%s%s", code, out, errOut)
	}
	made := journalStart(t)
	code, out, errOut := cli(t, dir, "", "undo", "--json")
	var report struct {
		Type           string
		Renamed, Items int
		Started        time.Time
		Journal        string
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil || strings.Count(out, "\n") != 1 {
		t.Fatalf("%v: %s", err, out)
	}
	if code != exitOK || report.Type != "undo" || report.Renamed != 2 || report.Items != 2 || !report.Started.Equal(made) || report.Journal == "" {
		t.Errorf("exit %d: %s", code, out)
	}
	if !strings.Contains(errOut, "Undoing the rename of 2 items made on ") {
		t.Errorf("standard error: %s", errOut)
	}
	// A run already undone has nothing to announce.
	if _, out, errOut := cli(t, dir, "", "undo", report.Journal); strings.Contains(out+errOut, "Undoing") || !strings.Contains(errOut, "already undone") {
		t.Errorf("a second undo: %s%s", out, errOut)
	}
}

// Every line of --json says what it is.
func TestJSONLinesSayWhatTheyAre(t *testing.T) {
	dir := folder(t, "a.txt", "b.txt")
	types := func(out string) string {
		var found []string
		for _, line := range strings.Split(strings.TrimSpace(out), "\n") {
			var kind struct{ Type string }
			if err := json.Unmarshal([]byte(line), &kind); err != nil {
				t.Fatalf("%v: %s", err, line)
			}
			found = append(found, kind.Type)
		}
		return strings.Join(found, " ")
	}
	for _, c := range []struct {
		want string
		args []string
	}{
		{"item item", []string{"--add-prefix", "x_", "--json", "--in", "."}},
		{"problem", []string{"--regex", "(", "--json", "--in", "."}},
		{"problem", []string{"--add-prefix", "x_", "--json", "missing.txt"}},
		{"item item rename", []string{"--add-prefix", "x_", "--json", "--apply", "--in", "."}},
		{"undo", []string{"undo", "--json"}},
	} {
		_, out, errOut := cli(t, dir, "", c.args...)
		if got := types(out); got != c.want {
			t.Errorf("%q: the lines are %q, want %q\n%s%s", c.args, got, c.want, out, errOut)
		}
	}
	if _, help, _ := cli(t, dir, "", "--help"); !strings.Contains(help, `"type" is item, problem, rename or undo`) {
		t.Error("the help does not list the kinds of line")
	}
}

// "." is a way to a folder, not its name.
func TestDotIsNotAFileToRename(t *testing.T) {
	dir := folder(t, "a.txt")
	must(t, os.Mkdir(filepath.Join(dir, "sub"), 0o755))
	for _, name := range []string{".", "..", "./", "sub/..", "sub/."} {
		code, out, errOut := cli(t, dir, "", "--add-prefix", "x_", "--apply", "a.txt", name)
		if code != exitUsage || !strings.Contains(errOut, "cannot rename "+name+":") || out != "" {
			t.Errorf("%s: exit %d\n%s%s", name, code, out, errOut)
		}
	}
	if got := ls(t, dir); got != "a.txt sub" {
		t.Errorf("files changed: %s", got)
	}
	// A list of files says it in the same words.
	if code, _, errOut := cli(t, dir, ".\n", "--add-prefix", "x_", "--files-from", "-"); code != exitUsage || !strings.Contains(errOut, "cannot rename .:") {
		t.Errorf("from a list: exit %d\n%s", code, errOut)
	}
}

// A search that finds nothing gives an empty list, which is not a mistake.
func TestAnEmptyListOfFiles(t *testing.T) {
	dir := folder(t, "a.txt")
	empty := config(t, dir, "list.txt", "")
	for _, c := range []struct {
		stdin string
		args  []string
	}{
		{"", []string{"--add-prefix", "x_", "--files-from", "-"}},
		{"\n", []string{"--add-prefix", "x_", "--apply", "--files-from", "-"}},
		{"", []string{"--add-prefix", "x_", "-0", "--files-from", "-"}},
		{"", []string{"--add-prefix", "x_", "--files-from", empty}},
	} {
		code, out, errOut := cli(t, dir, c.stdin, c.args...)
		if code != exitOK || out != "Nothing to rename.\n" || errOut != "" {
			t.Errorf("%q: exit %d\n%s%s", c.args, code, out, errOut)
		}
	}
	// As JSON there is no line to print; the words go to standard error.
	if code, out, errOut := cli(t, dir, "", "--add-prefix", "x_", "--json", "--files-from", "-"); code != exitOK || out != "" || errOut != "Nothing to rename.\n" {
		t.Errorf("as JSON: exit %d\n%q %q", code, out, errOut)
	}
	// A chain that is wrong is still said, list or no list.
	if code, _, _ := cli(t, dir, "", "--regex", "(", "--files-from", "-"); code != exitUsage {
		t.Errorf("a bad chain with an empty list: exit %d", code)
	}
}

// "--" ends the options: after an action given without a value, and
// before a file whose name looks like an option.
func TestTheDoubleDashEndsTheOptions(t *testing.T) {
	dir := folder(t, "--apply")
	code, out, errOut := cli(t, dir, "", "--transliterate", "--", "--apply")
	if code != exitOK || out != "Nothing to rename: 1 items keep their names.\n" || errOut != "" {
		t.Errorf("exit %d\n%s%s", code, out, errOut)
	}
	if _, help, _ := cli(t, dir, "", "--help"); !strings.Contains(help, "--transliterate -- a.txt") {
		t.Error("the help does not say what -- is for")
	}
}
