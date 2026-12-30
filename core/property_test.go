package core

import (
	"context"
	"flag"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"
)

// The property test: random renames of random names in a real folder.
//   - The plan reports a collision exactly when the renames cannot all be
//     done on this volume (an oracle tries them through temporary names).
//   - A clean plan applies to exactly the expected names and contents.
//   - Undo, and the rollback of a run made to fail part-way, restore the
//     exact listing: names byte for byte, and contents.
//
// More runs: go test ./core/ -run TestApplyUndoProperty -args -prop.runs=5000 -prop.seed=1
var (
	propRuns  = flag.Int("prop.runs", 300, "iterations of the property test")
	propSeed  = flag.Int64("prop.seed", 1, "first seed")
	propNasty = flag.Bool("prop.nasty", true, "include Turkish i and names like the engine's temporary files")
)

var atoms = []string{"a", "A", "b", "B", "c", "\u00e9", "e\u0301", "\u00c9", "E\u0301", "\u00df", "ss", "SS", "1", "10", "01", " ", "_", "-", "\u65e5", "i", "I", "\u01c5", "\u01c6", "\u00e5", "\u212b", "\uff21"}
var nastyAtoms = []string{"\u0131", "\u0130", "\u13a0", "\uab70", ".brr-1.tmp", ".brr-2.tmp"}
var exts = []string{"", "", ".txt", ".TXT", ".Txt", ".a", ".tar.gz", "."}

func randName(r *rand.Rand, nasty bool) string {
	pool := atoms
	if nasty {
		pool = append(append([]string{}, atoms...), nastyAtoms...)
	}
	n := 1 + r.Intn(3)
	var b strings.Builder
	if r.Intn(12) == 0 {
		b.WriteString(".")
	}
	for i := 0; i < n; i++ {
		b.WriteString(pool[r.Intn(len(pool))])
	}
	b.WriteString(exts[r.Intn(len(exts))])
	name := b.String()
	if name == "." || name == ".." || strings.TrimSpace(name) == "" {
		return "z"
	}
	return name
}

// variant returns another spelling of a name: case or Unicode form.
func variant(r *rand.Rand, name string) string {
	switch r.Intn(6) {
	case 0:
		return strings.ToUpper(name)
	case 1:
		return strings.ToLower(name)
	case 2:
		return swapCase(name)
	case 3:
		return normForm(name, true)
	case 4:
		return normForm(name, false)
	}
	return cases.Title(language.Und, cases.NoLower).String(name)
}

func normForm(s string, nfd bool) string {
	chain, _ := Compile(&Protocol{Version: 1, Actions: []Step{{Enabled: true, Target: TargetFull, Action: &UnicodeNormalize{Form: map[bool]string{true: "nfd", false: "nfc"}[nfd]}}}})
	if chain == nil {
		return s
	}
	e := FileEntry{Dir: "/d", Name: s, IsDir: true}
	out, _ := chain.rename(newFileCtx(&e, 0, 1, newRunState()))
	return out
}

// snapshot lists a folder as "name"=id, byte-exact, sorted.
func snapshot(t testing.TB, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range entries {
		var data []byte
		if e.IsDir() {
			data, _ = os.ReadFile(filepath.Join(dir, e.Name(), "inner"))
			data = append([]byte("D"), data...)
		} else {
			data, _ = os.ReadFile(filepath.Join(dir, e.Name()))
		}
		out = append(out, fmt.Sprintf("%+q=%s", e.Name(), data))
	}
	sort.Strings(out)
	return out
}

type made struct {
	name  string // as on disk
	isDir bool
	id    string
}

// noCompanion is called before a file of the test is made, and returns
// what to call after. On FAT and exFAT macOS can put a second file, ._name,
// next to a new one, to hold the attributes those volumes have no place
// for. It is not a file of the test, so it goes. Elsewhere there is none,
// and nothing happens.
func noCompanion(dir, name string) func() {
	companion := filepath.Join(dir, "._"+name)
	if _, err := os.Lstat(companion); err == nil {
		return func() {} // the test made that one itself
	}
	return func() { os.Remove(companion) }
}

func makeFiles(t testing.TB, r *rand.Rand, dir string, nasty bool) []made {
	n := 1 + r.Intn(8)
	for i := 0; i < n; i++ {
		name := randName(r, nasty)
		if runtime.GOOS == "windows" {
			// Windows drops the dots and spaces that end a name as it makes
			// the file. The file is made under the name it will have, so
			// that the path written here is the path of the file.
			if name = strings.TrimRight(name, ". "); name == "" {
				continue
			}
		}
		path := filepath.Join(dir, name)
		if _, err := os.Lstat(path); err == nil {
			continue
		}
		id := fmt.Sprintf("#%d", i)
		alone := noCompanion(dir, name)
		if r.Intn(6) == 0 {
			if os.Mkdir(path, 0o755) == nil {
				must(t, os.WriteFile(filepath.Join(path, "inner"), []byte(id), 0o644))
				alone()
			}
			continue
		}
		f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			continue // a name this volume refuses: the run goes on without it
		}
		_, err = f.WriteString(id)
		must(t, err)
		f.Close()
		alone()
	}
	entries, _ := os.ReadDir(dir)
	var out []made
	for _, e := range entries {
		m := made{name: e.Name(), isDir: e.IsDir()}
		if m.isDir {
			data, _ := os.ReadFile(filepath.Join(dir, m.name, "inner"))
			m.id = "D" + string(data)
		} else {
			data, _ := os.ReadFile(filepath.Join(dir, m.name))
			m.id = string(data)
		}
		out = append(out, m)
	}
	return out
}

// oracle: can the mapping be carried out at all on this volume? It moves
// every changed file aside first, then to its target without replacing.
// Its folder is made in base, on the volume of the files it stands for.
func oracle(t testing.TB, base string, files []made, target map[string]string) (ok bool, result []string) {
	dir, err := os.MkdirTemp(base, "oracle")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	for _, m := range files {
		path := filepath.Join(dir, m.name)
		alone := noCompanion(dir, m.name)
		if m.isDir {
			must(t, os.Mkdir(path, 0o755))
			must(t, os.WriteFile(filepath.Join(path, "inner"), []byte(strings.TrimPrefix(m.id, "D")), 0o644))
		} else {
			must(t, os.WriteFile(path, []byte(m.id), 0o644))
		}
		alone()
	}
	type move struct{ temp, to string }
	var moves []move
	i := 0
	for _, m := range files {
		to, changed := target[m.name]
		if !changed || to == m.name {
			continue
		}
		temp := fmt.Sprintf("\u2603oracle-%d", i)
		i++
		if err := renameNoReplace(filepath.Join(dir, m.name), filepath.Join(dir, temp)); err != nil {
			t.Fatalf("oracle: %v", err)
		}
		moves = append(moves, move{temp, to})
	}
	ok = true
	for _, mv := range moves {
		if err := renameNoReplace(filepath.Join(dir, mv.temp), filepath.Join(dir, mv.to)); err != nil {
			ok = false
		}
	}
	return ok, snapshot(t, dir)
}

// heldApart reports whether two of the names, on disk or asked for, are
// one name to the engine and two to the volume. The volume is asked, with
// apart, since no rule tells: NTFS ignores case and still holds the
// angstrom sign (U+212B) and the letter Å (U+00C5) as two names, which
// are one letter in either Unicode form and in either case.
func heldApart(files []made, target map[string]string, caseSensitive bool, apart func(a, b string) bool) bool {
	key := nameKeys(map[string]Folder{"": {CaseSensitive: caseSensitive}})
	seen := map[string][]string{}
	twin := func(name string) bool {
		k := key("", name)
		for _, other := range seen[k] {
			if other != name && apart(other, name) {
				return true
			}
		}
		seen[k] = append(seen[k], name)
		return false
	}
	for _, f := range files {
		if twin(f.name) {
			return true
		}
	}
	for _, to := range target {
		if twin(to) {
			return true
		}
	}
	return false
}

func collisionCodes(ps []Problem) (collisions, other []string) {
	for _, p := range ps {
		if p.Severity != SeverityError {
			continue
		}
		if p.Code == "name.duplicate" || p.Code == "name.exists" {
			collisions = append(collisions, p.Code)
		} else {
			other = append(other, p.Code)
		}
	}
	return
}

func TestApplyUndoProperty(t *testing.T) {
	applyUndoProperty(t, "", *propRuns)
}

// applyUndoProperty is the property test, with its folders made in base:
// "" is the temporary folder, and the volumes test gives a folder on each
// kind of disk. The journals stay on the local disk.
func applyUndoProperty(t *testing.T, base string, runs int) {
	stats := map[string]int{}
	// apart asks the volume whether it holds two names as two files: it
	// makes a file under the first and looks for it under the second.
	apart := func(a, b string) bool {
		probe, err := os.MkdirTemp(base, "probe")
		if err != nil {
			t.Fatal(err)
		}
		defer os.RemoveAll(probe)
		if os.WriteFile(filepath.Join(probe, a), nil, 0o644) != nil {
			return false // a name this volume refuses: nothing is known
		}
		_, err = os.Lstat(filepath.Join(probe, b))
		return err != nil
	}
	// Cherokee has capitals and small letters only since 2015. A file
	// system older than that holds Ꭰ and ꭰ as two names even where it
	// ignores case; the engine takes them for one, which is stricter than
	// such a volume and renames nothing.
	cherokeeApart := apart("\u13a0", "\uab70")
	// The file systems of Linux, and NTFS, hold é written as one code
	// point and as two under two names. The engine takes them for one name
	// on every system (see nameKeys), which is stricter than such a volume.
	formsApart := apart("e\u0301", "\u00e9")
	for run := 0; run < runs; run++ {
		seed := *propSeed + int64(run)
		r := rand.New(rand.NewSource(seed))
		dir, err := os.MkdirTemp(base, "prop")
		if err != nil {
			t.Fatal(err)
		}
		hist, _ := os.MkdirTemp("", "hist")
		func() {
			defer os.RemoveAll(dir)
			defer os.RemoveAll(hist)
			files := makeFiles(t, r, dir, *propNasty)
			before := snapshot(t, dir)
			in, ps := Scan(context.Background(), ScanOptions{In: []string{dir}, Select: &Select{Hidden: true}})
			if len(ps) > 0 || len(in.Files) != len(files) {
				t.Fatalf("seed %d: scan: %v, %d files of %d", seed, ps, len(in.Files), len(files))
			}
			if r.Intn(3) == 0 {
				in.Selected = make([]bool, len(in.Files))
				for i := range in.Selected {
					in.Selected[i] = r.Intn(3) != 0
				}
			}
			// Choose targets.
			target := map[string]string{}
			var pairs []string
			for i, f := range in.Files {
				if in.Selected != nil && !in.Selected[i] {
					continue
				}
				var to string
				switch r.Intn(10) {
				case 0, 1:
					continue // keeps its name
				case 2, 3, 4:
					to = files[r.Intn(len(files))].name // someone's name: swaps, cycles, collisions
				case 5:
					to = variant(r, f.Name) // case or form only
				case 6:
					to = variant(r, files[r.Intn(len(files))].name)
				default:
					to = randName(r, *propNasty)
				}
				// A list does not change the Unicode form a name is stored
				// in: only unicode_normalize does.
				to = written(f.Name, to, formOwn)
				if to == f.Name || to == "" || to == "." || to == ".." {
					continue
				}
				target[f.Name] = to
				pairs = append(pairs, f.Name, to)
			}
			if len(pairs) == 0 {
				stats["empty"]++
				return
			}
			plan := pairsChain(t, pairs...).Preview(in)
			describe := func() string {
				return fmt.Sprintf("seed %d\n files: %+v\n selected: %v\n pairs: %+q\n caseSensitive: %v\n plan problems: %v\n ops: %+v",
					seed, files, in.Selected, pairs, in.Folders[dir].CaseSensitive, plan.Problems(), Order(&plan))
			}
			// Unselected and untargeted files must keep their names in the plan.
			for i := range plan.Items {
				it := &plan.Items[i]
				want, changed := target[it.From]
				if !changed {
					want = it.From
				}
				if it.To != want {
					t.Fatalf("plan gives %+q -> %+q, want %+q\n%s", it.From, it.To, want, describe())
				}
			}
			oracleOK, wantAfter := oracle(t, base, files, target)
			collisions, other := collisionCodes(plan.Problems())
			if len(other) > 0 {
				stats["other-errors"]++
				return
			}
			switch {
			case oracleOK && len(collisions) > 0 && cherokeeApart && !in.Folders[dir].CaseSensitive && strings.ContainsAny(fmt.Sprint(files, pairs), "\u13a0\uab70"):
				stats["stricter-than-the-volume"]++
			case oracleOK && len(collisions) > 0 && formsApart && heldApart(files, target, in.Folders[dir].CaseSensitive, apart):
				stats["stricter-than-the-volume"]++
			case oracleOK && len(collisions) > 0:
				stats["FALSE-CONFLICT"]++
				t.Errorf("FALSE CONFLICT: the plan reports a collision, yet the renames can be done\n%s", describe())
			case !oracleOK && len(collisions) == 0:
				stats["MISSED-COLLISION"]++
				t.Errorf("MISSED COLLISION: the plan is clean, yet the renames cannot all be done\n%s", describe())
			}
			// A run that is made to fail part-way must put everything back.
			if len(collisions) == 0 && r.Intn(3) == 0 {
				ops := Order(&plan)
				failAt, calls := r.Intn(len(ops)), 0
				hook := func(from, to string) error {
					calls++
					if calls == failAt+1 {
						return &os.LinkError{Op: "rename", Old: from, New: to, Err: os.ErrPermission}
					}
					return renameNoReplace(from, to)
				}
				report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: hist, rename: hook})
				if got := snapshot(t, dir); !report.OK() && !equal(got, before) {
					t.Errorf("ROLLBACK DID NOT RESTORE (fail at step %d, report %+v)\n before %v\n after  %v\n%s", failAt, report, before, got, describe())
					return
				}
				if report.OK() {
					// the failing call was a same-file step, which does not go through the hook
					stats["inject-skipped"]++
					if u := Undo(context.Background(), report.Journal, ApplyOptions{}); !u.OK() {
						t.Errorf("undo after an unexpectedly good run: %+v\n%s", u, describe())
					}
					if got := snapshot(t, dir); !equal(got, before) {
						t.Errorf("after undo: %v\nwant %v\n%s", got, before, describe())
					}
					return
				}
				if !report.RolledBack {
					t.Errorf("failed run not marked rolled back: %+v\n%s", report, describe())
				}
				if LastJournal(hist) != "" {
					t.Errorf("a rolled back run is offered for undo\n%s", describe())
				}
				if u := Undo(context.Background(), report.Journal, ApplyOptions{}); codes(u.Problems) != "undo.nothing@" {
					t.Errorf("undo after rollback: %+v\n%s", u, describe())
				}
				if got := snapshot(t, dir); !equal(got, before) {
					t.Errorf("UNDO AFTER ROLLBACK CHANGED THE FOLDER\n before %v\n after  %v\n%s", before, got, describe())
				}
				stats["rollback-ok"]++
				return
			}
			report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: hist})
			after := snapshot(t, dir)
			if len(collisions) > 0 {
				if report.OK() || report.Journal != "" || !equal(after, before) {
					t.Errorf("APPLY RAN A PLAN WITH ERRORS: %+v\n%s", report, describe())
				}
				stats["refused"]++
				return
			}
			if !report.OK() {
				stats["apply-failed"]++
				if !equal(after, before) {
					t.Errorf("FAILED APPLY LEFT CHANGES: %+v\n before %v\n after  %v\n%s", report, before, after, describe())
				}
				if oracleOK {
					t.Errorf("APPLY FAILED ON A DOABLE PLAN: %+v\n%s", report.Problems, describe())
				}
				return
			}
			if !equal(after, wantAfter) {
				t.Errorf("WRONG RESULT\n got  %v\n want %v\n%s", after, wantAfter, describe())
				return
			}
			if report.Renamed != plan.Changes() {
				t.Errorf("renamed %d, plan changes %d", report.Renamed, plan.Changes())
			}
			if LastJournal(hist) != report.Journal {
				t.Errorf("LastJournal %q, want %q", LastJournal(hist), report.Journal)
			}
			undo := Undo(context.Background(), report.Journal, ApplyOptions{})
			if got := snapshot(t, dir); !undo.OK() || !equal(got, before) {
				t.Errorf("UNDO DID NOT RESTORE: %+v\n before %v\n after  %v\n%s", undo, before, got, describe())
				return
			}
			if LastJournal(hist) != "" {
				t.Errorf("an undone run is still offered")
			}
			stats["apply-undo-ok"]++
		}()
		if t.Failed() && stats["MISSED-COLLISION"]+stats["FALSE-CONFLICT"] > 8 {
			break
		}
	}
	t.Logf("stats: %v", stats)
}

func equal(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
