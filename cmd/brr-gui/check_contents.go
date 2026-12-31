package main

import (
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
)

// contentsStep puts a photo in the folder and gives it a name made of
// what is inside it. It uses the page alone, no click and no key of the
// system, so it is tried wherever the check runs.
func (h *hands) contentsStep() step {
	return h.step("What a camera wrote in a photo goes into its name: the Auto Date panel offers the date it was taken, the list of tokens offers it and the camera, "+
		"and a file that is no photo keeps its name and says why", func(t *trial) {
		const (
			field = `((name) => document.querySelector('[data-field="' + name + '"]'))`
			list  = `document.querySelector("#token-list")`
			shown = `(` + list + `.hidden ? [] : [...` + list + `.querySelectorAll(".choice")].map((row) => row.firstChild.textContent))`
		)
		// set gives a control of a rule a value, as a person's choice or typing does.
		set := func(name, value string) {
			t.read(fmt.Sprintf(`(() => { const f = %s(%q); f.focus(); f.value = %q; f.dispatchEvent(new Event("input", { bubbles: true })); return ""; })()`, field, name, value))
		}
		row := func(name string) string {
			return fmt.Sprintf(`rows().find((row) => row.textContent.includes(%q))`, name)
		}
		front := func() { t.read(`(window.dispatchEvent(new Event("focus")), "")`) }
		var n int
		if _, err := fmt.Sscan(t.read(`rows().length`), &n); err != nil || n == 0 {
			t.fail("the list shows no items to start with: %v", err)
		}
		prefix, mode, kind := t.read(`prefix().value`), t.read(field+`("date.mode").value`), t.read(field+`("date.type").value`)
		was := t.read(`files()`)

		photo := filepath.Join(t.folder, "zz_photo.jpg")
		if err := os.WriteFile(photo, checkPhoto(), 0o644); err != nil {
			t.fail("cannot make a photo: %v", err)
		}
		// The rules and the folder are left as they were found, also when the step fails.
		defer func() {
			_ = os.Remove(photo)
			t.look(fmt.Sprintf(`
				for (const [name, value] of [["add.prefix", %q], ["date.mode", %q], ["date.type", %q]]) {
					const f = %s(name);
					if (f && f.value !== value) { f.value = value; f.dispatchEvent(new Event("input", { bubbles: true })); }
				}
				window.dispatchEvent(new Event("focus"));
				return [true, ""];`, prefix, mode, kind, field))
			// The page sends an edit a moment after it is made, and a page that is left
			// meanwhile never sends it: the step is over when the list is as it was found.
			t.see(fmt.Sprintf(`return [files() === %q, files().slice(0, 200)];`, was))
		}()
		front()
		t.expect("a photo put in the folder", fmt.Sprintf(`return [rows().length === %d && files().includes("zz_photo.jpg"), "the list shows " + rows().length + " items: " + files().slice(0, 200)];`, n+1))
		t.read(`(mouse(` + row("zz_photo") + `, "mousedown"), "")`)
		t.expect("a click on the photo", `return [picked() === "zz_photo" && counted(1), picked() + " selected"];`)

		// The Auto Date panel: the date the photo was taken is one of its kinds of date.
		t.expect("the kinds of date of the Auto Date panel", `const kinds = [...`+field+`("date.type").options].map((o) => o.value + " (" + o.textContent.trim() + ")");
			return [kinds.some((k) => k.startsWith("taken (") && k.length > 9), kinds.join(", ")];`)
		set("date.type", "taken")
		set("date.mode", "prefix")
		t.expect("the date the photo was taken, before its name", `return [files().includes("2019-05-17_zz_photo.jpg"), "the names: " + files().slice(-120)];`)

		// The list of tokens: with nothing typed, the photo's tokens stand under a
		// heading of their own, in plain words; a word finds them, also by what
		// they are: "pho" finds the date a photo was taken.
		set("add.prefix", "{")
		t.expect("the heading over the tokens of a photo", `const first = [...`+list+`.querySelectorAll(".choice")].find((row) => row.firstChild.textContent === "{photo.camera}");
			const heading = first?.previousElementSibling;
			return [!!heading && heading.classList.contains("group") && /^[A-Z][a-z]+( [a-z]+)*$/.test(heading.textContent), "over {photo.camera} stands " + JSON.stringify(heading?.textContent ?? null)];`)
		set("add.prefix", "{pho")
		t.expect("the tokens that pho finds", `return [`+shown+`[0] === "{photo.camera}" && `+shown+`.includes("{image.width}") === false && `+shown+`.includes("{taken}") && !`+shown+`.includes("{name}"),
			"the list shows " + (`+shown+`.join(" ") || "nothing")];`)
		set("add.prefix", "{tak")
		t.expect("the token of the date taken", `return [`+shown+`[0] === "{taken}", "the list shows " + (`+shown+`.join(" ") || "nothing")];`)
		set("add.prefix", "{photo.camera} ")
		t.expect("the camera and the date in the name", `return [`+list+`.hidden && /2019-05-17_Canon EOS R5 zz_photo\.jpg|Canon EOS R5 2019-05-17_zz_photo\.jpg/.test(files()), "the names: " + files().slice(-120)];`)
		t.picture("photo-tokens.png")

		// A file that is no photo has no such date: it keeps its name, and the list says why.
		set("add.prefix", "")
		t.read(`(mouse(` + row("notes") + `, "mousedown"), "")`)
		t.expect("a file that is no photo", `const said = `+row("notes")+`.textContent + " " + [...`+row("notes")+`.querySelectorAll("[title]")].map((node) => node.title).join(" ");
			return [picked() === "notes" && !files().includes("_notes.txt") && /taken/.test(said), picked() + " selected; its row says: " + said.slice(0, 200)];`)
		t.read(`(mouse(rows()[0], "mousedown"), "")`)
	})
}

// checkPhoto is a JPEG with what a camera writes in one, and no picture:
// the camera's name, and when the photo was taken.
func checkPhoto() []byte {
	le := binary.LittleEndian
	tiff := []byte("II*\x00\x08\x00\x00\x00")
	entry := func(tag, kind uint16, count, value uint32) {
		tiff = le.AppendUint32(le.AppendUint32(le.AppendUint16(le.AppendUint16(tiff, tag), kind), count), value)
	}
	// The first directory: the camera, and where the directory of the shot is.
	tiff = le.AppendUint16(tiff, 2)
	entry(0x0110, 2, 13, 38)
	entry(0x8769, 4, 1, 52)
	tiff = append(le.AppendUint32(tiff, 0), "Canon EOS R5\x00\x00"...)
	// The directory of the shot: when.
	tiff = le.AppendUint16(tiff, 1)
	entry(0x9003, 2, 20, 70)
	tiff = append(le.AppendUint32(tiff, 0), "2019:05:17 14:03:05\x00"...)
	segment := func(mark byte, data []byte) []byte {
		return append(binary.BigEndian.AppendUint16([]byte{0xFF, mark}, uint16(len(data)+2)), data...)
	}
	out := append([]byte{0xFF, 0xD8}, segment(0xE1, append([]byte("Exif\x00\x00"), tiff...))...)
	out = append(out, segment(0xC0, []byte{8, 0, 24, 0, 32, 1, 1, 0x11, 0})...)
	return append(out, 0xFF, 0xDA, 0, 2, 0xFF, 0xD9)
}
