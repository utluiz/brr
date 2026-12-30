//go:build darwin

package core

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
)

// finderLock is the flag behind Locked in the Finder's Get Info: UF_IMMUTABLE
// of sys/stat.h.
const finderLock = 0x2

// A file that is locked in the Finder (Get Info, Locked) cannot be
// renamed, and the system says so only when the run reaches it. The files
// renamed before it go back, and the report names the file.
func TestALockedFileStopsTheRunAndIsRolledBack(t *testing.T) {
	for _, name := range []string{"a.txt", "c.txt"} { // the first of the run, then the last
		dir := t.TempDir()
		touch(t, dir, "a.txt", "b.txt", "c.txt")
		locked := filepath.Join(dir, name)
		if err := syscall.Chflags(locked, finderLock); err != nil {
			t.Skipf("this folder does not take the lock: %v", err)
		}
		t.Cleanup(func() { _ = syscall.Chflags(locked, 0) })
		before := tree(t, dir)

		plan := scanAndPreview(t, dir, `  - {type: add_prefix, text: x_}`)
		if got := errorsOf(plan); got != "" {
			t.Fatalf("the preview: %s", got)
		}
		report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
		if report.OK() || !report.RolledBack || report.Renamed != 0 || len(report.Problems) == 0 {
			t.Fatalf("%s locked: the report: %+v\nthe folder: %s", name, report, tree(t, dir))
		}
		if msg := report.Problems[0].Message; !strings.Contains(msg, name) || !strings.Contains(msg, "permission") {
			t.Errorf("%s locked: the message does not name the file and the reason: %s", name, msg)
		}
		if got := tree(t, dir); !slices.Equal(got, before) {
			t.Errorf("%s locked: not rolled back:\n got  %s\n want %s", name, got, before)
		}
	}
}

// A file that is locked after the rename cannot be put back. Undo says
// so, puts the others back, and can be run again once the lock is off.
func TestUndoMeetsAFileThatWasLockedSince(t *testing.T) {
	dir := t.TempDir()
	touch(t, dir, "a.txt", "b.txt", "c.txt")
	before := tree(t, dir)
	plan := scanAndPreview(t, dir, `  - {type: add_prefix, text: x_}`)
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: t.TempDir()})
	if !report.OK() {
		t.Fatalf("apply: %+v", report)
	}
	locked := filepath.Join(dir, "x_b.txt")
	if err := syscall.Chflags(locked, finderLock); err != nil {
		t.Skipf("this folder does not take the lock: %v", err)
	}
	t.Cleanup(func() { _ = syscall.Chflags(locked, 0) })

	undo := Undo(context.Background(), report.Journal, ApplyOptions{})
	if undo.OK() || undo.Renamed != 2 || len(undo.Problems) == 0 || !strings.Contains(undo.Problems[0].Message, "x_b.txt") {
		t.Fatalf("undo with a locked file: %+v", undo)
	}
	want := []string{`"a.txt"=a.txt`, `"c.txt"=c.txt`, `"x_b.txt"=b.txt`}
	if got := tree(t, dir); !slices.Equal(got, want) {
		t.Fatalf("after the undo that met the lock:\n got  %s\n want %s", got, want)
	}
	must(t, syscall.Chflags(locked, 0))
	if again := Undo(context.Background(), report.Journal, ApplyOptions{}); !again.OK() || again.Renamed != 1 {
		t.Fatalf("undo once the lock is off: %+v", again)
	}
	if got := tree(t, dir); !slices.Equal(got, before) {
		t.Errorf("after the second undo:\n got  %s\n want %s", got, before)
	}
}
