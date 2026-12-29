package ai

import (
	"bytes"
	"encoding/json"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// What a model is asked, and what it may answer.
//
// A model is offered a menu: actions of the engine, each with the few
// attributes a request in plain language needs. The purpose-built actions
// come before regex. A small model does not write patterns reliably
// (docs/reference/ai.md), so "remove the digits" should be a strip, and
// "keep what comes before the dash" a crop.
//
// A small model picks well from a short menu and badly from a long one.
// Given the whole menu, Qwen3 1.7B gets 23 of 38 held-out requests right
// and not 31; given every worked example as well, it gets 30 right and
// takes three times as long (docs/reference/ai.md). A model more than
// twice the size gains nothing from the whole menu either. So the menu
// has two parts. Every request gets
// the short part. The rest comes when the words of the request ask for
// it, with a worked example: "accents" brings transliterate, "three
// digits" renumber, "except" the attribute of strip that keeps a kind of
// character.
//
// A large model is the other way round: it reads a long prompt well, and
// goes wrong where a short one leaves it to guess. Told only the above, it
// writes a pattern into an attribute that takes exact text, and lists the
// actions in the order of the request's words. So the model of a service
// (Info.Full) gets the full prompt: the whole menu, with the attributes
// that take a pattern; how the result depends on the order of the
// actions; how a pattern is written; and every worked example.
//
// The menu says nothing the engine does not check: every type and
// attribute in it is the engine's (ai_test.go), and the engine validates
// what comes back.

// MaxNames is how many sample names a model sees (D22).
const MaxNames = 20

const (
	maxNameLength = 120 // a longer name is left out of the samples
	maxRequest    = 1000
	maxTokens     = 400 // of an answer: six actions fit several times
	maxActions    = 6
)

// offered is one action type on the menu.
type offered struct {
	typ    string
	fields []field
	// says is the line of the instructions about it.
	says string
	// asks is what a request says when it may be for this action. An
	// action without it is on the menu of every request.
	asks words
	// more is what the full prompt adds to the line.
	more string
}

// field is one attribute of an offered action, as the schema has it.
type field struct {
	name     string
	kind     string   // text, int or bool; "" with enum
	enum     []string // the values on offer: all or some of the engine's
	required bool
	// asks is as for an action: an attribute with it is offered to the
	// requests that say so, and then says is added to its action's line.
	asks words
	says string
	// full is an attribute that only the full prompt offers.
	full bool
}

func text(name string) field  { return field{name: name, kind: "text"} }
func need(name string) field  { return field{name: name, kind: "text", required: true} }
func whole(name string) field { return field{name: name, kind: "int"} }
func flag(name string) field  { return field{name: name, kind: "bool"} }
func oneOf(name string, values ...string) field {
	return field{name: name, enum: values}
}
func (f field) must() field { f.required = true; return f }

// when makes an attribute one that only some requests are offered. An
// answer to such a request has to give it: a small model leaves out what
// it may leave out, even right after an example that has it.
func (f field) when(asks words, says string) field {
	f.asks, f.says, f.required = asks, says, true
	return f
}

// inFull makes an attribute one that only the full prompt offers.
func (f field) inFull(says string) field {
	f.full, f.says = true, says
	return f
}

// words reports whether a request says something.
type words func(request string) bool

// asks reads what a request says, whatever its case.
func asks(pattern string) words { return regexp.MustCompile(`(?i)` + pattern).MatchString }

// unless leaves out the requests that say something else as well: the
// ones that are for an action every request has. "A counter of three
// digits" is for numbering, though it says digits as renumber does.
func (w words) unless(other words) words {
	return func(request string) bool { return w(request) && !other(request) }
}

func either(a, b words) words {
	return func(request string) bool { return a(request) || b(request) }
}

// What requests say, for the part of the menu that is not on every one.
const (
	kinds = `(digits?|numbers?|letters?|symbols?|spaces?|zeros?|characters?)`
	marks = `(dash|hyphen|dot|period|underscore|space|comma|bracket|slash|occurrence|one|match|[^\w\s])`
	signs = `(underscores?|dash(es)?|hyphens?|dots?|periods?|commas?)`
)

var (
	// What the requests for the actions of every menu say.
	forCounter = asks(`\bcounter\b|\bnumbering\b|\bsequen|\bnumber (the|them|each|every|all)\b|\b(add|append|prepend|put|insert|give)\b[^.]*\b(numbers?|index)\b`)
	forNewDate = asks(`\b(add|append|prepend|put|insert|prefix|suffix)\b[^.]*\bdate\b|\bdate\b[^.]*\b(modified|changed|created|made|taken)\b|\b(modified|creation|today'?s?|current) date\b|\btoday\b`)

	forAccents  = asks(`accent|diacritic|umlaut|tilde|cedilla|special letters?|plain letters?|\bascii\b`)
	forWidth    = asks(`\bpad|\bzero|\d+ ?-?digits?\b|\b(two|three|four|five|six) ?-?digits?\b|digits? (long|wide)\b|renumber`).unless(forCounter)
	forSum      = asks(`\b(add|adding|subtract|take)\b[^.]*\b(to|from)\b[^.]*\b(numbers?|pages?|tracks?|episodes?|chapters?)\b|\b(increase|decrease|raise|lower|increment|decrement|bump)\b[^.]*\bnumbers?\b`)
	forNumber   = either(forWidth, forSum)
	forDates    = asks(`\bdates?\b|\bday\b.*\bmonth\b|\bmonth\b.*\bday\b|\biso\b|yyyy|\bdd\b|\bmm\b`).unless(forNewDate)
	forNames    = asks(`\b(name|call) (them|it|each|every|all|the files?)\b|\btags?\b|\bmetadata\b|\bid3\b`).unless(forCounter)
	forCase     = asks(`\b(upper|lower|title|sentence|camel|snake|kebab) ?-?case\b|\b(upper|lower)cased?\b|\bcapitals?\b|\bsmall letters\b`)
	forWhole    = asks(`\b(replace|overwrite)\b[^.]*\b(whole|entire|full|complete) (file ?)?names?\b|\b(replace|overwrite) (all|every|each) (of )?(the )?(file ?)?names?\b|\brename (them|it|everything|(all |every |each )?(of )?(the )?files?) (to|as|into)\b|\bnew names?\b|\bgive (them|it|each|every|all)\b[^.]*\bthe (new )?name\b`).unless(forCase)
	forLength   = asks(`\bat most\b|\b(longer|more) than\b|\bmax(imum)?\b|\blimit|\bshorten|\btruncat|\btoo long\b|\bcharacters? long\b`)
	forDisk     = asks(`not allowed?|does not allow|illegal|invalid|forbidden|unsafe|\bsafe\b|sanitiz|\bwindows\b|reserved`)
	forCodes    = asks(`%[0-9a-f]{2}|\burls?\b|percent|web codes?|\bdecod|url-?encoded|escaped`)
	forFolder   = asks(`\bfolders?\b|\bdirector(y|ies)\b|\bparent\b`)
	forRandom   = asks(`\brandom|\buuid\b|unique id`)
	forMoving   = asks(`\bmov(e|ing)\b|\bshift|\bbring\b|\brelocate|\b(first|last) (\d+|\w+) ` + kinds + ` (to|at) the\b`)
	forKeeping  = asks(`\b(keep only|only keep|nothing but|only|except|but) (the |for )?` + kinds + `\b|\b` + kinds + ` should stay\b`)
	forEnds     = asks(`\b(leading|trailing) ` + kinds + `\b|\b(remove|delete|drop|strip|cut|lose)\b[^.]*\b` + kinds + ` (at|from) the (start|beginning|front|end)\b|\b` + kinds + ` (that )?(it|they|the names?) (starts?|begins?|ends?) with\b`)
	forWords    = asks(`\bsplit\b[^.]*\bcamel|\bcamel ?case\b[^.]*\b(split|apart|separate|spaces?)\b|\bjoined\b|\b(stuck|run|written|glued) together\b|\bbetween (the )?words\b|\bsplit (the )?words\b`)
	forRepeats  = asks(`\bduplicat|\brepeat|\bdoubled?\b|\btwice\b`)
	forLast     = asks(`\blast ` + marks)
	forOnce     = asks(`\bonly (the )?(first|last)\b|\bonce\b|\b(first|last) (occurrence|match|one)\b|\b(replace|change|turn)\b[^.]*\b(first|last) ` + marks + `|\b(remove|delete|drop) (the |only the )?(first|last) ` + marks)
	forSpaces   = asks(`\bspaces?\b[^.]*\b(with|to|into|by|become|becomes|as)\b[^.]*\b` + signs + `\b|\b` + signs + `\b[^.]*\b(instead of|in place of|for|wherever|where)\b[^.]*\bspaces?\b`)
	forPlace    = asks(`\b(after|before) the (first|last) (\d+|\w+) (characters?|letters?|digits?)\b|\bat position\b|\b(after|before) the (\d+(st|nd|rd|th)|second|third|fourth|fifth) (character|letter|digit)\b`)
	forEnding   = asks(`\bextensions?\b[^.]*\b(capitals?|upper ?case|lower ?case|small)\b|\b(capitals?|upper ?case|lower ?case|small)\b[^.]*\bextensions?\b`)
	forBrackets = asks(`\b(in|inside|within|between) (the |round |square |curly )?(brackets?|parenthes[ie]s|parens)\b|\bbracketed\b|\bparenthe(tical|sized)\b`)
	forSides    = asks(`\b(keep|leave)\b[^.]*\b(before|after|up to|until|in front of|behind)\b|\beverything (after|before|from|behind)\b|\b(part|rest|bit) (after|before|behind)\b`)
	forSwap     = asks(`\bswap|\bswitch|\bexchange|\bflip|\breverse|\bthe other way (a)?round\b`)
	forSteps    = asks(`\bsteps?\b|\bevery other\b|\bby (twos|fives|tens|\d+)\b|\bincrements? of\b|\bcount(ing)? down\b|\bdescending\b|\bbackwards?\b|\b(odd|even) numbers\b`)
)

var menu = []offered{
	// On every menu. These lines, and the first six examples, are what the
	// accuracy of docs/reference/ai.md was measured with: a small model is
	// sensitive to their wording, so a change here needs a new measurement
	// (ai_test.go holds their checksum).
	{typ: "add_prefix", fields: []field{need("text")}, says: `put text at the start of the name.`},
	{typ: "add_suffix", fields: []field{need("text")}, says: `put text at the end of the name, before the extension.`},
	{typ: "insert", fields: []field{need("text"), whole("at").must()}, says: `insert text at character position "at" (0 = start).`},
	{typ: "replace", fields: []field{need("find"), text("with").must(), flag("ignore_case"),
		oneOf("occurrence", "all", "first", "last").when(forOnce, `"occurrence" "first" or "last" replaces only that one.`)},
		says: `replace every occurrence of the exact text "find" with "with".`,
		more: `"find" is never a pattern: where the text to replace differs from name to name, use regex.`},
	{typ: "remove", fields: []field{need("text"), flag("ignore_case"),
		oneOf("occurrence", "all", "first", "last").when(forOnce, `"occurrence" "first" or "last" deletes only that one.`)},
		says: `delete every occurrence of the exact text.`,
		more: `"text" is never a pattern.`},
	{typ: "remove_prefix", fields: []field{need("text")}, says: `delete the text if the name starts with it.`},
	{typ: "remove_suffix", fields: []field{need("text")}, says: `delete the text if the name ends with it.`},
	{typ: "remove_chars", fields: []field{whole("count").must(), oneOf("from", "start", "end").must()},
		says: `delete the first or the last characters: "count" of them, from the "start" or the "end".`},
	{typ: "case", fields: []field{oneOf("to", "lower", "upper", "title", "sentence", "snake", "kebab", "camel").must()},
		says: `change the letters to lower, upper, title (Like This), sentence (Like this), snake (like_this), kebab (like-this) or camel (likeThis).`},
	{typ: "strip", fields: []field{oneOf("class", "digits", "letters", "symbols", "spaces", "brackets").must(),
		flag("keep_only").when(forKeeping, `"keep_only" true keeps that kind and deletes everything else.`),
		oneOf("where", "anywhere", "leading", "trailing").when(forEnds, `"where" "leading" deletes only the ones the name begins with, "trailing" only the ones it ends with.`)},
		says: `delete every character of one kind: digits, letters, symbols, spaces or brackets.`},
	{typ: "clean", fields: []field{flag("collapse_spaces"), flag("separators_to_spaces"), flag("remove_bracketed"),
		flag("trim").when(forBrackets, `"trim" deletes the spaces that are left at the two ends.`),
		flag("split_camel_case").when(forWords, `"split_camel_case" puts a space between joined words: MyFileName becomes My File Name.`),
		flag("duplicate_words").when(forRepeats, `"duplicate_words" deletes a word that repeats the one before it.`)},
		says: `tidy up: "collapse_spaces" makes several spaces one, "separators_to_spaces" turns _ and . into spaces, "remove_bracketed" deletes text in brackets.`},
	{typ: "crop", fields: []field{text("before"), text("after"),
		oneOf("occurrence", "first", "last").when(forLast, `"occurrence" "last" cuts at the last marker, not the first.`),
		flag("keep_marker").inFull(`"keep_marker" true leaves the marker itself in the name. One of "before" and "after" must be given.`)},
		says: `keep one side of a marker text such as "-": "before" deletes everything up to and including the marker, "after" deletes the marker and everything after it.`},
	{typ: "rearrange", fields: []field{need("split"), need("to")},
		says: `cut the name into parts at the text "split" and write them in another order: in "to", $1 is the first part and $2 the second.`},
	{typ: "extension", fields: []field{oneOf("mode", "set", "lower", "upper", "remove").must(), text("text")},
		says: `change the extension: mode "set" makes it "text", "lower" and "upper" change its case, "remove" deletes it.`},
	{typ: "numbering", fields: []field{whole("start"), whole("width"), oneOf("at", "start", "end"), text("separator"),
		whole("step").when(forSteps, `"step" is what is added each time; a negative step counts down.`)},
		says: `add a counter (1, 2, 3) at the "start" or the "end"; "width" 3 writes 001; "separator" is put between the counter and the name.`,
		more: `Left out, the counter starts at 1, goes at the "end" after the separator "_", and has as many digits as the largest number needs. A "separator" of "" puts nothing between.`},
	{typ: "add_date", fields: []field{oneOf("source", "modified", "created", "now"), text("format"), oneOf("at", "start", "end"), text("separator")},
		says: `add a date at the "start" or the "end": "source" is when the file was "modified" or "created", or "now"; "format" is how it is written, such as YYYY-MM-DD.`,
		more: `Left out, it is the day the file was modified, as YYYY-MM-DD, at the "start", before the separator "_".`},

	// On the menu of a request that asks for it.
	{typ: "transliterate", asks: forAccents, says: `take the accents off letters: é becomes e, ü becomes u.`},
	{typ: "renumber", asks: forNumber, fields: []field{whole("width"), whole("add")},
		says: `change the number that is ALREADY in the name (it adds no counter): "width" 3 writes 7 as 007; "add" 10 makes 5 into 15, and a negative "add" takes away.`},
	{typ: "reformat_date", asks: forDates, fields: []field{need("to"), text("from")},
		says: `write a date that is ALREADY in the name in another form (it adds no date): "to" is the new form, such as YYYY-MM-DD or DD.MM.YYYY. A date written year first, or as DD-MM-YYYY or DD.MM.YYYY, is found by itself; for another form, "from" says how it is written now, such as MM-DD-YYYY.`},
	{typ: "template", asks: either(forNames, forWhole), fields: []field{need("text")},
		says: `give every file a whole new name, made of text and tokens: {counter} counts 1, 2, 3 and {counter:3} writes 001; {name} is the old name; {parent} the folder's name; {date:YYYY-MM-DD} the day the file was changed; {audio.artist}, {audio.album}, {audio.title} and {audio.track:2} come from a song's tags.`,
		more: `Nothing of the old name is kept but what {name} brings back, so this is the action for "replace the whole name" and "rename them all to"; the extension stays. An action after it adds to the new name.`},
	{typ: "truncate", asks: forLength, fields: []field{whole("max").must(), oneOf("from", "end", "start")},
		says: `make long names shorter: keep "max" characters at most and cut the rest off the "end" (default) or the "start"; a shorter name stays as it is.`},
	{typ: "move_part", asks: forMoving, fields: []field{text("find"), whole("count"), whole("at"), oneOf("to", "start", "end").must()},
		says: `take a part out of the name and put it at the "start" or the "end" ("to"). The part is the text "find"; or it is "count" characters that begin "at" a place: 0 for the first ones, -4 for the last four.`},
	{typ: "add_folder_name", asks: forFolder, fields: []field{oneOf("at", "start", "end"), text("separator")},
		says: `add the name of the folder that the file is in, at the "start" (default) or the "end", with "separator" between (default "_").`},
	{typ: "sanitize", asks: forDisk, fields: []field{text("with")},
		says: `replace the characters that a file name cannot have, such as : ? * and /, with "with" (default "_").`},
	{typ: "decode", asks: forCodes, says: `turn web codes back into characters: %20 becomes a space.`},
	{typ: "random", asks: forRandom, fields: []field{whole("length"), oneOf("at", "start", "end"), text("separator")},
		says: `add random letters and digits, "length" of them (default 8), at the "end" (default) or the "start".`},

	{typ: "regex", fields: []field{need("pattern"), text("with").must(), flag("ignore_case"),
		oneOf("occurrence", "all", "first", "last").inFull(`"occurrence" "first" or "last" replaces only that match.`)},
		says: `regular-expression replace; "with" can use $1, $2 for groups.`,
		more: `Every part of the name that matches "pattern" is replaced with "with"; an empty "with" deletes it.`},
}

// offer finds an action type on the menu.
func offer(typ string) (offered, bool) {
	for _, o := range menu {
		if o.typ == typ {
			return o, true
		}
	}
	return offered{}, false
}

// everything is for the accuracy test, which measures a model that is told
// everything, whatever a request's words say: "menu" gives every request
// the whole menu, "examples" every worked example as well. An attribute
// that the words would bring in is then one an answer may leave out.
var everything string

// menuFor is the menu of a request: what is on every menu, and what the
// words of the request ask for.
func menuFor(request string) []offered {
	var out []offered
	for _, o := range menu {
		if o.asks != nil && everything == "" && !o.asks(request) {
			continue
		}
		fields := make([]field, 0, len(o.fields))
		for _, f := range o.fields {
			switch {
			case f.full:
				continue
			case f.asks == nil:
			case everything != "":
				f.required = false
			case !f.asks(request):
				continue
			}
			fields = append(fields, f)
		}
		o.fields = fields
		out = append(out, o)
	}
	return out
}

// fullMenu is the menu of the full prompt: every action, with every
// attribute. One that the short menu offers by the words of a request is
// then one an answer may leave out.
func fullMenu() []offered {
	out := make([]offered, len(menu))
	for i, o := range menu {
		fields := make([]field, len(o.fields))
		for j, f := range o.fields {
			if f.asks != nil || f.full {
				f.required = false
			}
			fields[j] = f
		}
		o.fields = fields
		out[i] = o
	}
	return out
}

var targets = []string{"name", "extension", "full"}

// conditions are the attributes that any action takes and only the full
// prompt offers: patterns that say which files an action is for, and
// which part of a name.
var conditions = []field{text("only_if"), text("within")}

// alwaysWhole are the actions that edit the whole name whatever they are
// told: the engine takes no "within" for them.
var alwaysWhole = map[string]bool{"extension": true, "sanitize": true}

// instructions is what a prompt starts with: the rules of an answer, and
// the menu of the request.
func instructions(menu []offered) string {
	var b strings.Builder
	b.WriteString(`You turn a file-renaming request into a list of rename actions, written as JSON.
Actions run in order; each one edits the result of the previous one.
An action edits the file name WITHOUT its extension ("photo" in "photo.jpg"), unless it has "target":"extension" (only the extension, "jpg") or "target":"full" (the whole name).

Action types:
`)
	for _, o := range menu {
		names := make([]string, len(o.fields))
		says := o.says
		for i, f := range o.fields {
			names[i] = f.name
			if f.says != "" {
				says += " " + f.says
			}
		}
		b.WriteString("- " + o.typ + " {" + strings.Join(names, ", ") + "}: " + says + "\n")
	}
	b.WriteString(`
Use the fewest and simplest actions that do the job. Use regex only when no other action can.`)
	return b.String()
}

// fullInstructions is what the full prompt starts with. It says what the
// short one leaves a model to guess: that the order of the actions decides
// the result, which attributes are exact text and which are patterns, and
// how a pattern is written.
func fullInstructions(menu []offered) string {
	var b strings.Builder
	b.WriteString(`You write the rules for a program that renames files. The user says in plain words what the names of their files should become, and shows a sample of the names. You answer with the list of rename actions that does it, as JSON: {"actions":[{"type":"..."}]}.

The program shows the user what the actions do to every name before any file is renamed. Answer every request with your best reading of it: a question back cannot be shown. The sample is ` + strconv.Itoa(MaxNames) + ` names at most out of what may be thousands, so the actions must suit names like these, not only these.

HOW THE ACTIONS RUN
- Every file goes through the actions in the order of the list. Each action edits the name as the action before it left it, not the name the file had at first.
- An action edits the name without its extension: "photo" of "photo.jpg". With "target":"extension" it edits only the extension ("jpg"), and with "target":"full" the whole name with its extension ("photo.jpg").
- Any action can have "only_if", a pattern: the action is skipped for a file whose name does not match. The pattern is tried on the whole name as it is when the action's turn comes, extension included, so \.jpg$ picks the jpg files.
- Any action but extension and sanitize can have "within", a pattern: the action then edits only the parts of the name that match, and leaves the rest as it is.

THE ORDER IS PART OF THE ANSWER
The order of the actions decides the result, and it is often not the order of the words in the request. For each action, think of the name it gets when its turn comes: that name must still hold what the action looks for, and the action must not undo what an earlier one added.
- An action that deletes or rewrites text does the same to the text an earlier action added. Delete the digits first and add the counter after that, or the counter is deleted too. Change the case first and add "IMG_" after that, or it becomes "img_". Give the files their new name first and add the counter after that, or the counter is replaced with the rest.
- An action that counts characters or looks for a text comes before the actions that add in front of that text or take it away: remove the first 4 characters before a prefix is added.
- So, unless the request needs another order: first the actions that delete or rewrite what is in the name, then the ones that move its parts, last the ones that add something (a prefix, a suffix, a counter, a date, the folder's name).

EXACT TEXT AND PATTERNS
- "find", "text", "split", "before" and "after" are exact text: each character stands for itself. A dot is a dot and a star is a star: "find":".*" finds a dot followed by a star and nothing else.
- A request about a shape, not about one exact text (any digits, what is between two marks, the whole name, the first word), needs an action made for that shape (strip, crop, clean, rearrange, renumber, truncate, template) or else the regex action.
- "pattern", "only_if" and "within" are regular expressions, written as in .NET: . \d \w \s \b [a-z] [^_] * + ? {2,4} *? +? ^ $ (group) (?<name>group) a|b (?=ahead) (?<=behind) \1 (?i). ^ and $ are the start and the end of the text the action edits. A character that means something in a pattern needs a backslash to stand for itself: \. \( \[ \+ \$. JSON doubles every backslash: "\\d+".
- In the regex action, "with" is what each match is replaced with: $1 and $2 are the groups of the match, ${name} a named group, $& the whole match, $$ a dollar sign.

COMMON PATTERNS
What requests often ask for, and the pattern that finds it. For "pattern" and "within":
` + listed(recipes) + `For "only_if", which sees the extension too:
` + listed(picks) + `
TOKENS
A text that goes into the name ("text", "with", "separator") can hold tokens, which the program fills in for each file: {counter} counts 1, 2, 3 and {counter:3} writes 001; {name} is the name the file had at first, without its extension, and {ext} that extension; {parent} is the name of its folder; {date:YYYY-MM-DD} is the day it was last changed and {now:YYYY-MM-DD} today. So a brace that is meant as a brace is written twice: {{ and }}.

ACTION TYPES
Each line is a type, its attributes in braces, and what it does. An attribute with "?" can be left out or be null; the others must be given.
`)
	for _, o := range menu {
		names := make([]string, len(o.fields))
		says := o.says
		for i, f := range o.fields {
			names[i] = f.name
			if !f.required {
				names[i] += "?"
			}
			if f.says != "" {
				says += " " + f.says
			}
		}
		if o.more != "" {
			says += " " + o.more
		}
		b.WriteString("- " + o.typ + " {" + strings.Join(names, ", ") + "}: " + says + "\n")
	}
	b.WriteString(`
Use the fewest actions that do the job, and the plainest: an action made for the job before regex, and regex where the request is about a pattern that no other action covers. Before you answer, run your actions in your head on two of the example names, one action at a time, and change them if a name does not come out as the request asks.`)
	return b.String()
}

// recipe is a pattern that requests often need, as the full prompt lists
// it. A model writes a pattern it has seen far better than one it has to
// work out, and the two it most often gets wrong are in the list: how far
// a .* reaches, and what "only_if" is tried on.
type recipe struct {
	says    string // what it finds, in the words of the prompt
	pattern string
	with    string // what replaces the match, where the recipe is the two together
	// For the tests: a name, and what the pattern makes of it. A recipe of
	// recipes replaces what it finds, with "#" where it has no "with" of
	// its own; one of picks is for "from" and not for "to".
	from, to string
}

var recipes = []recipe{
	{says: `the whole name`, pattern: `^.*$`, from: "big car.txt", to: "#.txt"},
	{says: `the digits a name starts with`, pattern: `^\d+`, from: "12ab3.txt", to: "#ab3.txt"},
	{says: `the digits a name ends with`, pattern: `\d+$`, from: "1ab23.txt", to: "1ab#.txt"},
	{says: `every group of digits`, pattern: `\d+`, from: "a12b3.txt", to: "a#b#.txt"},
	{says: `a number at the start and the separator after it, as in "01 - Intro" or "12. End"`, pattern: `^\d+\s*[-._]?\s*`, from: "01 - Intro.mp3", to: "#Intro.mp3"},
	{says: `a year`, pattern: `(19|20)\d{2}`, from: "trip 2019 b.txt", to: "trip # b.txt"},
	{says: `a date such as 2024-03-15`, pattern: `\d{4}-\d{2}-\d{2}`, from: "log 2024-03-15.txt", to: "log #.txt"},
	{says: `round brackets and what is in them, with the space before`, pattern: `\s*\(.*?\)`, from: "a (1) b (two).txt", to: "a# b#.txt"},
	{says: `square brackets and what is in them`, pattern: `\[.*?\]`, from: "a[1]b[two].txt", to: "a#b#.txt"},
	{says: `from the first _ to the last _, since .* takes as much as it can`, pattern: `_.*_`, from: "a_b_c_d.txt", to: "a#d.txt"},
	{says: `from one _ to the next _, since .*? takes as little as it can`, pattern: `_.*?_`, from: "a_b_c_d.txt", to: "a#c_d.txt"},
	{says: `everything up to the first _, the _ included`, pattern: `^[^_]*_`, from: "a_b_c.txt", to: "#b_c.txt"},
	{says: `everything from the last _ on`, pattern: `_[^_]*$`, from: "a_b_c.txt", to: "a_b#.txt"},
	{says: `the first word`, pattern: `^\S+`, from: "big red car.txt", to: "# red car.txt"},
	{says: `the last word`, pattern: `\S+$`, from: "big red car.txt", to: "big red #.txt"},
	{says: `the word copy where it stands alone`, pattern: `\bcopy\b`, from: "copy copycat.txt", to: "# copycat.txt"},
	{says: `two or more dashes in a row`, pattern: `-{2,}`, from: "a--b---c-d.txt", to: "a#b#c-d.txt"},
	{says: `the place between a letter and a digit, to put a text there`, pattern: `(?<=[A-Za-z])(?=\d)`, from: "abc123.txt", to: "abc#123.txt"},
	{says: `to swap the two parts around " - "`, pattern: `^(.+) - (.+)$`, with: `$2 - $1`, from: "Queen - Live.mp3", to: "Live - Queen.mp3"},
	{says: `to move a year from the end to the start`, pattern: `^(.*) (\d{4})$`, with: `$2 $1`, from: "report 2024.pdf", to: "2024 report.pdf"},
}

// picks are the recipes for "only_if": which files an action is for.
var picks = []recipe{
	{says: `the files of some kinds`, pattern: `(?i)\.(jpg|png)$`, from: "a.JPG", to: "a.txt"},
	{says: `the names that start with a digit`, pattern: `^\d`, from: "1a.txt", to: "a1.txt"},
	{says: `the names that end in a digit, before the extension`, pattern: `\d\.[^.]+$`, from: "scan1.png", to: "scan.mp3"},
	{says: `the names without a digit`, pattern: `^\D*$`, from: "notes.txt", to: "notes.mp3"},
}

// listed are recipes as the lines of a prompt.
func listed(recipes []recipe) string {
	var b strings.Builder
	for _, r := range recipes {
		b.WriteString("- " + r.says + ": " + r.pattern)
		if r.with != "" {
			b.WriteString(` with "` + r.with + `"`)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// orderNote ends the request of the full prompt: what a model most often
// gets wrong, said last, after the worked examples.
const orderNote = `List the actions in the order they must run: each one edits what the one before it left.`

// shot is a worked example: a request, a few names, and the answer.
type shot struct {
	request string
	names   []string
	answer  string
	// asks is as for an action: an example with it is shown to the
	// requests that say so, after the ones that every request gets.
	asks words
	// full is an example that only the full prompt carries.
	full bool
}

// shots are the examples a prompt carries. Each answer is one the engine
// accepts, and does what its request says (ai_test.go).
var shots = []shot{
	{request: "Remove 'old_' from the front and put '_done' at the end", names: []string{"old_task.txt", "old_list.md"},
		answer: `{"actions":[{"type":"remove_prefix","text":"old_"},{"type":"add_suffix","text":"_done"}]}`},
	{request: "Swap the two parts around ' + '", names: []string{"red + blue.png", "up + down.gif"},
		answer: `{"actions":[{"type":"rearrange","split":" + ","to":"$2 + $1"}]}`},
	{request: "Use TXT as the extension instead of txt", names: []string{"a.txt", "b.txt"},
		answer: `{"actions":[{"type":"replace","find":"txt","with":"TXT","target":"extension"}]}`},
	{request: "Drop the first character and delete every '#'", names: []string{"x#12#a.csv", "y#7.csv"},
		answer: `{"actions":[{"type":"remove_chars","count":1,"from":"start"},{"type":"remove","text":"#"}]}`},
	{request: "Delete every letter, keep the rest", names: []string{"scan0042b.png", "x17.png"},
		answer: `{"actions":[{"type":"strip","class":"letters"}]}`},
	{request: "Throw away everything up to the first @", names: []string{"anna@home.vcf", "li@work.vcf"},
		answer: `{"actions":[{"type":"crop","before":"@"}]}`},

	{asks: forAccents, request: "No accented letters, please", names: []string{"Señor Añejo.txt", "crème.doc"},
		answer: `{"actions":[{"type":"transliterate"}]}`},
	{asks: forWidth, request: "Every number should be four digits long", names: []string{"img12.png", "img7.png"},
		answer: `{"actions":[{"type":"renumber","width":4}]}`},
	{asks: forSum, request: "Raise the page numbers by 2", names: []string{"p3.txt", "p10.txt"},
		answer: `{"actions":[{"type":"renumber","add":2}]}`},
	{asks: forDates, request: "Write the dates the American way, month first", names: []string{"log 2024-03-09.txt", "log 2023-12-01.txt"},
		answer: `{"actions":[{"type":"reformat_date","to":"MM-DD-YYYY"}]}`},
	{asks: forNames, request: "Call them Trip-01, Trip-02, Trip-03 and so on", names: []string{"x.pdf", "y.pdf"},
		answer: `{"actions":[{"type":"template","text":"Trip-{counter:2}"}]}`},
	{asks: forNames, request: "Name them page1, page2, page3", names: []string{"a.png", "b.png"},
		answer: `{"actions":[{"type":"template","text":"page{counter}"}]}`},
	{asks: forWhole, request: "Replace the whole name with 'doc' and add a counter", names: []string{"IMG_4.jpg", "notes.jpg"},
		answer: `{"actions":[{"type":"template","text":"doc_{counter}"}]}`},
	{asks: forWhole, request: "Rename all the files to 'holiday' followed by a number of 3 digits", names: []string{"a.png", "b.png"},
		answer: `{"actions":[{"type":"template","text":"holiday{counter:3}"}]}`},
	{asks: forLength, request: "No name longer than 12 characters", names: []string{"a-very-long-title.txt", "ok.txt"},
		answer: `{"actions":[{"type":"truncate","max":12}]}`},
	{asks: forMoving, request: "Move 'IMG' to the back", names: []string{"IMG_001.jpg", "IMG_002.jpg"},
		answer: `{"actions":[{"type":"move_part","find":"IMG","to":"end"}]}`},
	{asks: forMoving, request: "Put the last 2 characters at the front", names: []string{"chapterAB.txt", "sectionXY.txt"},
		answer: `{"actions":[{"type":"move_part","count":2,"at":-2,"to":"start"}]}`},
	{asks: forFolder, request: "Put the folder's name in front, then a dash", names: []string{"one.txt", "two.txt"},
		answer: `{"actions":[{"type":"add_folder_name","at":"start","separator":"-"}]}`},
	{asks: forDisk, request: "Make the names safe for Windows", names: []string{"a<b>.txt", "what*.md"},
		answer: `{"actions":[{"type":"sanitize"}]}`},
	{asks: forCodes, request: "Decode the URL-encoded names", names: []string{"a%20b.txt", "x%26y.md"},
		answer: `{"actions":[{"type":"decode"}]}`},
	{asks: forKeeping, request: "Only the numbers should stay", names: []string{"room 12b.txt", "no. 7.md"},
		answer: `{"actions":[{"type":"strip","class":"digits","keep_only":true}]}`},
	{asks: forEnds, request: "Remove the letters at the start of the name", names: []string{"abc123x.txt", "zz9.md"},
		answer: `{"actions":[{"type":"strip","class":"letters","where":"leading"}]}`},
	{asks: forWords, request: "Words that are joined, likeThis, need a space", names: []string{"dailyReport.txt", "teamPhoto.png"},
		answer: `{"actions":[{"type":"clean","split_camel_case":true}]}`},
	{asks: forLast, request: "Cut the name off at its last underscore", names: []string{"a_b_c.txt", "x_y.md"},
		answer: `{"actions":[{"type":"crop","after":"_","occurrence":"last"}]}`},
	{asks: forOnce, request: "Replace only the first dot with a dash", names: []string{"a.b.c.txt", "x.y.md"},
		answer: `{"actions":[{"type":"replace","find":".","with":"-","occurrence":"first"}]}`},
	{asks: forSpaces, request: "Put a dash wherever there is a space", names: []string{"my holiday.txt", "to do list.md"},
		answer: `{"actions":[{"type":"replace","find":" ","with":"-"}]}`},
	{asks: forSpaces, request: "Dots instead of spaces", names: []string{"big red car.txt", "a b.md"},
		answer: `{"actions":[{"type":"replace","find":" ","with":"."}]}`},
	{asks: forPlace, request: "Insert an underscore after the first 2 characters", names: []string{"ab123.txt", "cd456.txt"},
		answer: `{"actions":[{"type":"insert","text":"_","at":2}]}`},
	{asks: forPlace, request: "Put a dot after the first 3 letters", names: []string{"abc123.txt", "xyz456.txt"},
		answer: `{"actions":[{"type":"insert","text":".","at":3}]}`},
	{asks: forEnding, request: "Small letters for the extension", names: []string{"A.JPG", "B.PNG"},
		answer: `{"actions":[{"type":"extension","mode":"lower"}]}`},
	{asks: forBrackets, request: "Take out the parts in parentheses", names: []string{"report (draft).txt", "photo (1).png"},
		answer: `{"actions":[{"type":"clean","remove_bracketed":true,"trim":true}]}`},
	{asks: forSides, request: "Keep what comes before the first comma", names: []string{"Paris, France.jpg", "Rome, Italy.jpg"},
		answer: `{"actions":[{"type":"crop","after":","}]}`},
	{asks: forSwap, request: "Switch the two halves around the dash", names: []string{"2024 - report.txt", "2023 - notes.txt"},
		answer: `{"actions":[{"type":"rearrange","split":" - ","to":"$2 - $1"}]}`},

	// Of the full prompt only: the order of the actions where it is not
	// the order of the words, and patterns. They come last, nearest to the
	// request.
	{full: true, request: "Number the files at the front, and take out the digits they have now", names: []string{"scan12.png", "7up.png"},
		answer: `{"actions":[{"type":"strip","class":"digits"},{"type":"numbering","at":"start"}]}`},
	{full: true, request: "Start each name with 'DOC-' and write the rest of it in small letters", names: []string{"Annual Report.PDF", "NOTES.txt"},
		answer: `{"actions":[{"type":"case","to":"lower"},{"type":"add_prefix","text":"DOC-"}]}`},
	{full: true, request: "Delete the time stamp at the end, such as '_1432' or '_0905'", names: []string{"scan_1432.pdf", "fax_0905.pdf"},
		answer: `{"actions":[{"type":"regex","pattern":"_\\d{4}$","with":""}]}`},
	{full: true, request: "Put the episode code first: 'Pilot S01E02' becomes 'S01E02 Pilot'", names: []string{"Pilot S01E02.mkv", "The Trip S02E10.mkv"},
		answer: `{"actions":[{"type":"regex","pattern":"^(.*) (S\\d+E\\d+)$","with":"$2 $1"}]}`},
	{full: true, request: "Add 'photo_' in front of the jpg files only", names: []string{"beach.jpg", "notes.txt"},
		answer: `{"actions":[{"type":"add_prefix","text":"photo_","only_if":"(?i)\\.jpg$"}]}`},
	{full: true, request: "Small letters for what is in round brackets, the rest stays as it is", names: []string{"Report (FINAL).txt", "Plan (DRAFT) v2.txt"},
		answer: `{"actions":[{"type":"case","to":"lower","within":"\\(.*?\\)"}]}`},
}

// shotsFor are the examples of a request: the ones every request gets,
// then the ones its words ask for.
func shotsFor(request string) []shot {
	var out, asked []shot
	for _, s := range shots {
		switch {
		case s.full:
		case s.asks == nil:
			out = append(out, s)
		case everything == "examples", everything == "" && s.asks(request):
			asked = append(asked, s)
		}
	}
	return append(out, asked...)
}

// fullShots are the examples of the full prompt: all of them, in the same
// order.
func fullShots() []shot {
	var out, asked, last []shot
	for _, s := range shots {
		switch {
		case s.full:
			last = append(last, s)
		case s.asks == nil:
			out = append(out, s)
		default:
			asked = append(asked, s)
		}
	}
	return slices.Concat(out, asked, last)
}

// userMessage is a request as a model reads it.
func userMessage(request string, names []string) string {
	var b strings.Builder
	b.WriteString("Request: " + request)
	if len(names) > 0 {
		b.WriteString("\nExample file names:")
		for _, name := range names {
			b.WriteString("\n- " + name)
		}
	}
	return b.String()
}

// ask is the prompt for a request: the instructions with its menu, the
// worked examples as earlier turns, the request with its sample names,
// and the schema of an answer off that menu.
func ask(req Request) Prompt {
	request := req.Text
	if utf8.RuneCountInString(request) > maxRequest {
		request = string([]rune(request)[:maxRequest])
	}
	menu := menuFor(request)
	turns := []Message{{"system", instructions(menu)}}
	for _, s := range shotsFor(request) {
		turns = append(turns, Message{"user", userMessage(s.request, s.names)}, Message{"assistant", s.answer})
	}
	turns = append(turns, Message{"user", userMessage(request, Sample(req.Names))})
	return Prompt{Messages: turns, Schema: schemaOf(menu), Strict: strictSchemaOf(menu), MaxTokens: maxTokens}
}

// askFull is the full prompt for a request, as the large model of a
// service gets it: the same turns, with the whole menu, every example and
// the attributes that any action takes. It does not depend on the words
// of the request, so all of it but the last turn is the same each time,
// which a service that keeps the start of a prompt it has seen makes use of.
func askFull(req Request) Prompt {
	request := req.Text
	if utf8.RuneCountInString(request) > maxRequest {
		request = string([]rune(request)[:maxRequest])
	}
	menu := fullMenu()
	turns := []Message{{"system", fullInstructions(menu)}}
	for _, s := range fullShots() {
		turns = append(turns, Message{"user", userMessage(s.request, s.names)}, Message{"assistant", s.answer})
	}
	turns = append(turns, Message{"user", userMessage(request, Sample(req.Names)) + "\n\n" + orderNote})
	return Prompt{Messages: turns, Schema: schemaOf(menu, conditions...), Strict: strictSchemaOf(menu, conditions...), MaxTokens: maxTokens}
}

// Sample picks the names a model sees: MaxNames of them at most, spread
// over the whole list, since the first twenty of a folder are often alike.
// A very long name is left out: it would crowd out the others.
func Sample(names []string) []string {
	fit := make([]string, 0, len(names))
	for _, name := range names {
		if name != "" && utf8.RuneCountInString(name) <= maxNameLength && !strings.ContainsAny(name, "\r\n") {
			fit = append(fit, name)
		}
	}
	if len(fit) <= MaxNames {
		return fit
	}
	out := make([]string, MaxNames)
	for i := range out {
		out[i] = fit[i*(len(fit)-1)/(MaxNames-1)]
	}
	return out
}

// Schema is the JSON Schema of an answer off the whole menu.
func Schema() []byte { return schemaOf(menu) }

// schemaOf is the JSON Schema of an answer: a list of actions off a menu.
// A provider that can hold its model to a schema gives it this one, so
// the answer is at least a chain in the right shape.
//
// The order of the properties matters: a model writes them in this order,
// so the type comes first and decides what follows.
//
// more are attributes that any action takes, offered on top of "target".
func schemaOf(menu []offered, more ...field) []byte {
	variants := make([]any, len(menu))
	for i, o := range menu {
		props := object{{"type", object{{"const", o.typ}}}}
		required := []any{"type"}
		for _, f := range o.fields {
			props = append(props, pair{f.name, f.schema()})
			if f.required {
				required = append(required, f.name)
			}
		}
		props = append(props, pair{"target", object{{"enum", list(targets)}}})
		for _, f := range more {
			if f.name != "within" || !alwaysWhole[o.typ] {
				props = append(props, pair{f.name, f.schema()})
			}
		}
		variants[i] = object{{"type", "object"}, {"properties", props}, {"required", required}, {"additionalProperties", false}}
	}
	schema := object{
		{"type", "object"},
		{"properties", object{{"actions", object{
			{"type", "array"}, {"minItems", 1}, {"maxItems", maxActions}, {"items", object{{"anyOf", variants}}},
		}}}},
		{"required", []any{"actions"}},
		{"additionalProperties", false},
	}
	out, err := json.Marshal(schema)
	if err != nil {
		panic(err) // the menu is fixed: a test would have failed
	}
	return out
}

// strictSchemaOf is the same schema as the services on the internet take
// it. They hold a model to a schema only if every attribute is required,
// so one that a chain may leave out is allowed to be null instead, and a
// provider takes the nulls out of the answer (WithoutNulls). The type is
// an enum of one, as not every service knows "const", and the list has no
// bounds, as most refuse them: the engine checks the answer anyway.
func strictSchemaOf(menu []offered, more ...field) []byte {
	variants := make([]any, len(menu))
	for i, o := range menu {
		props := object{{"type", object{{"type", "string"}, {"enum", []any{o.typ}}}}}
		required := []any{"type"}
		for _, f := range o.fields {
			props = append(props, pair{f.name, f.strict()})
			required = append(required, f.name)
		}
		props = append(props, pair{"target", orNull(object{{"type", "string"}, {"enum", list(targets)}})})
		required = append(required, "target")
		for _, f := range more {
			if f.name != "within" || !alwaysWhole[o.typ] {
				props = append(props, pair{f.name, f.strict()})
				required = append(required, f.name)
			}
		}
		variants[i] = object{{"type", "object"}, {"properties", props}, {"required", required}, {"additionalProperties", false}}
	}
	schema := object{
		{"type", "object"},
		{"properties", object{{"actions", object{{"type", "array"}, {"items", object{{"anyOf", variants}}}}}}},
		{"required", []any{"actions"}},
		{"additionalProperties", false},
	}
	out, err := json.Marshal(schema)
	if err != nil {
		panic(err) // the menu is fixed: a test would have failed
	}
	return out
}

// strict is an attribute's schema for strictSchemaOf.
func (f field) strict() object {
	kind := map[string]string{"int": "integer", "bool": "boolean"}[f.kind]
	if kind == "" {
		kind = "string"
	}
	switch {
	case len(f.enum) > 0 && f.required:
		return object{{"type", "string"}, {"enum", list(f.enum)}}
	case len(f.enum) > 0:
		return orNull(object{{"type", "string"}, {"enum", list(f.enum)}})
	case f.required:
		return object{{"type", kind}}
	}
	return object{{"type", []any{kind, "null"}}}
}

func orNull(schema object) object {
	return object{{"anyOf", []any{schema, object{{"type", "null"}}}}}
}

func (f field) schema() object {
	switch {
	case len(f.enum) > 0:
		return object{{"enum", list(f.enum)}}
	case f.kind == "int":
		return object{{"type", "integer"}}
	case f.kind == "bool":
		return object{{"type", "boolean"}}
	}
	return object{{"type", "string"}}
}

func list(values []string) []any {
	out := make([]any, len(values))
	for i, v := range values {
		out[i] = v
	}
	return out
}

// object is a JSON object that keeps the order of its keys.
type object []pair

type pair struct {
	key   string
	value any
}

func (o object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, p := range o {
		if i > 0 {
			b.WriteByte(',')
		}
		key, _ := json.Marshal(p.key)
		value, err := json.Marshal(p.value)
		if err != nil {
			return nil, err
		}
		b.Write(key)
		b.WriteByte(':')
		b.Write(value)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}
