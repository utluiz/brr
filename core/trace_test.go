package core

import (
	"slices"
	"strings"
	"testing"
)

// shown writes marks so that a test can read them: [removed], {added},
// ~changed~ and <moved>, each with the number of its step where a test
// asks for them.
func shown(marks []Mark, steps bool) string {
	var b strings.Builder
	for _, m := range marks {
		open, shut := "", ""
		switch m.Kind {
		case MarkRemoved:
			open, shut = "[", "]"
		case MarkAdded:
			open, shut = "{", "}"
		case MarkChanged:
			open, shut = "~", "~"
		case MarkMoved:
			open, shut = "<", ">"
		}
		b.WriteString(open + m.Text + shut)
		if steps && m.Kind != MarkKept {
			b.WriteString(string(rune('₀' + m.Step)))
		}
	}
	return b.String()
}

// traced runs a chain over names with every character followed, and
// returns each name as "old → new", marked.
func traced(t *testing.T, yaml string, steps bool, names ...string) []string {
	t.Helper()
	chain := mustCompile(t, yaml)
	in := Input{Track: true}
	for _, name := range names {
		in.Files = append(in.Files, FileEntry{Dir: "/d", Name: strings.TrimSuffix(name, "/"), IsDir: strings.HasSuffix(name, "/")})
	}
	plan := chain.Preview(in)
	out := make([]string, len(plan.Items))
	for i, it := range plan.Items {
		if it.FromMarks == nil {
			out[i] = it.From + " → " + it.To + " (not marked)"
			continue
		}
		out[i] = shown(it.FromMarks, steps) + " → " + shown(it.ToMarks, steps)
	}
	return out
}

func TestTraceMarksWhatEachStepDid(t *testing.T) {
	cases := []struct {
		name, chain, in, want string
	}{
		// What comparing two names cannot tell.
		{"the second of three equal texts", `- {type: remove, text: "a-", occurrence: 2}`, "a-a-a-b.txt", "a-[a-]a-b.txt → a-a-b.txt"},
		{"a number that looks like the date", `- {type: template, text: "a {counter}"}`, "Shot 2016-04-12 at 3.15.04.png", "[Shot 2016-04-12 at 3.15.04].png → {a 1}.png"},
		{"text taken out and the same text put in", "- {type: remove_prefix, text: IMG}\n- {type: add_suffix, text: IMG}", "IMG_1.jpg", "[IMG]_1.jpg → _1{IMG}.jpg"},
		{"text put in and taken out again", "- {type: add_prefix, text: new_}\n- {type: remove, text: ew_I}", "IMG.jpg", "[I]MG.jpg → {n}MG.jpg"},
		{"an edit of an edit", "- {type: remove_chars, count: 3, at: 1}\n- {type: remove_chars, count: 2}", "abcdefgh.txt", "[a][bcd][e]fgh.txt → fgh.txt"},

		// Added and removed.
		{"prefix and suffix", "- {type: add_prefix, text: a_}\n- {type: add_suffix, text: _z}", "x.txt", "x.txt → {a_}x{_z}.txt"},
		{"replace", `- {type: replace, find: IMG, with: Photo}`, "IMG_0001.jpg", "[IMG]_0001.jpg → {Photo}_0001.jpg"},
		{"insert at a position", `- {type: insert, text: "-", at: 2}`, "abcd.txt", "abcd.txt → ab{-}cd.txt"},
		{"insert over what is there", `- {type: insert, text: "XY", at: 1, overwrite: true}`, "abcd.txt", "a[bc]d.txt → a{XY}d.txt"},
		{"strip digits", `- {type: strip, class: digits}`, "a1b22c.txt", "a[1]b[22]c.txt → abc.txt"},
		{"truncate", `- {type: truncate, max: 3}`, "abcdef.txt", "abc[def].txt → abc.txt"},
		{"crop", `- {type: crop, before: "-", after: "_"}`, "x-keep_y.txt", "[x-]keep[_y].txt → keep.txt"},
		{"pad", `- {type: pad, width: 4}`, "7.txt", "7.txt → {000}7.txt"},
		{"numbering", `- {type: numbering, width: 2}`, "a.txt", "a.txt → a{_01}.txt"},
		{"a new extension", `- {type: extension, mode: set, text: jpeg}`, "a.jpg", "a.[jpg] → a.{jpeg}"},
		{"an extension where there was none", `- {type: extension, mode: set, text: txt}`, "notes", "notes → notes{.txt}"},
		{"the extension removed", `- {type: extension, mode: remove}`, "a.b.txt", "a.b[.txt] → a.b"},
		{"within a part of the name", `- {type: remove, text: a, within: "\\(.*\\)"}`, "a(aba)a.txt", "a([a]b[a])a.txt → a(b)a.txt"},
		{"a regular expression", `- {type: regex, pattern: "\\d+", with: "#"}`, "a12b3.txt", "a[12]b[3].txt → a{#}b{#}.txt"},
		{"clean", `- {type: clean}`, " a  b .txt", "[ ]a [ ]b[ ].txt → a b.txt"},
		{"names from a pair", `- {type: rename_pairs, pairs: [[a.txt, b.txt]]}`, "a.txt", "[a.txt] → {b.txt}"},

		// Changed: the same text, written another way.
		{"lower case", `- {type: case, to: lower}`, "IMG_ab.JPG", "~IMG~_ab.JPG → ~img~_ab.JPG"},
		{"title case", `- {type: case, to: title}`, "my file.txt", "~m~y ~f~ile.txt → ~M~y ~F~ile.txt"},
		{"snake case", `- {type: case, to: snake}`, "My File.txt", "~M~y~ F~ile.txt → ~m~y~_f~ile.txt"},
		{"the extension in lower case", `- {type: extension, mode: lower}`, "a.JPG", "a.~JPG~ → a.~jpg~"},
		{"a date in another format", `- {type: reformat_date, to: "D MMM YYYY"}`, "x 2024-03-05.txt", "x ~2024-03-05~.txt → x ~5 Mar 2024~.txt"},
		{"a date in a format of the same length", `- {type: reformat_date, to: "D MMM YYYY"}`, "x 2024-10-02.txt", "x ~2024-10-02~.txt → x ~2 Oct 2024~.txt"},
		{"the day and the month of a date", `- {type: reformat_date, from: "DD-MM-YYYY", to: "MM-DD-YYYY"}`, "05-03-2024.txt", "~05-03-2024~.txt → ~03-05-2024~.txt"},
		{"a number", `- {type: renumber, add: 1}`, "a009.txt", "a0~09~.txt → a0~10~.txt"},
		{"accents", `- {type: transliterate}`, "café.txt", "caf~é~.txt → caf~e~.txt"},
		{"web codes", `- {type: decode}`, "a%20b%41.txt", "a~%20~b~%41~.txt → a~ ~b~A~.txt"},
		{"separators", `- {type: clean, separators_to_spaces: true}`, "a_b.c.txt", "a~_~b~.~c.txt → a~ ~b~ ~c.txt"},
		{"upper and back", "- {type: case, to: upper}\n- {type: case, to: lower}\n- {type: add_prefix, text: x}", "ab.txt", "ab.txt → {x}ab.txt"},
		{"a date in another format and back", "- {type: reformat_date, to: \"D MMM YYYY\"}\n- {type: reformat_date, from: \"D MMM YYYY\", to: \"YYYY-MM-DD\"}\n- {type: add_suffix, text: z}", "x 2024-03-05.txt", "x 2024-03-05.txt → x 2024-03-05{z}.txt"},
		{"letters beside a byte that is no character", `- {type: case, to: upper}`, "a\xffb.txt", "~a~\ufffd~b~.txt → ~A~\ufffd~B~.txt"},
		{"the same letters in another form", `- {type: unicode_normalize, form: nfd}`, "caf\u00e9.txt", "caf\u00e9.txt → cafe\u0301.txt (not marked)"},

		// Text written where the same text was is kept.
		{"one separator for each run of them", `- {type: regex, pattern: "[-_ ]+", with: "_"}`, "a_b-c d.txt", "a_b[-]c[ ]d.txt → a_b{_}c{_}d.txt"},
		{"the extension that is there", "- {type: extension, mode: set, text: jpg}\n- {type: add_prefix, text: x}", "a.jpg", "a.jpg → {x}a.jpg"},

		// Moved.
		{"swap", `- {type: swap, separator: " - "}`, "Artist - Title.mp3", "<Artist> - <Title>.mp3 → <Title> - <Artist>.mp3"},
		{"move a part", `- {type: move_part, find: IMG_, to: end}`, "IMG_2024.jpg", "<IMG_>2024.jpg → 2024<IMG_>.jpg"},
		{"rearrange", `- {type: rearrange, split: "_", to: "$2_$1"}`, "ab_cde.txt", "<ab>[_]cde.txt → cde{_}<ab>.txt"},
		{"groups of a regular expression", `- {type: regex, pattern: "(\\d+)-(\\w+)", with: "$2-$1"}`, "12-abc.txt", "<12>[-]abc.txt → abc{-}<12>.txt"},
		{"swapped and swapped back", "- {type: swap, separator: \"-\"}\n- {type: swap, separator: \"-\"}\n- {type: add_suffix, text: \"!\"}", "a-b.txt", "a-b.txt → a-b{!}.txt"},
		{"moved to where it is once the rest is removed", "- {type: move_part, find: IMG_, to: end}\n- {type: remove, text: \"2024\"}", "IMG_2024.jpg", "IMG_[2024].jpg → IMG_.jpg"},
		{"three parts the other way round", `- {type: rearrange, split: "-", to: "$3-$2-$1"}`, "a-b-c.txt", "a[-]<b>[-]<c>.txt → <c>{-}<b>{-}a.txt"},
		{"a group written twice", `- {type: regex, pattern: "(b)", with: "$1$1"}`, "abc.txt", "a<b>c.txt → a<b>bc.txt"},

		// {name} and {ext} bring the old name back.
		{"the old name in a new one", `- {type: template, text: "{counter}_{name}"}`, "IMG.jpg", "IMG.jpg → {1_}IMG.jpg"},
		{"a part of the old name", `- {type: template, text: "{name:2:}-{name:2}"}`, "abcd.txt", "ab<cd>.txt → <cd>{-}ab.txt"},
		{"the old name after it was edited", "- {type: remove, text: b}\n- {type: template, text: \"{name}\"}\n- {type: add_suffix, text: z}", "abc.txt", "abc.txt → abc{z}.txt"},
		{"the old name after the name", `- {type: add_suffix, text: "{name}"}`, "abc.txt", "<abc>.txt → abc<abc>.txt"},
		{"the old name before the name", `- {type: add_prefix, text: "{name}_"}`, "abc.txt", "<abc>.txt → <abc>{_}abc.txt"},
		{"the extension in the name", `- {type: template, text: "{name}_{ext}"}`, "IMG.JPG", "IMG.<JPG> → IMG{_}<JPG>.JPG"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := traced(t, actions(c.chain), false, c.in)[0]; got != c.want {
				t.Errorf("\nchain:\n%s\n got:  %s\n want: %s", c.chain, got, c.want)
			}
		})
	}
}

// Each mark names the step that made it, counted with the steps that are
// switched off.
func TestTraceNamesTheStep(t *testing.T) {
	chain := actions(`- {type: remove, text: IMG_}
- {type: add_prefix, text: x, enabled: false}
- {type: case, to: upper}
- {type: add_suffix, text: _v2}
- {type: remove, text: "00"}`)
	if got, want := traced(t, chain, true, "IMG_a001.jpg")[0], "[IMG_]₀~a~₂[00]₄1.jpg → ~A~₂1{_v2}₃.jpg"; got != want {
		t.Errorf("\n got:  %s\n want: %s", got, want)
	}
}

// Text that moved names the step that moved it, not one that moved other
// text after it or wrote it another way.
func TestTraceNamesTheStepThatMoved(t *testing.T) {
	cases := []struct {
		name, chain, in, want string
	}{
		{"two steps that each move a part", "- {type: regex, pattern: \"(\\\\d+)-(abc)\", with: \"$2-$1\"}\n- {type: regex, pattern: \"(x)-(y)\", with: \"$2-$1\"}",
			"12-abc_x-y.txt", "<12>₀[-]₀abc_x[-]₁<y>₁.txt → abc{-}₀<12>₀_<y>₁{-}₁x.txt"},
		{"the old name written a second time", `- {type: add_suffix, text: "{name}"}`, "abc.txt", "<abc>₀.txt → abc<abc>₀.txt"},
		{"a date rewritten, moved and written back", "- {type: reformat_date, to: \"D MMM YYYY\"}\n- {type: swap, separator: \" \", occurrence: 1}\n- {type: reformat_date, from: \"D MMM YYYY\", to: \"YYYY-MM-DD\"}",
			"x 2024-03-05.txt", "<x>₁ <2024-03-05>₁.txt → <2024-03-05>₁ <x>₁.txt"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := traced(t, actions(c.chain), true, c.in)[0]; got != c.want {
				t.Errorf("\nchain:\n%s\n got:  %s\n want: %s", c.chain, got, c.want)
			}
		})
	}
}

// A step that does not say what it did is compared with what it was
// given: the marks still spell the names.
func TestTraceOfAStepThatSaysNothing(t *testing.T) {
	tr, cells := newTracer("abc def")
	cells = tr.follow(cells, "abc def", "abc xyz def", 0)
	cells = tr.follow(cells, "abc xyz def", "xyz def", 1)
	tr.sweep(1, cells)
	from, to := tr.marks(cells, []rune("xyz def"))
	if got, want := shown(from, true)+" → "+shown(to, true), "[abc ]₁def → {xyz }₀def"; got != want {
		t.Errorf("\n got:  %s\n want: %s", got, want)
	}
	// What a step says is taken only as far as it gives the step's text.
	tr, cells = newTracer("abc")
	tr.passes = []pass{{in: "abc", segs: []seg{{kind: segKeep, from: 0, to: 9}}}}
	cells = tr.follow(cells, "abc", "abcd", 0)
	if from, to := tr.marks(cells, []rune("abcd")); shown(from, false)+" → "+shown(to, false) != "abc → abc{d}" {
		t.Errorf("got %s → %s", shown(from, false), shown(to, false))
	}
}

// Files that move together take the name of the first: its marks too.
func TestTraceOfFilesThatMoveTogether(t *testing.T) {
	chain := "version: 1\ngroup_by_stem: true\nactions:\n- {type: replace, find: IMG, with: Photo}\n- {type: extension, mode: lower}\n"
	got := traced(t, chain, false, "IMG_1.JPG", "IMG_1.RAW")
	want := []string{"[IMG]_1.~JPG~ → {Photo}_1.~jpg~", "[IMG]_1.~RAW~ → {Photo}_1.~raw~"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("\n got:  %s\n want: %s", strings.Join(got, "\n      "), strings.Join(want, "\n      "))
	}
	// The first keeps its name, and the one that follows changes its extension.
	chain = "version: 1\ngroup_by_stem: true\nactions:\n- {type: extension, mode: lower}\n"
	got = traced(t, chain, false, "a.jpg", "a.RAW")
	want = []string{"a.jpg → a.jpg (not marked)", "a.~RAW~ → a.~raw~"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("\n got:  %s\n want: %s", strings.Join(got, "\n      "), strings.Join(want, "\n      "))
	}
	// The name of the first holds its extension, which the one that follows
	// does not have: its marks cannot be made from those of the two.
	chain = "version: 1\ngroup_by_stem: true\nactions:\n- {type: template, text: \"{name}_{ext}\"}\n"
	got = traced(t, chain, false, "IMG.JPG", "IMG.RAW")
	want = []string{"IMG.<JPG> → IMG{_}<JPG>.JPG", "IMG.RAW → IMG_JPG.RAW (not marked)"}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("\n got:  %s\n want: %s", strings.Join(got, "\n      "), strings.Join(want, "\n      "))
	}
}

// A text rewritten many times over stands for no more of the old name
// than the old name has.
func TestTraceOfTextRewrittenOften(t *testing.T) {
	tr, cells := newTracer("2024-03-05")
	text := "2024-03-05"
	for step := range 40 {
		next := "05.03.2024"
		if step%2 == 1 {
			next = "5 Mar 2024"
		}
		e := &edit{tr: tr, in: text, n: runeLen(text)}
		e.rewrite(0, e.n, next)
		e.done()
		cells = tr.follow(cells, text, next, step)
		text = next
	}
	for _, c := range cells {
		if len(c.more) >= len(tr.old) {
			t.Fatalf("a character stands for %d others of a name of %d", len(c.more), len(tr.old))
		}
	}
}

// TrackLimit is how many of the items that change are marked.
func TestTraceStopsAtItsLimit(t *testing.T) {
	chain := mustCompile(t, actions(`- {type: remove, text: a}`))
	in := Input{Track: true, TrackLimit: 2}
	for _, name := range []string{"a1", "b", "a2", "a3"} {
		in.Files = append(in.Files, FileEntry{Dir: "/d", Name: name})
	}
	var got []bool
	for _, it := range chain.Preview(in).Items {
		got = append(got, it.FromMarks != nil)
	}
	if want := []bool{true, false, true, false}; !slices.Equal(got, want) {
		t.Errorf("marked: %v, want %v", got, want)
	}
}

// Without Track a preview follows nothing and marks nothing.
func TestNoTraceUnlessAsked(t *testing.T) {
	chain := mustCompile(t, actions(`- {type: add_prefix, text: a}`))
	plan := chain.Preview(Input{Files: []FileEntry{{Dir: "/d", Name: "x.txt"}}})
	if it := plan.Items[0]; it.To != "ax.txt" || it.FromMarks != nil || it.ToMarks != nil {
		t.Errorf("got %+v", it)
	}
}

func BenchmarkPreview(b *testing.B) {
	chain, _ := Compile(mustLoadB(b, actions(`- {type: replace, find: IMG, with: Photo}
- {type: case, to: lower}
- {type: numbering}
- {type: reformat_date, to: "D MMM YYYY"}`)))
	var files []FileEntry
	for i := range 5000 {
		files = append(files, FileEntry{Dir: "/d", Name: "IMG_2024-03-05 Holiday " + string(rune('a'+i%26)) + ".JPG"})
	}
	for _, track := range []bool{false, true} {
		b.Run(map[bool]string{false: "plain", true: "tracked"}[track], func(b *testing.B) {
			for range b.N {
				chain.Preview(Input{Files: files, Track: track})
			}
		})
	}
}

func mustLoadB(b *testing.B, yaml string) *Protocol {
	p, _, ps := Load(strings.NewReader(yaml), YAML, "test.yaml")
	if len(ps) > 0 {
		b.Fatalf("load: %v", ps)
	}
	return p
}
