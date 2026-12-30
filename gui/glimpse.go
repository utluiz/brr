package gui

import (
	"bytes"
	"encoding/json"

	"brr/core"
)

// A glimpse is what the list would show with other steps. A page asks for
// one while the pointer rests on something that a click would add or use:
// an action, a suggestion, a saved recipe.
//
// The session stays as it is: its chain, its plan, and so what Rename
// does. The list stays too: the steps are tried on the items on show,
// whatever the tried chain selects.

// Glimpse is the answer to a chain that is only tried.
type Glimpse struct {
	// Revision is the preview that the names are compared with.
	Revision int `json:"revision"`
	// Names are the items that would get another name than the list
	// shows, as far as the list goes. Changes counts them all.
	Names   []Glimpsed `json:"names"`
	Changes int        `json:"changes"`
	// All says the steps were tried on every item, as none is selected.
	All bool `json:"all,omitempty"`
	// Waiting says a step of the chain still lacks a value, so it was left out.
	Waiting bool `json:"waiting,omitempty"`
	// Problem is why the chain cannot run, or the first name it would break.
	Problem string `json:"problem,omitempty"`
}

// Glimpsed is one item's name in a glimpse.
type Glimpsed struct {
	ID      int    `json:"id"`
	To      string `json:"to"`
	Problem string `json:"problem,omitempty"`
	// FromMarks and ToMarks are as those of an Item, for the name tried.
	FromMarks []core.Mark `json:"from_marks,omitempty"`
	ToMarks   []core.Mark `json:"to_marks,omitempty"`
}

func (a *App) glimpse(raw json.RawMessage) Glimpse {
	out := Glimpse{Revision: a.revision, Names: []Glimpsed{}}
	p, _, problems := core.Load(bytes.NewReader(raw), core.JSON, "")
	if core.HasErrors(problems) {
		out.Problem = firstError(problems)
		return out
	}
	p.Select = a.chain.Select
	out.Waiting = len(hold(p)) > len(a.waiting)
	chain, problems := core.Compile(p)
	if chain == nil {
		out.Problem = firstError(problems)
		return out
	}
	input := a.input
	if len(a.selected) == 0 {
		// The steps are tried on every item, but no file is opened for it:
		// a pointer that rests on a song token must not read a whole folder
		// of songs. A song whose tags are not there says so.
		input.Selected, out.All = nil, true
	} else {
		// Only the selected songs and scanned pages are read, as for the
		// list itself.
		a.prepare(chain, &input)
		a.keepTags()
		a.keepPages()
	}
	shown := make(map[int]string, len(a.plan.Items))
	for i := range a.plan.Items {
		shown[a.plan.Items[i].Source] = a.plan.Items[i].To
	}
	a.track(&input)
	plan := chain.Preview(input)
	for i := range plan.Items {
		it := &plan.Items[i]
		name := Glimpsed{ID: it.Source, To: it.To, FromMarks: it.FromMarks, ToMarks: it.ToMarks}
		for _, issue := range it.Issues {
			if issue.Severity == core.SeverityError {
				name.Problem = said(issue)
				break
			}
		}
		if now, ok := shown[it.Source]; ok && now == it.To && name.Problem == "" {
			continue
		}
		out.Changes++
		if out.Problem == "" {
			out.Problem = name.Problem
		}
		if len(out.Names) < maxItems {
			out.Names = append(out.Names, name)
		}
	}
	return out
}
