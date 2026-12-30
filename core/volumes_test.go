//go:build darwin

package core

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"

	"golang.org/x/sys/unix"
	"golang.org/x/text/unicode/norm"
)

// The renames again, on other kinds of disk. Every other test works in the
// temporary folder, which is APFS that ignores case. Here each file system
// that macOS can make gets a small disk image, mounted where the Finder
// does not show it, and the checks run in folders on it.
//
// Mounting takes seconds and cannot be done in a sandbox, so the test runs
// only when asked: mise run test:volumes, or
//
//	go test ./core/ -run TestVolumes -volumes
//
// With -v it says what each volume does with accents, odd names and long
// names. A run that is killed leaves its image attached: hdiutil info
// lists it, and hdiutil detach with its /dev/disk name lets it go.
var volumesAsked = flag.Bool("volumes", false, "run TestVolumes: renames on disk images of other file systems")

// volumeKind is a file system that hdiutil can make.
type volumeKind struct {
	fs            string // as hdiutil create -fs takes it
	megabytes     int    // about the smallest image it allows
	caseSensitive bool
}

var volumeKinds = []volumeKind{
	{"APFS", 16, false}, // what the other tests run on
	{"Case-sensitive APFS", 16, true},
	{"HFS+", 16, false},
	{"Case-sensitive HFS+", 16, true},
	{"ExFAT", 16, false},
	{"MS-DOS FAT32", 34, false},
}

// volumeRandomRuns is how often the property test runs on each volume.
const volumeRandomRuns = 60

var volumeChecks = []struct {
	name string
	run  func(t *testing.T, disk *volumeDisk)
}{
	{"case", volumeCase},
	{"case of other letters", volumeCaseOfOtherLetters},
	{"accents", volumeAccents},
	{"odd names", volumeOddNames},
	{"length", volumeLength},
	{"swaps and folders", volumeOrder},
	{"never replaces", volumeNeverReplaces},
	{"attributes", volumeAttributes},
	{"random", func(t *testing.T, disk *volumeDisk) { applyUndoProperty(t, disk.folder(t), volumeRandomRuns) }},
}

func TestVolumes(t *testing.T) {
	if !*volumesAsked {
		t.Skip("mounts disk images, so it runs only with -volumes: mise run test:volumes")
	}
	var images []string
	for _, kind := range volumeKinds {
		t.Run(kind.fs, func(t *testing.T) {
			disk := volumeAttach(t, kind)
			images = append(images, disk.image)
			for _, check := range volumeChecks {
				t.Run(check.name, func(t *testing.T) { check.run(t, disk) })
			}
		})
	}
	if len(images) == 0 {
		t.Fatal("no disk image could be made and mounted (-v says why); hdiutil does not work in a sandbox")
	}
	// Nothing stays behind: no image attached, no image file.
	attached, _ := exec.Command("hdiutil", "info").CombinedOutput()
	for _, image := range images {
		if strings.Contains(string(attached), filepath.Base(image)) {
			t.Errorf("%s is still attached", image)
		}
		if _, err := os.Lstat(image); err == nil {
			t.Errorf("%s was not deleted", image)
		}
	}
}

// volumeDisk is a mounted image.
type volumeDisk struct {
	kind    volumeKind
	image   string
	root    string // where it is mounted
	folders int
}

// volumeAttach makes an image of one file system and mounts it inside the
// test's temporary folder. A file system this macOS cannot make skips the
// test. The image is detached and deleted when the test ends, also after
// a failure.
func volumeAttach(t *testing.T, kind volumeKind) *volumeDisk {
	t.Helper()
	dir := t.TempDir() // deleted after the detach below: clean-ups run last first
	disk := &volumeDisk{kind: kind, root: filepath.Join(dir, "mount")}
	disk.image = filepath.Join(dir, fmt.Sprintf("brr-volume-%d-%d.dmg", os.Getpid(), slices.Index(volumeKinds, kind)))
	size := fmt.Sprintf("%dm", kind.megabytes)
	if out, err := exec.Command("hdiutil", "create", "-quiet", "-size", size, "-fs", kind.fs, "-volname", "BRRTEST", disk.image).CombinedOutput(); err != nil {
		t.Skipf("this macOS cannot make a %s image: %v: %s", kind.fs, err, strings.TrimSpace(string(out)))
	}
	if err := os.Mkdir(disk.root, 0o755); err != nil {
		t.Fatal(err)
	}
	// -nobrowse and -noautoopen: no icon on the desktop, no Finder window,
	// and the keyboard stays with the program that has it.
	out, err := exec.Command("hdiutil", "attach", "-nobrowse", "-noautoopen", "-mountpoint", disk.root, disk.image).CombinedOutput()
	// What to detach: the device attach names first, else the folder it
	// mounted on. Both are this image, never one that is not ours.
	target := disk.root
	if words := strings.Fields(string(out)); len(words) > 0 && strings.HasPrefix(words[0], "/dev/disk") {
		target = words[0]
	} else if err != nil {
		t.Skipf("this macOS cannot mount a %s image: %v: %s", kind.fs, err, strings.TrimSpace(string(out)))
	}
	t.Cleanup(func() {
		if out, err := exec.Command("hdiutil", "detach", "-quiet", "-force", target).CombinedOutput(); err != nil {
			t.Errorf("detach %s: %v: %s", target, err, strings.TrimSpace(string(out)))
		}
	})
	if err != nil {
		t.Skipf("this macOS cannot mount a %s image: %v: %s", kind.fs, err, strings.TrimSpace(string(out)))
	}
	return disk
}

// folder makes a new empty folder on the volume.
func (d *volumeDisk) folder(t *testing.T) string {
	t.Helper()
	d.folders++
	dir := filepath.Join(d.root, fmt.Sprintf("t%d", d.folders))
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

// volumeListing is listing for a folder on a volume: "name=content" for
// each file, names as the folder spells them, and a folder with what is
// in it. On FAT and exFAT macOS keeps a file's attributes in a second
// file, ._name, which follows its file by itself: those are left out.
func volumeListing(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	parts := []string{}
	for _, e := range entries {
		switch {
		case strings.HasPrefix(e.Name(), "._"):
		case e.IsDir():
			parts = append(parts, e.Name()+"/("+strings.Join(volumeListing(t, filepath.Join(dir, e.Name())), " ")+")")
		default:
			data, _ := os.ReadFile(filepath.Join(dir, e.Name()))
			parts = append(parts, e.Name()+"="+string(data))
		}
	}
	return parts
}

// volumeSameNames compares two listings as the engine compares names: in
// one accent form, since a volume may store another form than it is given.
func volumeSameNames(got, want []string) bool {
	one := func(list []string) []string {
		out := make([]string, len(list))
		for i, s := range list {
			out[i] = norm.NFC.String(s)
		}
		slices.Sort(out)
		return out
	}
	return slices.Equal(one(got), one(want))
}

// volumeIssues lists the problems of the plan item that starts as from.
func volumeIssues(plan Plan, from string) string {
	for i := range plan.Items {
		if plan.Items[i].From == from {
			return codes(plan.Items[i].Issues)
		}
	}
	return "no item " + from
}

// volumeApplyUndo runs a plan that must have no error, expects the folder
// to hold want, then undoes the run and expects the folder as it was, byte
// for byte.
func volumeApplyUndo(t *testing.T, dir string, plan Plan, want ...string) {
	t.Helper()
	before := volumeListing(t, dir)
	if got := errorsOf(plan); got != "" {
		t.Errorf("the plan has errors: %s", got)
		return
	}
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
	if got := volumeListing(t, dir); !report.OK() || !volumeSameNames(got, want) {
		t.Errorf("after the rename: %+q\nwant:             %+q\n%v", got, want, report.Problems)
	}
	if report.Journal == "" {
		return
	}
	undo := Undo(context.Background(), report.Journal, ApplyOptions{})
	if got := volumeListing(t, dir); !undo.OK() || !slices.Equal(got, before) {
		t.Errorf("after undo: %+q\nwant:       %+q\n%v", got, before, undo.Problems)
	}
}

// volumeFailsCleanly runs a plan with a step the volume will refuse. The
// preview could not know, so the run starts. It must stop, say why, and
// leave every file under its old name; Undo then has nothing to do. A
// batch left half renamed is the bug to look for.
func volumeFailsCleanly(t *testing.T, dir string, plan Plan) {
	t.Helper()
	before := volumeListing(t, dir)
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
	if got := volumeListing(t, dir); !slices.Equal(got, before) {
		t.Errorf("HALF RENAMED: %+q\nwas:          %+q\n%+v", got, before, report)
	}
	if report.OK() || !report.RolledBack || codes(report.Problems) != "rename.failed@" {
		t.Errorf("the run should fail and say it put everything back: %+v", report)
	}
	undo := Undo(context.Background(), report.Journal, ApplyOptions{})
	if got := volumeListing(t, dir); codes(undo.Problems) != "undo.nothing@" || !slices.Equal(got, before) {
		t.Errorf("undo after the failed run: %+q\nwant:                      %+q\n%+v", got, before, undo)
	}
}

// --- case ---

func volumeCase(t *testing.T, disk *volumeDisk) {
	sensitive := disk.kind.caseSensitive
	dir := disk.folder(t)
	touch(t, dir, "a.txt", "c.txt")
	if _, err := os.Lstat(filepath.Join(dir, "A.TXT")); (err != nil) != sensitive {
		t.Fatalf("the volume is not what it was made as: A.TXT finds a.txt: %v", err == nil)
	}
	in := scanFolder(t, dir)
	if got := in.Folders[dir].CaseSensitive; got != sensitive {
		t.Errorf("Scan says CaseSensitive=%v", got)
	}

	// A change of case alone.
	volumeApplyUndo(t, dir, pairsChain(t, "a.txt", "A.txt").Preview(in), "A.txt=a.txt", "c.txt=c.txt")

	// Another file takes the name in the other case.
	plan := pairsChain(t, "c.txt", "A.txt").Preview(scanFolder(t, dir))
	if !sensitive {
		// One name here: the preview says so, and the run does not start.
		if got := volumeIssues(plan, "c.txt"); got != "name.exists@" {
			t.Errorf("c.txt to A.txt next to a.txt: %q, want a conflict", got)
		}
		report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
		if got := volumeListing(t, dir); report.OK() || report.Journal != "" || !slices.Equal(got, []string{"a.txt=a.txt", "c.txt=c.txt"}) {
			t.Errorf("the run was not refused: %+q, %+v", got, report)
		}
		return
	}
	// Two names here: no conflict, and a.txt and A.txt live side by side.
	volumeApplyUndo(t, dir, plan, "A.txt=c.txt", "a.txt=a.txt")

	// The two swap their names.
	dir = disk.folder(t)
	touch(t, dir, "a.txt", "A.txt")
	if got := volumeListing(t, dir); !slices.Equal(got, []string{"A.txt=A.txt", "a.txt=a.txt"}) {
		t.Fatalf("a.txt and A.txt are not two files: %+q", got)
	}
	if got := scanFolder(t, dir).Folders[dir].CaseSensitive; !got {
		t.Errorf("Scan says CaseSensitive=%v for a folder that holds a.txt and A.txt", got)
	}
	plan = pairsChain(t, "a.txt", "A.txt", "A.txt", "a.txt").Preview(scanFolder(t, dir))
	volumeApplyUndo(t, dir, plan, "A.txt=a.txt", "a.txt=A.txt")
}

// Letters beyond A to Z, where the volumes do not agree on what a change of
// case is. The engine must follow the volume it is on.
func volumeCaseOfOtherLetters(t *testing.T, disk *volumeDisk) {
	// The Turkish capital İ must not mislead the probe: the folder's answer
	// is the volume's, whatever names are in it.
	dir := disk.folder(t)
	touch(t, dir, "\u0130.txt", "b.txt")
	if got := scanFolder(t, dir).Folders[dir].CaseSensitive; got != disk.kind.caseSensitive {
		t.Errorf("Scan says CaseSensitive=%v for a folder with \u0130.txt and b.txt (listed as %+q)", got, volumeListing(t, dir))
	}

	// Cherokee has capitals and small letters only since 2015, and an older
	// file system takes Ꭰ and ꭰ for two letters. The preview must report a
	// conflict wherever the volume has one. Where it reports one that the
	// volume does not have, it is stricter than needed and nothing is
	// renamed: that is said, and is no failure.
	dir = disk.folder(t)
	touch(t, dir, "\u13a0.txt", "b.txt")
	_, err := os.Lstat(filepath.Join(dir, "\uab70.txt"))
	oneName := err == nil
	plan := pairsChain(t, "b.txt", "\uab70.txt").Preview(scanFolder(t, dir))
	switch got := volumeIssues(plan, "b.txt"); {
	case got != "name.exists@" && oneName:
		t.Errorf("b.txt to \uab70.txt next to \u13a0.txt: the preview says %q; on the volume they are one name", got)
	case got == "name.exists@" && !oneName:
		t.Logf("b.txt to \uab70.txt next to \u13a0.txt: the preview refuses it, though this volume holds them as two names")
	case !oneName:
		// Two names: the rename can be done, and is.
		volumeApplyUndo(t, dir, plan, "\u13a0.txt=\u13a0.txt", "\uab70.txt=b.txt")
	}
}

// --- accents ---

func volumeAccents(t *testing.T, disk *volumeDisk) {
	for _, given := range []string{oneCodePoint, twoCodePoints} {
		dir := disk.folder(t)
		touch(t, dir, "b.txt")
		if err := os.WriteFile(filepath.Join(dir, given), []byte("accent"), 0o644); err != nil {
			t.Logf("given %+q, the volume refuses it: %v", given, err)
			continue
		}
		listed := ""
		for _, entry := range volumeListing(t, dir) {
			if name, found := strings.CutSuffix(entry, "=accent"); found {
				listed = name
			}
		}
		other := norm.NFD.String(listed)
		if other == listed {
			other = norm.NFC.String(listed)
		}
		_, err := os.Lstat(filepath.Join(dir, other))
		// The system's own rename, by the name the folder lists, on a copy:
		// what the engine can hope for.
		copied := disk.folder(t)
		must(t, os.WriteFile(filepath.Join(copied, given), nil, 0o644))
		plain := os.Rename(filepath.Join(copied, listed), filepath.Join(copied, "moved"))
		t.Logf("given %+q, the volume lists %+q; the other form finds the file: %v; the system renames it by the listed name: %v",
			given, listed, err == nil, plain == nil)

		// Another file cannot take the name, in either form.
		for _, name := range []string{oneCodePoint, twoCodePoints} {
			plan := exactChain("b.txt", name).Preview(scanFolder(t, dir))
			if got := volumeIssues(plan, "b.txt"); got != "name.exists@" {
				t.Errorf("b.txt to %+q next to %+q: %q, want a conflict", name, listed, got)
			}
		}

		// A new name, and back.
		plan := scanAndPreview(t, dir, `  - {type: add_prefix, text: x_}`)
		volumeApplyUndo(t, dir, plan, "x_b.txt=b.txt", "x_"+listed+"=accent")

		// The other form of the same name, and back.
		plan = exactChain(listed, other).Preview(scanFolder(t, dir))
		if ops := Order(&plan); len(ops) != 1 || !ops[0].SameFile {
			t.Errorf("a change of form should be one step on the file itself: %s", showSteps(ops...))
		}
		volumeApplyUndo(t, dir, plan, "b.txt=b.txt", other+"=accent")
	}

	// Both forms as two files, where a volume allows that: for the preview
	// they are still one name.
	dir := disk.folder(t)
	touch(t, dir, oneCodePoint, "z.txt")
	second, err := os.OpenFile(filepath.Join(dir, twoCodePoints), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		t.Logf("the two forms are one name on this volume: making the second: %v", cause(err))
		return
	}
	second.Close()
	t.Logf("the volume holds both forms as two files")
	in := scanFolder(t, dir)
	if got := volumeIssues(exactChain("z.txt", oneCodePoint).Preview(in), "z.txt"); got != "name.exists@" {
		t.Errorf("z.txt to a name that two files have: %q, want a conflict", got)
	}
	swap := exactChain(oneCodePoint, twoCodePoints, twoCodePoints, oneCodePoint).Preview(in)
	if got := volumeIssues(swap, oneCodePoint) + " " + volumeIssues(swap, twoCodePoints); got != "name.duplicate@ name.duplicate@" {
		t.Errorf("the two files swap their forms: %q, want a conflict for both", got)
	}
}

// --- names that Windows refuses ---

func volumeOddNames(t *testing.T, disk *volumeDisk) {
	var refused, respelled []string
	for _, name := range []string{"a.", "a ", "a:b", "a?b", "a*b", `a"b`, "a<b", "a>b", "a|b"} {
		// What the volume itself does with the name.
		probe := disk.folder(t)
		stored := name
		err := os.WriteFile(filepath.Join(probe, name), []byte("odd.txt"), 0o644)
		if err != nil {
			refused = append(refused, name)
		} else if list := volumeListing(t, probe); len(list) == 1 && list[0] != name+"=odd.txt" {
			stored = strings.TrimSuffix(list[0], "=odd.txt")
			respelled = append(respelled, fmt.Sprintf("%q as %q", name, stored))
		}

		// The same name through the engine, in a batch of two: keep.txt is
		// renamed first, so a failure on the odd name has a step to put back.
		dir := disk.folder(t)
		touch(t, dir, "keep.txt", "odd.txt")
		plan := pairsChain(t, "keep.txt", "kept.txt", "odd.txt", name).Preview(scanFolder(t, dir))
		// On macOS the preview warns, and the run may start.
		if got := volumeIssues(plan, "odd.txt"); HasErrors(plan.Problems()) || (got != "name.trailing@" && got != "name.illegal_char@") {
			t.Errorf("odd.txt to %q: the preview says %q (%s), want one warning", name, got, issues(plan))
			continue
		}
		if err != nil {
			volumeFailsCleanly(t, dir, plan)
			continue
		}
		// The volume takes it, so the run works and Undo puts both back.
		before := volumeListing(t, dir)
		report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
		if got, want := volumeListing(t, dir), []string{"kept.txt=keep.txt", stored + "=odd.txt"}; !report.OK() || !volumeSameNames(got, want) {
			t.Errorf("odd.txt to %q: %+q\nwant:   %+q\n%v", name, got, want, report.Problems)
		}
		undo := Undo(context.Background(), report.Journal, ApplyOptions{})
		if got := volumeListing(t, dir); !undo.OK() || !slices.Equal(got, before) {
			t.Errorf("undo of odd.txt to %q: %+q\nwant:   %+q\n%v", name, got, before, undo.Problems)
		}
	}
	t.Logf("the volume refuses %q and respells %v", refused, respelled)
}

// --- the longest name ---

// volumeLetters are what a long name is made of: one byte, several bytes,
// and letters that a volume may store as more parts than it is given.
var volumeLetters = []struct {
	label, text string
}{
	{"a", "a"},
	{"é as one code point", "\u00e9"},
	{"é as two code points", "e\u0301"},
	{"ǖ, one code point that is three taken apart", "\u01d6"},
	{"日", "\u65e5"},
	{"😀", "\U0001F600"},
}

// volumeLongest returns how many times text can be repeated in a name on
// the volume: it tries to make the files.
func volumeLongest(dir, text string) int {
	takes := func(n int) bool {
		path := filepath.Join(dir, strings.Repeat(text, n))
		file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
		if err != nil {
			return false
		}
		file.Close()
		os.Remove(path)
		return true
	}
	fits, tooLong := 0, 300
	for tooLong-fits > 1 {
		if middle := (fits + tooLong) / 2; takes(middle) {
			fits = middle
		} else {
			tooLong = middle
		}
	}
	return fits
}

// volumeFinds reports whether a file made under a name is found under the
// name that the folder then lists for it.
func volumeFinds(dir, name string) bool {
	sub, err := os.MkdirTemp(dir, "finds")
	if err != nil {
		return false
	}
	defer os.RemoveAll(sub)
	if os.WriteFile(filepath.Join(sub, name), nil, 0o644) != nil {
		return false
	}
	defer os.Remove(filepath.Join(sub, name))
	entries, _ := os.ReadDir(sub)
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "._") {
			_, err := os.Lstat(filepath.Join(sub, entry.Name()))
			return err == nil
		}
	}
	return false
}

// volumeAllowed returns how many times text can be repeated before the
// engine's name check calls the name an error.
func volumeAllowed(text string) int {
	n := 0
	for n < 300 && !HasErrors(CheckName(strings.Repeat(text, n+1), DefaultRules())) {
		n++
	}
	return n
}

func volumeLength(t *testing.T, disk *volumeDisk) {
	probe := disk.folder(t)
	var tooStrict []string
	for _, letter := range volumeLetters {
		onDisk, allowed := volumeLongest(probe, letter.text), volumeAllowed(letter.text)
		size := func(n int) string {
			name := strings.Repeat(letter.text, n)
			return fmt.Sprintf("%d (%d bytes, %d UTF-16 units)", n, len(name), len(utf16.Encode([]rune(name))))
		}
		t.Logf("%s: the volume takes %s, the name check %s", letter.label, size(onDisk), size(allowed))
		if onDisk == 0 {
			continue // the volume has no such letter
		}

		// The longest name that both take: there and back.
		dir := disk.folder(t)
		touch(t, dir, "keep.txt", "long.txt")
		name := strings.Repeat(letter.text, min(onDisk, allowed))
		plan := exactChain("keep.txt", "kept.txt", "long.txt", name).Preview(scanFolder(t, dir))
		if volumeFinds(probe, name) {
			volumeApplyUndo(t, dir, plan, "kept.txt=keep.txt", name+"=long.txt")
		} else {
			// exFAT and FAT on macOS take the name, and then list it with
			// its accents apart: longer, or cut short. The listed name does
			// not find the file, only the name as it was given does. That
			// is how the run and Undo reach it.
			t.Logf("%s: the volume takes %s and then lists a name that does not find the file", letter.label, size(len(name)/len(letter.text)))
			before := volumeListing(t, dir)
			report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
			if data, err := os.ReadFile(filepath.Join(dir, name)); !report.OK() || string(data) != "long.txt" {
				t.Errorf("%s: after the rename the name holds %q (%v): %+v", letter.label, data, err, report.Problems)
			}
			undo := Undo(context.Background(), report.Journal, ApplyOptions{})
			if got := volumeListing(t, dir); !undo.OK() || !slices.Equal(got, before) {
				t.Errorf("%s: after undo: %+q\nwant:       %+q\n%v", letter.label, got, before, undo.Problems)
			}
		}

		switch {
		case allowed < onDisk && norm.NFC.String(letter.text) != letter.text:
			// The volume stores the accent in one piece with its letter and
			// counts that. The check counts the name as it is written, as
			// APFS does: the engine cannot tell the two kinds of disk apart.
			t.Logf("%s: the name check stops at %s, the volume takes %s", letter.label, size(allowed), size(onDisk))
		case allowed < onDisk:
			tooStrict = append(tooStrict, fmt.Sprintf("%s: stops at %s, the volume takes %s", letter.label, size(allowed), size(onDisk)))
		case allowed > onDisk:
			// The preview lets a name through that the volume refuses. It
			// reads nothing from disk, so the run finds out: it must fail
			// and put keep.txt back.
			t.Logf("%s: the name check lets through %s, which the volume refuses", letter.label, size(onDisk+1))
			plan := exactChain("keep.txt", "kept.txt", "long.txt", strings.Repeat(letter.text, onDisk+1)).Preview(scanFolder(t, dir))
			if got := errorsOf(plan); got != "" {
				t.Errorf("%s: the plan has errors: %s", letter.label, got)
				continue
			}
			volumeFailsCleanly(t, dir, plan)
		}
	}
	if len(tooStrict) > 0 {
		t.Errorf("the name check calls names too long that the volume takes:\n  %s", strings.Join(tooStrict, "\n  "))
	}
}

// --- swaps, cycles, folders ---

func volumeOrder(t *testing.T, disk *volumeDisk) {
	// A swap, a cycle of three and a chain, in one run.
	dir := disk.folder(t)
	touch(t, dir, "pq", "qp", "one", "two", "three", "f1", "f10", "f100")
	plan := pairsChain(t, "pq", "qp", "qp", "pq", "one", "two", "two", "three", "three", "one",
		"f1", "f10", "f10", "f100", "f100", "f1000").Preview(scanFolder(t, dir))
	temporary := 0
	for _, op := range Order(&plan) {
		if strings.HasPrefix(op.To, ".brr-") {
			temporary++
		}
	}
	if temporary != 2 {
		t.Errorf("%d temporary names, want one for the swap and one for the cycle", temporary)
	}
	volumeApplyUndo(t, dir, plan, "pq=qp", "qp=pq", "two=one", "three=two", "one=three", "f10=f1", "f100=f10", "f1000=f100")

	// Folders renamed together with files in them: one changes its case
	// only, and the file in it gets a new name in the same run.
	dir = disk.folder(t)
	for _, sub := range []string{"album", "2019"} {
		if err := os.Mkdir(filepath.Join(dir, sub), 0o755); err != nil {
			t.Fatal(err)
		}
		touch(t, filepath.Join(dir, sub), "song.txt")
	}
	in, ps := Scan(context.Background(), ScanOptions{In: []string{dir}, Select: &Select{Recursive: true}})
	if len(ps) > 0 || len(in.Files) != 4 {
		t.Fatalf("scan: %v, %d items", ps, len(in.Files))
	}
	in.Selected = make([]bool, len(in.Files))
	for i, file := range in.Files {
		in.Selected[i] = file.IsDir || file.Dir == filepath.Join(dir, "album")
	}
	plan = pairsChain(t, "album", "ALBUM", "2019", "2020", "song.txt", "track.txt").Preview(in)
	volumeApplyUndo(t, dir, plan, "2020/(song.txt=song.txt)", "ALBUM/(track.txt=song.txt)")
}

// A name that someone takes after the preview is never replaced. Not every
// file system has the rename that refuses to replace, and the fallback
// must hold too.
func volumeNeverReplaces(t *testing.T, disk *volumeDisk) {
	dir := disk.folder(t)
	touch(t, dir, "a", "b")
	plan := scanAndPreview(t, dir, `  - {type: add_prefix, text: x}`)
	touch(t, dir, "xb")
	volumeFailsCleanly(t, dir, plan)
	if err := renameNoReplace(filepath.Join(dir, "a"), filepath.Join(dir, "b")); !errors.Is(err, os.ErrExist) {
		t.Errorf("a to b, which exists: %v, want a refusal", err)
	}
	if got := volumeListing(t, dir); !slices.Equal(got, []string{"a=a", "b=b", "xb=xb"}) {
		t.Errorf("a file was replaced: %+q", got)
	}
}

// --- attributes ---

// A file's attributes go with it. FAT and exFAT have no place for them, so
// macOS keeps them in a second file, ._name, which must follow the rename
// and not stay behind under the old name.
func volumeAttributes(t *testing.T, disk *volumeDisk) {
	dir := disk.folder(t)
	touch(t, dir, "a.txt")
	const attribute = "brr.test"
	if err := unix.Setxattr(filepath.Join(dir, "a.txt"), attribute, []byte("kept"), 0); err != nil {
		t.Skipf("the volume keeps no attributes: %v", err)
	}
	state := func() string {
		var parts []string
		entries, _ := os.ReadDir(dir)
		for _, entry := range entries {
			value := make([]byte, 16)
			n, err := unix.Getxattr(filepath.Join(dir, entry.Name()), attribute, value)
			if err != nil {
				n = 0
			}
			parts = append(parts, entry.Name()+"="+string(value[:n]))
		}
		return strings.Join(parts, " ")
	}
	before := state()
	plan := pairsChain(t, "a.txt", "b.txt").Preview(scanFolder(t, dir))
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
	if got, want := state(), strings.ReplaceAll(before, "a.txt", "b.txt"); !report.OK() || got != want {
		t.Errorf("after the rename: %s\nwant:             %s\n%v", got, want, report.Problems)
	}
	undo := Undo(context.Background(), report.Journal, ApplyOptions{})
	if got := state(); !undo.OK() || got != before {
		t.Errorf("after undo: %s\nwant:       %s\n%v", got, before, undo.Problems)
	}
}
