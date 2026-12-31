package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
)

// incompleteSteps closes a subfolder to reading, as the system closes the
// folder of another user, and renames with Subfolders on: the list is not
// whole then, and Rename asks first. The step uses the page alone, no
// click and no key of the system, so it is tried wherever a folder can be
// closed with its mode: not on Windows, and not as the administrator, who
// reads it all the same. There the session's own tests stand in for the
// folder (gui/changed_test.go), and the question is the dialog of
// check_tags.go.
func (h *hands) incompleteSteps() []step {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		return nil
	}
	return []step{h.step("A subfolder that cannot be read leaves the list incomplete: the footer says which one, the other items show their new names, "+
		"Rename asks first and says what could not be read, with the keyboard on Cancel; Cancel renames nothing, a yes renames what is listed, and Undo puts it back", func(t *trial) {
		const (
			dialog     = `document.querySelector("dialog.confirm")`
			button     = `document.querySelector("#rename")`
			footer     = `document.querySelector("#chain").textContent`
			subfolders = `document.querySelector('[data-field="filters.subfolders"]')`
			stands     = `"the button says " + ` + button + `.textContent + (` + button + `.disabled ? " (off)" : "") + "; the footer: " + ` + footer + ` + "; the list: " + files().slice(0, 300)`
		)
		click := func(element string) { t.read(`(` + element + `.click(), "")`) }
		front := func() { t.read(`(window.dispatchEvent(new Event("focus")), "")`) }
		on := func(name string) bool {
			_, err := os.Lstat(filepath.Join(t.folder, "zz_open", name))
			return err == nil
		}
		was, prefix := t.read(`files()`), t.read(`prefix().value`)
		if t.read(subfolders+`.checked`) != "false" {
			t.fail("Subfolders is on to start with")
		}

		closed, open := filepath.Join(t.folder, "zz_closed"), filepath.Join(t.folder, "zz_open")
		// The rules and the folder are left as they were found, also when the step fails.
		defer func() {
			_ = os.Chmod(closed, 0o755)
			_ = os.RemoveAll(closed)
			_ = os.RemoveAll(open)
			t.look(fmt.Sprintf(`document.querySelector("dialog[open]")?.close();
				if (%s.checked) %s.click();
				if (prefix().value !== %q) { prefix().value = %q; prefix().dispatchEvent(new Event("input", { bubbles: true })); }
				window.dispatchEvent(new Event("focus"));
				return [true, ""];`, subfolders, subfolders, prefix, prefix))
			t.see(fmt.Sprintf(`if (files() !== %q) return [false, files().slice(0, 200)];
				if (!rows()[0].classList.contains("sel") || rows().filter((row) => row.classList.contains("sel")).length !== 1) mouse(rows()[0], "mousedown");
				return [true, ""];`, was))
		}()
		for _, dir := range []string{closed, open} {
			if err := os.Mkdir(dir, 0o755); err != nil {
				t.fail("cannot make a folder: %v", err)
			}
		}
		if err := os.WriteFile(filepath.Join(open, "zz_inner.txt"), nil, 0o644); err != nil {
			t.fail("cannot make a file: %v", err)
		}
		if err := os.Chmod(closed, 0); err != nil {
			t.fail("cannot close the folder: %v", err)
		}

		// The list holds what could be read, and the footer says what could not.
		front()
		click(subfolders)
		t.expect("Subfolders, with one that cannot be read", `return [`+subfolders+`.checked && files().includes("zz_inner.txt") && /Cannot read .*zz_closed: /.test(`+footer+`), `+stands+`];`)
		t.read(`(mouse(rows().find((row) => row.textContent.includes("zz_inner")), "mousedown"), "")`)
		t.expect("a click on the file of the other subfolder", `return [picked().endsWith("zz_inner") && counted(1), picked() + " selected"];`)
		t.read(`(() => { const f = prefix(); f.focus(); f.value = "new_"; f.dispatchEvent(new Event("input", { bubbles: true })); return ""; })()`)
		t.expect("a prefix: the names that could be read show their new names", fmt.Sprintf(`return [files().includes("new_zz_inner.txt") && !%s.disabled && %s.textContent.trim() === %q, %s];`,
			button, button, onButton("Rename 1 Item"), stands))

		// Rename asks first, with what could not be read. Cancel renames nothing.
		asks := func(what string) {
			t.expect(what, fmt.Sprintf(`const d = %s, says = d?.querySelector("#confirm-says").textContent ?? "", box = d?.getBoundingClientRect();
				return [!!d?.open && d.querySelector("h2").textContent === "The list is not complete" && /^Cannot read .*zz_closed: .+\. Items that are not listed keep their names, and take no number\.$/.test(says) &&
					d.querySelector("#confirm-skip").closest("label").hidden && document.activeElement.id === "confirm-no" &&
					d.querySelector("#confirm-yes").textContent.trim() === %q && d.querySelector("#confirm-no").textContent.trim() === "Cancel" &&
					// A long path breaks inside the dialog. The web view of the check has no size on Linux: nothing is measured there.
					(innerWidth === 0 || (d.scrollWidth <= d.clientWidth && box.left >= 0 && box.right <= innerWidth)),
					d?.open ? "it says: " + d.textContent.replace(/\s+/g, " ") + "; the keyboard is in " + (document.activeElement.id || document.activeElement.tagName) : "no question; " + %s];`,
				dialog, onButton("Rename 1 Item"), stands))
		}
		click(button)
		asks("the question before a list that is not whole is renamed")
		t.picture("incomplete-confirm.png")
		click(`document.querySelector("#confirm-no")`)
		t.expect("a click on Cancel", `return [!`+dialog+`.open && !/Renamed/.test(`+footer+`) && !`+button+`.disabled, `+stands+`];`)
		t.settle()
		if !on("zz_inner.txt") || on("new_zz_inner.txt") {
			t.fail("after Cancel the file is not as it was")
		}

		// A yes renames what is listed, and Undo puts it back.
		click(button)
		asks("the question, a second time")
		click(`document.querySelector("#confirm-yes")`)
		t.expect("a click on Rename in the question", `return [!`+dialog+`.open && `+footer+`.startsWith("Renamed 1 item.") && files().includes("new_zz_inner.txt"), `+stands+`];`)
		if on("zz_inner.txt") || !on("new_zz_inner.txt") {
			t.fail("after the yes the file has no new name")
		}
		click(`document.querySelector("#undo")`)
		t.expect("Undo Rename", `return [`+footer+`.startsWith("Rename undone.") && files().includes("zz_inner.txt") && document.querySelector("#undo").disabled, `+stands+`];`)
		if !on("zz_inner.txt") || on("new_zz_inner.txt") {
			t.fail("after Undo the file is not as it was")
		}
	})}
}
