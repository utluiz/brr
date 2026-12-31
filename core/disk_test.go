package core

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"golang.org/x/text/unicode/norm"
)

// These tests rename real files in temporary folders, from the reading of
// the folder to Undo, where the other tests of the actions work on names
// in memory.

// tree lists everything under root, byte for byte: a folder as "path/",
// a link as "path->target", a file as "path=content". Links are not
// followed.
func tree(t testing.TB, root string) []string {
	t.Helper()
	var out []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if path == root {
			return nil
		}
		rel, _ := filepath.Rel(root, path)
		switch {
		case d.Type()&fs.ModeSymlink != 0:
			target, _ := os.Readlink(path)
			out = append(out, fmt.Sprintf("%+q->%s", rel, target))
		case d.IsDir():
			out = append(out, fmt.Sprintf("%+q/", rel))
		default:
			data, _ := os.ReadFile(path)
			out = append(out, fmt.Sprintf("%+q=%s", rel, data))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(out)
	return out
}

// plant makes files and folders under root. A path that ends in / is a
// folder; a file holds its own first path, to prove later which is which.
func plant(t testing.TB, root string, paths ...string) {
	t.Helper()
	for _, p := range paths {
		full := filepath.Join(root, filepath.FromSlash(p))
		if strings.HasSuffix(p, "/") {
			if err := os.MkdirAll(full, 0o755); err != nil {
				t.Fatal(err)
			}
			continue
		}
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(p), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// scanAll reads a folder with everything under it, hidden items too.
func scanAll(t testing.TB, dir string) Input {
	t.Helper()
	in, ps := Scan(context.Background(), ScanOptions{In: []string{dir}, Select: &Select{Recursive: true, Hidden: true}})
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	return in
}

// errorsOf lists the errors of a plan, without its warnings.
func errorsOf(plan Plan) string {
	var out []string
	for _, p := range plan.Problems() {
		if p.Severity == SeverityError {
			out = append(out, p.Code+": "+p.Message)
		}
	}
	return strings.Join(out, "; ")
}

// A folder is renamed in the same run as what is in it, at every depth:
// the deepest items go first, so no step looks for a file under a folder
// name that is gone. Undo walks the same way back.
func TestAFolderIsRenamedWithItsContents(t *testing.T) {
	for _, c := range []struct {
		name, chain string
		paths       []string
		want        []string
	}{
		{"every item gets a prefix", `  - {type: add_prefix, text: x_}`,
			[]string{"album/01.mp3", "album/02.mp3", "album/art/cover.jpg", "album/art/deep/empty/", "b.txt", "other/x.txt"},
			[]string{"x_album/", "x_album/x_01.mp3=album/01.mp3", "x_album/x_02.mp3=album/02.mp3", "x_album/x_art/", "x_album/x_art/x_cover.jpg=album/art/cover.jpg",
				"x_album/x_art/x_deep/", "x_album/x_art/x_deep/x_empty/", "x_b.txt=b.txt", "x_other/", "x_other/x_x.txt=other/x.txt"}},
		{"two folders swap their names, and their files change too", `  - {type: rename_pairs, pairs: [[one, two], [two, one], [a.txt, b.txt]]}`,
			[]string{"one/a.txt", "two/a.txt", "two/c.txt"},
			[]string{"one/", "one/b.txt=two/a.txt", "one/c.txt=two/c.txt", "two/", "two/b.txt=one/a.txt"}},
		{"a folder takes the name its own subfolder had", `  - {type: rename_pairs, pairs: [[in, out], [out, gone]]}`,
			[]string{"out/in/f.txt", "out/keep.txt"},
			[]string{"gone/", "gone/keep.txt=out/keep.txt", "gone/out/", "gone/out/f.txt=out/in/f.txt"}},
		{"only the case changes, all the way down", `  - {type: case, to: upper}`,
			[]string{"docs/readme.md", "docs/img/logo.png"},
			[]string{"DOCS/", "DOCS/IMG/", "DOCS/IMG/LOGO.png=docs/img/logo.png", "DOCS/README.md=docs/readme.md"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			plant(t, dir, c.paths...)
			before := tree(t, dir)
			plan := mustCompile(t, actions(c.chain)).Preview(scanAll(t, dir))
			if got := errorsOf(plan); got != "" {
				t.Fatalf("the preview: %s", got)
			}
			report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
			if !report.OK() {
				t.Fatalf("apply: %+v\nthe folder: %s", report, tree(t, dir))
			}
			var want []string
			for _, line := range c.want {
				path, rest, _ := strings.Cut(line, "=")
				end := ""
				if strings.HasSuffix(path, "/") {
					path, end = strings.TrimSuffix(path, "/"), "/"
				}
				line = fmt.Sprintf("%+q%s", filepath.FromSlash(path), end)
				if rest != "" {
					line += "=" + rest
				}
				want = append(want, line)
			}
			sort.Strings(want)
			if got := tree(t, dir); !slices.Equal(got, want) {
				t.Fatalf("after the rename:\n got  %s\n want %s", got, want)
			}
			if undo := Undo(context.Background(), report.Journal, ApplyOptions{}); !undo.OK() {
				t.Fatalf("undo: %+v", undo)
			}
			if got := tree(t, dir); !slices.Equal(got, before) {
				t.Errorf("after undo:\n got  %s\n want %s", got, before)
			}
		})
	}
}

// The system itself refuses a rename, in a folder that may not be written
// to. Whatever was renamed before goes back, the report says why, and the
// folders are as they were. The folder that refuses is tried once as the
// first and once as the last of the run.
func TestARenameTheSystemRefusesIsRolledBack(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs a folder that the system protects from this user")
	}
	donePartOfTheWork := false
	for _, shut := range []string{"0-shut", "z-shut"} {
		dir := t.TempDir()
		plant(t, dir, "open/a.txt", "open/b.txt", "open/c.txt", shut+"/locked.txt")
		before := tree(t, dir)
		in := scanAll(t, dir)
		// Only the files: a folder that is renamed would itself be a step.
		in.Selected = make([]bool, len(in.Files))
		for i, f := range in.Files {
			in.Selected[i] = !f.IsDir
		}
		plan := mustCompile(t, actions(`  - {type: add_prefix, text: x_}`)).Preview(in)
		if got := errorsOf(plan); got != "" {
			t.Fatalf("the preview: %s", got)
		}
		protected := filepath.Join(dir, shut)
		if err := os.Chmod(protected, 0o555); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(protected, 0o755) })

		renamed := 0
		report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir(), Progress: func(done, total int) { renamed = done }})
		if renamed > 0 {
			donePartOfTheWork = true
		}
		if report.OK() || !report.RolledBack || report.Renamed != 0 || len(report.Problems) == 0 {
			t.Fatalf("%s: the report: %+v", shut, report)
		}
		if msg := report.Problems[0].Message; !strings.Contains(msg, "locked.txt") || !strings.Contains(msg, "permission") {
			t.Errorf("%s: the message does not name the file and the reason: %s", shut, msg)
		}
		if got := tree(t, dir); !slices.Equal(got, before) {
			t.Errorf("%s: not rolled back:\n got  %s\n want %s", shut, got, before)
		}
		// Nothing is left to undo, and trying does no harm.
		Undo(context.Background(), report.Journal, ApplyOptions{})
		if got := tree(t, dir); !slices.Equal(got, before) {
			t.Errorf("%s: undo after the rollback changed the folder: %s", shut, got)
		}
	}
	if !donePartOfTheWork {
		t.Error("in neither run was a file renamed before the refusal: the rollback was not tried")
	}
}

// A FAT disk on macOS finds a file under either spelling of an accent, yet
// renames it only under the spelling it was stored with, which is not the
// one the folder lists. The run then tries the other spellings instead of
// saying that the file is gone; so does Undo.
func TestARenameThatNeedsTheOtherSpellingOfTheName(t *testing.T) {
	for name, stored := range map[string]func(string) string{
		"every accent apart": norm.NFD.String,
		"the first accent apart, the others in one piece": func(name string) string {
			apart := norm.NFD.String(name)
			first := strings.Index(apart, "\u0301")
			if first < 0 {
				return name
			}
			return apart[:first+2] + norm.NFC.String(apart[first+2:])
		},
	} {
		t.Run(name, func(t *testing.T) { renameUnderAnotherSpelling(t, stored) })
	}
}

func renameUnderAnotherSpelling(t *testing.T, stored func(name string) string) {
	dir := t.TempDir()
	plant(t, dir, "\u00e9t\u00e9.txt", "plain.txt")
	if _, err := os.Lstat(filepath.Join(dir, "e\u0301te\u0301.txt")); err != nil {
		t.Skip("this volume holds the two spellings as two names")
	}
	before := tree(t, dir)
	refused := 0
	// As that disk: a name is found only under the spelling it is stored in.
	picky := func(from, to string) error {
		if name := filepath.Base(from); name != stored(name) {
			refused++
			return &os.LinkError{Op: "rename", Old: from, New: to, Err: fs.ErrNotExist}
		}
		return renameNoReplace(from, to)
	}
	plan := mustCompile(t, actions(`  - {type: add_prefix, text: x_}`)).Preview(scanAll(t, dir))
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir(), rename: picky})
	if !report.OK() || report.Renamed != 2 || refused == 0 {
		t.Fatalf("the report, after %d refusals: %+v", refused, report)
	}
	if got, want := tree(t, dir), []string{`"x_\u00e9t\u00e9.txt"=` + "\u00e9t\u00e9.txt", `"x_plain.txt"=plain.txt`}; !slices.Equal(got, want) {
		t.Errorf("after the rename:\n got  %s\n want %s", got, want)
	}
	refused = 0
	if back := Undo(context.Background(), report.Journal, ApplyOptions{rename: picky}); !back.OK() || refused == 0 {
		t.Fatalf("undo, after %d refusals: %+v", refused, back)
	}
	if got := tree(t, dir); !slices.Equal(got, before) {
		t.Errorf("after undo:\n got  %s\n want %s", got, before)
	}

	// A file that is really gone is still said to be gone.
	plan = mustCompile(t, actions(`  - {type: add_prefix, text: y_}`)).Preview(scanAll(t, dir))
	os.Remove(filepath.Join(dir, "\u00e9t\u00e9.txt"))
	report = Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir(), rename: picky})
	if report.OK() || len(report.Problems) == 0 || !strings.Contains(report.Problems[0].Message, "no longer there") {
		t.Errorf("a file removed before the run: %+v", report)
	}
}

// A link is renamed as the item it is. What it points to is not touched,
// not renamed in its place and not listed a second time through it.
func TestLinksAreRenamedAndNeverFollowed(t *testing.T) {
	dir, outside := t.TempDir(), t.TempDir()
	plant(t, dir, "target.txt", "folder/inside.txt")
	plant(t, outside, "far.txt", "away/deep.txt")
	for name, to := range map[string]string{
		"link.txt":    "target.txt",                      // to a file beside it
		"nowhere":     "not-there.txt",                   // to nothing
		"to-folder":   "folder",                          // to a folder beside it
		"to-far.txt":  filepath.Join(outside, "far.txt"), // out of the folder
		"to-far-away": filepath.Join(outside, "away"),
	} {
		if err := os.Symlink(to, filepath.Join(dir, name)); err != nil {
			t.Skipf("this system does not let the test make a link: %v", err)
		}
	}
	before, far := tree(t, dir), tree(t, outside)

	in := scanAll(t, dir)
	var listed []string
	for _, f := range in.Files {
		rel, _ := filepath.Rel(dir, filepath.Join(f.Dir, f.Name))
		listed = append(listed, rel)
	}
	sort.Strings(listed)
	want := []string{"folder", filepath.Join("folder", "inside.txt"), "link.txt", "nowhere", "target.txt", "to-far-away", "to-far.txt", "to-folder"}
	if !slices.Equal(listed, want) {
		t.Fatalf("the scan lists %q\nwant           %q", listed, want)
	}

	plan := mustCompile(t, actions(`  - {type: add_prefix, text: x_}`)).Preview(in)
	if got := errorsOf(plan); got != "" {
		t.Fatalf("the preview: %s", got)
	}
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
	if !report.OK() || report.Renamed != len(want) {
		t.Fatalf("apply: %+v", report)
	}
	after := []string{
		`"x_folder"/`, fmt.Sprintf("%+q=folder/inside.txt", filepath.Join("x_folder", "x_inside.txt")),
		`"x_link.txt"->target.txt`, `"x_nowhere"->not-there.txt`, `"x_target.txt"=target.txt`,
		`"x_to-far-away"->` + filepath.Join(outside, "away"), `"x_to-far.txt"->` + filepath.Join(outside, "far.txt"), `"x_to-folder"->folder`,
	}
	sort.Strings(after)
	if got := tree(t, dir); !slices.Equal(got, after) {
		t.Errorf("after the rename:\n got  %s\n want %s", got, after)
	}
	if got := tree(t, outside); !slices.Equal(got, far) {
		t.Errorf("the folder the links point to was changed: %s", got)
	}
	if undo := Undo(context.Background(), report.Journal, ApplyOptions{}); !undo.OK() {
		t.Fatalf("undo: %+v", undo)
	}
	if got := tree(t, dir); !slices.Equal(got, before) {
		t.Errorf("after undo:\n got  %s\n want %s", got, before)
	}
}

// One chain for each action, on names of the kind people have. The table
// must name every action: a new one fails this test until it has a line.
var chainOfEveryAction = map[string]string{
	"replace":           `{type: replace, find: IMG, with: PIC}`,
	"regex":             `{type: regex, pattern: '(\d+)', with: "[$1]"}`,
	"add_prefix":        `{type: add_prefix, text: "x_"}`,
	"add_suffix":        `{type: add_suffix, text: "_y"}`,
	"insert":            `{type: insert, text: "-", at: 2}`,
	"remove":            `{type: remove, text: " (copy)"}`,
	"remove_prefix":     `{type: remove_prefix, text: "IMG_"}`,
	"remove_suffix":     `{type: remove_suffix, text: " (copy)"}`,
	"remove_chars":      `{type: remove_chars, count: 2}`,
	"case":              `{type: case, to: upper}`,
	"strip":             `{type: strip, class: digits}`,
	"clean":             `{type: clean, collapse_spaces: true, separators_to_spaces: true}`,
	"crop":              `{type: crop, after: " ("}`,
	"move_part":         `{type: move_part, find: "IMG_", to: end}`,
	"swap":              `{type: swap, separator: " - "}`,
	"rearrange":         `{type: rearrange, to: "$-1 $1", split: " "}`,
	"truncate":          `{type: truncate, max: 6}`,
	"pad":               `{type: pad, width: 30, fill: "0"}`,
	"renumber":          `{type: renumber, add: 1}`,
	"replace_list":      `{type: replace_list, pairs: [[IMG, PIC], [notes, memo]]}`,
	"extension":         `{type: extension, mode: lower}`,
	"sanitize":          `{type: sanitize}`,
	"transliterate":     `{type: transliterate}`,
	"unicode_normalize": `{type: unicode_normalize, form: nfd}`,
	"decode":            `{type: decode}`,
	"reformat_date":     `{type: reformat_date, to: "DD.MM.YYYY"}`,
	"numbering":         `{type: numbering}`,
	"random":            `{type: random, seed: 1}`,
	"add_date":          `{type: add_date, format: "YYYY-MM-DD"}`,
	"add_folder_name":   `{type: add_folder_name}`,
	"template":          `{type: template, text: "{counter:3}_{name}"}`,
	"names_from_list":   `{type: names_from_list, file: LIST}`,
	"rename_pairs":      `{type: rename_pairs, pairs: [["what?.txt", "why.txt"], ["Old Photos (copy)", "Photos"]]}`,
}

// Every action, from the reading of a real folder to Undo: the folder
// holds exactly the names the preview promised, each file is still the
// file it was, and Undo gives every name back byte for byte.
func TestEveryActionRenamesRealFiles(t *testing.T) {
	for _, info := range Actions() {
		if info.Type == "set_tag" {
			continue // it renames nothing: TestARunThatWritesTags runs it on real songs
		}
		if _, ok := chainOfEveryAction[info.Type]; !ok {
			t.Errorf("%s has no chain in chainOfEveryAction", info.Type)
		}
	}
	// Windows has no file with a ? in its name. There the file is made
	// without it, and sanitize, left with no name to mend, is not run.
	odd := "what?.txt"
	if runtime.GOOS == "windows" {
		odd = "what.txt"
	}
	names := []string{"IMG_0042 (copy).JPG", "R\u00e9sum\u00e9 2024-03-15.pdf", "my  notes_final.v2.txt", "Track 07 - Song%20Name.mp3", odd, "Old Photos (copy)/"}
	for kind, step := range chainOfEveryAction {
		t.Run(kind, func(t *testing.T) {
			if _, ok := Lookup(kind); !ok {
				t.Fatalf("there is no action called %s", kind)
			}
			if kind == "sanitize" && runtime.GOOS == "windows" {
				t.Skip("Windows holds no name that this action would change")
			}
			dir := filepath.Join(t.TempDir(), "Trip 2024")
			plant(t, dir, names...)
			plant(t, dir, "Old Photos (copy)/inner")
			list := filepath.Join(t.TempDir(), "names.txt")
			must(t, os.WriteFile(list, []byte("one\ntwo\nthree\nfour\nfive\nsix\n"), 0o644))
			before := tree(t, dir)

			in, ps := Scan(context.Background(), ScanOptions{In: []string{dir}})
			if len(ps) > 0 || len(in.Files) != len(names) {
				t.Fatalf("scan: %v, %d items", ps, len(in.Files))
			}
			line := strings.NewReplacer("LIST", inYAML(list), "what?.txt", odd).Replace(step)
			plan := mustCompile(t, actions("  - "+line)).Preview(in)
			if got := errorsOf(plan); got != "" {
				t.Fatalf("the preview: %s", got)
			}
			changed := 0
			was := map[string]string{} // new name → what the item held
			for _, it := range plan.Items {
				if it.Changed() {
					changed++
				}
				was[it.To] = it.From
			}
			if changed == 0 {
				t.Fatal("the chain changes no name: the test proves nothing")
			}
			report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
			if !report.OK() || report.Renamed != changed {
				t.Fatalf("apply: %+v, want %d renamed", report, changed)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != len(names) {
				t.Fatalf("the folder holds %d items, want %d: %v", len(entries), len(names), err)
			}
			for _, e := range entries {
				from, promised := was[e.Name()]
				if !promised {
					t.Errorf("the folder holds %+q, which the preview did not promise: %+v", e.Name(), plan.Items)
					continue
				}
				path := filepath.Join(dir, e.Name())
				if e.IsDir() {
					path = filepath.Join(path, "inner")
					from += "/inner"
				}
				if data, _ := os.ReadFile(path); string(data) != from {
					t.Errorf("%+q holds %q, want the file that was %q", e.Name(), data, from)
				}
			}
			if undo := Undo(context.Background(), report.Journal, ApplyOptions{}); !undo.OK() {
				t.Fatalf("undo: %+v", undo)
			}
			if got := tree(t, dir); !slices.Equal(got, before) {
				t.Errorf("after undo:\n got  %s\n want %s", got, before)
			}
		})
	}
}

// Thousands of files in one run. Every file takes the name the next one
// has, so each step must wait for the one after it; then a ring, where
// the last file takes the name of the first and one temporary name breaks
// the circle. Both are undone.
func TestALargeBatchOnDisk(t *testing.T) {
	const files = 5000
	if testing.Short() {
		t.Skip("makes 5,000 files")
	}
	dir := t.TempDir()
	for i := 1; i <= files; i++ {
		name := fmt.Sprintf("IMG_%05d.jpg", i)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(name), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	holds := func(name string) string {
		data, _ := os.ReadFile(filepath.Join(dir, name))
		return string(data)
	}
	count := func() int {
		entries, _ := os.ReadDir(dir)
		return len(entries)
	}
	start := time.Now()

	// IMG_00001 becomes IMG_00002, which is taken until IMG_00002 has moved on.
	plan := scanAndPreview(t, dir, `  - {type: renumber, add: 1}`)
	if got := errorsOf(plan); got != "" {
		t.Fatalf("the preview: %s", got)
	}
	history := t.TempDir()
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history})
	if !report.OK() || report.Renamed != files {
		t.Fatalf("apply: renamed %d, rolled back %v, %v", report.Renamed, report.RolledBack, report.Problems)
	}
	if count() != files || holds("IMG_00002.jpg") != "IMG_00001.jpg" || holds(fmt.Sprintf("IMG_%05d.jpg", files+1)) != fmt.Sprintf("IMG_%05d.jpg", files) {
		t.Fatalf("after the rename: %d files, IMG_00002.jpg holds %q", count(), holds("IMG_00002.jpg"))
	}
	if undo := Undo(context.Background(), report.Journal, ApplyOptions{}); !undo.OK() || undo.Renamed != files {
		t.Fatalf("undo: renamed %d, %v", undo.Renamed, undo.Problems)
	}
	if count() != files || holds("IMG_00001.jpg") != "IMG_00001.jpg" || holds(fmt.Sprintf("IMG_%05d.jpg", files)) != fmt.Sprintf("IMG_%05d.jpg", files) {
		t.Fatalf("after undo: %d files, IMG_00001.jpg holds %q", count(), holds("IMG_00001.jpg"))
	}

	// A ring of all of them.
	pairs := make([]string, 0, 2*files)
	for i := 1; i <= files; i++ {
		pairs = append(pairs, fmt.Sprintf("IMG_%05d.jpg", i), fmt.Sprintf("IMG_%05d.jpg", i%files+1))
	}
	ring := pairsChain(t, pairs...).Preview(scanFolder(t, dir))
	if got := errorsOf(ring); got != "" {
		t.Fatalf("the preview of the ring: %s", got)
	}
	report = Apply(context.Background(), &ring, ApplyOptions{JournalDir: history})
	if !report.OK() || report.Renamed != files {
		t.Fatalf("the ring: renamed %d, rolled back %v, %v", report.Renamed, report.RolledBack, report.Problems)
	}
	if count() != files || holds("IMG_00001.jpg") != fmt.Sprintf("IMG_%05d.jpg", files) || holds("IMG_00002.jpg") != "IMG_00001.jpg" {
		t.Fatalf("after the ring: %d files, IMG_00001.jpg holds %q", count(), holds("IMG_00001.jpg"))
	}
	if undo := Undo(context.Background(), report.Journal, ApplyOptions{}); !undo.OK() {
		t.Fatalf("undo of the ring: %v", undo.Problems)
	}
	if count() != files || holds("IMG_00001.jpg") != "IMG_00001.jpg" || holds("IMG_02500.jpg") != "IMG_02500.jpg" {
		t.Fatalf("after undo of the ring: %d files, IMG_00001.jpg holds %q", count(), holds("IMG_00001.jpg"))
	}
	if took := time.Since(start); took > time.Minute {
		t.Errorf("four runs over %d files took %v", files, took)
	}
}
