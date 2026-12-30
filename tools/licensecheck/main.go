// Command licensecheck lists the licence of every module that is linked
// into the given packages and fails on any that is not allowed.
//
// The project rule is no GPL or AGPL, so the app can be distributed or
// sold. LGPL and MPL are flagged, since they add duties. A module whose
// licence cannot be recognised fails too, so nothing slips in unread.
//
//	go run ./tools/licensecheck [-notices FILE] PACKAGES...
package main

import (
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

type verdict int

const (
	allowed verdict = iota
	flagged
	refused
)

// kinds are checked in order; the first phrase found wins.
var kinds = []struct {
	name    string
	phrase  string
	verdict verdict
}{
	{"AGPL", "GNU AFFERO GENERAL PUBLIC LICENSE", refused},
	{"LGPL", "GNU LESSER GENERAL PUBLIC LICENSE", flagged},
	{"LGPL", "GNU LIBRARY GENERAL PUBLIC LICENSE", flagged},
	{"GPL", "GNU GENERAL PUBLIC LICENSE", refused},
	{"MPL-2.0", "Mozilla Public License", flagged},
	{"Apache-2.0", "Apache License", allowed},
	{"MIT", "Permission is hereby granted, free of charge", allowed},
	{"ISC", "Permission to use, copy, modify, and/or distribute this software", allowed},
	{"ISC", "Permission to use, copy, modify, and distribute this software", allowed},
	{"BSD", "Redistribution and use in source and binary forms", allowed},
	{"Unlicense", "This is free and unencumbered software released into the public domain", allowed},
	{"CC0-1.0", "CC0 1.0 Universal", allowed},
}

func main() {
	notices := flag.String("notices", "", "write the third-party licence texts to this file")
	flag.Parse()
	if flag.NArg() == 0 {
		fmt.Fprintln(os.Stderr, "usage: licensecheck [-notices FILE] PACKAGES...")
		os.Exit(2)
	}
	// What is linked differs per system, so look at each system that ships.
	// The Linux app is the build without a C compiler: -tags purego.
	modules := map[string][2]string{} // path → version, dir
	for _, goos := range []string{"darwin", "windows", "linux"} {
		args := []string{"list", "-deps", "-f", "{{with .Module}}{{if not .Main}}{{.Path}}\t{{.Version}}\t{{.Dir}}{{end}}{{end}}"}
		if goos == "linux" {
			args = append(args, "-tags", "purego")
		}
		cmd := exec.Command("go", append(args, flag.Args()...)...)
		cmd.Env = append(os.Environ(), "GOOS="+goos)
		if goos == "linux" {
			cmd.Env = append(cmd.Env, "CGO_ENABLED=0")
		}
		cmd.Stderr = os.Stderr
		out, err := cmd.Output()
		if err != nil {
			fmt.Fprintln(os.Stderr, "licensecheck: go list failed:", err)
			os.Exit(2)
		}
		for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if parts := strings.Split(line, "\t"); len(parts) == 3 {
				modules[parts[0]] = [2]string{parts[1], parts[2]}
			}
		}
	}
	paths := make([]string, 0, len(modules))
	for path := range modules {
		paths = append(paths, path)
	}
	sort.Strings(paths)

	worst := allowed
	var texts strings.Builder
	vendor := vendorDir()
	for _, path := range paths {
		version, dir := modules[path][0], modules[path][1]
		if dir == "" {
			// With a vendor folder, go list names no folder for a module:
			// its files, the licence among them, are under vendor/.
			dir = filepath.Join(vendor, filepath.FromSlash(path))
		}
		name, text, v := classify(dir)
		mark := "ok"
		switch v {
		case flagged:
			mark = "FLAGGED: adds duties, review before shipping"
		case refused:
			mark = "REFUSED"
		}
		fmt.Printf("%-12s %-40s %-10s %s\n", name, path, version, mark)
		worst = max(worst, v)
		fmt.Fprintf(&texts, "%s %s (%s)\n%s\n\n%s\n\n", path, version, name, strings.Repeat("-", 72), strings.TrimSpace(text))
	}
	// The collections of patterns that the app's library is made from ship
	// with it too, as regexlib/library.json: the same rule, and their texts
	// among the notices. The app's own collection is the app's.
	collections, _ := os.ReadDir(filepath.Join(filepath.Dir(vendor), "regexlib", "sources"))
	for _, collection := range collections {
		if !collection.IsDir() || collection.Name() == "brr" {
			continue
		}
		path := "regexlib/sources/" + collection.Name()
		name, text, v := classify(filepath.Join(filepath.Dir(vendor), filepath.FromSlash(path)))
		mark := "ok"
		switch v {
		case flagged:
			mark = "FLAGGED: adds duties, review before shipping"
		case refused:
			mark = "REFUSED"
		}
		fmt.Printf("%-12s %-40s %-10s %s\n", name, path, "patterns", mark)
		worst = max(worst, v)
		fmt.Fprintf(&texts, "%s (%s): patterns of the pattern library\n%s\n\n%s\n\n", path, name, strings.Repeat("-", 72), strings.TrimSpace(text))
	}
	if *notices != "" {
		if err := os.WriteFile(*notices, []byte(texts.String()), 0o644); err != nil {
			fmt.Fprintln(os.Stderr, "licensecheck:", err)
			os.Exit(2)
		}
	}
	if worst == refused {
		fmt.Fprintln(os.Stderr, "licensecheck: a dependency has a licence that is not allowed, or none that could be recognised")
		os.Exit(1)
	}
}

// vendorDir is the vendor folder of the module the command runs in.
func vendorDir() string {
	out, err := exec.Command("go", "env", "GOMOD").Output()
	if err != nil {
		return "vendor"
	}
	return filepath.Join(filepath.Dir(strings.TrimSpace(string(out))), "vendor")
}

// classify reads the licence files of a module, or of a collection of
// patterns. A NOTICE file beside them is part of the text that ships, as
// the Apache licence asks, and no part of what names the licence.
func classify(dir string) (name, text string, v verdict) {
	entries, _ := os.ReadDir(dir)
	notice := ""
	for _, entry := range entries {
		upper := strings.ToUpper(entry.Name())
		said := strings.HasPrefix(upper, "NOTICE")
		if entry.IsDir() || !(said || strings.HasPrefix(upper, "LICENSE") || strings.HasPrefix(upper, "LICENCE") || strings.HasPrefix(upper, "COPYING")) {
			continue
		}
		data, err := os.ReadFile(filepath.Join(dir, entry.Name()))
		if err != nil {
			continue
		}
		if said {
			notice += string(data) + "\n"
		} else {
			text += string(data) + "\n"
		}
	}
	if text == "" {
		return "none found", "", refused
	}
	defer func() { text += notice }()
	// Compare without line breaks, since licence texts are wrapped.
	flat := strings.Join(strings.Fields(text), " ")
	for _, kind := range kinds {
		if strings.Contains(strings.ToUpper(flat), strings.ToUpper(kind.phrase)) {
			return kind.name, text, kind.verdict
		}
	}
	return "unrecognised", text, refused
}
