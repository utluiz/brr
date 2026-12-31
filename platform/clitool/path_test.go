package clitool

import (
	"errors"
	"strings"
	"testing"
)

// The Path variable of Windows: the folder is found however it is written,
// goes first and once, and every other entry stays as it was.
func TestThePathVariable(t *testing.T) {
	const folder = `C:\Users\Ana\Apps\brr\bin`
	expand := func(text string) string { return strings.ReplaceAll(text, "%Apps%", `C:\Users\Ana\Apps`) }
	for _, c := range []struct {
		what, list    string
		has           bool
		with, without string
	}{
		{"no variable", "", false, folder, ""},
		{"other folders", `C:\one;%USERPROFILE%\two`, false, folder + `;C:\one;%USERPROFILE%\two`, `C:\one;%USERPROFILE%\two`},
		{"the folder, last", `C:\one;` + folder, true, folder + `;C:\one`, `C:\one`},
		{"in other letters, with a backslash", `C:\one;c:\users\ana\APPS\brr\bin\;C:\two`, true, folder + `;C:\one;C:\two`, `C:\one;C:\two`},
		{"between quotes", `"` + folder + `";C:\one`, true, folder + `;C:\one`, `C:\one`},
		{"by a variable", `C:\one;%Apps%\brr\bin`, true, folder + `;C:\one`, `C:\one`},
		{"twice", folder + `;C:\one;` + folder, true, folder + `;C:\one`, `C:\one`},
		{"alone", folder, true, folder, ""},
		{"a folder that starts the same", folder + `2;C:\one`, false, folder + `;` + folder + `2;C:\one`, folder + `2;C:\one`},
		{"an empty entry stays", `C:\one;;C:\two;`, false, folder + `;C:\one;;C:\two;`, `C:\one;;C:\two;`},
	} {
		if got := pathHas(c.list, folder, expand); got != c.has {
			t.Errorf("%s: has = %v", c.what, got)
		}
		if got := pathWith(c.list, folder, expand); got != c.with {
			t.Errorf("%s: with the folder %q, want %q", c.what, got, c.with)
		}
		if got := pathWithout(c.list, folder, expand); got != c.without {
			t.Errorf("%s: without the folder %q, want %q", c.what, got, c.without)
		}
	}
	// The root of a disk keeps its backslash: C: alone is another folder.
	if !pathHas(`D:\`, `d:\`, nil) || pathHas(`D:`, `D:\`, nil) {
		t.Error("the root of a disk is not compared as Windows does")
	}
}

// memoryPath is a user's Path variable and that of the computer, kept in
// memory: the registry of Windows, for the tests of every system.
type memoryPath struct {
	list     string
	kind     uint32
	computer string
	// unreadable and unwritable are what the system answers, when set.
	unreadable, unwritable error
	writes                 int
}

// The kinds of text the registry keeps a variable as.
const (
	plainText  = 1 // REG_SZ
	namingText = 2 // REG_EXPAND_SZ: it names other variables
)

func (m *memoryPath) user() (string, uint32, error) {
	if m.unreadable != nil {
		return "", 0, m.unreadable
	}
	return m.list, m.kind, nil
}

func (m *memoryPath) set(list string, kind uint32) error {
	if m.unwritable != nil {
		return m.unwritable
	}
	m.list, m.kind = list, kind
	m.writes++
	return nil
}

func (m *memoryPath) system() string { return m.computer }

func (m *memoryPath) expand(entry string) string {
	return strings.ReplaceAll(entry, "%LocalAppData%", `C:\Users\Ana\AppData\Local`)
}

// What Install and Remove do with the Path variable of Windows, tried on
// every system: the folder goes first and once, the other folders and the
// kind of text stay as they were, and only this app's entry is taken away.
func TestTheToolInThePathVariable(t *testing.T) {
	const folder = `C:\Users\Ana\AppData\Local\brr\bin`
	const tool = folder + `\brr.exe`
	vars := &memoryPath{kind: namingText}
	way := inPath{tool: tool, folder: folder, vars: vars}
	stands := func(what string, state State, fixed bool) {
		t.Helper()
		want := Status{State: state, How: PathVariable, Tool: tool, Place: folder, ByHand: folder, Fixed: fixed, Searched: true}
		if got := way.status(); got != want {
			t.Fatalf("%s: %+v, want %+v", what, got, want)
		}
	}
	holds := func(what, list string, kind uint32, writes int) {
		t.Helper()
		if vars.list != list || vars.kind != kind || vars.writes != writes {
			t.Fatalf("%s: the variable is %q, of kind %d, written %d times; want %q, of kind %d, written %d times",
				what, vars.list, vars.kind, vars.writes, list, kind, writes)
		}
	}

	stands("at first", Absent, false)
	if err := way.remove(); !errors.Is(err, ErrNotOurs) {
		t.Errorf("removing what is not there: %v", err)
	}
	holds("after removing what is not there", "", namingText, 0)

	if err := way.install(); err != nil {
		t.Fatal(err)
	}
	holds("after Install", folder, namingText, 1)
	stands("after Install", Ready, false)
	if err := way.install(); err != nil {
		t.Fatal(err)
	}
	holds("after Install, a second time", folder, namingText, 2)

	// Among other folders, written another way, in a plain text: it goes
	// first, once, and the rest stays as it was written.
	vars.list, vars.kind = `C:\one;"c:\users\ana\APPDATA\local\brr\bin\";%SystemRoot%\two`, plainText
	stands("written another way", Ready, false)
	if err := way.install(); err != nil {
		t.Fatal(err)
	}
	holds("after Install among others", folder+`;C:\one;%SystemRoot%\two`, plainText, 3)

	// Named through another variable: found, and taken away as it was written.
	vars.list = `C:\one;%LocalAppData%\brr\bin;%SystemRoot%\two`
	stands("named through a variable", Ready, false)
	if err := way.remove(); err != nil {
		t.Fatal(err)
	}
	holds("after Remove", `C:\one;%SystemRoot%\two`, plainText, 4)
	stands("after Remove", Absent, false)

	// The variable of the whole computer names the folder: nothing to do,
	// and nothing of this app's to take away.
	vars.computer = `C:\Windows;` + folder
	stands("named by the computer's variable", Ready, true)
	if err := way.install(); err != nil {
		t.Fatal(err)
	}
	if err := way.remove(); !errors.Is(err, ErrNotOurs) {
		t.Errorf("removing what the computer's variable names: %v", err)
	}
	holds("with the computer's variable", `C:\one;%SystemRoot%\two`, plainText, 4)

	// Both name it: the user's entry is taken away, the computer's stays.
	vars.list = `C:\one;` + folder
	stands("named by both", Ready, false)
	if err := way.remove(); err != nil {
		t.Fatal(err)
	}
	holds("after Remove, named by both", `C:\one`, plainText, 5)
	stands("after Remove, named by both", Ready, true)
}

// A variable that cannot be read is never written: the folders it names
// would be lost. One that cannot be written stays as it was, and the
// system's answer is passed on.
func TestAPathVariableThatIsOutOfReach(t *testing.T) {
	const folder = `C:\Users\Ana\AppData\Local\brr\bin`
	const tool = folder + `\brr.exe`
	denied := errors.New("access is denied")

	vars := &memoryPath{list: `C:\one;` + folder, kind: plainText, unreadable: denied}
	way := inPath{tool: tool, folder: folder, vars: vars}
	if got := way.status(); got.State != Absent {
		t.Errorf("a variable that cannot be read: %+v", got)
	}
	if err := way.install(); !errors.Is(err, denied) {
		t.Errorf("Install with a variable that cannot be read: %v", err)
	}
	if err := way.remove(); !errors.Is(err, denied) {
		t.Errorf("Remove with a variable that cannot be read: %v", err)
	}
	if vars.writes != 0 || vars.list != `C:\one;`+folder {
		t.Errorf("a variable that cannot be read was written %d times: %q", vars.writes, vars.list)
	}

	vars = &memoryPath{list: `C:\one`, kind: plainText, unwritable: denied}
	way.vars = vars
	if err := way.install(); !errors.Is(err, denied) {
		t.Errorf("Install with a variable that cannot be written: %v", err)
	}
	if got := way.status(); got.State != Absent {
		t.Errorf("after an Install that was refused: %+v", got)
	}
	vars.list = folder + `;C:\one`
	if err := way.remove(); !errors.Is(err, denied) {
		t.Errorf("Remove with a variable that cannot be written: %v", err)
	}
	if got := way.status(); got.State != Ready || vars.list != folder+`;C:\one` {
		t.Errorf("after a Remove that was refused: %+v, %q", got, vars.list)
	}
}
