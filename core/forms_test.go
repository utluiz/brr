package core

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"
)

// The same name in its two accent forms: é as one code point (NFC), and
// as e followed by a combining accent (NFD).
const (
	oneCodePoint  = "\u00e9.txt"
	twoCodePoints = "e\u0301.txt"
)

// formsFolder is a folder as NTFS or ext4 can have it, holding both forms
// of a name as two files, next to z.txt. batch says which of the three
// are offered for renaming; pairs are the renames.
func formsFolder(t *testing.T, caseSensitive bool, batch []string, pairs ...string) Plan {
	t.Helper()
	in := Input{Folders: map[string]Folder{"/d": {Names: []string{oneCodePoint, twoCodePoints, "z.txt"}, CaseSensitive: caseSensitive}}}
	for _, name := range batch {
		in.Files = append(in.Files, FileEntry{Dir: "/d", Name: name})
	}
	return exactChain(pairs...).Preview(in)
}

// exactChain renames by the stored spelling: the file named pairs[0],
// byte for byte, gets pairs[1], in the form it is written here. The
// actions compare names in one form and keep the form a name had (only
// unicode_normalize changes it), so no chain of theirs can tell the two
// files of formsFolder apart.
func exactChain(pairs ...string) *Chain {
	to := map[string]string{}
	for i := 0; i+1 < len(pairs); i += 2 {
		to[pairs[i]] = pairs[i+1]
	}
	step := compiledStep{target: TargetFull, run: func(text string, ctx *FileCtx) (string, error) {
		name, ok := to[ctx.Entry.Name]
		if !ok {
			return text, nil
		}
		ctx.form = formNFC
		if !norm.NFC.IsNormalString(name) {
			ctx.form = formNFD
		}
		return name, nil
	}}
	return &Chain{count: 1, steps: []compiledStep{step}, lastCounter: -1, namesUntil: -1}
}

// showSteps writes renames so that the two forms can be told apart.
func showSteps(ops ...Op) string {
	parts := make([]string, len(ops))
	for i, op := range ops {
		parts[i] = fmt.Sprintf("%+q to %+q", op.From, op.To)
		if op.SameFile {
			parts[i] += " (the file itself)"
		}
	}
	return strings.Join(parts, ", ")
}

// Two names that differ only in accent form are one name for the conflict
// checks, on every system and in every kind of folder.
func TestAccentFormsAreOneName(t *testing.T) {
	cases := []struct {
		name  string
		batch []string
		pairs []string
		want  string
	}{
		{"a new name that another file has in the other form",
			[]string{"z.txt"}, []string{"z.txt", oneCodePoint}, "0:name.exists:error"},
		{"a change of form, onto the file that has that form",
			[]string{oneCodePoint}, []string{oneCodePoint, twoCodePoints}, "0:name.exists:error"},
		{"one of the two files leaves, the other stays and keeps the name taken",
			[]string{oneCodePoint, "z.txt"}, []string{oneCodePoint, "x.txt", "z.txt", oneCodePoint}, "1:name.exists:error"},
		{"the other stays, as a file of the batch that keeps its name",
			[]string{oneCodePoint, twoCodePoints, "z.txt"}, []string{oneCodePoint, "x.txt", "z.txt", oneCodePoint}, "2:name.exists:error"},
		{"the two files swap their forms",
			[]string{oneCodePoint, twoCodePoints}, []string{oneCodePoint, twoCodePoints, twoCodePoints, oneCodePoint}, "0:name.duplicate:error 1:name.duplicate:error"},
		{"both files leave, and the name is free",
			[]string{oneCodePoint, twoCodePoints, "z.txt"}, []string{oneCodePoint, "x.txt", twoCodePoints, "y.txt", "z.txt", oneCodePoint}, ""},
		{"files that keep their names are not a conflict",
			[]string{oneCodePoint, twoCodePoints, "z.txt"}, []string{"z.txt", "y.txt"}, ""},
	}
	for _, c := range cases {
		for _, caseSensitive := range []bool{true, false} {
			t.Run(fmt.Sprintf("%s, case-sensitive=%v", c.name, caseSensitive), func(t *testing.T) {
				plan := formsFolder(t, caseSensitive, c.batch, c.pairs...)
				if got := issues(plan); got != c.want {
					t.Errorf("got  %q\nwant %q\n%+v", got, c.want, plan.Items)
				}
			})
		}
	}
}

// A rename that changes only the accent form is one step on the file
// itself, like a change of case: no temporary name, and the step says
// that the name it goes to may answer already.
func TestOrderTreatsAChangeOfFormLikeAChangeOfCase(t *testing.T) {
	for _, caseSensitive := range []bool{true, false} {
		in := Input{
			Files:   []FileEntry{{Dir: "/d", Name: twoCodePoints}, {Dir: "/d", Name: "photo.jpg"}},
			Folders: map[string]Folder{"/d": {Names: []string{twoCodePoints, "photo.jpg"}, CaseSensitive: caseSensitive}},
		}
		plan := exactChain(twoCodePoints, oneCodePoint, "photo.jpg", "Photo.jpg").Preview(in)
		if got := issues(plan); got != "" {
			t.Fatalf("case-sensitive=%v: %s", caseSensitive, got)
		}
		// Where case tells names apart, photo.jpg to Photo.jpg is a new name.
		want := showSteps(
			Op{From: twoCodePoints, To: oneCodePoint, SameFile: true},
			Op{From: "photo.jpg", To: "Photo.jpg", SameFile: !caseSensitive})
		if got := showSteps(Order(&plan)...); got != want {
			t.Errorf("case-sensitive=%v:\ngot  %s\nwant %s", caseSensitive, got, want)
		}
	}
}

// Where a folder holds both forms as two files, a file that takes the
// name must wait until both have left: each step finds its name free of
// either form.
func TestOrderWaitsForEveryFileThatHasTheName(t *testing.T) {
	plan := formsFolder(t, true, []string{"z.txt", oneCodePoint, twoCodePoints},
		"z.txt", oneCodePoint, oneCodePoint, "x.txt", twoCodePoints, "y.txt")
	if got := issues(plan); got != "" {
		t.Fatal(got)
	}
	folder := map[string]bool{oneCodePoint: true, twoCodePoints: true, "z.txt": true}
	for _, op := range Order(&plan) {
		if !folder[op.From] {
			t.Fatalf("step %s: the file is not in the folder", showSteps(op))
		}
		delete(folder, op.From)
		for name := range folder {
			if norm.NFC.String(name) == norm.NFC.String(op.To) {
				t.Fatalf("step %s: %+q still has that name", showSteps(op), name)
			}
		}
		folder[op.To] = true
	}
	if len(folder) != 3 || !folder[oneCodePoint] || !folder["x.txt"] || !folder["y.txt"] {
		t.Errorf("the folder ends as %v", folder)
	}
}

// In a real folder. APFS keeps a name in the form it was given, finds the
// file under either form, and so cannot hold both; a rename from one form
// to the other changes the stored spelling. Linux keeps the two apart.
// Either way the form changes in one step, and Undo brings the old one back.
func TestAChangeOfFormOnDisk(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, twoCodePoints, "b.txt")
	spelling := func() string { return fmt.Sprintf("%+q", strings.Fields(listing(t, dir))) }
	before := spelling()

	// b.txt cannot take the name in the other form.
	plan := pairsChain(t, "b.txt", oneCodePoint).Preview(scanFolder(t, dir))
	if got := issues(plan); got != "0:name.exists:error" {
		t.Errorf("b.txt to the other form of a name that is taken: %q", got)
	}

	plan = exactChain(twoCodePoints, oneCodePoint).Preview(scanFolder(t, dir))
	if got := issues(plan); got != "" {
		t.Fatalf("a change of form: %s", got)
	}
	if ops := Order(&plan); len(ops) != 1 || !ops[0].SameFile {
		t.Fatalf("steps: %s", showSteps(ops...))
	}
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
	want := fmt.Sprintf("%+q", []string{"b.txt=b.txt", oneCodePoint + "=" + twoCodePoints})
	if got := spelling(); !report.OK() || report.Renamed != 1 || got != want {
		t.Fatalf("after the rename: %s\nwant:             %s\n%+v", got, want, report)
	}
	undo := Undo(context.Background(), report.Journal, ApplyOptions{})
	if got := spelling(); !undo.OK() || got != before {
		t.Errorf("after undo: %s\nwant:       %s\n%+v", got, before, undo)
	}
}
