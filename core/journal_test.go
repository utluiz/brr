package core

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// crashed writes the journal of a run that the program did not survive:
// its steps, then the lines it got to write.
func crashed(t *testing.T, dir string, ops []Op, lines ...string) (journal, history string) {
	t.Helper()
	history = t.TempDir()
	journal = filepath.Join(history, "20260101-000000.000-1-000001.jsonl")
	var b strings.Builder
	fmt.Fprintf(&b, `{"brr_journal":1,"ops":%d}`+"\n", len(ops))
	for _, op := range ops {
		op.Dir = dir
		data, err := json.Marshal(journalLine{Op: &op})
		if err != nil {
			t.Fatal(err)
		}
		b.Write(data)
		b.WriteByte('\n')
	}
	b.WriteString(strings.Join(lines, "\n"))
	if err := os.WriteFile(journal, []byte(b.String()), 0o600); err != nil {
		t.Fatal(err)
	}
	return journal, history
}

func prefixOps(names ...string) []Op {
	ops := make([]Op, len(names))
	for i, name := range names {
		ops[i] = Op{From: name, To: "x" + name, Item: i}
	}
	return ops
}

// The journal says which step is about to run before the step runs, and
// by then it has confirmed the step before.
func TestJournalNotesAStepBeforeItRuns(t *testing.T) {
	dir, history := t.TempDir(), t.TempDir()
	touch(t, dir, "a", "b", "c")
	plan := scanAndPreview(t, dir, `  - {type: add_prefix, text: x}`)
	step := 0
	hook := func(from, to string) error {
		data, err := os.ReadFile(journalsIn(t, history)[0])
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(strings.TrimSpace(string(data)), "\n")
		if last, want := lines[len(lines)-1], fmt.Sprintf(`{"begin":%d}`, step); last != want {
			t.Errorf("step %d runs, and the journal ends with %s, want %s", step, last, want)
		}
		if before, want := lines[len(lines)-2], fmt.Sprintf(`{"done":%d}`, step-1); step > 0 && before != want {
			t.Errorf("step %d runs, and the line before its note is %s, want %s", step, before, want)
		}
		step++
		return renameNoReplace(from, to)
	}
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history, rename: hook})
	if !report.OK() || step != 3 {
		t.Fatalf("%d steps, %+v", step, report)
	}
	data, _ := os.ReadFile(report.Journal)
	if !strings.HasSuffix(string(data), `{"begin":2}`+"\n"+`{"done":2}`+"\n"+`{"finished":true}`+"\n") {
		t.Errorf("the journal of a finished run ends with:\n%s", data)
	}
}

// countSyncs counts how often a journal is pushed to the disk. fail, if
// not 0, makes that push fail.
func countSyncs(t *testing.T, every time.Duration, fail int) *int {
	t.Helper()
	savedEvery, savedSync := journalSyncEvery, syncFile
	t.Cleanup(func() { journalSyncEvery, syncFile = savedEvery, savedSync })
	count := 0
	journalSyncEvery = every
	syncFile = func(file *os.File) error {
		count++
		if count == fail {
			return errors.New("the disk is full")
		}
		return savedSync(file)
	}
	return &count
}

// A run pushes its journal to the disk before the first step and at the
// end, and in between whenever the last time is a second ago.
func TestJournalIsSyncedAsTheRunGoesOn(t *testing.T) {
	run := func(t *testing.T, every time.Duration) int {
		dir := t.TempDir()
		touch(t, dir, "a", "b", "c", "d")
		plan := scanAndPreview(t, dir, `  - {type: add_prefix, text: x}`)
		syncs := countSyncs(t, every, 0)
		if report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()}); !report.OK() {
			t.Fatal(report.Problems)
		}
		return *syncs
	}
	if got := run(t, time.Hour); got != 2 {
		t.Errorf("a short run synced %d times, want 2: before the first step and at the end", got)
	}
	if got := run(t, 0); got != 4+2 {
		t.Errorf("with the time always up, a run of 4 steps synced %d times, want 6", got)
	}
	// Undo records what it puts back the same way.
	dir, history := t.TempDir(), t.TempDir()
	touch(t, dir, "a", "b")
	plan := scanAndPreview(t, dir, `  - {type: add_prefix, text: x}`)
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history})
	syncs := countSyncs(t, time.Hour, 0)
	if undo := Undo(context.Background(), report.Journal, ApplyOptions{}); !undo.OK() || *syncs != 1 {
		t.Errorf("undo synced %d times, want 1, at the end: %+v", *syncs, undo)
	}
}

// A step whose note cannot be written does not run.
func TestRunStopsWhenTheJournalCannotBeWritten(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "a", "b", "c")
	plan := scanAndPreview(t, dir, `  - {type: add_prefix, text: x}`)
	countSyncs(t, 0, 3) // the note of the second step
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
	if codes(report.Problems) != "journal.failed@" || !report.RolledBack || report.Renamed != 0 {
		t.Errorf("report: %+v", report)
	}
	if got := listing(t, dir); got != "a=a b=b c=c" {
		t.Errorf("the folder after the run stopped: %s", got)
	}
}

// After a crash, Undo looks in the folder for every step that was noted
// and not confirmed, and for no other step.
func TestUndoAfterACrashChecksTheNotedSteps(t *testing.T) {
	cases := []struct {
		name  string
		files []string // the folder after the crash
		lines []string
		want  string
		count int
	}{
		{"the step under way happened", []string{"xa", "xb", "c"},
			[]string{`{"begin":0}`, `{"done":0}`, `{"begin":1}`}, "a=xa b=xb c=c", 2},
		{"the step under way did not happen", []string{"xa", "b", "c"},
			[]string{`{"begin":0}`, `{"done":0}`, `{"begin":1}`}, "a=xa b=b c=c", 1},
		{"the note itself was cut short", []string{"xa", "b", "c"},
			[]string{`{"begin":0}`, `{"done":0}`, `{"beg`}, "a=xa b=b c=c", 1},
		{"the first step was under way", []string{"xa", "b", "c"},
			[]string{`{"begin":0}`}, "a=xa b=b c=c", 1},
		{"two confirmations are missing", []string{"xa", "xb", "c"},
			[]string{`{"begin":0}`, `{"begin":1}`}, "a=xa b=xb c=c", 2},
		// xb belongs to someone else: b went away and xb appeared by other
		// hands. The journal has no note for the step, so it did not run.
		{"a step that was not noted is left alone", []string{"xa", "xb", "c"},
			[]string{`{"begin":0}`, `{"done":0}`}, "a=xa c=c xb=xb", 1},
		{"a step that failed is left alone", []string{"xa", "xb", "c"},
			[]string{`{"begin":0}`, `{"done":0}`, `{"begin":1}`, `{"failed":1,"error":"refused"}`}, "a=xa c=c xb=xb", 1},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			touch(t, dir, c.files...)
			journal, history := crashed(t, dir, prefixOps("a", "b", "c"), c.lines...)
			if got := LastJournal(history); got != journal {
				t.Errorf("LastJournal = %q: the run is not offered for undo", got)
			}
			report := Undo(context.Background(), journal, ApplyOptions{})
			if got := listing(t, dir); !report.OK() || report.Renamed != c.count || got != c.want {
				t.Errorf("after undo: %s\nwant:       %s\n%+v", got, c.want, report)
			}
			if LastJournal(history) != "" {
				t.Errorf("the run is still offered after its undo")
			}
			again := Undo(context.Background(), journal, ApplyOptions{})
			if got := listing(t, dir); codes(again.Problems) != "undo.nothing@" || got != c.want {
				t.Errorf("a second undo: %s, %+v", got, again)
			}
		})
	}
}

// A run that died in its first step is offered, and its undo, which finds
// nothing to put back, closes it.
func TestLastJournalOffersARunThatDidNotEnd(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "a", "b")
	journal, history := crashed(t, dir, prefixOps("a", "b"), `{"begin":0}`)
	if got := LastJournal(history); got != journal {
		t.Fatalf("LastJournal = %q, want the run that did not end", got)
	}
	report := Undo(context.Background(), journal, ApplyOptions{})
	if got := listing(t, dir); !report.OK() || len(report.Problems) != 0 || report.Renamed != 0 || got != "a=a b=b" {
		t.Errorf("undo: %+v, %s", report, got)
	}
	if got := LastJournal(history); got != "" {
		t.Errorf("LastJournal = %q after the undo", got)
	}
}

// A change of case finds the file under both names, so the two names
// existing proves nothing: the listing of the folder decides.
func TestUndoPutsBackAChangeOfCaseThatWasUnderWay(t *testing.T) {
	ops := []Op{{From: "photo.jpg", To: "Photo.JPG", SameFile: true}}
	for _, c := range []struct{ name, onDisk string }{{"it happened", "Photo.JPG"}, {"it did not happen", "photo.jpg"}} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			touch(t, dir, c.onDisk)
			journal, history := crashed(t, dir, ops, `{"begin":0}`)
			report := Undo(context.Background(), journal, ApplyOptions{})
			if got := listing(t, dir); !report.OK() || got != "photo.jpg="+c.onDisk {
				t.Errorf("after undo: %s, %+v", got, report)
			}
			if LastJournal(history) != "" {
				t.Errorf("the run is still offered after its undo")
			}
		})
	}
}

// A folder that cannot be read leaves the question open: Undo says so and
// keeps the run, to be undone once the folder is back.
func TestUndoSaysWhenItCannotLook(t *testing.T) {
	for _, op := range []Op{{From: "photo.jpg", To: "Photo.JPG", SameFile: true}, {From: "a", To: "xa"}} {
		journal, history := crashed(t, filepath.Join(t.TempDir(), "away"), []Op{op}, `{"begin":0}`)
		report := Undo(context.Background(), journal, ApplyOptions{})
		if codes(report.Problems) != "undo.unsure@" || report.Renamed != 0 {
			t.Errorf("%s: undo: %+v", op.From, report)
		}
		if LastJournal(history) != journal {
			t.Errorf("%s: the run is no longer offered", op.From)
		}
	}
}

func TestLastJournalUsesLiteralDirectory(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "a")
	plan := scanAndPreview(t, dir, `  - {type: add_prefix, text: x}`)
	history := filepath.Join(t.TempDir(), "[photos]")
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history})
	if !report.OK() || LastJournal(history) != report.Journal {
		t.Fatalf("cannot find journal: %+v", report)
	}
}
