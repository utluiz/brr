package clitool

import "strings"

// The Path variable of Windows: folders joined by semicolons. An entry may
// stand between double quotes, may end in a backslash, and may name other
// variables between percent signs; expand writes those out. The functions
// below leave every other entry as it was written.

// sameFolder reports whether an entry of the variable is a folder, as
// Windows compares them: in any case of the letters.
func sameFolder(entry, folder string, expand func(string) string) bool {
	clean := func(text string) string {
		text = strings.Trim(strings.TrimSpace(text), `"`)
		if expand != nil {
			text = expand(text)
		}
		text = strings.ReplaceAll(text, "/", `\`)
		if len(text) > 3 { // C:\ keeps its backslash
			text = strings.TrimRight(text, `\`)
		}
		return strings.ToLower(text)
	}
	return clean(entry) != "" && clean(entry) == clean(folder)
}

// pathHas reports whether the variable names a folder.
func pathHas(list, folder string, expand func(string) string) bool {
	for _, entry := range strings.Split(list, ";") {
		if sameFolder(entry, folder, expand) {
			return true
		}
	}
	return false
}

// pathWithout takes a folder out of the variable.
func pathWithout(list, folder string, expand func(string) string) string {
	var kept []string
	for _, entry := range strings.Split(list, ";") {
		if !sameFolder(entry, folder, expand) {
			kept = append(kept, entry)
		}
	}
	return strings.Join(kept, ";")
}

// pathWith puts a folder first in the variable, once: the tool of the copy
// of the app that was asked last is the one that answers.
func pathWith(list, folder string, expand func(string) string) string {
	rest := pathWithout(list, folder, expand)
	if strings.Trim(rest, "; ") == "" {
		return folder
	}
	return folder + ";" + rest
}

// pathStore is where Windows keeps the Path variable of the user's account
// and that of the whole computer: its registry. What is done with the
// variable is written against it, so that the tests try it on every
// system, with a store of their own.
type pathStore interface {
	// user reads the user's variable, and the kind of text it is kept as,
	// which set gets back as it was. A user without the variable has an
	// empty one.
	user() (list string, kind uint32, err error)
	// set writes the user's variable.
	set(list string, kind uint32) error
	// system reads the variable of the whole computer.
	system() string
	// expand writes out the variables that an entry names: %LocalAppData%.
	expand(entry string) string
}

// inPath is a tool that a terminal finds through the Path variable:
// folder is the tool's, and vars where the variables are kept.
type inPath struct {
	tool, folder string
	vars         pathStore
}

// status says how the tool stands. It changes nothing.
func (p inPath) status() Status {
	s := Status{State: Absent, How: PathVariable, Tool: p.tool, Place: p.folder, ByHand: p.folder, Searched: true}
	user, _, _ := p.vars.user()
	switch {
	case pathHas(user, p.folder, p.vars.expand):
		s.State = Ready
	case pathHas(p.vars.system(), p.folder, p.vars.expand):
		s.State, s.Fixed = Ready, true
	}
	return s
}

// install puts the folder first in the user's variable. A variable that
// cannot be read is not written: what it holds would be lost.
func (p inPath) install() error {
	if p.status().Fixed {
		return nil
	}
	user, kind, err := p.vars.user()
	if err != nil {
		return err
	}
	return p.vars.set(pathWith(user, p.folder, p.vars.expand), kind)
}

// remove takes the folder out of the user's variable, and touches nothing
// when the variable does not name it.
func (p inPath) remove() error {
	user, kind, err := p.vars.user()
	if err != nil {
		return err
	}
	if !pathHas(user, p.folder, p.vars.expand) {
		return ErrNotOurs
	}
	return p.vars.set(pathWithout(user, p.folder, p.vars.expand), kind)
}
