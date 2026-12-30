package core

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// TestMain keeps the tests out of the real state folder, where Apply and
// Undo take their lock. Started with BRR_TEST_HOLD_LOCK set, the test
// program is the "other program" of the lock tests instead.
func TestMain(m *testing.M) {
	if os.Getenv("BRR_TEST_HOLD_LOCK") != "" {
		holdTheLock()
		return
	}
	state, err := os.MkdirTemp("", "brr-state")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	os.Setenv("BRR_STATE_DIR", state)
	code := m.Run()
	os.RemoveAll(state)
	os.Exit(code)
}

// holdTheLock takes the lock like a run does, says so, and keeps it until
// its input closes or it is killed.
func holdTheLock() {
	release, free := lockRuns()
	if !free {
		fmt.Println("busy")
		return
	}
	fmt.Println("held")
	_, _ = bufio.NewReader(os.Stdin).ReadString('\n') // the end of the input lets go as well
	release()
}

// otherProgram starts a second program that holds the lock of the state
// folder, and returns it once the lock is taken.
func otherProgram(t *testing.T) *exec.Cmd {
	t.Helper()
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "BRR_TEST_HOLD_LOCK=1")
	input, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	output, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		input.Close()
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	if line, _ := bufio.NewReader(output).ReadString('\n'); line != "held\n" {
		t.Fatalf("the other program says %q", line)
	}
	return cmd
}

func journalsIn(t *testing.T, dir string) []string {
	t.Helper()
	names, err := filepath.Glob(filepath.Join(dir, "*.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	return names
}

// While another program renames, Apply and Undo are refused: they change
// no name and write no journal. A program that dies gives the lock back.
func TestARunInAnotherProgramHoldsTheLock(t *testing.T) {
	t.Setenv("BRR_STATE_DIR", t.TempDir())
	dir, history := t.TempDir(), t.TempDir()
	touch(t, dir, "a", "b")
	first := scanAndPreview(t, dir, `  - {type: add_prefix, text: x}`)
	done := Apply(context.Background(), &first, ApplyOptions{JournalDir: history})
	if !done.OK() {
		t.Fatal(done.Problems)
	}
	record, _ := os.ReadFile(done.Journal)
	plan := scanAndPreview(t, dir, `  - {type: add_prefix, text: y}`)

	other := otherProgram(t)
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history})
	if codes(report.Problems) != "rename.busy@" || report.Problems[0].Message != "Another rename is running. Wait for it to finish." {
		t.Errorf("apply beside another run: %+v", report)
	}
	undo := Undo(context.Background(), done.Journal, ApplyOptions{})
	if codes(undo.Problems) != "rename.busy@" || undo.Renamed != 0 {
		t.Errorf("undo beside another run: %+v", undo)
	}
	if got := listing(t, dir); got != "xa=a xb=b" {
		t.Errorf("a refused run changed the folder: %s", got)
	}
	if now, _ := os.ReadFile(done.Journal); len(journalsIn(t, history)) != 1 || string(now) != string(record) {
		t.Errorf("a refused run wrote to the journals")
	}

	// The other program dies without giving the lock back itself.
	_ = other.Process.Kill()
	_ = other.Wait()
	if report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history}); !report.OK() || listing(t, dir) != "yxa=a yxb=b" {
		t.Errorf("after the other program died: %+v, %s", report, listing(t, dir))
	}
}

// Two runs of one program are kept apart too: here a second Apply and an
// Undo start while the first Apply is at its first step.
func TestARunInThisProgramHoldsTheLock(t *testing.T) {
	t.Setenv("BRR_STATE_DIR", t.TempDir())
	dir, history := t.TempDir(), t.TempDir()
	touch(t, dir, "a", "b")
	plan := scanAndPreview(t, dir, `  - {type: add_prefix, text: x}`)
	var inside []ApplyReport
	hook := func(from, to string) error {
		if len(inside) == 0 {
			inside = append(inside,
				Apply(context.Background(), &plan, ApplyOptions{JournalDir: history}),
				Undo(context.Background(), journalsIn(t, history)[0], ApplyOptions{}))
		}
		return renameNoReplace(from, to)
	}
	report := Apply(context.Background(), &plan, ApplyOptions{JournalDir: history, rename: hook})
	if !report.OK() || listing(t, dir) != "xa=a xb=b" {
		t.Fatalf("the first run: %+v, %s", report, listing(t, dir))
	}
	for _, second := range inside {
		if codes(second.Problems) != "rename.busy@" || second.Renamed != 0 {
			t.Errorf("a run during another: %+v", second)
		}
	}
	if len(inside) != 2 || len(journalsIn(t, history)) != 1 {
		t.Errorf("%d runs were tried during the first, %d journals", len(inside), len(journalsIn(t, history)))
	}
	// The lock is free again, also after a run that was refused.
	if undo := Undo(context.Background(), report.Journal, ApplyOptions{}); !undo.OK() || listing(t, dir) != "a=a b=b" {
		t.Errorf("undo after the run: %+v, %s", undo, listing(t, dir))
	}
}

// Looking at what would change takes no lock.
func TestAPreviewNeedsNoLock(t *testing.T) {
	t.Setenv("BRR_STATE_DIR", t.TempDir())
	dir := t.TempDir()
	touch(t, dir, "a")
	otherProgram(t)
	plan := scanAndPreview(t, dir, `  - {type: add_prefix, text: x}`)
	if plan.Changes() != 1 || len(plan.Problems()) != 0 {
		t.Errorf("preview beside another run: %+v", plan.Items)
	}
	// A plan that changes nothing is no run either.
	same := scanAndPreview(t, dir, `  - {type: add_prefix, text: x, only_if: nope}`)
	if report := Apply(context.Background(), &same, ApplyOptions{JournalDir: t.TempDir()}); !report.OK() {
		t.Errorf("a plan with nothing to do was refused: %+v", report)
	}
}
