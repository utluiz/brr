package gui

import (
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// The fields of a page and the labels that name them. A screen reader says
// the label of a field that the page ties to it, and a click on that label
// puts the cursor in the field. The page says so itself, with no script:
// a label holds its field, or names the field's id in for. A field with no
// label in sight carries its name in aria-label.
func TestEveryFieldOfAPageHasAName(t *testing.T) {
	pages, _ := filepath.Glob("frontend/modes/*/index.html")
	if len(pages) < 2 {
		t.Fatalf("found %d pages", len(pages))
	}
	for _, file := range pages {
		page := blank(pageCode, blank(pageComment, read(t, file)))
		line := func(at int) string { return file + ":" + strconv.Itoa(1+strings.Count(page[:at], "\n")) }
		type label struct {
			where, target string // target is what for names
			holds         bool   // a field stands in it
		}
		type field struct {
			where, what, id string
			named           bool // by the label it stands in, or by itself
		}
		var (
			labels []*label
			in     *label // the label that is open
			fields []field
			ids    = map[string]int{}
		)
		for _, place := range pageTag.FindAllStringIndex(page, -1) {
			tag := page[place[0]:place[1]]
			found := tagName.FindStringSubmatch(tag)
			if found == nil {
				continue // <!doctype html>
			}
			name := strings.ToLower(found[2])
			if found[1] == "/" {
				if name == "label" {
					in = nil
				}
				continue
			}
			attrs := map[string]string{}
			for _, attr := range tagAttr.FindAllStringSubmatch(tag, -1) {
				attrs[strings.ToLower(attr[1])] = attr[2]
			}
			if id := attrs["id"]; id != "" {
				ids[id]++
			}
			switch name {
			case "label":
				in = &label{where: line(place[0]), target: attrs["for"]}
				labels = append(labels, in)
			case "input", "select", "textarea":
				if attrs["type"] == "hidden" {
					continue
				}
				what := attrs["data-field"]
				if what == "" {
					what = attrs["id"]
				}
				if in != nil {
					in.holds = true
				}
				fields = append(fields, field{where: line(place[0]), what: "<" + name + "> " + what, id: attrs["id"],
					named: in != nil || strings.TrimSpace(attrs["aria-label"]) != "" || attrs["aria-labelledby"] != ""})
			}
		}

		tied := map[string]bool{} // the ids that a label names
		for _, l := range labels {
			if l.target != "" {
				tied[l.target] = true
			}
		}
		isField := map[string]bool{}
		for _, f := range fields {
			isField[f.id] = f.id != ""
			if !f.named && !tied[f.id] {
				t.Errorf("%s: %s has no name: give its id to the for of its label, put it in the label, or give it an aria-label", f.where, f.what)
			}
		}
		for _, l := range labels {
			switch {
			case l.target != "" && !isField[l.target]:
				t.Errorf("%s: <label for=%q> names no field of the page", l.where, l.target)
			case l.target == "" && !l.holds:
				t.Errorf("%s: this label is for no field: name the field's id in for, or put the field in it", l.where)
			}
		}
		for id, times := range ids {
			if times > 1 {
				t.Errorf("%s: the id %q is given %d times", file, id, times)
			}
		}
	}
}
