package ai

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"

	"brr/core"
)

// What a rule does, in plain words.
//
// The preview of a proposal says each rule as a sentence, so that a person
// can judge it without knowing the engine's attributes. A sentence says
// every attribute that is set: one it has no words for is added by its
// name, so that nothing a rule does goes unsaid (describe_test.go).

// Describe says what a step does, in a sentence or two.
func Describe(step core.Step) string {
	if step.Action == nil {
		return "A rule that this version cannot read."
	}
	text := "A rule of a kind that this version does not have: " + step.Action.Type() + "."
	if info, ok := core.Lookup(step.Action.Type()); ok {
		s := &saying{info: info, action: step.Action, used: map[string]bool{}}
		text = s.sentence() + s.rest() + s.tokens()
	}
	switch step.Target {
	case core.TargetExtension:
		text += " This is done to the extension, not to the name."
	case core.TargetFull:
		text += " This is done to the whole name, the extension included."
	}
	if step.OnlyIf != "" {
		text += " Only names that match the pattern " + quote(step.OnlyIf) + " are changed."
	}
	if step.Within != "" {
		text += " Only the part of a name that matches the pattern " + quote(step.Within) + " is changed."
	}
	if !step.Enabled {
		text += " This rule is switched off."
	}
	return text
}

// saying is one action being put into words. It notes which attributes
// the words covered.
type saying struct {
	info   *core.ActionInfo
	action core.Action
	used   map[string]bool
}

// text is the value of an attribute, in its text form.
func (s *saying) text(name string) string {
	s.used[name] = true
	if f := s.info.Field(name); f != nil {
		return f.Get(s.action)
	}
	return ""
}

func (s *saying) is(name string) bool { return s.text(name) == "true" }

func (s *saying) number(name string) int {
	n, _ := strconv.Atoi(s.text(name))
	return n
}

// given reports whether an attribute has another value than its default.
func (s *saying) given(name string) bool {
	f := s.info.Field(name)
	return f != nil && !f.IsDefault(s.action)
}

// rest names the attributes that are set and that the sentence left out.
func (s *saying) rest() string {
	var also []string
	for i := range s.info.Fields {
		f := &s.info.Fields[i]
		if s.used[f.Name] || f.IsDefault(s.action) {
			continue
		}
		name := strings.ReplaceAll(f.Name, "_", " ")
		switch f.Kind {
		case core.KindBool:
			also = append(also, name)
		case core.KindPairs:
			also = append(also, name+" "+pairs(f.Pairs(s.action), "with"))
		default:
			also = append(also, name+" "+quote(f.Get(s.action)))
		}
	}
	if len(also) == 0 {
		return ""
	}
	return " Also set: " + strings.Join(also, ", ") + "."
}

var tokenIn = regexp.MustCompile(`\{([a-z_.]+)(?::([^{}]*))?\}`)

// tokens explains the tokens that the texts of the action hold.
func (s *saying) tokens() string {
	var says []string
	seen := map[string]bool{}
	for i := range s.info.Fields {
		f := &s.info.Fields[i]
		if !f.Tokens || f.Kind == core.KindPairs {
			continue
		}
		for _, m := range tokenIn.FindAllStringSubmatch(f.Get(s.action), -1) {
			if what := token(m[1], m[2]); what != "" && !seen[m[0]] {
				seen[m[0]] = true
				says = append(says, m[0]+" is "+what)
			}
		}
	}
	if len(says) == 0 {
		return ""
	}
	return " Here " + strings.Join(says, ", ") + "."
}

// token says what a token stands for.
func token(name, option string) string {
	as := ""
	if option != "" {
		as = ", written as " + option
	}
	switch name {
	case "name":
		if option != "" {
			return "a part of the name the file has now"
		}
		return "the name the file has now"
	case "ext":
		return "the extension the file has now"
	case "counter":
		if n, err := strconv.Atoi(option); err == nil && n > 1 {
			return fmt.Sprintf("a number that counts up, written with %d digits", n)
		}
		return "a number that counts up"
	case "count":
		return "how many files there are"
	case "date":
		return "the date the file was last changed" + as
	case "created":
		return "the date the file was made" + as
	case "accessed":
		return "the date the file was last opened" + as
	case "now":
		return "today's date" + as
	case "taken":
		return "the date the photo or video was taken" + as
	case "parent":
		return "the name of the folder the file is in"
	case "size":
		return "the size of the file in bytes"
	}
	if tag, ok := strings.CutPrefix(name, "audio."); ok {
		tag = strings.ReplaceAll(tag, "_", " ")
		if tag == "track" || tag == "disc" {
			tag += " number"
		}
		return "the " + tag + " from a song's tags"
	}
	for _, known := range core.Tokens() {
		if known.Name == name && known.Help != "" {
			return strings.ToLower(known.Help[:1]) + known.Help[1:]
		}
	}
	return ""
}

// sentence is the action in words.
func (s *saying) sentence() string {
	switch s.info.Type {
	case "add_prefix":
		return "Add " + quote(s.text("text")) + " at the start."
	case "add_suffix":
		return "Add " + quote(s.text("text")) + " at the end."
	case "insert":
		return s.insert()
	case "replace":
		find, with := s.text("find"), s.text("with")
		what := each(s.text("occurrence"), find)
		out := "Replace " + what + " with " + quote(with) + "."
		if with == "" {
			out = "Remove " + what + "."
		}
		switch s.text("where") {
		case "start":
			out += " Only at the start of a name."
		case "end":
			out += " Only at the end of a name."
		}
		return out + s.matching()
	case "regex":
		what := which(s.text("occurrence")) + " match of the pattern " + quote(s.text("pattern"))
		if with := s.text("with"); with != "" {
			return "Replace " + what + " with " + quote(with) + "." + s.matching()
		}
		return "Remove " + what + "." + s.matching()
	case "remove":
		return "Remove " + each(s.text("occurrence"), s.text("text")) + "." + s.matching()
	case "remove_prefix":
		return "Remove " + quote(s.text("text")) + " from the start of the names that begin with it." + s.matching()
	case "remove_suffix":
		return "Remove " + quote(s.text("text")) + " from the end of the names that end with it." + s.matching()
	case "remove_chars":
		n, end, skip := s.number("count"), s.text("from") == "end", s.number("at")
		side := "first"
		if end {
			side = "last"
		}
		if skip == 0 {
			return "Remove the " + side + " " + count(n, "character") + "."
		}
		if end {
			return "Remove " + count(n, "character") + ", counted back from the end after leaving the last " + count(skip, "character") + "."
		}
		return "Remove " + count(n, "character") + " after the first " + count(skip, "character") + "."
	case "truncate":
		side := "end"
		if s.text("from") == "start" {
			side = "start"
		}
		return "Shorten the names that are longer than " + count(s.number("max"), "character") + " by cutting off the " + side + "."
	case "case":
		return s.letters()
	case "strip":
		return s.strip()
	case "clean":
		return s.clean()
	case "crop":
		return s.crop()
	case "move_part":
		return s.move()
	case "swap":
		sep, occ := s.text("separator"), s.text("occurrence")
		if occ == "all" {
			return "Write the parts that " + quote(sep) + " separates in the opposite order."
		}
		return "Swap what comes before " + each(occ, sep) + " with what comes after it."
	case "rearrange":
		at := "at every " + quote(s.text("split"))
		if pattern := s.text("pattern"); pattern != "" {
			at = "where the pattern " + quote(pattern) + " matches"
		}
		return "Cut the name into parts " + at + " and write " + quote(s.text("to")) + " instead, where $1 is the first part, $2 the second and so on."
	case "pad":
		side := "front"
		if s.text("side") == "right" {
			side = "end"
		}
		return "Make the names that are shorter than " + count(s.number("width"), "character") + " that long, by adding " + quote(s.text("fill")) + " at the " + side + "."
	case "renumber":
		return s.renumber()
	case "replace_list":
		s.used["pairs"] = true
		return "Replace " + pairs(s.info.Field("pairs").Pairs(s.action), "with") + "." + s.matching()
	case "extension":
		switch s.text("mode") {
		case "lower":
			return "Write the extension in small letters."
		case "upper":
			return "Write the extension in capital letters."
		case "set":
			return "Make the extension " + quote(s.text("text")) + "."
		case "append":
			return "Add the extension " + quote(s.text("text")) + " after the one that is there."
		case "remove":
			return "Remove the extension."
		case "dedupe":
			return "Remove an extension that is written twice, so that a.jpg.JPG becomes a.jpg."
		}
		return "Change the extension."
	case "sanitize":
		where := map[string]string{"windows": " on Windows", "macos": " on a Mac"}[s.text("for")]
		if with := s.text("with"); with != "" {
			return "Replace the characters that a file name cannot have" + where + " with " + quote(with) + "."
		}
		return "Remove the characters that a file name cannot have" + where + "."
	case "transliterate":
		s.used["mode"] = true
		return "Take the accents off letters, so that é becomes e."
	case "unicode_normalize":
		return "Store accented letters in one standard way (" + strings.ToUpper(s.text("form")) + "). The names look the same."
	case "decode":
		return "Turn web codes back into characters, so that %20 becomes a space."
	case "reformat_date":
		out := "Write the date that is in the name as " + s.text("to") + "."
		if s.given("from") {
			out += " It is read as " + strings.ReplaceAll(s.text("from"), ";", " or ") + "."
		}
		s.used["from"] = true
		if shift := s.text("shift"); shift != "" {
			out += " The date is moved by " + shift + " first."
		}
		return out
	case "numbering":
		return s.numbering()
	case "random":
		what := count(s.number("length"), "random character")
		if s.is("uuid") {
			what = "a random identifier (UUID)"
		}
		return "Add " + what + " " + s.added() + ", different for each file."
	case "add_date":
		when := map[string]string{"modified": "the date the file was last changed", "created": "the date the file was made",
			"accessed": "the date the file was last opened", "now": "today's date",
			"taken": "the date the photo or video was taken"}[s.text("source")]
		return "Add " + when + ", written as " + s.text("format") + ", " + s.added() + "."
	case "set_tag":
		tag := map[string]string{"audio.title": "title", "audio.artist": "artist", "audio.album": "album", "audio.album_artist": "album artist",
			"audio.composer": "composer", "audio.genre": "genre", "audio.year": "year", "audio.track": "track number",
			"audio.disc": "disc number", "audio.bpm": "beats a minute"}[s.text("field")]
		if tag == "" {
			tag = "chosen"
		}
		out := "Write " + quote(s.text("text")) + " into the " + tag + " tag of each song"
		if s.text("text") == "" {
			out = "Take the " + tag + " tag out of each song"
		}
		if match := s.text("match"); match != "" {
			out += " whose name matches " + quote(match) + "; $1 is what its first brackets found"
		}
		return out + ". This changes the files themselves, not their names."
	case "add_folder_name":
		what := "the name of the folder the file is in"
		if n := s.number("levels"); n > 1 {
			what = fmt.Sprintf("the names of the %d folders the file is in", n)
		}
		return "Add " + what + " " + s.added() + "."
	case "template":
		if text := s.text("text"); text != "" {
			return "Give every file the name " + quote(text) + "."
		}
		return "Remove the name, and leave the extension."
	case "names_from_list":
		from := "Take the new names from the file " + quote(s.text("file"))
		if s.given("column") {
			from += fmt.Sprintf(", column %d", s.number("column"))
		}
		s.used["column"] = true
		switch s.text("mode") {
		case "prefix":
			return from + ", and put each one before the name."
		case "suffix":
			return from + ", and put each one after the name."
		}
		return from + ", one line for each file."
	case "rename_pairs":
		list := "a list of old and new names"
		if file := s.text("file"); file != "" {
			list = "the list of old and new names in " + quote(file)
		}
		out := "Look each name up in " + list + ", and give it the new name found there."
		if s.text("match") == "part" {
			out = "Look in each name for the old texts of " + list + ", and write the new ones in their place."
		}
		if given := s.info.Field("pairs").Pairs(s.action); len(given) > 0 {
			s.used["pairs"] = true
			out += " The list: " + pairs(given, "becomes") + "."
		}
		if s.text("on_miss") == "error" {
			out += " A name that is not in the list is a problem."
		}
		return out + s.matching()
	}
	return "Apply the rule " + quote(strings.ReplaceAll(s.info.Type, "_", " ")) + "."
}

// matching says how a text is looked for, where an action has such switches.
func (s *saying) matching() string {
	out := ""
	if s.is("ignore_case") {
		out += " Capital and small letters count as the same."
	}
	if s.is("whole_words") {
		out += " Only whole words count."
	}
	if s.is("wildcards") {
		out += " In the text to find, * stands for any characters and ? for one."
	}
	return out
}

func (s *saying) insert() string {
	text := quote(s.text("text"))
	before, after, every := s.text("before"), s.text("after"), s.number("every")
	switch {
	case every > 0:
		return "Add " + text + " after every " + count(every, "character") + "."
	case after != "":
		return "Add " + text + " after " + each(s.text("occurrence"), after) + "."
	case before != "":
		return "Add " + text + " before " + each(s.text("occurrence"), before) + "."
	}
	if s.is("overwrite") {
		return "Write " + text + " over the characters " + place(s.text("at")) + "."
	}
	return "Add " + text + " " + place(s.text("at")) + "."
}

func (s *saying) letters() string {
	out := map[string]string{
		"lower":        "Write the name in small letters.",
		"upper":        "Write the name in capital letters.",
		"title":        "Start every word with a capital letter, and write the rest small.",
		"sentence":     "Start the name with a capital letter, and write the rest small.",
		"invert":       "Make capital letters small and small letters capital.",
		"first_letter": "Make the first letter of every word a capital, and leave the other letters.",
		"camel":        "Join the words likeThis: no spaces, and a capital at the start of every word but the first.",
		"pascal":       "Join the words LikeThis: no spaces, and a capital at the start of every word.",
		"snake":        "Write the name in small letters with _ between the words, like_this.",
		"kebab":        "Write the name in small letters with - between the words, like-this.",
	}[s.text("to")]
	if out == "" {
		out = "Change capital and small letters."
	}
	if words := s.text("exceptions"); words != "" {
		out += " These words stay as written here: " + words + "."
	}
	if words := s.text("small_words"); words != "" {
		out += " These words stay small unless they come first: " + words + "."
	}
	if s.given("delimiters") {
		out += " A word ends at a space or at one of " + quote(s.text("delimiters")) + "."
	}
	s.used["delimiters"] = true
	return out
}

func (s *saying) strip() string {
	names := map[string]string{"digits": "digits", "letters": "letters", "upper": "capital letters", "lower": "small letters",
		"symbols": "symbols", "brackets": "brackets (not the text inside them)", "spaces": "spaces", "emoji": "emoji"}
	var kinds []string
	for _, class := range strings.Split(s.text("class"), ",") {
		class = strings.TrimSpace(class)
		switch {
		case class == "custom":
			kinds = append(kinds, "characters "+quote(s.text("chars")))
		case names[class] != "":
			kinds = append(kinds, names[class])
		case class != "":
			kinds = append(kinds, class)
		}
	}
	what := "the " + and(kinds)
	where := map[string]string{"leading": " that the name begins with", "trailing": " that the name ends with"}[s.text("where")]
	if !s.is("keep_only") {
		return "Remove " + what + where + "."
	}
	switch where {
	case "":
		return "Keep only " + what + ", and remove everything else."
	case " that the name begins with":
		return "Remove what comes before the first of " + what + "."
	}
	return "Remove what comes after the last of " + what + "."
}

func (s *saying) clean() string {
	var does []string
	for _, each := range [][2]string{
		{"trim", "remove the spaces at the start and at the end"},
		{"collapse_spaces", "make several spaces in a row one"},
		{"separators_to_spaces", "turn _ and . into spaces"},
		{"split_camel_case", "put a space between words that are written together, LikeThis"},
		{"remove_bracketed", "remove brackets with the text inside them"},
		{"duplicate_words", "remove a word that repeats the one before it"},
	} {
		if s.is(each[0]) {
			does = append(does, each[1])
		}
	}
	if len(does) == 0 {
		return "Tidy up, with nothing switched on: the names stay as they are."
	}
	return "Tidy up: " + strings.Join(does, "; ") + "."
}

func (s *saying) crop() string {
	before, after := s.text("before"), s.text("after")
	if before == "" && after == "" {
		return "Cut the name at a text that is not given yet."
	}
	keep, occ := s.is("keep_marker"), s.text("occurrence")
	var out []string
	if before != "" {
		if keep {
			out = append(out, "Remove everything before "+each(occ, before)+".")
		} else {
			out = append(out, "Remove everything up to "+each(occ, before)+", and that "+strings.TrimPrefix(quote(before), "a ")+" too.")
		}
	}
	if after != "" {
		if keep {
			out = append(out, "Remove everything after "+each(occ, after)+".")
		} else {
			out = append(out, "Remove "+each(occ, after)+" and everything after it.")
		}
	}
	return strings.Join(out, " Then: ") + s.matching()
}

func (s *saying) move() string {
	part := quote(s.text("find"))
	if n := s.number("count"); n > 0 {
		at := s.text("at")
		switch {
		case at == "start":
			part = "the first " + count(n, "character")
		case at == strconv.Itoa(-n):
			part = "the last " + count(n, "character")
		default:
			part = "the " + count(n, "character") + " " + place(at)
		}
	}
	switch before, after := s.text("before"), s.text("after"); {
	case after != "":
		s.used["to"] = true
		return "Move " + part + " to just after " + quote(after) + "."
	case before != "":
		s.used["to"] = true
		return "Move " + part + " to just before " + quote(before) + "."
	}
	switch to := s.text("to"); to {
	case "start":
		return "Move " + part + " to the start."
	case "end":
		return "Move " + part + " to the end."
	default:
		return "Move " + part + " to " + strings.TrimPrefix(place(to), "at ") + " of what is left."
	}
}

func (s *saying) renumber() string {
	var does []string
	if set := s.text("set"); set != "" {
		does = append(does, "make it "+set)
	}
	if add := s.number("add"); add > 0 {
		does = append(does, fmt.Sprintf("add %d to it", add))
	} else if add < 0 {
		does = append(does, fmt.Sprintf("take %d away from it", -add))
	}
	if width := s.number("width"); width > 0 {
		does = append(does, "write it with at least "+count(width, "digit")+", with zeros in front")
	}
	which := map[string]string{"all": "every number", "first": "the first number", "last": "the last number"}[s.text("occurrence")]
	if which == "" {
		which = "the " + ordinal(s.number("occurrence")) + " number"
	}
	if len(does) == 0 {
		return "Change " + which + " in the name, with nothing said yet about how."
	}
	return "Change " + which + " in the name: " + and(does) + "."
}

func (s *saying) numbering() string {
	start, step := s.number("start"), s.number("step")
	width, _ := strconv.Atoi(s.text("width")) // auto is as many digits as the list needs
	numbers := "a number that counts up"
	if s.text("format") == "decimal" {
		var first []string
		for i := range 3 {
			first = append(first, fmt.Sprintf("%0*d", width, start+i*step))
		}
		numbers = "a number that counts " + map[bool]string{true: "up", false: "down"}[step >= 0] + " (" + strings.Join(first, ", ") + "…)"
	} else {
		numbers += fmt.Sprintf(" from %d, written as %s", start, map[string]string{"hex": "hexadecimal", "octal": "octal", "binary": "binary",
			"roman": "Roman numerals", "letters": "letters", "custom": "symbols of your own"}[s.text("format")])
		if step != 1 {
			numbers += fmt.Sprintf(", in steps of %d", step)
		}
		if width > 0 {
			numbers += ", with at least " + count(width, "digit")
		}
	}
	out := "Add " + numbers + " " + s.added() + "."
	if n := s.number("repeat"); n > 1 {
		out += fmt.Sprintf(" Each number is given to %d files.", n)
	}
	if skip := s.text("skip"); skip != "" {
		out += " These numbers are never used: " + skip + "."
	}
	switch s.text("reset_per") {
	case "folder":
		out += " The count starts again in each folder."
	case "extension":
		out += " The count starts again for each extension."
	}
	return out
}

// added says where an action puts what it adds, and what stands between
// that and the name.
func (s *saying) added() string {
	at, sep := s.text("at"), s.text("separator")
	if sep == "" {
		return place(at)
	}
	switch at {
	case "start":
		return "at the start, with " + quote(sep) + " after it"
	case "end":
		return "at the end, with " + quote(sep) + " before it"
	}
	return place(at) + ", with " + quote(sep) + " beside it"
}

// quote is a text of a rule as a sentence shows it.
func quote(text string) string {
	switch text {
	case "":
		return "nothing"
	case " ":
		return "a space"
	}
	return "“" + text + "”"
}

// each is one occurrence of a text, or all of them: every “a”, the first
// space.
func each(occurrence, text string) string {
	return which(occurrence) + " " + strings.TrimPrefix(quote(text), "a ")
}

// count is a number of things: "1 character", "3 characters".
func count(n int, one string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", n, one)
}

// place is a position in a name, in words.
func place(at string) string {
	switch at {
	case "", "start", "0":
		return "at the start"
	case "end":
		return "at the end"
	}
	n, err := strconv.Atoi(at)
	switch {
	case err != nil:
		return "at " + quote(at)
	case n < 0:
		return "before the last " + count(-n, "character")
	}
	return "after the first " + count(n, "character")
}

// which is an occurrence in words: every, the first, the last, the 2nd.
func which(occurrence string) string {
	switch occurrence {
	case "", "all":
		return "every"
	case "first":
		return "the first"
	case "last":
		return "the last"
	}
	if n, err := strconv.Atoi(occurrence); err == nil {
		return "the " + ordinal(n)
	}
	return "the " + occurrence
}

func ordinal(n int) string {
	if n < 0 {
		return ordinal(-n) + " from the end"
	}
	suffix := "th"
	if n%100 < 11 || n%100 > 13 {
		switch n % 10 {
		case 1:
			suffix = "st"
		case 2:
			suffix = "nd"
		case 3:
			suffix = "rd"
		}
	}
	return strconv.Itoa(n) + suffix
}

// and joins words as a sentence does: a, b and c.
func and(words []string) string {
	switch len(words) {
	case 0:
		return "nothing"
	case 1:
		return words[0]
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// pairs is a list of texts and what replaces them, the first few of a long one.
func pairs(list []core.Pair, word string) string {
	const most = 4
	var out []string
	for i, p := range list {
		if i == most {
			out = append(out, fmt.Sprintf("%d more", len(list)-most))
			break
		}
		out = append(out, quote(p.From)+" "+word+" "+quote(p.To))
	}
	return and(out)
}
