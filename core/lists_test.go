package core

import (
	"reflect"
	"testing"
)

// TSV has no quoting: a field that starts with a quotation mark ends at
// the next tab or line end like any other.
func TestATSVLineIsSplitAtItsTabsOnly(t *testing.T) {
	data := []byte("\"Big\" day\tone\r\nsecond\t\"two\n\nfourth\tfour\t\n\n")
	want := [][]string{{`"Big" day`, "one"}, {"second", `"two`}, {""}, {"fourth", "four", ""}}
	for _, ext := range []string{".tsv", ".tab"} {
		rows, err := parseList(data, ext)
		if err != nil || !reflect.DeepEqual(rows, want) {
			t.Errorf("%s: got %q %v, want %q", ext, rows, err, want)
		}
	}
	rows, err := parseList([]byte("\"a, \"\"b\"\"\",c\n"), ".csv")
	if want := [][]string{{`a, "b"`, "c"}}; err != nil || !reflect.DeepEqual(rows, want) {
		t.Errorf("CSV keeps its quoting: got %q %v, want %q", rows, err, want)
	}

	list := writeList(t, "names.tsv", "\"Big\" day\t1\nsecond\t2\nthird\t3\n")
	got := chainOut("- {type: names_from_list, file: "+list+"}\n- {type: add_suffix, text: \" {column:2}\"}", "a.txt", "b.txt", "c.txt")
	if want := `"Big" day 1.txt | second 2.txt | third 3.txt`; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestNamesFromListDropsTheSpacesAroundALine(t *testing.T) {
	lines := writeList(t, "names.txt", "  alpha \n\tbeta\t\r\n   \n\u00a0gamma delta\u00a0\n")
	got := chainOut("- {type: names_from_list, file: "+lines+"}", "1.txt", "2.txt", "3.txt", "4.txt")
	if want := "alpha.txt | beta.txt | 3.txt | gamma delta.txt"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	table := writeList(t, "names.csv", " Lisbon , 2019 \n")
	got = chainOut("- {type: names_from_list, file: "+table+", mode: prefix}\n- {type: add_suffix, text: \"-{column:2}\"}", "1.jpg")
	if want := "Lisbon1-2019.jpg"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A list with more lines than files is a warning about the run, with the
// number of lines that no file took.
func TestAListLongerThanTheFilesIsAWarning(t *testing.T) {
	list := writeList(t, "names.txt", "one\ntwo\nthree\nfour\nfive\n")
	unused := func(chain string, names ...string) []Problem {
		c := mustCompile(t, actions(chain))
		run := newRunState()
		for i, name := range names {
			entry := FileEntry{Dir: "/d", Name: name}
			if _, ps := c.rename(newFileCtx(&entry, i, len(names), run)); len(ps) > 0 {
				t.Fatalf("rename %q: %v", name, ps)
			}
		}
		return run.unusedLines()
	}

	ps := unused("  - {type: add_prefix, text: x}\n  - {type: names_from_list, file: "+list+"}", "a.txt", "b.txt", "c.txt")
	if len(ps) != 1 {
		t.Fatalf("got %v, want one warning", ps)
	}
	p := ps[0]
	if p.Code != "list.unused" || p.Severity != SeverityWarning || p.Path != "/actions/1/file" || p.File != -1 {
		t.Errorf("got %+v", p)
	}
	if want := "2 of the 5 lines in the list will not be used: there are fewer files than lines"; p.Message != want {
		t.Errorf("got %q, want %q", p.Message, want)
	}

	// Only the files that reach the step take a line.
	ps = unused("  - {type: names_from_list, file: "+list+", only_if: \"^[ab]\"}", "a.txt", "b.txt", "c.txt", "d.txt")
	if len(ps) != 1 || ps[0].Params["unused"] != 3 {
		t.Errorf("with only_if: got %+v, want 3 lines not used", ps)
	}
	// One warning for each list, in the order of the steps.
	ps = unused("  - {type: names_from_list, file: "+list+"}\n  - {type: names_from_list, file: "+list+", mode: suffix}", "a.txt")
	if codes(ps) != "list.unused@/actions/0/file list.unused@/actions/1/file" {
		t.Errorf("two lists: got %q", codes(ps))
	}
	if ps := unused("  - {type: names_from_list, file: "+list+"}", "a", "b", "c", "d", "e"); len(ps) != 0 {
		t.Errorf("a line for every file: got %v", ps)
	}
	if ps := unused("  - {type: add_prefix, text: x}", "a"); len(ps) != 0 {
		t.Errorf("no list: got %v", ps)
	}
}

// The warning about lines that no file took comes with the plan.
func TestThePlanWarnsAboutAListThatIsTooLong(t *testing.T) {
	list := writeList(t, "names.txt", "one\ntwo\nthree\n")
	chain := mustCompile(t, actions("  - {type: names_from_list, file: "+list+"}"))
	plan := chain.Preview(Input{Files: []FileEntry{{Dir: "/d", Name: "a.txt"}}})
	if len(plan.Warnings) != 1 || plan.Warnings[0].Code != "list.unused" || plan.Warnings[0].Severity != SeverityWarning {
		t.Fatalf("the warnings: %+v", plan.Warnings)
	}
	if HasErrors(plan.Problems()) || plan.Items[0].To != "one.txt" {
		t.Errorf("the plan: %+v", plan.Items)
	}
}
