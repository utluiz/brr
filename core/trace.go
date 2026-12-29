package core

import (
	"math"
	"slices"
	"unicode"
	"unicode/utf8"
)

// The trace of a name: what the steps did to each of its characters.
//
// Comparing the old name with the new one afterwards can only guess: the 4
// of a date is not the 4 of a new number, and of two equal words nothing
// says which one a step removed. A preview that is asked to (Input.Track)
// follows every character through the steps instead:
//
//   - each character of the name being made knows which character of the
//     old name it is, or the step that added it;
//   - a step says how it made its text from the text it was given: the
//     pieces it kept, moved, rewrote and added, in the order it wrote them
//     (edit). A step that says nothing, or something that does not give
//     its text, is compared with what it was given instead: one step is a
//     small change, so little is left to guess;
//   - at the end, a character of the old name that no character of the
//     new one stands for was removed, by the step after which it was gone.
//     One that a step put in another place moved, unless it is back among
//     the characters that never left their place, in the order of the old
//     name.
//
// The result is the two names as runs of characters, each with what
// happened to it and the step that did it: PlanItem.FromMarks and ToMarks.
// It says what the steps left, not what they did on the way: a letter put
// in upper case and back was kept, and so was a part moved and moved back,
// and a text that a step replaced with the same text.

// MarkKind is what the steps did to a run of characters of a name.
type MarkKind string

const (
	MarkKept    MarkKind = ""        // in both names, in the same order
	MarkRemoved MarkKind = "removed" // in the old name only
	MarkAdded   MarkKind = "added"   // in the new name only
	MarkChanged MarkKind = "changed" // the same text, written another way: its case, the format of a date
	MarkMoved   MarkKind = "moved"   // in both names, in another place
)

// Mark is a run of characters of a name and what the steps did to it.
type Mark struct {
	Text string   `json:"text"`
	Kind MarkKind `json:"kind,omitempty"`
	// Step is the place in the protocol of the step that did it, from 0.
	// It is -1 for text that was kept.
	Step int `json:"step"`
}

// cell is one character of the name being made.
type cell struct {
	orig int32 // the character of the old name that it is; -1 for one that a step added
	// more holds, for a rewritten character, the other characters of the
	// old name that the text it is part of stands for.
	more []int32
	step int32 // the step that added it, or last wrote it another way; -1 for neither
	// mover is the step that put it in another place: the last one that
	// said so, or the first that wrote it out of order. It is -1 while no
	// step did, and the characters it is -1 for are in the order of the
	// old name.
	mover     int32
	rewritten bool // part of a text that was written anew as a whole: a date in a new format
}

// placed reports whether the character has a place among those of the old
// name: it is one of them, itself.
func (c *cell) placed() bool { return c.orig >= 0 && !c.rewritten }

type segKind uint8

const (
	segKeep    segKind = iota // from..to of the text the step was given, as they are
	segMove                   // the same, put in another place
	segChange                 // from..to, each written as the character in its place of text
	segRewrite                // from..to written anew as a whole, as text
	segAdd                    // text that was not there
	segOld                    // from..to of the old name, as {name} gives them
)

// stays reports whether a piece is text of the step, written where it was.
func (k segKind) stays() bool { return k == segKeep || k == segChange || k == segRewrite }

// seg is one piece of the text a step wrote. from and to count the
// characters (runes) of the text the step was given; of the old name for
// segOld.
type seg struct {
	kind     segKind
	from, to int
	text     string
}

// pass is one rewriting of a text: the text before, and the pieces of the
// text after, in order. A step makes one, or several one after the other.
type pass struct {
	in   string
	segs []seg
}

// tracer follows the characters of one file's name through the steps.
type tracer struct {
	old []rune // the old name, in the form the steps see it
	// gone holds, for each character of the old name, the step after which
	// nothing in the name stood for it; -1 while something does.
	gone   []int32
	alive  []bool // which characters of the old name sweep met, kept from one sweep to the next
	passes []pass // what the step that is running says it did
	// guessed counts the texts that had to be compared with what a step was
	// given, because what the step said did not give them: see follow. The
	// tests ask that the actions leave it at 0.
	guessed int
	// from and to are the result: see marks.
	from, to []Mark
	// apart says that the name and the extension of the new name are each
	// made of their own part of the old name, so that the marks of one hold
	// without the other: see Preview.
	apart bool
}

func newTracer(name string) (*tracer, []cell) {
	t := &tracer{old: []rune(name)}
	t.gone = make([]int32, len(t.old))
	t.alive = make([]bool, len(t.old))
	cells := make([]cell, len(t.old))
	for i := range cells {
		t.gone[i] = -1
		cells[i] = cell{orig: int32(i), step: -1, mover: -1}
	}
	return t, cells
}

// edit collects the pieces of the text that a step writes. It is nil when
// nothing is traced, and every method of a nil edit does nothing, so a
// step says what it does without asking whether anyone listens.
type edit struct {
	tr   *tracer
	in   string
	n    int // the characters of in
	segs []seg
}

// edit starts the account of how a step rewrites text.
func (ctx *FileCtx) edit(text string) *edit {
	if ctx == nil || ctx.tr == nil {
		return nil
	}
	return &edit{tr: ctx.tr, in: text, n: utf8.RuneCountInString(text)}
}

// keep says that the characters from..to stay as they are.
func (e *edit) keep(from, to int) {
	if e == nil || from >= to {
		return
	}
	if n := len(e.segs); n > 0 && e.segs[n-1].kind == segKeep && e.segs[n-1].to == from {
		e.segs[n-1].to = to
		return
	}
	e.segs = append(e.segs, seg{kind: segKeep, from: from, to: to})
}

// rest keeps everything from a character on.
func (e *edit) rest(from int) {
	if e != nil {
		e.keep(from, e.n)
	}
}

// move says that the characters from..to are written here, away from
// where they were.
func (e *edit) move(from, to int) {
	if e != nil && from < to {
		e.segs = append(e.segs, seg{kind: segMove, from: from, to: to})
	}
}

// change says that the characters from..to are written another way, as
// text. With as many characters as before, each one is written as the
// character in its place, and only those that differ count as changed: a
// letter in another case. With more or fewer, the text is written anew:
// see rewrite.
func (e *edit) change(from, to int, text string) {
	switch {
	case e == nil || text == "":
	case runeLen(text) != to-from:
		e.rewrite(from, to, text)
	default:
		e.segs = append(e.segs, seg{kind: segChange, from: from, to: to, text: text})
	}
}

// rewrite says that the characters from..to are written anew as a whole,
// as text: a date in another format. All of it counts as changed, the
// characters that the two texts happen to share too.
func (e *edit) rewrite(from, to int, text string) {
	switch {
	case e == nil || text == "":
	case from >= to:
		e.add(text)
	default:
		e.segs = append(e.segs, seg{kind: segRewrite, from: from, to: to, text: text})
	}
}

// add says that text is written that was not there.
func (e *edit) add(text string) {
	if e == nil || text == "" {
		return
	}
	if n := len(e.segs); n > 0 && e.segs[n-1].kind == segAdd {
		e.segs[n-1].text += text
		return
	}
	e.segs = append(e.segs, seg{kind: segAdd, text: text})
}

// old says that the characters from..to of the old name are written, as a
// token such as {name} gives them, whatever the steps before made of them.
func (e *edit) old(from, to int) {
	if e != nil && from < to {
		e.segs = append(e.segs, seg{kind: segOld, from: from, to: to})
	}
}

// done ends the account. What is not in it was removed.
func (e *edit) done() {
	if e != nil {
		e.tr.passes = append(e.tr.passes, pass{in: e.in, segs: e.segs})
	}
}

// compare is how two texts are compared where a step does not say what
// it did.
type compare struct {
	// alter says that text put where other text was is that text written
	// another way, not one text removed and another added.
	alter bool
	// fold says that a letter in another case is the same letter, changed.
	fold bool
}

// rewrote records a rewriting that the step does not describe piece by
// piece: the two texts are compared.
func (ctx *FileCtx) rewrote(in, out string, how compare) {
	if ctx == nil || ctx.tr == nil || in == out {
		return
	}
	ctx.tr.passes = append(ctx.tr.passes, pass{in: in, segs: diffSegs([]rune(in), []rune(out), how)})
}

// runeOffsets returns where each visible character of cs begins, counted
// in runes, and after the last one where the text ends.
func runeOffsets(cs []string) []int {
	at := make([]int, len(cs)+1)
	for i, c := range cs {
		at[i+1] = at[i] + utf8.RuneCountInString(c)
	}
	return at
}

func runeLen(s string) int { return utf8.RuneCountInString(s) }

// spells reports whether text is s, character for character. Bytes of s
// that are no character count as the one that stands for them in text.
func spells(text []rune, s string) bool {
	n := 0
	for _, r := range s {
		if n == len(text) || text[n] != r {
			return false
		}
		n++
	}
	return n == len(text)
}

// apply writes the pass: the characters of the text it makes, and the
// text. It reports false when the pieces do not fit the text it was given.
func (p *pass) apply(cells []cell, in []rune, step int32, old []rune) ([]cell, []rune, bool) {
	out := make([]cell, 0, len(cells)+8)
	text := make([]rune, 0, len(in)+8)
	// last is where the text given goes on after the pieces written in
	// their place so far. A piece that begins before it is out of order.
	last, disorder := 0, false
	for i, s := range p.segs {
		limit := len(in)
		if s.kind == segOld {
			limit = len(old)
		}
		if s.kind != segAdd && (s.from < 0 || s.from > s.to || s.to > limit) {
			return nil, nil, false
		}
		// Text written where the same text was is that text, kept: a space
		// put for each run of spaces, where the run is one space.
		switch s.kind {
		case segRewrite:
			if spells(in[s.from:s.to], s.text) {
				s.kind = segKeep
			}
		case segAdd:
			next := len(in) // where the piece after this one begins
			if i+1 < len(p.segs) {
				next = -1
				if after := p.segs[i+1]; after.kind.stays() {
					next = after.from
				}
			}
			if last < next && next <= len(in) && spells(in[last:next], s.text) {
				s = seg{kind: segKeep, from: last, to: next}
			}
		}
		if s.kind.stays() {
			disorder = disorder || s.from < last
			last = s.to
		}
		switch s.kind {
		case segKeep, segMove:
			n := len(out)
			out = append(out, cells[s.from:s.to]...)
			for j := n; j < len(out) && s.kind == segMove; j++ {
				out[j].mover = step
			}
			text = append(text, in[s.from:s.to]...)
		case segChange:
			to := []rune(s.text)
			if len(to) != s.to-s.from {
				return nil, nil, false
			}
			for j, c := range cells[s.from:s.to] {
				if to[j] != in[s.from+j] && c.orig >= 0 {
					c.step = step
				}
				out = append(out, c)
			}
			text = append(text, to...)
		case segRewrite:
			// The new text stands for all of the old name that the old text did.
			var all []int32
			mover := int32(-1) // the last step that put any of it in another place
			for _, c := range cells[s.from:s.to] {
				if c.orig >= 0 {
					all = append(append(all, c.orig), c.more...)
					mover = max(mover, c.mover)
				}
			}
			slices.Sort(all)
			all = slices.Compact(all)
			if n := len(all); n > 0 && int(all[n-1]-all[0]) == n-1 && spells(old[all[0]:all[0]+int32(n)], s.text) {
				// Written as the old name has it, after all: a date in another
				// format and back. Those are its characters again, and where
				// they are says whether they are in their place.
				if mover < 0 {
					mover = step
				}
				for _, o := range all {
					out = append(out, cell{orig: o, step: -1, mover: mover})
					text = append(text, old[o])
				}
				break
			}
			for _, r := range s.text {
				c := cell{orig: -1, step: step, mover: -1}
				if len(all) > 0 {
					c.orig, c.more, c.mover, c.rewritten = all[0], all[1:], mover, true
				}
				out = append(out, c)
				text = append(text, r)
			}
		case segAdd:
			for _, r := range s.text {
				out = append(out, cell{orig: -1, step: step, mover: -1})
				text = append(text, r)
			}
		case segOld:
			for j := s.from; j < s.to; j++ {
				out = append(out, cell{orig: int32(j), step: -1, mover: step})
				text = append(text, old[j])
			}
		}
	}
	if disorder {
		// The step wrote what it kept in another order, so it moved some of
		// it: all but the most that are still in order.
		asked := make([]bool, len(out))
		for j := range out {
			asked[j] = out[j].placed() && out[j].mover < 0
		}
		for j, in := range longestInOrder(out, asked) {
			if asked[j] && !in {
				out[j].mover = step
			}
		}
	}
	return out, text, true
}

// follow takes the characters of a text through what a step did to it:
// the passes the step recorded, as far as they give the text it returned,
// and for the rest a comparison of the two texts.
func (t *tracer) follow(cells []cell, in, out string, step int) []cell {
	if in == out {
		// The step left the text as it was, whatever it did on the way: a
		// part moved to where the same text is.
		t.passes = t.passes[:0]
		return cells
	}
	text := []rune(in)
	for i := range t.passes {
		p := &t.passes[i]
		if !spells(text, p.in) {
			break
		}
		next, written, ok := p.apply(cells, text, int32(step), t.old)
		if !ok {
			break
		}
		cells, text = next, written
	}
	t.passes = t.passes[:0]
	if !spells(text, out) {
		t.guessed++
		cells = t.compared(cells, text, []rune(out), step, compare{})
	}
	return cells
}

// compared takes the characters of a text to another text by comparing
// the two.
func (t *tracer) compared(cells []cell, in, out []rune, step int, how compare) []cell {
	p := pass{segs: diffSegs(in, out, how)}
	next, _, _ := p.apply(cells, in, int32(step), t.old) // the pieces were made from in, so they fit it
	return next
}

// sweep notes which characters of the old name the name no longer has
// anything for, after a step. parts are the characters of the whole name.
func (t *tracer) sweep(step int, parts ...[]cell) {
	clear(t.alive)
	for _, cells := range parts {
		for i := range cells {
			c := &cells[i]
			if c.orig < 0 {
				continue
			}
			t.alive[c.orig] = true
			for _, o := range c.more {
				t.alive[o] = true
			}
		}
	}
	for i, alive := range t.alive {
		switch {
		case alive:
			t.gone[i] = -1
		case t.gone[i] < 0:
			t.gone[i] = int32(step)
		}
	}
}

// marks makes the result: the old name and the new one as runs of
// characters, each with what happened to it. now is the new name and
// cells its characters, swept after the last step. Both results are nil
// when nothing can be marked: the new name has the characters of the old
// one, in order.
//
// A character of the old name that the new one has more than once, as
// {name}_{name} makes it, is marked as the first of those that are not
// kept, a changed one before a moved one.
func (t *tracer) marks(cells []cell, now []rune) (from, to []Mark) {
	if len(cells) != len(now) {
		return nil, nil // never, as the steps are followed; no marks is the answer that harms nothing
	}
	still := inPlace(cells)
	type what struct {
		kind MarkKind
		step int32
	}
	was := make([]what, len(t.old))
	for i := range was {
		was[i] = what{MarkKept, -1}
		if t.gone[i] >= 0 {
			was[i] = what{MarkRemoved, t.gone[i]}
		}
	}
	is := make([]what, len(cells))
	for j := range cells {
		c := &cells[j]
		w := what{MarkKept, -1}
		switch {
		case c.orig < 0:
			w = what{MarkAdded, c.step}
		case c.rewritten || now[j] != t.old[c.orig]:
			w = what{MarkChanged, c.step}
		case !still[j]:
			w = what{MarkMoved, c.mover}
		}
		is[j] = w
		if w.kind != MarkChanged && w.kind != MarkMoved {
			continue
		}
		for _, o := range append([]int32{c.orig}, c.more...) {
			if was[o].kind == MarkKept || (was[o].kind == MarkMoved && w.kind == MarkChanged) {
				was[o] = w
			}
		}
	}
	marked := func(w what) bool { return w.kind != MarkKept }
	if !slices.ContainsFunc(was, marked) && !slices.ContainsFunc(is, marked) {
		return nil, nil
	}
	runs := func(text []rune, of []what) []Mark {
		var out []Mark
		start := 0
		for i := range text {
			if i+1 == len(text) || of[i+1] != of[i] {
				out = append(out, Mark{Text: string(text[start : i+1]), Kind: of[i].kind, Step: int(of[i].step)})
				start = i + 1
			}
		}
		return out
	}
	return runs(t.old, was), runs(now, is)
}

// inPlace says which characters of a name are where the old name has
// them. Those that no step put in another place are: they are in the
// order of the old name. Of the others, those are that fit between them,
// the most that are in order: a part that a step moved and a later step
// moved back.
func inPlace(cells []cell) []bool {
	in := make([]bool, len(cells))
	fits := make([]bool, len(cells))
	some := false
	before := int32(-1) // the last one in place so far
	for j := range cells {
		switch c := &cells[j]; {
		case !c.placed():
		case c.mover < 0:
			in[j], before = true, c.orig
		default:
			fits[j] = c.orig > before
		}
	}
	after := int32(math.MaxInt32) // the next one in place
	for j := len(cells) - 1; j >= 0; j-- {
		switch {
		case in[j]:
			after = cells[j].orig
		case fits[j]:
			fits[j] = cells[j].orig < after
			some = some || fits[j]
		}
	}
	if some {
		for j, back := range longestInOrder(cells, fits) {
			in[j] = in[j] || back
		}
	}
	return in
}

// longestInOrder says which of the characters asked are among the most
// that follow one another as they do in the old name.
func longestInOrder(cells []cell, asked []bool) []bool {
	// The usual way: tails[k] is the last of the best run of k+1 so far.
	var tails []int
	prev := make([]int, len(cells))
	for j := range cells {
		c := &cells[j]
		if !asked[j] {
			continue
		}
		lo, hi := 0, len(tails)
		for lo < hi {
			mid := (lo + hi) / 2
			if cells[tails[mid]].orig < c.orig {
				lo = mid + 1
			} else {
				hi = mid
			}
		}
		prev[j] = -1
		if lo > 0 {
			prev[j] = tails[lo-1]
		}
		if lo == len(tails) {
			tails = append(tails, j)
		} else {
			tails[lo] = j
		}
	}
	in := make([]bool, len(cells))
	if len(tails) == 0 {
		return in
	}
	for j := tails[len(tails)-1]; j >= 0; j = prev[j] {
		in[j] = true
	}
	return in
}

// apart reports whether the first cut characters of a name are made of
// the first oldCut characters of the old name alone, and the others of
// the rest of it alone.
func apart(cells []cell, cut, oldCut int) bool {
	for j := range cells {
		c := &cells[j]
		if c.orig < 0 {
			continue
		}
		if (int(c.orig) < oldCut) != (j < cut) {
			return false
		}
		for _, o := range c.more {
			if (int(o) < oldCut) != (j < cut) {
				return false
			}
		}
	}
	return true
}

// tells reports whether marks say that anything happened.
func tells(marks []Mark) bool {
	return slices.ContainsFunc(marks, func(m Mark) bool { return m.Kind != MarkKept })
}

// joinMarks makes the marks of a name out of those of two: the first n
// characters of a, and b from its character m on.
func joinMarks(a []Mark, n int, b []Mark, m int) []Mark {
	head, _ := cutMarks(a, n)
	_, tail := cutMarks(b, m)
	if h := len(head); h > 0 && len(tail) > 0 && head[h-1].Kind == tail[0].Kind && head[h-1].Step == tail[0].Step {
		head[h-1].Text += tail[0].Text
		tail = tail[1:]
	}
	return append(head, tail...)
}

// cutMarks splits marks after n characters.
func cutMarks(marks []Mark, n int) (head, tail []Mark) {
	for i, m := range marks {
		size := runeLen(m.Text)
		if n >= size {
			n -= size
			continue
		}
		head = append(head, marks[:i]...)
		tail = append(tail, marks[i:]...)
		if n > 0 {
			runes := []rune(m.Text)
			head = append(head, Mark{Text: string(runes[:n]), Kind: m.Kind, Step: m.Step})
			tail[0].Text = string(runes[n:])
		}
		return head, tail
	}
	return append([]Mark(nil), marks...), nil
}

// sameLetter reports whether two characters are one letter, in whatever case.
func sameLetter(a, b rune) bool {
	return a == b || unicode.ToLower(a) == unicode.ToLower(b) || unicode.ToUpper(a) == unicode.ToUpper(b)
}

// diffLimit is the most cells of the table that compares two texts: past
// it, what differs between them counts as one text put for another.
const diffLimit = 1 << 18

// diffSegs compares two texts and returns b as pieces of a: what the two
// share, at their start, at their end and, in between, as the longest
// run of characters that both have in the same order.
func diffSegs(a, b []rune, how compare) []seg {
	same := func(x, y rune) bool { return x == y || (how.fold && sameLetter(x, y)) }
	var e edit
	// What both have: kept, or with fold a letter in another case.
	both := func(from, to int, text []rune) {
		if from >= to {
			return
		}
		if string(a[from:to]) == string(text) {
			e.keep(from, to)
		} else {
			e.change(from, to, string(text))
		}
	}
	// What only one has: text put for other text, text added, text removed.
	apart := func(from, to int, text []rune) {
		if how.alter && from < to {
			e.change(from, to, string(text))
		} else {
			e.add(string(text))
		}
	}
	n, m := len(a), len(b)
	head := 0
	for head < n && head < m && same(a[head], b[head]) {
		head++
	}
	tail := 0
	for tail < n-head && tail < m-head && same(a[n-1-tail], b[m-1-tail]) {
		tail++
	}
	both(0, head, b[:head])
	x, y := a[head:n-tail], b[head:m-tail]
	switch {
	case len(x) == 0 || len(y) == 0 || len(x)*len(y) > diffLimit:
		apart(head, head+len(x), y)
	default:
		// lcs[i][j]: the most characters that x[i:] and y[j:] share, in order.
		w := len(y) + 1
		lcs := make([]uint16, (len(x)+1)*w)
		for i := len(x) - 1; i >= 0; i-- {
			for j := len(y) - 1; j >= 0; j-- {
				if same(x[i], y[j]) {
					lcs[i*w+j] = lcs[(i+1)*w+j+1] + 1
				} else {
					lcs[i*w+j] = max(lcs[(i+1)*w+j], lcs[i*w+j+1])
				}
			}
		}
		i, j := 0, 0
		for i < len(x) || j < len(y) {
			i0, j0 := i, j
			for i < len(x) && j < len(y) && same(x[i], y[j]) {
				i++
				j++
			}
			both(head+i0, head+i, y[j0:j])
			i0, j0 = i, j
			for (i < len(x) || j < len(y)) && !(i < len(x) && j < len(y) && same(x[i], y[j])) {
				if i < len(x) && (j == len(y) || lcs[(i+1)*w+j] >= lcs[i*w+j+1]) {
					i++
				} else {
					j++
				}
			}
			apart(head+i0, head+i, y[j0:j])
		}
	}
	both(n-tail, n, b[m-tail:])
	return e.segs
}
