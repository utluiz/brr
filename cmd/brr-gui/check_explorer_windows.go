//go:build windows

package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows/registry"

	"brr/core"
	"brr/gui"
	"brr/platform/launch"
)

// The check of what Windows alone has: the entry of the File menu that
// puts the app in Explorer's right-click menu (explorer_windows.go). The
// window of the check has its menu bar for it, as the app's window has,
// and an entry is chosen in it as a click on it is: native_windows.go.
//
// Explorer's entry is kept under a name of the check's own in the
// registry, so the entry of an app on this machine stays as it is.

// checkVerb names the keys of Explorer's entry for the check.
var checkVerb = fmt.Sprintf("%s-check-%d", core.ProgramName, os.Getpid())

// checkBar gives the window of the check its menu bar. It is called before
// the application runs: a window gets its bar when it is made.
func (s *shell) checkBar() {
	launch.EntryNamed(checkVerb) // the File menu reads the registry as it is built
	s.addMenus()
}

// explorerSteps use the entry of the File menu, and then what it wrote as
// Explorer does: the command of the registry is started with the path of
// what was clicked.
func (h *hands) explorerSteps() []step {
	const entry = "Show in Explorer's Right-Click Menu"
	other := filepath.Join(filepath.Dir(h.folder), "other")
	file := filepath.Join(h.folder, "notes.txt")
	// What Explorer shows the entry for, and how it writes the path in the command.
	clicked := []struct{ class, what, path string }{
		{`Directory`, "a folder", "%1"},
		{`Directory\Background`, "the empty part of a folder's window", "%V"},
		{`*`, "a file", "%1"},
	}
	// explorerHas is what Explorer reads for one of them: the words of the
	// entry, its icon and the command it runs.
	type explorerHas struct{ words, icon, command string }
	has := func(class string) (got explorerHas, there bool) {
		of := `Software\Classes\` + class + `\shell\` + checkVerb
		key, err := registry.OpenKey(registry.CURRENT_USER, of, registry.QUERY_VALUE)
		if err != nil {
			return got, false
		}
		got.words, _, _ = key.GetStringValue("")
		got.icon, _, _ = key.GetStringValue("Icon")
		_ = key.Close()
		if key, err = registry.OpenKey(registry.CURRENT_USER, of+`\command`, registry.QUERY_VALUE); err == nil {
			got.command, _, _ = key.GetStringValue("")
			_ = key.Close()
		}
		return got, true
	}

	return []step{h.step("Show in Explorer's Right-Click Menu of the File menu puts the app in Explorer's menu for a folder, the empty part of a folder's window and a file, in the words of the system's language, and carries a mark; "+
		"an entry that starts another copy of the app is pointed at this one; the command that Explorer then runs hands its folder to the window that is open, and ends; chosen again, the entry is taken out and the mark is gone", func(t *trial) {
		self, err := os.Executable()
		if err != nil {
			t.fail("the program does not know where it is: %v", err)
		}
		words := gui.Entry(gui.LanguageFor(systemLanguages()))
		// The step leaves the registry and the window as it found them, also when it fails.
		defer func() {
			_ = launch.Unregister()
			t.s.arrive(h.folder)
		}()
		// stands waits for Explorer's menu to start a program for each thing
		// that is clicked, "" for no entry at all, and for the File menu to
		// mark its entry when that program is this one, and only then.
		stands := func(what, program string) {
			for deadline := time.Now().Add(patience); ; time.Sleep(50 * time.Millisecond) {
				wrong := ""
				for _, c := range clicked {
					got, there := has(c.class)
					switch {
					case program == "" && there:
						wrong = fmt.Sprintf("Explorer still has the entry for %s: %+v", c.what, got)
					case program != "" && got != (explorerHas{words, program, `"` + program + `" "` + c.path + `"`}):
						wrong = fmt.Sprintf("for %s Explorer has the words %q, the icon %q and the command %q", c.what, got.words, got.icon, got.command)
					}
				}
				marked := slices.Contains(entries(menuMarks()), entry)
				if wrong == "" && marked != (program == self) {
					wrong = fmt.Sprintf("the File menu shows its entry with a mark: %v", marked)
				}
				if wrong == "" {
					return
				}
				if time.Now().After(deadline) {
					t.fail("%s: %s", what, wrong)
				}
			}
		}
		// explorer starts what Explorer starts for a thing that is clicked: the
		// command as the registry has it, with the path where Explorer writes it.
		explorer := func(class, path string) {
			got, _ := has(class)
			start := exec.Command(self)
			start.SysProcAttr = &syscall.SysProcAttr{CmdLine: strings.NewReplacer("%1", path, "%V", path).Replace(got.command)}
			t.ends(start)
		}

		if bar := menuBar(); !strings.Contains(bar, "File > [Open Folder… | Import / Export Rules… | Create Rules with AI… | - | "+entry+"]") {
			t.fail("the File menu does not end with %q: %s", entry, bar)
		}
		stands("before the entry is chosen", "")

		// Another copy of the app is in Explorer's menu: the entry carries no mark, and choosing it points Explorer's menu here.
		const elsewhere = `C:\Program Files\another copy\brr.exe`
		if err := launch.Register(elsewhere, words); err != nil {
			t.fail("the check cannot write its own keys in the registry: %v", err)
		}
		stands("with another copy of the app in Explorer's menu", elsewhere)
		t.inBar(entry)
		stands("after the entry was chosen", self)

		// What Explorer runs, for each thing that is clicked.
		t.folderShown("to start with", h.folder, true)
		explorer(`Directory`, other)
		t.folderShown("after Explorer's entry was chosen for a folder", other, false)
		explorer(`*`, file)
		t.folderShown("after Explorer's entry was chosen for a file", h.folder, true)
		explorer(`Directory\Background`, other)
		t.folderShown("after Explorer's entry was chosen in the empty part of a folder's window", other, false)

		t.inBar(entry)
		stands("after the entry was chosen again", "")
		t.note("Explorer's menu had %q, and its command handed the window a folder each time; the keys were kept under the name %s, and are gone", words, checkVerb)
	})}
}
