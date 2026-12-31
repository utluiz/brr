package core

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/text/unicode/norm"
)

// ApplyOptions tune a run.
type ApplyOptions struct {
	// JournalDir is where the journal is written. Empty means HistoryDir().
	// Keep it on a local disk: it must survive a network folder going away.
	JournalDir string
	// Progress, if set, is called after each rename.
	Progress func(done, total int)

	// rename replaces the system call in tests.
	rename func(from, to string) error
}

// ApplyReport says what a run did.
type ApplyReport struct {
	// Renamed counts the files that now carry their new name.
	Renamed int `json:"renamed"`
	// Updated counts the files that something was written into, or after
	// an undo the files that got back what they held.
	Updated int `json:"updated,omitempty"`
	// Problems explains why nothing was done, or what stopped the run.
	Problems []Problem `json:"problems,omitempty"`
	// RolledBack is true when a failure part-way was undone, so the folder
	// is as it was.
	RolledBack bool `json:"rolled_back,omitempty"`
	// Journal is the record of the run. Undo takes it.
	Journal string `json:"journal,omitempty"`
}

// OK reports whether the run did everything it was asked to.
func (r *ApplyReport) OK() bool { return !HasErrors(r.Problems) }

// StateDir is where the program keeps its own files. BRR_STATE_DIR
// overrides the system's per-user location.
func StateDir() string {
	if dir := os.Getenv("BRR_STATE_DIR"); dir != "" {
		return dir
	}
	base, err := os.UserConfigDir()
	if err != nil {
		base = os.TempDir()
	}
	return filepath.Join(base, "brr")
}

// HistoryDir is where journals are kept.
func HistoryDir() string { return filepath.Join(StateDir(), "history") }

// journalLine is one line of a journal. The whole plan is written before
// the first rename. Then each step is noted before it runs and confirmed
// after it, so that after a crash the journal names the step that was
// under way, and the folder can tell whether it happened.
type journalLine struct {
	Journal    int       `json:"brr_journal,omitempty"`
	Started    time.Time `json:"started,omitzero"`
	Ops        int       `json:"ops,omitempty"`
	Op         *Op       `json:"op,omitempty"`
	Begin      *int      `json:"begin,omitempty"` // a step that is about to run
	Done       *int      `json:"done,omitempty"`  // a step that ran
	Kept       bool      `json:"kept,omitempty"`  // with done: the step wrote into a file, and kept what it replaced
	Back       *int      `json:"back,omitempty"`  // a finished step that was put back, by a rollback or by Undo
	Failed     *int      `json:"failed,omitempty"`
	Error      string    `json:"error,omitempty"`
	RolledBack bool      `json:"rolled_back,omitempty"`
	Finished   bool      `json:"finished,omitempty"`
	Undone     bool      `json:"undone,omitempty"`
}

var journalSeq atomic.Int64

// journalSyncEvery is how often a run pushes its journal to the disk.
// Tests change it.
var journalSyncEvery = time.Second

// syncFile pushes a file to the disk. Tests replace it.
var syncFile = (*os.File).Sync

type journal struct {
	path   string
	file   *os.File
	w      *bufio.Writer
	synced time.Time // when the file last reached the disk
}

func createJournal(dir string, ops []Op) (*journal, error) {
	if dir == "" {
		dir = HistoryDir()
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	now := time.Now()
	// UTC, so that names sort by time across a clock change; the sequence
	// number keeps two runs of one process in one millisecond apart.
	name := fmt.Sprintf("%s-%d-%06d.jsonl", now.UTC().Format("20060102-150405.000"), os.Getpid(), journalSeq.Add(1))
	file, err := os.OpenFile(filepath.Join(dir, name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	j := &journal{path: file.Name(), file: file, w: bufio.NewWriter(file)}
	j.write(journalLine{Journal: 1, Started: now, Ops: len(ops)})
	for i := range ops {
		j.write(journalLine{Op: &ops[i]})
	}
	if err := j.sync(); err != nil {
		file.Close()
		return nil, err
	}
	return j, nil
}

// openJournal opens the journal of an earlier run to add to it, or returns
// nil. The line break first keeps what is added apart from a last line
// that a crash cut short.
func openJournal(path string) *journal {
	file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return nil
	}
	j := &journal{path: path, file: file, w: bufio.NewWriter(file), synced: time.Now()}
	j.w.WriteByte('\n')
	return j
}

func (j *journal) write(line journalLine) {
	data, _ := json.Marshal(line)
	j.w.Write(data)
	j.w.WriteByte('\n')
}

// keep hands the lines written so far to the system, which holds them if
// the program dies. About once a second it also pushes them to the disk,
// so that a power cut loses a second of the record at most. Doing that
// for every step would make a long run many times slower.
func (j *journal) keep() error {
	if time.Since(j.synced) >= journalSyncEvery {
		return j.sync()
	}
	return j.w.Flush()
}

// sync pushes the journal to the disk, where it survives a power cut.
func (j *journal) sync() error {
	if err := j.w.Flush(); err != nil {
		return err
	}
	j.synced = time.Now()
	return syncFile(j.file)
}

func (j *journal) close() error {
	err := j.sync()
	if cerr := j.file.Close(); err == nil {
		err = cerr
	}
	return err
}

// Apply renames the files of a plan. It refuses a plan with errors, writes
// a journal first, never replaces an existing file, and on a failure
// part-way puts back the names it had already changed. It runs alone: a
// second Apply or Undo is refused while it works.
func Apply(ctx context.Context, plan *Plan, opts ApplyOptions) ApplyReport {
	var report ApplyReport
	for _, p := range plan.Problems() {
		if p.Severity == SeverityError {
			report.Problems = append(report.Problems, p)
		}
	}
	if len(report.Problems) > 0 {
		return report
	}
	ops := Order(plan)
	if len(ops) == 0 {
		return report
	}
	release, free := lockRuns()
	if !free {
		report.Problems = append(report.Problems, busy())
		return report
	}
	defer release()
	// A file that is no longer the one the preview showed stops the run
	// before it starts: see changed.go. items keeps what the disk says of
	// each item, for the looks at it during the run.
	changed, items := theDisk.changedSince(plan)
	for _, i := range changed {
		report.Problems = append(report.Problems, problem("file.changed", "",
			Message{"problem.file.changed", "{name} changed since the list was made, so nothing was renamed", "Shown when a rename does not start because another program replaced or edited a file after the list of names was made; {name} is the file's name. No file was renamed or written into."},
			"name", plan.Items[i].From).with("from", plan.Items[i].From).forFile(i))
	}
	if len(report.Problems) > 0 {
		return report
	}
	rename := opts.rename
	if rename == nil {
		rename = renameNoReplace
	}
	j, err := createJournal(opts.JournalDir, ops)
	if err != nil {
		report.Problems = append(report.Problems, problem("journal.failed", "",
			Message{"problem.journal.failed.create", "Cannot write the journal, so nothing was renamed: {error}", "Shown when a rename cannot start because its journal, the record used to undo it, cannot be created; {error} is the system's reason."},
			"error", err))
		return report
	}
	defer j.close()
	report.Journal = j.path

	done := 0
	kept := make([]bool, len(ops)) // the steps that kept what they replaced in a file
	var failure error
	for i := range ops {
		if err := ctx.Err(); err != nil {
			failure = errors.New("cancelled")
			j.write(journalLine{Failed: &i, Error: failure.Error()})
			break
		}
		// The note leaves the program before the step runs: if the program
		// dies during the step, the journal names it, and Undo looks for it
		// in the folder. The confirmation of the step before goes out with
		// the note, in one write.
		j.write(journalLine{Begin: &i})
		if err := j.keep(); err != nil {
			failure = err
			j.write(journalLine{Failed: &i, Error: err.Error()})
			report.Problems = append(report.Problems, problem("journal.failed", "",
				Message{"problem.journal.failed.write", "Cannot write the journal, so the run stopped: {error}", "Shown when a rename stops part-way because its journal, the record used to undo it, cannot be written; {error} is the system's reason."},
				"error", err))
			break
		}
		// The item is looked at once more, right before its step: a run
		// takes its time, and another program may have put something else
		// under the name since the run began. The step is not taken then.
		path := filepath.Join(ops[i].Dir, ops[i].From)
		err := items.look(ops[i].Item, path)
		switch {
		case err != nil:
		case ops[i].Tags != nil:
			if err = writeTags(path, ops[i].Tags, tagUndoFile(j.path, i)); err == nil {
				kept[i] = keptTagUndo(tagUndoFile(j.path, i))
				items.written(ops[i].Item, path)
			}
		default:
			if err = doRename(rename, &ops[i]); err == nil {
				items.renamed(ops[i].Item, filepath.Join(ops[i].Dir, ops[i].To))
			}
		}
		if err != nil {
			failure = err
			j.write(journalLine{Failed: &i, Error: err.Error()})
			if ops[i].Tags != nil {
				report.Problems = append(report.Problems, problem("tags.failed", "",
					Message{"problem.tags.failed.run", "Cannot write the tags of {name}: {reason}", "Shown when writing into a file's tags fails and the run stops; {name} is the file's name, {reason} the reason."},
					"name", ops[i].From, "reason", reason(err)).
					with("from", ops[i].From).forFile(ops[i].Item))
			} else {
				report.Problems = append(report.Problems, problem("rename.failed", "",
					Message{"problem.rename.failed.run", "Cannot rename {from} to {to}: {reason}", "Shown when a rename fails on a file and stops; {from} is the file's name, {to} the new name, {reason} the reason."},
					"from", ops[i].From, "to", ops[i].To, "reason", reason(err)).
					with("from", ops[i].From).with("to", ops[i].To).forFile(ops[i].Item))
			}
			break
		}
		done++
		j.write(journalLine{Done: &i, Kept: kept[i]})
		if opts.Progress != nil {
			opts.Progress(done, len(ops))
		}
	}
	if failure == nil {
		j.write(journalLine{Finished: true})
		report.Renamed, report.Updated = plan.Changes(), plan.Updates()
		return report
	}
	if len(report.Problems) == 0 {
		report.Problems = append(report.Problems, problem("rename.cancelled", "",
			Message{"problem.rename.cancelled.run", "Cancelled; the names already changed were put back", "Shown after a rename that is cancelled part-way: the files renamed so far get their old names again."}))
	}
	// Put back what was done, newest first. A journal that cannot be written
	// by now stops none of it: the names count for more than their record.
	_ = j.keep()
	clean := true
	for i := done - 1; i >= 0; i-- {
		back := Op{Dir: ops[i].Dir, From: ops[i].To, To: ops[i].From, Item: ops[i].Item, SameFile: ops[i].SameFile}
		step := tagStepDone
		if kept[i] {
			step = tagStepKept
		}
		// The run puts back what it renamed, and nothing else: an item that
		// another program replaced since its step, or that the run cannot
		// tell is its own, keeps the name it has. A file that was written
		// into is looked at as it is restored.
		var err error
		if ops[i].Tags == nil {
			err = items.look(back.Item, filepath.Join(back.Dir, back.From))
		}
		if err == nil {
			err = putBack(rename, &ops[i], &back, j.path, i, step)
		}
		if err != nil {
			if clean = false; ops[i].Tags != nil {
				report.Problems = append(report.Problems, unrestored(&ops[i], err))
				continue
			}
			report.Problems = append(report.Problems, problem("rollback.failed", "",
				Message{"problem.rollback.failed", "Cannot put back {old} (now {now}): {reason}", "A rename failed or was cancelled, and a file cannot get its old name again; {old} is the old name, {now} its present name, {reason} the reason."},
				"old", back.To, "now", back.From, "reason", reason(err)).
				with("from", back.From).with("to", back.To).forFile(back.Item))
			continue
		}
		if ops[i].Tags == nil {
			items.renamed(back.Item, filepath.Join(back.Dir, back.To))
		}
		j.write(journalLine{Back: &i})
		_ = j.keep()
	}
	report.RolledBack = clean
	j.write(journalLine{RolledBack: clean})
	return report
}

// unrestored is the problem of a file that did not get back what it held
// before a step wrote into it. The file is as the undo found it.
func unrestored(op *Op, err error) Problem {
	return problem("tags.unrestored", "",
		Message{"problem.tags.unrestored", "Cannot restore {name}: {reason}", "Shown when an undo cannot give a file back what it held before the rules wrote into it, such as the tags of a song; {name} is the file's name, {reason} the reason. The file is left as it is."},
		"name", op.From, "reason", reason(err)).
		with("from", op.From).forFile(op.Item)
}

// tagUndoFile names the file that keeps what step i of a run replaced in a
// file's tags. It lies in a folder beside the journal, named after it.
func tagUndoFile(journal string, i int) string {
	return filepath.Join(strings.TrimSuffix(journal, ".jsonl")+".tags", strconv.Itoa(i))
}

// putBack reverses a step that ran: back is its rename the other way
// round, and a step that wrote into a file's tags gives the file the
// bytes it replaced. step is what the run knows of such a write.
func putBack(rename func(from, to string) error, op, back *Op, journal string, i int, step tagStep) error {
	if op.Tags != nil {
		return restoreTags(filepath.Join(op.Dir, op.From), tagUndoFile(journal, i), step)
	}
	return doRename(rename, back)
}

// doRename performs one step, by the name the folder lists. A FAT disk on
// macOS lists a name with its accents written apart and finds the file
// under either spelling, yet renames it only under the one it was stored
// with, and Windows stores a letter and its accent in one piece. So a file
// that is there and "not found" by the rename is tried under its other
// spellings.
func doRename(rename func(from, to string) error, op *Op) error {
	err := renameAs(rename, op, op.From)
	if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if _, gone := os.Lstat(filepath.Join(op.Dir, op.From)); gone != nil {
		return err
	}
	for _, spelled := range spellings(op.From) {
		if again := renameAs(rename, op, spelled); !errors.Is(again, os.ErrNotExist) {
			return again
		}
	}
	return err
}

// spellings returns the other ways to write a name: each letter in one
// piece with its accents, or with them apart. The name with every letter
// written the other way comes first, as a disk lists all of them alike;
// the names that mix the two follow while they are few.
func spellings(name string) []string {
	var parts, others []string // the name letter by letter, and each letter the other way
	differ := 0
	for rest := name; rest != ""; {
		n := norm.NFC.NextBoundaryInString(rest, true)
		if n <= 0 {
			n = len(rest)
		}
		part := rest[:n]
		rest = rest[n:]
		other := norm.NFC.String(part)
		if other == part {
			other = norm.NFD.String(part)
		}
		if other != part {
			differ++
		}
		parts, others = append(parts, part), append(others, other)
	}
	switch {
	case differ == 0:
		return nil
	case differ > 5:
		return []string{strings.Join(others, "")}
	}
	var out []string
	for mix := 1<<differ - 1; mix > 0; mix-- {
		var b strings.Builder
		bit := 0
		for i, part := range parts {
			if others[i] != part {
				if mix>>bit&1 == 1 {
					part = others[i]
				}
				bit++
			}
			b.WriteString(part)
		}
		out = append(out, b.String())
	}
	return out
}

// renameAs renames the file of a step, found under the given spelling of
// its name. A rename that only changes case or Unicode form targets the
// file itself, so it must not be refused as "exists".
func renameAs(rename func(from, to string) error, op *Op, spelled string) error {
	from, to := filepath.Join(op.Dir, spelled), filepath.Join(op.Dir, op.To)
	if op.SameFile {
		source, err := os.Lstat(from)
		if err != nil {
			return err
		}
		if target, err := os.Lstat(to); err == nil {
			if !os.SameFile(source, target) {
				return os.ErrExist
			}
			return os.Rename(from, to)
		}
	}
	return rename(from, to)
}

// checkThenRename is the fallback where the system cannot rename without
// replacing, as on some network folders. A short race remains.
func checkThenRename(from, to string) error {
	if _, err := os.Lstat(to); err == nil {
		return os.ErrExist
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Rename(from, to)
}

// reason words a system error for people.
func reason(err error) any {
	switch {
	case errors.Is(err, os.ErrExist):
		return because(Message{"reason.rename.exists", "a file with that name already exists", "Why a file cannot be renamed, after a colon, as in: Cannot rename a to b: a file with that name already exists."})
	case errors.Is(err, os.ErrNotExist):
		return because(Message{"reason.rename.gone", "the file is no longer there", "Why a file cannot be renamed, after a colon: it was deleted or moved in the meantime."})
	case errors.Is(err, os.ErrPermission):
		return because(Message{"reason.rename.denied", "permission was denied", "Why a file cannot be renamed, after a colon: the system does not let this user change it."})
	}
	return cause(err)
}

// Undo reverses the renames recorded in a journal, newest first. It keeps
// going after a failure, so as much as possible is put back. Like Apply,
// it runs alone.
func Undo(ctx context.Context, journalPath string, opts ApplyOptions) ApplyReport {
	report := ApplyReport{Journal: journalPath}
	release, free := lockRuns()
	if !free {
		report.Problems = append(report.Problems, busy())
		return report
	}
	defer release()
	run, err := readJournal(journalPath)
	if err != nil {
		report.Problems = append(report.Problems, problem("journal.failed", "",
			Message{"problem.journal.failed.read", "Cannot read the journal: {error}", "Shown when an undo cannot read the journal, the record a rename keeps so that it can be undone; {error} is the reason."},
			"error", err))
		return report
	}
	if run.undone || run.rolledBack {
		report.Problems = append(report.Problems, problem("undo.nothing", "",
			Message{"problem.undo.nothing", "That run was already undone", "Warning shown when an undo is asked for a rename that was already undone; run: one rename of the whole list."}).warning())
		return report
	}
	rename := opts.rename
	if rename == nil {
		rename = renameNoReplace
	}
	// Each step put back is recorded as it happens, so that a second Undo
	// after a failure does not reverse it again.
	j := openJournal(journalPath)
	note := func(line journalLine) {
		if j != nil {
			j.write(line)
			_ = j.keep() // as in Apply: the undo goes on without its record
		}
	}
	if j != nil {
		defer j.close()
	}
	ops := run.ops
	clean := true
	items := map[int]bool{}
	for i := len(ops) - 1; i >= 0; i-- {
		if !run.done[i] && !run.open[i] {
			continue
		}
		if ctx.Err() != nil {
			clean = false
			report.Problems = append(report.Problems, problem("rename.cancelled", "",
				Message{"problem.rename.cancelled.undo", "Cancelled before everything was put back", "Shown after an undo that is cancelled part-way: some files keep their new names."}))
			break
		}
		if run.open[i] {
			// The program died while this step ran: the folder has the answer,
			// or for a write the file and what was kept of it.
			ran, err := stepRan(&ops[i])
			if ops[i].Tags != nil {
				ran, err = tagsWritten(filepath.Join(ops[i].Dir, ops[i].From), tagUndoFile(journalPath, i))
			}
			if err != nil {
				clean = false
				report.Problems = append(report.Problems, problem("undo.unsure", "",
					Message{"problem.undo.unsure", "Cannot tell whether {from} was renamed to {to}: {error}", "Undo of an unfinished rename: the folder cannot be read to see what happened; {from} is the old name, {to} the new one, {error} the reason."},
					"from", ops[i].From, "to", ops[i].To, "error", cause(err)).
					with("from", ops[i].From).with("to", ops[i].To).forFile(ops[i].Item))
				continue
			}
			if !ran {
				continue
			}
		}
		step := tagStepOpen
		switch {
		case run.kept[i]:
			step = tagStepKept
		case run.done[i]:
			step = tagStepDone
		}
		back := Op{Dir: ops[i].Dir, From: ops[i].To, To: ops[i].From, Item: ops[i].Item, SameFile: ops[i].SameFile}
		if err := putBack(rename, &ops[i], &back, journalPath, i, step); err != nil {
			if clean = false; ops[i].Tags != nil {
				report.Problems = append(report.Problems, unrestored(&ops[i], err))
				continue
			}
			report.Problems = append(report.Problems, problem("rename.failed", "",
				Message{"problem.rename.failed.undo", "Cannot rename {from} back to {to}: {reason}", "Shown when an undo cannot give a file its old name again; {from} is the name it has, {to} the old name, {reason} the reason."},
				"from", back.From, "to", back.To, "reason", reason(err)).
				with("from", back.From).with("to", back.To).forFile(back.Item))
			continue
		}
		note(journalLine{Back: &i})
		if ops[i].Tags != nil {
			report.Updated++
			continue
		}
		items[ops[i].Item] = true
	}
	report.Renamed = len(items) // files, not steps: a swap takes three steps
	if clean {
		note(journalLine{Undone: true})
	}
	return report
}

// stepRan looks in the folder for a step that was noted and never
// confirmed. It ran if the new name is there and the old one is not. Undo
// asks newest first, after it put back every later step, so the folder is
// as that step left it.
func stepRan(op *Op) (bool, error) {
	if op.SameFile {
		// A change of case or accent form: the file answers to both names,
		// so only the folder's own listing tells which one it has.
		entries, err := os.ReadDir(op.Dir)
		if err != nil {
			return false, err
		}
		from, to := false, false
		for _, entry := range entries {
			from = from || entry.Name() == op.From
			to = to || entry.Name() == op.To
		}
		return to && !from, nil
	}
	if _, err := os.Lstat(filepath.Join(op.Dir, op.From)); err == nil {
		return false, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	if _, err := os.Lstat(filepath.Join(op.Dir, op.To)); err == nil {
		return true, nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	// Neither name is there. If the folder is, nothing is left to put
	// back; if it is not, as when a network folder is away, nobody knows.
	if _, err := os.Lstat(op.Dir); err != nil {
		return false, err
	}
	return false, nil
}

// journalRun is what a journal says about its run.
type journalRun struct {
	ops []Op
	// done holds the steps that ran and were not put back.
	done map[int]bool
	// open holds the steps that were noted and never confirmed: the program
	// died while one ran, and only the folder knows whether it did.
	open map[int]bool
	// kept holds the steps among done that wrote into a file and kept what
	// they replaced. A journal of brr 1.0 names none.
	kept map[int]bool
	// rolledBack and undone say that nothing is left to put back.
	rolledBack, undone bool
}

// readJournal reads the record of a run.
func readJournal(path string) (*journalRun, error) {
	file, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	run := &journalRun{done: map[int]bool{}, open: map[int]bool{}, kept: map[int]bool{}}
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1<<20), 1<<24)
	first := true
	steps := 0 // how many steps the first line announces
	next := 0  // the step after the last confirmed one
	noted, failed := false, false
	for scanner.Scan() {
		var line journalLine
		if json.Unmarshal(scanner.Bytes(), &line) != nil {
			continue // a line cut short by a crash
		}
		switch {
		case first && line.Journal != 1:
			return nil, because(Message{"reason.journal.foreign", "not a brr journal", "Why the journal, the record a rename keeps for its undo, cannot be read, after a colon: the file is no such record; brr is the app's name."})
		case first:
			steps = line.Ops
		case line.Op != nil:
			run.ops = append(run.ops, *line.Op)
		case line.Begin != nil:
			run.open[*line.Begin] = true
			noted = true
		case line.Done != nil:
			run.done[*line.Done] = true
			if line.Kept {
				run.kept[*line.Done] = true
			}
			delete(run.open, *line.Done)
			next = max(next, *line.Done+1)
		case line.Back != nil:
			delete(run.done, *line.Back)
			delete(run.kept, *line.Back)
			delete(run.open, *line.Back)
		case line.Failed != nil:
			// A step that was refused, or never tried, did not happen.
			delete(run.open, *line.Failed)
			failed = true
		}
		run.rolledBack = run.rolledBack || line.RolledBack
		run.undone = run.undone || line.Undone
		first = false
	}
	if first {
		return nil, because(Message{"reason.journal.empty", "the journal is empty", "Why the journal, the record a rename keeps for its undo, cannot be read, after a colon: the file holds nothing."})
	}
	if len(run.ops) != steps {
		return nil, because(Message{"reason.journal.damaged", "the journal is damaged: it lists {listed} steps of {steps}", "Why the journal, the record a rename keeps for its undo, cannot be read, after a colon; {listed} is how many renames it holds, {steps} how many it says it has."}, "listed", len(run.ops), "steps", steps)
	}
	// A journal in the older form has confirmations and no notes. There the
	// step after the last confirmed one may have run.
	if !noted && !failed && next < len(run.ops) {
		run.open[next] = true
	}
	return run, scanner.Err()
}

// LastJournal returns the newest journal in dir that can still be undone,
// or "" when there is none. A run that the program did not survive counts,
// even if it confirmed no step: the one under way may have happened.
func LastJournal(dir string) string {
	if dir == "" {
		dir = HistoryDir()
	}
	// ReadDir sorts by name. Treat the directory literally, including
	// brackets and other characters that a glob would interpret.
	entries, _ := os.ReadDir(dir)
	for i := len(entries) - 1; i >= 0; i-- {
		entry := entries[i]
		if !entry.Type().IsRegular() || !strings.HasSuffix(entry.Name(), ".jsonl") {
			continue
		}
		name := filepath.Join(dir, entry.Name())
		if run, err := readJournal(name); err == nil && len(run.done)+len(run.open) > 0 && !run.undone && !run.rolledBack {
			return name
		}
	}
	return ""
}
