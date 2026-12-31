// Command brr renames files in bulk by applying a chain of actions.
//
// The command line is one notation for the chain; `--print yaml` turns it
// into a config file and `-c file --print cli` turns one back.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strings"

	"brr/core"
)

// version is set at build time.
var version = "dev"

// Exit codes.
const (
	exitOK        = 0
	exitFailed    = 1 // a rename failed part-way
	exitUsage     = 2 // bad options or a bad chain
	exitConflicts = 3 // the new names clash; nothing was changed
)

// The kinds of line that --json prints. Each line names its kind in
// "type", so a reader need not guess it from the other keys.
const (
	lineItem    = "item"    // one file: its name, the name it would get, and what is wrong with that
	lineProblem = "problem" // something wrong with the chain, or with finding the files
	lineRename  = "rename"  // what --apply did
	lineUndo    = "undo"    // what undo did
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	code := run(ctx, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	stop()
	os.Exit(code)
}

type app struct {
	ctx    context.Context
	stdin  io.Reader
	stdout io.Writer
	stderr io.Writer
	args   []string
	json   bool
}

func run(ctx context.Context, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	a := &app{ctx: ctx, stdin: stdin, stdout: stdout, stderr: stderr, args: args}
	if len(args) > 0 {
		switch args[0] {
		case "help":
			a.usage()
			return exitOK
		case "version":
			fmt.Fprintln(stdout, core.ProgramName, version)
			return exitOK
		case "schema":
			stdout.Write(core.Schema())
			return exitOK
		case "actions":
			a.listActions()
			return exitOK
		case "undo":
			return a.undo(args[1:])
		case "suggest":
			return a.suggest(args[1:]) // suggest.go
		case "gui":
			return a.gui(args[1:]) // gui.go
		}
	}

	inv, problems := core.ParseArgs(args, readConfig)
	a.json = inv.Run.JSON
	switch {
	case inv.Run.Help:
		a.usage()
		return exitOK
	case inv.Run.Version:
		fmt.Fprintln(stdout, core.ProgramName, version)
		return exitOK
	}
	// Report everything at once: what could not be read, and what is wrong
	// with what could. A value that failed to parse is not reported twice.
	reported := map[string]bool{}
	for _, p := range problems {
		reported[p.Path] = true
		if p.Code == "action.type_missing" || p.Code == "action.shape" {
			reported[p.Path+"/type"] = true // validation says the same of the type
		}
	}
	_, validation := core.Compile(inv.Protocol)
	for _, p := range validation {
		if !reported[p.Path] {
			problems = append(problems, p)
		}
	}
	a.report(problems, inv.Origins)
	if core.HasErrors(problems) {
		return exitUsage
	}

	if inv.Run.Print != "" {
		return a.print(inv)
	}

	chain, _ := core.Compile(inv.Protocol)
	paths, err := a.paths(inv)
	if err != nil {
		fmt.Fprintln(stderr, "error:", err)
		return exitUsage
	}
	for _, path := range append(append([]string{}, paths...), inv.Run.In...) {
		if path == "" {
			fmt.Fprintln(stderr, "error: a file or folder name is empty")
			return exitUsage
		}
	}
	for _, path := range paths {
		// "." is a way to the folder, not its name. Renaming the folder the
		// shell stands in is rarely what was meant.
		if name := filepath.Base(path); name == "." || name == ".." {
			fmt.Fprintf(stderr, "error: cannot rename %s: give the folder's own name, or --in %s for what is in it\n", path, path)
			return exitUsage
		}
	}
	if len(paths) == 0 && len(inv.Run.In) == 0 {
		switch {
		case inv.Run.FilesFrom != "":
			a.say("Nothing to rename.") // an empty list, as a search that found nothing gives
			return exitOK
		case len(args) == 0:
			a.usage()
		default:
			fmt.Fprintln(stderr, "error: no files given. Name them after the options, or use --in FOLDER")
		}
		return exitUsage
	}
	input, scanProblems := core.Scan(ctx, core.ScanOptions{Paths: paths, In: inv.Run.In, Select: inv.Protocol.Select})
	a.report(scanProblems, nil)
	if core.HasErrors(scanProblems) {
		return exitUsage
	}
	chain.Prepare(ctx, &input) // what tokens read from inside the files, such as a song's tags
	plan := chain.Preview(input)
	a.report(plan.Warnings, inv.Origins)
	a.showPlan(&plan)

	conflicts := 0
	for i := range plan.Items {
		if core.HasErrors(plan.Items[i].Issues) {
			conflicts++
		}
	}
	changes, updates := plan.Changes(), plan.Updates()
	if conflicts > 0 {
		a.say("%d of %d items cannot be renamed. Nothing was changed.", conflicts, len(plan.Items))
		return exitConflicts
	}
	if !inv.Run.Apply {
		switch {
		case changes == 0 && updates == 0:
			a.say("Nothing to rename: %d items keep their names.", len(plan.Items))
		case updates == 0:
			a.say("%d of %d items would be renamed. Add --apply to rename them.", changes, len(plan.Items))
		default:
			a.say("%d of %d items would be renamed and the tags of %d written. Add --apply to do it.", changes, len(plan.Items), updates)
			a.say("This writes into the files: keep a copy of them.")
		}
		return exitOK
	}
	report := core.Apply(ctx, &plan, core.ApplyOptions{})
	if a.json {
		a.writeJSON(struct { // its problems are inside it
			Type string `json:"type"`
			core.ApplyReport
		}{lineRename, report})
	} else {
		a.report(report.Problems, nil)
	}
	if !report.OK() {
		if report.Journal == "" {
			a.say("Nothing was renamed.")
		} else if report.RolledBack {
			a.say("Stopped. The names already changed were put back; nothing is renamed.")
		} else {
			a.say("Stopped part-way. Run `%s undo %s` once the cause is fixed.", core.ProgramName, report.Journal)
		}
		return exitFailed
	}
	switch {
	case changes == 0 && updates == 0:
		a.say("Nothing to rename.")
	case updates == 0:
		a.say("Renamed %d items. Undo with: %s undo", report.Renamed, core.ProgramName)
	default:
		a.say("Renamed %d items and wrote the tags of %d. Undo with: %s undo", report.Renamed, report.Updated, core.ProgramName)
	}
	return exitOK
}

// say prints a line for people. With --json it goes to standard error, so
// standard output stays machine-readable.
func (a *app) say(format string, args ...any) {
	out := a.stdout
	if a.json {
		out = a.stderr
	}
	fmt.Fprintf(out, format+"\n", args...)
}

func (a *app) writeJSON(v any) {
	data, err := json.Marshal(v)
	if err != nil {
		fmt.Fprintln(a.stderr, "error:", err)
		return
	}
	fmt.Fprintf(a.stdout, "%s\n", data)
}

func readConfig(path string) (*core.Protocol, core.Origins, []core.Problem) {
	file, err := os.Open(path)
	if err != nil {
		return nil, nil, []core.Problem{{Code: "config.read", Severity: core.SeverityError,
			Message: fmt.Sprintf("Cannot read %s: %v", path, err), File: -1}}
	}
	defer file.Close()
	return core.Load(file, core.FormatOf(path), path)
}

// report prints problems where the user can act on them: next to the
// flag, or with the file, line and column.
func (a *app) report(problems []core.Problem, origins core.Origins) {
	for _, p := range problems {
		origin, found := origins.Find(p.Path)
		if arg, ok := p.Params["arg"].(int); ok {
			origin, found = core.Origin{Arg: arg}, true
		}
		if a.json {
			line := struct {
				Type string `json:"type"`
				core.Problem
				Origin *core.Origin `json:"origin,omitempty"`
			}{Type: lineProblem, Problem: p}
			if found {
				line.Origin = &origin
			}
			a.writeJSON(line)
			continue
		}
		var where string
		switch {
		case found && origin.File != "" && origin.Line > 0:
			where = fmt.Sprintf("%s:%d:%d: ", origin.File, origin.Line, origin.Column)
		case found && origin.File != "":
			where = origin.File + ": "
		case found && origin.Arg > 0 && origin.Arg <= len(a.args):
			where = fmt.Sprintf("%s: ", a.flagText(origin.Arg-1))
		}
		fmt.Fprintf(a.stderr, "%s%s: %s\n", where, p.Severity, p.Message)
	}
}

// flagText shows a flag as the user typed it, with its value.
func (a *app) flagText(i int) string {
	flag := a.args[i]
	if strings.Contains(flag, "=") || i+1 >= len(a.args) || strings.HasPrefix(a.args[i+1], "--") {
		return flag
	}
	return flag + " " + a.args[i+1]
}

func (a *app) print(inv *core.Invocation) int {
	switch inv.Run.Print {
	case "cli":
		for _, step := range inv.Protocol.Actions {
			if u, ok := step.Action.(*core.Unknown); ok {
				fmt.Fprintf(a.stderr, "error: the action %q is not known to this version, so the chain cannot be written as a command; use --print yaml\n", u.TypeName)
				return exitUsage
			}
		}
		shell := core.Shell(inv.Run.Shell)
		if shell == "" {
			shell = core.DefaultShell()
		}
		fmt.Fprintln(a.stdout, core.ToCommandLine(inv.Protocol, shell))
	case "yaml", "json":
		format := core.YAML
		if inv.Run.Print == "json" {
			format = core.JSON
		}
		if err := core.Save(a.stdout, inv.Protocol, format); err != nil {
			fmt.Fprintln(a.stderr, "error:", err)
			return exitFailed
		}
	}
	return exitOK
}

// paths gathers the items named on the command line and in --files-from.
func (a *app) paths(inv *core.Invocation) ([]string, error) {
	paths := inv.Paths
	if inv.Run.FilesFrom == "" {
		return paths, nil
	}
	var data []byte
	var err error
	if inv.Run.FilesFrom == "-" {
		data, err = io.ReadAll(a.stdin)
	} else {
		data, err = os.ReadFile(inv.Run.FilesFrom)
	}
	if err != nil {
		return nil, fmt.Errorf("cannot read the file list: %w", err)
	}
	sep := []byte("\n")
	if inv.Run.Null {
		sep = []byte{0}
	}
	for _, line := range bytes.Split(data, sep) {
		if !inv.Run.Null {
			line = bytes.TrimSuffix(line, []byte("\r"))
		}
		if len(line) > 0 {
			paths = append(paths, string(line))
		}
	}
	return paths, nil
}

// showPlan prints the preview: one line per item that changes or has a
// problem, or one JSON object per item.
func (a *app) showPlan(plan *core.Plan) {
	if a.json {
		for i := range plan.Items {
			item := &plan.Items[i]
			a.writeJSON(struct {
				Type string `json:"type"`
				*core.PlanItem
				Changed bool `json:"changed"`
			}{lineItem, item, item.Changed()})
		}
		return
	}
	cwd, _ := os.Getwd()
	manyFolders := false
	for i := range plan.Items {
		if plan.Items[i].Dir != plan.Items[0].Dir {
			manyFolders = true
		}
	}
	w := bufio.NewWriter(a.stdout)
	defer w.Flush()
	for i := range plan.Items {
		item := &plan.Items[i]
		if !item.Changed() && !item.Updated() && len(item.Issues) == 0 {
			continue
		}
		from := item.From
		if manyFolders {
			if rel, err := filepath.Rel(cwd, filepath.Join(item.Dir, item.From)); err == nil {
				from = rel
			} else {
				from = filepath.Join(item.Dir, item.From)
			}
		}
		fmt.Fprintf(w, "%s → %s\n", from, item.To)
		for _, tag := range item.Tags {
			fmt.Fprintf(w, "    %s: %q → %q\n", tag.Field, tag.From, tag.To)
		}
		for _, issue := range item.Issues {
			fmt.Fprintf(w, "    %s: %s\n", issue.Severity, issue.Message)
		}
	}
}

func (a *app) usage() {
	w := a.stdout
	fmt.Fprintf(w, `%[1]s renames files in bulk. It shows what would change; --apply does it.

Usage:
  %[1]s [options] ACTION... [--] FILE...
  %[1]s -c job.yaml --in FOLDER --apply
  %[1]s undo [JOURNAL]        put back the names of the last run, also one made in the app
  %[1]s gui [FOLDER]          open the app's window on a folder: the one the shell is in, if none is named
  %[1]s suggest "REQUEST" [FILE...]   ask a model on this computer for the actions, as a config file
  %[1]s actions               list every action with its options
  %[1]s schema                print the JSON Schema of config files

Actions run in the order given. --ACTION starts one; the options after it
belong to it.

  %[1]s --replace IMG_ --with Photo_ --add-suffix "_{counter:3}" -- *.jpg

Actions:
`, core.ProgramName)
	for _, info := range core.Actions() {
		flag := "--" + strings.ReplaceAll(info.Type, "_", "-")
		if primary := info.PrimaryField(); primary != nil {
			flag += " " + strings.ToUpper(primary.Name)
		}
		fmt.Fprintf(w, "  %-28s %s\n", flag, info.Help)
	}
	fmt.Fprint(w, `
Every action also takes:
  --target name|extension|full Part of the name to edit (default: name, without the extension)
  --only-if REGEX              Skip files whose name does not match
  --within REGEX               Edit only the text the pattern matches
  --enabled=false              Keep the action in the chain but skip it

Files:
  FILE...                      Items to rename
  --                           Ends the options. Use it after an action given without a value: --transliterate -- a.txt
  --in FOLDER                  Rename the contents of a folder (repeatable)
  --files-from FILE            Read item names from a file, or - for standard input
  -0, --null                   Names in --files-from end with a NUL byte
  --include MASK               Keep only names matching a mask such as "*.jpg;*.png"
  --exclude MASK               Leave out names matching a mask
  --kind files|folders|both    What to rename (default: both)
  --hidden                     Include hidden items when listing a folder
  --recursive                  Also list subfolders
  --order-by KEY               Number files by name, modified, created or size; -name reverses
  --group-by-stem              Files that differ only by extension get the same new name

Running:
  --apply                      Rename; without it nothing is changed
  -c, --config FILE            Read actions from a YAML or JSON file
  --print cli|yaml|json        Print the chain in another notation and stop
  --shell sh|powershell        Quoting used by --print cli
  --json                       One JSON object per line; its "type" is item, problem, rename or undo
  -h, --help, --version

Text options read tokens such as {name}, {ext} and {counter:3}; write {{ for
a literal brace. Run "`+core.ProgramName+` actions" for the full list.
`)
}

func (a *app) listActions() {
	w := a.stdout
	for _, info := range core.Actions() {
		flag := "--" + strings.ReplaceAll(info.Type, "_", "-")
		if primary := info.PrimaryField(); primary != nil {
			flag += " " + strings.ToUpper(primary.Name)
		}
		fmt.Fprintf(w, "%s\n    %s\n", flag, info.Help)
		for _, f := range info.Fields {
			name := "--" + strings.ReplaceAll(f.Name, "_", "-")
			switch {
			case f.Primary:
				name = strings.ToUpper(f.Name)
			case f.Kind == core.KindPairs:
				name = "--" + strings.TrimSuffix(strings.ReplaceAll(f.Name, "_", "-"), "s") + " FROM TO"
			case len(f.Enum) > 0:
				name += " " + strings.Join(f.Enum, "|")
			case f.Kind != core.KindBool:
				name += " VALUE"
			}
			help := f.Help
			if f.Default != "" {
				help += " (default: " + f.Default + ")"
			}
			fmt.Fprintf(w, "    %-34s %s\n", name, help)
		}
		fmt.Fprintln(w)
	}
	fmt.Fprintln(w, "Tokens, for any text option:")
	for _, token := range core.Tokens() {
		name := "{" + token.Name + "}"
		help := token.Help
		if token.Option != "" {
			help += "; {" + token.Name + ":…} takes the " + token.Option
		}
		fmt.Fprintf(w, "    %-22s %s\n", name, help)
	}
}
