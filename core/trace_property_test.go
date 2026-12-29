package core

import (
	"flag"
	"fmt"
	"math/rand"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// The property test of the trace (trace.go): random chains over random
// names, each previewed twice, without and with every character followed.
//   - Following changes nothing else: the names, the problems and the
//     counts of the steps are the same.
//   - The marks spell the two names, in the form the steps see them.
//   - The marks agree with each other: see checkItemMarks.
//
// More runs: go test ./core/ -run TestTraceProperty -args -trace.runs=200000 -trace.seed=1
var (
	traceRuns = flag.Int("trace.runs", 4000, "iterations of the property test of the trace")
	traceSeed = flag.Int64("trace.seed", 1, "first seed of the property test of the trace")
)

func pick(r *rand.Rand, of ...string) string { return of[r.Intn(len(of))] }

// Texts that a random name is made of, and a random step looks for.
var traceAtoms = []string{
	"a", "b", "ab", "A", "B", "c", "IMG", "img", "x", "y", "Artist", "title", "myFile", "the", "The",
	"1", "2", "12", "007", "2024-03-05", "2024-10-02", "05.03.2024", "20240305",
	" ", "  ", "_", "-", " - ", ".", "(", ")", "[x]", "%20", "%C3%A9", "%2F", "%zz", ":", "*",
	"\u00e9", "e\u0301", "\u00c9", "\u00df", "\u00e6", "\u65e5", "\uff21", "q\u0301", "\u01c5",
	"\U0001F600", "\U0001F468\u200d\U0001F469\u200d\U0001F467", "\u00a9\ufe0f",
}

var traceExts = []string{"", "", ".txt", ".JPG", ".jpg", ".tar.gz", ".a", ".jpg.JPG", ".", ".\u00e9"}

func randTraceName(r *rand.Rand) string {
	var b strings.Builder
	if r.Intn(15) == 0 {
		b.WriteString(".")
	}
	for range 1 + r.Intn(5) {
		b.WriteString(traceAtoms[r.Intn(len(traceAtoms))])
	}
	b.WriteString(traceExts[r.Intn(len(traceExts))])
	name := b.String()
	if r.Intn(8) == 0 {
		name = norm.NFD.String(name)
	}
	if r.Intn(30) == 0 {
		// A byte that is no character, as a name on some disks has.
		at := r.Intn(len(name) + 1)
		for at < len(name) && !utf8.RuneStart(name[at]) {
			at++
		}
		name = name[:at] + "\xff" + name[at:]
	}
	if name == "." || name == ".." || strings.ContainsAny(name, "/") {
		return "z"
	}
	return name
}

// randTraceStep writes one step of a chain, in YAML. It reports whether
// the step can write a character of the name twice, or a character of the
// old name where the name no longer has it: {name}, {ext}, a group of a
// match.
func randTraceStep(r *rand.Rand) (step string, copies bool) {
	q := strconv.Quote
	text := func() string { return q(traceAtoms[r.Intn(len(traceAtoms))]) }
	maybe := func(s string) string {
		if r.Intn(2) == 0 {
			return s
		}
		return ""
	}
	occ := func() string {
		return pick(r, "", "", ", occurrence: first", ", occurrence: last", ", occurrence: all", ", occurrence: 2", ", occurrence: -2")
	}
	at := func() string { return pick(r, "start", "end", "0", "1", "2", "3", "-1", "-2", "99") }
	token := func() string {
		return q(pick(r, "{name}", "{ext}", "{name:2}", "{name:-2}", "{name:1:3}", "{name}{name}", "{name}_{ext}", "{ext|none}", "{counter}", "{counter:3}_{name}", "{count}", "{parent}", "{name:1:}-{name:1}"))
	}
	added := func() string {
		if r.Intn(4) == 0 {
			copies = true
			return token()
		}
		return text()
	}
	pattern := func() string {
		return q(pick(r, `\d+`, `(\w)(\w)`, `[-_ ]+`, `\s+`, `(?<=a)b`, `a(?=(b))`, `^`, `$`, `(.)(.)(.)`, `.`, `[a-z]+`, `(\d+)-(\d+)-(\d+)`, `(?<w>[A-Za-z]+)`, `\p{L}`, `\(.*?\)`, `b*`, `(a)|(b)`, `\.`))
	}
	with := func() string {
		copies = true
		return q(pick(r, "$2$1", "$1$1", "#", "$0$0", "$0", "", "$1-{counter}", " ", "_", "$1", "{name}", "x$0y", "$3.$2.$1", "-"))
	}
	var s string
	switch r.Intn(34) {
	case 0:
		s = "type: replace, find: " + text() + ", with: " + added() + maybe(", ignore_case: true") + maybe(", whole_words: true") + occ() + pick(r, "", "", ", where: start", ", where: end")
	case 1:
		copies = true
		s = "type: replace, wildcards: true, find: " + q(pick(r, "a*", "*b", "?", "a?b", "*-*", "I*G", "*")) + ", with: " + q(pick(r, "$1", "x", "$1$1", "", "[$1]")) + occ()
	case 2:
		s = "type: regex, pattern: " + pattern() + ", with: " + with() + maybe(", ignore_case: true") + occ()
	case 3:
		s = "type: add_prefix, text: " + added()
	case 4:
		s = "type: add_suffix, text: " + added()
	case 5:
		s = "type: insert, text: " + text() + pick(r, ", at: "+at(), ", at: "+at()+", overwrite: true", ", before: "+text()+occ(), ", after: "+text()+occ(), ", every: "+pick(r, "1", "2", "3"))
	case 6:
		s = "type: remove, text: " + text() + maybe(", ignore_case: true") + occ()
	case 7:
		s = "type: remove, wildcards: true, text: " + q(pick(r, "a*", "?b", "*-", "(*)")) + occ()
	case 8:
		s = "type: " + pick(r, "remove_prefix", "remove_suffix") + ", text: " + text() + maybe(", ignore_case: true")
	case 9:
		s = "type: remove_chars, count: " + pick(r, "1", "2", "5") + maybe(", from: end") + maybe(", at: "+pick(r, "1", "2", "9"))
	case 10:
		s = "type: case, to: " + pick(r, "lower", "upper", "title", "sentence", "invert", "first_letter", "camel", "pascal", "snake", "kebab") +
			maybe(", exceptions: "+q(pick(r, "IMG, iPad", "a", "The, myFile", "\u00c9"))) + maybe(", small_words: \"the, a\"") + maybe(", delimiters: \" -_\"")
	case 11:
		s = "type: strip, class: " + q(pick(r, "digits", "letters", "upper", "lower", "symbols", "brackets", "spaces", "emoji", "digits, spaces", "custom")) +
			pick(r, "", ", where: leading", ", where: trailing") + maybe(", keep_only: true")
		if strings.Contains(s, "custom") {
			s += ", chars: " + q(pick(r, "ab", "\u00e9-", "_ .", "\U0001F600"))
		}
	case 12:
		s = "type: clean" + maybe(", trim: true") + maybe(", collapse_spaces: true") + maybe(", separators_to_spaces: true") + maybe(", split_camel_case: true") + maybe(", remove_bracketed: true") + maybe(", duplicate_words: true")
	case 13:
		s = "type: crop" + pick(r, ", before: "+text(), ", after: "+text(), ", before: "+text()+", after: "+text()) + maybe(", keep_marker: true") + pick(r, "", ", occurrence: last", ", occurrence: 2") + maybe(", ignore_case: true")
	case 14:
		s = "type: move_part" + pick(r, ", find: "+text(), ", count: "+pick(r, "1", "2", "4")+maybe(", at: "+pick(r, "1", "2", "-2"))) + pick(r, "", ", to: "+at(), ", before: "+text(), ", after: "+text())
	case 15:
		s = "type: swap, separator: " + text() + occ()
	case 16:
		copies = true
		s = "type: rearrange" + pick(r, ", split: "+text(), ", pattern: "+pattern()) + ", to: " + q(pick(r, "$2_$1", "$1", "$-1 $1", "$0$0", "$2", "$3-$2-$1", "x", "$1$1", "$1{name}"))
	case 17:
		s = "type: truncate, max: " + pick(r, "1", "3", "6") + maybe(", from: start")
	case 18:
		s = "type: pad, width: " + pick(r, "2", "6", "12") + maybe(", fill: "+q(pick(r, "x", " ", "\u00e9"))) + maybe(", side: right")
	case 19:
		s = "type: renumber" + pick(r, ", add: 1", ", add: -3", ", add: 95", ", set: \"7\"", ", set: \"007\"", ", width: 4", ", add: 1, width: 1") + occ()
	case 20:
		s = "type: replace_list, pairs: [[" + text() + ", " + added() + "], [" + text() + ", " + text() + "]]" + maybe(", ignore_case: true") + maybe(", whole_words: true")
	case 21:
		s = "type: extension, mode: " + pick(r, "lower", "upper", "remove", "dedupe", "set, text: "+pick(r, "jpg", "txt", ".JPEG", "\"{ext}x\"", "\u00e9"), "append, text: "+pick(r, "bak", ".gz"))
	case 22:
		s = "type: sanitize" + pick(r, "", ", for: windows", ", for: macos") + pick(r, "", ", with: \"\"", ", with: \"--\"")
	case 23:
		s = "type: transliterate"
	case 24:
		s = "type: unicode_normalize, form: " + pick(r, "nfc", "nfd", "nfkc", "nfkd")
	case 25:
		s = "type: decode"
	case 26:
		s = "type: reformat_date, to: " + q(pick(r, "D MMM YYYY", "YYYYMMDD", "DD.MM.YYYY", "YYYY-MM-DD", "MM-DD-YYYY", "YY")) + maybe(", shift: \"+1d\"")
	case 27:
		s = "type: numbering" + pick(r, "", ", width: 3", ", at: start", ", at: 1", ", format: roman", ", separator: \"\"", ", reset_per: extension")
	case 28:
		s = "type: random, length: 3" + pick(r, "", ", at: start", ", at: 2", ", uuid: true")
	case 29:
		s = "type: add_date" + pick(r, "", ", at: end", ", at: 1", ", format: \"YYYYMMDD\"")
	case 30:
		s = "type: add_folder_name" + pick(r, "", ", at: end", ", at: 2", ", levels: 2")
	case 31:
		copies = true
		s = "type: template, text: " + q(pick(r, "{name}", "{counter}_{name}", "{name}_{ext}", "x", "", "{name:2:}-{name:2}", "{name}{name}", "{ext}", "a {counter}", "{name:-3}"))
	case 32:
		// The new text in the form the steps see: this action takes it as it
		// is written, and the same text in another form is another text.
		s = "type: rename_pairs, pairs: [[" + text() + ", " + q(norm.NFC.String(traceAtoms[r.Intn(len(traceAtoms))])) + "], [\"a.txt\", \"b.txt\"]]" + pick(r, "", ", match: part", ", match: part, ignore_case: true")
	case 33:
		s = "type: move_part, find: " + text() + ", to: end"
	}
	switch r.Intn(12) {
	case 0:
		s += ", target: extension"
	case 1:
		s += ", target: full"
	}
	if r.Intn(8) == 0 {
		s += ", within: " + q(pick(r, `\d+`, `\(.*?\)`, `[a-z]+`, `^.`, `..$`, `\w+`, `.`))
	}
	if r.Intn(10) == 0 {
		s += ", only_if: " + q(pick(r, `\d`, `^a`, `\.txt$`, `[A-Z]`, ` `))
	}
	if r.Intn(15) == 0 {
		s += ", enabled: false"
	}
	return "- {" + s + "}\n", copies
}

// textOf joins the characters of the marks of some kinds.
func textOf(marks []Mark, kinds ...MarkKind) string {
	var b strings.Builder
	for _, m := range marks {
		for _, k := range kinds {
			if m.Kind == k {
				b.WriteString(m.Text)
			}
		}
	}
	return b.String()
}

// subsequence reports whether the characters of a are in b, in that order.
func subsequence(a, b string) bool {
	x, y := []rune(a), []rune(b)
	i := 0
	for _, r := range y {
		if i < len(x) && x[i] == r {
			i++
		}
	}
	return i == len(x)
}

// sortedRunes returns the characters of a text in order, to compare two
// texts by the characters they have.
func sortedRunes(s string) string {
	runes := []rune(s)
	for i := 1; i < len(runes); i++ {
		for j := i; j > 0 && runes[j] < runes[j-1]; j-- {
			runes[j], runes[j-1] = runes[j-1], runes[j]
		}
	}
	return string(runes)
}

// checkItemMarks returns what is wrong with the marks of an item, or "".
// ran says, for each step of the chain, whether it changed a name; copies
// that a step can write a character twice (see randTraceStep), where the
// two names need not have the same characters kept and moved.
func checkItemMarks(it *PlanItem, ran []int, copies, follows bool) string {
	// The names as the steps see them, character by character: a byte
	// that is no character is the character that stands for one.
	from, to := string([]rune(norm.NFC.String(it.From))), string([]rune(norm.NFC.String(it.To)))
	if it.FromMarks == nil && it.ToMarks == nil {
		// A file that takes the name of another has no marks where they
		// cannot be made from those of the two.
		if from != to && !follows {
			return "the name changes and is not marked"
		}
		return ""
	}
	if it.FromMarks == nil || (it.ToMarks == nil && to != "") {
		return "only one of the two names is marked"
	}
	if !it.Changed() {
		return "a name that stays is marked"
	}
	if got := textOf(it.FromMarks, MarkKept, MarkRemoved, MarkAdded, MarkChanged, MarkMoved); got != from {
		return fmt.Sprintf("the marks of the old name spell %q", got)
	}
	if got := textOf(it.ToMarks, MarkKept, MarkRemoved, MarkAdded, MarkChanged, MarkMoved); got != to {
		return fmt.Sprintf("the marks of the new name spell %q", got)
	}
	marked := false
	for side, marks := range [][]Mark{it.FromMarks, it.ToMarks} {
		for i, m := range marks {
			switch {
			case m.Text == "":
				return "a mark without text"
			case i > 0 && marks[i-1].Kind == m.Kind && marks[i-1].Step == m.Step:
				return "two marks that are one"
			case m.Kind == MarkKept && m.Step != -1:
				return "a kept text with a step"
			case m.Kind != MarkKept && (m.Step < 0 || m.Step >= len(ran)):
				return fmt.Sprintf("the mark %+v names no step", m)
			case m.Kind != MarkKept && ran[m.Step] == 0:
				return fmt.Sprintf("the mark %+v names a step that changed no name", m)
			case side == 0 && m.Kind == MarkAdded, side == 1 && m.Kind == MarkRemoved:
				return fmt.Sprintf("the mark %+v is in the wrong name", m)
			}
			marked = marked || m.Kind != MarkKept
		}
	}
	if !marked {
		return "marks that mark nothing"
	}
	keptFrom, keptTo := textOf(it.FromMarks, MarkKept), textOf(it.ToMarks, MarkKept)
	if !subsequence(keptTo, from) {
		return "the new name keeps what the old one does not have in that order"
	}
	if !subsequence(keptFrom, keptTo) {
		return "the old name keeps what the new one does not"
	}
	for _, r := range textOf(it.ToMarks, MarkMoved) {
		if !strings.ContainsRune(from, r) {
			return "the new name has moved what the old one does not have"
		}
	}
	if copies {
		return ""
	}
	if keptFrom != keptTo {
		return "the two names do not keep the same text"
	}
	if sortedRunes(textOf(it.FromMarks, MarkMoved)) != sortedRunes(textOf(it.ToMarks, MarkMoved)) {
		return "the two names do not have the same text moved"
	}
	if (textOf(it.FromMarks, MarkChanged) == "") != (textOf(it.ToMarks, MarkChanged) == "") {
		return "only one of the two names has text that changed"
	}
	// Between two characters that are kept, a step does not take a text out
	// and put the same text in. Two steps can: one that removes a text, and
	// one that adds it.
	if len(ran) > 1 {
		return ""
	}
	was, is := eachRune(it.FromMarks), eachRune(it.ToMarks)
	for i, j := 0, 0; i < len(was) || j < len(is); i, j = i+1, j+1 {
		i0, j0 := i, j
		for i < len(was) && was[i].Kind != MarkKept {
			i++
		}
		for j < len(is) && is[j].Kind != MarkKept {
			j++
		}
		gone, come := was[i0:i], is[j0:j]
		if len(gone) == 0 || len(gone) != len(come) || gone[0].Kind != MarkRemoved || come[0].Kind != MarkAdded {
			continue
		}
		same := true
		for k := range gone {
			same = same && gone[k].Text == come[k].Text && gone[k].Kind == MarkRemoved && come[k].Kind == MarkAdded && gone[k].Step == come[k].Step
		}
		if same {
			return "a step took a text out and put the same text in its place"
		}
	}
	return ""
}

// eachRune returns marks with one character each.
func eachRune(marks []Mark) []Mark {
	var out []Mark
	for _, m := range marks {
		for _, r := range m.Text {
			out = append(out, Mark{Text: string(r), Kind: m.Kind, Step: m.Step})
		}
	}
	return out
}

// removedBy returns, for each character of the old name of an item, the
// step that removed it, or -1.
func removedBy(it *PlanItem) []int {
	var out []int
	for _, m := range eachRune(it.FromMarks) {
		if m.Kind != MarkRemoved {
			m.Step = -1
		}
		out = append(out, m.Step)
	}
	if out == nil { // not marked: nothing was removed
		out = make([]int, len([]rune(norm.NFC.String(it.From))))
		for i := range out {
			out[i] = -1
		}
	}
	return out
}

func TestTraceProperty(t *testing.T) {
	stats := map[string]int{}
	failures := 0
	for run := 0; run < *traceRuns && failures < 12; run++ {
		seed := *traceSeed + int64(run)
		r := rand.New(rand.NewSource(seed))
		var b strings.Builder
		b.WriteString("version: 1\n")
		grouped := r.Intn(8) == 0
		if grouped {
			b.WriteString("group_by_stem: true\n")
		}
		if r.Intn(8) == 0 {
			b.WriteString("order_by: " + pick(r, "name", "-name", "size") + "\n")
		}
		b.WriteString("actions:\n")
		head := b.String()
		copies := false
		var steps []string
		for range 1 + r.Intn(4) {
			step, c := randTraceStep(r)
			steps = append(steps, step)
			copies = copies || c
		}
		yaml := head + strings.Join(steps, "")
		compiled := func(yaml string) *Chain {
			p, _, ps := Load(strings.NewReader(yaml), YAML, "test.yaml")
			if len(ps) > 0 {
				t.Fatalf("seed %d: load: %v\n%s", seed, ps, yaml)
			}
			chain, _ := Compile(p)
			return chain
		}
		chain := compiled(yaml)
		if chain == nil {
			stats["no chain"]++
			continue
		}
		var files []FileEntry
		for i := range 1 + r.Intn(5) {
			name := randTraceName(r)
			if grouped && i > 0 && r.Intn(2) == 0 {
				stem, _ := splitName(files[0].Name, false)
				name = stem + pick(r, ".raw", ".JPG", ".xmp", "")
			}
			files = append(files, FileEntry{Dir: "/d/sub", Name: name, IsDir: r.Intn(10) == 0, Size: int64(r.Intn(9)),
				ModTime: time.Date(2024, 3, 5, 10, 0, 0, 0, time.UTC)})
		}
		describe := func() string {
			var names []string
			for _, f := range files {
				names = append(names, strconv.Quote(f.Name))
			}
			return fmt.Sprintf("seed %d\n%snames: %s", seed, yaml, strings.Join(names, " "))
		}
		// A file alone, so that the count of each step is that of the file.
		previews := [][]FileEntry{files}
		if !grouped {
			for i := range files {
				previews = append(previews, files[i:i+1])
			}
		}
		for _, list := range previews {
			plain := chain.Preview(Input{Files: list})
			var traced Plan
			func() {
				defer func() {
					if p := recover(); p != nil {
						failures++
						t.Errorf("PANIC %v\n%s", p, describe())
					}
				}()
				traced = chain.Preview(Input{Files: list, Track: true})
			}()
			if traced.Items == nil {
				break
			}
			if fmt.Sprint(plain.Edits) != fmt.Sprint(traced.Edits) {
				failures++
				t.Errorf("the steps changed %v names, and %v when the characters are followed\n%s", plain.Edits, traced.Edits, describe())
			}
			for i := range traced.Items {
				it, was := &traced.Items[i], &plain.Items[i]
				if it.To != was.To || codes(it.Issues) != codes(was.Issues) {
					failures++
					t.Errorf("%q → %q %s, and → %q %s when the characters are followed\n%s", was.From, was.To, codes(was.Issues), it.To, codes(it.Issues), describe())
					continue
				}
				stats["items"]++
				if it.FromMarks != nil {
					stats["marked"]++
				}
				ran := traced.Edits
				if len(list) > 1 {
					// What the steps did to the other files is not known here.
					ran = make([]int, len(traced.Edits))
					for s := range ran {
						ran[s] = 1
					}
				}
				if wrong := checkItemMarks(it, ran, copies || grouped, grouped); wrong != "" {
					failures++
					stats[wrong]++
					t.Errorf("%s\n %q → %q\n %s → %s\n%s", wrong, it.From, it.To, shown(it.FromMarks, true), shown(it.ToMarks, true), describe())
				}
			}
			if len(list) > 1 {
				continue
			}
			// Every action says how it makes its text, so nothing is guessed.
			run := newRunState()
			run.track = true
			ctx := newFileCtx(&list[0], 0, 1, run)
			chain.rename(ctx)
			if ctx.tr.guessed > 0 {
				failures++
				t.Errorf("%d times a step did not say how it made its text, of %q\n%s", ctx.tr.guessed, list[0].Name, describe())
			}
			// A character that a step removed stays removed by that step,
			// whatever the steps after it do, where none brings it back. A
			// name that does not change has no marks to say so.
			if copies || !traced.Items[0].Changed() {
				continue
			}
			whole := removedBy(&traced.Items[0])
			for k := 1; k < len(steps); k++ {
				first := compiled(head + strings.Join(steps[:k], ""))
				if first == nil {
					break // a step that needs one that is not there: {column}
				}
				item := &first.Preview(Input{Files: list, Track: true}).Items[0]
				if !item.Changed() {
					continue
				}
				part := removedBy(item)
				for i, s := range whole {
					if s >= k {
						s = -1
					}
					if part[i] != s {
						failures++
						t.Errorf("the first %d steps remove character %d of %q by step %d, and all of them by step %d\n%s", k, i, list[0].Name, part[i], s, describe())
						break
					}
				}
			}
		}
	}
	t.Logf("stats: %v", stats)
}
