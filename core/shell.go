package core

import (
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// Shell is a command-line dialect, for commands that are copied and pasted.
type Shell string

const (
	Sh         Shell = "sh"         // sh, bash, zsh
	PowerShell Shell = "powershell" // Windows PowerShell and pwsh
)

// DefaultShell is the shell most people use on this system.
func DefaultShell() Shell {
	if runtime.GOOS == "windows" {
		return PowerShell
	}
	return Sh
}

// ProgramName is the command's name in exported command lines.
const ProgramName = "brr"

// ToCommandLine writes a chain as a command that can be pasted into a
// shell. It holds the actions only, never file names.
func ToCommandLine(p *Protocol, sh Shell) string {
	words := []string{ProgramName}
	for _, arg := range ToArgs(p) {
		words = append(words, quoteArg(arg, sh))
	}
	return strings.Join(words, " ")
}

// FromCommandLine reads the chain out of a pasted command. The program
// name, run options and file names are ignored. Comments are dropped, and
// a text that holds more than the one command is refused.
func FromCommandLine(text string, sh Shell) (*Protocol, Origins, []Problem) {
	words, err := splitCommand(text, sh)
	if err != nil {
		return &Protocol{Version: Version}, Origins{}, []Problem{problem("command.syntax", "",
			Message{"problem.command.syntax", "{error}", "Pasted command that cannot be read; {error} is the whole sentence that says why."},
			"error", capital{err})}
	}
	if len(words) > 0 && !strings.HasPrefix(words[0], "-") {
		words = words[1:] // the program name
	}
	p, origins, ps := FromArgs(words)
	for path, origin := range origins {
		origin.Arg++ // count the program name, so positions match the text
		origins[path] = origin
	}
	return p, origins, ps
}

var (
	// A leading = is left out: zsh expands =word to the path of a command.
	plainSh         = regexp.MustCompile(`^[A-Za-z0-9_@%+:,./-][A-Za-z0-9_@%+=:,./-]*$`)
	plainPowerShell = regexp.MustCompile(`^(--?[A-Za-z0-9-]+(=[A-Za-z0-9]+)?|[A-Za-z0-9_]+)$`)
)

func quoteArg(arg string, sh Shell) string {
	if sh == PowerShell {
		if plainPowerShell.MatchString(arg) {
			return arg
		}
		return "'" + strings.ReplaceAll(arg, "'", "''") + "'"
	}
	if plainSh.MatchString(arg) {
		return arg
	}
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

// splitCommand undoes shell quoting. Variables and other expansions are
// left as they are written. What joins commands or redirects them (; | &
// < >) is refused outside quotes: the rest would be read as file names.
func splitCommand(text string, sh Shell) ([]string, error) {
	escape := byte('\\')
	if sh == PowerShell {
		escape = '`'
	}
	var (
		words   []string
		word    strings.Builder
		inWord  bool
		quote   byte // 0, ' or "
		flushed = func() {
			if inWord {
				words = append(words, word.String())
				word.Reset()
				inWord = false
			}
		}
	)
	for i := 0; i < len(text); i++ {
		c := text[i]
		switch {
		case quote == '\'':
			switch {
			case c != '\'':
				word.WriteByte(c)
			case sh == PowerShell && i+1 < len(text) && text[i+1] == '\'':
				word.WriteByte('\'') // '' is a quote inside single quotes
				i++
			default:
				quote = 0
			}
		case quote == '"':
			switch {
			case c == '"' && sh == PowerShell && i+1 < len(text) && text[i+1] == '"':
				word.WriteByte('"')
				i++
			case c == '"':
				quote = 0
			case c == escape && i+1 < len(text):
				next := text[i+1]
				switch {
				case next == '\n':
					// a line continuation
				case sh == PowerShell:
					word.WriteString(powerShellEscape(next))
				case strings.IndexByte("\"\\$`", next) >= 0:
					word.WriteByte(next)
				default:
					word.WriteByte(c)
					word.WriteByte(next)
				}
				i++
			default:
				word.WriteByte(c)
			}
		case c == '\'' || c == '"':
			quote = c
			inWord = true
		case c == '$' && sh == Sh && i+1 < len(text) && text[i+1] == '\'':
			// $'…' is the quote of bash and zsh that reads \n, \t and the like.
			end := ansiQuote(text, i+2, &word)
			if end < 0 {
				return nil, because(Message{"reason.command.quote", "a quote is not closed", "Why a pasted command cannot be read: a quotation mark that opens a value has no closing one."})
			}
			i = end
			inWord = true
		case c == escape && i+1 < len(text):
			next := text[i+1]
			i++
			if next == '\n' || (next == '\r' && i+1 < len(text) && text[i+1] == '\n') {
				if next == '\r' {
					i++
				}
				continue // a line continuation
			}
			if sh == PowerShell {
				word.WriteString(powerShellEscape(next))
			} else {
				word.WriteByte(next)
			}
			inWord = true
		case c == ' ' || c == '\t' || c == '\n' || c == '\r':
			flushed()
		case c == '#' && !inWord:
			// A comment runs to the end of its line.
			for i+1 < len(text) && text[i+1] != '\n' {
				i++
			}
		case c == '&' && sh == PowerShell && !inWord && len(words) == 0:
			// PowerShell's call operator, before a program whose path is in quotes.
		case strings.IndexByte(";|&<>", c) >= 0:
			return nil, because(Message{"reason.command.several", "only one {program} command can be read: put {sign} in quotes if it is part of a value", "Why a pasted command cannot be read: it holds a sign that ends a command, such as ; or |; {program} is the app's name, {sign} that sign between quotes."}, "program", ProgramName, "sign", strconv.Quote(string(c)))
		default:
			word.WriteByte(c)
			inWord = true
		}
	}
	if quote != 0 {
		return nil, because(Message{"reason.command.quote", "a quote is not closed", "Why a pasted command cannot be read: a quotation mark that opens a value has no closing one."})
	}
	flushed()
	return words, nil
}

// ansiQuote reads the inside of $'…' from text[i:] into word, with its
// escapes. It returns the place of the closing quote, or -1 if there is
// none. An escape it does not know stays as written, as in bash.
func ansiQuote(text string, i int, word *strings.Builder) int {
	for ; i < len(text); i++ {
		c := text[i]
		if c == '\'' {
			return i
		}
		if c != '\\' || i+1 >= len(text) {
			word.WriteByte(c)
			continue
		}
		i++
		e := text[i]
		if plain, ok := ansiEscapes[e]; ok {
			word.WriteByte(plain)
			continue
		}
		switch e {
		case '0', '1', '2', '3', '4', '5', '6', '7': // \101 is A
			value, n := digits(text[i:], 8, 3)
			word.WriteByte(byte(value))
			i += n - 1
		case 'x', 'u', 'U': // \x41, \u00e9 and \U0001F44D
			value, n := digits(text[i+1:], 16, map[byte]int{'x': 2, 'u': 4, 'U': 8}[e])
			switch {
			case n == 0:
				word.WriteByte('\\')
				word.WriteByte(e)
			case e == 'x':
				word.WriteByte(byte(value))
			default:
				word.WriteRune(value)
			}
			i += n
		default:
			word.WriteByte('\\')
			word.WriteByte(e)
		}
	}
	return -1
}

// ansiEscapes are the one-letter escapes of $'…'.
var ansiEscapes = map[byte]byte{
	'n': '\n', 't': '\t', 'r': '\r', 'a': '\a', 'b': '\b', 'f': '\f', 'v': '\v', 'e': 0x1b, 'E': 0x1b,
	'\\': '\\', '\'': '\'', '"': '"', '?': '?',
}

// digits reads at most limit digits of the base from the start of text.
// It returns their value and how many there were.
func digits(text string, base, limit int) (value rune, n int) {
	for n < len(text) && n < limit {
		digit, err := strconv.ParseUint(text[n:n+1], base, 8)
		if err != nil {
			break
		}
		value = value*rune(base) + rune(digit)
		n++
	}
	return value, n
}

func powerShellEscape(c byte) string {
	switch c {
	case 'n':
		return "\n"
	case 't':
		return "\t"
	case 'r':
		return "\r"
	case '0':
		return "\x00"
	}
	return string(c)
}
