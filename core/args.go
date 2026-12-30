package core

import (
	"fmt"
	"slices"
	"strings"
)

// RunOptions are the parts of a command line that are not the chain: what
// to do with it, and where the files come from.
type RunOptions struct {
	Apply     bool
	JSON      bool
	Print     string   // "", "cli", "yaml" or "json"
	Shell     string   // "", "sh" or "powershell"
	In        []string // folders whose contents to rename
	FilesFrom string   // file listing the items, "-" for standard input
	Null      bool     // items in FilesFrom end with a NUL byte
	Help      bool
	Version   bool
}

// Invocation is a parsed command line.
type Invocation struct {
	Protocol *Protocol
	Origins  Origins
	// Paths are the positional arguments: the items to rename.
	Paths []string
	Run   RunOptions
}

// ConfigReader loads the chain named by -c. The CLI passes one that reads
// the disk; importing a pasted command passes nil, which refuses -c.
type ConfigReader func(path string) (*Protocol, Origins, []Problem)

// flagName is the command-line spelling of a protocol name.
func flagName(name string) string { return "--" + strings.ReplaceAll(name, "_", "-") }

func protocolName(flag string) string {
	return strings.ReplaceAll(strings.TrimPrefix(flag, "--"), "-", "_")
}

// pairFlag is the flag of a list-of-pairs attribute: its name in the
// singular, followed by two values.
func pairFlag(f *Field) string { return flagName(strings.TrimSuffix(f.Name, "s")) }

// runFlags are the flags that are not part of the chain. The value says
// whether the flag takes a value.
var runFlags = map[string]bool{
	"--apply": false, "--json": false, "--print": true, "--shell": true,
	"--config": true, "--in": true, "--files-from": true, "--null": false,
	"--help": false, "--version": false,
}

var selectFlags = map[string]bool{
	"--include": true, "--exclude": true, "--kind": true, "--hidden": false, "--recursive": false,
}

// chainFlags are the options of the chain as a whole.
var chainFlags = map[string]bool{"--order-by": true, "--group-by-stem": false}

var stepFlags = map[string]bool{
	"--enabled": false, "--target": true, "--only-if": true, "--within": true,
}

var shortFlags = map[string]string{"-c": "--config", "-0": "--null", "-h": "--help"}

// FromArgs reads the chain out of command-line arguments. Flag order is
// chain order: --<type> starts an action and the flags after it set its
// attributes. Run options and file names are accepted and ignored.
func FromArgs(args []string) (*Protocol, Origins, []Problem) {
	inv, ps := ParseArgs(args, nil)
	return inv.Protocol, inv.Origins, ps
}

// ParseArgs reads a whole command line. Every problem is reported; a
// problem that has no place in the model carries the argument's position
// in Params["arg"], counted from 1.
func ParseArgs(args []string, readConfig ConfigReader) (*Invocation, []Problem) {
	inv := &Invocation{Protocol: &Protocol{Version: Version}, Origins: Origins{}}
	var ps []Problem
	var (
		current     *Step // the action being built
		currentInfo *ActionInfo
		currentPath string
	)
	selectRules := func() *Select {
		if inv.Protocol.Select == nil {
			inv.Protocol.Select = &Select{}
		}
		return inv.Protocol.Select
	}
	argProblem := func(i int, code string, says Message, a ...any) {
		ps = append(ps, problem(code, "", says, a...).with("arg", i+1).with("flag", args[i]))
	}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			inv.Paths = append(inv.Paths, args[i+1:]...)
			break
		}
		if long, ok := shortFlags[arg]; ok {
			arg = long
		}
		if !strings.HasPrefix(arg, "--") {
			if strings.HasPrefix(arg, "-") && len(arg) > 1 {
				argProblem(i, "flag.unknown",
					Message{"problem.flag.unknown.option", "Unknown option {flag}", "Pasted command: a word that begins with a dash is no option of the app; {flag} is that word, such as --colour."},
					"flag", arg)
				continue
			}
			inv.Paths = append(inv.Paths, arg)
			continue
		}
		flagAt := i
		flag, inline, hasInline := strings.Cut(arg, "=")
		// value returns the flag's value: after "=", or the next argument.
		value := func() (string, bool) {
			if hasInline {
				return inline, true
			}
			if i+1 >= len(args) {
				argProblem(flagAt, "flag.value_missing",
					Message{"problem.flag.value_missing.value", "{flag} needs a value", "Pasted command: an option that takes a value is the last word; {flag} is the option, such as --target."},
					"flag", flag)
				return "", false
			}
			i++
			return args[i], true
		}
		// boolean reads --flag, --flag=true or --flag=false.
		boolean := func() (bool, bool) {
			switch {
			case !hasInline || inline == "true":
				return true, true
			case inline == "false":
				return false, true
			}
			argProblem(flagAt, "flag.value",
				Message{"problem.flag.value.bool", "{flag} takes only =true or =false", "Pasted command: an on/off option has another value after =; {flag} is the option, such as --wildcards; =true and =false stay as written."},
				"flag", flag)
			return false, false
		}
		name := protocolName(flag)

		// 1. An attribute of the current action wins over everything else.
		if current != nil {
			if f := currentInfo.Field(name); f != nil && f.Kind != KindPairs {
				path := currentPath + pointer(name)
				inv.Origins[path] = Origin{Arg: flagAt + 1}
				var text string
				if f.Kind == KindBool {
					b, ok := boolean()
					if !ok {
						continue
					}
					text = fmt.Sprint(b)
				} else {
					v, ok := value()
					if !ok {
						continue
					}
					text = v
				}
				if err := f.Set(current.Action, text); err != nil {
					ps = append(ps, problem("field.type", path,
						Message{"problem.field.type.reason", "{field} {error}", "A value cannot be read as what its field takes; {field} is the field's name or its option, such as --width, {error} what it must be."},
						"field", flag, "error", err).with("value", text))
				}
				continue
			}
			if f := pairField(currentInfo, flag); f != nil {
				path := currentPath + pointer(f.Name)
				inv.Origins[path+pointer(len(f.Pairs(current.Action)))] = Origin{Arg: flagAt + 1}
				if hasInline || i+2 >= len(args) {
					argProblem(flagAt, "flag.value_missing",
						Message{"problem.flag.value_missing.pair", "{flag} needs two values: the text and what replaces it", "Pasted command: the option of a pair lacks its two values; {flag} is the option, such as --pair."},
						"flag", flag)
					continue
				}
				f.SetPairs(current.Action, append(f.Pairs(current.Action), Pair{args[i+1], args[i+2]}))
				i += 2
				continue
			}
		}

		switch {
		// 2. Attributes every action has.
		case stepFlags[flag] || flag == "--enabled":
			if current == nil {
				argProblem(flagAt, "flag.no_action",
					Message{"problem.flag.no_action.any", "{flag} must come after an action such as --replace", "Pasted command: an option that every action takes comes before any action; {flag} is the option, such as --target; --replace stays as written."},
					"flag", flag)
				if stepFlags[flag] {
					value()
				}
				continue
			}
			path := currentPath + pointer(name)
			inv.Origins[path] = Origin{Arg: flagAt + 1}
			if flag == "--enabled" {
				if b, ok := boolean(); ok {
					current.Enabled = b
				}
				continue
			}
			v, ok := value()
			if !ok {
				continue
			}
			switch flag {
			case "--target":
				current.Target = Target(v)
			case "--only-if":
				current.OnlyIf = v
			case "--within":
				current.Within = v
			}

		// 3. Selection rules.
		case flag == "--hidden" || flag == "--recursive":
			b, ok := boolean()
			if !ok {
				continue
			}
			inv.Origins[pointer("select", name)] = Origin{Arg: flagAt + 1}
			if flag == "--hidden" {
				selectRules().Hidden = b
			} else {
				selectRules().Recursive = b
			}
		case selectFlags[flag]:
			v, ok := value()
			if !ok {
				continue
			}
			inv.Origins[pointer("select", name)] = Origin{Arg: flagAt + 1}
			switch flag {
			case "--include":
				selectRules().Include = v
			case "--exclude":
				selectRules().Exclude = v
			case "--kind":
				selectRules().Kind = v
			}

		case flag == "--order-by":
			v, ok := value()
			if !ok {
				continue
			}
			inv.Origins["/order_by"] = Origin{Arg: flagAt + 1}
			inv.Protocol.OrderBy = v
		case flag == "--group-by-stem":
			b, ok := boolean()
			if !ok {
				continue
			}
			inv.Origins["/group_by_stem"] = Origin{Arg: flagAt + 1}
			inv.Protocol.GroupByStem = b

		// 4. Run options.
		case flag == "--config":
			path, ok := value()
			if !ok {
				continue
			}
			if readConfig == nil {
				argProblem(flagAt, "flag.config",
					Message{"problem.flag.config", "A config file cannot be read here; paste its contents instead", "Pasted command: it names a file of rules with -c or --config, which the window does not open."})
				continue
			}
			loaded, origins, loadProblems := readConfig(path)
			offset := len(inv.Protocol.Actions)
			for p, o := range origins {
				key := shiftActions(p, offset)
				if _, set := inv.Origins[key]; set && !strings.HasPrefix(key, "/actions/") {
					continue // a flag before -c set this value, and it wins
				}
				inv.Origins[key] = o
			}
			for _, p := range loadProblems {
				p.Path = shiftActions(p.Path, offset)
				ps = append(ps, p)
			}
			if loaded != nil {
				inv.Protocol.Actions = append(inv.Protocol.Actions, loaded.Actions...)
				if loaded.Version != Version {
					inv.Protocol.Version = loaded.Version // Compile refuses it
				}
				if from := loaded.Select; from != nil {
					// Rule by rule: a flag given before -c wins, the rest come from the file.
					to := selectRules()
					if to.Include == "" {
						to.Include = from.Include
					}
					if to.Exclude == "" {
						to.Exclude = from.Exclude
					}
					if to.Kind == "" {
						to.Kind = from.Kind
					}
					to.Hidden = to.Hidden || from.Hidden
					to.Recursive = to.Recursive || from.Recursive
				}
				if inv.Protocol.OrderBy == "" {
					inv.Protocol.OrderBy = loaded.OrderBy
				}
				inv.Protocol.GroupByStem = inv.Protocol.GroupByStem || loaded.GroupByStem
			}
			current, currentInfo = nil, nil
		case flag == "--print" || flag == "--shell" || flag == "--in" || flag == "--files-from":
			v, ok := value()
			if !ok {
				continue
			}
			switch flag {
			case "--print":
				if !slices.Contains([]string{"cli", "yaml", "json"}, v) {
					argProblem(flagAt, "flag.value",
						Message{"problem.flag.value.print", "--print takes cli, yaml or json", "Pasted command: the --print option has a value other than cli, yaml or json; these words stay as written."})
				}
				inv.Run.Print = v
			case "--shell":
				if !slices.Contains([]string{"sh", "powershell"}, v) {
					argProblem(flagAt, "flag.value",
						Message{"problem.flag.value.shell", "--shell takes sh or powershell", "Pasted command: the --shell option has a value other than sh or powershell; these words stay as written."})
				}
				inv.Run.Shell = v
			case "--in":
				inv.Run.In = append(inv.Run.In, v)
			case "--files-from":
				inv.Run.FilesFrom = v
			}
		case flag == "--apply" || flag == "--json" || flag == "--null" || flag == "--help" || flag == "--version":
			b, ok := boolean()
			if !ok {
				continue
			}
			switch flag {
			case "--apply":
				inv.Run.Apply = b
			case "--json":
				inv.Run.JSON = b
			case "--null":
				inv.Run.Null = b
			case "--help":
				inv.Run.Help = b
			case "--version":
				inv.Run.Version = b
			}

		// 5. A new action.
		default:
			info, ok := Lookup(name)
			if !ok {
				if current != nil {
					if f := currentInfo.Field(name); f != nil && f.Kind == KindPairs {
						argProblem(flagAt, "flag.unknown",
							Message{"problem.flag.unknown.pairs", "{flag} is written {pair} FROM TO, once for each pair", "Pasted command: a list of pairs is given with the wrong option; {flag} is the option typed (--pairs), {pair} the right one (--pair)."},
							"flag", flag, "pair", pairFlag(f))
						continue
					}
				}
				if owner := fieldOwner(name); owner != "" && current != nil {
					argProblem(flagAt, "flag.unknown",
						Message{"problem.flag.unknown.other_action", "{flag} is not an option of {action}; it belongs to {owner}", "Pasted command: an option follows an action it is not for; {flag} is the option (--wildcards), {action} that action (--regex), {owner} its own action (--replace)."},
						"flag", flag, "action", flagName(currentInfo.Type), "owner", flagName(owner))
				} else if owner != "" {
					argProblem(flagAt, "flag.no_action",
						Message{"problem.flag.no_action.own", "{flag} must come after {action}", "Pasted command: an option of an action comes before any action; {flag} is the option, such as --wildcards, {action} its action, such as --replace."},
						"flag", flag, "action", flagName(owner))
				} else {
					argProblem(flagAt, "flag.unknown",
						Message{"problem.flag.unknown.option", "Unknown option {flag}", "Pasted command: a word that begins with a dash is no option of the app; {flag} is that word, such as --colour."},
						"flag", flag)
				}
				continue
			}
			inv.Protocol.Actions = append(inv.Protocol.Actions, NewStep(info.New()))
			index := len(inv.Protocol.Actions) - 1
			current, currentInfo = &inv.Protocol.Actions[index], info
			currentPath = pointer("actions", index)
			inv.Origins[currentPath] = Origin{Arg: flagAt + 1}
			primary := info.PrimaryField()
			if primary == nil {
				if hasInline {
					argProblem(flagAt, "flag.value",
						Message{"problem.flag.value.none", "{flag} takes no value", "Pasted command: an action that has no main value is written with = and a value; {flag} is the action's option, such as --crop."},
						"flag", flag)
				}
				continue
			}
			path := currentPath + pointer(primary.Name)
			inv.Origins[path] = Origin{Arg: flagAt + 1}
			// An action takes the next word as its value, also when the value
			// has a default. "--" is the way to leave it out: it ends the
			// options, so it is not that value.
			if !hasInline && primary.Default != "" && i+1 < len(args) && args[i+1] == "--" {
				continue
			}
			v, ok := value()
			if !ok {
				continue
			}
			if err := primary.Set(current.Action, v); err != nil {
				ps = append(ps, problem("field.type", path,
					Message{"problem.field.type.reason", "{field} {error}", "A value cannot be read as what its field takes; {field} is the field's name or its option, such as --width, {error} what it must be."},
					"field", flag, "error", err).with("value", v))
			}
		}
	}
	return inv, ps
}

// pairField finds the list-of-pairs attribute a flag names, if any.
func pairField(info *ActionInfo, flag string) *Field {
	for i := range info.Fields {
		if f := &info.Fields[i]; f.Kind == KindPairs && pairFlag(f) == flag {
			return f
		}
	}
	return nil
}

// fieldOwner names an action type that has the attribute, for a hint.
func fieldOwner(name string) string {
	for _, info := range Actions() {
		if info.Field(name) != nil {
			return info.Type
		}
	}
	return ""
}

// shiftActions renumbers /actions/N paths after chains are joined.
func shiftActions(path string, offset int) string {
	rest, ok := strings.CutPrefix(path, "/actions/")
	if !ok || offset == 0 {
		return path
	}
	index, tail, _ := strings.Cut(rest, "/")
	n := 0
	if _, err := fmt.Sscanf(index, "%d", &n); err != nil {
		return path
	}
	out := pointer("actions", n+offset)
	if tail != "" {
		out += "/" + tail
	}
	return out
}

// ToArgs writes a chain as command-line arguments, in canonical form: only
// values that differ from their defaults.
func ToArgs(p *Protocol) []string {
	var args []string
	if s := p.Select; !s.isZero() {
		if s.Include != "" {
			args = append(args, "--include", s.Include)
		}
		if s.Exclude != "" {
			args = append(args, "--exclude", s.Exclude)
		}
		if s.Kind != "" && s.Kind != KindBoth {
			args = append(args, "--kind", s.Kind)
		}
		if s.Hidden {
			args = append(args, "--hidden")
		}
		if s.Recursive {
			args = append(args, "--recursive")
		}
	}
	if p.OrderBy != "" {
		args = append(args, "--order-by", p.OrderBy)
	}
	if p.GroupByStem {
		args = append(args, "--group-by-stem")
	}
	for _, step := range p.Actions {
		if step.Action == nil {
			continue
		}
		info, ok := Lookup(step.Action.Type())
		if !ok {
			args = append(args, flagName(step.Action.Type())) // an unknown type has no flags
			continue
		}
		primary := info.PrimaryField()
		switch {
		case primary == nil:
			args = append(args, flagName(info.Type))
		case primary.Default != "" && primary.Get(step.Action) == "--":
			// As a word of its own, "--" would end the options here.
			args = append(args, flagName(info.Type)+"=--")
		default:
			args = append(args, flagName(info.Type), primary.Get(step.Action))
		}
		for i := range info.Fields {
			f := &info.Fields[i]
			if f == primary || f.IsDefault(step.Action) {
				continue
			}
			switch f.Kind {
			case KindBool:
				if f.Get(step.Action) == "true" {
					args = append(args, flagName(f.Name))
				} else {
					args = append(args, flagName(f.Name)+"=false")
				}
			case KindPairs:
				for _, pair := range f.Pairs(step.Action) {
					args = append(args, pairFlag(f), pair.From, pair.To)
				}
			default:
				args = append(args, flagName(f.Name), f.Get(step.Action))
			}
		}
		if step.Target != "" && step.Target != TargetName {
			args = append(args, "--target", string(step.Target))
		}
		if step.OnlyIf != "" {
			args = append(args, "--only-if", step.OnlyIf)
		}
		if step.Within != "" {
			args = append(args, "--within", step.Within)
		}
		if !step.Enabled {
			args = append(args, "--enabled=false")
		}
	}
	return args
}
