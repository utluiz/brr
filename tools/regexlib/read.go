package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"brr/regexlib"
)

// How the file of each collection is read. A collection publishes its
// patterns in the language it was written for: as JavaScript, Python, Dart
// or CoffeeScript code, as JSON or YAML, as a table or as headings of a
// page. Each reader finds the patterns and what the collection says of
// them, and nothing else of the file is run or kept. What a reader hands
// on is tidied, and tried with the engine, by tidy.

// file reads a file of a collection.
func file(dir, name string) (string, error) {
	data, err := os.ReadFile(filepath.Join(dir, name))
	return string(data), err
}

// chunks cuts a text where each match of start begins: what stands before
// the first one is left out.
func chunks(text string, start *regexp.Regexp) []string {
	var out []string
	at := start.FindAllStringIndex(text, -1)
	for i, found := range at {
		end := len(text)
		if i+1 < len(at) {
			end = at[i+1][0]
		}
		out = append(out, text[found[0]:end])
	}
	return out
}

// literal reads a regular expression as JavaScript writes one, /…/flags,
// at the start of a text, and returns it as it stands there.
func literal(text string) (string, bool) {
	if !strings.HasPrefix(text, "/") {
		return "", false
	}
	class := false
	for i := 1; i < len(text); i++ {
		switch c := text[i]; {
		case c == '\\':
			i++
		case c == '\n':
			return "", false
		case c == '[':
			class = true
		case c == ']':
			class = false
		case c == '/' && !class:
			end := i + 1
			for end < len(text) && text[end] >= 'a' && text[end] <= 'z' {
				end++
			}
			return text[:end], true
		}
	}
	return "", false
}

// unescaped is the body of a string as its language reads it, for what a
// regular expression needs: a doubled backslash is one, and a quote needs
// none. Before a character that is no escape of the language, Python keeps
// the backslash and JavaScript drops it. \n, \t and their like stay as
// they are written: a regular expression reads them the same way.
func unescaped(body string, python bool) string {
	var b strings.Builder
	for i := 0; i < len(body); i++ {
		c := body[i]
		if c != '\\' || i+1 == len(body) {
			b.WriteByte(c)
			continue
		}
		i++
		switch n := body[i]; {
		case n == '\\' || n == '\'' || n == '"':
			b.WriteByte(n)
		case python || strings.IndexByte("nrtbfv0xu", n) >= 0:
			b.WriteByte('\\')
			b.WriteByte(n)
		default:
			b.WriteByte(n)
		}
	}
	return b.String()
}

// jsString reads a string of JavaScript at the start of a text.
func jsString(text string) (string, bool) {
	if text == "" || (text[0] != '\'' && text[0] != '"') {
		return "", false
	}
	for i := 1; i < len(text); i++ {
		switch text[i] {
		case '\\':
			i++
		case '\n':
			return "", false
		case text[0]:
			return unescaped(text[1:i], false), true
		}
	}
	return "", false
}

// jsField reads what an object of JavaScript holds under a key: a string,
// or a regular expression, which is returned as it stands.
func jsField(chunk, key string) string {
	at := regexp.MustCompile(`\b` + key + `\s*:\s*`).FindStringIndex(chunk)
	if at == nil {
		return ""
	}
	rest := chunk[at[1]:]
	if found, ok := literal(rest); ok {
		return found
	}
	found, _ := jsString(rest)
	return found
}

var (
	inCode = regexp.MustCompile(`(?:RegExp\(|=|\()\s*/`)
	called = regexp.MustCompile(`^[\w.$]+\(`)
)

// patternIn is the pattern of a line that a collection gives as an
// example of code, such as str.match(/…/i)[1]: the regular expression in
// it, or nothing. A line that is no code is the pattern itself.
func patternIn(line string) string {
	if !called.MatchString(line) && !strings.Contains(line, "new RegExp(") {
		return line
	}
	if at := inCode.FindStringIndex(line); at != nil {
		found, _ := literal(line[at[1]-1:])
		return found
	}
	return ""
}

var pyQuote = regexp.MustCompile(`^([rRuUbB]{0,2})('''|"""|'|")`)

// pyStrings reads the strings of Python that stand one after another at
// the start of a text, which Python joins into one, with a bracket before
// them or not. It returns what follows them too.
func pyStrings(text string) (string, string, bool) {
	text = strings.TrimLeft(text, " \t\r\n(")
	var b strings.Builder
	found := false
	for {
		start := pyQuote.FindStringSubmatch(text)
		if start == nil {
			return b.String(), text, found
		}
		body, quote, end := text[len(start[0]):], start[2], -1
		for i := 0; i < len(body); i++ {
			if body[i] == '\\' {
				i++
			} else if strings.HasPrefix(body[i:], quote) {
				end = i
				break
			}
		}
		if end < 0 {
			return b.String(), text, found
		}
		if strings.ContainsAny(start[1], "rR") {
			b.WriteString(body[:end])
		} else {
			b.WriteString(unescaped(body[:end], true))
		}
		found = true
		text = strings.TrimLeft(body[end+len(quote):], " \t\r\n")
	}
}

var (
	pyGroup = regexp.MustCompile(`\(\?P<`)
	pyAgain = regexp.MustCompile(`\(\?P=(\w+)\)`)
)

// fromPython writes what Python writes its own way as the engine reads it:
// a named group, and what a named group found, once more.
func fromPython(pattern string) string {
	pattern = pyAgain.ReplaceAllString(pattern, `\k<$1>`)
	return pyGroup.ReplaceAllString(pattern, `(?<`)
}

// compact writes on one line a pattern that is spread over several, with
// spaces and comments between its parts, as Python's re.VERBOSE reads one.
func compact(pattern string) string {
	var b strings.Builder
	class := false
	for i := 0; i < len(pattern); i++ {
		c := pattern[i]
		switch {
		case c == '\\' && i+1 < len(pattern):
			b.WriteByte(c)
			i++
			b.WriteByte(pattern[i])
		case class:
			class = c != ']'
			b.WriteByte(c)
		case c == '[':
			class = true
			b.WriteByte(c)
		case c == '#':
			for i+1 < len(pattern) && pattern[i+1] != '\n' {
				i++
			}
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
		default:
			b.WriteByte(c)
		}
	}
	return b.String()
}

var (
	camel    = regexp.MustCompile(`([a-z0-9])([A-Z])`)
	capitals = regexp.MustCompile(`([A-Z]+)([A-Z][a-z])`)
	// Words that are written their own way wherever they stand.
	spelled = map[string]string{
		"ip": "IP", "ipv4": "IPv4", "ipv6": "IPv6", "url": "URL", "uri": "URI", "urn": "URN", "uuid": "UUID", "guid": "GUID",
		"mac": "MAC", "ssn": "SSN", "btc": "BTC", "html": "HTML", "css": "CSS", "isbn": "ISBN", "iso8601": "ISO 8601",
		"utc": "UTC", "gmt": "GMT", "po": "PO", "us": "US", "uk": "UK", "id": "ID", "3d": "3D", "sbs": "SBS", "am": "AM",
		"pm": "PM", "unc": "UNC", "tz": "time zone", "num": "number", "int": "integer", "http": "HTTP", "rgb": "RGB",
		"hsl": "HSL", "json": "JSON", "xml": "XML", "sql": "SQL", "jwt": "JWT", "md5": "MD5", "sha1": "SHA-1", "rfc5322": "RFC 5322",
	}
)

// titled makes a title of a name as code writes one: fourDigitYear,
// hex_color, ISO8601_TIMEZONE.
func titled(name string) string {
	if as, ok := spelled[strings.ToLower(name)]; ok {
		return strings.ToUpper(as[:1]) + as[1:]
	}
	name = capitals.ReplaceAllString(camel.ReplaceAllString(name, "$1 $2"), "$1 $2")
	words := strings.FieldsFunc(name, func(r rune) bool { return r == '_' || r == '-' || r == ' ' || r == '.' })
	for i, word := range words {
		word = strings.ToLower(word)
		if as, ok := spelled[word]; ok {
			word = as
		}
		if i == 0 {
			word = strings.ToUpper(word[:1]) + word[1:]
		}
		words[i] = word
	}
	return strings.Join(words, " ")
}

// ---------------------------------------------------------------- RegexHub --
// A list of objects: name, regex (a literal), description, tags ("a,b").

var hubItem = regexp.MustCompile(`\bname\s*:\s*["']`)

func readRegexHub(dir string) ([]regexlib.Entry, error) {
	text, err := file(dir, "index.js")
	if err != nil {
		return nil, err
	}
	var out []regexlib.Entry
	for _, chunk := range chunks(text, hubItem) {
		out = append(out, regexlib.Entry{
			Title: jsField(chunk, "name"), Pattern: jsField(chunk, "regex"),
			Description: jsField(chunk, "description"), Tags: strings.Split(jsField(chunk, "tags"), ","),
		})
	}
	return out, nil
}

// -------------------------------------------------------------- microregex --
// JSON: name, description, tags, a text the pattern finds, and the pattern
// inside a line of JavaScript. Where the line is no JavaScript, there is
// no pattern to take; ^.* stands in the file where one is still to come.

func readMicroregex(dir string) ([]regexlib.Entry, error) {
	text, err := file(dir, "regex.json")
	if err != nil {
		return nil, err
	}
	var all []struct {
		Name, Description, Preview string
		Tags                       []string
		Content                    struct{ JS string }
	}
	if err := json.Unmarshal([]byte(text), &all); err != nil {
		return nil, err
	}
	var out []regexlib.Entry
	for _, item := range all {
		e := regexlib.Entry{Title: item.Name, Description: item.Description, Tags: item.Tags, Example: item.Preview}
		if at := inCode.FindStringIndex(item.Content.JS); at != nil {
			e.Pattern, _ = literal(item.Content.JS[at[1]-1:])
		}
		if strings.HasPrefix(e.Pattern, "/^.*/") {
			continue
		}
		out = append(out, e)
	}
	return out, nil
}

// --------------------------------------------------- Regex Snippets, VS Code --
// A snippet file: the title of each, and under it its body and what it
// does. A body with places to fill in is a template, and no pattern. The
// file is JSON with lines of comment, and with a comma after the last
// entry of a list.

var (
	commentLine = regexp.MustCompile(`(?m)^\s*//.*$`)
	lastComma   = regexp.MustCompile(`,(\s*[}\]])`)
)

func readSnippets(dir string) ([]regexlib.Entry, error) {
	text, err := file(dir, "regexsnippets.code-snippets")
	if err != nil {
		return nil, err
	}
	text = lastComma.ReplaceAllString(commentLine.ReplaceAllString(text, ""), "$1")
	dec := json.NewDecoder(strings.NewReader(text))
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	var out []regexlib.Entry
	for dec.More() {
		title, err := dec.Token()
		if err != nil {
			return nil, err
		}
		var item struct {
			Body        any
			Description string
		}
		if err := dec.Decode(&item); err != nil {
			return nil, err
		}
		body, _ := item.Body.(string)
		if lines, ok := item.Body.([]any); ok && len(lines) == 1 {
			body, _ = lines[0].(string)
		}
		if strings.Contains(body, "${") {
			continue
		}
		out = append(out, regexlib.Entry{Title: fmt.Sprint(title), Pattern: patternIn(body), Description: item.Description})
	}
	return out, nil
}

// ------------------------------------------------------------- CommonRegex --
// Python: name = re.compile('…', re.IGNORECASE).

var pyCompiled = regexp.MustCompile(`(?m)^(\w+)\s*=\s*re\.compile\(`)

func readCommonRegex(dir string) ([]regexlib.Entry, error) {
	text, err := file(dir, "commonregex.py")
	if err != nil {
		return nil, err
	}
	var out []regexlib.Entry
	for _, at := range pyCompiled.FindAllStringSubmatchIndex(text, -1) {
		name := text[at[2]:at[3]]
		pattern, rest, ok := pyStrings(text[at[1]:])
		if !ok {
			continue
		}
		if flags, _, _ := strings.Cut(rest, "\n"); strings.Contains(flags, "IGNORECASE") && !strings.HasPrefix(pattern, "(?i)") {
			pattern = "(?i)" + pattern
		}
		out = append(out, regexlib.Entry{Title: titled(name), Pattern: fromPython(pattern), Tags: strings.Split(name, "_")})
	}
	return out, nil
}

// ------------------------------------------------------ parse-torrent-name --
// Python: a list of ('part', 'pattern'), for the parts of the name of a
// video release. The program tries them without regard to case.

var releasePart = regexp.MustCompile(`(?m)^\s*\('(\w+)',`)

func readReleaseNames(dir string) ([]regexlib.Entry, error) {
	text, err := file(dir, "patterns.py")
	if err != nil {
		return nil, err
	}
	var out []regexlib.Entry
	for _, at := range releasePart.FindAllStringSubmatchIndex(text, -1) {
		name := text[at[2]:at[3]]
		pattern, _, ok := pyStrings(text[at[1]:])
		if !ok {
			continue
		}
		out = append(out, regexlib.Entry{
			Title: titled(name) + " in a release name", Pattern: "(?i)" + fromPython(pattern),
			Description: "A part of the name of a video release, as parse-torrent-name reads it.",
			Tags:        []string{"release", "video", "movie", "episode", name},
		})
	}
	return out, nil
}

// ----------------------------------------------------------------- tvnamer --
// Python: the patterns for the file names of episodes, each spread over
// lines with comments, under a comment that shows a name it is for.

var episodeName = regexp.MustCompile(`(?s)((?:[ \t]*#[^\n]*\n)+)[ \t]*r?'''(.*?)'''`)

func readEpisodeNames(dir string) ([]regexlib.Entry, error) {
	text, err := file(dir, "config_defaults.py")
	if err != nil {
		return nil, err
	}
	at := strings.LastIndex(text, "'filename_patterns': [")
	if at < 0 {
		return nil, fmt.Errorf("no filename_patterns in config_defaults.py")
	}
	var out []regexlib.Entry
	for _, found := range episodeName.FindAllStringSubmatch(text[at:], -1) {
		var shows []string
		for _, line := range strings.Split(found[1], "\n") {
			if line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#")); line != "" {
				shows = append(shows, line)
			}
		}
		e := regexlib.Entry{
			Title: "Episode file name: " + strings.Join(shows, "; "), Pattern: fromPython(compact(found[2])),
			Description: "The name of a file of a TV episode, as tvnamer reads it: the groups are named for the series, the season and the episode.",
			Tags:        []string{"episode", "season", "series", "tv", "show", "video"},
		}
		if len(shows) == 1 {
			e.Example = shows[0]
		}
		out = append(out, e)
	}
	return out, nil
}

// ----------------------------------------------------------- grok patterns --
// A line each: NAME, a space, the pattern. %{OTHER} stands for another
// pattern of the file.

var (
	grokRef = regexp.MustCompile(`%\{(\w+)(?::[^}]*)?\}`)
	// A line that only gives another pattern a second name.
	grokAlias = regexp.MustCompile(`^(\(\?:)?%\{\w+\}\)?$`)
	// What the names stand for. A name that is not here is its own title.
	grokTitles = map[string]string{
		"USERNAME": "User name", "EMAILLOCALPART": "Email address, the part before @", "EMAILADDRESS": "Email address",
		"INT": "Integer, with a sign or without", "BASE10NUM": "Decimal number", "BASE16NUM": "Hexadecimal number",
		"BASE16FLOAT": "Hexadecimal number with a fraction", "POSINT": "Positive integer", "NONNEGINT": "Integer that is not negative",
		"WORD": "Word", "NOTSPACE": "Text without spaces", "SPACE": "Spaces, or none", "DATA": "Any text, as little as fits",
		"GREEDYDATA": "Any text, as much as fits", "QUOTEDSTRING": "Text in quotes", "UUID": "UUID", "URN": "URN",
		"MAC": "MAC address", "CISCOMAC": "MAC address in groups of four, with dots", "WINDOWSMAC": "MAC address with hyphens",
		"COMMONMAC": "MAC address with colons", "IPV4": "IPv4 address", "IPV6": "IPv6 address", "IP": "IP address",
		"HOSTNAME": "Host name", "IPORHOST": "IP address or host name", "HOSTPORT": "Host and port", "PATH": "File path, Unix or Windows",
		"UNIXPATH": "Unix file path", "TTY": "Terminal device path", "WINPATH": "Windows file path", "URIPROTO": "Scheme of a URI",
		"URIHOST": "Host of a URI", "URIPATH": "Path of a URI", "URIQUERY": "Query of a URI", "URIPARAM": "Query of a URI, with its question mark",
		"URIPATHPARAM": "Path and query of a URI", "URI": "URI", "MONTH": "Month name in English, whole or short", "MONTHNUM": "Month as a number",
		"MONTHNUM2": "Month as two digits", "MONTHDAY": "Day of the month", "DAY": "Weekday name in English, whole or short",
		"YEAR": "Year, two or four digits", "HOUR": "Hour", "MINUTE": "Minute", "SECOND": "Second, with a fraction or without",
		"TIME": "Time of day", "DATE_US": "Date, month first", "DATE_EU": "Date, day first", "ISO8601_TIMEZONE": "Time zone as ISO 8601 writes it",
		"ISO8601_SECOND": "Second as ISO 8601 writes it", "TIMESTAMP_ISO8601": "Date and time as ISO 8601 writes them",
		"DATE": "Date, month or day first", "DATESTAMP": "Date and time", "TZ": "Time zone, abbreviated",
		"DATESTAMP_RFC822": "Date and time as RFC 822 writes them", "DATESTAMP_RFC2822": "Date and time as RFC 2822 writes them",
		"DATESTAMP_OTHER": "Date and time with weekday, month name and time zone", "DATESTAMP_EVENTLOG": "Date and time as fourteen digits",
		"SYSLOGTIMESTAMP": "Date and time of a syslog line", "PROG": "Program name", "SYSLOGPROG": "Program name and process id of a syslog line",
		"SYSLOGHOST": "Host of a syslog line", "SYSLOGFACILITY": "Facility and priority of a syslog line",
		"HTTPDATE": "Date and time of a web server log", "LOGLEVEL": "Log level",
	}
)

func readGrok(dir string) ([]regexlib.Entry, error) {
	text, err := file(dir, "grok-patterns")
	if err != nil {
		return nil, err
	}
	defs := map[string]string{}
	var names []string
	for _, line := range strings.Split(text, "\n") {
		name, pattern, ok := strings.Cut(strings.TrimSpace(line), " ")
		if !ok || strings.HasPrefix(name, "#") {
			continue
		}
		defs[name] = strings.TrimSpace(pattern)
		names = append(names, name)
	}
	var whole func(name string, depth int) (string, bool)
	whole = func(name string, depth int) (string, bool) {
		pattern, ok := defs[name]
		if !ok || depth > 20 {
			return "", false
		}
		pattern = grokRef.ReplaceAllStringFunc(pattern, func(ref string) string {
			inner, found := whole(grokRef.FindStringSubmatch(ref)[1], depth+1)
			ok = ok && found
			return "(?:" + inner + ")"
		})
		return pattern, ok
	}
	var out []regexlib.Entry
	for _, name := range names {
		pattern, ok := whole(name, 0)
		if !ok || grokAlias.MatchString(defs[name]) {
			continue
		}
		title := grokTitles[name]
		if title == "" {
			title = titled(name)
		}
		out = append(out, regexlib.Entry{Title: title, Pattern: pattern, Description: "The grok pattern " + name + ".", Tags: []string{strings.ToLower(name), "log"}})
	}
	return out, nil
}

// --------------------------------------------------------------- DFIRRegex --
// A table of a page: | Title | `pattern` | …, with \| for a bar in a cell.

var tableRow = regexp.MustCompile("(?m)^\\|\\s*([^|`]+?)\\s*\\|\\s*`\\s*(.+?)\\s*`\\s*\\|")

func readTable(dir string) ([]regexlib.Entry, error) {
	text, err := file(dir, "README.md")
	if err != nil {
		return nil, err
	}
	var out []regexlib.Entry
	for _, row := range tableRow.FindAllStringSubmatch(text, -1) {
		out = append(out, regexlib.Entry{Title: row[1], Pattern: strings.ReplaceAll(row[2], `\|`, "|")})
	}
	return out, nil
}

// ---------------------------------------------------------- RegEx Snippets --
// A page: "### Category", then for each pattern "**Title**", what it
// accepts, and the pattern between two lines of ```.

var (
	anchor = regexp.MustCompile(`<a [^>]*>(</a>)?`)
	bold   = regexp.MustCompile(`^\*\*(.+?)\*\*\s*(.*)$`)
)

func readPage(dir string) ([]regexlib.Entry, error) {
	text, err := file(dir, "README.md")
	if err != nil {
		return nil, err
	}
	_, text, _ = strings.Cut(text, "## Snippets")
	var out []regexlib.Entry
	var e regexlib.Entry
	category, fenced := "", false
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(line, "```"):
			fenced = !fenced
		case fenced:
			if e.Title != "" && line != "" {
				e.Pattern = patternIn(strings.TrimRight(line, ";"))
				e.Tags = []string{category}
				out = append(out, e)
				e = regexlib.Entry{}
			}
		case strings.HasPrefix(line, "### "):
			category = strings.TrimSpace(anchor.ReplaceAllString(line[4:], ""))
		case bold.MatchString(line):
			found := bold.FindStringSubmatch(line)
			e = regexlib.Entry{Title: found[1], Description: found[2]}
		case e.Title != "" && line != "" && !strings.HasPrefix(line, "---"):
			e.Description = strings.TrimSpace(e.Description + " " + line)
		}
	}
	return out, nil
}

// ----------------------------------------------------------------- xemplar --
// CoffeeScript, a file to a subject: "  name: /pattern/flags".

var coffeeItem = regexp.MustCompile(`(?m)^  (\w+): (/.+)$`)

func readCoffee(dir string) ([]regexlib.Entry, error) {
	files, err := filepath.Glob(filepath.Join(dir, "*.coffee"))
	if err != nil || len(files) == 0 {
		return nil, fmt.Errorf("no .coffee files in %s", dir)
	}
	sort.Strings(files)
	var out []regexlib.Entry
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		subject := strings.TrimSuffix(filepath.Base(path), ".coffee")
		for _, found := range coffeeItem.FindAllStringSubmatch(string(data), -1) {
			pattern, ok := literal(found[2])
			if !ok {
				continue
			}
			out = append(out, regexlib.Entry{Title: titled(subject) + ": " + titled(found[1]), Pattern: pattern, Tags: []string{subject, found[1]}})
		}
	}
	return out, nil
}

// --------------------------------------------------------------- CyberChef --
// JavaScript: the patterns its "Regular expression" operation offers, as
// name: "…", value: "…".

var chefItem = regexp.MustCompile(`name:\s*"([^"]+)",\s*value:\s*"((?:[^"\\\n]|\\.)+)"`)

func readChef(dir string) ([]regexlib.Entry, error) {
	text, err := file(dir, "RegularExpression.mjs")
	if err != nil {
		return nil, err
	}
	var out []regexlib.Entry
	for _, found := range chefItem.FindAllStringSubmatch(text, -1) {
		out = append(out, regexlib.Entry{Title: found[1], Pattern: unescaped(found[2], false)})
	}
	return out, nil
}

// ------------------------------------------------------------ regexpattern --
// Dart: lines of /// that say what a pattern is and what it accepts, over
// static String name = r'…'.

var (
	dartItem  = regexp.MustCompile(`(?m)((?:^[ \t]*///[^\n]*\n)+)[ \t]*static\s+(?:const\s+)?String\s+(\w+)\s*=\s*r(?:'([^'\n]*)'|"([^"\n]*)")`)
	wordRegex = regexp.MustCompile(`(?i)\s+regex\b`)
)

func readDart(dir string) ([]regexlib.Entry, error) {
	text, err := file(dir, "regex_pattern.dart")
	if err != nil {
		return nil, err
	}
	var out []regexlib.Entry
	for _, found := range dartItem.FindAllStringSubmatch(text, -1) {
		var says []string
		for _, line := range strings.Split(found[1], "\n") {
			if line = strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "///")); line != "" {
				says = append(says, line)
			}
		}
		e := regexlib.Entry{Title: titled(found[2]), Pattern: found[3] + found[4], Tags: []string{found[2]}}
		if len(says) > 0 {
			e.Title = wordRegex.ReplaceAllString(says[0], "")
			e.Description = strings.Join(says[1:], ". ")
		}
		out = append(out, e)
	}
	return out, nil
}

// -------------------------------------------------------- Recognizers-Text --
// YAML, a file to a subject: "Name: !simpleRegex" or "!nestedRegex", and
// under it "def:" with the pattern, in which {Other} stands for another
// pattern of the file and {BaseSubject.Other} for one of a Base file. They
// are written for the engine's own dialect, and tried without regard to
// case.

// Most of the file for English are parts of a parser of sentences, of no
// use on their own: these are the ones that find something by themselves.
var recognized = strings.Fields(`
	HourRegex TwoDigitHourRegex MinuteRegex SecondRegex FourDigitYearRegex HyphenDateRegex EmailRegex EmailRegex2 RFC5322Regex
	IPv4Regex Ipv4Regex Ipv6Regex MergedIpv6Regex GUIDRegex HashtagRegex MentionRegex FractionNotationRegex CurrencyRegex
	NoAreaCodeUSPhoneNumberRegex QuotedTextRegex ProtocolRegex PortRegex UrlRegex UrlRegex2 IpUrlRegex
	DayRegex MonthNumRegex MonthRegex WrittenOneToNineRegex WrittenElevenToNineteenRegex WrittenTensRegex WrittenNumRegex
	WrittenOrdinalRegex WrittenOrdinalDayRegex CenturyRegex TwoDigitYearRegex WeekDayRegex SingleWeekDayRegex SeasonDescRegex
	QuarterTermRegex DateYearRegex SpecialDayRegex DateExtractor4 DateExtractorNoSep MonthNumWithYear WeekDayAndDayOfMonthRegex
	WeekDayAndDayRegex HourNumRegex MinuteNumRegex AmRegex PmRegex AmDescRegex PmDescRegex AmPmDescRegex OclockRegex
	WrittenTimeRegex BasicTime MidnightRegex MiddayRegex TimeRegex9 TimeOfDayRegex MealTimeRegex DurationUnitRegex
	TimeUnitRegex DateUnitRegex HolidayList1 HolidayList2 HolidayList3 HolidayList4 DecadeRegex NowRegex`)

var (
	yamlRegex = regexp.MustCompile(`(?m)^(\w+):[ \t]*!(?:simpleRegex|nestedRegex)[ \t]*\r?\n[ \t]+def:[ \t]*(.*)$`)
	yamlRef   = regexp.MustCompile(`\{([A-Za-z_]\w*(?:\.\w+)?)\}`)
)

func readRecognizers(dir string) ([]regexlib.Entry, error) {
	subjects := []struct{ file, named, about string }{
		{"Base-DateTime.yaml", "BaseDateTime", "dates and times"},
		{"Base-Email.yaml", "BaseEmail", "email addresses"},
		{"Base-GUID.yaml", "BaseGUID", "GUIDs"},
		{"Base-HashTag.yaml", "BaseHashTag", "hashtags"},
		{"Base-Ip.yaml", "BaseIp", "IP addresses"},
		{"Base-Mention.yaml", "BaseMention", "mentions"},
		{"Base-Numbers.yaml", "BaseNumbers", "numbers"},
		{"Base-PhoneNumbers.yaml", "BasePhoneNumbers", "phone numbers"},
		{"Base-QuotedText.yaml", "BaseQuotedText", "quoted text"},
		{"Base-URL.yaml", "BaseURL", "URLs"},
		{"English-DateTime.yaml", "DateTimeDefinitions", "dates and times in English"},
	}
	type def struct{ subject, name, pattern string }
	var defs []def
	known := map[string]string{}
	for _, subject := range subjects {
		text, err := file(dir, subject.file)
		if err != nil {
			return nil, err
		}
		for _, found := range yamlRegex.FindAllStringSubmatch(text, -1) {
			pattern := strings.TrimSpace(found[2])
			switch {
			case len(pattern) > 1 && pattern[0] == '\'' && pattern[len(pattern)-1] == '\'':
				pattern = strings.ReplaceAll(pattern[1:len(pattern)-1], "''", "'")
			case len(pattern) > 1 && pattern[0] == '"' && pattern[len(pattern)-1] == '"':
				pattern = unescaped(pattern[1:len(pattern)-1], true)
			}
			defs = append(defs, def{subject.named, found[1], pattern})
			known[subject.named+"."+found[1]] = pattern
		}
	}
	var whole func(subject, pattern string, depth int) (string, bool)
	whole = func(subject, pattern string, depth int) (string, bool) {
		ok := depth <= 20
		pattern = yamlRef.ReplaceAllStringFunc(pattern, func(ref string) string {
			name := ref[1 : len(ref)-1]
			from := subject
			if base, short, has := strings.Cut(name, "."); has {
				from, name = base, short
			}
			inner, found := known[from+"."+name]
			if !found || !ok {
				ok = false
				return ref
			}
			inner, found = whole(from, inner, depth+1)
			ok = ok && found
			return inner
		})
		return pattern, ok
	}
	about := map[string]string{}
	for _, subject := range subjects {
		about[subject.named] = subject.about
	}
	taken := map[string]bool{}
	for _, name := range recognized {
		taken[name] = true
	}
	var out []regexlib.Entry
	for _, d := range defs {
		pattern, ok := whole(d.subject, d.pattern, 0)
		if !ok || !taken[d.name] {
			continue
		}
		out = append(out, regexlib.Entry{
			Title: titled(strings.Replace(d.name, "Regex", "", 1)), Pattern: "(?i)" + pattern,
			Description: d.name + " of Recognizers-Text, for " + about[d.subject] + ".",
			Tags:        strings.Fields(about[d.subject]),
		})
	}
	return out, nil
}
