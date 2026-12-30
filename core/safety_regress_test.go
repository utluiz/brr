package core

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// pairsChain renames whole names by a list: old, new, old, new…
func pairsChain(t testing.TB, pairs ...string) *Chain {
	t.Helper()
	var list []Pair
	for i := 0; i+1 < len(pairs); i += 2 {
		list = append(list, Pair{pairs[i], pairs[i+1]})
	}
	chain, problems := Compile(&Protocol{Version: 1, Actions: []Step{NewStep(&RenamePairs{Pairs: list, Match: "whole", OnMiss: "keep"})}})
	if HasErrors(problems) {
		t.Fatalf("compile: %v", problems)
	}
	return chain
}

func scanFolder(t testing.TB, dir string) Input {
	t.Helper()
	in, ps := Scan(context.Background(), ScanOptions{In: []string{dir}})
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	return in
}

func denied(from, to string) error {
	return &os.LinkError{Op: "rename", Old: from, New: to, Err: os.ErrPermission}
}

// A rollback that could not put everything back leaves the run to Undo.
// Undo must reverse only what is still renamed: reversing a swap that the
// rollback already put back swaps the two files.
func TestUndoAfterAnUncleanRollback(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "ab", "ba", "c", "d")
	before := listing(t, dir)
	plan := pairsChain(t, "ab", "ba", "ba", "ab", "c", "c2", "d", "d2").Preview(scanFolder(t, dir))
	refusedOnce := false
	hook := func(from, to string) error {
		switch {
		case filepath.Base(from) == "d": // the run fails here
			return denied(from, to)
		case filepath.Base(from) == "c2" && !refusedOnce: // and c2 cannot be put back just now
			refusedOnce = true
			return denied(from, to)
		}
		return renameNoReplace(from, to)
	}
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir(), rename: hook})
	if report.OK() || report.RolledBack {
		t.Fatalf("apply: %+v", report)
	}
	if got := listing(t, dir); got != "ab=ab ba=ba c2=c d=d" {
		t.Fatalf("after the rollback: %s", got)
	}
	undo := Undo(context.Background(), report.Journal, ApplyOptions{})
	if got := listing(t, dir); !undo.OK() || got != before {
		t.Errorf("after undo: %s\nwant:       %s\n%+v", got, before, undo)
	}
}

// An Undo that fails part-way can be run again once the cause is fixed.
func TestUndoAgainAfterAFailedUndo(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "ab", "ba", "c")
	before := listing(t, dir)
	plan := pairsChain(t, "ab", "ba", "ba", "ab", "c", "c2").Preview(scanFolder(t, dir))
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
	if !report.OK() {
		t.Fatal(report)
	}
	touch(t, dir, "c") // someone takes the old name, so c2 cannot go back
	if first := Undo(context.Background(), report.Journal, ApplyOptions{}); first.OK() {
		t.Fatalf("first undo: %+v", first)
	}
	os.Remove(filepath.Join(dir, "c"))
	second := Undo(context.Background(), report.Journal, ApplyOptions{})
	if got := listing(t, dir); !second.OK() || got != before {
		t.Errorf("after the second undo: %s\nwant:                  %s\n%+v", got, before, second)
	}
	if third := Undo(context.Background(), report.Journal, ApplyOptions{}); codes(third.Problems) != "undo.nothing@" {
		t.Errorf("third undo: %+v", third)
	}
}

// The mark that a run was undone must survive a last line cut by a crash.
func TestUndoTwiceAfterACrashCutALine(t *testing.T) {
	dir, history := t.TempDir(), t.TempDir()
	must(t, os.WriteFile(filepath.Join(dir, "ab"), []byte("was ba"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "ba"), []byte("was ab"), 0o644))
	journal := filepath.Join(history, "20260101-000000.000-1.jsonl")
	lines := fmt.Sprintf(`{"brr_journal":1,"ops":3}
{"op":{"dir":%[1]q,"from":"ab","to":".brr-1.tmp","item":0}}
{"op":{"dir":%[1]q,"from":"ba","to":"ab","item":1}}
{"op":{"dir":%[1]q,"from":".brr-1.tmp","to":"ba","item":0}}
{"done":0}
{"done":1}
{"done":2}
{"fini`, dir)
	if err := os.WriteFile(journal, []byte(lines), 0o600); err != nil {
		t.Fatal(err)
	}
	if first := Undo(context.Background(), journal, ApplyOptions{}); !first.OK() || listing(t, dir) != "ab=was ab ba=was ba" {
		t.Fatalf("first undo: %+v, %s", first, listing(t, dir))
	}
	if LastJournal(history) != "" {
		t.Errorf("an undone run is still offered for undo")
	}
	second := Undo(context.Background(), journal, ApplyOptions{})
	if got := listing(t, dir); codes(second.Problems) != "undo.nothing@" || got != "ab=was ab ba=was ba" {
		t.Errorf("second undo: %+v, %s", second, got)
	}
}

// A step with a "failed" line did not happen, whatever the folder looks like.
func TestUndoLeavesAFailedStepAlone(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "a", "b")
	plan := scanAndPreview(t, dir, `  - {type: add_prefix, text: x}`)
	os.Remove(filepath.Join(dir, "b")) // after the preview, b goes and someone else's xb appears
	must(t, os.WriteFile(filepath.Join(dir, "xb"), []byte("not ours"), 0o644))
	hook := func(from, to string) error {
		if filepath.Base(from) == "xa" { // the rollback cannot put a back
			return denied(from, to)
		}
		return renameNoReplace(from, to)
	}
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir(), rename: hook})
	if report.OK() || report.RolledBack {
		t.Fatalf("apply: %+v", report)
	}
	Undo(context.Background(), report.Journal, ApplyOptions{})
	if got := listing(t, dir); got != "a=a xb=not ours" {
		t.Errorf("after undo: %s", got)
	}
}

func TestUndoRefusesADamagedJournal(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "xa", "xb", "xc")
	journal := filepath.Join(t.TempDir(), "damaged.jsonl")
	lines := fmt.Sprintf(`{"brr_journal":1,"ops":3}
{"op":{"dir":%[1]q,"from":"a","to":"xa","item":0}}
{"op":{"dir":%[1]q,"from":"b","to":"xb","ite#
{"op":{"dir":%[1]q,"from":"c","to":"xc","item":2}}
{"done":0}
{"done":1}
{"done":2}
{"finished":true}
`, dir)
	must(t, os.WriteFile(journal, []byte(lines), 0o600))
	report := Undo(context.Background(), journal, ApplyOptions{})
	if report.OK() || listing(t, dir) != "xa=xa xb=xb xc=xc" {
		t.Errorf("a journal with a step missing was used: %+v, %s", report, listing(t, dir))
	}
}

func TestUndoCountsFilesNotSteps(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "ab", "ba")
	plan := pairsChain(t, "ab", "ba", "ba", "ab").Preview(scanFolder(t, dir))
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
	if undo := Undo(context.Background(), report.Journal, ApplyOptions{}); undo.Renamed != 2 {
		t.Errorf("undo of a swap of 2 files reports %d", undo.Renamed)
	}
}

// The Turkish dotless i has no case partner on APFS; the probe must not
// take that for a folder that tells case apart.
func TestCaseProbeWithTurkishNames(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "1 k\u0131rm\u0131z\u0131.txt", "a.txt", "b.txt")
	in := scanFolder(t, dir)
	_, err := os.Lstat(filepath.Join(dir, "A.TXT"))
	if insensitive := err == nil; in.Folders[dir].CaseSensitive == insensitive {
		t.Errorf("CaseSensitive = %v on a volume where A.TXT finds a.txt: %v", in.Folders[dir].CaseSensitive, insensitive)
	}
	if err != nil {
		return // a case-sensitive volume: nothing more to check
	}
	plan := pairsChain(t, "b.txt", "A.txt").Preview(in)
	if got := issues(plan); got != "2:name.exists:error" {
		t.Errorf("b.txt → A.txt next to a.txt: %q", got)
	}
}

func TestOrderDoesTheRootLast(t *testing.T) {
	for _, c := range [][2]string{{"/", "/a"}, {`C:\`, `C:\photos`}, {`\\server\share\`, `\\server\share\photos`}} {
		plan := Plan{Items: []PlanItem{
			{Dir: c[0], From: "photos", To: "pictures", IsDir: true},
			{Dir: c[1], From: "f", To: "g"},
		}}
		if ops := Order(&plan); ops[0].Dir != c[1] {
			t.Errorf("%s is renamed in before %s", c[0], c[1])
		}
	}
}

// A temporary file left by a crashed run must not block the next swap.
func TestSwapNextToALeftoverTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "ab", "ba", ".brr-1.tmp")
	plan := pairsChain(t, "ab", "ba", "ba", "ab").Preview(scanFolder(t, dir))
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
	if got := listing(t, dir); !report.OK() || got != ".brr-1.tmp=.brr-1.tmp ab=ba ba=ab" {
		t.Errorf("%s\n%+v", got, report.Problems)
	}
}

func TestJournalsStartedTogether(t *testing.T) {
	history := t.TempDir()
	var wg sync.WaitGroup
	var mu sync.Mutex
	failed := 0
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			j, err := createJournal(history, []Op{{Dir: "/d", From: "a", To: "b"}})
			if err != nil {
				mu.Lock()
				failed++
				mu.Unlock()
				return
			}
			j.close()
		}()
	}
	wg.Wait()
	if failed > 0 {
		t.Errorf("%d of 32 journals could not be created", failed)
	}
}

func TestLastJournalAfterTheClockGoesBack(t *testing.T) {
	history := t.TempDir()
	saved := time.Local
	defer func() { time.Local = saved }()
	run := func(zone *time.Location, name string) string {
		time.Local = zone
		dir := t.TempDir()
		touch(t, dir, name)
		plan := pairsChain(t, name, name+"2").Preview(scanFolder(t, dir))
		report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history})
		if !report.OK() {
			t.Fatal(report)
		}
		return report.Journal
	}
	run(time.FixedZone("summer", 2*3600), "first")
	time.Sleep(5 * time.Millisecond)
	second := run(time.FixedZone("winter", 1*3600), "second")
	if got := LastJournal(history); got != second {
		t.Errorf("LastJournal = %s, want the later run %s", filepath.Base(got), filepath.Base(second))
	}
}

// A path typed in another case finds the file where case is ignored. The
// item must still carry the name the folder has.
func TestScanSpellsATypedPathAsOnDisk(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "Photo.JPG")
	typed := filepath.Join(dir, "photo.jpg")
	if _, err := os.Lstat(typed); err != nil {
		t.Skip("this volume tells case apart")
	}
	in, ps := Scan(context.Background(), ScanOptions{Paths: []string{typed, filepath.Join(dir, "PHOTO.jpg")}})
	if len(ps) > 0 || len(in.Files) != 1 || in.Files[0].Name != "Photo.JPG" {
		var got []string
		for _, f := range in.Files {
			got = append(got, f.Name)
		}
		t.Errorf("files: %s, want Photo.JPG once; problems %v", strings.Join(got, " "), ps)
	}
}

// Cherokee is the one script whose capitals x/text folds the wrong way.
func TestCherokeeCaseIsOneName(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "\u13a0.txt", "b.txt") // Ꭰ.txt
	in := scanFolder(t, dir)
	plan := pairsChain(t, "b.txt", "\uab70.txt").Preview(in) // ꭰ.txt: the same name in lower case
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
	if issues(plan) == "" && !report.OK() {
		t.Errorf("the plan is clean but the run fails: %v", report.Problems)
	}
}
