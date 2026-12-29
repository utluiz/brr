package core

import (
	"runtime"
	"strconv"
	"strings"
	"unicode/utf16"
)

// NameRules says which system's naming rules are errors. Breaking the
// other system's rules is a warning, since files travel and a network
// folder follows its server's rules.
type NameRules struct {
	Windows bool
	// Bytes says that the system's disks count the bytes of a name, as
	// Linux does. Windows and macOS count its UTF-16 units: a name of 100
	// Japanese characters is 300 bytes and fine there.
	Bytes bool
}

// DefaultRules returns the rules of the system the program runs on.
func DefaultRules() NameRules {
	return NameRules{Windows: runtime.GOOS == "windows", Bytes: runtime.GOOS != "windows" && runtime.GOOS != "darwin"}
}

const windowsIllegal = `<>:"\|?*`

// windowsReserved holds the device names of Windows. The ports count
// from 0, the raised digits ¹ ² ³ stand for 1 to 3, and the console has
// two names of its own.
var windowsReserved = func() map[string]bool {
	m := map[string]bool{"CON": true, "PRN": true, "AUX": true, "NUL": true, "CONIN$": true, "CONOUT$": true}
	for _, d := range "0123456789¹²³" {
		m["COM"+string(d)] = true
		m["LPT"+string(d)] = true
	}
	return m
}()

// CheckName reports what keeps a file from having this name.
func CheckName(name string, rules NameRules) []Problem { return checkName("", name, rules) }

// checkName validates one new name. dir is used only for the path length.
func checkName(dir, name string, rules NameRules) []Problem {
	var ps []Problem
	add := func(windowsOnly bool, code string, says Message, args ...any) {
		p := problem(code, "", says, args...).with("name", name)
		if windowsOnly && !rules.Windows {
			p = p.warning()
		}
		ps = append(ps, p)
	}
	switch {
	case name == "":
		add(false, "name.empty",
			Message{"problem.name.empty.whole", "The new name is empty", "Shown on a file whose rules leave nothing of its name, extension included."})
		return ps
	case name == "." || name == "..":
		add(false, "name.invalid",
			Message{"problem.name.invalid", "{name} is not a name a file can have", "Shown on a file whose new name would be . or ..; {name} is that name, in quotes."},
			"name", strconv.Quote(name))
		return ps
	}
	if strings.Contains(name, "/") {
		add(false, "name.illegal_char",
			Message{"problem.name.illegal_char.slash", "A name cannot contain a slash", "A file's new name, or a recipe's name, holds a slash (/)."})
	}
	if strings.Contains(name, "\x00") {
		add(false, "name.illegal_char",
			Message{"problem.name.illegal_char.nul", "A name cannot contain the NUL character", "A file's new name, or a recipe's name, holds the character with code zero, called NUL."})
	}
	for _, r := range name {
		if strings.ContainsRune(windowsIllegal, r) || (r > 0 && r < 0x20) {
			var shown any = string(r)
			if r < 0x20 {
				shown = because(Message{"reason.name.control_char", "a control character", "What a name holds that Windows refuses, inside the sentence: Windows does not allow a control character in a name."})
			}
			add(true, "name.illegal_char",
				Message{"problem.name.illegal_char.windows", "Windows does not allow {char} in a name", "A file's new name, or a recipe's name, holds a character Windows refuses; {char} is that character, such as ?."},
				"char", shown)
			break
		}
	}
	device, _, _ := strings.Cut(name, ".")
	if key := strings.ToUpper(strings.TrimRight(device, " ")); windowsReserved[key] {
		add(true, "name.reserved",
			Message{"problem.name.reserved", "{device} is a reserved name on Windows", "A file's new name, or a recipe's name, is a device name of Windows; {device} is its part before the first dot, such as CON."},
			"device", device)
	}
	if strings.HasSuffix(name, ".") || strings.HasSuffix(name, " ") {
		add(true, "name.trailing",
			Message{"problem.name.trailing", "Windows does not allow a name to end with a dot or a space", "Shown on a file whose new name ends with a dot or a space."})
	}
	units := len(utf16.Encode([]rune(name)))
	switch {
	case units > 255:
		add(false, "name.too_long",
			Message{"problem.name.too_long.chars", "The name is longer than 255 characters", "A file's new name, or a recipe's name, has more than 255 characters."})
	case len(name) > 255:
		// Linux counts bytes. Windows and macOS count units, but a network
		// folder follows its server, and a Mac OS Extended or FAT disk
		// counts a letter and its accent as two: there it is a warning.
		p := problem("name.too_long", "",
			Message{"problem.name.too_long.bytes", "The name is longer than 255 bytes, which some disks and servers do not take", "Warning on a file whose new name is within 255 characters but takes more than 255 bytes, as with many accents or non-Latin letters."}).with("name", name)
		if !rules.Bytes {
			p = p.warning()
		}
		ps = append(ps, p)
	}
	if rules.Windows && len(dir)+1+units >= 260 {
		ps = append(ps, problem("path.too_long", "",
			Message{"problem.path.too_long", "The full path is longer than 260 characters; some programs cannot open it", "Warning on a file, on Windows only: its folder's path and its new name together reach 260 characters."}).warning())
	}
	return ps
}
