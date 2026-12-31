//go:build !windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"brr/core"
	"brr/platform/clitool"
)

// newCheckTool makes the tool of the check under dir: a file that stands
// for brr, and the folder its link goes in, which is not there yet.
func newCheckTool(dir string) *checkTool {
	path, bin := filepath.Join(dir, "app", core.ProgramName), filepath.Join(dir, "bin")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return nil
	}
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"), 0o755); err != nil {
		return nil
	}
	return &checkTool{CLI: clitool.At(path, bin), path: path, link: filepath.Join(bin, core.ProgramName)}
}

// tidy takes away what Install made, for a step that fails halfway too:
// the link, and the folder it is in, which the step with the menu bar
// starts without.
func (c *checkTool) tidy() {
	_ = os.Remove(c.link)
	_ = os.Remove(filepath.Dir(c.link))
}

// cliHere uses the dialog on this system, where a link makes the tool
// known: nothing answers to the name yet, looking changes nothing, Install
// makes the link on the disk and Remove takes it away. It returns what it
// did, for the step's note.
func (t *trial) cliHere(tool *checkTool, open func(), click func(button string), closes func()) string {
	folder := strings.TrimSuffix(tool.link, string(os.PathSeparator)+core.ProgramName)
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
	return "the link was made and taken away in the check's own folder, " + folder
}
