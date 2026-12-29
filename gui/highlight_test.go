package gui

import (
	"strings"
	"testing"

	"brr/core"
)

// markedUp writes marks so that a test can read them: [removed], {added},
// ~changed~ and <moved>.
func markedUp(marks []core.Mark) string {
	around := map[core.MarkKind][2]string{core.MarkRemoved: {"[", "]"}, core.MarkAdded: {"{", "}"}, core.MarkChanged: {"~", "~"}, core.MarkMoved: {"<", ">"}}
	var b strings.Builder
	for _, m := range marks {
		b.WriteString(around[m.Kind][0] + m.Text + around[m.Kind][1])
	}
	return b.String()
}

// By rule, the list gets the marks of the rules with each name that
// changes; by comparing names it gets none, and the page compares. The
// choice is kept for the next run.
func TestHighlightByRuleOrByComparing(t *testing.T) {
	app, server, _, stateDir := session(t, "IMG_1.JPG", "notes.txt")
	chain := chainOf(stepList{{"type": "replace", "find": "IMG", "with": "Photo"}, {"type": "extension", "mode": "lower"}})
	tried := chainOf(stepList{{"type": "add_prefix", "text": "x_"}})
	var p Preview
	item := func(from string) Item {
		t.Helper()
		for _, it := range p.Items {
			if it.From == from {
				return it
			}
		}
		t.Fatalf("the list has no %s", from)
		return Item{}
	}

	if app.Highlight() != HighlightRules {
		t.Fatalf("a new session highlights %q", app.Highlight())
	}
	call(t, server, "/api/chain", chain, &p)
	it := item("IMG_1.JPG")
	if got, want := markedUp(it.FromMarks)+" → "+markedUp(it.ToMarks), "[IMG]_1.~JPG~ → {Photo}_1.~jpg~"; got != want {
		t.Errorf("by rule: %s, want %s", got, want)
	}
	if n := len(it.ToMarks); n == 0 || it.ToMarks[0].Step != 0 || it.ToMarks[n-1].Step != 1 {
		t.Errorf("by rule: the marks do not name their steps: %+v", it.ToMarks)
	}
	if same := item("notes.txt"); same.FromMarks != nil || same.ToMarks != nil {
		t.Errorf("a name that stays has marks: %+v", same)
	}

	// A name that is only tried is marked the same way.
	var g Glimpse
	call(t, server, "/api/glimpse", tried, &g)
	if len(g.Names) != 2 || markedUp(g.Names[0].ToMarks) != "{x_}IMG_1.JPG" {
		t.Errorf("tried: %+v", g.Names)
	}

	if !app.SetHighlight(HighlightCompare) {
		t.Fatal("SetHighlight(compare) is refused")
	}
	p = Preview{} // an answer leaves out what is empty: what the last one had would stay
	call(t, server, "/api/preview", map[string]any{}, &p)
	if it := item("IMG_1.JPG"); it.To != "Photo_1.jpg" || it.FromMarks != nil || it.ToMarks != nil {
		t.Errorf("by comparing names: %+v", it)
	}
	g = Glimpse{}
	call(t, server, "/api/glimpse", tried, &g)
	if len(g.Names) != 2 || g.Names[0].ToMarks != nil {
		t.Errorf("by comparing names, tried: %+v", g.Names)
	}
	if next := New(stateDir).Highlight(); next != HighlightCompare {
		t.Errorf("the next run highlights %q", next)
	}

	if app.SetHighlight("guess") || app.Highlight() != HighlightCompare {
		t.Errorf("a way that does not exist is taken, or changes the one kept: %q", app.Highlight())
	}
	if !app.SetHighlight(HighlightRules) || New(stateDir).Highlight() != HighlightRules {
		t.Error("back to the marks of the rules: the settings do not follow")
	}
}
