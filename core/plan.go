package core

import (
	"runtime"
	"sort"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// Folder is what a preview needs to know about a folder on disk.
type Folder struct {
	// Names lists everything in the folder. Nil means it was not read, and
	// then only the files in the batch are checked against each other.
	Names []string
	// CaseSensitive is true when "a" and "A" can coexist in the folder.
	CaseSensitive bool
}

// Input is everything a preview reads. Building it is the only disk access
// a preview needs, and Scan does that.
type Input struct {
	Files   []FileEntry
	Folders map[string]Folder
	Rules   NameRules
	// Track asks for what the steps did to each character of a name that
	// changes: PlanItem.FromMarks and ToMarks. It takes time, so only a
	// preview that shows them asks. TrackLimit, when not 0, is how many
	// items get them: the first ones that change, in the order of the plan.
	Track      bool
	TrackLimit int
	// Selected, if not nil, marks the files to rename, one entry per file.
	// The others keep their names and take no number. They stay in the
	// plan, so a new name that is already theirs is caught.
	Selected []bool
	// ReadText, if set, reads the text printed in a picture, quickly:
	// Chain.Prepare reads the page numbers of scanned pages with it.
	// ReadTextWell, if set, is a slower and better reading, for the pages
	// the quick one leaves in doubt. Without ReadText a token that needs
	// the text of a picture is a problem of each file: see page.go.
	ReadText, ReadTextWell TextReader
	// Reading, if set, is told how far the reading of the pictures is: how
	// many are done, of how many. again says that it is the second reading
	// of pages left in doubt, which counts from 0 once more.
	Reading func(done, total int, again bool)
}

// PlanItem is the planned rename of one file.
type PlanItem struct {
	Dir   string `json:"dir"`
	From  string `json:"from"`
	To    string `json:"to"`
	IsDir bool   `json:"is_dir,omitempty"`
	// FromMarks and ToMarks are the two names as runs of characters, each
	// with what the steps did to it: see trace.go. They are there for an
	// item that changes, when Input.Track asks, and spell the names in the
	// form the steps see them (NFC).
	FromMarks []Mark `json:"from_marks,omitempty"`
	ToMarks   []Mark `json:"to_marks,omitempty"`
	// Tags are the values written into the file's tags. They change what
	// the file holds, which a new name does not.
	Tags []TagChange `json:"tags,omitempty"`
	// Issues are this file's problems: a collision, an illegal name, or an
	// action that failed on it.
	Issues []Problem `json:"issues,omitempty"`
	// Source is the file's place in Input.Files, which differs from the
	// item's place in the plan once the chain sorts the files.
	Source int `json:"-"`

	fromKey, toKey string
	// seen is what the preview knew of the file on disk: see changed.go.
	seen seen
	// apart says that the marks of the name hold without those of the
	// extension, for a file that takes this one's name: see tracer.apart.
	apart bool
}

// Changed reports whether the item gets a new name.
func (it *PlanItem) Changed() bool { return it.From != it.To }

// Updated reports whether something is written into the file itself.
func (it *PlanItem) Updated() bool { return len(it.Tags) > 0 }

// Plan is the result of a preview: one item per input file, in the order
// the files are numbered.
type Plan struct {
	Items []PlanItem
	// Edits says, for each step of the protocol, how many names it changed.
	// A step can change a name that a later step changes back.
	Edits []int
	// Warnings are about the run and not about one file: a list with more
	// lines than there are files. They stop nothing.
	Warnings []Problem
}

// Problems returns every issue in the plan.
func (p *Plan) Problems() []Problem {
	var ps []Problem
	for i := range p.Items {
		ps = append(ps, p.Items[i].Issues...)
	}
	return ps
}

// Changes counts the items that get a new name.
func (p *Plan) Changes() int {
	n := 0
	for i := range p.Items {
		if p.Items[i].Changed() {
			n++
		}
	}
	return n
}

// Updates counts the items that something is written into.
func (p *Plan) Updates() int {
	n := 0
	for i := range p.Items {
		if p.Items[i].Updated() {
			n++
		}
	}
	return n
}

// defaultCaseSensitive is the guess for a folder that was not probed.
func defaultCaseSensitive() bool {
	return runtime.GOOS != "darwin" && runtime.GOOS != "windows"
}

// nameKeys builds the function that tells whether two names in a folder
// are the same name. Accent forms (é as one code point or as two) always
// compare equal, on every system: APFS takes them for one name, and where
// a folder can hold both, as on NTFS, two files that look alike are a
// trap. Case compares equal when the folder is case-insensitive.
func nameKeys(folders map[string]Folder) func(dir, name string) string {
	fold := cases.Fold()
	return func(dir, name string) string {
		sensitive := defaultCaseSensitive()
		if f, ok := folders[dir]; ok {
			sensitive = f.CaseSensitive
		}
		name = norm.NFC.String(name)
		if !sensitive {
			// ToLower too: x/text folds the Cherokee letters to the other
			// case each way, so folding alone leaves the pair apart.
			name = norm.NFC.String(strings.ToLower(fold.String(name)))
		}
		return dir + "\x00" + name
	}
}

// Preview computes the new name of every file and checks the result:
// collisions, names already taken and names the system would refuse. It
// reads nothing from disk. Items come back in the order they are numbered:
// the input order, or the chain's order_by.
func (c *Chain) Preview(in Input) Plan {
	order := make([]int, len(in.Files))
	for i := range order {
		order[i] = i
	}
	if c.orderBy != "" {
		sortFiles(in.Files, order, c.orderBy)
	}
	plan := Plan{Items: make([]PlanItem, len(order))}
	key := nameKeys(in.Folders)
	total := len(order)
	if in.Selected != nil {
		total = 0
		for _, selected := range in.Selected {
			if selected {
				total++
			}
		}
	}
	run := newRunState()
	run.remember = c.groupByStem
	run.edits = make([]int, c.count)
	run.track = in.Track
	plan.Edits = run.edits
	c.measure(run, in, order, total)
	leaders := map[string]int{} // folder and stem → the first file with them
	marked := 0                 // the items that got marks: see Input.TrackLimit

	// Pass 1: new names.
	for i, source := range order {
		entry := &in.Files[source]
		if in.Selected != nil && !in.Selected[source] {
			same := key(entry.Dir, entry.Name)
			plan.Items[i] = PlanItem{Dir: entry.Dir, From: entry.Name, To: entry.Name, IsDir: entry.IsDir, Source: source, fromKey: same, toKey: same}
			continue
		}
		ctx := newFileCtx(entry, i, total, run)
		leader, follows := -1, false
		if c.groupByStem && !entry.IsDir {
			group := entry.Dir + "\x00" + ctx.Stem
			if leader, follows = leaders[group]; !follows {
				leaders[group], leader = i, -1
			}
		}
		ctx.leader = leader
		to, issues := c.rename(ctx)
		var fromMarks, toMarks []Mark
		if ctx.tr != nil {
			fromMarks, toMarks = ctx.tr.from, ctx.tr.to
		}
		if follows {
			// The name of the first file of its group, and its own extension
			// as the chain left it.
			first := &plan.Items[leader]
			stem, _ := splitName(first.To, false)
			own, ext := splitName(to, false)
			fromMarks, toMarks = nil, nil
			if tr := ctx.tr; tr != nil && tr.apart && first.apart {
				// The marks likewise. The two files had one name, so the
				// first one's marks fit the old name of this one too. Not
				// where a name took text of an extension or gave it some:
				// the two files do not share that.
				all := func(marks []Mark, name string) []Mark {
					if marks == nil && name != "" { // nothing happened to the name
						// Character by character, as the marks of a name are.
						return []Mark{{Text: string([]rune(norm.NFC.String(name))), Step: -1}}
					}
					return marks
				}
				n := runeLen(ctx.Stem)
				fromMarks = joinMarks(all(first.FromMarks, first.From), n, all(tr.from, entry.Name), n)
				toMarks = joinMarks(all(first.ToMarks, first.To), runeLen(norm.NFC.String(stem)), all(tr.to, to), runeLen(norm.NFC.String(own)))
				if !tells(fromMarks) && !tells(toMarks) {
					fromMarks, toMarks = nil, nil
				}
			}
			to = joinName(stem, ext)
		}
		item := &plan.Items[i]
		*item = PlanItem{Dir: entry.Dir, From: entry.Name, To: to, IsDir: entry.IsDir, Issues: issues, Source: source, seen: seenOf(entry)}
		item.apart = ctx.tr != nil && ctx.tr.apart
		tags, unwritable := tagChanges(ctx)
		item.Tags, item.Issues = tags, append(item.Issues, unwritable...)
		if item.Changed() && run.track {
			item.FromMarks, item.ToMarks = fromMarks, toMarks
			if marked++; marked == in.TrackLimit {
				run.track = false
			}
		}
		item.fromKey = key(entry.Dir, entry.Name)
		item.toKey = key(entry.Dir, to)
		if item.Changed() {
			for _, p := range checkName(entry.Dir, to, in.Rules) {
				item.Issues = append(item.Issues, p.forFile(i))
			}
		}
	}
	plan.Warnings = run.unusedLines()

	// Pass 2: two items that end with the same name.
	byTarget := make(map[string][]int, len(plan.Items))
	for i := range plan.Items {
		item := &plan.Items[i]
		byTarget[item.toKey] = append(byTarget[item.toKey], i)
	}
	for _, group := range byTarget {
		if len(group) < 2 {
			continue
		}
		for _, i := range group {
			item := &plan.Items[i]
			if !item.Changed() {
				continue
			}
			other := group[0]
			if other == i {
				other = group[1]
			}
			// Prefer naming a file that keeps its name: that one exists already.
			for _, j := range group {
				if j != i && !plan.Items[j].Changed() {
					other = j
				}
			}
			if plan.Items[other].Changed() {
				item.Issues = append(item.Issues, problem("name.duplicate", "",
					Message{"problem.name.duplicate", "{other} would get the same name: {name}", "Shown on a file whose new name another file would also get; {other} is the other file's current name, {name} that new name."},
					"other", plan.Items[other].From, "name", item.To).
					with("name", item.To).with("other", plan.Items[other].From).forFile(i))
			} else {
				item.Issues = append(item.Issues, problem("name.exists", "",
					Message{"problem.name.exists", "A file named {name} already exists", "Shown on a file whose new name is taken by a file that keeps its name; {name} is that file's name."},
					"name", plan.Items[other].From).
					with("name", plan.Items[other].From).forFile(i))
			}
		}
	}

	// Pass 3: names taken by files outside the batch. A folder that tells
	// accent forms apart can hold two files under what is one name here,
	// so the files are counted: a name is free when every file that has
	// it is in the batch, where pass 2 and the ordering deal with it.
	inBatch := make(map[string]int, len(plan.Items)) // name → the batch files that have it
	spelled := make(map[string]bool, len(plan.Items))
	for i := range plan.Items {
		item := &plan.Items[i]
		inBatch[item.fromKey]++
		spelled[item.Dir+"\x00"+item.From] = true
	}
	listed := map[string]int{}   // name → the files of the folder that have it
	taken := map[string]string{} // name → how the folder spells it, for a file outside the batch if it can tell
	for dir, folder := range in.Folders {
		for _, name := range folder.Names {
			k := key(dir, name)
			listed[k]++
			if _, ok := taken[k]; !ok || !spelled[dir+"\x00"+name] {
				taken[k] = name
			}
		}
	}
	for i := range plan.Items {
		item := &plan.Items[i]
		if !item.Changed() || listed[item.toKey] <= inBatch[item.toKey] {
			continue
		}
		existing := taken[item.toKey]
		item.Issues = append(item.Issues, problem("name.exists", "",
			Message{"problem.name.exists", "A file named {name} already exists", "Shown on a file whose new name is taken by a file that keeps its name; {name} is that file's name."},
			"name", existing).with("name", existing).forFile(i))
	}
	return plan
}

// sortFiles puts order, a list of indexes into files, in the order of one
// of orderKeys, keeping ties as they were.
func sortFiles(files []FileEntry, order []int, by string) {
	field, descending := strings.TrimPrefix(by, "-"), strings.HasPrefix(by, "-")
	less := func(a, b *FileEntry) bool {
		switch field {
		case "modified":
			return a.ModTime.Before(b.ModTime)
		case "created":
			return a.Created.Before(b.Created)
		case "size":
			return a.Size < b.Size
		}
		return naturalLess(a.Name, b.Name)
	}
	sort.SliceStable(order, func(i, j int) bool {
		a, b := &files[order[i]], &files[order[j]]
		if descending {
			return less(b, a)
		}
		return less(a, b)
	})
}

// naturalLess compares names the way people do: ignoring case, and with
// runs of digits compared as numbers, so file2 comes before file10.
func naturalLess(a, b string) bool {
	x, y := strings.ToLower(a), strings.ToLower(b)
	for len(x) > 0 && len(y) > 0 {
		if isDigit(x[0]) && isDigit(y[0]) {
			i, j := digitRun(x), digitRun(y)
			nx, ny := strings.TrimLeft(x[:i], "0"), strings.TrimLeft(y[:j], "0")
			if len(nx) != len(ny) {
				return len(nx) < len(ny)
			}
			if nx != ny {
				return nx < ny
			}
			x, y = x[i:], y[j:]
			continue
		}
		if x[0] != y[0] {
			return x[0] < y[0]
		}
		x, y = x[1:], y[1:]
	}
	if len(x) != len(y) {
		return len(x) < len(y)
	}
	return a < b
}

func isDigit(c byte) bool { return c >= '0' && c <= '9' }

func digitRun(s string) int {
	i := 0
	for i < len(s) && isDigit(s[i]) {
		i++
	}
	return i
}
