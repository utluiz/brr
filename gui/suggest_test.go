package gui

import (
	"net/http"
	"strings"
	"testing"

	"brr/core"
)

func entries(names ...string) []core.FileEntry {
	out := make([]core.FileEntry, len(names))
	for i, name := range names {
		out[i] = core.FileEntry{Dir: "/d", Name: strings.TrimSuffix(name, "/"), IsDir: strings.HasSuffix(name, "/")}
	}
	return out
}

// told lists the suggestions for some names: each label with its example.
func told(names ...string) string {
	var out []string
	for _, s := range suggest(entries(names...), core.NameRules{}) {
		out = append(out, s.Label+": "+s.Example)
	}
	return strings.Join(out, " | ")
}

func TestSuggestions(t *testing.T) {
	for _, c := range []struct {
		what  string
		names []string
		want  string
	}{
		{"a start that all share stops before the number", []string{"IMG_0001.jpg", "IMG_0002.jpg", "IMG_0010.jpg"},
			"Remove “IMG_” from the start: IMG_0001.jpg → 0001.jpg"},
		{"an end that all share, and an extension in capitals", []string{"a_final.txt", "b_final.TXT"},
			"Remove “_final” from the end: a_final.txt → a.txt | Extensions in lower case: b_final.TXT → b_final.txt"},
		{"a start is not cut inside a word", []string{"holiday photo.jpg", "holiday pic.jpg"},
			"Remove “holiday ” from the start: holiday photo.jpg → photo.jpg"},
		{"numbers of uneven length", []string{"photo 7.jpg", "photo 12.jpg", "photo 103.jpg"},
			"Remove “photo ” from the start: photo 7.jpg → 7.jpg | Numbers with 3 digits: photo 7.jpg → photo 007.jpg"},
		{"the last number, when the first is even", []string{"s01e1.mkv", "s01e12.mkv"},
			"Remove “s01e” from the start: s01e1.mkv → 1.mkv | Numbers with 2 digits: s01e1.mkv → s01e01.mkv"},
		{"names that differ by more than digits get no padding", []string{"report_2026-03-25.pdf", "img_0001.jpg"}, ""},
		{"a date written another way", []string{"scan 25.03.2026.pdf"}, "Dates as YYYY-MM-DD: scan 25.03.2026.pdf → scan 2026-03-25.pdf"},
		{"some names with capitals, some without", []string{"Notes.txt", "readme.txt"}, "Names in lower case: Notes.txt → notes.txt"},
		{"spaces to tidy and web codes", []string{"a  b .txt", "song%20title.mp3"},
			"Tidy up spaces: a  b .txt → a b.txt | %20 and the like as characters: song%20title.mp3 → song title.mp3"},
		{"a step that would give two items one name is not offered", []string{"a.txt", "a.TXT"}, ""}, // one name on every system, whatever it makes of capitals
		{"one name shares nothing", []string{"IMG_0001.jpg"}, ""},
		{"tidy names get nothing", []string{"alpha.txt", "beta.txt", "folder/"}, ""},
	} {
		if got := told(c.names...); got != c.want {
			t.Errorf("%s:\n got  %s\n want %s", c.what, got, c.want)
		}
	}
}

// A text with braces is written so that the step takes it as it is.
func TestSuggestedTextIsLiteral(t *testing.T) {
	got := suggest(entries("{x} one.txt", "{x} two.txt"), core.NameRules{})
	if len(got) != 1 || got[0].Step["text"] != "{{x}} " || got[0].Example != "{x} one.txt → one.txt" {
		t.Errorf("suggestions %+v", got)
	}
}

// A mode that shows steps gets the suggestions with the new names: for the
// selected items, as the chain leaves them. One that was taken goes away.
func TestSuggestionsComeWithThePreview(t *testing.T) {
	_, server, _, _ := session(t, "IMG_1.JPG", "IMG_2.JPG", "notes.txt")
	labels := func(p Preview) string {
		var out []string
		for _, s := range p.Suggestions {
			out = append(out, s.Label)
		}
		return strings.Join(out, " | ")
	}
	var panels Preview
	call(t, server, "/api/preview", map[string]bool{}, &panels)
	if len(panels.Suggestions) != 0 {
		t.Errorf("a mode with panels got suggestions: %s", labels(panels))
	}

	var state State
	if status := call(t, server, "/api/mode", map[string]string{"id": "recipe"}, &state); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if got := labels(state.Preview); got != "Extensions in lower case | Names in lower case" {
		t.Errorf("for every item: %s", got)
	}
	var some Preview
	call(t, server, "/api/select", map[string]any{"op": "set", "ids": []int{0, 1}, "scan": state.Preview.Scan}, &some)
	if got := labels(some); got != "Remove “IMG_” from the start | Extensions in lower case" {
		t.Errorf("for the two pictures: %s", got)
	}
	var taken Preview
	call(t, server, "/api/chain", chainOf(stepList{some.Suggestions[0].Step}), &taken)
	if got := labels(taken); got != "Extensions in lower case" || names(taken) != "IMG_1.JPG>1.JPG IMG_2.JPG>2.JPG notes.txt>notes.txt" {
		t.Errorf("after taking the first: %s; %s", got, names(taken))
	}
	// A suggestion never undoes a step: it is about the names on disk.
	for _, c := range []struct {
		steps stepList
		want  string
	}{
		{stepList{{"type": "add_prefix", "text": "new_"}}, "Extensions in lower case"},
		{stepList{{"type": "case", "to": "lower"}, {"type": "add_prefix", "text": "new_"}}, "Extensions in lower case"},
		{stepList{{"type": "case", "to": "lower"}}, "Remove “img_” from the start | Extensions in lower case"},
		{stepList{{"type": "replace", "find": "_", "with": "-"}}, "Remove “IMG-” from the start | Extensions in lower case"},
		{stepList{{"type": "extension", "mode": "upper"}}, "Remove “IMG_” from the start"},
		{stepList{{"type": "extension", "mode": "lower"}, {"type": "case", "to": "upper", "target": "full"}}, "Remove “IMG_” from the start"},
		{stepList{{"type": "add_suffix", "text": " %20"}}, "Remove “IMG_” from the start | Extensions in lower case"},
	} {
		var with Preview
		call(t, server, "/api/chain", chainOf(c.steps), &with)
		if got := labels(with); got != c.want {
			t.Errorf("with %v: %s, want %s", c.steps, got, c.want)
		}
	}
	var broken Preview
	call(t, server, "/api/chain", chainOf(stepList{{"type": "regex", "pattern": "("}}), &broken)
	if len(broken.Suggestions) != 0 {
		t.Errorf("a chain with an error got suggestions: %s", labels(broken))
	}
}
