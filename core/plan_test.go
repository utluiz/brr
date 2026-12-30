package core

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// preview runs a chain over names in one folder. existing lists names on
// disk that are not in the batch.
func preview(t *testing.T, chain string, caseSensitive bool, names []string, existing ...string) Plan {
	t.Helper()
	in := Input{Folders: map[string]Folder{"/d": {Names: append(append([]string{}, names...), existing...), CaseSensitive: caseSensitive}}}
	for _, name := range names {
		in.Files = append(in.Files, FileEntry{Dir: "/d", Name: name})
	}
	return mustCompile(t, actions(chain)).Preview(in)
}

func issues(plan Plan) string {
	var parts []string
	for i, item := range plan.Items {
		for _, p := range item.Issues {
			if p.File != i {
				parts = append(parts, fmt.Sprintf("WRONG-FILE-%d", p.File))
			}
			parts = append(parts, fmt.Sprintf("%d:%s:%s", i, p.Code, p.Severity))
		}
	}
	return strings.Join(parts, " ")
}

func TestPreviewFindsConflicts(t *testing.T) {
	cases := []struct {
		name      string
		chain     string
		sensitive bool
		names     []string
		existing  []string
		want      string
	}{
		{"no conflict", `  - {type: add_prefix, text: x}`, false, []string{"a", "b"}, nil, ""},
		{"two files, one name", `  - {type: remove_chars, count: 1}`, false, []string{"1a", "2a"}, nil, "0:name.duplicate:error 1:name.duplicate:error"},
		{"name taken by a file outside the batch", `  - {type: add_prefix, text: x}`, false, []string{"a"}, []string{"xa"}, "0:name.exists:error"},
		{"name taken by a file that keeps its name", `  - {type: replace, find: b, with: a}`, false, []string{"a", "b"}, nil, "1:name.exists:error"},
		{"case differs on a case-insensitive folder", `  - {type: add_prefix, text: x}`, false, []string{"a"}, []string{"XA"}, "0:name.exists:error"},
		{"case differs on a case-sensitive folder", `  - {type: add_prefix, text: x}`, true, []string{"a"}, []string{"XA"}, ""},
		{"unicode forms are the same name", `  - {type: replace, find: e, with: "\u00e9"}`, true, []string{"e"}, []string{"e\u0301"}, "0:name.exists:error"},
		{"a swap is not a conflict", `  - {type: regex, pattern: '^(.)(.)$', with: "$2$1"}`, false, []string{"ab", "ba"}, nil, ""},
		{"a chain is not a conflict", `  - {type: regex, pattern: '^a$', with: b}` + "\n" + `  - {type: regex, pattern: '^b$', with: c, only_if: '^b$'}`, false, []string{"a"}, nil, ""},
		{"a case-only rename is not a conflict", `  - {type: replace, find: a, with: A}`, false, []string{"a.txt"}, nil, ""},
		{"empty name", `  - {type: remove, text: a, target: full}`, false, []string{"a"}, nil, "0:name.empty:error"},
		{"slash", `  - {type: add_prefix, text: "x/"}`, false, []string{"a"}, nil, "0:name.illegal_char:error"},
		{"dot names", `  - {type: regex, pattern: '.*', with: "..", target: full, occurrence: first}`, false, []string{"a"}, nil, "0:name.invalid:error"},
		{"an unchanged name is not checked", `  - {type: add_prefix, text: x, only_if: nope}`, false, []string{"a:b"}, nil, ""},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plan := preview(t, c.chain, c.sensitive, c.names, c.existing...)
			if got := issues(plan); got != c.want {
				t.Errorf("got  %q\nwant %q\n%+v", got, c.want, plan.Items)
			}
		})
	}
}

func TestNameRules(t *testing.T) {
	cases := []struct {
		name, want string
	}{
		{"a:b", "name.illegal_char"}, {"a?", "name.illegal_char"}, {"a\tb", "name.illegal_char"},
		{"CON", "name.reserved"}, {"con.txt", "name.reserved"}, {"COM1.tar.gz", "name.reserved"}, {"CONSOLE", ""}, {"COM10", ""},
		{"a.", "name.trailing"}, {"a ", "name.trailing"},
		{"ok name.txt", ""},
	}
	for _, c := range cases {
		for _, windows := range []bool{true, false} {
			ps := checkName("/d", c.name, NameRules{Windows: windows})
			got, severity := "", SeverityError
			if len(ps) > 0 {
				got, severity = ps[0].Code, ps[0].Severity
			}
			if got != c.want {
				t.Errorf("%q (windows=%v): got %q, want %q", c.name, windows, got, c.want)
			}
			// Breaking only the other system's rules is a warning.
			if want := map[bool]Severity{true: SeverityError, false: SeverityWarning}[windows]; got != "" && severity != want {
				t.Errorf("%q (windows=%v): severity %s, want %s", c.name, windows, severity, want)
			}
		}
	}
	long := strings.Repeat("a", 256)
	if ps := checkName("/d", long, NameRules{}); codes(ps) != "name.too_long@" || ps[0].Severity != SeverityError {
		t.Errorf("long name: %v", ps)
	}
	// 100 three-byte characters are 100 units and 300 bytes. The disks of
	// Windows and macOS count units, so there it is only a warning, for the
	// sake of servers; where bytes count it is too long.
	wide := strings.Repeat("日", 100)
	for rules, want := range map[NameRules]Severity{{}: SeverityWarning, {Windows: true}: SeverityWarning, {Bytes: true}: SeverityError} {
		if ps := checkName("/d", wide, rules); codes(ps) != "name.too_long@" || ps[0].Severity != want {
			t.Errorf("wide name with %+v: %v, want %s", rules, ps, want)
		}
	}
	// 255 of them fit a disk of macOS or Windows, 256 fit none.
	if ps := checkName("/d", strings.Repeat("日", 255), NameRules{}); HasErrors(ps) {
		t.Errorf("255 characters: %v", ps)
	}
	if ps := checkName("/d", strings.Repeat("日", 256), NameRules{}); codes(ps) != "name.too_long@" || ps[0].Severity != SeverityError {
		t.Errorf("256 characters: %v", ps)
	}
}

// simulate runs ops on an in-memory folder and fails if any step would
// replace an existing name.
func simulate(t *testing.T, names []string, ops []Op) []string {
	t.Helper()
	folder := map[string]bool{}
	for _, n := range names {
		folder[strings.ToLower(n)] = true
	}
	held := map[string]string{} // lower-case name → exact name
	for _, n := range names {
		held[strings.ToLower(n)] = n
	}
	for _, op := range ops {
		from, to := strings.ToLower(op.From), strings.ToLower(op.To)
		if !folder[from] {
			t.Fatalf("op %+v: %s does not exist", op, op.From)
		}
		if folder[to] && from != to {
			t.Fatalf("op %+v: %s exists and would be replaced", op, op.To)
		}
		if from == to != op.SameFile {
			t.Fatalf("op %+v: SameFile is wrong", op)
		}
		delete(folder, from)
		delete(held, from)
		folder[to] = true
		held[to] = op.To
	}
	var out []string
	for _, n := range held {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

func TestOrder(t *testing.T) {
	cases := []struct {
		name  string
		chain string
		names []string
		want  string
		temps int
	}{
		{"independent", `  - {type: add_prefix, text: x}`, []string{"a", "b"}, "xa xb", 0},
		{"swap", `  - {type: regex, pattern: '^(.)(.)$', with: "$2$1"}`, []string{"ab", "ba"}, "ab ba", 1},
		{"chain", `  - {type: add_suffix, text: "0"}`, []string{"f1", "f10", "f100"}, "f10 f100 f1000", 0},
		{"chain given backwards", `  - {type: add_suffix, text: "0"}`, []string{"f100", "f10", "f1"}, "f10 f100 f1000", 0},
		{"case only", `  - {type: replace, find: a, with: A}`, []string{"a.txt"}, "A.txt", 0},
		{"case swap", `  - {type: regex, pattern: '^(.)(.)$', with: "$2$1"}`, []string{"aB", "Ba"}, "Ba aB", 1},
		{"unchanged files stay out", `  - {type: add_prefix, text: x, only_if: a}`, []string{"a", "b"}, "b xa", 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			plan := preview(t, c.chain, false, c.names)
			if HasErrors(plan.Problems()) {
				t.Fatal(plan.Problems())
			}
			ops := Order(&plan)
			if got := strings.Join(simulate(t, c.names, ops), " "); got != c.want {
				t.Errorf("got %q, want %q\n%+v", got, c.want, ops)
			}
			temps := 0
			for _, op := range ops {
				if strings.HasPrefix(op.To, ".brr-") {
					temps++
				}
			}
			if temps != c.temps {
				t.Errorf("%d temporary names, want %d: %+v", temps, c.temps, ops)
			}
		})
	}
}

func TestOrderRotatesALongCycle(t *testing.T) {
	// f0→f1, f1→f2, … f999→f0: one temporary name, no step replaces a file.
	const n = 1000
	in := Input{Folders: map[string]Folder{"/d": {}}}
	plan := Plan{}
	key := nameKeys(in.Folders)
	var names []string
	for i := 0; i < n; i++ {
		from, to := fmt.Sprintf("f%d", i), fmt.Sprintf("f%d", (i+1)%n)
		names = append(names, from)
		plan.Items = append(plan.Items, PlanItem{Dir: "/d", From: from, To: to, fromKey: key("/d", from), toKey: key("/d", to)})
	}
	ops := Order(&plan)
	if len(ops) != n+1 {
		t.Errorf("%d steps, want %d", len(ops), n+1)
	}
	if got := simulate(t, names, ops); len(got) != n {
		t.Errorf("%d names left", len(got))
	}
}

func TestOrderDoesDeepFoldersFirst(t *testing.T) {
	plan := Plan{Items: []PlanItem{
		{Dir: "/d", From: "sub", To: "SUB2", IsDir: true},
		{Dir: "/d/sub", From: "a", To: "b"},
		{Dir: "/d/sub/deep", From: "x", To: "y"},
	}}
	ops := Order(&plan)
	if got := fmt.Sprint(ops[0].Dir, " ", ops[1].Dir, " ", ops[2].Dir); got != "/d/sub/deep /d/sub /d" {
		t.Errorf("order: %s", got)
	}
}

// --- on a real folder ---

func touch(t *testing.T, dir string, names ...string) {
	t.Helper()
	for _, name := range names {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// listing returns "name=content" for every file, to prove which file is which.
func listing(t *testing.T, dir string) string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var parts []string
	for _, e := range entries {
		data, _ := os.ReadFile(filepath.Join(dir, e.Name()))
		parts = append(parts, e.Name()+"="+string(data))
	}
	return strings.Join(parts, " ")
}

func scanAndPreview(t *testing.T, dir, chain string) Plan {
	t.Helper()
	in, ps := Scan(context.Background(), ScanOptions{In: []string{dir}})
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	return mustCompile(t, actions(chain)).Preview(in)
}

func TestApplyAndUndoOnDisk(t *testing.T) {
	cases := []struct {
		name  string
		chain string
		files []string
		want  string
	}{
		{"prefix", `  - {type: add_prefix, text: x_}`, []string{"a.txt", "b.txt"}, "x_a.txt=a.txt x_b.txt=b.txt"},
		{"swap", `  - {type: regex, pattern: '^(.)(.)$', with: "$2$1"}`, []string{"pq", "qp"}, "pq=qp qp=pq"},
		{"chain", `  - {type: add_suffix, text: "0"}`, []string{"f1", "f10", "f100"}, "f10=f1 f100=f10 f1000=f100"},
		{"case only", `  - {type: replace, find: a, with: A}`, []string{"a.txt"}, "A.txt=a.txt"},
		{"unicode", `  - {type: add_suffix, text: "-日本"}`, []string{"é.txt"}, "é-日本.txt=é.txt"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir, history := t.TempDir(), t.TempDir()
			touch(t, dir, c.files...)
			before := listing(t, dir)
			plan := scanAndPreview(t, dir, c.chain)
			report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history})
			if !report.OK() || report.Renamed != len(c.files) {
				t.Fatalf("apply: %+v", report)
			}
			if got := listing(t, dir); got != c.want {
				t.Fatalf("after apply: %s\nwant:        %s", got, c.want)
			}
			if LastJournal(history) != report.Journal {
				t.Errorf("LastJournal = %q, want %q", LastJournal(history), report.Journal)
			}
			undo := Undo(context.Background(), report.Journal, ApplyOptions{})
			if !undo.OK() {
				t.Fatalf("undo: %+v", undo)
			}
			if got := listing(t, dir); got != before {
				t.Fatalf("after undo: %s\nwant:       %s", got, before)
			}
			// A second undo does nothing and says so.
			again := Undo(context.Background(), report.Journal, ApplyOptions{})
			if codes(again.Problems) != "undo.nothing@" || listing(t, dir) != before {
				t.Errorf("second undo: %+v", again)
			}
			if LastJournal(history) != "" {
				t.Errorf("an undone run is still offered for undo")
			}
		})
	}
}

func TestApplyRefusesAPlanWithErrors(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "1a", "2a")
	plan := scanAndPreview(t, dir, `  - {type: remove_chars, count: 1}`)
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
	if report.OK() || report.Renamed != 0 || report.Journal != "" {
		t.Errorf("report: %+v", report)
	}
	if got := listing(t, dir); got != "1a=1a 2a=2a" {
		t.Errorf("files changed: %s", got)
	}
}

func TestApplyNeverReplacesAFileThatAppearedLater(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "a", "b")
	plan := scanAndPreview(t, dir, `  - {type: add_prefix, text: x}`)
	touch(t, dir, "xb") // someone else creates the target after the preview
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
	if report.OK() || !report.RolledBack {
		t.Fatalf("report: %+v", report)
	}
	if got := codes(report.Problems); got != "rename.failed@" || report.Problems[0].File != 1 {
		t.Errorf("problems: %v", report.Problems)
	}
	if got := listing(t, dir); got != "a=a b=b xb=xb" {
		t.Errorf("not rolled back, or a file was replaced: %s", got)
	}
}

func TestApplyRollsBackWhenAStepFails(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "a", "b", "c")
	plan := scanAndPreview(t, dir, `  - {type: add_prefix, text: x}`)
	calls := 0
	failing := func(from, to string) error {
		calls++
		if calls == 3 {
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: os.ErrPermission}
		}
		return renameNoReplace(from, to)
	}
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir(), rename: failing})
	if report.OK() || !report.RolledBack || report.Renamed != 0 {
		t.Fatalf("report: %+v", report)
	}
	if !strings.Contains(report.Problems[0].Message, "permission was denied") {
		t.Errorf("message: %s", report.Problems[0].Message)
	}
	if got := listing(t, dir); got != "a=a b=b c=c" {
		t.Errorf("not rolled back: %s", got)
	}
	// Nothing is left to undo.
	if undo := Undo(context.Background(), report.Journal, ApplyOptions{}); codes(undo.Problems) != "undo.nothing@" {
		t.Errorf("undo after rollback: %+v", undo)
	}
}

func TestApplyCanBeCancelled(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "a", "b", "c")
	plan := scanAndPreview(t, dir, `  - {type: add_prefix, text: x}`)
	ctx, cancel := context.WithCancel(context.Background())
	report := Apply(ctx, &plan, ApplyOptions{JournalDir: t.TempDir(), Progress: func(done, total int) {
		if done == 2 {
			cancel()
		}
	}})
	if report.OK() || !report.RolledBack {
		t.Fatalf("report: %+v", report)
	}
	if got := listing(t, dir); got != "a=a b=b c=c" {
		t.Errorf("not rolled back: %s", got)
	}
}

func TestUndoAfterACrash(t *testing.T) {
	// The program died after the second rename, before writing its "done" line.
	dir := t.TempDir()
	touch(t, dir, "xa", "xb", "c")
	journal := filepath.Join(t.TempDir(), "crash.jsonl")
	lines := fmt.Sprintf(`{"brr_journal":1,"ops":3}
{"op":{"dir":%[1]q,"from":"a","to":"xa","item":0}}
{"op":{"dir":%[1]q,"from":"b","to":"xb","item":1}}
{"op":{"dir":%[1]q,"from":"c","to":"xc","item":2}}
{"done":0}
{"do`, dir)
	if err := os.WriteFile(journal, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	report := Undo(context.Background(), journal, ApplyOptions{})
	if !report.OK() || report.Renamed != 2 {
		t.Fatalf("report: %+v", report)
	}
	if got := listing(t, dir); got != "a=xa b=xb c=c" {
		t.Errorf("after undo: %s", got)
	}
}

func TestFallbackWhereNoReplaceIsUnsupported(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "a", "b")
	if err := checkThenRename(filepath.Join(dir, "a"), filepath.Join(dir, "b")); !errors.Is(err, os.ErrExist) {
		t.Errorf("replacing was not refused: %v", err)
	}
	if err := checkThenRename(filepath.Join(dir, "a"), filepath.Join(dir, "c")); err != nil {
		t.Error(err)
	}
	if got := listing(t, dir); got != "b=b c=a" {
		t.Errorf("got %s", got)
	}
}

func TestRenameNoReplace(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "a", "b")
	if err := renameNoReplace(filepath.Join(dir, "a"), filepath.Join(dir, "b")); !errors.Is(err, os.ErrExist) {
		t.Errorf("replacing was not refused: %v", err)
	}
	if got := listing(t, dir); got != "a=a b=b" {
		t.Errorf("got %s", got)
	}
	// A link is renamed, not followed.
	if err := os.Symlink("a", filepath.Join(dir, "link")); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if err := renameNoReplace(filepath.Join(dir, "link"), filepath.Join(dir, "link2")); err != nil {
		t.Fatal(err)
	}
	if target, err := os.Readlink(filepath.Join(dir, "link2")); err != nil || target != "a" {
		t.Errorf("link2 → %q, %v", target, err)
	}
}

func TestScan(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "a.JPG", "b.png", ".hidden", "c.jpg")
	must(t, os.Mkdir(filepath.Join(dir, "sub"), 0o755))
	touch(t, filepath.Join(dir, "sub"), "d.jpg")
	names := func(opts ScanOptions) string {
		in, ps := Scan(context.Background(), opts)
		if len(ps) > 0 {
			t.Fatal(ps)
		}
		var out []string
		for _, f := range in.Files {
			rel, _ := filepath.Rel(dir, f.Path())
			if f.IsDir {
				rel += "/"
			}
			out = append(out, rel)
		}
		return strings.Join(out, " ")
	}
	cases := []struct {
		name string
		opts ScanOptions
		want string
	}{
		{"a folder's contents", ScanOptions{In: []string{dir}}, "a.JPG b.png c.jpg sub/"},
		{"hidden", ScanOptions{In: []string{dir}, Select: &Select{Hidden: true}}, ".hidden a.JPG b.png c.jpg sub/"},
		{"files only", ScanOptions{In: []string{dir}, Select: &Select{Kind: KindFiles}}, "a.JPG b.png c.jpg"},
		{"folders only", ScanOptions{In: []string{dir}, Select: &Select{Kind: KindFolders}}, "sub/"},
		{"mask ignores case", ScanOptions{In: []string{dir}, Select: &Select{Include: "*.jpg"}}, "a.JPG c.jpg"},
		{"several masks and an exclusion", ScanOptions{In: []string{dir}, Select: &Select{Include: "*.jpg; *.png", Exclude: "c*"}}, "a.JPG b.png"},
		{"recursive", ScanOptions{In: []string{dir}, Select: &Select{Recursive: true, Kind: KindFiles}}, "a.JPG b.png c.jpg " + filepath.Join("sub", "d.jpg")},
		{"named items, once each", ScanOptions{Paths: []string{filepath.Join(dir, "b.png"), filepath.Join(dir, ".hidden"), filepath.Join(dir, "b.png")}}, "b.png .hidden"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := names(c.opts); got != c.want {
				t.Errorf("got  %s\nwant %s", got, c.want)
			}
		})
	}
	in, ps := Scan(context.Background(), ScanOptions{Paths: []string{filepath.Join(dir, "missing")}, In: []string{dir}})
	if codes(ps) != "scan.failed@" || len(in.Files) != 4 {
		t.Errorf("a missing item should be reported and the rest kept: %v, %d files", ps, len(in.Files))
	}
	if folder := in.Folders[in.Files[0].Dir]; len(folder.Names) != 5 {
		t.Errorf("folder listing: %v", folder.Names)
	}
}

func TestCaseSensitivityIsProbedPerFolder(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "probe.txt")
	_, err := os.Lstat(filepath.Join(dir, "PROBE.TXT"))
	want := err != nil // the other spelling is absent only on a case-sensitive folder
	if got := probeCaseSensitive(dir, []string{"probe.txt"}); got != want {
		t.Errorf("probe says case-sensitive=%v, the folder says %v", got, want)
	}
}

// A front end shows what each step does: the plan counts, step by step,
// the names it changed. A step that is switched off changes none.
func TestPlanCountsWhatEachStepChanges(t *testing.T) {
	chain := mustCompile(t, actions(`  - {type: replace, find: IMG, with: Trip}
  - {type: case, to: upper, enabled: false}
  - {type: add_prefix, text: x_}
  - {type: remove_prefix, text: x_Trip, only_if: "_2[.]"}`))
	files := []FileEntry{{Dir: "/d", Name: "IMG_1.jpg"}, {Dir: "/d", Name: "IMG_2.jpg"}, {Dir: "/d", Name: "notes.txt"}}
	plan := chain.Preview(Input{Files: files})
	if got, want := fmt.Sprint(plan.Edits), "[2 0 3 1]"; got != want {
		t.Errorf("edits %s, want %s", got, want)
	}
	// Items that are not selected are not counted.
	plan = chain.Preview(Input{Files: files, Selected: []bool{true, false, false}})
	if got, want := fmt.Sprint(plan.Edits), "[1 0 1 0]"; got != want {
		t.Errorf("edits with one item selected %s, want %s", got, want)
	}
}
