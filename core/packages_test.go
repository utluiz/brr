package core

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// makeTree makes files, and the folders they need, below dir.
func makeTree(t *testing.T, dir string, paths ...string) {
	t.Helper()
	for _, path := range paths {
		full := filepath.Join(dir, filepath.FromSlash(path))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// scanBelow lists what a search of dir and its subfolders offers, as paths
// below dir, folders with a slash at the end.
func scanBelow(t *testing.T, dir string) string {
	t.Helper()
	in, ps := Scan(context.Background(), ScanOptions{In: []string{dir}, Select: &Select{Recursive: true}})
	if len(ps) > 0 {
		t.Fatal(ps)
	}
	var out []string
	for _, f := range in.Files {
		rel, _ := filepath.Rel(dir, f.Path())
		if f.IsDir {
			rel += "/"
		}
		out = append(out, filepath.ToSlash(rel))
	}
	sort.Strings(out)
	return strings.Join(out, " ")
}

func setPackages(t *testing.T, on bool) {
	t.Helper()
	saved := packagesAreItems
	t.Cleanup(func() { packagesAreItems = saved })
	packagesAreItems = on
}

// On macOS a search of subfolders offers a package as one folder and
// stays out of it.
func TestScanTreatsAPackageAsOneItem(t *testing.T) {
	dir := t.TempDir()
	makeTree(t, dir,
		"a.txt",
		"sub/b.txt",
		"sub/Notes.rtfd/TXT.rtf",
		"Tool.app/Contents/Info.plist",
		"Tool.app/Contents/Frameworks/Core.framework/Core",
		"Holiday.PhotosLibrary/originals/1.jpg",
		"Film.fcpbundle/clip.mov",
		"App.xcodeproj/project.pbxproj",
		"not.a.package/c.txt",
	)
	setPackages(t, true)
	want := "App.xcodeproj/ Film.fcpbundle/ Holiday.PhotosLibrary/ Tool.app/ a.txt not.a.package/ not.a.package/c.txt sub/ sub/Notes.rtfd/ sub/b.txt"
	if got := scanBelow(t, dir); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}

	// A package that is itself the folder to search is entered: that is
	// what was asked. A package inside it is one item again.
	want = "Contents/ Contents/Frameworks/ Contents/Frameworks/Core.framework/ Contents/Info.plist"
	if got := scanBelow(t, filepath.Join(dir, "Tool.app")); got != want {
		t.Errorf("inside Tool.app:\ngot  %s\nwant %s", got, want)
	}

	// Without subfolders nothing changes: the package is a folder of the listing.
	in, _ := Scan(context.Background(), ScanOptions{In: []string{dir}, Select: &Select{Kind: KindFolders}})
	if len(in.Files) != 6 {
		t.Errorf("%d folders listed, want 6", len(in.Files))
	}
}

// On other systems such a folder is a folder like any other.
func TestScanEntersPackagesOffMacOS(t *testing.T) {
	dir := t.TempDir()
	makeTree(t, dir, "Tool.app/Contents/Info.plist", "a.txt")
	setPackages(t, false)
	want := "Tool.app/ Tool.app/Contents/ Tool.app/Contents/Info.plist a.txt"
	if got := scanBelow(t, dir); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

func TestPackagesAreKnownByTheirEnding(t *testing.T) {
	setPackages(t, true)
	for name, want := range map[string]bool{
		"Safari.app": true, "SAFARI.APP": true, "Photos Library.photoslibrary": true, "x.framework": true,
		"x.bundle": true, "Project.xcodeproj": true, "Letter.rtfd": true, "Edit.fcpbundle": true,
		"app": false, "My.app.backup": false, "photos": false, "notes.txt": false, "": false,
	} {
		if got := isPackage(name); got != want {
			t.Errorf("isPackage(%q) = %v, want %v", name, got, want)
		}
	}
}
