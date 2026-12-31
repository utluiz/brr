//go:build windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows/registry"

	"brr/core"
	"brr/platform/clitool"
)

// checkPath is the key of the user's part of the registry under which the
// check keeps a Path variable of its own. The user's variable is under
// Environment, and stays as it is.
var checkPath = fmt.Sprintf(`Software\%s-check-%d`, core.ProgramName, os.Getpid())

// newCheckTool makes the tool of the check under dir: a file that stands
// for brr.exe, in a folder of its own as the download has it. Its folder
// goes in the variable under checkPath, and no program is told.
func newCheckTool(dir string) *checkTool {
	path := filepath.Join(dir, "app", clitool.InFolder, core.ProgramName+".exe")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		return nil
	}
	return &checkTool{CLI: clitool.Under(path, checkPath), path: path}
}

// tidy takes the check's variable out of the registry, for a step that
// fails halfway too.
func (c *checkTool) tidy() {
	_ = registry.DeleteKey(registry.CURRENT_USER, checkPath)
}

// cliHere uses the dialog on this system, where the Path variable makes
// the tool known. The entry of the Help menu opens it, chosen in the
// window's own menu bar. Looking changes nothing; Install puts the tool's
// folder first in the variable and Remove takes it out, and the folders of
// other programs stay as they were written. It returns what it did, for
// the step's note.
func (t *trial) cliHere(tool *checkTool, open func(), click func(button string), closes func()) string {
	folder := filepath.Dir(tool.path)
	// What other programs put in the variable, each written its own way.
	const others = `C:\one;"C:\two words\";%SystemRoot%\three`
	key, _, err := registry.CreateKey(registry.CURRENT_USER, checkPath, registry.SET_VALUE)
	if err == nil {
		err = key.SetExpandStringValue("Path", others)
		_ = key.Close()
	}
	if err != nil {
		t.fail("the check cannot keep a variable of its own in the registry, under %s: %v", checkPath, err)
	}
	// holds waits for the variable to be this, still a text that names other variables.
	holds := func(what, want string) {
		for deadline := time.Now().Add(patience); ; time.Sleep(20 * time.Millisecond) {
			got, kind := cliMissing, uint32(0)
			if key, err := registry.OpenKey(registry.CURRENT_USER, checkPath, registry.QUERY_VALUE); err == nil {
				if list, of, err := key.GetStringValue("Path"); err == nil {
					got, kind = list, of
				}
				_ = key.Close()
			}
			if got == want && kind == registry.EXPAND_SZ {
				return
			}
			if time.Now().After(deadline) {
				t.fail("%s: the variable of the check holds %q, of kind %d, want %q, of kind %d", what, got, kind, want, registry.EXPAND_SZ)
			}
		}
	}

	if bar := menuBar(); !strings.Contains(bar, "Help > ["+cliEntry+" | - | Check for Updates… | About "+core.ProgramName+"]") {
		t.fail("the Help menu does not hold %q over Check for Updates…: %s", cliEntry, bar)
	}
	adds := cliLooks{Title: cliOffer, Says: "Install adds the folder of the command line tool, " + folder + ", to the Path variable of your account, where a terminal finds it. Nothing else changes.",
		Over:  []string{"Or add that folder to Path by hand: search the Start menu for “environment variables” and edit the ones of your account."},
		Lines: []string{folder}, Install: true}
	added := cliLooks{Title: cliReady, Says: "Type brr in a new terminal window. The tool's folder, " + folder + ", is in the Path variable of your account.", Remove: true}
	holds("before the dialog", others)
	t.inBar(cliEntry)
	t.cliShows("the entry of the Help menu", adds)
	t.expect("the folder in the sentence", `const path = `+cliPart("says")+`.querySelector("code");
		return [path?.textContent === `+fmt.Sprintf("%q", folder)+` && path.getAttribute("translate") === "no", "it sets apart " + JSON.stringify(path?.textContent ?? "")];`)
	holds("with the dialog open", others)
	click("install")
	t.cliShows("Install, on this system", added)
	holds("after Install", folder+";"+others)
	closes()
	open() // asked again, the app reads the registry
	t.cliShows("the dialog, once the folder is in the variable", added)
	click("remove")
	t.cliShows("Remove, on this system", adds)
	holds("after Remove", others)
	if _, err := os.Stat(tool.path); err != nil {
		t.fail("after Remove the tool is gone: %v", err)
	}
	closes()
	return "the entry of the Help menu opened the dialog; the tool's folder was put in a Path variable of the check's own, under " + checkPath + " of the registry, and taken out again, and the folders of other programs stayed as written"
}
