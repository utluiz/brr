package gui

import (
	"bytes"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode/utf8"

	"brr/core"
)

// Recipes are chains saved under a name, to use again with one click.
//
// Each is a config file in the state folder: recipes/<name>.yaml. So the
// command line runs a recipe too (-c), and a config file put in that
// folder by hand shows up as a recipe.
//
// A page uses a recipe as it makes any other change: it sends the
// recipe's chain. The preview then names the recipe that the chain is.

// Recipe is one saved chain.
type Recipe struct {
	Name string `json:"name"`
	// Chain is the chain as a page of the steps projection reads it.
	Chain json.RawMessage `json:"chain,omitempty"`
	// Problem says why the file cannot be used.
	Problem string `json:"problem,omitempty"`
}

const recipeExt = ".yaml"

// maxRecipeName is how long a recipe's name may be, in characters. A name
// is also a file name. A hundred is more than a list of recipes shows.
const maxRecipeName = 100

func (a *App) recipesDir() string { return filepath.Join(a.stateDir, "recipes") }

// recipes lists the saved recipes by name. The folder is read once; fresh
// reads it again, as for a page that starts.
func (a *App) recipes(fresh bool) []Recipe {
	if a.saved != nil && !fresh {
		return a.saved
	}
	a.saved = []Recipe{}
	entries, _ := os.ReadDir(a.recipesDir())
	for _, e := range entries {
		if name, ok := strings.CutSuffix(e.Name(), recipeExt); ok && name != "" && !e.IsDir() {
			a.saved = append(a.saved, readRecipe(name, filepath.Join(a.recipesDir(), e.Name())))
		}
	}
	sort.SliceStable(a.saved, func(i, j int) bool { return strings.ToLower(a.saved[i].Name) < strings.ToLower(a.saved[j].Name) })
	return a.saved
}

func readRecipe(name, file string) Recipe {
	r := Recipe{Name: name}
	data, err := os.ReadFile(file)
	if err != nil {
		r.Problem = say("session.recipe.unreadable", "The file cannot be read", "Reason in the tooltip of a saved recipe whose file cannot be read; it follows “This recipe cannot be used.”")
		return r
	}
	p, _, problems := core.Load(bytes.NewReader(data), core.YAML, filepath.Base(file))
	switch {
	case core.HasErrors(problems):
		r.Problem = firstError(problems)
	case later(p):
		r.Problem = say("session.recipe.later_version", "This recipe is version {version}; this program reads version {reads}", "Reason in the tooltip of a saved recipe from a later version; {version} is the recipe's format version, {reads} the one the app reads.", "version", p.Version, "reads", core.Version)
	case unknownStep(p) != "":
		r.Problem = say("session.recipe.unknown_action", "This version has no action called {action}", "Reason in the tooltip of a saved recipe with a step this version of the app lacks; {action} is the action's name in config files.", "action", unknownStep(p))
	case len(p.Actions) == 0:
		r.Problem = say("session.recipe.empty", "The recipe has no steps", "Reason in the tooltip of a saved recipe whose file holds no steps; it follows “This recipe cannot be used.”")
	default:
		var out bytes.Buffer
		_ = core.Save(&out, p, core.JSON)
		r.Chain = out.Bytes()
	}
	return r
}

// unknownStep names the type of a step that this version does not have,
// as a file that a later version wrote may.
func unknownStep(p *core.Protocol) string {
	for _, step := range p.Actions {
		if step.Action == nil {
			return "?"
		}
		if _, ok := core.Lookup(step.Action.Type()); !ok {
			return step.Action.Type()
		}
	}
	return ""
}

func firstError(problems []core.Problem) string {
	for _, p := range problems {
		if p.Severity == core.SeverityError {
			return said(p)
		}
	}
	return ""
}

// recipeNow names the saved recipe that the chain is, or "".
func (a *App) recipeNow() string {
	for _, r := range a.recipes(false) {
		if r.Problem == "" && bytes.Equal(r.Chain, a.rules) {
			return r.Name
		}
	}
	return ""
}

// saveRecipe keeps a chain under a name and returns the name as kept, or
// what is wrong. A recipe of that name, in upper or lower case, is replaced.
func (a *App) saveRecipe(name string, chain json.RawMessage) (kept, wrong string) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", say("session.recipe.name.missing", "Give the recipe a name", "Shown beside the recipe's name field when the steps are saved as a recipe with an empty name.")
	}
	if utf8.RuneCountInString(name) > maxRecipeName {
		return "", say("session.recipe.name.too_long", "A recipe's name can have {max} characters at most", "Shown beside the recipe's name field when the name is too long; {max} is the most characters a name can have, 100.", "max", maxRecipeName)
	}
	// The name is a file's name, on any system: the folder may be copied
	// to another computer.
	if problems := core.CheckName(name+recipeExt, core.NameRules{Windows: true}); core.HasErrors(problems) {
		return "", say("session.recipe.name.refused", "A recipe is kept as a file of that name.", "First sentence of an error beside the recipe's name field, when the name cannot be a file's name; the reason follows.") + " " + firstError(problems)
	}
	p, _, problems := core.Load(bytes.NewReader(chain), core.JSON, "")
	if core.HasErrors(problems) {
		return "", say("session.recipe.save.refused", "These steps cannot be saved.", "First sentence of an error beside the recipe's name field, when the steps cannot be kept as a recipe; the reason follows.") + " " + firstError(problems)
	}
	if kind := unknownStep(p); kind != "" {
		return "", say("session.recipe.save.unknown_action", "These steps cannot be saved. This version has no action called {action}", "Shown beside the recipe's name field when a step is of a kind this version lacks; {action} is that kind's name in config files.", "action", kind)
	}
	if len(p.Actions) == 0 {
		return "", say("session.recipe.save.empty", "There are no steps to save", "Shown beside the recipe's name field when a recipe is saved while there are no steps.")
	}
	var out bytes.Buffer
	err := core.Save(&out, p, core.YAML)
	if err == nil {
		err = a.replaceRecipe(name, out.Bytes())
	}
	a.recipes(true)
	if err != nil {
		return "", say("session.recipe.not_saved", "The recipe could not be saved: {reason}",
			"Error of Recipe when the steps cannot be written to a file under their name; {reason} is what the system said, left as it is.", "reason", err)
	}
	return name, ""
}

// Publish first, then retire the former spelling. On a case-sensitive
// disk it is a separate entry. On other disks it can name the new file.
func (a *App) replaceRecipe(name string, data []byte) error {
	previous := a.recipes(true)
	path := a.recipeFile(name)
	if err := a.write(path, data); err != nil {
		return err
	}
	for _, r := range previous {
		if r.Name == name || !strings.EqualFold(r.Name, name) {
			continue
		}
		old := a.recipeFile(r.Name)
		before, err := os.Lstat(old)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		after, err := os.Lstat(path)
		if err != nil {
			return err
		}
		if os.SameFile(before, after) {
			// Some disks preserve the spelling of a replaced name.
			err = os.Rename(old, path)
		} else {
			err = os.Remove(old)
		}
		if err != nil {
			return err
		}
	}
	return nil
}

func (a *App) recipeFile(name string) string { return filepath.Join(a.recipesDir(), name+recipeExt) }

// deleteRecipe removes a saved recipe. It reports whether there was one.
func (a *App) deleteRecipe(name string) bool {
	for _, r := range a.recipes(true) {
		if r.Name == name { // a name of the folder, so nothing outside it is removed
			gone := os.Remove(a.recipeFile(name)) == nil
			a.recipes(true)
			return gone
		}
	}
	return false
}

// recipeRoutes adds the API of the saved recipes.
func (a *App) recipeRoutes(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/recipes", a.locked(func(r *http.Request) (any, int) {
		return map[string]any{"recipes": a.recipes(true)}, 0
	}))
	post(mux, "/api/recipes/save", a, func(in struct {
		Name  string          `json:"name"`
		Chain json.RawMessage `json:"chain"`
	}) (any, int) {
		name, wrong := a.saveRecipe(in.Name, in.Chain)
		if wrong != "" {
			return fail(wrong), http.StatusUnprocessableEntity
		}
		return map[string]any{"name": name, "recipes": a.recipes(false)}, 0
	})
	post(mux, "/api/recipes/delete", a, func(in struct {
		Name string `json:"name"`
	}) (any, int) {
		if !a.deleteRecipe(in.Name) {
			return fail(say("session.recipe.missing", "There is no recipe called {name}", "Answer to deleting a saved recipe that is no longer there; {name} is the recipe's name.", "name", in.Name)), http.StatusNotFound
		}
		return map[string]any{"recipes": a.recipes(false)}, 0
	})
}
