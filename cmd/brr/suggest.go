package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"brr/ai"
	"brr/core"
)

// models lists the models of this computer. This program fetches nothing:
// a model that is not here yet is downloaded from the app, which asks first.
var models = func() []ai.Provider { return ai.Providers(ai.Dir(core.StateDir()), nil) }

// suggest asks a model on this computer for the actions that do what a
// request says, and prints them as a config file or as a command. It
// renames nothing: what it prints is run like any other chain.
func (a *app) suggest(args []string) int {
	model, notation, list := "", "yaml", false
	var in, words []string
	for i := 0; i < len(args); i++ {
		name, value, joined := strings.Cut(args[i], "=")
		switch name {
		case "--":
			words = append(words, args[i+1:]...)
			i = len(args)
			continue
		case "--models":
			list = true
			continue
		case "--model", "--print", "--in":
			if !joined {
				if i+1 >= len(args) {
					fmt.Fprintf(a.stderr, "error: %s needs a value\n", name)
					return exitUsage
				}
				i++
				value = args[i]
			}
			switch name {
			case "--model":
				model = value
			case "--print":
				notation = value
			default:
				in = append(in, value)
			}
			continue
		}
		if strings.HasPrefix(args[i], "-") && args[i] != "-" {
			fmt.Fprintf(a.stderr, "error: unknown option %s\n", args[i])
			return exitUsage
		}
		words = append(words, args[i])
	}
	if notation != "yaml" && notation != "json" && notation != "cli" {
		fmt.Fprintf(a.stderr, "error: --print takes yaml, json or cli, not %q\n", notation)
		return exitUsage
	}

	offered := models()
	if list {
		for _, p := range offered {
			info := p.Info()
			fmt.Fprintf(a.stdout, "%-18s %-20s %s\n", info.ID, info.Name, said(p.Status()))
		}
		return exitOK
	}
	if len(words) == 0 || strings.TrimSpace(words[0]) == "" {
		fmt.Fprintf(a.stderr, "error: say what the names should become: %s suggest \"REQUEST\" [FILE...]\n", core.ProgramName)
		return exitUsage
	}

	// The names the model sees as examples: the items named, and what the folders hold.
	var names []string
	for _, path := range words[1:] {
		names = append(names, filepath.Base(path))
	}
	for _, folder := range in {
		entries, err := os.ReadDir(folder)
		if err != nil {
			fmt.Fprintln(a.stderr, "error:", err)
			return exitUsage
		}
		for _, entry := range entries {
			names = append(names, entry.Name())
		}
	}

	var chosen ai.Provider
	if model != "" {
		if chosen = ai.Find(offered, model); chosen == nil {
			fmt.Fprintf(a.stderr, "error: there is no model called %s. \"%s suggest --models\" lists them\n", model, core.ProgramName)
			return exitUsage
		}
	} else {
		for _, p := range offered {
			if p.Status().State == ai.Ready {
				chosen = p
				break
			}
		}
		if chosen == nil {
			fmt.Fprintf(a.stderr, "error: no model is ready on this computer. The app downloads one, under Create with AI; \"%s suggest --models\" lists them\n", core.ProgramName)
			return exitFailed
		}
	}
	if status := chosen.Status(); status.State != ai.Ready {
		fmt.Fprintf(a.stderr, "error: %s is %s\n", chosen.Info().Name, said(status))
		return exitFailed
	}

	got, err := ai.Suggest(a.ctx, chosen, ai.Request{Text: words[0], Names: names})
	if err != nil {
		fmt.Fprintln(a.stderr, "error:", err)
		return exitFailed
	}
	chain := &core.Protocol{Version: core.Version, Actions: got.Chain.Actions}
	// What the rules do, in plain words. Not on the standard output: that
	// is the config file, and nothing else.
	for i, step := range chain.Actions {
		fmt.Fprintf(a.stderr, "%d. %s\n", i+1, ai.Describe(step))
	}
	if notation == "cli" {
		fmt.Fprintln(a.stdout, core.ToCommandLine(chain, core.DefaultShell()))
		return exitOK
	}
	format := core.YAML
	if notation == "json" {
		format = core.JSON
	}
	if err := core.Save(a.stdout, chain, format); err != nil {
		fmt.Fprintln(a.stderr, "error:", err)
		return exitFailed
	}
	return exitOK
}

// said puts the state of a model in words.
func said(status ai.Status) string {
	switch status.State {
	case ai.Ready:
		return "ready"
	case ai.NeedsDownload:
		size := ""
		if status.Download != nil {
			size = " (" + ai.Size(status.Download.Bytes) + ")"
		}
		return "not downloaded" + size + ": the app downloads it, under Create with AI"
	}
	if status.Why != "" {
		return "not available: " + strings.TrimSpace(status.Why+" "+status.Fix)
	}
	return "not available"
}
