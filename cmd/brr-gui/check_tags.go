package main

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// tagsStep puts two songs in the folder and writes their titles with a
// step of Recipe. Rules that write into the files are not a rename like
// another: the list says what each tag holds and gets, the main button
// says Update, and it asks first. The step uses the page alone, no click
// and no key of the system, so it is tried wherever the check runs.
func (h *hands) tagsStep() step {
	return h.step("A step that writes the tags of songs: the list shows each tag with what it holds and what it gets, Rename says Update and asks first "+
		"with a warning to keep a backup, Cancel writes nothing, Do not ask again is kept, the files are written, and Undo, which says Undo Update "+
		"in the window and in the menu bar, gives back the very files; a song that would not come out as it was is left as it is and named in a dialog; "+
		"Show File Tags lists what one song holds, each tag with its name, its value and its token", func(t *trial) {
		const (
			says   = "This operation will update the content of the files. Make sure you have a backup."
			dialog = `document.querySelector("dialog.confirm")`
			button = `document.querySelector("#rename")`
			footer = `document.querySelector("#chain").textContent`
			counts = `document.querySelector("#counts").textContent`
			stands = `"the button says " + ` + button + `.textContent + (` + button + `.disabled ? " (off)" : "") + "; the counts: " + ` + counts + ` + "; the footer: " + ` + footer + ` +
				"; the list: " + rows().map((row) => row.cells[1].textContent + " [" + row.cells[5].textContent + "]").join(" | ").slice(0, 400)`
		)
		row := func(name string) string {
			return fmt.Sprintf(`rows().find((row) => row.textContent.includes(%q))`, name)
		}
		field := func(name string) string {
			return fmt.Sprintf(`document.querySelector('#steps .step [data-name="%s"]')`, name)
		}
		update2 := fmt.Sprintf("%q", onButton("Update 2 Items")) // what the main button says for two songs
		front := func() { t.read(`(window.dispatchEvent(new Event("focus")), "")`) }
		// undoSays waits for Undo to be named so: the button of the window, as a button of this system
		// shows a label, and the entry of the Actions menu, which the session tells of it. The check has
		// a menu bar on macOS and on Windows: there the entry is read, and the bar itself.
		undoSays := func(what, name, tip string) {
			t.expect(what+": the Undo button", fmt.Sprintf(`const b = document.querySelector("#undo");
				return [b.textContent.trim() === %q && b.title.startsWith(%q), "it says " + b.textContent + ", and as a tip: " + b.title];`, onButton(name), tip))
			menu := h.s.app.Menu.GetApplicationMenu()
			if menu == nil {
				return
			}
			for deadline := time.Now().Add(patience); ; time.Sleep(20 * time.Millisecond) {
				shown := menuBar()
				if menu.FindByLabel(name) != nil && (shown == "" || strings.Contains(shown, name)) {
					return
				}
				if time.Now().After(deadline) {
					t.fail("%s: the Actions menu has no entry %q: %s", what, name, shown)
				}
			}
		}
		click := func(element string) { t.read(`(` + element + `.click(), "")`) }
		mode, was := t.read(`location.pathname.split("/")[2]`), t.read(`files()`)
		var n int
		if _, err := fmt.Sscan(t.read(`rows().length`), &n); err != nil || n == 0 {
			t.fail("the list shows no items to start with: %v", err)
		}

		songs := map[string][]byte{"zz_song.flac": checkFLAC(), "zz_tune.mp3": checkMP3()}
		held := func(what string, want map[string]string) {
			for name, text := range want {
				data, err := os.ReadFile(filepath.Join(t.folder, name))
				if err != nil {
					t.fail("%s: %v", what, err)
				}
				if same := bytes.Equal(data, songs[name]); text == "" && !same || text != "" && !bytes.Contains(data, []byte(text)) {
					t.fail("%s: %s holds %d bytes, held %d, and %q is not in it", what, name, len(data), len(songs[name]), text)
				}
			}
		}
		for name, data := range songs {
			if err := os.WriteFile(filepath.Join(t.folder, name), data, 0o644); err != nil {
				t.fail("cannot make a song: %v", err)
			}
		}
		// The rules, the question and the folder are left as they were found, also when the step fails.
		defer func() {
			for name := range songs {
				_ = os.Remove(filepath.Join(t.folder, name))
			}
			t.see(`document.querySelector("dialog[open]")?.close();
				document.removeEventListener("close", window.checkNoClose, true);
				if (!window.checkTagsLeft) { window.checkTagsLeft = true; shell.keep({ skip_update_warning: false }); await shell.api("reset", {}); }
				return [true, ""];`)
			t.settle()
			h.s.switchMode(mode)
			// The step is over when the list is as it was found: the songs gone, no rule left.
			t.see(fmt.Sprintf(`if (location.pathname !== "/modes/%s/") return [false, location.pathname];
				window.dispatchEvent(new Event("focus"));
				if (rows().length !== %d) return [false, rows().length + " items"];
				if (!rows()[0].classList.contains("sel") || rows().filter((row) => row.classList.contains("sel")).length !== 1) mouse(rows()[0], "mousedown");
				return [files() === %q, files().slice(0, 200)];`, mode, n, was))
		}()

		h.s.switchMode("recipe")
		t.expect("the Recipe mode", `return [location.pathname === "/modes/recipe/" && !!document.querySelector('.chip[data-group="Tags"]'),
			location.pathname + "; the actions: " + [...document.querySelectorAll("#chips .chip")].map((c) => c.textContent).join(", ")];`)
		// A dialog says that it has closed with the next picture WebView2 draws, and the hidden window
		// of the check draws none there. The step keeps that event from the page on every system, so
		// what goes on after a dialog is tried everywhere as Windows has it.
		t.read(`(window.checkNoClose = (e) => e.stopImmediatePropagation(), document.addEventListener("close", window.checkNoClose, true), "")`)
		front()
		t.expect("two songs put in the folder", fmt.Sprintf(`return [rows().length === %d && files().includes("zz_song.flac") && files().includes("zz_tune.mp3"), "the list shows " + rows().length + " items: " + files().slice(0, 200)];`, n+2))
		t.read(`(mouse(` + row("zz_song") + `, "mousedown"), "")`)
		t.read(`(mouse(` + row("zz_tune") + `, "mousedown", { shiftKey: true }), "")`)
		t.expect("a click on the first song and Shift and a click on the second", `return [picked() === "zz_song+zz_tune" && counted(2), picked() + " selected"];`)
		t.expect("no rules yet", `return [`+button+`.textContent.trim() === "Rename" && `+button+`.disabled && !document.querySelector("#steps .step"), `+stands+`];`)
		undoSays("before anything is written", "Undo Rename", "Put back the names from before the last rename")

		// The step: its sentence names the tag in words, and starts with the name of the file as the title.
		click(`document.querySelector('.chip[data-group="Tags"]')`)
		t.expect("a click on Tags", `const tag = `+field("field")+`, text = `+field("text")+`;
			const tags = tag ? [...tag.options].map((o) => o.textContent.trim()) : [];
			return [!!tag && tag.value === "audio.title" && text?.value === "{name}" && tags[0] === "Title" && tags.includes("Beats per minute") && tags.length === 10 &&
				!tags.some((name) => /[._]|audio/.test(name)), "the tags: " + tags.join(", ") + "; the text: " + JSON.stringify(text?.value)];`)
		// The list: under each name, the tag with what it holds and what it gets. The button says what it does now.
		t.expect("what the step writes, in the list", `const song = `+row("zz_song")+`, tune = `+row("zz_tune")+`;
			return [song.querySelector(".tags")?.textContent === "Title: empty → zz_song" && tune.querySelector(".tags")?.textContent === "Title: Old title → zz_tune" &&
				song.cells[5].textContent === "→ Update" && song.cells[1].textContent.startsWith("zz_song.flac") && !!tune.querySelector(".tags del") && !!tune.querySelector(".tags ins") &&
				`+button+`.textContent.trim() === `+update2+` && !`+button+`.disabled && `+counts+`.includes("2 to update") && !`+counts+`.includes("rename") &&
				document.querySelector("#steps .step .result").textContent === "2 updated", `+stands+` + "; the step says " + document.querySelector("#steps .step .result").textContent];`)
		t.picture("tags-update.png")

		// The button asks first. Cancel writes nothing.
		click(button)
		t.expect("the question before the files are written", fmt.Sprintf(`const d = %s;
			return [!!d?.open && d.querySelector("#confirm-says").textContent === %q && d.querySelector("h2").textContent === "Update the content of 2 files?" &&
				!d.querySelector("#confirm-skip").checked && d.querySelector("#confirm-skip").closest("label").textContent.trim() === "Do not ask again" &&
				document.activeElement.id === "confirm-yes" && d.querySelector("#confirm-yes").textContent.trim() === "Update" && d.querySelector("#confirm-no").textContent.trim() === "Cancel",
				d?.open ? "it says: " + d.textContent.replace(/\s+/g, " ") + "; the keyboard is in " + (document.activeElement.id || document.activeElement.tagName) : "no question"];`, dialog, says))
		t.picture("tags-confirm.png")
		click(`document.querySelector("#confirm-skip")`) // ticked, and then cancelled: it is not kept
		click(`document.querySelector("#confirm-no")`)
		t.expect("a click on Cancel", `return [!`+dialog+`.open && `+button+`.textContent.trim() === `+update2+` && !/Updated/.test(`+footer+`), `+stands+`];`)
		t.settle()
		held("after Cancel", map[string]string{"zz_song.flac": "", "zz_tune.mp3": ""})

		// The key of the button asks too, and no second time behind the question. Do not ask again, and Update.
		key := `(document.dispatchEvent(new KeyboardEvent("keydown", { key: "Enter", metaKey: true, ctrlKey: true, bubbles: true, cancelable: true })), "")`
		t.read(key)
		t.expect("the key of the button", `const d = `+dialog+`; return [!!d.open && !d.querySelector("#confirm-skip").checked, d.open ? "Do not ask again is " + d.querySelector("#confirm-skip").checked : "no question"];`)
		t.read(key)
		click(`document.querySelector("#confirm-skip")`)
		click(`document.querySelector("#confirm-yes")`)
		t.expect("a click on Update", `return [!`+dialog+`.open && `+footer+`.startsWith("Updated 2 files.") && `+footer+`.includes("Undo") && `+button+`.disabled &&
			!document.querySelector("#files .tags") && files().includes("zz_song.flac") && files().includes("zz_tune.mp3") &&
			document.querySelector("#steps .step .result").textContent === "no change", `+stands+` + "; the step says " + document.querySelector("#steps .step .result").textContent];`)
		held("after Update", map[string]string{"zz_song.flac": "TITLE=zz_song", "zz_tune.mp3": "zz_tune"})
		undoSays("after Update", "Undo Update", "Put the files back as they were before the last update")
		for deadline := time.Now().Add(patience); !h.s.session.Layout().SkipUpdateWarning; time.Sleep(50 * time.Millisecond) {
			if time.Now().After(deadline) {
				t.fail("Do not ask again was not kept for the next run")
			}
		}

		// Another title: the files are written at once, with no question.
		t.read(`(() => { const f = ` + field("text") + `; f.focus(); f.value = "{name} live"; f.dispatchEvent(new Event("input", { bubbles: true })); return ""; })()`)
		t.expect("another text for the title", `return [`+row("zz_song")+`.querySelector(".tags")?.textContent === "Title: zz_song → zz_song live" && `+button+`.textContent.trim() === `+update2+` && !`+button+`.disabled, `+stands+`];`)
		click(button)
		t.expect("Update with Do not ask again kept", `return [!`+dialog+`.open && `+footer+`.startsWith("Updated 2 files.") && `+button+`.disabled, `+stands+` + (`+dialog+`.open ? "; the question is open" : "")];`)
		held("after the second Update", map[string]string{"zz_song.flac": "TITLE=zz_song live", "zz_tune.mp3": "zz_tune live"})

		// A song whose sound is not what the run left, though as long: the undo would not give back the
		// very file. It is left as it is and named in a dialog, with the reason; the other song is put back.
		tune := filepath.Join(t.folder, "zz_tune.mp3")
		written, err := os.ReadFile(tune)
		if err != nil {
			t.fail("the song that was written: %v", err)
		}
		other := bytes.Clone(written)
		other[len(other)-1] ^= 0xFF
		if err := os.WriteFile(tune, other, 0o644); err != nil {
			t.fail("cannot change the song: %v", err)
		}
		const unrestored = `document.querySelector("dialog.unrestored")`
		click(`document.querySelector("#undo")`)
		t.expect("Undo Update of a song that changed", `const d = `+unrestored+`, items = d ? [...d.querySelectorAll("#unrestored-list li")] : [];
			return [!!d?.open && d.querySelector("h2").textContent === "Something went wrong" &&
				d.querySelector("#unrestored-says").textContent === "A file could not be restored to its original state and was left as it is." &&
				items.length === 1 && items[0].querySelector(".name").textContent === "zz_tune.mp3" &&
				items[0].querySelector(".why").textContent === "what it held before does not come out as it was" &&
				document.activeElement.id === "unrestored-close" && d.querySelector("#unrestored-close").textContent.trim() === "Close" &&
				`+footer+`.startsWith("Cannot restore zz_tune.mp3") && !document.querySelector("#undo").disabled,
				(d?.open ? "it says: " + d.textContent.replace(/\s+/g, " ").slice(0, 300) + "; the keyboard is in " + (document.activeElement.id || document.activeElement.tagName) : "no dialog") + "; " + `+stands+`];`)
		t.picture("tags-unrestored.png")
		if now, _ := os.ReadFile(tune); !bytes.Equal(now, other) {
			t.fail("the song that would not come out as it was has been touched: %d bytes, were %d", len(now), len(other))
		}
		held("after an undo that left a song as it is", map[string]string{"zz_song.flac": "TITLE=zz_song", "zz_tune.mp3": "zz_tune live"})
		// Undo does nothing behind the dialog, and is still Undo Update: the run is not taken back yet.
		click(`document.querySelector("#undo")`)
		click(`document.querySelector("#unrestored-close")`)
		t.expect("a click on Close", `return [!`+unrestored+`.open && `+footer+`.startsWith("Cannot restore zz_tune.mp3"), (`+unrestored+`.open ? "the dialog is open; " : "") + `+stands+`];`)
		undoSays("after an undo that left a song as it is", "Undo Update", "Put the files back as they were before the last update")
		// The song is as the run left it again: the same Undo finishes, with no dialog.
		if err := os.WriteFile(tune, written, 0o644); err != nil {
			t.fail("cannot put the song back: %v", err)
		}
		click(`document.querySelector("#undo")`)
		t.expect("Undo Update", `return [`+footer+`.startsWith("Undone. The files are as they were.") && `+row("zz_song")+`.querySelector(".tags")?.textContent === "Title: zz_song → zz_song live" &&
			!`+unrestored+`.open, `+stands+`];`)
		held("after Undo Update", map[string]string{"zz_song.flac": "TITLE=zz_song", "zz_tune.mp3": "zz_tune"})
		// Undo, a second time: what the files held comes back, to the last byte, and nothing is left to undo.
		click(`document.querySelector("#undo")`)
		t.expect("Undo Update again", `return [`+footer+`.startsWith("Undone. The files are as they were.") && `+row("zz_tune")+`.querySelector(".tags")?.textContent === "Title: Old title → zz_tune live" &&
			document.querySelector("#undo").disabled, `+stands+`];`)
		held("after the second Undo Update", map[string]string{"zz_song.flac": "", "zz_tune.mp3": ""})
		undoSays("with nothing left to undo", "Undo Rename", "Put back the names from before the last rename")

		// Show File Tags, as the menu of a file asks for it: what the one selected song holds, and a line
		// that says the list is not all a file can hold. A dialog that is open keeps the menus off the page.
		tags := `document.querySelector("dialog.file-tags")`
		t.read(`(mouse(` + row("zz_tune") + `, "mousedown"), "")`)
		t.expect("a click on one song", `return [picked() === "zz_tune", picked() + " selected"];`)
		h.s.app.Event.Emit("show-tags")
		t.expect("Show File Tags", `const d = `+tags+`, said = (d?.textContent || "").replace(/\s+/g, " ");
			const names = d ? [...d.querySelectorAll("dt")].map((n) => n.textContent) : [];
			const title = d ? [...d.querySelectorAll("dt")].find((n) => n.textContent === "Title") : null;
			return [!!d?.open && d.querySelector("h2").textContent === "Tags of zz_tune.mp3" && d.querySelector("#tags-says").textContent === "Only supported tags are shown." &&
				d.querySelector("h3")?.textContent === "Song tags" && title?.nextElementSibling.textContent === "Old title" &&
				title.nextElementSibling.nextElementSibling.textContent === "{audio.title}" && !names.some((name) => /[._{]/.test(name)) &&
				document.activeElement.id === "tags-close", d?.open ? "it says: " + said.slice(0, 400) : "no dialog"];`)
		t.picture("tags-shown.png")
		h.s.app.Event.Emit("show-tags") // a second time changes nothing: the dialog is in front
		click(`document.querySelector("#tags-close")`)
		t.expect("a click on Close", `return [!`+tags+`.open && picked() === "zz_tune", (`+tags+`.open ? "the dialog is open; " : "") + picked() + " selected"];`)

		// A file that is no song cannot take a tag: the list says so, and nothing can be written.
		t.read(`(mouse(` + row("notes") + `, "mousedown"), "")`)
		t.expect("a file that is no song", `const said = `+row("notes")+`.textContent + " " + [...`+row("notes")+`.querySelectorAll("[title]")].map((node) => node.title).join(" ");
			return [picked() === "notes" && `+button+`.disabled && /MP3 and FLAC/.test(said), picked() + " selected; its row says: " + said.slice(0, 200) + "; " + `+stands+`];`)
		// Nor does it hold what Show File Tags lists.
		h.s.app.Event.Emit("show-tags")
		t.expect("Show File Tags on a file that is no song", `const d = `+tags+`;
			return [!!d?.open && /^Tags of notes/.test(d.querySelector("h2").textContent) && d.querySelector(".none")?.textContent === "No supported tags were found in this file." &&
				!d.querySelector("dt"), d?.open ? "it says: " + d.textContent.replace(/\s+/g, " ").slice(0, 300) : "no dialog"];`)
		click(`document.querySelector("#tags-close")`)
		t.expect("a click on Close", `return [!`+tags+`.open, "the dialog is open"];`)
	})
}

// checkFLAC is a FLAC file with no tags yet: what says how its sound is
// written, and a little that stands for the sound.
func checkFLAC() []byte {
	info := make([]byte, 34)
	binary.BigEndian.PutUint16(info[0:], 4096)
	binary.BigEndian.PutUint16(info[2:], 4096)
	copy(info[10:], []byte{0x0A, 0xC4, 0x42, 0xF0, 0x00, 0x00, 0xAC, 0x44}) // 44100 Hz, 2 channels, 16 bits, one second
	out := append([]byte("fLaC\x80\x00\x00\x22"), info...)
	return append(out, bytes.Repeat([]byte{0xFF, 0xF8, 0xC9, 0x18, 0, 0, 0, 0}, 64)...)
}

// checkMP3 is an MP3 file with a title in its tag, and frames of silence
// that stand for the sound.
func checkMP3() []byte {
	title := append([]byte{0}, "Old title"...)
	frame := append(binary.BigEndian.AppendUint32([]byte("TIT2"), uint32(len(title))), 0, 0)
	frame = append(frame, title...)
	out := append([]byte("ID3\x03\x00\x00\x00\x00\x00"), byte(len(frame)))
	out = append(out, frame...)
	sound := make([]byte, 417)
	copy(sound, []byte{0xFF, 0xFB, 0x90, 0x00})
	return append(out, bytes.Repeat(sound, 3)...)
}
