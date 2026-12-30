package core

import (
	"strings"
	"testing"

	"golang.org/x/text/unicode/norm"
)

// mustLoad reads a YAML chain and fails the test on any problem.
func mustLoad(t *testing.T, yaml string) *Protocol {
	t.Helper()
	p, _, ps := Load(strings.NewReader(yaml), YAML, "test.yaml")
	if len(ps) > 0 {
		t.Fatalf("load: %v", ps)
	}
	return p
}

func mustCompile(t *testing.T, yaml string) *Chain {
	t.Helper()
	chain, ps := Compile(mustLoad(t, yaml))
	if HasErrors(ps) {
		t.Fatalf("compile: %v", ps)
	}
	return chain
}

// must stops the test when a step of its setup fails.
func must(t testing.TB, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// renameAll runs a chain over names and returns the new names.
func renameAll(t *testing.T, yaml string, names ...string) []string {
	t.Helper()
	return renameAllBut(t, yaml, "", names...)
}

// renameAllBut is renameAll for a chain that may give a file a problem
// with this code, such as name.empty where nothing is left of a name.
func renameAllBut(t *testing.T, yaml, code string, names ...string) []string {
	t.Helper()
	chain := mustCompile(t, yaml)
	out := make([]string, len(names))
	run := newRunState()
	for i, name := range names {
		entry := FileEntry{Dir: "/d", Name: strings.TrimSuffix(name, "/"), IsDir: strings.HasSuffix(name, "/")}
		got, ps := chain.rename(newFileCtx(&entry, i, len(names), run))
		for _, p := range ps {
			if p.Code != code {
				t.Fatalf("rename %q: %v", name, ps)
			}
		}
		out[i] = got
	}
	// Once more with every character followed (trace.go): the names are the
	// same, and the marks spell both of them.
	run = newRunState()
	run.track = true
	for i, name := range names {
		entry := FileEntry{Dir: "/d", Name: strings.TrimSuffix(name, "/"), IsDir: strings.HasSuffix(name, "/")}
		ctx := newFileCtx(&entry, i, len(names), run)
		got, _ := chain.rename(ctx)
		if got != out[i] {
			t.Fatalf("rename %q: %q when its characters are followed, %q when not", name, got, out[i])
		}
		checkMarks(t, ctx.tr, entry.Name, got)
	}
	return out
}

// checkMarks fails the test when the marks of a name do not spell the old
// name and the new one, or name a step that is not there.
func checkMarks(t *testing.T, tr *tracer, from, to string) {
	t.Helper()
	if tr == nil {
		t.Fatalf("rename %q: its characters were not followed", from)
	}
	// Every action says how it makes its text.
	if tr.guessed > 0 {
		t.Fatalf("rename %q → %q: %d times a step did not say how it made its text", from, to, tr.guessed)
	}
	if tr.from == nil && tr.to == nil {
		return // nothing to mark
	}
	spell := func(marks []Mark) string {
		var b strings.Builder
		for _, m := range marks {
			if m.Text == "" || m.Step < -1 || (m.Kind == MarkKept && m.Step != -1) {
				t.Fatalf("rename %q: the mark %+v", from, m)
			}
			b.WriteString(m.Text)
		}
		return b.String()
	}
	if got, want := spell(tr.from), norm.NFC.String(from); got != want {
		t.Fatalf("rename %q: the marks of the old name spell %q: %+v", from, got, tr.from)
	}
	if got, want := spell(tr.to), norm.NFC.String(to); got != want {
		t.Fatalf("rename %q → %q: the marks of the new name spell %q: %+v", from, to, got, tr.to)
	}
	for _, m := range tr.from {
		if m.Kind == MarkAdded {
			t.Fatalf("rename %q: the old name has text that was added: %+v", from, tr.from)
		}
	}
	for _, m := range tr.to {
		if m.Kind == MarkRemoved {
			t.Fatalf("rename %q: the new name has text that was removed: %+v", from, tr.to)
		}
	}
}

// actions wraps action lines into a chain.
func actions(lines string) string {
	return "version: 1\nactions:\n" + lines
}

// inYAML writes a text between single quotes, where YAML reads every
// character as itself. Between double quotes the backslashes of a
// Windows path would start an escape.
func inYAML(text string) string {
	return "'" + strings.ReplaceAll(text, "'", "''") + "'"
}

type renameCase struct {
	name  string
	chain string // the actions list, in YAML
	in    string // names, separated by spaces unless sep is set
	want  string
	sep   string
}

func runCases(t *testing.T, cases []renameCase) {
	t.Helper()
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			sep := c.sep
			if sep == "" {
				sep = " "
			}
			got := renameAll(t, actions(c.chain), strings.Split(c.in, sep)...)
			if strings.Join(got, sep) != c.want {
				t.Errorf("\nchain:\n%s\n in:   %s\n got:  %s\n want: %s", c.chain, c.in, strings.Join(got, sep), c.want)
			}
		})
	}
}

// codes lists the codes and paths of problems, for compact comparisons.
func codes(ps []Problem) string {
	parts := make([]string, len(ps))
	for i, p := range ps {
		parts[i] = p.Code + "@" + p.Path
	}
	return strings.Join(parts, " ")
}
