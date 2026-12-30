package regexlib

import (
	"testing"

	"brr/core"
)

// Every pattern of the library is one the engine reads, with a title, and
// comes from a source that the library names.
func TestEveryPatternIsReadByTheEngine(t *testing.T) {
	lib := Load()
	if len(lib.Entries) < 400 {
		t.Errorf("only %d patterns", len(lib.Entries))
	}
	counts := map[string]int{}
	seen := map[string]bool{}
	for _, e := range lib.Entries {
		counts[e.Source]++
		if e.Title == "" {
			t.Errorf("%s has no title", e.Pattern)
		}
		if seen[e.Pattern] {
			t.Errorf("%s is there twice", e.Pattern)
		}
		seen[e.Pattern] = true
		if _, problem := core.ReadPattern(e.Pattern, false); problem != nil {
			t.Errorf("%q: %s is not read: %s", e.Title, e.Pattern, problem.Message)
		}
	}
	for _, s := range lib.Sources {
		if s.Count == 0 || s.Count != counts[s.ID] {
			t.Errorf("%s says %d patterns and has %d", s.ID, s.Count, counts[s.ID])
		}
		delete(counts, s.ID)
	}
	if len(counts) > 0 {
		t.Errorf("patterns of sources that are not named: %v", counts)
	}
	if len(lib.Sources) == 0 || lib.Sources[0].ID != Own {
		t.Error("the app's own patterns are not the first source")
	}
}

func titles(found []Entry) []string {
	out := make([]string, len(found))
	for i, e := range found {
		out[i] = e.Title
	}
	return out
}

func TestASearchFindsByWordsAndPutsTheBestFirst(t *testing.T) {
	lib, err := Read([]byte(`{"sources": [{"id": "brr", "name": "brr", "licence": "MIT", "count": 3}, {"id": "other", "name": "Other", "licence": "MIT", "count": 3}],
		"entries": [
		{"title": "Date at the start", "pattern": "^\\d{4}-\\d{2}-\\d{2}", "description": "A date, year first.", "tags": ["date", "start"], "source": "brr"},
		{"title": "Number in brackets", "pattern": "\\(\\d+\\)", "tags": ["number", "copy"], "source": "brr", "example": "photo (2)"},
		{"title": "Trailing spaces", "pattern": "\\s+$", "description": "Spaces at the end of a name, before a date or not.", "source": "brr"},
		{"title": "Date", "pattern": "\\d{2}/\\d{2}/\\d{4}", "source": "other"},
		{"title": "Validate dates", "pattern": "^\\d{2}\\.\\d{2}$", "source": "other"},
		{"title": "Café menu", "pattern": "caf[eé]", "source": "other"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		query string
		want  []string
	}{
		{"", []string{"Date at the start", "Number in brackets", "Trailing spaces", "Date", "Validate dates", "Café menu"}},
		// The app's own first, then the title that is the search, and a title before a description.
		{"date", []string{"Date at the start", "Date", "Validate dates", "Trailing spaces"}},
		{"dates", []string{"Date at the start", "Date", "Validate dates", "Trailing spaces"}},
		{"DATE start", []string{"Date at the start"}},
		{"brack", []string{"Number in brackets"}},
		{"cafe", []string{"Café menu"}},
		{"photo", []string{"Number in brackets"}},
		{"ate", nil}, // the start of a word, not its middle
		{`\d{4}`, []string{"Date at the start", "Date"}},
		{"nothing here", nil},
	} {
		found, total := lib.Search(c.query, 0)
		if got := titles(found); len(got) != len(c.want) || total != len(c.want) {
			t.Errorf("%q finds %q (%d), want %q", c.query, got, total, c.want)
			continue
		}
		for i, title := range titles(found) {
			if title != c.want[i] {
				t.Errorf("%q finds %q, want %q", c.query, titles(found), c.want)
				break
			}
		}
	}
	if found, total := lib.Search("", 2); len(found) != 2 || total != 6 {
		t.Errorf("with a limit: %d of %d", len(found), total)
	}
	if s, ok := lib.Source("other"); !ok || s.Name != "Other" {
		t.Errorf("the source: %+v", s)
	}
}

// What a person would look for in the library of the app is there.
func TestTheLibraryHasWhatFileNamesNeed(t *testing.T) {
	lib := Load()
	for _, query := range []string{"date", "number", "brackets", "extension", "spaces", "episode", "year", "email", "version", "copy"} {
		found, _ := lib.Search(query, 5)
		if len(found) == 0 {
			t.Errorf("nothing for %q", query)
		} else if query != "email" && query != "episode" && found[0].Source != Own {
			t.Errorf("%q: the first is %q of %s, not one of the app's own", query, found[0].Title, found[0].Source)
		}
	}
}
