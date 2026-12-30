package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// must stops the test when a step of its setup fails.
func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// cli runs the program in dir and returns its exit code and output.
func cli(t *testing.T, dir string, stdin string, args ...string) (code int, stdout, stderr string) {
	t.Helper()
	t.Chdir(dir)
	var out, errOut bytes.Buffer
	code = run(context.Background(), args, strings.NewReader(stdin), &out, &errOut)
	return code, out.String(), errOut.String()
}

func folder(t *testing.T, names ...string) string {
	t.Helper()
	t.Setenv("BRR_STATE_DIR", t.TempDir())
	dir := t.TempDir()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func ls(t *testing.T, dir string) string {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return strings.Join(names, " ")
}

func TestDryRunChangesNothing(t *testing.T) {
	dir := folder(t, "IMG_1.jpg", "IMG_2.jpg", "notes.txt")
	code, out, _ := cli(t, dir, "", "--replace", "IMG_", "--with", "Photo_", "--", "IMG_1.jpg", "IMG_2.jpg", "notes.txt")
	want := "IMG_1.jpg → Photo_1.jpg\nIMG_2.jpg → Photo_2.jpg\n2 of 3 items would be renamed. Add --apply to rename them.\n"
	if code != exitOK || out != want {
		t.Errorf("exit %d\n%s", code, out)
	}
	if got := ls(t, dir); got != "IMG_1.jpg IMG_2.jpg notes.txt" {
		t.Errorf("files changed: %s", got)
	}
}

func TestApplyThenUndo(t *testing.T) {
	dir := folder(t, "a.txt", "b.txt")
	code, out, _ := cli(t, dir, "", "--add-prefix", "{counter:2}_", "--apply", "--in", ".")
	if code != exitOK || !strings.Contains(out, "Renamed 2 items") {
		t.Fatalf("exit %d\n%s", code, out)
	}
	if got := ls(t, dir); got != "01_a.txt 02_b.txt" {
		t.Fatalf("after apply: %s", got)
	}
	code, out, _ = cli(t, dir, "", "undo")
	if code != exitOK || !strings.Contains(out, "Put back 2 names") {
		t.Fatalf("undo: exit %d\n%s", code, out)
	}
	if got := ls(t, dir); got != "a.txt b.txt" {
		t.Errorf("after undo: %s", got)
	}
	if code, _, errOut := cli(t, dir, "", "undo"); code != exitUsage || !strings.Contains(errOut, "no run to undo") {
		t.Errorf("second undo: exit %d, %s", code, errOut)
	}
}

func TestConflictsBlockTheWholeBatch(t *testing.T) {
	dir := folder(t, "1a.txt", "2a.txt", "ok.txt")
	code, out, _ := cli(t, dir, "", "--remove-chars", "1", "--only-if", "^\\d", "--add-suffix", "_x", "--apply", "--in", ".")
	if code != exitConflicts || !strings.Contains(out, "2 of 3 items cannot be renamed. Nothing was changed.") {
		t.Errorf("exit %d\n%s", code, out)
	}
	if got := ls(t, dir); got != "1a.txt 2a.txt ok.txt" {
		t.Errorf("files changed: %s", got)
	}
}

func TestErrorsNameTheFlag(t *testing.T) {
	dir := folder(t, "a.txt")
	code, _, errOut := cli(t, dir, "", "--regex", "(", "--with", "x", "--remove-chars", "many", "--wat", "--", "a.txt")
	want := "--remove-chars many: error: --remove-chars must be a whole number\n" +
		"--wat: error: Unknown option --wat\n" +
		"--regex (: error: Invalid pattern: "
	if code != exitUsage || !strings.HasPrefix(errOut, want) || strings.Count(errOut, "\n") != 3 {
		t.Errorf("exit %d\n%s", code, errOut)
	}
}

func TestErrorsNameTheFileLine(t *testing.T) {
	dir := folder(t, "a.txt")
	config := "version: 1\nactions:\n  - type: regex\n    pattern: \"(\"\n  - type: replace\n    fnd: x\n"
	must(t, os.WriteFile(filepath.Join(dir, "job.yaml"), []byte(config), 0o644))
	code, _, errOut := cli(t, dir, "", "-c", "job.yaml", "--", "a.txt")
	if code != exitUsage {
		t.Fatalf("exit %d", code)
	}
	for _, want := range []string{
		"job.yaml:6:5: error: replace has no attribute \"fnd\"",
		"job.yaml:4:14: error: Invalid pattern:",
		"job.yaml:5:5: error: find is required",
	} {
		if !strings.Contains(errOut, want) {
			t.Errorf("missing %q in:\n%s", want, errOut)
		}
	}
}

func TestExportAndImportRoundTrip(t *testing.T) {
	dir := folder(t)
	args := []string{"--replace", "it's", "--with", `a "b"`, "--ignore-case", "--insert", "x", "--at", "-2", "--enabled=false"}
	_, yaml, _ := cli(t, dir, "", append(args, "--print", "yaml")...)
	must(t, os.WriteFile(filepath.Join(dir, "job.yaml"), []byte(yaml), 0o644))
	_, jsonText, _ := cli(t, dir, "", "-c", "job.yaml", "--print", "json")
	must(t, os.WriteFile(filepath.Join(dir, "job.json"), []byte(jsonText), 0o644))
	if !json.Valid([]byte(jsonText)) {
		t.Fatalf("not JSON: %s", jsonText)
	}
	_, command, _ := cli(t, dir, "", "-c", "job.json", "--print", "cli", "--shell", "sh")
	want := `brr --replace 'it'\''s' --with 'a "b"' --ignore-case --insert x --at -2 --enabled=false` + "\n"
	if command != want {
		t.Errorf("got  %swant %s", command, want)
	}
	_, again, _ := cli(t, dir, "", "-c", "job.json", "--print", "yaml")
	if again != yaml {
		t.Errorf("YAML → JSON → YAML changed the chain:\n%s\n%s", yaml, again)
	}
}

func TestJSONOutput(t *testing.T) {
	dir := folder(t, "1a", "2a", "b")
	code, out, errOut := cli(t, dir, "", "--remove-chars", "1", "--only-if", "a", "--json", "--in", ".")
	if code != exitConflicts {
		t.Fatalf("exit %d", code)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 3 {
		t.Fatalf("want one line per file:\n%s", out)
	}
	var first struct {
		From, To string
		Changed  bool
		Issues   []struct {
			Code string
			File int
		}
	}
	if err := json.Unmarshal([]byte(lines[0]), &first); err != nil {
		t.Fatal(err)
	}
	if first.From != "1a" || first.To != "a" || !first.Changed || len(first.Issues) != 1 || first.Issues[0].Code != "name.duplicate" {
		t.Errorf("first line: %s", lines[0])
	}
	if !strings.Contains(errOut, "cannot be renamed") {
		t.Errorf("the summary should go to standard error: %q", errOut)
	}
	// A bad chain is reported as JSON too, with where it came from.
	_, out, _ = cli(t, dir, "", "--regex", "(", "--json", "--in", ".")
	var problem struct {
		Code, Path string
		Origin     struct{ Arg int }
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(out)), &problem); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if problem.Code != "regex.invalid" || problem.Path != "/actions/0/pattern" || problem.Origin.Arg != 1 {
		t.Errorf("problem: %+v", problem)
	}
}

func TestFilesFromStandardInput(t *testing.T) {
	dir := folder(t, "a b.txt", "c.txt")
	code, out, _ := cli(t, dir, "a b.txt\x00c.txt\x00", "--add-prefix", "x", "-0", "--files-from", "-")
	if code != exitOK || !strings.Contains(out, "a b.txt → xa b.txt") || !strings.Contains(out, "2 of 2") {
		t.Errorf("exit %d\n%s", code, out)
	}
}

func TestSelectionRules(t *testing.T) {
	dir := folder(t, "a.jpg", "b.png", ".hidden.jpg")
	must(t, os.Mkdir(filepath.Join(dir, "sub.jpg"), 0o755))
	_, out, _ := cli(t, dir, "", "--add-prefix", "x", "--in", ".", "--include", "*.jpg", "--kind", "files")
	if out != "a.jpg → xa.jpg\n1 of 1 items would be renamed. Add --apply to rename them.\n" {
		t.Errorf("got:\n%s", out)
	}
}

func TestNoFilesIsAnError(t *testing.T) {
	dir := folder(t)
	if code, _, errOut := cli(t, dir, "", "--add-prefix", "x"); code != exitUsage || !strings.Contains(errOut, "no files given") {
		t.Errorf("exit %d: %s", code, errOut)
	}
	if code, out, _ := cli(t, dir, ""); code != exitUsage || !strings.Contains(out, "Usage:") {
		t.Errorf("no arguments should print the usage: exit %d", code)
	}
}

func TestHelpListsEveryAction(t *testing.T) {
	dir := folder(t)
	_, help, _ := cli(t, dir, "", "--help")
	_, list, _ := cli(t, dir, "", "actions")
	for _, flag := range []string{"--replace", "--regex", "--add-prefix", "--add-suffix", "--insert", "--remove", "--remove-prefix", "--remove-suffix", "--remove-chars"} {
		if !strings.Contains(help, flag) || !strings.Contains(list, flag) {
			t.Errorf("%s is missing from the help", flag)
		}
	}
	if !strings.Contains(list, "{counter}") {
		t.Error("the action list does not show the tokens")
	}
	if _, schema, _ := cli(t, dir, "", "schema"); !json.Valid([]byte(schema)) {
		t.Error("schema is not JSON")
	}
}

// song copies an MP3 file with tags from the engine's test data into dir.
// Call it before cli, which changes the working directory.
func song(t *testing.T, dir, name string) {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "core", "testdata", "audio", name))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSongTagsInNames(t *testing.T) {
	dir := folder(t, "notes.txt")
	song(t, dir, "ffmpeg-v23.mp3")
	song(t, dir, "lame-v1.mp3")
	song(t, dir, "no-tags.mp3")
	code, out, errOut := cli(t, dir, "", "--template", "{audio.track:2} {audio.artist|Unknown} - {audio.title|Untitled}", "--apply",
		"--", "ffmpeg-v23.mp3", "lame-v1.mp3", "no-tags.mp3")
	if code != exitOK || !strings.Contains(out, "Renamed 3 items") {
		t.Fatalf("exit %d\n%s%s", code, out, errOut)
	}
	if got, want := strings.Join(listed(t, dir), "|"), " Unknown - Untitled.mp3|01 Miles Davis - So What.mp3|03 AC_DC - Für Elise _ Live.mp3|notes.txt"; got != want {
		t.Errorf("after apply: %s", got)
	}
	if _, list, _ := cli(t, dir, "", "actions"); !strings.Contains(list, "{audio.title}") || !strings.Contains(list, "{audio.track}") {
		t.Error("the action list does not show the tokens for a song's tags")
	}
}

// listed is ls for names that hold spaces.
func listed(t *testing.T, dir string) []string {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}
