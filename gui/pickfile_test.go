package gui

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"
)

// A field that holds a file's path says so, and /api/pick-file asks the
// system's dialog for the file: in the folder of the path typed so far,
// or else in the folder on show.
func TestPickFile(t *testing.T) {
	app, server, dir, _ := session(t, "a.txt", "lists/")
	var got struct{ Path, Error string }
	if status := call(t, server, "/api/pick-file", map[string]string{}, &got); status != http.StatusNotImplemented || got.Error == "" {
		t.Errorf("without a dialog: status %d, %+v", status, got)
	}

	var asked []string
	app.PickFile = func(dir string) (string, bool) {
		asked = append(asked, dir)
		return filepath.Join(dir, "names.csv"), len(asked) < 3
	}
	list := filepath.Join(dir, "lists", "old.csv")
	if err := os.WriteFile(list, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for i, c := range []struct{ from, dir, path string }{
		{"", dir, filepath.Join(dir, "names.csv")},
		{list, filepath.Dir(list), filepath.Join(dir, "lists", "names.csv")},
		{filepath.Join(dir, "gone", "x.csv"), dir, ""}, // the dialog was closed with no file
	} {
		got.Path = "?"
		if status := call(t, server, "/api/pick-file", map[string]string{"from": c.from}, &got); status != http.StatusOK || got.Path != c.path || asked[i] != c.dir {
			t.Errorf("from %q: status %d, path %q in %q; want %q in %q", c.from, status, got.Path, asked[i], c.path, c.dir)
		}
	}

	// The engine marks the fields; the pages do not know them by name.
	paths := map[string]bool{}
	for _, action := range (&App{}).catalogue().Actions {
		for _, f := range action.Fields {
			if f.Path {
				paths[action.Type+"."+f.Name] = true
			}
		}
	}
	if len(paths) != 2 || !paths["names_from_list.file"] || !paths["rename_pairs.file"] {
		t.Errorf("the fields that hold a path: %v", paths)
	}
}
