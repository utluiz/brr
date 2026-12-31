package main

import (
	"errors"
	"testing"

	"brr/gui"
)

// explorerKeys stands in for what the registry of Windows holds of the
// entry in Explorer's menu: the program it starts, and what it is called.
type explorerKeys struct {
	program, label string
	refuses        bool // as a registry that may not be written
}

// entry is the app's entry over these keys, for the program self on a
// system of these languages.
func (k *explorerKeys) entry(self string, languages ...string) explorerEntry {
	change := func(program, label string) error {
		if k.refuses {
			return errors.New("access is denied")
		}
		k.program, k.label = program, label
		return nil
	}
	return explorerEntry{
		self:       self,
		registered: func() (string, bool) { return k.program, k.program != "" },
		register:   change,
		unregister: func() error { return change("", "") },
		languages:  func() []string { return languages },
	}
}

func TestTheEntryOfExplorersMenuIsTurnedOnAndOff(t *testing.T) {
	const self = `C:\Apps\brr\brr.exe`
	var keys explorerKeys
	e := keys.entry(self)
	if e.shown() {
		t.Error("marked before there was an entry")
	}
	if !e.toggle() || keys.program != self {
		t.Errorf("chosen: Explorer's menu starts %q, want %q", keys.program, self)
	}
	// Windows names one program in letters of either case.
	keys.program = `c:\apps\BRR\brr.exe`
	if !e.shown() {
		t.Error("not marked for this program, named in other letters")
	}
	if e.toggle() || keys.program != "" {
		t.Errorf("chosen again: Explorer's menu still starts %q", keys.program)
	}
	// A copy of the app in another folder owns the entry: this one shows
	// it unmarked, and takes it over.
	keys.program = `D:\Old\brr.exe`
	if e.shown() {
		t.Error("marked for a copy of the app in another folder")
	}
	if !e.toggle() || keys.program != self {
		t.Errorf("chosen over a copy: Explorer's menu starts %q, want %q", keys.program, self)
	}
	// The mark says what the registry holds, not what was asked.
	keys.refuses = true
	if !e.toggle() || keys.program != self {
		t.Errorf("an entry that cannot be taken out: unmarked, and Explorer's menu starts %q", keys.program)
	}
	keys = explorerKeys{refuses: true}
	if e.toggle() || keys.program != "" {
		t.Errorf("an entry that cannot be added: marked, and Explorer's menu starts %q", keys.program)
	}
}

// Explorer shows the words it is given: those of the system's language,
// as the app's window would choose it.
func TestTheEntryOfExplorersMenuIsInTheSystemsLanguage(t *testing.T) {
	for _, c := range []struct {
		languages []string
		want      string
	}{
		{nil, gui.English},
		{[]string{"en-US"}, gui.English},
		{[]string{"fr-FR", "es-ES"}, gui.English}, // the first one decides
		{[]string{"es-MX", "en-US"}, "es"},
		{[]string{"pt-PT"}, "pt-BR"},
	} {
		var keys explorerKeys
		keys.entry(`C:\Apps\brr\brr.exe`, c.languages...).toggle()
		if want := gui.Entry(c.want); keys.label != want {
			t.Errorf("a system of %q: the entry is called %q, want %q", c.languages, keys.label, want)
		}
	}
}
