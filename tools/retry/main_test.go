package main

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// counter names a file, for the command of TestARealCommandIsRunAgain: the
// test program itself, which then stands in for a command that fails
// until it has run twice.
const counter = "BRR_RETRY_TEST_COUNTER"

func TestMain(m *testing.M) {
	if file := os.Getenv(counter); file != "" {
		ran, _ := os.ReadFile(file)
		if err := os.WriteFile(file, append(ran, '.'), 0o644); err != nil || len(ran) < 1 {
			os.Exit(3)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// A command runs until it passes, as many times as allowed and no more,
// and the status is that of its last run.
func TestACommandThatFailsIsRunAgain(t *testing.T) {
	missing := errors.New("no such program")
	for _, c := range []struct {
		name     string
		statuses []int // of each run, in turn
		starts   error
		attempts int
		runs     int
		status   int
		late     bool   // reported as passing only when run again
		said     string // part of what is said last
	}{
		{name: "passes at once", statuses: []int{0}, attempts: 3, runs: 1},
		{name: "passes the second time", statuses: []int{1, 0}, attempts: 3, runs: 2, late: true, said: "attempt 1 of 3 failed with exit status 1"},
		{name: "passes the last time", statuses: []int{1, 4, 0}, attempts: 3, runs: 3, late: true, said: "attempt 2 of 3 failed with exit status 4"},
		{name: "never passes", statuses: []int{1, 1, 2}, attempts: 3, runs: 3, status: 2, said: "failed 3 times"},
		{name: "one attempt", statuses: []int{5, 0}, attempts: 1, runs: 1, status: 5},
		{name: "does not start", starts: missing, attempts: 3, runs: 1, status: 127, said: "no such program"},
	} {
		t.Run(c.name, func(t *testing.T) {
			var runs int
			var said, late []string
			status := run(context.Background(), []string{"go", "test"}, c.attempts,
				func(context.Context, []string) (int, error) {
					runs++
					if c.starts != nil {
						return 0, c.starts
					}
					return c.statuses[runs-1], nil
				},
				func(text string) { said = append(said, text) },
				func(text string) { late = append(late, text) })
			if runs != c.runs || status != c.status {
				t.Errorf("ran %d times with status %d, want %d times with status %d", runs, status, c.runs, c.status)
			}
			if (len(late) == 1) != c.late {
				t.Errorf("reported as passing late: %q, want it %v", late, c.late)
			}
			if c.late && !strings.Contains(late[0], "go test") {
				t.Errorf("the report does not name the command: %q", late[0])
			}
			if last := strings.Join(said[max(0, len(said)-1):], ""); !strings.Contains(last, c.said) || (c.said == "" && last != "") {
				t.Errorf("said %q, want %q in the last line", said, c.said)
			}
		})
	}
}

// Whoever interrupts a command wants it to stop.
func TestAnInterruptedCommandIsNotRunAgain(t *testing.T) {
	ctx, interrupt := context.WithCancel(context.Background())
	runs := 0
	status := run(ctx, []string{"go", "test"}, 3, func(context.Context, []string) (int, error) {
		runs++
		interrupt()
		return 1, nil
	}, func(string) {}, func(string) {})
	if runs != 1 || status != 1 {
		t.Errorf("ran %d times with status %d, want once with status 1", runs, status)
	}
}

func TestARealCommandIsRunAgain(t *testing.T) {
	file := filepath.Join(t.TempDir(), "runs")
	t.Setenv(counter, file)
	var said []string
	late := 0
	command := []string{os.Args[0]}
	note := func(text string) { said = append(said, text) }

	if status := run(context.Background(), command, 1, execute, note, func(string) { late++ }); status != 3 || late != 0 {
		t.Errorf("one attempt: status %d, reported late %d times, want the command's status 3 and no report; said %q", status, late, said)
	}
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	if status := run(context.Background(), command, 3, execute, note, func(string) { late++ }); status != 0 || late != 1 {
		t.Errorf("three attempts: status %d, reported late %d times, want 0 and one report; said %q", status, late, said)
	}
	if ran, _ := os.ReadFile(file); len(ran) != 2 {
		t.Errorf("the command ran %d times, want 2", len(ran))
	}

	if status, err := execute(context.Background(), []string{filepath.Join(t.TempDir(), "no-such-program")}); err == nil {
		t.Errorf("a program that is not there: status %d and no error", status)
	}
}

func TestTheNumberOfAttempts(t *testing.T) {
	for _, c := range []struct {
		wanted int
		set    string
		want   int // 0: refused
	}{
		{0, "", 1},
		{0, "3", 3},
		{2, "3", 2},
		{2, "many", 2},
		{0, "many", 0},
		{0, "0", 0},
		{0, "-1", 0},
		{-1, "3", 0},
	} {
		got, err := allowed(c.wanted, c.set)
		if got != c.want || (err == nil) != (c.want > 0) {
			t.Errorf("-attempts %d with %s=%q: %d, %v; want %d", c.wanted, setting, c.set, got, err, c.want)
		}
	}
}

// On GitHub the run's page shows the warning, and the job's summary too.
func TestOnGitHubACommandThatPassedLateIsMarked(t *testing.T) {
	summary := filepath.Join(t.TempDir(), "summary.md")
	github := map[string]string{"GITHUB_ACTIONS": "true", "GITHUB_STEP_SUMMARY": summary}
	var log, out bytes.Buffer
	flaky(&log, &out, func(name string) string { return github[name] }, "passed on attempt 2 of 3: go test")
	if !strings.HasPrefix(out.String(), "::warning title=") || !strings.Contains(out.String(), "attempt 2 of 3") {
		t.Errorf("the warning is %q", out.String())
	}
	if text, _ := os.ReadFile(summary); !strings.Contains(string(text), "attempt 2 of 3") {
		t.Errorf("the summary holds %q", text)
	}
	if !strings.Contains(log.String(), "attempt 2 of 3") {
		t.Errorf("the log holds %q", log.String())
	}

	// Elsewhere it is a line of the log and nothing more.
	log.Reset()
	out.Reset()
	flaky(&log, &out, func(string) string { return "" }, "passed on attempt 2 of 3: go test")
	if out.Len() != 0 || !strings.Contains(log.String(), "attempt 2 of 3") {
		t.Errorf("off GitHub: wrote %q, logged %q", out.String(), log.String())
	}
}
