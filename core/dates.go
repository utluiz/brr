package core

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// DateLayout is a date format written with letters people recognise:
//
//	YYYY 2026   YY 26
//	MMMM December   MMM Dec   MM 12   M 12 (no leading zero)
//	DD 05   D 5
//	hh 09 (24-hour)   mm 07   ss 03
//
// Any other text stands for itself, and so does text between [ and ],
// whatever its letters: [Date] YYYY. The same layout formats a date and
// finds one inside a name.
type DateLayout struct {
	parts []layoutPart
	re    *regexp.Regexp
	// digitFirst and digitLast say that the layout begins or ends with a
	// number. There a date must not be cut out of a longer number.
	digitFirst, digitLast bool
}

type layoutPart struct {
	code string // one of layoutCodes, or "" for literal text
	text string
}

// layoutCodes are tried longest first.
var layoutCodes = []string{"YYYY", "MMMM", "MMM", "YY", "MM", "DD", "hh", "mm", "ss", "M", "D"}

// layoutField says which part of a date each code stands for.
var layoutField = map[string]string{"YYYY": "year", "YY": "year", "MMMM": "month", "MMM": "month", "MM": "month", "M": "month",
	"DD": "day", "D": "day", "hh": "hour", "mm": "minute", "ss": "second"}

var monthNames = []string{"January", "February", "March", "April", "May", "June",
	"July", "August", "September", "October", "November", "December"}

// ParseDateLayout reads a layout such as "YYYY-MM-DD".
func ParseDateLayout(format string) (*DateLayout, error) {
	// The date goes into a name, or is looked for in one. These two are the
	// characters that the check of a new name refuses on every system.
	switch {
	case format == "":
		return nil, because(Message{"reason.date_format.empty", "the date format is empty", "Why a date format cannot be used: nothing is written in it."})
	case strings.Contains(format, "/"):
		return nil, because(Message{"reason.date_format.slash", "the date format has a slash, which a name cannot contain", "Why a date format cannot be used: it holds a slash (/), and the date goes into a file's name."})
	case strings.Contains(format, "\x00"):
		return nil, because(Message{"reason.date_format.nul", "the date format has the NUL character, which a name cannot contain", "Why a date format cannot be used: it holds the character with code zero, called NUL."})
	}
	l := &DateLayout{}
	var lit strings.Builder
	flush := func() {
		if lit.Len() > 0 {
			l.parts = append(l.parts, layoutPart{text: lit.String()})
			lit.Reset()
		}
	}
	seen := map[string]bool{}
	for i := 0; i < len(format); {
		if format[i] == '[' {
			end := strings.IndexByte(format[i:], ']')
			if end < 0 {
				return nil, because(Message{"reason.date_format.bracket", "the [ in the date format has no closing ]", "Why a date format cannot be used: square brackets hold text that is written as it is, and one is not closed."})
			}
			lit.WriteString(format[i+1 : i+end])
			i += end + 1
			continue
		}
		matched := false
		for _, code := range layoutCodes {
			if strings.HasPrefix(format[i:], code) {
				kind := layoutField[code]
				if seen[kind] {
					return nil, because(Message{"reason.date_format.repeat", "the date format uses {code} more than once", "Why a date format cannot be used; {code} is the letters of a part of the date, such as YYYY."}, "code", code)
				}
				seen[kind] = true
				flush()
				l.parts = append(l.parts, layoutPart{code: code})
				i += len(code)
				matched = true
				break
			}
		}
		if !matched {
			lit.WriteByte(format[i])
			i++
		}
	}
	flush()
	if len(seen) == 0 {
		return nil, because(Message{"reason.date_format.no_parts", "the date format has no date parts such as YYYY, MM or DD", "Why a date format cannot be used: it names no part of a date; YYYY, MM and DD are letters a format is written with, kept as they are."})
	}
	var b strings.Builder
	for _, p := range l.parts {
		switch p.code {
		case "":
			b.WriteString(regexp.QuoteMeta(p.text))
		case "YYYY":
			b.WriteString(`(\d{4})`)
		case "YY", "MM", "DD", "hh", "mm", "ss":
			b.WriteString(`(\d{2})`)
		case "M", "D":
			b.WriteString(`(\d{1,2})`)
		case "MMMM":
			b.WriteString(`(?i:(` + strings.Join(monthNames, "|") + `))`)
		case "MMM":
			short := make([]string, 12)
			for i, m := range monthNames {
				short[i] = m[:3]
			}
			b.WriteString(`(?i:(` + strings.Join(short, "|") + `))`)
		}
	}
	if len(l.parts) == 0 { // "[]" alone
		return nil, because(Message{"reason.date_format.empty", "the date format is empty", "Why a date format cannot be used: nothing is written in it."})
	}
	l.re = regexp.MustCompile(b.String())
	first, last := l.parts[0], l.parts[len(l.parts)-1]
	l.digitFirst = first.digits() || first.text != "" && isDigit(first.text[0])
	l.digitLast = last.digits() || last.text != "" && isDigit(last.text[len(last.text)-1])
	return l, nil
}

// digits reports whether the part is a code that is written in digits.
func (p layoutPart) digits() bool {
	return p.code != "" && p.code != "MMMM" && p.code != "MMM"
}

// has reports whether the layout holds a part of the date, such as "year".
func (l *DateLayout) has(field string) bool {
	for _, p := range l.parts {
		if layoutField[p.code] == field {
			return true
		}
	}
	return false
}

// datePart names a part of a date inside a sentence.
var datePart = map[string]*Phrase{
	"year":  because(Message{"reason.date_part.year", "year", "A part of a date, named inside a sentence, as in: DD-MM has no year, which to asks for."}),
	"month": because(Message{"reason.date_part.month", "month", "A part of a date, named inside a sentence, as in: YYYY has no month, which to asks for."}),
	"day":   because(Message{"reason.date_part.day", "day", "A part of a date, named inside a sentence, as in: YYYY-MM has no day, which to asks for."}),
}

// lacks lists the year, month and day that the layout to writes and this
// one does not read. A date read with this layout has no value for them:
// the year would be written as 0001.
func (l *DateLayout) lacks(to *DateLayout) []string {
	var out []string
	for _, field := range []string{"year", "month", "day"} {
		if to != nil && to.has(field) && !l.has(field) {
			out = append(out, field)
		}
	}
	return out
}

// Format writes a date in the layout.
func (l *DateLayout) Format(t time.Time) string {
	var b strings.Builder
	for _, p := range l.parts {
		switch p.code {
		case "":
			b.WriteString(p.text)
		case "YYYY":
			fmt.Fprintf(&b, "%04d", t.Year())
		case "YY":
			fmt.Fprintf(&b, "%02d", t.Year()%100)
		case "MMMM":
			b.WriteString(monthNames[t.Month()-1])
		case "MMM":
			b.WriteString(monthNames[t.Month()-1][:3])
		case "MM":
			fmt.Fprintf(&b, "%02d", int(t.Month()))
		case "M":
			b.WriteString(strconv.Itoa(int(t.Month())))
		case "DD":
			fmt.Fprintf(&b, "%02d", t.Day())
		case "D":
			b.WriteString(strconv.Itoa(t.Day()))
		case "hh":
			fmt.Fprintf(&b, "%02d", t.Hour())
		case "mm":
			fmt.Fprintf(&b, "%02d", t.Minute())
		case "ss":
			fmt.Fprintf(&b, "%02d", t.Second())
		}
	}
	return b.String()
}

// Find locates the first real date written in the layout inside text. It
// returns the date and the byte range it occupies. Digits that only look
// like a date, such as month 13, are skipped, and so is a date cut out of
// a longer number: 15.03.20 is not a date in 15.03.2024. A two-digit year
// below 70 is 20xx, otherwise 19xx.
func (l *DateLayout) Find(text string) (t time.Time, start, end int, ok bool) {
	for from := 0; from < len(text); {
		loc := l.re.FindStringSubmatchIndex(text[from:])
		if loc == nil {
			break
		}
		for i := range loc {
			loc[i] += from
		}
		start, end = loc[0], loc[1]
		if date, found := l.read(text, loc); found && !l.inNumber(text, start, end) {
			return date, start, end, true
		}
		// Look again one character on, not after what was refused: a real
		// date may begin inside it.
		_, size := utf8.DecodeRuneInString(text[start:])
		from = start + size
	}
	return time.Time{}, 0, 0, false
}

// inNumber reports whether what was found is a piece of a longer number:
// the layout begins or ends with digits, and another digit follows on.
func (l *DateLayout) inNumber(text string, start, end int) bool {
	return l.digitFirst && start > 0 && isDigit(text[start-1]) ||
		l.digitLast && end < len(text) && isDigit(text[end])
}

// read turns one match of the layout into a date. It refuses what is not
// a date, such as 31 February.
func (l *DateLayout) read(text string, loc []int) (time.Time, bool) {
	year, month, day, hour, minute, second := 1, 1, 1, 0, 0, 0
	group := 1
	for _, p := range l.parts {
		if p.code == "" {
			continue
		}
		value := text[loc[2*group]:loc[2*group+1]]
		group++
		n, _ := strconv.Atoi(value)
		switch p.code {
		case "YYYY":
			year = n
		case "YY":
			year = 1900 + n
			if n < 70 {
				year = 2000 + n
			}
		case "MM", "M":
			month = n
		case "MMMM", "MMM":
			month = 0
			for i, name := range monthNames {
				if strings.EqualFold(value, name) || strings.EqualFold(value, name[:3]) {
					month = i + 1
				}
			}
		case "DD", "D":
			day = n
		case "hh":
			hour = n
		case "mm":
			minute = n
		case "ss":
			second = n
		}
	}
	if month < 1 || month > 12 || day < 1 || hour > 23 || minute > 59 || second > 59 {
		return time.Time{}, false
	}
	date := time.Date(year, time.Month(month), day, hour, minute, second, 0, time.UTC)
	return date, date.Day() == day // 31 February rolls over and is refused
}

// DateShift moves a date by calendar amounts. It is written as one or
// more signed steps: "+1d", "-2h 30m", "+1y -1mo". Units: y, mo, w, d,
// h, m, s. Years and months are added first, then the rest.
type DateShift struct {
	years, months, days int
	duration            time.Duration
}

var shiftStep = regexp.MustCompile(`^([+-]?)(\d+)(y|mo|w|d|h|m|s)$`)

// ParseDateShift reads a shift; the empty text is no shift.
func ParseDateShift(text string) (DateShift, error) {
	var s DateShift
	sign := 1
	for _, word := range strings.Fields(text) {
		m := shiftStep.FindStringSubmatch(word)
		if m == nil {
			return s, because(Message{"reason.date_shift.shape", "a shift looks like +1d, -2h or +1y 6mo (units: y, mo, w, d, h, m, s)", "Why the amount to move a date by cannot be read; the examples and the letters of the units are written as they are."})
		}
		switch m[1] {
		case "+":
			sign = 1
		case "-":
			sign = -1
		}
		n, err := strconv.Atoi(m[2])
		if err != nil || n > 1000000 {
			return s, because(Message{"reason.date_shift.too_much", "a shift cannot be more than 1000000 of its unit", "Why the amount to move a date by cannot be used: its number is too large."})
		}
		n *= sign
		switch m[3] {
		case "y":
			s.years += n
		case "mo":
			s.months += n
		case "w":
			s.days += 7 * n
		case "d":
			s.days += n
		case "h":
			s.duration += time.Duration(n) * time.Hour
		case "m":
			s.duration += time.Duration(n) * time.Minute
		case "s":
			s.duration += time.Duration(n) * time.Second
		}
	}
	return s, nil
}

// Apply returns the shifted date. A month later than 31 January is the
// last day of February, not 3 March, and a year later than 29 February is
// 28 February.
func (s DateShift) Apply(t time.Time) time.Time {
	moved := t.AddDate(s.years, s.months, 0)
	if moved.Day() != t.Day() {
		// The month has no such day and the date ran into the next one: go
		// back to the last day of the month that was meant.
		moved = moved.AddDate(0, 0, -moved.Day())
	}
	return moved.AddDate(0, 0, s.days).Add(s.duration)
}
