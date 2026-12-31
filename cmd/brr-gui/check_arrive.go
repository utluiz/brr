package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"brr/platform/launch"
)

// ownInstance gives the check a name of its own among the programs that
// run, so that an app that is open does not take the check for a second
// start of itself, nor the check an app's start for its own. What it
// returns tidies up: on a Mac the name is held by a file.
func ownInstance() func() {
	name := fmt.Sprintf("brr.check.p%d", os.Getpid())
	os.Setenv(instanceName, name)
	return func() { _ = os.Remove(filepath.Join(os.TempDir(), name+".lock")) }
}

// folderShown waits for the window to show a folder: the tree marks it,
// and the list shows what is in it. has says whether that is the folder of
// the check, which holds notes.txt, or the one beside it, which does not.
func (t *trial) folderShown(what, folder string, has bool) {
	t.expect(what, fmt.Sprintf(`return [marked() === %q && files().includes("notes.txt") === %t, "the tree marks " + marked() + ", and the list shows " + rows().length + " items"];`, folder, has))
}

// ends starts the program again, to hand its folder to the app that is
// open, and waits for that start to end by itself. The check's name among
// the programs that run and its folder of settings go with it.
func (t *trial) ends(start *exec.Cmd) {
	if err := start.Start(); err != nil {
		t.fail("the program does not start again: %v", err)
	}
	ended := make(chan error, 1)
	go func() { ended <- start.Wait() }()
	select {
	case err := <-ended:
		if err != nil {
			t.fail("the second start ended badly: %v", err)
		}
	case <-time.After(30 * time.Second):
		_ = start.Process.Kill()
		t.fail("the second start did not end: it did not find the app that is open")
	}
}

// arriveSteps hand the window a folder from outside it, in each way there
// is, and look at what the window then shows. A file stands for the folder
// that holds it. See arrive.go.
func (h *hands) arriveSteps() []step {
	s := h.s
	other := filepath.Join(filepath.Dir(h.folder), "other")
	file := filepath.Join(h.folder, "notes.txt")
	away := func(t *trial, what string) { t.folderShown(what, other, false) }
	back := func(t *trial, what string) { t.folderShown(what, h.folder, true) }

	steps := []step{
		h.step("A folder handed to the app is the one the window shows, and a file stands for the folder that holds it", func(t *trial) {
			back(t, "to start with")
			s.arrive(other)
			away(t, "after a folder was handed over")
			s.arrive(file)
			back(t, "after a file was handed over")
			s.arrive("") // a start with no folder: the window stays where it is
			back(t, "after nothing was handed over")
		}),
		h.step("The program started again while the app is open hands its folder to the window that is there, and ends", func(t *trial) {
			again := func(path string) {
				self, err := os.Executable()
				if err != nil {
					t.fail("the program does not know where it is: %v", err)
				}
				t.ends(exec.Command(self, path))
			}
			again(other)
			away(t, "after the program was started again with a folder")
			again(file)
			back(t, "after the program was started again with a file")
			t.note("each start ended by itself")
		}),
	}
	if runtime.GOOS == "darwin" {
		steps = append(steps, h.step("On a Mac the entry of Finder's menu, and `open -a`, hand the app a folder", func(t *trial) {
			if !askService(launch.FinderMessage, other) {
				t.fail("the app answers no service of the message %s, which its bundle tells macOS to send", launch.FinderMessage)
			}
			away(t, "after Finder's entry was chosen for a folder")
			if !openWith(file) {
				t.fail("the app takes no file that macOS hands it to open")
			}
			back(t, "after macOS handed the app a file to open")
		}))
	}
	return steps
}
