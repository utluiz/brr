package core

import (
	"bytes"
	"encoding/csv"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

// A list file gives names to an action: one name per line, or the rows of
// a CSV or TSV file, or a JSON object or array. It is read when the chain
// is compiled and kept until the file changes, so validating on every
// edit does not read the disk each time.
//
// CSV reads quoted fields. TSV has no quoting: a line is split at its tabs
// and nothing else, so a field may begin with a quotation mark.

type cachedList struct {
	modTime time.Time
	size    int64
	rows    [][]string
}

var listCache sync.Map // path → cachedList

// loadList reads a list file into rows of columns.
func loadList(path string) ([][]string, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, cause(err)
	}
	if cached, ok := listCache.Load(path); ok {
		if c := cached.(cachedList); c.modTime.Equal(info.ModTime()) && c.size == info.Size() {
			return c.rows, nil
		}
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, cause(err)
	}
	rows, err := parseList(data, strings.ToLower(filepath.Ext(path)))
	if err != nil {
		return nil, err
	}
	listCache.Store(path, cachedList{info.ModTime(), info.Size(), rows})
	return rows, nil
}

func parseList(data []byte, ext string) ([][]string, error) {
	data = bytes.TrimPrefix(data, []byte("\xef\xbb\xbf")) // a byte-order mark
	if !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return nil, because(Message{"reason.list.not_utf8", "it is not UTF-8 text; save it as UTF-8", "Why a rule's list file cannot be read, after a colon; it is the file, UTF-8 the way text is stored."})
	}
	switch ext {
	case ".csv":
		r := csv.NewReader(bytes.NewReader(data))
		r.FieldsPerRecord = -1
		r.LazyQuotes = true
		var rows [][]string
		for {
			before := r.InputOffset()
			row, err := r.Read()
			// The reader drops empty lines, and here an empty line is a
			// file that keeps its name: put a row back for each one.
			for gap := data[before:r.InputOffset()]; ; rows = append(rows, []string{""}) {
				if bytes.HasPrefix(gap, []byte("\r\n")) {
					gap = gap[2:]
				} else if bytes.HasPrefix(gap, []byte("\n")) {
					gap = gap[1:]
				} else {
					break
				}
			}
			if err == io.EOF {
				break
			}
			if err != nil {
				return nil, because(Message{"reason.list.table", "it is not a valid table: {error}", "Why a rule's list file (CSV or TSV) cannot be read, after a colon; it is the file, {error} what the table reader said."}, "error", err)
			}
			rows = append(rows, row)
		}
		for len(rows) > 0 && len(rows[len(rows)-1]) == 1 && rows[len(rows)-1][0] == "" {
			rows = rows[:len(rows)-1]
		}
		return rows, nil
	case ".json":
		var list []string
		if json.Unmarshal(data, &list) == nil {
			rows := make([][]string, len(list))
			for i, name := range list {
				rows[i] = []string{name}
			}
			return rows, nil
		}
		// An object keeps its order only through a token walk.
		dec := json.NewDecoder(bytes.NewReader(data))
		if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
			return nil, because(Message{"reason.list.json_shape", "it must be a JSON list of names, or an object of old name: new name", "Why a rule's list file in JSON cannot be used, after a colon; it is the file."})
		}
		var rows [][]string
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, because(Message{"reason.list.json", "it is not valid JSON: {error}", "Why a rule's list file in JSON cannot be read, after a colon; it is the file, {error} what the JSON reader said."}, "error", err)
			}
			var value string
			if err := dec.Decode(&value); err != nil {
				return nil, because(Message{"reason.list.json_text", "every value must be a text: {error}", "Why a rule's list file in JSON cannot be used, after a colon: a new name is not a text; {error} is what the JSON reader said."}, "error", err)
			}
			rows = append(rows, []string{key.(string), value})
		}
		return rows, nil
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	for len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	rows := make([][]string, len(lines))
	for i, line := range lines {
		rows[i] = []string{line}
		if ext == ".tsv" || ext == ".tab" {
			rows[i] = strings.Split(line, "\t")
		}
	}
	return rows, nil
}

// trimRow returns a row without the spaces around each of its columns.
func trimRow(row []string) []string {
	out := make([]string, len(row))
	for i, column := range row {
		out[i] = strings.TrimSpace(column)
	}
	return out
}

// listUse is what a names_from_list step keeps for a run, to say at its
// end how many lines of the list no file took.
type listUse struct {
	step  int // the step's place in the chain
	file  string
	lines int
}

// unusedLines are the warnings of a run that is over: one for each list
// that has more lines than the files took. They are about the run and not
// about one file, so they belong next to the plan, not in an item of it.
func (r *runState) unusedLines() []Problem {
	var ps []Problem
	for _, s := range r.seqs {
		use, ok := s.value.(listUse)
		if !ok || s.next >= use.lines {
			continue
		}
		unused := use.lines - s.next
		ps = append(ps, problem("list.unused", pointer("actions", use.step, "file"),
			Message{"problem.list.unused", "{unused} of the {lines} lines in the list will not be used: there are fewer files than lines", "Warning on the list file of the rule that takes names from a list: {unused} counts the unused lines, {lines} all lines."},
			"unused", unused, "lines", use.lines).
			with("file", use.file).with("lines", use.lines).with("unused", unused).warning())
	}
	slices.SortFunc(ps, func(a, b Problem) int { return strings.Compare(sortKey(a.Path), sortKey(b.Path)) })
	return ps
}
