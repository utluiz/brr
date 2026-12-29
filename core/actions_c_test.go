package core

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

func TestNumbering(t *testing.T) {
	runCases(t, []renameCase{
		{name: "defaults", chain: `  - {type: numbering}`, in: "a.txt b.txt c.txt", want: "a_1.txt b_2.txt c_3.txt"},
		{name: "auto width fits the list", chain: `  - {type: numbering}`,
			in: "a b c d e f g h i j", want: "a_01 b_02 c_03 d_04 e_05 f_06 g_07 h_08 i_09 j_10"},
		{name: "start step width", chain: `  - {type: numbering, start: 10, step: 5, width: 4}`, in: "a b", want: "a_0010 b_0015"},
		{name: "counting down below zero", chain: `  - {type: numbering, start: 1, step: -1, width: 2}`, in: "a b c", want: "a_01 b_00 c_-01"},
		{name: "at the start", chain: `  - {type: numbering, at: start, separator: " - "}`, in: "a b", want: "1 - a 2 - b"},
		{name: "in the middle", chain: `  - {type: numbering, at: 2, separator: "."}`, in: "abcd", want: "ab.1.cd"},
		{name: "no separator", chain: `  - {type: numbering, separator: ""}`, in: "a b", want: "a1 b2"},
		{name: "hex in capitals", chain: `  - {type: numbering, start: 254, format: hex, uppercase: true, width: 0}`, in: "a b c", want: "a_FE b_FF c_100"},
		{name: "octal and binary", chain: "  - {type: numbering, start: 8, format: octal, width: 0}\n  - {type: numbering, start: 2, format: binary, width: 4}",
			in: "a b", want: "a_10_0010 b_11_0011"},
		{name: "roman", chain: `  - {type: numbering, start: 3, format: roman}`, in: "a b c", want: "a_iii b_iv c_v"},
		{name: "letters carry", chain: `  - {type: numbering, start: 26, format: letters}`, in: "a b c", want: "a_z b_aa c_ab"},
		{name: "custom alphabet", chain: `  - {type: numbering, start: 0, format: custom, alphabet: "xyz", width: 2}`,
			in: "a b c d", want: "a_xx b_xy c_xz d_yx"},
		{name: "repeat", chain: `  - {type: numbering, repeat: 2}`, in: "a b c d e", want: "a_1 b_1 c_2 d_2 e_3"},
		{name: "skip", chain: `  - {type: numbering, skip: "2-3, 5", width: 0}`, in: "a b c d", want: "a_1 b_4 c_6 d_7"},
		{name: "reset per extension", chain: `  - {type: numbering, reset_per: extension}`,
			in: "a.jpg b.txt c.JPG d.txt", want: "a_1.jpg b_1.txt c_2.JPG d_2.txt"},
		{name: "only files that reach the step are counted", chain: `  - {type: numbering, only_if: "^k"}`,
			in: "k1 x k2 y k3", want: "k1_1 x k2_2 y k3_3"},
		{name: "two counters keep their own count", chain: "  - {type: numbering, at: start}\n  - {type: numbering, start: 7}",
			in: "a b", want: "1_a_7 2_b_8"},
		{name: "one number per file with within", chain: `  - {type: numbering, within: "[a-z]+"}`, in: "ab-cd ef-gh", want: "ab_1-cd_1 ef_2-gh_2"},
		{name: "whole name", chain: `  - {type: numbering, target: full}`, in: "a.txt", want: "a.txt_1"},
	})
}

func TestNumberingProblems(t *testing.T) {
	for chain, want := range map[string]string{
		`  - {type: numbering, step: 0}`:                         "field.range@/actions/0/step",
		`  - {type: numbering, skip: "7-5"}`:                     "field.format@/actions/0/skip",
		`  - {type: numbering, format: custom}`:                  "field.required@/actions/0/alphabet",
		`  - {type: numbering, format: custom, alphabet: "aba"}`: "field.format@/actions/0/alphabet",
		`  - {type: numbering, alphabet: "ab"}`:                  "field.conflict@/actions/0/alphabet",
		`  - {type: numbering, width: wide}`:                     "field.type@/actions/0/width",
		`  - {type: numbering, repeat: 0}`:                       "field.range@/actions/0/repeat",
	} {
		p, _, ps := Load(strings.NewReader(actions(chain)), YAML, "test.yaml")
		if len(ps) == 0 {
			_, ps = Compile(p)
		}
		if got := codes(ps); got != want {
			t.Errorf("%s\n got  %s\n want %s", chain, got, want)
		}
	}

	// A number the format cannot write is a problem of that file only.
	plan := preview(t, `  - {type: numbering, start: 0, format: roman}`, true, []string{"a", "b"})
	if got := issues(plan); got != "0:action.failed:error" {
		t.Errorf("got %q", got)
	}
	if plan.Items[1].To != "b_i" {
		t.Errorf("got %q", plan.Items[1].To)
	}
}

func TestRandom(t *testing.T) {
	names := []string{"a.txt", "b.txt", "c.txt"}
	first := renameAll(t, actions(`  - {type: random}`), names...)
	again := renameAll(t, actions(`  - {type: random}`), names...)
	shape := regexp.MustCompile(`^[a-c]_[a-z0-9]{8}\.txt$`)
	seen := map[string]bool{}
	for i, name := range first {
		if !shape.MatchString(name) {
			t.Errorf("unexpected name %q", name)
		}
		if name != again[i] {
			t.Errorf("not repeatable: %q then %q", name, again[i])
		}
		seen[name[2:]] = true
	}
	if len(seen) != len(names) {
		t.Errorf("values repeat: %v", first)
	}
	if other := renameAll(t, actions(`  - {type: random, seed: 1}`), names...); other[0] == first[0] {
		t.Errorf("the seed changed nothing: %q", other[0])
	}

	for chain, pattern := range map[string]string{
		`  - {type: random, length: 4, chars: digits, at: start, separator: "-"}`: `^\d{4}-a$`,
		`  - {type: random, length: 6, chars: custom, alphabet: "xy"}`:            `^a_[xy]{6}$`,
		`  - {type: random, chars: hex, length: 3, separator: ""}`:                `^a[0-9a-f]{3}$`,
		`  - {type: random, uuid: true, separator: ""}`:                           `^a[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`,
		`  - {type: template, text: "{random.string:5}{random.string:5}"}`:        `^[a-z0-9]{10}$`,
	} {
		got := renameAll(t, actions(chain), "a")[0]
		if !regexp.MustCompile(pattern).MatchString(got) {
			t.Errorf("%s\n got %q, want it to match %s", chain, got, pattern)
		}
	}

	// Ten files cannot each get their own digit out of two.
	plan := preview(t, `  - {type: random, length: 1, chars: custom, alphabet: "01", separator: ""}`, true, []string{"a", "b", "c"})
	if got := issues(plan); got != "2:action.failed:error" {
		t.Errorf("got %q", got)
	}
}

// entries builds files of one folder with dates a minute apart.
func entries(dir string, names ...string) []FileEntry {
	modified := time.Date(2024, 3, 9, 14, 5, 7, 0, time.Local)
	out := make([]FileEntry, len(names))
	for i, name := range names {
		out[i] = FileEntry{Dir: dir, Name: name, Size: int64(100 * (i + 1)),
			ModTime: modified.Add(time.Duration(i) * time.Minute), Created: modified.AddDate(-1, 0, i)}
	}
	return out
}

func renameEntries(t *testing.T, chain string, files []FileEntry) string {
	t.Helper()
	c := mustCompile(t, actions(chain))
	run := newRunState()
	out := make([]string, len(files))
	for i := range files {
		got, ps := c.rename(newFileCtx(&files[i], i, len(files), run))
		if len(ps) > 0 {
			t.Fatalf("rename %q: %v", files[i].Name, ps)
		}
		out[i] = got
	}
	return strings.Join(out, " ")
}

func TestDatesFoldersAndTemplates(t *testing.T) {
	dir := filepath.Join(string(filepath.Separator), "home", "trips", "2024 Lisbon")
	for _, c := range []struct{ name, chain, want string }{
		{"date defaults", `  - {type: add_date}`, "2024-03-09_a.jpg 2024-03-09_b.jpg"},
		{"format and place", `  - {type: add_date, format: "YYYYMMDD-hhmmss", at: end, separator: " "}`, "a 20240309-140507.jpg b 20240309-140607.jpg"},
		{"created", `  - {type: add_date, source: created, format: "D MMM YY"}`, "9 Mar 23_a.jpg 10 Mar 23_b.jpg"},
		{"offset", `  - {type: add_date, offset: "+1mo -9d +10h", format: "YYYY-MM-DD hh"}`, "2024-04-01 00_a.jpg 2024-04-01 00_b.jpg"},
		{"folder", `  - {type: add_folder_name}`, "2024 Lisbon_a.jpg 2024 Lisbon_b.jpg"},
		{"two folders at the end", `  - {type: add_folder_name, levels: 2, at: end, separator: "-"}`, "a-trips-2024 Lisbon.jpg b-trips-2024 Lisbon.jpg"},
		{"more levels than folders", `  - {type: add_folder_name, levels: 9, separator: "."}`, "home.trips.2024 Lisbon.a.jpg home.trips.2024 Lisbon.b.jpg"},
		{"template", `  - {type: template, text: "{parent}-{counter:2} of {count}"}`, "2024 Lisbon-01 of 2.jpg 2024 Lisbon-02 of 2.jpg"},
		{"template for the whole name", `  - {type: template, text: "{date:YYYYMMDD}.{ext}.bak", target: full}`, "20240309.jpg.bak 20240309.jpg.bak"},
		{"tokens anywhere", `  - {type: add_suffix, text: " ({size} bytes, {created:YYYY}, {parent:2})"}`,
			"a (100 bytes, 2023, trips).jpg b (200 bytes, 2023, trips).jpg"},
		{"fallback for a missing value", `  - {type: add_prefix, text: "{accessed|never}_{parent:9|top}_"}`, "never_top_a.jpg never_top_b.jpg"},
		{"token in a separator", `  - {type: numbering, separator: "_{ext}_"}`, "a_jpg_1.jpg b_jpg_2.jpg"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := renameEntries(t, c.chain, entries(dir, "a.jpg", "b.jpg")); got != c.want {
				t.Errorf("\n got:  %s\n want: %s", got, c.want)
			}
		})
	}

	t.Run("now", func(t *testing.T) {
		want := time.Now().Format("2006") + "_a.jpg"
		if got := renameEntries(t, `  - {type: add_date, source: now, format: YYYY}`, entries(dir, "a.jpg")); got != want {
			t.Errorf("got %q want %q", got, want)
		}
	})
	t.Run("utc", func(t *testing.T) {
		files := entries(dir, "a")
		files[0].ModTime = time.Date(2024, 1, 1, 0, 30, 0, 0, time.FixedZone("east", 3600))
		if got := renameEntries(t, `  - {type: add_date, timezone: utc}`, files); got != "2023-12-31_a" {
			t.Errorf("got %q", got)
		}
	})
	t.Run("a missing date is an error on the file", func(t *testing.T) {
		plan := preview(t, `  - {type: add_date, source: created}`, true, []string{"a"})
		if got := issues(plan); got != "0:action.failed:error" {
			t.Errorf("got %q", got)
		}
	})
	t.Run("problems", func(t *testing.T) {
		for chain, want := range map[string]string{
			`  - {type: add_date, format: "YYYY-YY"}`:            "field.format@/actions/0/format",
			`  - {type: add_date, offset: tomorrow}`:             "field.format@/actions/0/offset",
			`  - {type: template, text: "{date:YYYY-YYYY}"}`:     "token.option@/actions/0/text",
			`  - {type: template, text: "{column:0}"}`:           "token.option@/actions/0/text",
			`  - {type: template, text: "{size:kb}"}`:            "token.option@/actions/0/text",
			`  - {type: add_folder_name, separator: "{nope}"}`:   "token.unknown@/actions/0/separator",
			`  - {type: add_folder_name, levels: 0}`:             "field.range@/actions/0/levels",
			`  - {type: names_from_list, file: "/no/such/file"}`: "list.unreadable@/actions/0/file",
			`  - {type: rename_pairs}`:                           "field.required@/actions/0/pairs",
			`  - {type: rename_pairs, file: x, pairs: [[a, b]]}`: "field.conflict@/actions/0/file",
		} {
			_, ps := Compile(mustLoad(t, actions(chain)))
			if got := codes(ps); got != want {
				t.Errorf("%s\n got  %s\n want %s", chain, got, want)
			}
		}
	})
}

func writeList(t *testing.T, name, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestNamesFromList(t *testing.T) {
	lines := writeList(t, "names.txt", "\ufeffalpha\r\nbeta\n\ngamma\n")
	table := writeList(t, "names.csv", "Lisbon,2019,\"Tram, 28\"\nPorto,2021,Bridge\n")
	for _, c := range []struct{ name, chain, in, want string }{
		{"one name per line, an empty line keeps the name", `  - {type: names_from_list, file: ` + lines + `}`,
			"1.txt 2.txt 3.txt 4.txt", "alpha.txt beta.txt 3.txt gamma.txt"},
		{"prefix", `  - {type: names_from_list, file: ` + lines + `, mode: prefix}`, "1.txt 2.txt", "alpha1.txt beta2.txt"},
		{"whole name", `  - {type: names_from_list, file: ` + lines + `, target: full}`, "1.txt 2.txt", "alpha beta"},
		{"csv column", `  - {type: names_from_list, file: ` + table + `, column: 3}`, "1.jpg 2.jpg", "Tram, 28.jpg Bridge.jpg"},
		{"other columns as tokens", "  - {type: names_from_list, file: " + table + "}\n  - {type: add_suffix, text: \" {column:2} {column:9|-}\"}",
			"1.jpg 2.jpg", "Lisbon 2019 -.jpg Porto 2021 -.jpg"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := strings.Join(renameAll(t, actions(c.chain), strings.Fields(c.in)...), " "); got != c.want {
				t.Errorf("\n got:  %s\n want: %s", got, c.want)
			}
		})
	}

	plan := preview(t, `  - {type: names_from_list, file: `+table+`}`, true, []string{"1", "2", "3"})
	if got := issues(plan); got != "2:action.failed:error" {
		t.Errorf("a list that is too short: got %q", got)
	}
	// {column} with no list before it is a mistake in the chain, said once; a list after it, or one switched off, is none.
	for chain, want := range map[string]string{
		`  - {type: add_prefix, text: "{column:1}"}`:                                                                   "token.step_missing@/actions/0/text",
		"  - {type: add_prefix, text: \"{column}\"}\n  - {type: names_from_list, file: " + table + "}":                 "token.step_missing@/actions/0/text",
		"  - {type: names_from_list, file: " + table + ", enabled: false}\n  - {type: add_suffix, text: \"{column}\"}": "token.step_missing@/actions/1/text",
		`  - {type: replace_list, pairs: [[a, "{column:2}"]]}`:                                                         "token.step_missing@/actions/0/pairs/0",
		`  - {type: regex, pattern: "(?<column>a)", with: "${column}"}`:                                                "",
	} {
		_, ps := Compile(mustLoad(t, actions(chain)))
		got := ""
		for _, p := range ps {
			got += p.Code + "@" + p.Path
		}
		if got != want {
			t.Errorf("%s\n got %q, want %q", chain, got, want)
		}
	}

	// The list is read again once the file changes.
	if err := os.WriteFile(lines, []byte("delta\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := renameAll(t, actions(`  - {type: names_from_list, file: `+lines+`}`), "1.txt")[0]; got != "delta.txt" {
		t.Errorf("stale list: got %q", got)
	}
}

func TestRenamePairs(t *testing.T) {
	csv := writeList(t, "pairs.csv", "old.txt,new.txt\n\nIMG_1.jpg,\"beach, day 1.jpg\"\n")
	json := writeList(t, "pairs.json", `{"old.txt": "new.txt", "b": "c"}`)
	tsv := writeList(t, "pairs.tsv", "old.txt\tnew.txt\n")
	for _, c := range []struct{ name, chain, in, want string }{
		{"inline pairs match the whole name", `  - {type: rename_pairs, pairs: [[a.txt, b.md], [c, d]]}`, "a.txt|c|cc.txt", "b.md|d|cc.txt"},
		{"csv", `  - {type: rename_pairs, file: ` + csv + `}`, "old.txt|IMG_1.jpg|x", "new.txt|beach, day 1.jpg|x"},
		{"json", `  - {type: rename_pairs, file: ` + json + `}`, "old.txt|b", "new.txt|c"},
		{"tsv", `  - {type: rename_pairs, file: ` + tsv + `}`, "old.txt", "new.txt"},
		{"ignore case", `  - {type: rename_pairs, ignore_case: true, pairs: [[A.TXT, b.txt]]}`, "a.txt", "b.txt"},
		{"part of the name, in one pass", `  - {type: rename_pairs, match: part, pairs: [[a, b], [b, c], [".txt", ""]]}`, "aab.txt", "bbc"},
		{"part of the name: a swap", `  - {type: rename_pairs, match: part, pairs: [[a, b], [b, a]]}`, "ab", "ba"},
		{"part keeps special characters literal", `  - {type: rename_pairs, match: part, pairs: [[".", "-"], ["*", "x"]]}`, "a.b*c", "a-bxc"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := strings.Join(renameAll(t, actions(c.chain), strings.Split(c.in, "|")...), "|"); got != c.want {
				t.Errorf("\n got:  %s\n want: %s", got, c.want)
			}
		})
	}

	plan := preview(t, `  - {type: rename_pairs, on_miss: error, pairs: [[a, b]]}`, true, []string{"a", "z"})
	if got := issues(plan); got != "1:action.failed:error" {
		t.Errorf("on_miss: got %q", got)
	}
	_, ps := Compile(mustLoad(t, actions(`  - {type: rename_pairs, pairs: [[a, b], ["", c], [a, d]]}`)))
	if got := codes(ps); got != "field.required@/actions/0/pairs/1 field.conflict@/actions/0/pairs/2" {
		t.Errorf("pair problems: got %q", got)
	}
	bad := writeList(t, "bad.csv", "only-one-column\n")
	_, ps = Compile(mustLoad(t, actions(`  - {type: rename_pairs, file: `+bad+`}`)))
	if got := codes(ps); got != "list.format@/actions/0/file" {
		t.Errorf("one column: got %q", got)
	}
}

func TestOrderAndGroups(t *testing.T) {
	files := []FileEntry{
		{Dir: "/d", Name: "img10.jpg", Size: 1, ModTime: time.Unix(300, 0)},
		{Dir: "/d", Name: "IMG2.jpg", Size: 3, ModTime: time.Unix(100, 0)},
		{Dir: "/d", Name: "img2.raw", Size: 2, ModTime: time.Unix(200, 0)},
		{Dir: "/d", Name: "img1.jpg", Size: 4, ModTime: time.Unix(400, 0)},
	}
	run := func(header, chain string) string {
		c := mustCompile(t, "version: 1\n"+header+"actions:\n"+chain)
		plan := c.Preview(Input{Files: files, Folders: map[string]Folder{"/d": {CaseSensitive: true}}})
		var parts []string
		for _, item := range plan.Items {
			parts = append(parts, item.From+">"+item.To)
		}
		return strings.Join(parts, " ")
	}
	number := `  - {type: template, text: "{counter}"}` + "\n"
	for _, c := range []struct{ name, header, want string }{
		{"as given", "", "img10.jpg>1.jpg IMG2.jpg>2.jpg img2.raw>3.raw img1.jpg>4.jpg"},
		{"by name, the way people count", "order_by: name\n", "img1.jpg>1.jpg IMG2.jpg>2.jpg img2.raw>3.raw img10.jpg>4.jpg"},
		{"by name, backwards", "order_by: -name\n", "img10.jpg>1.jpg img2.raw>2.raw IMG2.jpg>3.jpg img1.jpg>4.jpg"},
		{"by date", "order_by: modified\n", "IMG2.jpg>1.jpg img2.raw>2.raw img10.jpg>3.jpg img1.jpg>4.jpg"},
		{"by size, largest first", "order_by: -size\n", "img1.jpg>1.jpg IMG2.jpg>2.jpg img2.raw>3.raw img10.jpg>4.jpg"},
	} {
		if got := run(c.header, number); got != c.want {
			t.Errorf("%s\n got:  %s\n want: %s", c.name, got, c.want)
		}
	}
	// Files that share a name move together and count once.
	grouped := []FileEntry{{Dir: "/d", Name: "b.jpg"}, {Dir: "/d", Name: "a.jpg"}, {Dir: "/d", Name: "a.raw"}, {Dir: "/e", Name: "a.xmp"}, {Dir: "/d", Name: "a"}}
	files = grouped
	want := "a>photo_1 a.jpg>photo_1.jpg a.raw>photo_1.raw a.xmp>photo_2.xmp b.jpg>photo_3.jpg"
	if got := run("order_by: name\ngroup_by_stem: true\n", `  - {type: template, text: "photo_{counter}"}`+"\n"); got != want {
		t.Errorf("group_by_stem\n got:  %s\n want: %s", got, want)
	}
	// A follower keeps what the chain did to its own extension.
	want = "a>p1 a.jpg>p1.JPG a.raw>p1.RAW a.xmp>p2.XMP b.jpg>p3.JPG"
	if got := run("order_by: name\ngroup_by_stem: true\n", `  - {type: template, text: "p{counter}"}`+"\n"+`  - {type: extension, mode: upper}`+"\n"); got != want {
		t.Errorf("group_by_stem with an extension change\n got:  %s\n want: %s", got, want)
	}
	// A counter that skips numbers still gives a pair one number.
	want = "a>a_1 a.jpg>a_1.jpg a.raw>a_1.raw a.xmp>a_3.xmp b.jpg>b_4.jpg"
	if got := run("order_by: name\ngroup_by_stem: true\n", `  - {type: numbering, skip: "2", width: 0}`+"\n"); got != want {
		t.Errorf("group_by_stem with skip\n got:  %s\n want: %s", got, want)
	}
	if _, ps := Compile(mustLoad(t, "version: 1\norder_by: colour\nactions: []\n")); codes(ps) != "field.enum@/order_by" {
		t.Errorf("order_by: got %q", codes(ps))
	}
}

// With a selection, only the marked files are renamed and numbered; the
// others stay in the plan under their own names, where a new name that
// is already theirs is caught.
func TestSelectedFilesOnly(t *testing.T) {
	chain := mustCompile(t, actions(`  - {type: template, text: "pic_{counter}_of_{count}"}`))
	files := []FileEntry{{Dir: "/d", Name: "a.jpg"}, {Dir: "/d", Name: "b.jpg"}, {Dir: "/d", Name: "c.jpg"}, {Dir: "/d", Name: "pic_2_of_2.jpg"}}
	plan := chain.Preview(Input{Files: files, Selected: []bool{true, false, true, false}})
	var got []string
	for _, item := range plan.Items {
		got = append(got, item.To)
	}
	if want := "pic_1_of_2.jpg b.jpg pic_2_of_2.jpg pic_2_of_2.jpg"; strings.Join(got, " ") != want {
		t.Errorf("got %q, want %q", strings.Join(got, " "), want)
	}
	if plan.Changes() != 2 {
		t.Errorf("%d changes, want 2", plan.Changes())
	}
	if issues := plan.Items[2].Issues; len(issues) != 1 || issues[0].Code != "name.exists" {
		t.Errorf("taking the name of a file that is not selected: %+v", issues)
	}
	if len(plan.Items[0].Issues)+len(plan.Items[1].Issues)+len(plan.Items[3].Issues) != 0 {
		t.Errorf("only the clash should be reported: %+v", plan.Problems())
	}

	// Nothing selected: nothing changes.
	if plan := chain.Preview(Input{Files: files, Selected: make([]bool, len(files))}); plan.Changes() != 0 {
		t.Errorf("%d changes with nothing selected", plan.Changes())
	}
}
