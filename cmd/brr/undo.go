package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"brr/core"
)

// undo puts back the names of a run: the one whose journal is named, or
// the newest in the history, which the app shares. So it first says which
// rename it is about to undo.
func (a *app) undo(args []string) int {
	journal := ""
	for _, arg := range args {
		switch {
		case arg == "--json":
			a.json = true
		case strings.HasPrefix(arg, "-"):
			fmt.Fprintf(a.stderr, "error: unknown option %s\n", arg)
			return exitUsage
		case journal != "":
			fmt.Fprintln(a.stderr, "error: undo takes one journal at most")
			return exitUsage
		default:
			journal = arg
		}
	}
	if journal == "" {
		journal = core.LastJournal("")
	}
	if journal == "" {
		fmt.Fprintln(a.stderr, "error: there is no run to undo")
		return exitUsage
	}
	items, made := journalFacts(journal)
	if items > 0 {
		a.say("Undoing the rename of %d items made on %s.", items, made.Format("2 Jan 2006 at 15:04"))
	}
	report := core.Undo(a.ctx, journal, core.ApplyOptions{})
	if a.json {
		line := struct { // its problems are inside it
			Type string `json:"type"`
			core.ApplyReport
			// Items and Started say what was to be undone: how many items, and
			// when their rename was made.
			Items   int        `json:"items"`
			Started *time.Time `json:"started,omitempty"`
		}{Type: lineUndo, ApplyReport: report, Items: items}
		if items > 0 {
			line.Started = &made
		}
		a.writeJSON(line)
	} else {
		a.report(report.Problems, nil)
	}
	if !report.OK() {
		a.say("Put back %d names; the rest could not be undone.", report.Renamed)
		return exitFailed
	}
	if report.Updated > 0 {
		a.say("Put back %d names and the tags of %d files.", report.Renamed, report.Updated)
	} else if report.Renamed > 0 {
		a.say("Put back %d names.", report.Renamed)
	}
	return exitOK
}

// journalFacts reads from a journal what an undo would put back: how many
// items, and when their rename was made, in local time. It gives 0 items
// for a journal that cannot be read or has nothing left to undo; Undo then
// says what is wrong with it.
//
// The engine has no call for this yet, so the lines are read here: the
// first holds the time, then one per step, then one per step done or put
// back. A rename can take several steps, so items are counted, not steps.
func journalFacts(path string) (items int, made time.Time) {
	file, err := os.Open(path)
	if err != nil {
		return 0, made
	}
	defer file.Close()
	var (
		steps  []int            // the item each step renames
		done   = map[int]bool{} // the steps done and not put back
		header = true
		total  int
	)
	reader := bufio.NewReader(file)
	for {
		data, err := reader.ReadBytes('\n')
		var line struct {
			Journal    int                 `json:"brr_journal"`
			Started    time.Time           `json:"started"`
			Ops        int                 `json:"ops"`
			Op         *struct{ Item int } `json:"op"`
			Done       *int                `json:"done"`
			Back       *int                `json:"back"`
			RolledBack bool                `json:"rolled_back"`
			Undone     bool                `json:"undone"`
		}
		// A line that does not parse was cut short by a crash.
		if json.Unmarshal(data, &line) == nil {
			switch {
			case header && line.Journal != 1:
				return 0, made
			case header:
				made, total, header = line.Started.Local(), line.Ops, false
			case line.Op != nil:
				steps = append(steps, line.Op.Item)
			case line.Done != nil:
				done[*line.Done] = true
			case line.Back != nil:
				delete(done, *line.Back)
			}
			if line.RolledBack || line.Undone {
				return 0, made
			}
		}
		if err != nil {
			break
		}
	}
	if len(steps) != total {
		return 0, made // damaged
	}
	renamed := map[int]bool{}
	for step := range done {
		if step >= 0 && step < len(steps) {
			renamed[steps[step]] = true
		}
	}
	return len(renamed), made
}
