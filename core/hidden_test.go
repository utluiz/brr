package core

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// markHidden makes the given names carry the system's hidden mark, as the
// Windows attribute does, for the length of a test.
func markHidden(t *testing.T, names ...string) {
	t.Helper()
	saved := hiddenAttribute
	t.Cleanup(func() { hiddenAttribute = saved })
	hiddenAttribute = func(entry fs.DirEntry) bool {
		for _, name := range names {
			if entry.Name() == name {
				return true
			}
		}
		return false
	}
}

// An item with the hidden attribute is left out like a dot name: with its
// contents when it is a folder, and shown when hidden items are asked for.
func TestScanLeavesOutItemsWithTheHiddenAttribute(t *testing.T) {
	dir := t.TempDir()
	makeTree(t, dir, "a.txt", "secret.txt", ".dot", "private/inside.txt", "sub/b.txt")
	markHidden(t, "secret.txt", "private")
	names := func(sel *Select) string {
		in, ps := Scan(context.Background(), ScanOptions{In: []string{dir}, Select: sel})
		if len(ps) > 0 {
			t.Fatal(ps)
		}
		var out []string
		for _, f := range in.Files {
			rel, _ := filepath.Rel(dir, f.Path())
			out = append(out, filepath.ToSlash(rel))
		}
		return strings.Join(out, " ")
	}
	if got, want := names(nil), "a.txt sub"; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got, want := names(&Select{Recursive: true}), "a.txt sub sub/b.txt"; got != want {
		t.Errorf("with subfolders:\ngot  %s\nwant %s", got, want)
	}
	if got, want := names(&Select{Hidden: true, Recursive: true}), ".dot a.txt private secret.txt sub private/inside.txt sub/b.txt"; got != want {
		t.Errorf("with hidden items:\ngot  %s\nwant %s", got, want)
	}
	// An item named by its path is offered, hidden or not.
	in, _ := Scan(context.Background(), ScanOptions{Paths: []string{filepath.Join(dir, "secret.txt")}})
	if len(in.Files) != 1 {
		t.Errorf("a hidden item named by its path: %d items", len(in.Files))
	}
}

// IsHidden is the one rule, for the scan and for whoever else lists a folder.
func TestIsHidden(t *testing.T) {
	dir := t.TempDir()
	makeTree(t, dir, "a.txt", "secret.txt", ".dot", "Thumbs.db")
	markHidden(t, "secret.txt")
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var hidden []string
	for _, entry := range entries {
		if IsHidden(entry) {
			hidden = append(hidden, entry.Name())
		}
	}
	if got, want := strings.Join(hidden, " "), ".dot Thumbs.db secret.txt"; got != want {
		t.Errorf("hidden: %s, want %s", got, want)
	}
}
