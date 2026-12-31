//go:build windows

package launch

import (
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"

	"brr/core"
	"brr/platform/clitool"
)

// start runs the app's program. An app that is open takes the folder from
// the one started here, which then ends: see cmd/brr-gui/arrive.go.
func start(self, path string) error {
	program, err := find(self)
	if err != nil {
		return err
	}
	var args []string
	if path != "" {
		args = []string{path}
	}
	cmd := exec.Command(program, args...)
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("cannot start the app: %w", err)
	}
	return cmd.Process.Release()
}

// find returns the app's program:
//
//   - the one that brought the tool: the app's download keeps the tool in a
//     folder of its own, as the two are named alike (platform/clitool);
//   - the one beside the program that asks, as a build has them;
//   - the one that Explorer's menu starts, which is how a tool that was
//     downloaded alone knows the app;
//   - the one on the PATH.
func find(self string) (string, error) {
	const name = Program + ".exe"
	dir := filepath.Dir(self)
	if strings.EqualFold(filepath.Base(dir), clitool.InFolder) {
		if above := filepath.Join(filepath.Dir(dir), core.ProgramName+".exe"); isFile(above) {
			return above, nil
		}
	}
	if beside := filepath.Join(dir, name); isFile(beside) {
		return beside, nil
	}
	if program, ok := Registered(); ok && isFile(program) {
		return program, nil
	}
	if found, err := exec.LookPath(name); err == nil {
		return found, nil
	}
	return "", fmt.Errorf("the app was not found: add it to Explorer's right-click menu, from the app's File menu, or put %s beside %s", name, self)
}

// The entry of Explorer's right-click menu. Windows keeps it in the
// registry, here for this user alone, under one key for each thing that is
// clicked. Each key names the entry, and its command is what Explorer runs.
// The app is no installed program, so it writes the keys itself, when the
// user asks: see cmd/brr-gui/explorer_windows.go.

// verb names the entry's keys. A test uses another, and leaves the app's alone.
var verb = core.ProgramName

// EntryNamed has the entry kept under another name in the registry than
// the app's, from then on. The window check gives itself one, so that the
// entry of an app on the machine stays as it is.
func EntryNamed(name string) { verb = name }

// clicked are the things the entry shows for, and how Explorer writes the
// path of each in the command.
var clicked = []struct{ class, path string }{
	{`Directory`, "%1"},            // a folder
	{`Directory\Background`, "%V"}, // the empty part of a folder's window: that folder
	{`*`, "%1"},                    // a file of any kind
}

func explorerKey(class string) string {
	return `Software\Classes\` + class + `\shell\` + verb
}

// Registered returns the program that Explorer's entry starts. ok is false
// when Explorer has no entry.
func Registered() (program string, ok bool) {
	key, err := registry.OpenKey(registry.CURRENT_USER, explorerKey(clicked[0].class)+`\command`, registry.QUERY_VALUE)
	if err != nil {
		return "", false
	}
	defer key.Close()
	command, _, err := key.GetStringValue("")
	if err != nil {
		return "", false
	}
	// The command is the program in quotes, then the path in quotes.
	if rest, found := strings.CutPrefix(command, `"`); found {
		if program, _, found := strings.Cut(rest, `"`); found && program != "" {
			return program, true
		}
	}
	return "", false
}

// Register puts the entry in Explorer's menu, to start program. label is
// what the menu calls it: Explorer shows the words it is given, so the app
// gives them in the system's language (gui.Entry).
func Register(program, label string) error {
	for _, c := range clicked {
		entry, _, err := registry.CreateKey(registry.CURRENT_USER, explorerKey(c.class), registry.SET_VALUE)
		if err != nil {
			return err
		}
		err = errors.Join(entry.SetStringValue("", label), entry.SetStringValue("Icon", program), entry.Close())
		if err != nil {
			return err
		}
		command, _, err := registry.CreateKey(registry.CURRENT_USER, explorerKey(c.class)+`\command`, registry.SET_VALUE)
		if err != nil {
			return err
		}
		err = errors.Join(command.SetStringValue("", `"`+program+`" "`+c.path+`"`), command.Close())
		if err != nil {
			return err
		}
	}
	return nil
}

// Unregister takes the entry out of Explorer's menu. No entry is no error.
func Unregister() error {
	var failed error
	for _, c := range clicked {
		for _, key := range []string{explorerKey(c.class) + `\command`, explorerKey(c.class)} {
			if err := registry.DeleteKey(registry.CURRENT_USER, key); err != nil && !errors.Is(err, registry.ErrNotExist) {
				failed = errors.Join(failed, err)
			}
		}
	}
	return failed
}
