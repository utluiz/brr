package core

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dlclark/regexp2"
	"golang.org/x/text/unicode/norm"
)

// Chain is a compiled Protocol, ready to compute new names.
type Chain struct {
	steps       []compiledStep
	count       int // the steps of the protocol, those switched off included
	orderBy     string
	groupByStem bool
	reads       map[string]bool // what its tokens read from the files themselves: see Prepare
	// lastCounter is the place in steps of the last counter whose width
	// needs a count of its files, and namesUntil of the last one that has
	// only_if or within. Both are -1 without one: see measure.
	lastCounter, namesUntil int
}

type compiledStep struct {
	index  int
	target Target // TargetFull for an action that edits the full name
	onlyIf *regexp2.Regexp
	within *regexp2.Regexp
	run    Transform
	counts bool // a counter whose width needs a count of its files: see measure
}

// listCounter is implemented by an action whose text depends on how many
// files reach it: a numbering that fits its width to the list. grouped
// says that it numbers the files of each folder or extension apart.
type listCounter interface {
	fitsList() (fits, grouped bool)
}

// noteCounter marks a step whose width needs the count that measure
// makes. A counter that every file of the list takes its own number from
// needs none: the size of the list says it all.
func (c *Chain) noteCounter(cs *compiledStep, a listCounter) {
	fits, grouped := a.fitsList()
	conditional := cs.onlyIf != nil || cs.within != nil
	if !fits || !(grouped || conditional || c.groupByStem || cs.target == TargetExtension) {
		return
	}
	cs.counts = true
	c.lastCounter = len(c.steps)
	if conditional {
		c.namesUntil = len(c.steps)
	}
}

// Validate reports every problem with a protocol in one pass. It is pure
// and fast enough to call on every edit.
func Validate(p *Protocol) []Problem {
	_, ps := Compile(p)
	return ps
}

// Compile checks a protocol and prepares it to run. The chain is nil when
// any problem is an error. Steps that are switched off are not checked.
func Compile(p *Protocol) (*Chain, []Problem) {
	var ps []Problem
	if p.Version != 0 && p.Version != Version {
		ps = append(ps, problem("config.version", "/version",
			Message{"problem.config.version", "This chain is version {version}; this program reads version {reads}", "Rules read from a file made for another version of the format; {version} is the file's version, {reads} the one the app reads."},
			"version", p.Version, "reads", Version).with("version", p.Version))
	}
	if p.Select != nil && p.Select.Kind != "" && !slices.Contains(selectKinds, p.Select.Kind) {
		ps = append(ps, enumProblem("/select/kind", "kind", p.Select.Kind, selectKinds))
	}
	if p.OrderBy != "" && !slices.Contains(orderKeys, p.OrderBy) {
		ps = append(ps, enumProblem("/order_by", "order_by", p.OrderBy, orderKeys))
	}
	chain := &Chain{count: len(p.Actions), orderBy: p.OrderBy, groupByStem: p.GroupByStem, reads: tokenReads(p), lastCounter: -1, namesUntil: -1}
	for i, step := range p.Actions {
		if !step.Enabled {
			continue
		}
		base := pointer("actions", i)
		cs := compiledStep{index: i, target: step.Target}
		var stepProblems []Problem
		if cs.target == "" {
			cs.target = TargetName
		}
		if !slices.Contains(targets, string(cs.target)) {
			stepProblems = append(stepProblems, enumProblem("target", "target", string(step.Target), targets))
		}
		for _, cond := range []struct {
			field, pattern string
			into           **regexp2.Regexp
		}{{"only_if", step.OnlyIf, &cs.onlyIf}, {"within", step.Within, &cs.within}} {
			if cond.pattern == "" {
				continue
			}
			re, err := compileRegex(cond.pattern, false)
			if err != nil {
				stepProblems = append(stepProblems, regexProblem(cond.field, err))
				continue
			}
			*cond.into = re
		}
		if step.Action == nil {
			stepProblems = append(stepProblems, problem("action.type_missing", "type",
				Message{"problem.action.type_missing", "The action has no type", "Rules read from YAML or JSON: an action does not say which rule it is; type is the setting's name."}))
		} else {
			if _, full := step.Action.(fullNameAction); full {
				cs.target = TargetFull
				if step.Within != "" {
					stepProblems = append(stepProblems, problem("field.conflict", "within",
						Message{"problem.field.conflict.within", "within does not work with {type}, which always edits the whole name", "A rule that takes the whole name is limited to a part of it; within is the field, {type} the rule's type, such as extension."},
						"type", step.Action.Type()))
				}
			}
			fieldProblems := checkFields(step.Action)
			stepProblems = append(stepProblems, fieldProblems...)
			if len(fieldProblems) == 0 {
				run, compileProblems := step.Action.Compile()
				stepProblems = append(stepProblems, compileProblems...)
				cs.run = run
			}
			if counter, ok := step.Action.(listCounter); ok {
				chain.noteCounter(&cs, counter)
			}
		}
		ps = append(ps, under(base, stepProblems)...)
		chain.steps = append(chain.steps, cs)
	}
	ps = append(ps, tokenStepProblems(p)...)
	slices.SortStableFunc(ps, func(a, b Problem) int { return strings.Compare(sortKey(a.Path), sortKey(b.Path)) })
	if HasErrors(ps) {
		return nil, ps
	}
	return chain, ps
}

// sortKey orders problems by step number, keeping the order within a step.
func sortKey(path string) string {
	rest, ok := strings.CutPrefix(path, "/actions/")
	if !ok {
		return ""
	}
	index, _, _ := strings.Cut(rest, "/")
	return fmt.Sprintf("%08s", index)
}

func enumProblem(path, name, value string, allowed []string) Problem {
	return problem("field.enum", path,
		Message{"problem.field.enum.choice", "{field} must be one of: {allowed}", "Field or setting that takes one of a few words and holds another; {field} is its name, such as target, {allowed} the allowed words."},
		"field", name, "allowed", strings.Join(allowed, ", ")).
		with("value", value).with("allowed", allowed)
}

// checkFields applies the checks declared in an action's field tags.
func checkFields(a Action) []Problem {
	info, ok := Lookup(a.Type())
	if !ok {
		return nil
	}
	var ps []Problem
	for i := range info.Fields {
		f := &info.Fields[i]
		value := f.Get(a)
		valid := utf8.ValidString(value)
		for _, pair := range f.Pairs(a) {
			valid = valid && utf8.ValidString(pair.From) && utf8.ValidString(pair.To)
		}
		if !valid {
			ps = append(ps, problem("field.text", f.Name,
				Message{"problem.field.text", "{field} is not valid text (UTF-8)", "Shown on a field of a rule whose value holds bytes that are not valid UTF-8 text; {field} is the field's name, such as find."},
				"field", f.Name))
			continue
		}
		switch {
		case f.Required && f.Kind == KindString && value == "":
			ps = append(ps, problem("field.required", f.Name,
				Message{"problem.field.required", "{field} is required", "Shown on a field of a rule that must have a value and is empty; {field} is the field's name, such as find."},
				"field", f.Name))
		case f.Required && f.Kind == KindPairs && len(f.Pairs(a)) == 0:
			ps = append(ps, problem("field.required", f.Name,
				Message{"problem.field.required", "{field} is required", "Shown on a field of a rule that must have a value and is empty; {field} is the field's name, such as find."},
				"field", f.Name))
		case len(f.Enum) > 0 && !slices.Contains(f.Enum, value):
			ps = append(ps, enumProblem(f.Name, f.Name, value, f.Enum))
		case f.Kind == KindInt:
			n := int(f.value(a).Int())
			if f.Min != nil && n < *f.Min {
				ps = append(ps, problem("field.range", f.Name,
					Message{"problem.field.range.min", "{field} must be at least {min}", "Number field of a rule whose value is too small; {field} is the field's name, such as max, {min} the smallest value allowed."},
					"field", f.Name, "min", *f.Min).with("min", *f.Min).with("value", n))
			}
			if f.Max != nil && n > *f.Max {
				ps = append(ps, problem("field.range", f.Name,
					Message{"problem.field.range.max", "{field} must be at most {max}", "Number field of a rule whose value is too large; {field} is the field's name, such as width, {max} the largest value allowed."},
					"field", f.Name, "max", *f.Max).with("max", *f.Max).with("value", n))
			}
		}
	}
	return ps
}

// checkNameText reports a text that goes into every name and holds a
// character no name can have here, such as a slash: every file would fail
// on it.
func checkNameText(field, text string) []Problem {
	for _, p := range checkName("", text, DefaultRules()) {
		if p.Code == "name.illegal_char" && p.Severity == SeverityError {
			return []Problem{problem("field.range", field,
				Message{"problem.field.range.name_text", "{field} must not hold a character that a file name cannot have", "Field whose text goes into every name and holds a character no file name allows; {field} is the field's name, such as separator."},
				"field", field).with("value", text)}
		}
	}
	return nil
}

// written gives a new name its Unicode form. The steps work in NFC. A
// name they left alone comes back byte for byte. A name they changed is
// stored as the old one was: a letter and its accent apart (NFD) if the
// old name had them so, and as one character (NFC) otherwise. Only
// unicode_normalize, which sets form, says otherwise.
func written(old, name string, form nameForm) string {
	name = norm.NFC.String(name)
	switch {
	case form == formNFC:
		return name
	case form == formNFD:
		return norm.NFD.String(name)
	case name == norm.NFC.String(old):
		return old
	case norm.NFD.IsNormalString(old) && !norm.NFC.IsNormalString(old):
		return norm.NFD.String(name)
	}
	return name
}

// measure counts, before the names are made, the numbers that a counter
// which fits its width to the list will give: one for each file that
// reaches it, in each of its groups. The width is then that of the
// largest number given, not of the number of files.
//
// It is quick: a chain whose counters number every file needs no count,
// and for the others only the counters run. A counter with only_if or
// within needs the names as they reach it, and so the steps before it.
func (c *Chain) measure(run *runState, in Input, order []int, total int) {
	if c.lastCounter < 0 {
		return
	}
	count := &runState{now: run.now, seqs: map[string]*sequence{}, remember: c.groupByStem, reached: map[string]int{}, measuring: true}
	leaders := map[string]int{}
	for i, source := range order {
		if in.Selected != nil && !in.Selected[source] {
			continue
		}
		entry := &in.Files[source]
		ctx := newFileCtx(entry, i, total, count)
		if c.groupByStem && !entry.IsDir {
			// As in Preview: a file takes the number of the first of its group.
			group := entry.Dir + "\x00" + ctx.Stem
			if leader, follows := leaders[group]; follows {
				ctx.leader = leader
			} else {
				leaders[group] = i
			}
		}
		c.rename(ctx)
	}
	run.reached = count.reached
}

// rename computes the new name of one file. Problems are tied to the file
// by its index. Preview is the public way in: it numbers a whole list.
func (c *Chain) rename(ctx *FileCtx) (string, []Problem) {
	entry, index := ctx.Entry, ctx.Index
	// The steps see the name in one Unicode form, NFC, so that a typed é
	// finds a name stored as e and an accent: see written.
	name := norm.NFC.String(entry.Name)
	// The name is split once: a step that empties the name, or puts a dot
	// in it, must not turn the extension into the name for the next step.
	stem, ext := splitName(name, entry.IsDir)
	emptiedBy := -1 // the step that left nothing of the name but its extension
	var ps []Problem
	// The characters of the name, and those of its extension with the dot
	// before it, when the preview follows them: see trace.go.
	var (
		tr           *tracer
		stemC, tailC []cell
	)
	if ctx.run.track && !ctx.run.measuring {
		var cells []cell
		tr, cells = newTracer(name)
		ctx.tr = tr
		stemC, tailC = cells[:runeLen(stem)], cells[runeLen(stem):]
	}
	steps := c.steps
	if ctx.run.measuring {
		steps = steps[:c.lastCounter+1]
	}
	for i := range steps {
		step := &steps[i]
		if ctx.run.measuring && i > c.namesUntil && !step.counts {
			continue // see measure
		}
		ctx.step = step.index
		fail := func(err error) {
			ps = append(ps, problem("action.failed", pointer("actions", step.index),
				Message{"problem.action.failed", "{error}", "Shown on a file that a rule fails on; {error} is the whole sentence that says why."},
				"error", capital{err}).forFile(index))
		}
		if err := ctx.run.tooSlow[step.index]; err != nil {
			fail(err)
			continue
		}
		slow := func(err error) {
			if strings.Contains(err.Error(), "match timeout") {
				if ctx.run.tooSlow == nil {
					ctx.run.tooSlow = map[int]error{}
				}
				ctx.run.tooSlow[step.index] = because(Message{"reason.pattern.slow_elsewhere", "the pattern took too long on another file", "Why a rule with a regular expression is not tried on a file: it gave up on an earlier file for taking too long."})
			}
		}
		if step.onlyIf != nil {
			ok, err := step.onlyIf.MatchString(name)
			if err != nil {
				slow(err)
				fail(err)
				continue
			}
			if !ok {
				continue
			}
		}
		part, cells := stem, stemC
		switch step.target {
		case TargetExtension:
			if entry.IsDir {
				continue
			}
			part, cells = ext, nil
			if ext != "" && tr != nil {
				cells = tailC[1:]
			}
		case TargetFull:
			part, cells = name, slices.Concat(stemC, tailC)
		}
		before, hadName, form := name, stem != "", ctx.form
		out, cells, err := step.apply(part, cells, ctx)
		if err != nil {
			slow(err)
			fail(err)
			continue
		}
		if composed := norm.NFC.String(out); composed != out {
			if tr != nil {
				cells = tr.compared(cells, []rune(out), []rune(composed), step.index, compare{alter: true})
			}
			out = composed
		}
		switch step.target {
		case TargetExtension:
			if tr != nil {
				switch {
				case out == "":
					tailC = nil // the dot goes with the extension
				case ext == "":
					tailC = append([]cell{{orig: -1, step: int32(step.index), mover: -1}}, cells...) // and comes with it
				default:
					tailC = append(tailC[:1:1], cells...)
				}
			}
			ext = out
		case TargetFull:
			stem, ext = splitName(out, entry.IsDir)
			if tr != nil {
				stemC, tailC = cells[:runeLen(stem)], cells[runeLen(stem):]
			}
		default:
			stem, stemC = out, cells
		}
		if tr != nil {
			tr.sweep(step.index, stemC, tailC)
		}
		name = joinName(stem, ext)
		if step.target == TargetFull {
			name = out
		}
		switch {
		case stem == "" && hadName:
			emptiedBy = step.index
		case stem != "" && name != before:
			emptiedBy = -1 // a later step gave it a name
		}
		edited := name != before
		if ctx.form != form {
			edited = written(entry.Name, name, ctx.form) != written(entry.Name, before, form)
		}
		if edited && ctx.run.edits != nil {
			ctx.run.edits[step.index]++
		}
	}
	if ctx.run.measuring {
		return "", nil
	}
	// What is left is a hidden file, such as .txt. A name that began with
	// a dot was one already.
	if emptiedBy >= 0 && name != "" && !strings.HasPrefix(entry.Name, ".") {
		ps = append(ps, problem("name.empty", pointer("actions", emptiedBy),
			Message{"problem.name.empty.stem", "Nothing is left of the name but its extension", "Shown on a file whose name a rule removes whole, so that only the extension stays, such as .txt."}).
			with("name", name).forFile(index))
	}
	if tr != nil {
		cells := slices.Concat(stemC, tailC)
		tr.from, tr.to = tr.marks(cells, []rune(name))
		if c.groupByStem {
			now, _ := splitName(name, entry.IsDir)
			tr.apart = apart(cells, runeLen(now), runeLen(ctx.Stem))
		}
	}
	return written(entry.Name, name, ctx.form), ps
}

// apply runs the step on a text, or only on the parts that within matches.
// cells are the characters of the text, where the preview follows them
// (see trace.go), and it returns those of the text it made.
func (s *compiledStep) apply(text string, cells []cell, ctx *FileCtx) (string, []cell, error) {
	tr := ctx.tr
	if tr != nil {
		tr.passes = tr.passes[:0]
	}
	if s.within == nil {
		out, err := s.run(text, ctx)
		if tr != nil && err == nil {
			cells = tr.follow(cells, text, out, s.index)
		}
		return out, cells, err
	}
	runes := []rune(text)
	spans, err := findAll(s.within, runes)
	if err != nil || len(spans) == 0 {
		return text, cells, err
	}
	var (
		b      strings.Builder
		made   []cell
		failed error
	)
	last := 0
	for _, sp := range spans {
		part := string(runes[sp.start:sp.end])
		edited, err := s.run(part, ctx)
		if err != nil && failed == nil {
			failed = err
		}
		b.WriteString(string(runes[last:sp.start]))
		b.WriteString(edited)
		if tr != nil && failed == nil { // the text of a step that failed is not used
			made = append(made, cells[last:sp.start]...)
			made = append(made, tr.follow(cells[sp.start:sp.end], part, edited, s.index)...)
		}
		last = sp.end
	}
	b.WriteString(string(runes[last:]))
	if tr != nil {
		made = append(made, cells[last:]...)
	}
	return b.String(), made, failed
}

// sentence makes an error message start with a capital letter.
func sentence(s string) string {
	first, size := utf8.DecodeRuneInString(s)
	if size == 0 {
		return s
	}
	return string(unicode.ToUpper(first)) + s[size:]
}
