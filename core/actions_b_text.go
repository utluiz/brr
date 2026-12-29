package core

import (
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/dlclark/regexp2"
	"golang.org/x/text/unicode/norm"
)

// Set B, continued: the actions that work on characters.

// firstRune is the rune that decides what kind of character c is.
func firstRune(c string) rune {
	r, _ := utf8.DecodeRuneInString(c)
	return r
}

func isLower(c string) bool { return unicode.IsLower(firstRune(c)) }

func isUpper(c string) bool {
	r := firstRune(c)
	return unicode.IsUpper(r) || unicode.IsTitle(r)
}

// commaList splits a list written with commas and drops its empty items.
func commaList(s string) []string {
	var out []string
	for _, item := range strings.Split(s, ",") {
		if item = strings.TrimSpace(item); item != "" {
			out = append(out, item)
		}
	}
	return out
}

// Case changes upper and lower case.
type Case struct {
	To         string `ren:"to,primary,required" enum:"lower,upper,title,sentence,invert,first_letter,camel,pascal,snake,kebab" help:"The case to change to: title is Like This, sentence is Like this, invert swaps upper and lower case, first_letter only raises the first letter of each word, camel is likeThis, pascal is LikeThis, snake is like_this and kebab is like-this"`
	Exceptions string `ren:"exceptions" help:"Words to always write exactly as given here, separated by commas, such as CD, iPad"`
	SmallWords string `ren:"small_words" help:"Words that title case keeps in lower case unless they come first, separated by commas, such as a, an, of, the"`
	Delimiters string `ren:"delimiters" default:" -_." help:"The characters that separate words; a space always does"`
}

func (a *Case) Type() string { return "case" }

func (a *Case) Compile() (Transform, []Problem) {
	c := &caser{to: a.To, delims: map[string]bool{}, small: map[string]bool{}, kept: map[string]string{}}
	// The words are compared in NFC, as the names are: see Chain.rename.
	for _, d := range chars(norm.NFC.String(a.Delimiters)) {
		c.delims[d] = true
	}
	for _, w := range commaList(norm.NFC.String(a.SmallWords)) {
		c.small[strings.ToLower(w)] = true
	}
	c.keep = commaList(norm.NFC.String(a.Exceptions))
	// The longest first, so that CD-ROM is found before CD.
	slices.SortStableFunc(c.keep, func(x, y string) int { return len(y) - len(x) })
	alts := make([]string, len(c.keep))
	for i, w := range c.keep {
		c.kept[strings.ToLower(w)] = w
		alts[i] = "(" + regexp2.Escape(w) + ")"
	}
	if len(alts) > 0 {
		var err error
		c.keepRe, err = compileRegex(`(?<![\p{L}\p{N}])(?:`+strings.Join(alts, "|")+`)(?![\p{L}\p{N}\p{M}])`, true)
		if err != nil {
			return nil, []Problem{regexProblem("exceptions", err)}
		}
	}
	return func(text string, ctx *FileCtx) (string, error) { return c.apply(text, ctx) }, nil
}

// caser is a compiled Case.
type caser struct {
	to     string
	delims map[string]bool
	small  map[string]bool
	keep   []string          // the exceptions, in the order of keepRe's groups
	kept   map[string]string // each exception in lower case, and as written
	keepRe *regexp2.Regexp   // finds an exception as a whole word; nil without any
}

func (c *caser) apply(text string, ctx *FileCtx) (string, error) {
	given := text
	switch c.to {
	case "lower":
		text = strings.ToLower(text)
	case "upper":
		text = strings.ToUpper(text)
	case "invert":
		text = swapCase(text)
	case "sentence":
		cs := chars(text)
		lowerAll(cs)
		upperFirst(cs)
		text = join(cs)
	case "title", "first_letter":
		cs := chars(text)
		first := true
		c.eachWord(cs, func(word []string) {
			switch {
			case c.to == "first_letter":
				upperFirst(word)
			case !first && c.small[strings.ToLower(join(word))]:
				lowerAll(word)
			default:
				lowerAll(word)
				upperFirst(word)
			}
			first = false
		})
		text = join(cs)
	case "camel", "pascal", "snake", "kebab":
		// The words are joined anew: a letter in another case is that letter,
		// changed, and a separator put for another is that one, changed.
		out := c.joined(text)
		ctx.rewrote(given, out, compare{alter: true, fold: true})
		return out, nil
	}
	// Letter for letter: the ones in another case are changed.
	if e := ctx.edit(given); e != nil && text != given {
		e.change(0, e.n, text)
		e.done()
	}
	if c.keepRe == nil {
		return text, nil
	}
	return replaceMatches(ctx, c.keepRe, text, OccurrenceAll, func(m *regexp2.Match, e *edit) (string, error) {
		for i, w := range c.keep {
			if len(m.GroupByNumber(i+1).Captures) > 0 {
				e.change(m.Index, m.Index+m.Length, w)
				return w, nil
			}
		}
		e.keepMatch(m)
		return m.String(), nil
	})
}

func (c *caser) delimiter(ch string) bool {
	return c.delims[ch] || unicode.IsSpace(firstRune(ch))
}

// eachWord calls edit with every run of characters between delimiters.
func (c *caser) eachWord(cs []string, edit func(word []string)) {
	for i := 0; i < len(cs); {
		if c.delimiter(cs[i]) {
			i++
			continue
		}
		start := i
		for i < len(cs) && !c.delimiter(cs[i]) {
			i++
		}
		edit(cs[start:i])
	}
}

// joined splits the text into words, at delimiters and where a lower-case
// letter meets an upper-case one, and joins them in the new style.
func (c *caser) joined(text string) string {
	var words []string
	c.eachWord(chars(text), func(word []string) {
		if _, ok := c.kept[strings.ToLower(join(word))]; ok {
			words = append(words, join(word)) // an exception such as iPad stays whole
			return
		}
		start := 0
		for i := 1; i < len(word); i++ {
			if isLower(word[i-1]) && isUpper(word[i]) {
				words = append(words, join(word[start:i]))
				start = i
			}
		}
		words = append(words, join(word[start:]))
	})
	for i, w := range words {
		if keep, ok := c.kept[strings.ToLower(w)]; ok {
			words[i] = keep
			continue
		}
		if c.to == "snake" || c.to == "kebab" || (c.to == "camel" && i == 0) {
			words[i] = strings.ToLower(w)
			continue
		}
		cs := chars(w)
		lowerAll(cs)
		upperFirst(cs)
		words[i] = join(cs)
	}
	switch c.to {
	case "snake":
		return strings.Join(words, "_")
	case "kebab":
		return strings.Join(words, "-")
	}
	return join(words)
}

func lowerAll(cs []string) {
	for i, c := range cs {
		cs[i] = strings.ToLower(c)
	}
}

// upperFirst writes the first letter of cs in upper case. A letter right
// after a digit is left alone, so that 2nd does not become 2Nd.
func upperFirst(cs []string) {
	for i, c := range cs {
		if !unicode.IsLetter(firstRune(c)) {
			continue
		}
		if i == 0 || !unicode.IsDigit(firstRune(cs[i-1])) {
			cs[i] = strings.ToTitle(c)
		}
		return
	}
}

// Strip removes one or more kinds of character. A bracket or an emoji is
// its own kind, not a symbol.
type Strip struct {
	Class    string `ren:"class,primary,required" help:"What to remove: one or more of digits, letters, upper, lower, symbols, brackets, spaces, emoji and custom, separated by commas"`
	Chars    string `ren:"chars" help:"The characters that custom stands for"`
	Where    string `ren:"where" enum:"anywhere,leading,trailing" default:"anywhere" help:"Where to remove them: anywhere, or only the ones the text begins or ends with"`
	KeepOnly bool   `ren:"keep_only" help:"Keep these characters and remove all the others instead"`
}

func (a *Strip) Type() string { return "strip" }

var stripClasses = []string{"digits", "letters", "upper", "lower", "symbols", "brackets", "spaces", "emoji", "custom"}

const brackets = "()[]{}<>"

func (a *Strip) Compile() (Transform, []Problem) {
	classes := commaList(a.Class)
	var ps []Problem
	if len(classes) == 0 {
		ps = append(ps, problem("field.required", "class",
			Message{"problem.field.required.strip_class", "class is required", "Rule that removes kinds of character: no kind is given; class is the field's name."}))
	}
	for _, class := range classes {
		if !slices.Contains(stripClasses, class) {
			ps = append(ps, problem("field.enum", "class",
				Message{"problem.field.enum.strip_class", "{value} is not a kind of character. Use one or more of: {allowed}", "Rule that removes kinds of character: a word typed is not a kind; {value} is that word, in quotes, {allowed} the allowed words, separated by commas."},
				"value", strconv.Quote(class), "allowed", strings.Join(stripClasses, ", ")).
				with("value", class).with("allowed", stripClasses))
			break
		}
	}
	custom := map[string]bool{}
	if slices.Contains(classes, "custom") {
		if a.Chars == "" {
			ps = append(ps, problem("field.required", "chars",
				Message{"problem.field.required.strip_chars", "chars is required when class has custom", "Rule that removes kinds of character: custom is among the kinds and no characters are given; chars and class are field names."}))
		}
		for _, c := range chars(a.Chars) {
			custom[norm.NFC.String(c)] = true
		}
	} else if a.Chars != "" {
		ps = append(ps, problem("field.conflict", "chars",
			Message{"problem.field.conflict.strip_chars", "chars works only with class custom", "Rule that removes kinds of character: characters are given and custom is not among the kinds; chars and class are field names."}))
	}
	if len(ps) > 0 {
		return nil, ps
	}
	// A visible character is judged by its first rune, so a letter with
	// accents is a letter and a family emoji is one emoji.
	inClass := func(c string) bool {
		r := firstRune(c)
		for _, class := range classes {
			ok := false
			switch class {
			case "digits":
				ok = unicode.IsDigit(r)
			case "letters":
				ok = unicode.IsLetter(r)
			case "upper":
				ok = isUpper(c)
			case "lower":
				ok = unicode.IsLower(r)
			case "symbols":
				ok = (unicode.IsPunct(r) || unicode.IsSymbol(r)) && !strings.ContainsRune(brackets, r) && !isEmoji(c)
			case "brackets":
				ok = strings.ContainsRune(brackets, r)
			case "spaces":
				ok = unicode.IsSpace(r)
			case "emoji":
				ok = isEmoji(c)
			case "custom":
				ok = custom[norm.NFC.String(c)] // the whole character, so e is not é
			}
			if ok {
				return true
			}
		}
		return false
	}
	remove := func(c string) bool { return inClass(c) != a.KeepOnly }
	return func(text string, ctx *FileCtx) (string, error) {
		cs := chars(text)
		from, to := 0, len(cs)
		switch a.Where {
		case "leading":
			for from < to && remove(cs[from]) {
				from++
			}
		case "trailing":
			for to > from && remove(cs[to-1]) {
				to--
			}
		}
		e, pos := ctx.edit(text), 0
		kept := make([]string, 0, len(cs))
		for i, c := range cs {
			if i >= from && i < to && (a.Where != "anywhere" || !remove(c)) {
				kept = append(kept, c)
				if e != nil {
					e.keep(pos, pos+runeLen(c))
				}
			}
			if e != nil {
				pos += runeLen(c)
			}
		}
		e.done()
		return join(kept), nil
	}, nil
}

// isEmoji reports whether a visible character is a pictograph: one from
// the emoji blocks, one of the few drawn as emoji outside them, or a plain
// symbol such as © followed by the emoji selector U+FE0F.
func isEmoji(c string) bool {
	r := firstRune(c)
	switch {
	case r >= 0x1F000 && r <= 0x1FAFF, r >= 0x2600 && r <= 0x27BF:
		return true
	case r == 0x231A, r == 0x231B, r >= 0x23E9 && r <= 0x23EC, r == 0x23F0, r == 0x23F3,
		r == 0x25FD, r == 0x25FE, r == 0x2B1B, r == 0x2B1C, r == 0x2B50, r == 0x2B55:
		return true
	}
	return strings.ContainsRune(c, 0xFE0F)
}

// Clean tidies a name up. With no option set it trims and collapses spaces.
type Clean struct {
	Trim               bool `ren:"trim" help:"Remove the spaces at the start and at the end"`
	CollapseSpaces     bool `ren:"collapse_spaces" help:"Turn several spaces in a row into one"`
	SeparatorsToSpaces bool `ren:"separators_to_spaces" help:"Turn _ and . into spaces; a dot between two digits stays"`
	SplitCamelCase     bool `ren:"split_camel_case" help:"Put a space where a lower-case letter meets an upper-case one, so that MyFileName becomes My File Name"`
	RemoveBracketed    bool `ren:"remove_bracketed" help:"Remove text in round, square and curly brackets, with the brackets"`
	DuplicateWords     bool `ren:"duplicate_words" help:"Remove a word that repeats the word before it, whatever its case"`
}

func (a *Clean) Type() string { return "clean" }

func (a *Clean) Compile() (Transform, []Problem) {
	trim, collapse := a.Trim, a.CollapseSpaces
	if *a == (Clean{}) {
		trim, collapse = true, true
	}
	return func(text string, ctx *FileCtx) (string, error) {
		// Each of these only takes characters out, puts spaces in, or writes
		// a separator as a space: comparing the text before and after one of
		// them says which.
		tidy := func(on bool, do func(string) string) {
			if on {
				out := do(text)
				ctx.rewrote(text, out, compare{alter: true})
				text = out
			}
		}
		tidy(a.RemoveBracketed, removeBracketed)
		tidy(a.SeparatorsToSpaces, separatorsToSpaces)
		tidy(a.SplitCamelCase, splitCamelCase)
		tidy(a.DuplicateWords, dropRepeatedWords)
		tidy(collapse, collapseSpaces)
		tidy(trim, strings.TrimSpace)
		return text, nil
	}, nil
}

// bracketed matches the innermost bracketed texts.
var bracketed = regexp.MustCompile(`\([^()]*\)|\[[^\[\]]*\]|\{[^{}]*\}`)

func removeBracketed(text string) string {
	for {
		out := bracketed.ReplaceAllString(text, "")
		if out == text {
			return out
		}
		text = out // brackets inside brackets take another round
	}
}

func separatorsToSpaces(text string) string {
	runes := []rune(text)
	for i, r := range runes {
		betweenDigits := i > 0 && i+1 < len(runes) && unicode.IsDigit(runes[i-1]) && unicode.IsDigit(runes[i+1])
		if r == '_' || (r == '.' && !betweenDigits) {
			runes[i] = ' '
		}
	}
	return string(runes)
}

func splitCamelCase(text string) string {
	cs := chars(text)
	var b strings.Builder
	for i, c := range cs {
		if i > 0 && isLower(cs[i-1]) && isUpper(c) {
			b.WriteByte(' ')
		}
		b.WriteString(c)
	}
	return b.String()
}

// dropRepeatedWords removes a word, and the spaces before it, when it is
// the same as the word before.
func dropRepeatedWords(text string) string {
	var b strings.Builder
	prev := ""
	for len(text) > 0 {
		word := strings.TrimLeftFunc(text, unicode.IsSpace)
		gap := text[:len(text)-len(word)]
		if end := strings.IndexFunc(word, unicode.IsSpace); end >= 0 {
			word = word[:end]
		}
		text = text[len(gap)+len(word):]
		if word != "" && strings.EqualFold(word, prev) {
			continue
		}
		b.WriteString(gap)
		b.WriteString(word)
		prev = word
	}
	return b.String()
}

// collapseSpaces keeps the first of several spaces in a row.
func collapseSpaces(text string) string {
	var b strings.Builder
	space := false
	for _, r := range text {
		if !unicode.IsSpace(r) || !space {
			b.WriteRune(r)
		}
		space = unicode.IsSpace(r)
	}
	return b.String()
}

// Transliterate writes letters without their accents.
type Transliterate struct {
	Mode string `ren:"mode,primary" enum:"diacritics" default:"diacritics" help:"What to simplify: diacritics removes accents and writes special letters, such as the German sharp s, as plain ones"`
}

func (a *Transliterate) Type() string { return "transliterate" }

func (a *Transliterate) Compile() (Transform, []Problem) {
	return func(text string, ctx *FileCtx) (string, error) {
		out := removeAccents(text)
		ctx.rewrote(text, out, compare{alter: true}) // a letter without its accent is that letter, changed
		return out, nil
	}, nil
}

// plainLetters are the letters that do not come apart into a letter and an
// accent.
var plainLetters = map[rune]string{
	'ß': "ss", 'æ': "ae", 'Æ': "AE", 'ø': "o", 'Ø': "O", 'đ': "d", 'Đ': "D", 'ł': "l", 'Ł': "L",
	'œ': "oe", 'Œ': "OE", 'þ': "th", 'Þ': "Th", 'ð': "d", 'Ð': "D", 'ı': "i",
}

// removeAccents takes the accents off Latin and Greek letters. The marks of
// other scripts are part of the letter and stay: without its mark が is か,
// and й is и.
func removeAccents(text string) string {
	var b strings.Builder
	accented := false // the letter being read can lose its accents
	for _, r := range norm.NFD.String(text) {
		if unicode.Is(unicode.Mn, r) {
			if !accented {
				b.WriteRune(r)
			}
			continue
		}
		accented = unicode.In(r, unicode.Latin, unicode.Greek)
		if plain, ok := plainLetters[r]; ok {
			b.WriteString(plain)
		} else {
			b.WriteRune(r)
		}
	}
	return norm.NFC.String(b.String())
}

// UnicodeNormalize stores the text in one of the Unicode normal forms.
type UnicodeNormalize struct {
	Form string `ren:"form,primary" enum:"nfc,nfd,nfkc,nfkd" default:"nfc" help:"The form to use: nfc stores a letter and its accent as one character, nfd as two; nfkc and nfkd also turn look-alike characters, such as full-width letters, into the plain ones"`
}

func (a *UnicodeNormalize) Type() string { return "unicode_normalize" }

var normForms = map[string]norm.Form{"nfc": norm.NFC, "nfd": norm.NFD, "nfkc": norm.NFKC, "nfkd": norm.NFKD}

func (a *UnicodeNormalize) Compile() (Transform, []Problem) {
	form := normForms[a.Form]
	// The steps work in NFC, and a name is stored in the form it had. This
	// step is the one that changes the form, so it says which one the new
	// name is stored in: see written.
	stored := formNFC
	if form == norm.NFD || form == norm.NFKD {
		stored = formNFD
	}
	return func(text string, ctx *FileCtx) (string, error) {
		ctx.form = stored
		// The text goes on in NFC, as every step's does, so what is left of
		// the change is a look-alike character written as the plain one.
		out := norm.NFC.String(form.String(text))
		ctx.rewrote(text, out, compare{alter: true})
		return out, nil
	}, nil
}

// Decode undoes the percent-escapes of web addresses: %20 is a space. An
// escape stays as it is written when it stands for what no name should
// hold: a slash, a backslash or a control character, NUL among them.
type Decode struct{}

func (a *Decode) Type() string { return "decode" }

func (a *Decode) Compile() (Transform, []Problem) {
	return func(text string, ctx *FileCtx) (string, error) {
		e := ctx.edit(text)
		out := percentDecode(text, e)
		e.done()
		return out, nil
	}, nil
}

// percentDecode leaves an escape as it is written when it is malformed,
// does not spell valid UTF-8, or stands for what a name must not hold. It
// says on e which escapes it wrote as characters: see trace.go.
func percentDecode(s string, e *edit) string {
	var b strings.Builder
	at := 0 // the rune that the byte i begins, or is part of
	for i := 0; i < len(s); {
		// Escapes that follow one another may spell one character.
		var raw []byte
		end := i
		for end+2 < len(s) && s[end] == '%' {
			hi, ok1 := hexValue(s[end+1])
			lo, ok2 := hexValue(s[end+2])
			if !ok1 || !ok2 {
				break
			}
			raw = append(raw, hi<<4|lo)
			end += 3
		}
		if end == i {
			b.WriteByte(s[i])
			if utf8.RuneStart(s[i]) {
				e.keep(at, at+1)
				at++
			}
			i++
			continue
		}
		for k := 0; k < len(raw); {
			r, size := utf8.DecodeRune(raw[k:])
			if (r == utf8.RuneError && size == 1) || r == '/' || r == '\\' || unicode.IsControl(r) {
				b.WriteString(s[i+3*k : i+3*(k+size)])
				e.keep(at+3*k, at+3*(k+size))
			} else {
				b.Write(raw[k : k+size])
				e.change(at+3*k, at+3*(k+size), string(raw[k:k+size]))
			}
			k += size
		}
		at += 3 * len(raw)
		i = end
	}
	return b.String()
}

func hexValue(c byte) (byte, bool) {
	switch {
	case c >= '0' && c <= '9':
		return c - '0', true
	case c >= 'a' && c <= 'f':
		return c - 'a' + 10, true
	case c >= 'A' && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}
