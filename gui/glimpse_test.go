package gui

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func glimpsed(g Glimpse) string {
	parts := make([]string, len(g.Names))
	for i, n := range g.Names {
		parts[i] = fmt.Sprintf("%d>%s", n.ID, n.To)
		if n.Problem != "" {
			parts[i] += "!"
		}
	}
	return strings.Join(parts, " ")
}

// A glimpse says what other steps would do, and leaves the session, and
// what Rename does, as they are.
func TestGlimpse(t *testing.T) {
	app, server, dir, _ := session(t, "IMG_1.JPG", "IMG_2.JPG", "notes.txt")
	var state State
	call(t, server, "/api/mode", map[string]string{"id": "recipe"}, &state)
	var now Preview
	call(t, server, "/api/select", map[string]any{"op": "set", "ids": []int{0, 1}, "scan": state.Preview.Scan}, &now)
	call(t, server, "/api/chain", chainOf(stepList{{"type": "add_prefix", "text": "new_"}}), &now)
	if names(now) != "IMG_1.JPG>new_IMG_1.JPG IMG_2.JPG>new_IMG_2.JPG notes.txt>notes.txt" {
		t.Fatalf("the list: %s", names(now))
	}
	rules := app.Rules()

	// One more step: the names that would differ from the list's.
	var got Glimpse
	if status := call(t, server, "/api/glimpse", chainOf(stepList{{"type": "add_prefix", "text": "new_"}, {"type": "case", "to": "lower"}}), &got); status != http.StatusOK {
		t.Fatalf("status %d", status)
	}
	if glimpsed(got) != "0>new_img_1.JPG 1>new_img_2.JPG" || got.Changes != 2 || got.Revision != now.Revision || got.All || got.Waiting || got.Problem != "" {
		t.Errorf("one more step: %s; %+v", glimpsed(got), got)
	}
	// The same steps: nothing differs.
	got = Glimpse{}
	call(t, server, "/api/glimpse", chainOf(stepList{{"type": "add_prefix", "text": "new_"}}), &got)
	if len(got.Names) != 0 || got.Changes != 0 {
		t.Errorf("the same steps: %s", glimpsed(got))
	}
	// Other steps, as of a saved recipe: also the names that go back to what they were.
	got = Glimpse{}
	call(t, server, "/api/glimpse", chainOf(stepList{{"type": "remove_prefix", "text": "IMG_"}, {"type": "extension", "mode": "lower"}}), &got)
	if glimpsed(got) != "0>1.jpg 1>2.jpg" {
		t.Errorf("other steps: %s", glimpsed(got))
	}
	got = Glimpse{}
	call(t, server, "/api/glimpse", chainOf(stepList{}), &got)
	if glimpsed(got) != "0>IMG_1.JPG 1>IMG_2.JPG" {
		t.Errorf("no steps: %s", glimpsed(got))
	}
	// A step that still lacks a value is left out, and the answer says so.
	got = Glimpse{}
	call(t, server, "/api/glimpse", chainOf(stepList{{"type": "add_prefix", "text": "new_"}, {"type": "replace"}}), &got)
	if !got.Waiting || got.Changes != 0 || got.Problem != "" {
		t.Errorf("a step that waits: %+v", got)
	}
	// Steps that cannot run, and names that would clash.
	got = Glimpse{}
	call(t, server, "/api/glimpse", chainOf(stepList{{"type": "regex", "pattern": "("}}), &got)
	if got.Problem == "" || len(got.Names) != 0 {
		t.Errorf("a pattern that does not read: %+v", got)
	}
	got = Glimpse{}
	call(t, server, "/api/glimpse", chainOf(stepList{{"type": "template", "text": "same"}}), &got)
	if got.Problem == "" || glimpsed(got) != "0>same.JPG! 1>same.JPG!" {
		t.Errorf("names that clash: %s; %q", glimpsed(got), got.Problem)
	}
	// The chain's own filter is not used: the list stays the one on show.
	got = Glimpse{}
	call(t, server, "/api/glimpse", map[string]any{"chain": map[string]any{"version": 1, "select": map[string]any{"include": "*.txt"},
		"actions": stepList{{"type": "case", "to": "lower"}}}}, &got)
	if glimpsed(got) != "0>img_1.JPG 1>img_2.JPG" {
		t.Errorf("a chain with a filter: %s", glimpsed(got))
	}

	// The session is as it was: the same rules, the same answer, and Rename does what the list said.
	var after Preview
	call(t, server, "/api/preview", map[string]bool{}, &after)
	if app.Rules() != rules || names(after) != names(now) {
		t.Errorf("the session changed: %s\n%s", app.Rules(), names(after))
	}
	var done struct {
		Preview Preview `json:"preview"`
	}
	if status := call(t, server, "/api/rename", map[string]int{"revision": after.Revision}, &done); status != http.StatusOK {
		t.Fatalf("rename: status %d", status)
	}
	if got := onDisk(t, dir); got != "new_IMG_1.JPG new_IMG_2.JPG notes.txt" {
		t.Errorf("on disk: %s", got)
	}
}

// With nothing selected a glimpse tries the steps on every item.
func TestGlimpseWithNothingSelected(t *testing.T) {
	app, server, _, _ := session(t, "A.txt", "b.txt")
	app.selectFiles(SelectRequest{Op: "none"})
	var state State
	call(t, server, "/api/mode", map[string]string{"id": "recipe"}, &state)
	if state.Preview.Selected != 0 {
		t.Fatalf("%d selected", state.Preview.Selected)
	}
	var got Glimpse
	call(t, server, "/api/glimpse", chainOf(stepList{{"type": "case", "to": "upper"}}), &got)
	if !got.All || glimpsed(got) != "1>B.txt" {
		t.Errorf("nothing selected: %s; %+v", glimpsed(got), got)
	}
}
