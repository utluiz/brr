package core

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"unicode"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

// ScanOptions says which items to offer for renaming.
type ScanOptions struct {
	// Paths are items named one by one.
	Paths []string
	// In are folders whose contents are listed.
	In []string
	// Select filters what is found. Nil keeps files and folders, leaves
	// hidden items out of listings and does not descend into subfolders.
	// A search of subfolders does not look inside a macOS package, such as
	// an application: the package is one item.
	Select *Select
}

// Scan reads the disk and builds the Input of a preview. It reads each
// folder once, which keeps it usable on slow network folders, and it can
// be cancelled through ctx. An item that cannot be read is reported and
// left out; the rest still load.
func Scan(ctx context.Context, opts ScanOptions) (Input, []Problem) {
	sel := opts.Select
	if sel == nil {
		sel = &Select{}
	}
	in := Input{Folders: map[string]Folder{}, Rules: DefaultRules()}
	var ps []Problem
	include, exclude := compileMasks(sel.Include), compileMasks(sel.Exclude)
	keep := func(name string, isDir bool) bool {
		switch {
		case sel.Kind == KindFiles && isDir, sel.Kind == KindFolders && !isDir:
			return false
		case len(include) > 0 && !matchesAny(include, name):
			return false
		case matchesAny(exclude, name):
			return false
		}
		return true
	}
	seen := map[string]bool{}
	add := func(dir string, info os.FileInfo) {
		path := filepath.Join(dir, info.Name())
		if seen[path] {
			return
		}
		seen[path] = true
		entry := FileEntry{Dir: dir, Name: info.Name(), IsDir: info.IsDir(), NonRegular: !info.Mode().IsRegular() && !info.IsDir(), Size: info.Size(), ModTime: info.ModTime()}
		entry.Created, entry.Accessed = fileTimes(info)
		entry.id = theDisk.id(info)
		in.Files = append(in.Files, entry)
	}
	scanProblem := func(path string, err error) {
		ps = append(ps, problem("scan.failed", "",
			Message{"problem.scan.failed", "Cannot read {path}: {error}", "A file or folder being listed cannot be read; {path} is its path, {error} the reason."},
			"path", path, "error", cause(err)).with("path", path))
	}

	for _, path := range opts.Paths {
		if ctx.Err() != nil {
			break
		}
		abs, err := filepath.Abs(path)
		if err != nil {
			scanProblem(path, err)
			continue
		}
		info, err := os.Lstat(abs) // Lstat: a link is renamed, never followed
		if err != nil {
			scanProblem(path, err)
			continue
		}
		if keep(info.Name(), info.IsDir()) {
			add(filepath.Dir(abs), info)
		}
	}

	var list func(dir string)
	list = func(dir string) {
		if ctx.Err() != nil {
			return
		}
		entries, err := os.ReadDir(dir)
		if err != nil {
			scanProblem(dir, err)
			return
		}
		var subfolders []string
		for _, entry := range entries {
			name := entry.Name()
			if !sel.Hidden && IsHidden(entry) {
				continue
			}
			if entry.IsDir() && sel.Recursive && !isPackage(name) {
				subfolders = append(subfolders, filepath.Join(dir, name))
			}
			if !keep(name, entry.IsDir()) {
				continue
			}
			info, err := entry.Info()
			if err != nil {
				scanProblem(filepath.Join(dir, name), err)
				continue
			}
			add(dir, info)
		}
		for _, sub := range subfolders {
			list(sub)
		}
	}
	for _, dir := range opts.In {
		abs, err := filepath.Abs(dir)
		if err != nil {
			scanProblem(dir, err)
			continue
		}
		list(abs)
	}

	// One listing per folder that holds an item, for the collision checks.
	for i := range in.Files {
		dir := in.Files[i].Dir
		if _, done := in.Folders[dir]; done || ctx.Err() != nil {
			continue
		}
		folder := Folder{CaseSensitive: defaultCaseSensitive()}
		if entries, err := os.ReadDir(dir); err == nil {
			folder.Names = make([]string, len(entries))
			for j, entry := range entries {
				folder.Names[j] = entry.Name()
			}
			folder.CaseSensitive = probeCaseSensitive(dir, folder.Names)
		}
		in.Folders[dir] = folder
	}
	in.Files = spellAsOnDisk(in.Files, in.Folders)
	if err := ctx.Err(); err != nil {
		ps = append(ps, problem("scan.cancelled", "",
			Message{"problem.scan.cancelled", "Reading the files was cancelled", "Shown when the listing of the folder's files is cancelled before it ends."}))
	}
	return in, ps
}

// spellAsOnDisk gives each item the name its folder lists it under. A path
// typed by hand can differ from it in case or Unicode form and still find
// the file; kept as typed, the rename and its undo would start from a name
// the file never had, and the same file could be in the list twice.
func spellAsOnDisk(files []FileEntry, folders map[string]Folder) []FileEntry {
	type spelling struct {
		exact  map[string]bool
		folded map[string][]string
	}
	fold := cases.Fold()
	key := func(name string) string { return strings.ToLower(fold.String(norm.NFC.String(name))) }
	spellings := map[string]*spelling{}
	seen := make(map[string]bool, len(files))
	out := files[:0]
	for _, file := range files {
		sp := spellings[file.Dir]
		if sp == nil {
			names := folders[file.Dir].Names
			sp = &spelling{exact: make(map[string]bool, len(names)), folded: map[string][]string{}}
			for _, name := range names {
				sp.exact[name] = true
			}
			spellings[file.Dir] = sp
		}
		if len(sp.exact) > 0 && !sp.exact[file.Name] {
			if len(sp.folded) == 0 {
				for name := range sp.exact {
					sp.folded[key(name)] = append(sp.folded[key(name)], name)
				}
			}
			if typed, err := os.Lstat(filepath.Join(file.Dir, file.Name)); err == nil {
				for _, name := range sp.folded[key(file.Name)] {
					if listed, err := os.Lstat(filepath.Join(file.Dir, name)); err == nil && os.SameFile(typed, listed) {
						file.Name = name
						break
					}
				}
			}
		}
		if path := filepath.Join(file.Dir, file.Name); !seen[path] {
			seen[path] = true
			out = append(out, file)
		}
	}
	return out
}

// probeCaseSensitive finds out whether a folder tells "a" from "A", by
// looking up an existing name in the other case. A network folder follows
// its server, so the answer is per folder, not per system.
func probeCaseSensitive(dir string, names []string) bool {
	// A name of plain characters first. One with other letters can mislead:
	// FAT on macOS does not find such a name in its other case, though it
	// ignores case, which looks like a folder that tells case apart.
	for _, plain := range []bool{true, false} {
		for _, name := range names {
			other := swapPlainCase(name)
			if other == name || isPlain(name) != plain {
				continue
			}
			original, err := os.Lstat(filepath.Join(dir, name))
			if err != nil {
				continue
			}
			swapped, err := os.Lstat(filepath.Join(dir, other))
			if err != nil {
				return true // the other spelling does not exist
			}
			return !os.SameFile(original, swapped)
		}
	}
	return defaultCaseSensitive()
}

// isPlain reports whether a name has only the characters of ASCII.
func isPlain(name string) bool {
	for i := 0; i < len(name); i++ {
		if name[i] >= 0x80 {
			return false
		}
	}
	return true
}

func swapCase(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case unicode.IsUpper(r):
			return unicode.ToLower(r)
		case unicode.IsLower(r):
			return unicode.ToUpper(r)
		}
		return r
	}, s)
}

// swapPlainCase changes the case of the letters A to Z only. Every system
// that ignores case agrees on those; on other letters they differ (on APFS
// the Turkish dotless i is not the lower case of I), which the probe would
// mistake for a folder that tells case apart.
func swapPlainCase(s string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r >= 'A' && r <= 'Z':
			return r + 'a' - 'A'
		case r >= 'a' && r <= 'z':
			return r - 'a' + 'A'
		}
		return r
	}, s)
}

// IsHidden reports whether a listing leaves an item out by default: its
// name says so, or on Windows its hidden attribute does. Anything that
// lists a folder for people should ask here, so that all agree.
func IsHidden(entry fs.DirEntry) bool {
	return isHidden(entry.Name()) || hiddenAttribute(entry)
}

// hiddenAttribute reads the system's own mark for a hidden item. Tests
// replace it.
var hiddenAttribute = hasHiddenAttribute

// isHidden reports whether a listing should skip the name by default.
func isHidden(name string) bool {
	return strings.HasPrefix(name, ".") || (runtime.GOOS == "windows" && strings.EqualFold(name, "desktop.ini")) || strings.EqualFold(name, "Thumbs.db")
}

// compileMasks turns "*.jpg;*.png" into patterns. Masks ignore case, as
// file masks usually do.
func compileMasks(masks string) []*regexp.Regexp {
	var out []*regexp.Regexp
	for _, mask := range strings.Split(masks, ";") {
		mask = strings.TrimSpace(mask)
		if mask == "" {
			continue
		}
		var b strings.Builder
		b.WriteString("(?is)^")
		for _, r := range mask {
			switch r {
			case '*':
				b.WriteString(".*")
			case '?':
				b.WriteString(".")
			default:
				b.WriteString(regexp.QuoteMeta(string(r)))
			}
		}
		b.WriteString("$")
		out = append(out, regexp.MustCompile(b.String()))
	}
	return out
}

func matchesAny(masks []*regexp.Regexp, name string) bool {
	for _, re := range masks {
		if re.MatchString(name) {
			return true
		}
	}
	return false
}

// cause strips the path that os errors repeat.
func cause(err error) error {
	switch e := err.(type) { //nolint:errorlint // the error itself: one wrapped in another keeps its words
	case *os.PathError:
		return e.Err
	case *os.LinkError:
		return e.Err
	case *osLinkError:
		return e.err
	}
	return err
}
