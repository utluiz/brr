package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strings"
	"sync"
	"time"

	"brr/core"
	"brr/gui"
	"brr/platform/clitool"
)

// The check of Command Line Tool… (gui/cli.go). The tool is a file of the
// check's own, and its link goes in a folder of the check's own, so the
// folders of the system that terminals search stay as they are. Two steps
// use it: one with the page alone, wherever the check runs, which also
// shows the dialog as each system has it; one with the menu bar and real
// clicks, on macOS.

// checkTool is the command line tool of the check: where it is, and where
// its link goes. For the dialog of another system, or of a state that the
// check cannot bring about, it says that it stands as it is told to.
type checkTool struct {
	gui.CLI    // the link in the check's own folder
	path, link string

	mu sync.Mutex
	// pretend is how the tool is said to stand instead, answer what Install
	// and Remove say then, and asked what was asked of it meanwhile.
	pretend *clitool.Status
	answer  error
	asked   []string
}

// checkCLI stands in for the tool that comes with the app, for the whole
// check: the check runs from the source, or from a build folder. It is nil
// where the check makes no tool: see check_cli_windows.go.
var checkCLI *checkTool

// as has the tool stand as status says, and Install and Remove give
// answer, until as(nil, nil): then it is the link on the disk again.
func (c *checkTool) as(status *clitool.Status, answer error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.pretend, c.answer, c.asked = status, answer, nil
}

// answers has Install and Remove of a tool that pretends give this answer.
func (c *checkTool) answers(answer error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.answer = answer
}

// was says what was asked of a tool that pretends.
func (c *checkTool) was() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	return append([]string(nil), c.asked...)
}

func (c *checkTool) Status() clitool.Status {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pretend != nil {
		return *c.pretend
	}
	return c.CLI.Status()
}

func (c *checkTool) Install(why string) error {
	return c.step("install: "+why, clitool.Ready, func() error { return c.CLI.Install(why) })
}

func (c *checkTool) Remove(why string) error {
	return c.step("remove: "+why, clitool.Absent, func() error { return c.CLI.Remove(why) })
}

// step does a step on the disk, or, for a tool that pretends, notes it
// and has the tool stand as the step would leave it.
func (c *checkTool) step(asked string, leaves clitool.State, onDisk func() error) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.pretend == nil {
		return onDisk()
	}
	c.asked = append(c.asked, asked)
	if c.answer != nil {
		return c.answer
	}
	c.pretend.State = leaves
	return nil
}

// cliLooks is what the dialog shows.
type cliLooks struct {
	Title string `json:"title"`
	Says  string `json:"says"`
	// Over are the sentences over the lines to copy, and Lines those lines.
	Over  []string `json:"over"`
	Lines []string `json:"lines"`
	// Install and Remove say whether the button is on show.
	Install bool `json:"install"`
	Remove  bool `json:"remove"`
	// Problem is what the dialog says went wrong.
	Problem string `json:"problem"`
	// Focus is the button the keyboard is on. It is worked out: Install
	// where it is offered, Close elsewhere.
	Focus string `json:"focus"`
}

// The headings and sentences of the dialog, as the page words them.
const (
	cliOffer   = "Use brr in a terminal"
	cliReady   = "brr is ready in a terminal"
	cliByHand  = "Or run this in a terminal:"
	cliLinked  = "Type brr in a new terminal window. The link at %s leads to the tool that came with this app."
	cliToLink  = "Install puts a link to the command line tool at %s, where a terminal finds it. Nothing else changes."
	cliDialog  = `document.querySelector("dialog.cli")`
	cliEntry   = "Command Line Tool…"
	cliMissing = "nothing there"
)

func cliPart(id string) string { return `document.querySelector("#cli-` + id + `")` }

// cliShows waits for the dialog to show this: its words, the lines to
// copy, the buttons that fit and the one the keyboard is on. The name of
// the app is marked as such, nothing reaches outside the dialog where the
// window has a size, and only a line to copy stands in a box.
func (t *trial) cliShows(what string, want cliLooks) {
	if want.Over == nil {
		want.Over = []string{}
	}
	if want.Lines == nil {
		want.Lines = []string{}
	}
	want.Focus = "cli-close"
	if want.Install {
		want.Focus = "cli-install"
	}
	wanted, err := json.Marshal(want)
	if err != nil {
		t.fail("%s: %v", what, err)
	}
	t.expect(what, fmt.Sprintf(`
		const dialog = %s;
		if (!dialog?.open) return [false, "nothing opened"];
		const part = (id) => dialog.querySelector("#cli-" + id), text = (found) => [...found].map((one) => one.textContent);
		const install = part("install"), remove = part("remove");
		const want = %s, got = {
			title: part("title").textContent, says: part("says").textContent,
			over: text(dialog.querySelectorAll("#cli-more .hand > p")), lines: text(dialog.querySelectorAll("#cli-more .hand .line code")),
			install: !install.hidden, remove: !remove.hidden, problem: part("problem").textContent, focus: document.activeElement?.id ?? "",
		};
		const busy = install.disabled || remove.disabled;
		// A path within a sentence is set apart by its letters alone: the box is for a line to copy.
		const boxed = [...dialog.querySelectorAll("p code")].filter((path) => getComputedStyle(path).borderTopWidth !== "0px").length;
		// A window that is never on show has no size where GTK makes it: what fits is looked at where it has one.
		const sized = innerWidth > 0 && innerHeight > 0;
		return [JSON.stringify(got) === JSON.stringify(want) && !busy && part("title").querySelector("b.brr")?.textContent === %q
			&& (!sized || dialog.scrollWidth <= dialog.clientWidth) && boxed === 0,
			"it shows " + JSON.stringify(got) + (busy ? ", with its buttons off" : "") + "; it holds " + dialog.scrollWidth + " in " + dialog.clientWidth
			+ (sized ? "" : ", in a window with no size") + "; " + boxed + " paths within a sentence are boxed; want " + JSON.stringify(want)];`, cliDialog, wanted, core.ProgramName))
}

// cliPageStep opens the dialog as the entry of the menu does and uses it
// with the page alone, no click and no key of the system, so it is tried
// wherever the check runs. On this system the link is made and taken away
// on the disk. The dialog of the other systems, and of what the check
// cannot bring about, is shown for a tool that is said to stand so.
func (h *hands) cliPageStep() step {
	return h.step("Command Line Tool… as each system has it: here Install makes the link on the disk and Remove takes it away, and nothing changes before; "+
		"for the Path variable of Windows the dialog names the folder and how to add it by hand, and says what Remove could not do; a tool that a package installed needs nothing; "+
		"a folder that no terminal searches gets the line for the shell's file; a folder of the system gets the word that macOS asks for a password, "+
		"a question turned down says nothing and a refusal is shown; a link of another copy is pointed here; an app on its disk image is told to move first", func(t *trial) {
		tool := checkCLI
		if tool == nil {
			t.note("not tried: the check makes no command line tool on this system")
			return
		}
		folder := strings.TrimSuffix(tool.link, string(os.PathSeparator)+core.ProgramName)
		// The step leaves the tool, the folder and the page as it found them, also when it fails.
		defer func() {
			tool.as(nil, nil)
			_ = os.Remove(tool.link)
			_ = os.Remove(folder) // made by Install; the step with the menu bar starts without it
			t.s.window.ExecJS(cliDialog + `?.close();`)
		}()
		open := func() { t.s.app.Event.Emit("cli") } // what the entry of the menu does
		click := func(button string) { t.read(`(` + cliPart(button) + `.click(), "")`) }
		closes := func() {
			click("close")
			t.expect("Close", `return [!`+cliDialog+`.open, "the dialog is still open"];`)
		}
		// linked waits for the disk to hold this where the link goes.
		linked := func(what, want string) {
			for deadline := time.Now().Add(patience); ; time.Sleep(20 * time.Millisecond) {
				got := cliMissing
				if target, err := os.Readlink(tool.link); err == nil {
					got = target
				} else if _, missing := os.Lstat(tool.link); missing == nil {
					got = "a file of its own"
				}
				if got == want {
					return
				}
				if time.Now().After(deadline) {
					t.fail("%s: %s holds %s, want %s", what, tool.link, got, want)
				}
			}
		}
		// asked waits for the tool that pretends to have been asked this, and no
		// more: each step, and where want says so, what the system would tell the user.
		asked := func(what string, want ...string) {
			for deadline := time.Now().Add(patience); ; time.Sleep(20 * time.Millisecond) {
				got := tool.was()
				same := len(got) == len(want)
				for i := 0; same && i < len(got); i++ {
					same = strings.HasPrefix(got[i], want[i])
				}
				if same {
					return
				}
				if time.Now().After(deadline) {
					t.fail("%s: the tool was asked %q, want %q", what, got, want)
				}
			}
		}

		// This system: nothing answers to the name yet, and looking changes nothing.
		command := "ln -sfn " + tool.path + " " + tool.link
		offers := cliLooks{Title: cliOffer, Says: fmt.Sprintf(cliToLink, tool.link), Over: []string{cliByHand}, Lines: []string{"mkdir -p " + folder + " && " + command}, Install: true}
		linked("before the dialog", cliMissing)
		open()
		t.cliShows("the dialog, on this system", offers)
		t.expect("the path in the sentence", `const path = `+cliPart("says")+`.querySelector("code");
			return [path?.textContent === `+fmt.Sprintf("%q", tool.link)+` && path.getAttribute("translate") === "no", "it sets apart " + JSON.stringify(path?.textContent ?? "")];`)
		linked("with the dialog open", cliMissing)
		click("install")
		t.cliShows("Install, on this system", cliLooks{Title: cliReady, Says: fmt.Sprintf(cliLinked, tool.link), Remove: true})
		linked("after Install", tool.path)
		closes()
		open() // asked again, the app reads the disk
		t.cliShows("the dialog, once the link is made", cliLooks{Title: cliReady, Says: fmt.Sprintf(cliLinked, tool.link), Remove: true})
		click("remove")
		offers.Lines = []string{command} // the folder is there by now
		t.cliShows("Remove, on this system", offers)
		linked("after Remove", cliMissing)
		if _, err := os.Stat(tool.path); err != nil {
			t.fail("after Remove the tool is gone: %v", err)
		}
		closes()

		// Windows: the folder of the tool goes in the Path variable of the account.
		const bin = `C:\Users\Ana Maria\AppData\Local\Programs\brr\bin`
		windows := clitool.Status{State: clitool.Absent, How: clitool.PathVariable, Tool: bin + `\brr.exe`, Place: bin, ByHand: bin, Searched: true}
		adds := cliLooks{Title: cliOffer, Says: "Install adds the folder of the command line tool, " + bin + ", to the Path variable of your account, where a terminal finds it. Nothing else changes.",
			Over:  []string{"Or add that folder to Path by hand: search the Start menu for “environment variables” and edit the ones of your account."},
			Lines: []string{bin}, Install: true}
		added := cliLooks{Title: cliReady, Says: "Type brr in a new terminal window. The tool's folder, " + bin + ", is in the Path variable of your account.", Remove: true}
		tool.as(&windows, nil)
		open()
		t.cliShows("the dialog of Windows", adds)
		t.picture("cli-windows.png")
		click("install")
		t.cliShows("Install, on Windows", added)
		// What Windows refuses is shown, and the dialog stays as it was.
		tool.answers(errors.New("Access is denied."))
		click("remove")
		refused := added
		refused.Problem = "The command line tool could not be removed: Access is denied."
		t.cliShows("a Remove that Windows refused", refused)
		tool.answers(nil)
		click("remove")
		t.cliShows("Remove, on Windows", adds)
		asked("on Windows", "install: ", "remove: ", "remove: ")
		closes()

		// A package of Linux: the tool is where terminals look, and not the app's to change.
		tool.as(&clitool.Status{State: clitool.Ready, How: clitool.Link, Tool: "/usr/bin/brr", Place: "/usr/bin/brr", Fixed: true, Searched: true}, nil)
		open()
		t.cliShows("the dialog for a tool from a package", cliLooks{Title: cliReady, Says: "Type brr in a terminal window. The tool is at /usr/bin/brr, where it was installed with the app."})
		closes()

		// The archive of Linux, where no terminal searches ~/.local/bin yet: the line for the shell's file, before and after.
		const home, line = "/home/ana/.local/bin", `export PATH="$HOME/.local/bin:$PATH"`
		byHand := "mkdir -p " + home + " && ln -sfn /home/ana/brr/brr " + home + "/brr"
		searches := "Terminals may not search " + home + " yet. Many systems add it at the next login; if brr is still not found then, add this line to ~/.bashrc:"
		tool.as(&clitool.Status{State: clitool.Absent, How: clitool.Link, Tool: "/home/ana/brr/brr", Place: home + "/brr", ByHand: byHand,
			Profile: &clitool.Profile{Folder: home, File: "~/.bashrc", Line: line}}, nil)
		open()
		t.cliShows("the dialog for a folder that no terminal searches", cliLooks{Title: cliOffer, Says: fmt.Sprintf(cliToLink, home+"/brr"),
			Over: []string{cliByHand, searches}, Lines: []string{byHand, line}, Install: true})
		t.picture("cli-linux.png")
		click("install")
		t.cliShows("Install, for a folder that no terminal searches", cliLooks{Title: cliReady, Says: fmt.Sprintf(cliLinked, home+"/brr"),
			Over: []string{searches}, Lines: []string{line}, Remove: true})
		closes()

		// A Mac, where /usr/local/bin is the system's: macOS asks, and the user may turn it down.
		const helper, system = "/Applications/brr.app/Contents/Helpers/brr", "/usr/local/bin/brr"
		sudo := "sudo ln -sfn " + helper + " " + system
		asks := cliLooks{Title: cliOffer, Says: fmt.Sprintf(cliToLink, system) + " macOS asks for an administrator's password, because that folder belongs to the system.",
			Over: []string{cliByHand}, Lines: []string{sudo}, Install: true}
		why := "install: brr wants to put a link to its command line tool in /usr/local/bin."
		tool.as(&clitool.Status{State: clitool.Absent, How: clitool.Link, Tool: helper, Place: system, Admin: true, ByHand: sudo, Searched: true}, clitool.ErrCancelled)
		open()
		t.cliShows("the dialog for a folder of the system", asks)
		click("install")
		asked("a question that is turned down", why)
		t.cliShows("a question that is turned down", asks) // it says nothing: the user knows
		tool.answers(errors.New("ln: " + system + ": Read-only file system"))
		click("install")
		asked("a step that the system refused", why, why)
		asks.Problem = "The command line tool could not be installed: ln: " + system + ": Read-only file system"
		t.cliShows("a step that the system refused", asks)
		t.picture("cli-refused.png")
		closes()

		// A link of another copy of the app: Install points it here.
		const older = "/Users/ana/Old Apps/brr.app/Contents/Helpers/brr"
		tool.as(&clitool.Status{State: clitool.Elsewhere, How: clitool.Link, Tool: helper, Place: system, Other: older, ByHand: "ln -sfn " + helper + " " + system, Searched: true}, nil)
		open()
		t.cliShows("the dialog for a link of another copy", cliLooks{Title: cliOffer,
			Says: "The link at " + system + " leads to another copy of the tool, " + older + ". Install points it at the one that came with this app.",
			Over: []string{cliByHand}, Lines: []string{"ln -sfn " + helper + " " + system}, Install: true})
		click("install")
		t.cliShows("Install over a link of another copy", cliLooks{Title: cliReady, Says: fmt.Sprintf(cliLinked, system), Remove: true})
		closes()

		// An app that runs from its disk image: nothing is offered.
		tool.as(&clitool.Status{State: clitool.Adrift, How: clitool.Link, Tool: "/Volumes/brr/brr.app/Contents/Helpers/brr", Place: system, Searched: true}, nil)
		open()
		t.cliShows("the dialog for an app on its disk image", cliLooks{Title: "Move brr to Applications first",
			Says: "The app is running from its disk image, or from a temporary copy that macOS made, so a link to its tool would not last. " +
				"Drag brr into the Applications folder, open it from there and choose Command Line Tool… again."})
		if got := tool.was(); len(got) != 0 {
			t.fail("an app on its disk image: the tool was asked %q", got)
		}
		closes()
		t.note("the link was made and taken away in the check's own folder, %s; the other systems were shown for a tool that stands in", folder)
	})
}

// cliStep uses the entry of the menu and its dialog as a person would.
func (h *hands) cliStep() step {
	return h.step("Command Line Tool… of the application menu says that no terminal finds brr yet and shows the command that does it by hand, and changes nothing; "+
		"a click on Install makes the link and the dialog says that brr is ready; a click on Remove takes the link away; a file of another program with that name is left alone; a click on Close puts the dialog away", func(t *trial) {
		tool := checkCLI
		if tool == nil {
			t.fail("the check has no command line tool to offer")
		}
		if bar := menuBar(); !strings.Contains(bar, core.ProgramName+" > [About "+core.ProgramName+" | Check for Updates… | - | "+cliEntry+" | - | ") {
			t.fail("the application menu does not hold %q under Check for Updates…: %s", cliEntry, bar)
		}
		// linked says where the link leads, on the disk.
		linked := func() string {
			target, err := os.Readlink(tool.link)
			if err != nil {
				if _, missing := os.Lstat(tool.link); missing != nil {
					return cliMissing
				}
				return "a file of its own"
			}
			return target
		}
		on := func(what, want string) {
			if got := linked(); got != want {
				t.fail("%s: %s holds %s, want %s", what, tool.link, got, want)
			}
		}
		command := "ln -sfn " + tool.path + " " + tool.link
		folder := strings.TrimSuffix(tool.link, "/"+core.ProgramName)
		offers := cliLooks{Title: cliOffer, Says: fmt.Sprintf(cliToLink, tool.link), Over: []string{cliByHand}, Lines: []string{"mkdir -p " + folder + " && " + command}, Install: true}

		// Nothing answers to the name yet: the dialog offers, and shows the command, the folder to make included.
		on("before the entry is chosen", cliMissing)
		t.inBar(cliEntry)
		t.cliShows("the entry", offers)
		on("with the dialog open", cliMissing)
		t.picture("cli.png")

		// Install: the link is there, and leads to the tool.
		t.click(t.at(cliPart("install"), 0.5), 0)
		t.cliShows("a click on Install", cliLooks{Title: cliReady, Says: fmt.Sprintf(cliLinked, tool.link), Remove: true})
		on("after Install", tool.path)
		t.picture("cli-ready.png")

		// Remove: the link is gone, and the tool is not.
		t.click(t.at(cliPart("remove"), 0.5), 0)
		offers.Lines = []string{command}
		t.cliShows("a click on Remove", offers)
		on("after Remove", cliMissing)
		if _, err := os.Stat(tool.path); err != nil {
			t.fail("after Remove the tool is gone: %v", err)
		}
		closes := func() {
			t.click(t.at(cliPart("close"), 0.5), 0)
			t.expect("a click on Close", `return [!`+cliDialog+`.open, "it is still open"];`)
		}
		closes()

		// A file of another program has the name: the dialog says so, and offers nothing that would touch it.
		if err := os.WriteFile(tool.link, []byte("another program"), 0o755); err != nil {
			t.fail("no file to stand in the way: %v", err)
		}
		defer os.Remove(tool.link)
		t.inBar(cliEntry)
		t.cliShows("a file with that name", cliLooks{Title: "Another brr is in the way", Says: tool.link + " is not a link that brr made, so it is left as it is. " +
			"To use the tool that came with this app, move that file away and choose Command Line Tool… again."})
		on("with a file in the way", "a file of its own")
		closes()
		t.note("the link was made and taken away in the check's own folder, %s", folder)
	})
}
