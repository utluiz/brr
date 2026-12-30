package core

import (
	"fmt"
	"hash/fnv"
	"math/rand/v2"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/dlclark/regexp2"
	"golang.org/x/text/unicode/norm"
)

// Set C: actions that need more than the text: the file's place in the
// list, its dates, its folder, or a list read from a file.

func init() {
	Register("Add a number that counts up", func() Action { return &Numbering{} })
	Register("Add random characters", func() Action { return &Random{} })
	Register("Add a date of the file", func() Action { return &AddDate{} })
	Register("Add the name of the folder", func() Action { return &AddFolderName{} })
	Register("Build the name from tokens", func() Action { return &NameTemplate{} })
	Register("Take names from a list file, in order", func() Action { return &NamesFromList{} })
	Register("Look up each name in a list of old and new names", func() Action { return &RenamePairs{} })
}

// place puts add into text at a position, with the separator between it
// and whatever text is on each side.
func place(ctx *FileCtx, text, add string, at Position, sep string) string {
	cs := chars(text)
	i := at.resolve(len(cs))
	left, right := join(cs[:i]), join(cs[i:])
	e, cut := ctx.edit(text), runeLen(left)
	e.keep(0, cut)
	if left != "" {
		left += sep
		e.add(sep)
	}
	e.add(add)
	if right != "" {
		right = sep + right
		e.add(sep)
	}
	e.rest(cut)
	e.done()
	return left + add + right
}

// parseSeparator reads the text that goes between a value and the name.
// It goes into every name, so it must be text that a name can hold.
func parseSeparator(text string) (*Template, []Problem) {
	sep, ps := parseTemplate("separator", text, false)
	for _, p := range sep.parts {
		if p.kind != partLiteral {
			continue
		}
		if bad := checkNameText("separator", p.text); len(bad) > 0 {
			return sep, append(ps, bad...)
		}
	}
	return sep, ps
}

// maxCounter is the largest number a counter starts at or skips: 15
// digits. A step has 9 at most. That is far more than any list needs, and
// little enough that counting on never passes the largest number there
// is and starts again below zero.
const maxCounter int64 = 999_999_999_999_999

// Numbering adds a counter.
type Numbering struct {
	Start     int      `ren:"start" default:"1" min:"-999999999999999" max:"999999999999999" help:"First number"`
	Step      int      `ren:"step" default:"1" min:"-999999999" max:"999999999" help:"How much to add each time; negative counts down"`
	Width     Digits   `ren:"width" default:"auto" help:"Number of digits, padded with zeros: a number, or auto to fit the list"`
	Format    string   `ren:"format" enum:"decimal,hex,octal,binary,roman,letters,custom" default:"decimal" help:"How the number is written"`
	Alphabet  string   `ren:"alphabet" help:"Symbols for format custom, lowest first"`
	Uppercase bool     `ren:"uppercase" help:"Write hex, roman and letters in capitals"`
	Repeat    int      `ren:"repeat" default:"1" min:"1" help:"Give each number to this many files"`
	Skip      string   `ren:"skip" help:"Numbers never to use, such as 5-7,13"`
	ResetPer  string   `ren:"reset_per" enum:"none,folder,extension" default:"none" help:"Start again for each folder or extension"`
	At        Position `ren:"at" default:"end" help:"Where: start, end, or a number of characters in"`
	Separator string   `ren:"separator,tokens" default:"_" help:"Text between the number and the name"`
}

func (a *Numbering) Type() string { return "numbering" }

type numberRange struct{ lo, hi int }

func parseSkip(text string) ([]numberRange, error) {
	var out []numberRange
	for _, part := range strings.Split(text, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		first, last, isRange := strings.Cut(part, "-")
		lo, err := strconv.Atoi(strings.TrimSpace(first))
		hi := lo
		if err == nil && isRange {
			hi, err = strconv.Atoi(strings.TrimSpace(last))
		}
		if err != nil || hi < lo {
			return nil, because(Message{"reason.skip.shape", "skip looks like 5-7,13", "Why the numbers to skip of a numbering rule cannot be read; skip is the field's name, kept in English, and 5-7,13 shows how it is written."})
		}
		if int64(hi) > maxCounter {
			return nil, because(Message{"reason.skip.too_long", "skip takes numbers of up to 15 digits", "Why the numbers to skip of a numbering rule cannot be read: one is too long; skip is the field's name, kept in English."})
		}
		out = append(out, numberRange{lo, hi})
	}
	return out, nil
}

// numberSeq walks the numbers of a counter, leaving out the skipped ones.
type numberSeq struct {
	index, value int
	started      bool
	// width is the width that fits the numbers, once fitted: see fitWidth.
	width  int
	fitted bool
}

func (a *Numbering) advance(s *numberSeq, skip []numberRange, index int) int {
	// past leaves a skipped range in one jump, however wide the range is.
	past := func(n int) int {
		for again := true; again; {
			again = false
			for _, r := range skip {
				if n < r.lo || n > r.hi {
					continue
				}
				if a.Step > 0 {
					n += ((r.hi-n)/a.Step + 1) * a.Step
				} else {
					n += ((n-r.lo)/-a.Step + 1) * a.Step
				}
				again = true
			}
		}
		return n
	}
	if !s.started || index < s.index {
		s.started, s.index, s.value = true, 0, past(a.Start)
	}
	for s.index < index {
		s.index++
		s.value = past(s.value + a.Step)
	}
	return s.value
}

// fitsList says that the width depends on the numbers the other files
// get, and whether each folder or extension has numbers of its own.
func (a *Numbering) fitsList() (fits, grouped bool) {
	return a.Width.auto, a.ResetPer == "folder" || a.ResetPer == "extension"
}

// fitWidth is the width of the largest number that the files of a group
// get. Chain.measure counts those numbers before the names are made.
// Where it did not, the size of the list stands in, as if every file got
// a number of this group.
func (a *Numbering) fitWidth(ctx *FileCtx, state *numberSeq, group string, index int, skip []numberRange, symbols []string) int {
	if state.fitted && !ctx.run.measuring {
		return state.width
	}
	key := strconv.Itoa(ctx.step) + "\x00" + group
	if ctx.run.measuring {
		ctx.run.reached[key] = max(ctx.run.reached[key], index+1)
		return 0
	}
	if count, counted := ctx.run.reached[key]; counted {
		state.width = a.widthUpTo(count-1, skip, symbols)
	} else {
		w := ctx.sequence("width")
		if w.value == nil {
			w.value = a.widthUpTo(max(ctx.Total-1, 0)/a.Repeat, skip, symbols)
		}
		state.width = w.value.(int)
	}
	state.fitted = true
	return state.width
}

// widthUpTo is the width of the widest of the numbers 0 to last of the
// counter. They go one way, so it is the first one or the last.
func (a *Numbering) widthUpTo(last int, skip []numberRange, symbols []string) int {
	width := 0
	for _, index := range []int{0, last} {
		if digits, err := formatNumber(a.advance(&numberSeq{}, skip, index), a.Format, symbols, 0); err == nil {
			width = max(width, len(chars(strings.TrimPrefix(digits, "-"))))
		}
	}
	return width
}

func (a *Numbering) Compile() (Transform, []Problem) {
	sep, ps := parseSeparator(a.Separator)
	if a.Step == 0 {
		ps = append(ps, problem("field.range", "step",
			Message{"problem.field.range.numbering_step", "step must not be 0", "Numbering rule: the amount the number grows by from one file to the next is zero; step is that field's name."}))
	}
	skip, err := parseSkip(a.Skip)
	if err != nil {
		ps = append(ps, problem("field.format", "skip",
			Message{"problem.field.format.reason", "{error}", "A field of a rule holds a text that cannot be read, such as a date format; {error} is the whole sentence that says why."},
			"error", capital{err}).with("value", a.Skip))
	}
	var symbols []string
	if a.Format == "custom" {
		symbols = chars(a.Alphabet)
		seen := map[string]bool{}
		for _, s := range symbols {
			if seen[s] {
				ps = append(ps, problem("field.format", "alphabet",
					Message{"problem.field.format.alphabet_repeat", "alphabet has {symbol} more than once", "Rule that adds a number or random characters from a custom set of symbols: one is repeated; {symbol} is that symbol; alphabet names the field."},
					"symbol", s).with("value", s))
				break
			}
			seen[s] = true
		}
		if len(symbols) < 2 {
			ps = append(ps, problem("field.required", "alphabet",
				Message{"problem.field.required.numbering_alphabet", "format custom needs an alphabet of at least 2 symbols", "Numbering rule: the custom format is chosen and its set holds fewer than two symbols; format and alphabet are field names, custom a value."}))
		}
		ps = append(ps, checkNameText("alphabet", a.Alphabet)...)
	} else if a.Alphabet != "" {
		ps = append(ps, problem("field.conflict", "alphabet",
			Message{"problem.field.conflict.numbering_alphabet", "alphabet works only with format custom", "Numbering rule: a custom set of symbols is given but not chosen; alphabet and format are field names, custom a value of format."}))
	}
	if len(ps) > 0 {
		return nil, ps
	}
	return func(text string, ctx *FileCtx) (string, error) {
		group := ""
		switch a.ResetPer {
		case "folder":
			group = ctx.Entry.Dir
		case "extension":
			group = strings.ToLower(ctx.Ext)
		}
		s := ctx.sequence("number\x00" + group)
		index := ctx.seq("number\x00"+group) / a.Repeat
		state, _ := s.value.(*numberSeq)
		if state == nil {
			state = &numberSeq{}
			s.value = state
		}
		n := a.advance(state, skip, index)

		width := a.Width.n
		if a.Width.auto {
			width = a.fitWidth(ctx, state, group, index, skip, symbols)
		}
		number, err := formatNumber(n, a.Format, symbols, width)
		if err != nil {
			return text, err
		}
		if a.Uppercase && a.Format != "custom" {
			number = strings.ToUpper(number)
		}
		between, err := sep.expand(ctx)
		if err != nil {
			return text, err
		}
		return place(ctx, text, number, a.At, between), nil
	}, nil
}

var romanNumerals = []struct {
	value int
	text  string
}{{1000, "m"}, {900, "cm"}, {500, "d"}, {400, "cd"}, {100, "c"}, {90, "xc"}, {50, "l"}, {40, "xl"}, {10, "x"}, {9, "ix"}, {5, "v"}, {4, "iv"}, {1, "i"}}

// formatNumber writes n in a format, padded to width digits where the
// format has a zero.
func formatNumber(n int, format string, symbols []string, width int) (string, error) {
	var digits string
	zero := "0"
	switch format {
	case "roman":
		if n < 1 || n > 3999 {
			return "", because(Message{"reason.number.roman", "roman numerals go from 1 to 3999, not {n}", "Why a numbering rule fails on a file; {n} is the number the file would get."}, "n", n)
		}
		var b strings.Builder
		for _, r := range romanNumerals {
			for n >= r.value {
				b.WriteString(r.text)
				n -= r.value
			}
		}
		return b.String(), nil
	case "letters":
		if n < 1 {
			return "", because(Message{"reason.number.letters", "letters start at 1 (a), not {n}", "Why a numbering rule that counts in letters fails on a file; {n} is the number the file would get."}, "n", n)
		}
		var out []byte
		for n > 0 {
			n--
			out = append([]byte{byte('a' + n%26)}, out...)
			n /= 26
		}
		return string(out), nil
	case "custom":
		if n < 0 {
			return "", because(Message{"reason.number.custom_negative", "a custom alphabet cannot write the negative number {n}", "Why a numbering rule that counts with the user's own symbols fails on a file; {n} is the number the file would get."}, "n", n)
		}
		zero = symbols[0]
		var out []string
		for ok := true; ok; ok = n > 0 {
			out = append([]string{symbols[n%len(symbols)]}, out...)
			n /= len(symbols)
		}
		for len(out) < width {
			out = append([]string{zero}, out...)
		}
		return join(out), nil
	case "hex":
		digits = strconv.FormatInt(int64(n), 16)
	case "octal":
		digits = strconv.FormatInt(int64(n), 8)
	case "binary":
		digits = strconv.FormatInt(int64(n), 2)
	default:
		digits = strconv.Itoa(n)
	}
	sign := ""
	if strings.HasPrefix(digits, "-") {
		sign, digits = "-", digits[1:]
	}
	if pad := width - len(digits); pad > 0 {
		digits = strings.Repeat(zero, pad) + digits
	}
	return sign + digits, nil
}

// Random adds random characters. The value depends only on the file and
// the seed, so a preview shows the same text every time it is built.
type Random struct {
	Length    int      `ren:"length" default:"8" min:"1" max:"64" help:"Number of characters"`
	Chars     string   `ren:"chars" enum:"alphanumeric,digits,letters,hex,custom" default:"alphanumeric" help:"Characters to draw from; letters are lower case, since many disks ignore case"`
	Alphabet  string   `ren:"alphabet" help:"Characters for chars custom"`
	UUID      bool     `ren:"uuid" help:"Add a UUID instead"`
	Seed      int      `ren:"seed" help:"Change it to get other values"`
	At        Position `ren:"at" default:"end" help:"Where: start, end, or a number of characters in"`
	Separator string   `ren:"separator,tokens" default:"_" help:"Text between the random text and the name"`
}

func (a *Random) Type() string { return "random" }

var randomSets = map[string]string{
	"alphanumeric": "abcdefghijklmnopqrstuvwxyz0123456789",
	"digits":       "0123456789",
	"letters":      "abcdefghijklmnopqrstuvwxyz",
	"hex":          "0123456789abcdef",
}

func (a *Random) Compile() (Transform, []Problem) {
	sep, ps := parseSeparator(a.Separator)
	if a.UUID && isSet(a, "length") {
		ps = append(ps, problem("field.conflict", "length",
			Message{"problem.field.conflict.random_length", "length works only without uuid", "Random characters rule: a length is given although a UUID, which has its own length, is asked for; length and uuid are field names."}))
	}
	symbols := chars(randomSets[a.Chars])
	if a.Chars == "custom" {
		symbols = chars(a.Alphabet)
		seen := map[string]bool{}
		for _, s := range symbols {
			if seen[s] {
				ps = append(ps, problem("field.format", "alphabet",
					Message{"problem.field.format.alphabet_repeat", "alphabet has {symbol} more than once", "Rule that adds a number or random characters from a custom set of symbols: one is repeated; {symbol} is that symbol; alphabet names the field."},
					"symbol", s).with("value", s))
				break
			}
			seen[s] = true
		}
		if len(symbols) < 2 {
			ps = append(ps, problem("field.required", "alphabet",
				Message{"problem.field.required.random_alphabet", "chars custom needs an alphabet of at least 2 characters", "Random characters rule: the custom set is chosen and holds fewer than two characters; chars and alphabet are field names, custom a value."}))
		}
		ps = append(ps, checkNameText("alphabet", a.Alphabet)...)
	} else if a.Alphabet != "" {
		ps = append(ps, problem("field.conflict", "alphabet",
			Message{"problem.field.conflict.random_alphabet", "alphabet works only with chars custom", "Random characters rule: a custom set is given but not chosen; alphabet and chars are field names, custom a value of chars."}))
	}
	if len(ps) > 0 {
		return nil, ps
	}
	return func(text string, ctx *FileCtx) (string, error) {
		var value string
		if a.UUID {
			value = randomUUID(ctx.rng(a.Seed))
		} else {
			var err error
			if value, err = ctx.randomText(a.Seed, symbols, a.Length); err != nil {
				return text, err
			}
		}
		between, err := sep.expand(ctx)
		if err != nil {
			return text, err
		}
		return place(ctx, text, value, a.At, between), nil
	}, nil
}

// rng is the file's own random source for the current step. It is seeded
// from the file's path, so the same file always draws the same values.
func (ctx *FileCtx) rng(seed int) *rand.Rand {
	if r := ctx.rngs[ctx.step]; r != nil {
		return r
	}
	h := fnv.New64a()
	fmt.Fprintf(h, "%d\x00%d\x00%s\x00%s", seed, ctx.step, ctx.Entry.Dir, ctx.Entry.Name)
	a := h.Sum64()
	h.Write([]byte{0})
	if ctx.rngs == nil {
		ctx.rngs = map[int]*rand.Rand{}
	}
	r := rand.New(rand.NewPCG(a, h.Sum64())) //nolint:gosec // no secret: a file draws the same values again, on purpose
	ctx.rngs[ctx.step] = r
	return r
}

// randomText draws a text no other file of the run has drawn in this step.
func (ctx *FileCtx) randomText(seed int, symbols []string, length int) (string, error) {
	s := ctx.sequence("random")
	used, _ := s.value.(map[string]bool)
	if used == nil {
		used = map[string]bool{}
		s.value = used
	}
	r := ctx.rng(seed)
	for range 1000 {
		var b strings.Builder
		for range length {
			b.WriteString(symbols[r.IntN(len(symbols))])
		}
		if value := b.String(); !used[value] {
			used[value] = true
			return value, nil
		}
	}
	// Nearly every text is taken: go through them all, from a random one,
	// so that only a file with no text left to take fails.
	if all := textCount(len(symbols), length); all > 0 {
		first := r.IntN(all)
		for i := range all {
			if value := nthText(symbols, length, (first+i)%all); !used[value] {
				used[value] = true
				return value, nil
			}
		}
	}
	return "", because(Message{"reason.random.too_few", "{length} characters are too few to give every file a different random text", "Why a rule that writes a random text fails on a file; {length} is the number of characters asked for."}, "length", length)
}

// textCount is how many texts of a length the symbols make, or 0 when they
// are too many to go through; so many are never nearly all taken.
func textCount(symbols, length int) int {
	all := 1
	for range length {
		if all *= symbols; all > 1<<24 {
			return 0
		}
	}
	return all
}

// nthText is text n of those, counted in the symbols as digits.
func nthText(symbols []string, length, n int) string {
	out := make([]string, length)
	for i := length - 1; i >= 0; i-- {
		out[i] = symbols[n%len(symbols)]
		n /= len(symbols)
	}
	return join(out)
}

func randomUUID(r *rand.Rand) string {
	var b [16]byte
	for i := range b {
		b[i] = byte(r.IntN(256))
	}
	b[6] = b[6]&0x0f | 0x40 // version 4
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}

// AddDate adds one of the file's dates.
type AddDate struct {
	Format    string   `ren:"format,primary" default:"YYYY-MM-DD" help:"Date format, from YYYY YY MMMM MMM MM M DD D hh mm ss; other letters go between [ and ]"`
	Source    string   `ren:"source" enum:"modified,created,accessed,now,taken" default:"modified" help:"Which date; the one a photo or a video was taken on is read from inside the file"`
	At        Position `ren:"at" help:"Where: start, end, or a number of characters in"`
	Separator string   `ren:"separator,tokens" default:"_" help:"Text between the date and the name"`
	Offset    string   `ren:"offset" help:"Move the date by an amount of time before it is written: +1d is a day later, -2h two hours earlier, +1y 6mo a year and six months later; the units are y, mo, w, d, h, m and s"`
	Timezone  string   `ren:"timezone" enum:"local,utc" default:"local" help:"Time zone the date is written in"`
}

func (a *AddDate) Type() string { return "add_date" }

// reads says that the date a photo or a video was taken is inside it.
func (a *AddDate) reads() []string {
	if a.Source == "taken" {
		return takenReads
	}
	return nil
}

func (a *AddDate) Compile() (Transform, []Problem) {
	sep, ps := parseSeparator(a.Separator)
	layout, err := ParseDateLayout(a.Format)
	if err != nil {
		ps = append(ps, problem("field.format", "format",
			Message{"problem.field.format.reason", "{error}", "A field of a rule holds a text that cannot be read, such as a date format; {error} is the whole sentence that says why."},
			"error", capital{err}).with("value", a.Format))
	}
	shift, err := ParseDateShift(a.Offset)
	if err != nil {
		ps = append(ps, problem("field.format", "offset",
			Message{"problem.field.format.reason", "{error}", "A field of a rule holds a text that cannot be read, such as a date format; {error} is the whole sentence that says why."},
			"error", capital{err}).with("value", a.Offset))
	}
	if len(ps) > 0 {
		return nil, ps
	}
	return func(text string, ctx *FileCtx) (string, error) {
		t, err := ctx.date(a.Source)
		if err != nil {
			return text, err
		}
		if a.Timezone == "utc" {
			t = t.UTC()
		}
		t = shift.Apply(t)
		between, err := sep.expand(ctx)
		if err != nil {
			return text, err
		}
		return place(ctx, text, layout.Format(t), a.At, between), nil
	}, nil
}

// when returns one of the file's dates: in local time for a date the
// system keeps, and with the digits of the clock that wrote it for the
// date a photo or a video was taken (see clockTime). It is the zero time
// for a date the file does not have.
func (ctx *FileCtx) when(source string) (time.Time, error) {
	var t time.Time
	switch source {
	case "taken":
		return ctx.taken()
	case "now":
		t = ctx.run.now
	case "created":
		t = ctx.Entry.Created
	case "accessed":
		t = ctx.Entry.Accessed
	default:
		t = ctx.Entry.ModTime
	}
	if t.IsZero() {
		return t, nil
	}
	return t.Local(), nil
}

// date returns one of the file's dates, as when does. A file without
// that date is an error.
func (ctx *FileCtx) date(source string) (time.Time, error) {
	t, err := ctx.when(source)
	if err != nil || !t.IsZero() {
		return t, err
	}
	switch source {
	case "taken":
		return t, because(Message{"reason.date.none.taken", "the file does not say when it was taken", "Why a rule that uses the date a photo or a video was taken fails on a file: the file is neither, or holds no such date."})
	case "created":
		return t, because(Message{"reason.date.none.created", "the file has no created date", "Why a rule that uses a date fails on a file: the system gives no date of creation for it."})
	case "accessed":
		return t, because(Message{"reason.date.none.accessed", "the file has no accessed date", "Why a rule that uses a date fails on a file: the system gives no date of last access for it."})
	}
	return t, because(Message{"reason.date.none.modified", "the file has no modified date", "Why a rule that uses a date fails on a file: the system gives no date of last change for it."})
}

// AddFolderName adds the names of the folders the file is in.
type AddFolderName struct {
	Levels    int      `ren:"levels" default:"1" min:"1" max:"20" help:"How many folders up to include"`
	At        Position `ren:"at" help:"Where: start, end, or a number of characters in"`
	Separator string   `ren:"separator,tokens" default:"_" help:"Text between the folder names and the name"`
}

func (a *AddFolderName) Type() string { return "add_folder_name" }

func (a *AddFolderName) Compile() (Transform, []Problem) {
	sep, ps := parseSeparator(a.Separator)
	if len(ps) > 0 {
		return nil, ps
	}
	return func(text string, ctx *FileCtx) (string, error) {
		between, err := sep.expand(ctx)
		if err != nil {
			return text, err
		}
		folders := parents(ctx.Entry.Dir)
		if len(folders) > a.Levels {
			folders = folders[len(folders)-a.Levels:]
		}
		if len(folders) == 0 {
			return text, nil
		}
		return place(ctx, text, strings.Join(folders, between), a.At, between), nil
	}, nil
}

// parents lists the folder names of a path, outermost first, without the
// drive or share.
func parents(dir string) []string {
	dir = dir[len(filepath.VolumeName(dir)):]
	return strings.FieldsFunc(dir, func(r rune) bool { return r == '/' || r == filepath.Separator })
}

// NameTemplate builds the text from tokens, replacing what was there.
type NameTemplate struct {
	Text string `ren:"text,primary,tokens" help:"The new name, such as {date}_{name}_{counter:3}; empty removes the name"`
}

func (a *NameTemplate) Type() string { return "template" }

func (a *NameTemplate) Compile() (Transform, []Problem) {
	t, ps := parseTemplate("text", a.Text, false)
	if len(ps) > 0 {
		return nil, ps
	}
	return func(text string, ctx *FileCtx) (string, error) {
		// Nothing of the text is kept, but for what {name} and {ext} bring back.
		e := ctx.edit(text)
		out, err := t.write(ctx, nil, e)
		e.done()
		return out, err
	}, nil
}

// NamesFromList gives the nth file the nth line of a list file, without
// the spaces around it. Later steps can read the other columns of the
// line with {column:N}.
type NamesFromList struct {
	File   string `ren:"file,primary,required,path" help:"Text file with one name per line, or a CSV or TSV file"`
	Mode   string `ren:"mode" enum:"replace,prefix,suffix" default:"replace" help:"Replace the name, or add the line before or after it"`
	Column int    `ren:"column" default:"1" min:"1" help:"Column of a CSV or TSV file that holds the name"`
}

func (a *NamesFromList) Type() string { return "names_from_list" }

func (a *NamesFromList) Compile() (Transform, []Problem) {
	rows, err := loadList(a.File)
	if err != nil {
		return nil, []Problem{problem("list.unreadable", "file",
			Message{"problem.list.unreadable", "Cannot read {file}: {error}", "A rule's list file cannot be read; {file} is its path, {error} the reason."},
			"file", a.File, "error", err).with("file", a.File)}
	}
	return func(text string, ctx *FileCtx) (string, error) {
		n := ctx.seq("list")
		if n >= len(rows) {
			return text, because(Message{"reason.list.too_short", "the list has {lines} lines, and this is file {file}", "Why a rule that takes names from a list file fails on a file: the list is shorter than the list of files; {lines} is its number of lines, {file} the place of the file."}, "lines", len(rows), "file", n+1)
		}
		if s := ctx.sequence("list"); s.value == nil {
			s.value = listUse{step: ctx.step, file: a.File, lines: len(rows)}
		}
		ctx.row = trimRow(rows[n])
		if a.Column > len(ctx.row) || ctx.row[a.Column-1] == "" {
			return text, nil // an empty line keeps the name
		}
		line := ctx.row[a.Column-1]
		e := ctx.edit(text)
		defer e.done()
		switch a.Mode {
		case "prefix":
			e.add(line)
			e.rest(0)
			return line + text, nil
		case "suffix":
			e.rest(0)
			e.add(line)
			return text + line, nil
		}
		e.add(line)
		return line, nil
	}, nil
}

// RenamePairs looks the whole name up in a list of old and new names.
type RenamePairs struct {
	Pairs      []Pair `ren:"pairs" help:"Old and new names"`
	File       string `ren:"file,path" help:"CSV, TSV or JSON file of old and new names, instead of pairs"`
	Match      string `ren:"match" enum:"whole,part" default:"whole" help:"Match the whole name, or replace the old text wherever it is"`
	OnMiss     string `ren:"on_miss" enum:"keep,error" default:"keep" help:"What to do with a name that is not in the list"`
	IgnoreCase bool   `ren:"ignore_case" help:"Match upper and lower case alike"`
}

func (a *RenamePairs) Type() string { return "rename_pairs" }

func (a *RenamePairs) editsFullName() {}

func (a *RenamePairs) Compile() (Transform, []Problem) {
	pairs := a.Pairs
	switch {
	case a.File != "" && len(a.Pairs) > 0:
		return nil, []Problem{problem("field.conflict", "file",
			Message{"problem.field.conflict.pairs_file", "Use either pairs or file, not both", "Rule with a list of old and new names: the list is both typed and read from a file; pairs and file are field names."})}
	case a.File == "" && len(a.Pairs) == 0:
		return nil, []Problem{problem("field.required", "pairs",
			Message{"problem.field.required.pairs", "rename_pairs needs pairs or a file", "Rule with a list of old and new names: no list is typed and no file is given; rename_pairs names the rule, pairs a field."})}
	case a.File != "":
		rows, err := loadList(a.File)
		if err != nil {
			return nil, []Problem{problem("list.unreadable", "file",
				Message{"problem.list.unreadable", "Cannot read {file}: {error}", "A rule's list file cannot be read; {file} is its path, {error} the reason."},
				"file", a.File, "error", err).with("file", a.File)}
		}
		for i, row := range rows {
			if len(row) == 1 && row[0] == "" {
				continue
			}
			if len(row) < 2 {
				return nil, []Problem{problem("list.format", "file",
					Message{"problem.list.format", "Line {line} of {file} needs two columns: the old name and the new one", "Rule whose old and new names come from a file: a line has one column; {line} is the line's number, {file} the file's path."},
					"line", i+1, "file", a.File).with("line", i+1)}
			}
			pairs = append(pairs, Pair{row[0], row[1]})
		}
	}
	fold := func(s string) string {
		s = norm.NFC.String(s) // the form the names are compared in: see Chain.rename
		if a.IgnoreCase {
			return strings.ToLower(s)
		}
		return s
	}
	var ps []Problem
	lookup := map[string]string{}
	for i, pair := range pairs {
		if pair.From == "" {
			ps = append(ps, problem("field.required", pointer("pairs", i)[1:],
				Message{"problem.field.required.pairs_old_name", "The old name is empty", "Rule with a list of old and new names: a pair has no old name."}))
			continue
		}
		if _, dup := lookup[fold(pair.From)]; dup && a.Match == "whole" && a.File == "" {
			ps = append(ps, problem("field.conflict", pointer("pairs", i)[1:],
				Message{"problem.field.conflict.pairs_twice", "{name} is in the list twice", "Warning on the rule with a list of old and new names: an old name is listed twice; {name} is that name."},
				"name", pair.From).warning())
			continue
		}
		lookup[fold(pair.From)] = pair.To
	}
	if HasErrors(ps) {
		return nil, ps
	}
	if a.Match == "part" {
		// One pass over the name, as replace_list makes: what a pair put in
		// is not replaced again by the next one.
		list := &listFinder{ignoreCase: a.IgnoreCase}
		for _, pair := range pairs {
			old := &Template{parts: []templatePart{{kind: partLiteral, text: norm.NFC.String(pair.From)}}}
			list.texts = append(list.texts, &finder{text: old})
		}
		if err := list.prepare(); err != nil {
			return nil, []Problem{regexProblem("pairs", err)}
		}
		return func(text string, ctx *FileCtx) (string, error) {
			re, err := list.regex(ctx)
			if err != nil {
				return text, err
			}
			out, err := replaceMatches(ctx, re, text, OccurrenceAll, func(m *regexp2.Match, e *edit) (string, error) {
				for i := range pairs {
					if len(m.GroupByNumber(i+1).Captures) > 0 {
						e.add(pairs[i].To)
						return pairs[i].To, nil
					}
				}
				e.keepMatch(m)
				return m.String(), nil
			})
			if err != nil {
				return text, err
			}
			if out == text && a.OnMiss == "error" {
				return text, because(Message{"reason.list.no_match", "nothing in the list matches {name}", "Why a rule with a list of old and new names fails on a file: no pattern of the list fits the name; {name} is the file's name."}, "name", text)
			}
			return out, nil
		}, ps
	}
	return func(text string, ctx *FileCtx) (string, error) {
		if to, ok := lookup[fold(text)]; ok {
			// Another name altogether: nothing of the old one is kept.
			e := ctx.edit(text)
			e.add(to)
			e.done()
			return to, nil
		}
		if a.OnMiss == "error" {
			return text, because(Message{"reason.list.no_line", "the list has no line for {name}", "Why a rule with a list of old and new names fails on a file: the name is not among the old names; {name} is the file's name."}, "name", text)
		}
		return text, nil
	}, ps
}
