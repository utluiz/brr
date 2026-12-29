package gui

import (
	"io/fs"
	"regexp"
	"sort"
	"strings"
	"testing"

	"brr/core"
)

// Recipe names and groups the actions by hand (GROUPS in recipe.js), so an
// action added to the engine is not offered there until someone gives it a
// place. This fails until they do. It also fails when the list names an
// action or an option that the engine does not have.
func TestRecipeOffersEveryAction(t *testing.T) {
	raw, err := fs.ReadFile(Frontend(), "modes/recipe/recipe.js")
	if err != nil {
		t.Fatal(err)
	}
	page := string(raw)
	if gaps := recipeGaps(page); len(gaps) > 0 {
		t.Errorf("GROUPS in gui/frontend/modes/recipe/recipe.js and the engine disagree:\n  %s", strings.Join(gaps, "\n  "))
	}

	// The check itself: an action that loses its place, and an option that is misspelt, are noticed.
	gone := strings.Replace(page, `type: "swap"`, `type: "swapped"`, 1)
	if got := strings.Join(recipeGaps(gone), "; "); got != "the engine has no action swapped; swap has no place in the list" {
		t.Errorf("without swap: %s", got)
	}
	misspelt := strings.Replace(page, `"Replace {find} with {with}"`, `"Replace {fnd} with {with}"`, 1)
	if got := strings.Join(recipeGaps(misspelt), "; "); got != "replace has no option fnd" {
		t.Errorf("with an option misspelt: %s", got)
	}
}

// recipeGaps says where Recipe's list of actions and the engine differ.
func recipeGaps(page string) (gaps []string) {
	start := strings.Index(page, "const GROUPS = [")
	end := strings.Index(page, "\n  ];")
	if start < 0 || end < start {
		return []string{"the list was not found"}
	}
	// Each action has its type, its name and its words, which are messages:
	//   type: "replace", name: t({…}), words: t({ id: "…", defaultMessage: "Replace {find} with {with}", … })
	// A catalogue keeps the {options} of the words: locale_test.go sees to that.
	listed := map[string]bool{}
	entries := regexp.MustCompile(`(?s)\btype: "([a-z_]+)",.*?\bwords: t\(\{\s*id: "[^"]*",\s*defaultMessage: "((?:[^"\\]|\\.)*)"`)
	for _, entry := range entries.FindAllStringSubmatch(page[start:end], -1) {
		action, words := entry[1], entry[2]
		info, known := core.Lookup(action)
		switch {
		case listed[action]:
			gaps = append(gaps, action+" is listed twice")
		case !known:
			gaps = append(gaps, "the engine has no action "+action)
		default:
			// The words of a step name its options as {option}.
			for _, option := range regexp.MustCompile(`\{([a-z_]+)\}`).FindAllStringSubmatch(words, -1) {
				if info.Field(option[1]) == nil {
					gaps = append(gaps, action+" has no option "+option[1])
				}
			}
		}
		listed[action] = true
	}
	var missing []string
	for _, info := range core.Actions() {
		if !listed[info.Type] {
			missing = append(missing, info.Type+" has no place in the list")
		}
	}
	sort.Strings(missing)
	return append(gaps, missing...)
}
