package gui

import (
	"time"

	"brr/core"
)

// DateFormat is a way to write a date that the pages offer in a list. Any
// other format can still be typed.
type DateFormat struct {
	Format string `json:"format"`
	// Example is the sample date written this way.
	Example string `json:"example"`
	// Note says who writes dates this way, or why one would.
	Note string `json:"note,omitempty"`
}

// DateFormatGroup is a titled part of the list.
type DateFormatGroup struct {
	Title   string       `json:"title"`
	Formats []DateFormat `json:"formats"`
}

// dateGroup is a titled part of the list as the code writes it: its title
// and the notes of its formats are messages, said in the language of the
// session when the list is sent. A note that several formats have is
// written with the same id and the same words each time.
type dateGroup struct {
	title   Message
	formats []dateEntry
}

type dateEntry struct {
	format string
	note   Message // who writes dates this way, or why one would
}

// dateFormatList is the list: what English-speaking countries use first,
// other countries last. Names cannot hold "/" or ":", so the dates are
// written with "-" and "." where a letter would have those.
var dateFormatList = []dateGroup{
	{dateHeading("most_used", "Most used"), []dateEntry{
		{"YYYY-MM-DD", dateNote("international", "International; sorts by date")},
		{"MM-DD-YYYY", dateNote("us", "United States")},
		{"DD-MM-YYYY", dateNote("uk_au_in", "United Kingdom, Australia, India")},
		{"MMM D, YYYY", dateNote("us", "United States")},
		{"D MMM YYYY", dateNote("uk_au", "United Kingdom, Australia")},
		{format: "MMMM D, YYYY"},
		{format: "D MMMM YYYY"},
		{"YYYYMMDD", dateNote("sorts", "Sorts by date")},
	}},
	{dateHeading("short", "Short"), []dateEntry{
		{"M-D-YY", dateNote("us", "United States")},
		{"D-M-YY", dateNote("uk_au", "United Kingdom, Australia")},
		{"YYMMDD", dateNote("sorts", "Sorts by date")},
	}},
	{dateHeading("with_time", "With the time"), []dateEntry{
		{format: "YYYY-MM-DD hh.mm"},
		{format: "YYYY-MM-DD hh.mm.ss"},
		{"YYYYMMDD_hhmmss", dateNote("cameras", "As cameras and phones name files")},
		{"MM-DD-YYYY hh.mm", dateNote("us", "United States")},
		{"DD-MM-YYYY hh.mm", dateNote("uk_au", "United Kingdom, Australia")},
	}},
	{dateHeading("month_or_year", "Month or year only"), []dateEntry{
		{format: "YYYY-MM"},
		{format: "MMMM YYYY"},
		{format: "YYYY"},
	}},
	{dateHeading("other_countries", "Other countries"), []dateEntry{
		{"DD.MM.YYYY", dateNote("europe", "Germany, Russia, Turkey, much of Europe")},
		{"D.M.YYYY", dateNote("nordic", "Nordic countries, Czechia")},
		{"YYYY.MM.DD", dateNote("hu_kr", "Hungary, South Korea")},
		{"YYYY年M月D日", dateNote("cn_jp", "China, Japan")},
	}},
}

// sampleDate is the date of the examples, in a given year. Its day cannot
// be taken for a month, its month and its minutes show whether a format
// writes a leading zero, and its hour shows the 24-hour clock.
func sampleDate(year int) time.Time {
	return time.Date(year, time.March, 25, 14, 5, 9, 0, time.Local)
}

// dateFormats returns the list with an example of each format, written by
// the engine itself.
func dateFormats(sample time.Time) []DateFormatGroup {
	out := make([]DateFormatGroup, len(dateFormatList))
	for i, group := range dateFormatList {
		out[i] = DateFormatGroup{Title: phrase(group.title), Formats: make([]DateFormat, len(group.formats))}
		for j, entry := range group.formats {
			f := DateFormat{Format: entry.format, Note: phrase(entry.note)}
			if layout, err := core.ParseDateLayout(f.Format); err == nil {
				f.Example = layout.Format(sample)
			}
			out[i].Formats[j] = f
		}
	}
	return out
}
