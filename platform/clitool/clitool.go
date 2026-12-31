// Package clitool makes the command line tool that came with the app
// answer to its name in a terminal, and takes that away again. It acts
// only when the user asks: Command Line Tool… of the app's menu.
//
// Each system has its own way, and the least that does it is used:
//
//	macOS    a link to the tool in /usr/local/bin, which every terminal
//	         searches. Where that folder is the system's, macOS asks for an
//	         administrator's password.
//	Linux    a link in ~/.local/bin, the user's own folder for programs.
//	         A package (.deb) puts the tool in /usr/bin: nothing to do.
//	Windows  the tool's folder, added to the Path variable of the user's
//	         account. No administrator is needed.
//
// Nothing is copied: the link, or the path, leads to the tool where the
// app keeps it, so a later version of the app brings a later tool.
package clitool

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"brr/core"
)

// Name is what the tool answers to in a terminal.
const Name = core.ProgramName

// State is how the tool stands on this computer.
type State string

const (
	// Ready: a terminal finds the tool that came with this app.
	Ready State = "ready"
	// Absent: nothing answers to the name where the tool would.
	Absent State = "absent"
	// Elsewhere: a link answers to the name and leads to another program,
	// such as the tool of another copy of the app. Install points it here.
	Elsewhere State = "elsewhere"
	// Taken: a file that is no link has the name. It is left alone.
	Taken State = "taken"
	// Adrift: the app runs from a place that does not last, such as its
	// disk image, so nothing can lead to its tool.
	Adrift State = "adrift"
)

// How is the way the tool is made known to a terminal.
type How string

const (
	// Link: a link to the tool, in a folder that terminals search.
	Link How = "link"
	// PathVariable: the tool's folder, in the user's Path variable.
	PathVariable How = "path"
)

// Status is how the tool stands, and what Install would do.
type Status struct {
	State State `json:"state"`
	How   How   `json:"how"`
	// Tool is the tool that came with the app.
	Tool string `json:"tool"`
	// Place is the link, or the folder that goes in the Path variable.
	Place string `json:"place"`
	// Other is what has the name instead: Elsewhere and Taken.
	Other string `json:"other,omitempty"`
	// Fixed says that the tool is Ready and that this is not the app's to
	// change: it lies in a folder that terminals search, as a package puts
	// it, or the Path variable of the whole system names it.
	Fixed bool `json:"fixed"`
	// Admin says that the step needs an administrator: the system asks.
	Admin bool `json:"admin"`
	// ByHand does what Install does: a command for a terminal (Link), or
	// the folder to add to the Path variable (PathVariable).
	ByHand string `json:"by_hand,omitempty"`
	// Searched says whether terminals search the folder of the link, as
	// far as this program can tell. When not, Profile says how to have
	// them do so.
	Searched bool     `json:"searched"`
	Profile  *Profile `json:"profile,omitempty"`
}

// Profile is the line that puts a folder on the path of a user's
// terminals, and the file of the user's shell it goes in.
type Profile struct {
	Folder string `json:"folder"`
	File   string `json:"file"`
	Line   string `json:"line"`
}

var (
	// ErrTaken: a file that is no link has the tool's name.
	ErrTaken = errors.New("another file has the name of the command line tool")
	// ErrAdrift: the app runs from a place that does not last.
	ErrAdrift = errors.New("the app runs from a place that does not last")
	// ErrCancelled: the user turned the system's question down.
	ErrCancelled = errors.New("cancelled")
	// ErrNotOurs: there is nothing of this app's to remove.
	ErrNotOurs = errors.New("the command line tool was not installed by this app")
)

// Where a download keeps the tool, from the folder of the app's program.
// The packer puts it there (tools/pack) and Beside looks there.
const (
	// InBundle is the folder of a Mac's app for the programs it brings,
	// beside Contents/MacOS.
	InBundle = "Helpers"
	// InFolder is the folder of the Windows download for the tool.
	InFolder = "bin"
)

// Beside returns the tool that came with the app whose program is exe:
//
//	brr.app/Contents/MacOS/brr   brr.app/Contents/Helpers/brr   a Mac's app
//	brr.exe                      bin\brr.exe                    the Windows download
//	brr-gui                      brr                            Linux, and a build folder
//
// The app and the tool have one name on a Mac and on Windows, so the tool
// is kept in a folder of its own there.
func Beside(exe string) (string, bool) { return beside(exe, runtime.GOOS) }

// beside is Beside on the system goos: Windows names its programs its own
// way, and has no mark for a file that can be run.
func beside(exe, goos string) (string, bool) {
	if resolved, err := filepath.EvalSymlinks(exe); err == nil {
		exe = resolved
	}
	app, err := os.Stat(exe)
	if err != nil {
		return "", false
	}
	name := Name
	if goos == "windows" {
		name += ".exe"
	}
	dir := filepath.Dir(exe)
	places := []string{filepath.Join(dir, InFolder, name), filepath.Join(dir, name)}
	if filepath.Base(dir) == "MacOS" {
		places = append([]string{filepath.Join(filepath.Dir(dir), InBundle, name)}, places...)
	}
	for _, tool := range places {
		info, err := os.Stat(tool)
		if err != nil || !info.Mode().IsRegular() || os.SameFile(info, app) {
			continue
		}
		if goos != "windows" && info.Mode()&0o111 == 0 {
			continue
		}
		return tool, true
	}
	return "", false
}

// quote writes a word for a POSIX shell: as it is when every shell reads
// it as one word, between single quotes otherwise.
func quote(word string) string {
	plain := word != ""
	for _, r := range word {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_@%+=:,./-", r)) {
			plain = false
			break
		}
	}
	if plain {
		return word
	}
	return "'" + strings.ReplaceAll(word, "'", `'\''`) + "'"
}

// profileFor says how the shell of a user has its terminals search a
// folder: the line, and the file of the shell that it goes in. shell is
// the user's, as $SHELL names it, and home the user's folder.
func profileFor(shell, home, folder string) *Profile {
	// A folder of the user's is written from $HOME, as such files write it.
	written := folder
	if inside, err := filepath.Rel(home, folder); home != "" && err == nil && filepath.IsLocal(inside) {
		written = "$HOME/" + filepath.ToSlash(inside)
	}
	export := `export PATH="` + written + `:$PATH"`
	switch filepath.Base(shell) {
	case "zsh":
		return &Profile{Folder: folder, File: "~/.zshrc", Line: export}
	case "bash":
		return &Profile{Folder: folder, File: "~/.bashrc", Line: export}
	case "fish":
		return &Profile{Folder: folder, File: "~/.config/fish/config.fish", Line: `fish_add_path "` + written + `"`}
	}
	return &Profile{Folder: folder, File: "~/.profile", Line: export}
}
