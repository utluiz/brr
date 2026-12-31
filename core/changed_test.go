package core

import (
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

// A file that another program replaced or edited after the preview is not
// the one that was previewed. The run stops before it starts: it names the
// file, renames nothing and leaves no journal. Once the folder is read
// again, the run goes through.
func TestARunStopsAtAFileThatChangedSinceThePreview(t *testing.T) {
	for what, change := range map[string]func(t *testing.T, path string){
		"another file in its place, longer": func(t *testing.T, path string) {
			must(t, os.Remove(path))
			must(t, os.WriteFile(path, []byte("something else, and longer than it was"), 0o644))
		},
		"another file in its place, as long and of another date": func(t *testing.T, path string) {
			was, err := os.Lstat(path)
			must(t, err)
			must(t, os.Remove(path))
			must(t, os.WriteFile(path, []byte("B.TXT"), 0o644))
			must(t, os.Chtimes(path, time.Time{}, was.ModTime().Add(-time.Minute)))
		},
		"another file in its place, as long and of the same date": func(t *testing.T, path string) {
			was, err := os.Lstat(path)
			must(t, err)
			if !fileID(was).known {
				t.Skip("this system gives a listed file no number to know it by")
			}
			must(t, os.Rename(path, path+".moved"))
			must(t, os.WriteFile(path, []byte("B.TXT"), 0o644))
			must(t, os.Chtimes(path, time.Time{}, was.ModTime()))
			t.Cleanup(func() { _ = os.Remove(path + ".moved") })
		},
		"edited where it is": func(t *testing.T, path string) {
			file, err := os.OpenFile(path, os.O_WRONLY|os.O_APPEND, 0)
			must(t, err)
			_, err = file.WriteString(" and more")
			must(t, errors.Join(err, file.Close()))
		},
		"a folder in its place": func(t *testing.T, path string) {
			must(t, os.Remove(path))
			must(t, os.Mkdir(path, 0o755))
		},
	} {
		t.Run(what, func(t *testing.T) {
			dir, history := t.TempDir(), t.TempDir()
			plant(t, dir, "a.txt", "b.txt", "sub/c.txt")
			chain := mustCompile(t, actions(`  - {type: add_prefix, text: x_}`))
			plan := chain.Preview(scanAll(t, dir))
			change(t, filepath.Join(dir, "b.txt"))
			found := tree(t, dir)

			report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history})
			if len(report.Problems) != 1 || report.Problems[0].Code != "file.changed" || report.Journal != "" || report.RolledBack || report.Renamed != 0 {
				t.Fatalf("the run: %+v", report)
			}
			if p := report.Problems[0]; p.Message != "b.txt changed since the list was made, so nothing was renamed" || plan.Items[p.File].From != "b.txt" {
				t.Errorf("the run says %q, of item %d", p.Message, p.File)
			}
			if got := tree(t, dir); !slices.Equal(got, found) {
				t.Errorf("the folder after a run that did not start:\n got  %s\n want %s", got, found)
			}
			if got := LastJournal(history); got != "" {
				t.Errorf("a run that did not start is offered for undo: %s", got)
			}

			plan = chain.Preview(scanAll(t, dir))
			if report = Apply(context.Background(), &plan, ApplyOptions{JournalDir: history}); !report.OK() || report.Renamed != len(plan.Items) {
				t.Fatalf("once the folder is read again: %+v", report)
			}
		})
	}
}

// What a run leaves to itself: a folder that got another file since the
// preview is the same folder, and is renamed; an item that is gone stops
// the run where its turn comes, as it always did.
func TestWhatTheCheckBeforeARunLetsThrough(t *testing.T) {
	chain := mustCompile(t, actions(`  - {type: add_prefix, text: x_}`))
	dir := t.TempDir()
	plant(t, dir, "a.txt", "sub/c.txt")
	plan := chain.Preview(scanAll(t, dir))
	plant(t, dir, "sub/later.txt")
	if report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()}); !report.OK() || report.Renamed != 3 {
		t.Fatalf("a folder with a new file in it: %+v", report)
	}
	if _, err := os.Lstat(filepath.Join(dir, "x_sub", "later.txt")); err != nil {
		t.Errorf("the file that came later: %v", err)
	}

	dir = t.TempDir()
	plant(t, dir, "a.txt", "b.txt")
	before := tree(t, dir)
	plan = chain.Preview(scanAll(t, dir))
	must(t, os.Remove(filepath.Join(dir, "b.txt")))
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
	if len(report.Problems) != 1 || report.Problems[0].Code != "rename.failed" || !report.RolledBack {
		t.Fatalf("a file that is gone: %+v", report)
	}
	if got := tree(t, dir); !slices.Equal(got, before[:1]) {
		t.Errorf("after the run was put back: %s", got)
	}
}

// infoOf stands in for what the disk says of an item.
type infoOf struct {
	name string
	size int64
	mode fs.FileMode
	at   time.Time
	id   fileIdentity
}

func (i infoOf) Name() string               { return i.name }
func (i infoOf) Size() int64                { return i.size }
func (i infoOf) Mode() fs.FileMode          { return i.mode }
func (i infoOf) ModTime() time.Time         { return i.at }
func (i infoOf) IsDir() bool                { return i.mode.IsDir() }
func (i infoOf) Sys() any                   { return nil }
func (i infoOf) Type() fs.FileMode          { return i.mode.Type() }
func (i infoOf) Info() (fs.FileInfo, error) { return i, nil }

// The check asks about an item by itself and, where that differs from
// what the preview saw, in the listing of its folder: a listing that lags
// behind the file, as on Windows, makes no file one that changed. It asks
// about the items of a run only, and reads a folder once.
func TestTheCheckBeforeARunAsksTheFolderToo(t *testing.T) {
	then := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	was := seen{known: true, size: 5, modTime: then}
	// The same, of an item that the disk knows by a number.
	numbered := was
	numbered.id = fileIdentity{known: true, number: 7}
	plan := Plan{Items: []PlanItem{
		{Dir: "d", From: "as-listed", To: "1", seen: was},
		{Dir: "d", From: "changed", To: "2", seen: was},
		{Dir: "d", From: "kept", To: "kept", seen: was},
		{Dir: "d", From: "unknown", To: "4"},
		{Dir: "d", From: "gone", To: "5", seen: was},
		{Dir: "e", From: "unlisted", To: "6", seen: was},
		{Dir: "d", From: "tagged", To: "tagged", Tags: []TagChange{{Field: "audio.title", To: "x"}}, seen: was},
		{Dir: "d", From: "folder", To: "8", IsDir: true, seen: seen{known: true, size: 64, modTime: then}},
		{Dir: "d", From: "now-a-link", To: "9", seen: was},
		{Dir: "d", From: "same", To: "10", seen: was},
		{Dir: "d", From: "another-number", To: "11", seen: numbered},
		{Dir: "d", From: "numbered-anew", To: "12", seen: numbered},
		{Dir: "d", From: "no-number", To: "13", seen: numbered},
	}}
	asked := 0
	newer := infoOf{size: 9, at: then.Add(time.Hour)}
	lstat := func(path string) (os.FileInfo, error) {
		switch filepath.Base(path) {
		case "gone":
			return nil, fs.ErrNotExist
		case "folder":
			return infoOf{size: 96, mode: fs.ModeDir | 0o755, at: then.Add(time.Hour)}, nil
		case "now-a-link":
			return infoOf{size: 5, mode: fs.ModeSymlink, at: then}, nil
		case "same":
			return infoOf{size: 5, at: then.In(time.FixedZone("elsewhere", 3600))}, nil
		case "another-number": // as long and of the same date, and another item
			return infoOf{size: 5, at: then, id: fileIdentity{known: true, number: 8}}, nil
		case "numbered-anew": // a disk that gives an item another number each time it is asked
			asked++
			return infoOf{size: 5, at: then, id: fileIdentity{known: true, number: uint64(100 + asked)}}, nil
		case "no-number":
			return infoOf{size: 5, at: then}, nil
		}
		return newer, nil
	}
	lists := map[string]int{}
	list := func(dir string) ([]os.DirEntry, error) {
		if lists[dir]++; dir != "d" {
			return nil, fs.ErrPermission
		}
		return []os.DirEntry{
			infoOf{name: "as-listed", size: 5, at: then},
			infoOf{name: "changed", size: 9, at: then.Add(time.Hour)},
			infoOf{name: "tagged", size: 5, at: then.Add(time.Second)},
			infoOf{name: "now-a-link", size: 5, mode: fs.ModeSymlink, at: then},
		}, nil
	}
	var names []string
	changed, _ := disk{lstat: lstat, list: list, id: func(info os.FileInfo) fileIdentity { return info.(infoOf).id }}.changedSince(&plan)
	for _, i := range changed {
		names = append(names, plan.Items[i].From)
	}
	if want := []string{"changed", "unlisted", "tagged", "now-a-link", "another-number"}; !slices.Equal(names, want) {
		t.Errorf("the items that changed: %v, want %v", names, want)
	}
	if lists["d"] != 1 || lists["e"] != 1 {
		t.Errorf("the folders were read %v times", lists)
	}
}

// A run looks at each file once more, right before its own step: one that
// another program replaced while the run was under way is not renamed.
// The run stops there, says so, and puts back the names it had changed.
func TestARunLooksAtEachFileBeforeItsStep(t *testing.T) {
	dir, history := t.TempDir(), t.TempDir()
	plant(t, dir, "a.txt", "b.txt")
	plan := mustCompile(t, actions(`  - {type: add_prefix, text: x_}`)).Preview(scanAll(t, dir))
	var replaced string
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history, Progress: func(done, total int) {
		if done != 1 {
			return
		}
		// The first step is done: the other file is taken away, and another put under its name.
		replaced = "b.txt"
		if _, err := os.Lstat(filepath.Join(dir, "a.txt")); err == nil {
			replaced = "a.txt"
		}
		must(t, os.Rename(filepath.Join(dir, replaced), filepath.Join(dir, "moved")))
		must(t, os.WriteFile(filepath.Join(dir, replaced), []byte("another file"), 0o644))
	}})
	if len(report.Problems) != 1 || report.Problems[0].Code != "rename.failed" || !report.RolledBack || report.Renamed != 0 {
		t.Fatalf("the run: %+v", report)
	}
	if got, want := report.Problems[0].Message, "Cannot rename "+replaced+" to x_"+replaced+": another program changed the file meanwhile"; got != want {
		t.Errorf("the run says %q, want %q", got, want)
	}
	kept := map[string]string{"a.txt": "b.txt", "b.txt": "a.txt"}[replaced]
	want := []string{fmt.Sprintf("%+q=%s", kept, kept), fmt.Sprintf("%+q=another file", replaced), fmt.Sprintf("%+q=%s", "moved", replaced)}
	slices.Sort(want)
	if got := tree(t, dir); !slices.Equal(got, want) {
		t.Errorf("the folder after the run:\n got  %s\n want %s", got, want)
	}
	if got := LastJournal(history); got != "" {
		t.Errorf("a run that was put back is offered for undo: %s", got)
	}
}

// The look at an item before its step: it is the item that the run saw
// before when it is of the same kind, the same item where the disk says
// which it is, and, unless it is a folder, as long and of the same date.
func TestTheLookAtAnItemBeforeItsStep(t *testing.T) {
	then := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	file := infoOf{size: 5, at: then, id: fileIdentity{known: true, number: 7}}
	folder := infoOf{size: 64, mode: fs.ModeDir | 0o755, at: then, id: fileIdentity{known: true, number: 9}}
	for _, c := range []struct {
		what string
		was  os.FileInfo
		now  os.FileInfo
		want bool
	}{
		{"as it was", file, file, true},
		{"longer", file, infoOf{size: 6, at: then, id: file.id}, false},
		{"of another date", file, infoOf{size: 5, at: then.Add(time.Second), id: file.id}, false},
		{"another file, as long and of the same date", file, infoOf{size: 5, at: then, id: fileIdentity{known: true, number: 8}}, false},
		{"a file of the same number on another disk", file, infoOf{size: 5, at: then, id: fileIdentity{known: true, disk: 1, number: 7}}, false},
		{"a file on a disk that says no number", file, infoOf{size: 5, at: then}, true},
		{"a folder in its place", file, folder, false},
		{"a link in its place", file, infoOf{size: 5, mode: fs.ModeSymlink, at: then, id: file.id}, false},
		{"a folder that holds more by now", folder, infoOf{size: 96, mode: fs.ModeDir | 0o755, at: then.Add(time.Hour), id: folder.id}, true},
		{"another folder", folder, infoOf{size: 64, mode: fs.ModeDir | 0o755, at: then, id: fileIdentity{known: true, number: 10}}, false},
	} {
		d := disk{lstat: func(string) (os.FileInfo, error) { return c.now, nil }, id: func(info os.FileInfo) fileIdentity { return info.(infoOf).id }}
		if got := d.alike(c.was, c.now, "x"); got != c.want {
			t.Errorf("%s: the same item %v, want %v", c.what, got, c.want)
		}
	}
}

// What a run puts back is what it renamed. A file that another program
// put under a new name since the step that gave the name is not the run's
// to move: it keeps the name, the run says so, and is left to Undo.
func TestARunPutsBackOnlyWhatItRenamed(t *testing.T) {
	for what, replace := range map[string]func(t *testing.T, path string){
		"another file, longer": func(t *testing.T, path string) {
			must(t, os.WriteFile(path, []byte("another file"), 0o644))
		},
		"another file, as long and of the same date": func(t *testing.T, path string) {
			was, err := os.Lstat(path + ".moved")
			must(t, err)
			if !fileID(was).known {
				t.Skip("this system gives a listed file no number to know it by")
			}
			must(t, os.WriteFile(path, []byte("OTHER"), 0o644))
			must(t, os.Chtimes(path, time.Time{}, was.ModTime()))
		},
	} {
		t.Run(what, func(t *testing.T) {
			dir, history := t.TempDir(), t.TempDir()
			plant(t, dir, "a.txt", "b.txt", "c.txt")
			plan := mustCompile(t, actions(`  - {type: add_prefix, text: x_}`)).Preview(scanAll(t, dir))
			var steps []string // the files, in the order of their steps
			report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history, rename: func(from, to string) error {
				switch steps = append(steps, filepath.Base(from)); len(steps) {
				case 2:
					// The first step is done: its file is taken away, and another put under the new name.
					renamed := filepath.Join(dir, "x_"+steps[0])
					must(t, os.Rename(renamed, renamed+".moved"))
					replace(t, renamed)
				case 3:
					return fs.ErrPermission
				}
				return renameNoReplace(from, to)
			}})
			if len(steps) < 3 {
				t.Fatalf("the run took the steps %v: %+v", steps, report)
			}
			first, second, third := steps[0], steps[1], steps[2]
			if len(report.Problems) != 2 || report.Problems[0].Code != "rename.failed" || report.Problems[1].Code != "rollback.failed" || report.RolledBack || report.Renamed != 0 {
				t.Fatalf("the run: %+v", report)
			}
			if got, want := report.Problems[1].Message, "Cannot put back "+first+" (now x_"+first+"): another program changed the file meanwhile"; got != want {
				t.Errorf("the run says %q, want %q", got, want)
			}
			held, err := os.ReadFile(filepath.Join(dir, "x_"+first))
			must(t, err)
			want := []string{
				fmt.Sprintf("%+q=%s", second, second), fmt.Sprintf("%+q=%s", third, third),
				fmt.Sprintf("%+q=%s", "x_"+first, held), fmt.Sprintf("%+q=%s", "x_"+first+".moved", first),
			}
			slices.Sort(want)
			if got := tree(t, dir); !slices.Equal(got, want) || string(held) == first {
				t.Errorf("the folder after the run:\n got  %s\n want %s", got, want)
			}
			if got := LastJournal(history); got == "" || got != report.Journal {
				t.Errorf("a run that was not put back whole is offered for undo as %q, want %q", got, report.Journal)
			}
		})
	}
}

// A file that was gone when the run began is not there to compare with.
// Whatever has its name when its step comes is held to what the preview
// saw: another file is not renamed for it, and the file itself, back in
// its place, is.
func TestARunHoldsWhatTookTheNameOfAMissingFileToThePreview(t *testing.T) {
	chain := mustCompile(t, actions(`  - {type: add_prefix, text: x_}`))
	for what, c := range map[string]struct {
		back func(t *testing.T, path string)
		ok   bool
	}{
		"another file":    {func(t *testing.T, path string) { must(t, os.WriteFile(path, []byte("another file"), 0o644)) }, false},
		"the file itself": {func(t *testing.T, path string) { must(t, os.Rename(path+".away", path)) }, true},
	} {
		t.Run(what, func(t *testing.T) {
			dir := t.TempDir()
			plant(t, dir, "a.txt", "b.txt")
			plan := chain.Preview(scanAll(t, dir))
			ops := Order(&plan)
			first, last := ops[0].From, ops[len(ops)-1].From
			must(t, os.Rename(filepath.Join(dir, last), filepath.Join(dir, last+".away")))
			steps := 0
			report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir(), rename: func(from, to string) error {
				err := renameNoReplace(from, to)
				if steps++; steps == 1 {
					// The first step is done: now something has the name of the file that was gone.
					c.back(t, filepath.Join(dir, last))
				}
				return err
			}})
			if c.ok {
				want := []string{fmt.Sprintf("%+q=%s", "x_"+first, first), fmt.Sprintf("%+q=%s", "x_"+last, last)}
				if got := tree(t, dir); !report.OK() || report.Renamed != 2 || !slices.Equal(got, want) {
					t.Fatalf("the run: %+v\n the folder: %s", report, got)
				}
				return
			}
			if len(report.Problems) != 1 || report.Problems[0].Code != "rename.failed" || !report.RolledBack || report.Renamed != 0 {
				t.Fatalf("the run: %+v", report)
			}
			if got, want := report.Problems[0].Message, "Cannot rename "+last+" to x_"+last+": another program changed the file meanwhile"; got != want {
				t.Errorf("the run says %q, want %q", got, want)
			}
			want := []string{fmt.Sprintf("%+q=%s", first, first), fmt.Sprintf("%+q=another file", last), fmt.Sprintf("%+q=%s", last+".away", last)}
			if got := tree(t, dir); !slices.Equal(got, want) {
				t.Errorf("the folder after the run:\n got  %s\n want %s", got, want)
			}
		})
	}
}

// The looks of a run at an item. One that cannot be asked about is not
// touched, for the reason the disk gave. One that was gone when the run
// began is held to what the preview saw, once something has its name.
// From then on, and after each step, an item is compared with what the
// disk said of it the last time, under the name it had then. One that is
// gone right after a step named it, or is not as it was before the step,
// is lost to the run: whatever has the name later is left alone. Of an
// item that no reading of the disk saw, nothing is asked.
func TestTheLooksOfARunAtAnItem(t *testing.T) {
	then := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	file := infoOf{size: 5, at: then, id: fileIdentity{known: true, number: 7}}
	other := infoOf{size: 5, at: then, id: fileIdentity{known: true, number: 8}}
	plan := Plan{Items: []PlanItem{
		{Dir: "d", From: "a", To: "b", seen: seen{known: true, size: 5, modTime: then, id: file.id}},
		{Dir: "d", From: "unseen", To: "c"},
	}}
	at := map[string]os.FileInfo{} // what the disk holds, by path
	d := disk{
		lstat: func(path string) (os.FileInfo, error) {
			if info, ok := at[filepath.ToSlash(path)]; ok {
				return info, nil
			}
			return nil, fs.ErrNotExist
		},
		list: func(string) ([]os.DirEntry, error) { return nil, fs.ErrPermission },
		id:   func(info os.FileInfo) fileIdentity { return info.(infoOf).id },
	}
	changed, items := d.changedSince(&plan)
	if len(changed) != 0 {
		t.Fatalf("an item that is gone counts as changed: %v", changed)
	}
	look := func(what string, item int, path string, want error) {
		t.Helper()
		if got := items.look(item, filepath.FromSlash(path)); !errors.Is(got, want) || (want == nil) != (got == nil) {
			t.Errorf("%s: the look says %v, want %v", what, got, want)
		}
	}
	look("still gone", 0, "d/a", fs.ErrNotExist)
	at["d/a"] = other
	look("another file has the name", 0, "d/a", errTagMeanwhile)
	at["d/a"] = infoOf{size: 9, at: then, id: file.id}
	look("the file is back, and longer", 0, "d/a", errTagMeanwhile)
	at["d/a"] = file
	look("the file itself is back", 0, "d/a", nil)
	at["d/a"] = other
	look("another file has the name after that", 0, "d/a", errTagMeanwhile)

	// A step gives the item another name, and the disk another number and another date with it.
	delete(at, "d/a")
	renamed := infoOf{size: 5, at: then.Add(time.Minute), id: fileIdentity{known: true, number: 70}}
	at["d/b"] = renamed
	items.renamed(0, filepath.FromSlash("d/b"))
	look("as the step left it", 0, "d/b", nil)
	at["d/b"] = other
	look("another file has the new name", 0, "d/b", errTagMeanwhile)
	delete(at, "d/b")
	look("gone from the new name", 0, "d/b", fs.ErrNotExist)

	// A step wrote into the item: it is longer and of another date from here on.
	written := infoOf{size: 9, at: then.Add(time.Hour), id: renamed.id}
	at["d/b"] = written
	look("written into, before the run notes it", 0, "d/b", errTagMeanwhile)
	items.written(0, filepath.FromSlash("d/b"))
	look("as the write left it", 0, "d/b", nil)

	// What has the name right after a step is not as the item was before it: the run has lost the item.
	at["d/e"] = infoOf{size: 5, at: then, id: fileIdentity{known: true, number: 71}}
	items.renamed(0, filepath.FromSlash("d/e"))
	look("another file, of another size, had the new name at once", 0, "d/e", errTagMeanwhile)
	at["d/e"] = written
	look("lost, and the file is back", 0, "d/e", errTagMeanwhile)

	// The same of an item that is gone right after a step, of either kind.
	for _, what := range []string{"renamed", "written into"} {
		_, items = d.changedSince(&plan)
		at["d/a"] = file
		look("there again, before it is "+what, 0, "d/a", nil)
		delete(at, "d/a")
		if what == "renamed" {
			items.renamed(0, filepath.FromSlash("d/b"))
		} else {
			items.written(0, filepath.FromSlash("d/b"))
		}
		look("gone right after it was "+what, 0, "d/b", errTagMeanwhile)
		at["d/b"] = file
		look("gone right after it was "+what+", and something has the name", 0, "d/b", errTagMeanwhile)
		delete(at, "d/b")
	}

	// An item that no reading of the disk saw: nothing is asked, before a step or after.
	look("unseen and not there", 1, "d/unseen", nil)
	items.renamed(1, filepath.FromSlash("d/c"))
	items.written(1, filepath.FromSlash("d/c"))
	at["d/c"] = other
	look("unseen, after its step", 1, "d/c", nil)
}

// An item that is gone right after its step, or is not as it was before
// the step, is lost to the run: another program took it away, or put
// another file in its place, before the run could tell what the disk says
// of it under its new name. Whatever has that name when the run is put
// back is not the run's to move: it keeps the name, and the run says that
// it was not put back whole.
func TestARunLeavesAloneWhatItLostSightOf(t *testing.T) {
	for what, atOnce := range map[string]bool{
		"taken away, and another file under the name later":   false,
		"taken away, and another file under the name at once": true,
	} {
		t.Run(what, func(t *testing.T) {
			dir, history := t.TempDir(), t.TempDir()
			plant(t, dir, "a.txt", "b.txt", "c.txt")
			plan := mustCompile(t, actions(`  - {type: add_prefix, text: x_}`)).Preview(scanAll(t, dir))
			var steps []string // the files, in the order of their steps
			other := func() { must(t, os.WriteFile(filepath.Join(dir, "x_"+steps[0]), []byte("another file"), 0o644)) }
			report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history, rename: func(from, to string) error {
				switch steps = append(steps, filepath.Base(from)); len(steps) {
				case 1:
					// The file is taken away as soon as it has its new name.
					must(t, renameNoReplace(from, to))
					must(t, os.Rename(to, to+".moved"))
					if atOnce {
						other()
					}
					return nil
				case 2:
					if !atOnce {
						other()
					}
				case 3:
					return fs.ErrPermission
				}
				return renameNoReplace(from, to)
			}})
			if len(steps) < 3 {
				t.Fatalf("the run took the steps %v: %+v", steps, report)
			}
			first, second, third := steps[0], steps[1], steps[2]
			if len(report.Problems) != 2 || report.Problems[0].Code != "rename.failed" || report.Problems[1].Code != "rollback.failed" || report.RolledBack || report.Renamed != 0 {
				t.Fatalf("the run: %+v", report)
			}
			if got, want := report.Problems[1].Message, "Cannot put back "+first+" (now x_"+first+"): another program changed the file meanwhile"; got != want {
				t.Errorf("the run says %q, want %q", got, want)
			}
			want := []string{
				fmt.Sprintf("%+q=%s", second, second), fmt.Sprintf("%+q=%s", third, third),
				fmt.Sprintf("%+q=another file", "x_"+first), fmt.Sprintf("%+q=%s", "x_"+first+".moved", first),
			}
			slices.Sort(want)
			if got := tree(t, dir); !slices.Equal(got, want) {
				t.Errorf("the folder after the run:\n got  %s\n want %s", got, want)
			}
			if got := LastJournal(history); got == "" || got != report.Journal {
				t.Errorf("a run that was not put back whole is offered for undo as %q, want %q", got, report.Journal)
			}
		})
	}
}

// A disk may know a file by another number once the file has another
// name, as a network folder does that numbers its files by their paths. A
// run that takes a file through a temporary name, and one that puts its
// names back, still know their files there.
func TestARunOnADiskThatNumbersFilesByName(t *testing.T) {
	was := theDisk
	t.Cleanup(func() { theDisk = was })
	theDisk.id = func(info os.FileInfo) fileIdentity {
		h := fnv.New64a()
		_, _ = h.Write([]byte(info.Name()))
		return fileIdentity{known: true, number: h.Sum64()}
	}

	dir := t.TempDir()
	plant(t, dir, "a-b.txt", "b-a.txt")
	plan := mustCompile(t, actions(`  - {type: swap, separator: "-"}`)).Preview(scanAll(t, dir))
	if ops := Order(&plan); len(ops) != 3 {
		t.Fatalf("two names that change places take %d steps, want 3", len(ops))
	}
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
	if got, want := tree(t, dir), []string{`"a-b.txt"=b-a.txt`, `"b-a.txt"=a-b.txt`}; !report.OK() || report.Renamed != 2 || !slices.Equal(got, want) {
		t.Fatalf("two names that change places: %+v\n the folder: %s", report, got)
	}

	dir = t.TempDir()
	plant(t, dir, "a.txt", "b.txt", "c.txt")
	before := tree(t, dir)
	plan = mustCompile(t, actions(`  - {type: add_prefix, text: x_}`)).Preview(scanAll(t, dir))
	steps := 0
	report = Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir(), rename: func(from, to string) error {
		if steps++; steps == 3 {
			return fs.ErrPermission
		}
		return renameNoReplace(from, to)
	}})
	if got := tree(t, dir); len(report.Problems) != 1 || !report.RolledBack || !slices.Equal(got, before) {
		t.Fatalf("a run that is put back: %+v\n the folder: %s", report, got)
	}
}
