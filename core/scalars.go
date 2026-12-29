package core

import (
	"strconv"
)

// Occurrence picks which matches an action touches: all of them, or the nth
// counted from the start (positive) or from the end (negative).
type Occurrence struct{ n int }

var (
	OccurrenceAll   = Occurrence{0}
	OccurrenceFirst = Occurrence{1}
	OccurrenceLast  = Occurrence{-1}
)

// Nth returns the occurrence counted from the start, or from the end when
// n is negative. Nth(0) is every occurrence.
func Nth(n int) Occurrence { return Occurrence{n} }

func (o Occurrence) MarshalText() ([]byte, error) {
	switch o.n {
	case 0:
		return []byte("all"), nil
	case 1:
		return []byte("first"), nil
	case -1:
		return []byte("last"), nil
	}
	return []byte(strconv.Itoa(o.n)), nil
}

func (o *Occurrence) UnmarshalText(text []byte) error {
	switch s := string(text); s {
	case "all":
		o.n = 0
	case "first":
		o.n = 1
	case "last":
		o.n = -1
	default:
		n, err := strconv.Atoi(s)
		if err != nil || n == 0 {
			return because(Message{"reason.value.occurrence", "must be all, first, last or a number other than 0", "What a value that picks among matches must be, after the name of its field; all, first and last are words a config file writes, kept in English."})
		}
		o.n = n
	}
	return nil
}

func (Occurrence) schema() omap {
	return omap{{"oneOf", []any{
		omap{{"enum", []any{"all", "first", "last"}}},
		omap{{"type", "integer"}, {"not", omap{{"const", 0}}}},
	}}}
}

// pick returns the indexes, out of count matches, that the occurrence selects.
func (o Occurrence) pick(count int) (from, to int) {
	switch {
	case o.n == 0:
		return 0, count
	case o.n > 0 && o.n <= count:
		return o.n - 1, o.n
	case o.n < 0 && o.n >= -count:
		return count + o.n, count + o.n + 1
	}
	return 0, 0
}

// Position is a place in a text: the start, the end, or a count of visible
// characters from the start (positive) or from the end (negative).
type Position struct {
	n   int
	end bool
}

var (
	PositionStart = Position{}
	PositionEnd   = Position{end: true}
)

// At returns the position n characters in; negative counts from the end.
func At(n int) Position { return Position{n: n} }

func (p Position) MarshalText() ([]byte, error) {
	switch {
	case p.end:
		return []byte("end"), nil
	case p.n == 0:
		return []byte("start"), nil
	}
	return []byte(strconv.Itoa(p.n)), nil
}

func (p *Position) UnmarshalText(text []byte) error {
	switch s := string(text); s {
	case "start":
		*p = Position{}
	case "end":
		*p = Position{end: true}
	default:
		n, err := strconv.Atoi(s)
		if err != nil {
			return because(Message{"reason.value.position", "must be start, end or a number", "What a value that names a place in a name must be, after the name of its field; start and end are words a config file writes, kept in English."})
		}
		*p = Position{n: n}
	}
	return nil
}

func (Position) schema() omap {
	return omap{{"oneOf", []any{
		omap{{"enum", []any{"start", "end"}}},
		omap{{"type", "integer"}},
	}}}
}

// resolve turns the position into an index between 0 and length.
func (p Position) resolve(length int) int {
	if p.end {
		return length
	}
	return clampIndex(p.n, length)
}

// clampIndex resolves an index that may count from the end.
func clampIndex(n, length int) int {
	if n < 0 {
		n += length
	}
	return min(max(n, 0), length)
}

// Digits is how many digits a number is written with: a fixed count, or
// "auto" for as many as the largest number of the run needs. 0 means no
// padding.
type Digits struct {
	n    int
	auto bool
}

// DigitsAuto fits the width to the whole list.
var DigitsAuto = Digits{auto: true}

// FixedDigits pads to n digits.
func FixedDigits(n int) Digits { return Digits{n: n} }

func (d Digits) MarshalText() ([]byte, error) {
	if d.auto {
		return []byte("auto"), nil
	}
	return []byte(strconv.Itoa(d.n)), nil
}

func (d *Digits) UnmarshalText(text []byte) error {
	if string(text) == "auto" {
		*d = Digits{auto: true}
		return nil
	}
	n, err := strconv.Atoi(string(text))
	if err != nil || n < 0 || n > 30 {
		return because(Message{"reason.value.digits", "must be auto or a number from 0 to 30", "What a number of digits must be, after the name of its field; auto is a word a config file writes, kept in English."})
	}
	*d = Digits{n: n}
	return nil
}

func (Digits) schema() omap {
	return omap{{"oneOf", []any{
		omap{{"enum", []any{"auto"}}},
		omap{{"type", "integer"}, {"minimum", 0}, {"maximum", 30}},
	}}}
}
