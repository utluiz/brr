package core

import "testing"

// Windows keeps more names for its devices than the well-known ones: the
// ports count from 0, the raised digits count as digits, and the console
// has two names of its own.
func TestWindowsReservedNames(t *testing.T) {
	reserved := []string{
		"COM0", "LPT0", "com0.txt", "lpt0.tar.gz",
		"COM\u00b9", "COM\u00b2", "COM\u00b3", "LPT\u00b9", "LPT\u00b2", "LPT\u00b3", "com\u00b2.log",
		"CONIN$", "CONOUT$", "conin$", "ConOut$.txt",
		"CON", "NUL.txt", "COM1", "LPT9", // as before
	}
	for _, name := range reserved {
		for _, windows := range []bool{true, false} {
			ps := CheckName(name, NameRules{Windows: windows})
			want := map[bool]Severity{true: SeverityError, false: SeverityWarning}[windows]
			if codes(ps) != "name.reserved@" || ps[0].Severity != want {
				t.Errorf("%q (windows=%v): %v, want name.reserved as %s", name, windows, ps, want)
			}
		}
	}
	for _, name := range []string{"COM10", "LPT00", "COM\u2074", "COM", "LPT", "CONIN", "CONOUT", "CONIN$1", "$CONIN", "COM0x"} {
		if ps := CheckName(name, NameRules{Windows: true}); len(ps) > 0 {
			t.Errorf("%q is a free name: %v", name, ps)
		}
	}
}
