package core

import (
	"testing"
	"time"
)

func TestDateLayout(t *testing.T) {
	date := time.Date(2026, 12, 5, 9, 7, 3, 0, time.UTC)
	for format, want := range map[string]string{
		"YYYY-MM-DD":         "2026-12-05",
		"YYYYMMDD_hhmmss":    "20261205_090703",
		"D MMMM YYYY":        "5 December 2026",
		"MMM D, YY":          "Dec 5, 26",
		"DD.MM.YYYY hh:mm":   "05.12.2026 09:07",
		"M.D.YYYY at hh h":   "12.5.2026 at 09 h",
		"photo YYYY (MM-DD)": "photo 2026 (12-05)",
	} {
		l, err := ParseDateLayout(format)
		if err != nil {
			t.Errorf("%s: %v", format, err)
			continue
		}
		if got := l.Format(date); got != want {
			t.Errorf("%s: got %q, want %q", format, got, want)
		}
		back, start, end, ok := l.Find("x " + want + " y")
		if !ok || start != 2 || end != 2+len(want) {
			t.Errorf("%s: Find gave %v %d-%d %v", format, back, start, end, ok)
			continue
		}
		if again := l.Format(back); again != want {
			t.Errorf("%s: parsed date formats as %q", format, again)
		}
	}
	for _, bad := range []string{"", "no date here", "YYYY-YYYY", "MM MMM"} {
		if _, err := ParseDateLayout(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}

// Text between [ and ] is taken as it is, in a date that is written and in
// one that is read.
func TestDateLayoutKeepsTextInBrackets(t *testing.T) {
	date := time.Date(2024, 3, 15, 13, 4, 5, 0, time.UTC)
	for format, want := range map[string]string{
		"[Date] YYYY":       "Date 2024",
		"[IMG_]YYYYMMDD":    "IMG_20240315",
		"YYYY[Y]MM[M]DD[D]": "2024Y03M15D",
		"D [de] MMMM":       "15 de March",
		"[[]YYYY]":          "[2024]",
		"[]YYYY[]":          "2024",
	} {
		l, err := ParseDateLayout(format)
		if err != nil {
			t.Errorf("%s: %v", format, err)
			continue
		}
		if got := l.Format(date); got != want {
			t.Errorf("%s: got %q, want %q", format, got, want)
		}
		back, start, end, ok := l.Find("x " + want + " y")
		if !ok || start != 2 || end != 2+len(want) || l.Format(back) != want {
			t.Errorf("%s: Find gave %v %d-%d %v", format, back, start, end, ok)
		}
	}
	for _, bad := range []string{"[Date", "YYYY [MM", "[YYYY]"} {
		if _, err := ParseDateLayout(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
	for _, c := range []struct{ chain, name, want string }{
		{`- {type: add_date, format: "[Date] YYYY", timezone: utc, separator: " "}`, "a.txt", "Date 2024 a.txt"},
		{`- {type: reformat_date, from: "[IMG_]YYYYMMDD", to: "[Date] YYYY-MM-DD"}`, "IMG_20240315.jpg", "Date 2024-03-15.jpg"},
		{`- {type: template, text: "{date:[Year] YYYY}"}`, "a.txt", "Year 2024.txt"},
	} {
		if got := chainOut(c.chain, c.name); got != c.want {
			t.Errorf("%s\n   got: %q\n  want: %q", c.chain, got, c.want)
		}
	}
}

// A character that no name can hold is refused when the chain is checked,
// not on every file.
func TestDateLayoutRefusesWhatNoNameCanHold(t *testing.T) {
	for _, bad := range []string{"M/D/YYYY", "YYYY[/]MM", "[a/b] YYYY", "YYYY\x00MM"} {
		if _, err := ParseDateLayout(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
	for chain, want := range map[string]string{
		`- {type: add_date, format: "DD/MM/YYYY"}`:                  "COMPILE field.format@/actions/0/format",
		`- {type: add_date, format: "YYYY[ a/b ]MM"}`:               "COMPILE field.format@/actions/0/format",
		`- {type: reformat_date, to: "DD/MM/YYYY"}`:                 "COMPILE date.format@/actions/0/to",
		`- {type: reformat_date, to: YYYY-MM-DD, from: "M/D/YYYY"}`: "COMPILE date.format@/actions/0/from",
		`- {type: template, text: "{date:YYYY/MM}"}`:                "COMPILE token.option@/actions/0/text",
	} {
		if got := chainOut(chain, "2024-03-15.txt"); got != want {
			t.Errorf("%s\n   got: %q\n  want: %q", chain, got, want)
		}
	}
}

func TestDateFindSkipsWhatIsNotADate(t *testing.T) {
	l, _ := ParseDateLayout("YYYY-MM-DD")
	date, start, _, ok := l.Find("9999-99-99 2026-02-31 2026-02-28")
	if !ok || start != 22 || date.Day() != 28 {
		t.Errorf("got %v at %d, %v", date, start, ok)
	}
	if _, _, _, ok := l.Find("nothing 1234"); ok {
		t.Error("found a date where there is none")
	}
	short, _ := ParseDateLayout("DD-MM-YY")
	if date, _, _, _ := short.Find("01-02-69 01-02-70"); date.Year() != 2069 {
		t.Errorf("two-digit year: %d", date.Year())
	}
}

// Where a format begins or ends with a number, the date must not touch
// another digit there: it would be a piece of a longer number.
func TestDateFindSkipsAPieceOfALongerNumber(t *testing.T) {
	for _, c := range []struct {
		format, text string
		start        int // where the date is found, or -1
	}{
		{"DD.MM.YY", "15.03.2024", -1},
		{"DD.MM.YY", "15.03.24", 0},
		{"DD.MM.YYYY", "115.03.2024", -1},
		{"YYYYMMDD", "IMG_20240315123456", -1},
		{"YYYYMMDD", "IMG_20240315_123456", 4},
		{"YYYY-MM-DD", "12024-03-15", -1},
		{"YYYY-M-D", "2024-3-155 2024-3-15", 11},
		{"D.M.YYYY", "115.3.2024", -1},
		{"[20]YY-MM-DD", "12024-03-15", -1},
		{"YY-MM-DD[1]", "24-03-1512", -1},
		// A date that begins inside what was refused is still found.
		{"DD-MM-YY", "2024-03-15-04-25", 8},
		{"YYYY-MM-DD", "日本2026-13-45é2026-03-05", 18},
		// Letters at the edge of the format may touch a digit.
		{"MMM YYYY", "9Mar 2024", 1},
		{"YYYY MMM", "2024 Mar9", 0},
		{"[v]D.M.YYYY", "3v1.2.2024", 1},
	} {
		l, err := ParseDateLayout(c.format)
		if err != nil {
			t.Errorf("%s: %v", c.format, err)
			continue
		}
		_, start, _, ok := l.Find(c.text)
		if !ok {
			start = -1
		}
		if start != c.start {
			t.Errorf("%s in %q: found at %d, want %d", c.format, c.text, start, c.start)
		}
	}
	if got := chainOut(`- {type: reformat_date, from: "DD.MM.YY", to: "YYYY-MM-DD"}`, "15.03.2024.txt", "15.03.24.txt"); got != "15.03.2024.txt | 2024-03-15.txt" {
		t.Errorf("got %q, want 15.03.2024.txt | 2024-03-15.txt", got)
	}
}

// A format that is read must give every year, month and day that the
// format written asks for.
func TestReformatDateNeedsThePartsItWrites(t *testing.T) {
	for _, c := range []struct{ chain, name, want string }{
		{`- {type: reformat_date, from: "MM-DD", to: "YYYY"}`, "03-15.txt", "COMPILE date.missing@/actions/0/from"},
		{`- {type: reformat_date, from: "YYYY-MM-DD; MM-DD; YYYY", to: "DD.MM.YYYY"}`, "2024-03-15.txt", "COMPILE date.missing@/actions/0/from date.missing@/actions/0/from"},
		{`- {type: reformat_date, from: "hh.mm.ss", to: "D MMM"}`, "13.04.05.txt", "COMPILE date.missing@/actions/0/from"},
		{`- {type: reformat_date, from: "MM-DD", to: "DD.MM"}`, "03-15.txt", "15.03.txt"},
		{`- {type: reformat_date, from: "D MMM YY", to: "YYYY-MM-DD"}`, "15 Mar 24.txt", "2024-03-15.txt"},
		{`- {type: reformat_date, to: "YYYY-MM-DD hh.mm"}`, "2024-03-15.txt", "2024-03-15 00.00.txt"},
	} {
		if got := chainOut(c.chain, c.name); got != c.want {
			t.Errorf("%s\n   got: %q\n  want: %q", c.chain, got, c.want)
		}
	}
	_, ps := Compile(mustLoad(t, actions(`  - {type: reformat_date, from: "hh.mm", to: "D MMM YYYY"}`)))
	if len(ps) != 1 || ps[0].Message != "hh.mm has no year or month or day, which to asks for" {
		t.Errorf("got %v", ps)
	}
}

func TestDateShift(t *testing.T) {
	base := time.Date(2026, 1, 31, 23, 30, 0, 0, time.UTC)
	for text, want := range map[string]string{
		"":          "2026-01-31 23:30",
		"+1d":       "2026-02-01 23:30",
		"-1d":       "2026-01-30 23:30",
		"+1h":       "2026-02-01 00:30",
		"-2h 30m":   "2026-01-31 21:00",
		"+1y -1mo":  "2026-12-31 23:30",
		"+1w":       "2026-02-07 23:30",
		"1d":        "2026-02-01 23:30",
		"-1y 2d 3s": "2025-01-29 23:29",
	} {
		shift, err := ParseDateShift(text)
		if err != nil {
			t.Errorf("%q: %v", text, err)
			continue
		}
		if got := shift.Apply(base).Format("2006-01-02 15:04"); got != want {
			t.Errorf("%q: got %s, want %s", text, got, want)
		}
	}
	for _, bad := range []string{"tomorrow", "+1", "1 d", "+1x"} {
		if _, err := ParseDateShift(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}

// A shift by months or years stops at the last day of the month when the
// month it lands in has no such day.
func TestDateShiftStopsAtTheEndOfTheMonth(t *testing.T) {
	for _, c := range []struct{ from, shift, want string }{
		{"2026-01-31 23:30", "+1mo", "2026-02-28 23:30"},
		{"2024-01-31 23:30", "+1mo", "2024-02-29 23:30"},
		{"2026-03-31 08:00", "-1mo", "2026-02-28 08:00"},
		{"2026-05-31 08:00", "+1mo", "2026-06-30 08:00"},
		{"2026-01-30 08:00", "+13mo", "2027-02-28 08:00"},
		{"2024-02-29 08:00", "+1y", "2025-02-28 08:00"},
		{"2024-02-29 08:00", "-1y", "2023-02-28 08:00"},
		{"2024-02-29 08:00", "+4y", "2028-02-29 08:00"},
		{"2024-01-31 08:00", "+1y 1mo", "2025-02-28 08:00"},
		// Days and hours are added after the months.
		{"2026-01-31 23:30", "+1mo 1d", "2026-03-01 23:30"},
		{"2026-01-31 23:30", "+1mo 1h", "2026-03-01 00:30"},
		// A day that the month has is kept.
		{"2026-01-28 08:00", "+1mo", "2026-02-28 08:00"},
		{"2026-01-31 08:00", "+2mo", "2026-03-31 08:00"},
	} {
		from, err := time.Parse("2006-01-02 15:04", c.from)
		if err != nil {
			t.Fatal(err)
		}
		shift, err := ParseDateShift(c.shift)
		if err != nil {
			t.Errorf("%q: %v", c.shift, err)
			continue
		}
		if got := shift.Apply(from).Format("2006-01-02 15:04"); got != c.want {
			t.Errorf("%s %s: got %s, want %s", c.from, c.shift, got, c.want)
		}
	}
	if got := chainOut(`- {type: reformat_date, to: YYYY-MM-DD, shift: "+1mo"}`, "2026-01-31.txt"); got != "2026-02-28.txt" {
		t.Errorf("got %q, want 2026-02-28.txt", got)
	}
}

func TestADateFormatOfEmptyBrackets(t *testing.T) {
	if _, err := ParseDateLayout("[]"); err == nil {
		t.Error("[] was taken as a date format")
	}
}
