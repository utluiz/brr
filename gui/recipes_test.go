package gui

import (
	"bytes"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"brr/core"
)

type recipeList struct {
	Name    string   `json:"name"`
	Recipes []Recipe `json:"recipes"`
	Error   string   `json:"error"`
}

func (l recipeList) String() string {
	parts := make([]string, len(l.Recipes))
	for i, r := range l.Recipes {
		parts[i] = r.Name
		if r.Problem != "" {
			parts[i] += " (" + r.Problem + ")"
		}
	}
	return strings.Join(parts, " | ")
}

type saveRequest struct {
	Name  string `json:"name"`
	Chain any    `json:"chain"`
}

func files(t *testing.T, dir string) string {
	t.Helper()
	entries, _ := os.ReadDir(dir)
	parts := make([]string, len(entries))
	for i, e := range entries {
		parts[i] = e.Name()
	}
	return strings.Join(parts, " ")
}

// A saved recipe is a config file, and the preview names the recipe that
// the chain is.
func TestRecipesAreConfigFiles(t *testing.T) {
	_, server, _, stateDir := session(t, "IMG_1.JPG", "IMG_2.JPG")
	var state State
	call(t, server, "/api/mode", map[string]string{"id": "recipe"}, &state)
	if state.Preview.Recipe != "" {
		t.Errorf("no steps are the recipe %q", state.Preview.Recipe)
	}
	tidy := map[string]any{"version": 1, "order_by": "-name", "actions": stepList{
		{"type": "add_prefix", "text": "new_"}, {"type": "case", "to": "lower", "enabled": false}}}

	var saved recipeList
	if status := call(t, server, "/api/recipes/save", saveRequest{" Tidy ", tidy}, &saved); status != http.StatusOK || saved.Name != "Tidy" || saved.String() != "Tidy" {
		t.Fatalf("status %d, kept as %q, the recipes: %s; %s", status, saved.Name, saved, saved.Error)
	}
	data, err := os.ReadFile(filepath.Join(stateDir, "recipes", "Tidy.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	p, _, problems := core.Load(bytes.NewReader(data), core.YAML, "Tidy.yaml")
	if core.HasErrors(problems) || len(p.Actions) != 2 || p.OrderBy != "-name" || p.Actions[1].Enabled {
		t.Errorf("the file does not read as the chain: %v\n%s", problems, data)
	}

	// Another chain is not the recipe; the recipe's chain is.
	var other, same Preview
	call(t, server, "/api/chain", chainOf(stepList{{"type": "add_prefix", "text": "new_"}}), &other)
	if other.Recipe != "" {
		t.Errorf("one step alone is the recipe %q", other.Recipe)
	}
	var list recipeList
	call(t, server, "/api/recipes", nil, &list)
	if len(list.Recipes) != 1 {
		t.Fatalf("the recipes: %s", list)
	}
	call(t, server, "/api/chain", map[string]any{"chain": list.Recipes[0].Chain}, &same)
	if same.Recipe != "Tidy" || names(same) != "IMG_2.JPG>new_IMG_2.JPG IMG_1.JPG>new_IMG_1.JPG" {
		t.Errorf("the recipe's chain is the recipe %q; %s", same.Recipe, names(same))
	}

	// A mode with panels is told nothing about recipes.
	call(t, server, "/api/mode", map[string]string{"id": "classic"}, &state)
	if state.Preview.Recipe != "" {
		t.Errorf("a mode with panels got the recipe %q", state.Preview.Recipe)
	}
}

// A name is kept once, whatever its case, and is a file's name anywhere.
func TestRecipeNames(t *testing.T) {
	_, server, _, stateDir := session(t)
	dir := filepath.Join(stateDir, "recipes")
	one := chainOf(stepList{{"type": "add_prefix", "text": "a"}}).Chain
	two := chainOf(stepList{{"type": "add_suffix", "text": "b"}}).Chain

	var list recipeList
	call(t, server, "/api/recipes/save", saveRequest{"Photos", one}, &list)
	call(t, server, "/api/recipes/save", saveRequest{"Scans: 2026 (v2)", one}, &list)
	if list.Error == "" || files(t, dir) != "Photos.yaml" {
		t.Errorf("a name with a colon: %q; the files: %s", list.Error, files(t, dir))
	}
	list = recipeList{}
	if status := call(t, server, "/api/recipes/save", saveRequest{"photos", two}, &list); status != http.StatusOK || list.String() != "photos" || files(t, dir) != "photos.yaml" {
		t.Errorf("status %d; the recipes: %s; the files: %s", status, list, files(t, dir))
	}
	if !strings.Contains(string(list.Recipes[0].Chain), "add_suffix") {
		t.Errorf("the recipe was not replaced: %s", list.Recipes[0].Chain)
	}
	for name, chain := range map[string]any{
		"":         one,
		"   ":      one,
		"a/b":      one,
		`a\b`:      one,
		"CON":      one,
		"No steps": chainOf(stepList{}).Chain,
		"Unknown":  chainOf(stepList{{"type": "no_such_action"}}).Chain,
	} {
		var refused recipeList
		if status := call(t, server, "/api/recipes/save", saveRequest{name, chain}, &refused); status != http.StatusUnprocessableEntity || refused.Error == "" {
			t.Errorf("%q: status %d, %q", name, status, refused.Error)
		}
	}
	if files(t, dir) != "photos.yaml" {
		t.Errorf("the files: %s", files(t, dir))
	}
}

// Only a recipe of the folder is deleted.
func TestDeleteRecipe(t *testing.T) {
	_, server, _, stateDir := session(t)
	chain := chainOf(stepList{{"type": "add_prefix", "text": "a"}}).Chain
	var list recipeList
	call(t, server, "/api/recipes/save", saveRequest{"One", chain}, &list)
	call(t, server, "/api/recipes/save", saveRequest{"Two", chain}, &list)
	if err := os.WriteFile(filepath.Join(stateDir, "outside.yaml"), []byte("version: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"../outside", "Three", ""} {
		if status := call(t, server, "/api/recipes/delete", map[string]string{"name": name}, nil); status != http.StatusNotFound {
			t.Errorf("%q: status %d", name, status)
		}
	}
	if _, err := os.Stat(filepath.Join(stateDir, "outside.yaml")); err != nil {
		t.Errorf("a file outside the folder: %v", err)
	}
	if status := call(t, server, "/api/recipes/delete", map[string]string{"name": "One"}, &list); status != http.StatusOK || list.String() != "Two" {
		t.Errorf("status %d; the recipes: %s", status, list)
	}
	if got := files(t, filepath.Join(stateDir, "recipes")); got != "Two.yaml" {
		t.Errorf("the files: %s", got)
	}
}

// A step that still lacks a value is saved as the page has it, and waits
// again when the recipe is used.
func TestRecipeWithAStepThatWaits(t *testing.T) {
	_, server, _, _ := session(t, "a.txt")
	var state State
	call(t, server, "/api/mode", map[string]string{"id": "recipe"}, &state)
	chain := chainOf(stepList{{"type": "replace"}, {"type": "add_prefix", "text": "x_"}}).Chain
	var list recipeList
	if status := call(t, server, "/api/recipes/save", saveRequest{"Half done", chain}, &list); status != http.StatusOK {
		t.Fatalf("status %d: %s", status, list.Error)
	}
	var got Preview
	call(t, server, "/api/chain", map[string]any{"chain": list.Recipes[0].Chain}, &got)
	if got.Recipe != "Half done" || got.Steps[0].Waiting != "find" || names(got) != "a.txt>x_a.txt" {
		t.Errorf("the recipe %q; the first step waits for %q; %s", got.Recipe, got.Steps[0].Waiting, names(got))
	}
}

// A config file put in the folder by hand is a recipe. One that cannot be
// used is listed with what is wrong; a value that is wrong is the engine's
// to report, on the step, when the recipe is used.
func TestRecipesPutInTheFolder(t *testing.T) {
	_, server, _, stateDir := session(t)
	dir := filepath.Join(stateDir, "recipes")
	if err := os.MkdirAll(filepath.Join(dir, "Folder.yaml"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"By hand.yaml":   "version: 1\nactions:\n  - type: case\n    to: upper\n",
		"Odd value.yaml": "version: 1\nactions:\n  - type: case\n    to: sideways\n",
		"Broken.yaml":    "version: 1\nactions: [\n",
		"Later.yaml":     "version: 1\nactions:\n  - type: teleport\n",
		"Empty.yaml":     "version: 1\n",
		"notes.txt":      "not a recipe",
	} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var list recipeList
	call(t, server, "/api/recipes", nil, &list)
	var order, usable []string
	for _, r := range list.Recipes {
		order = append(order, r.Name)
		if (r.Problem == "") != (r.Chain != nil) {
			t.Errorf("%s has a chain and a problem, or neither: %q", r.Name, r.Problem)
		}
		if r.Problem == "" {
			usable = append(usable, r.Name)
		}
	}
	if strings.Join(order, " | ") != "Broken | By hand | Empty | Later | Odd value" || strings.Join(usable, " | ") != "By hand | Odd value" {
		t.Errorf("the recipes: %s", list)
	}
	if !strings.Contains(list.String(), "Later (This version has no action called teleport)") {
		t.Errorf("the recipes: %s", list)
	}
}

func TestPrivateStateWritesLeaveOtherFilesAlone(t *testing.T) {
	app, _, _, state := session(t)
	for _, path := range []string{app.settingsFile(), app.rulesFile(), app.recipeFile("Test")} {
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path+".new", []byte("unrelated"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	app.saveSettings()
	must(t, app.write(app.rulesFile(), []byte("{}")))
	if _, wrong := app.saveRecipe("Test", []byte(`{"version":1,"actions":[{"type":"add_prefix","text":"yes"}]}`)); wrong != "" {
		t.Fatal(wrong)
	}
	for _, path := range []string{app.settingsFile(), app.rulesFile(), app.recipeFile("Test")} {
		if data, err := os.ReadFile(path + ".new"); err != nil || string(data) != "unrelated" {
			t.Errorf("changed another file beside %s", path)
		}
		if info, err := os.Stat(path); err != nil || runtime.GOOS != "windows" && info.Mode().Perm()&0o077 != 0 {
			t.Errorf("expected private file in %s: %v %v", state, info, err)
		}
	}
}
