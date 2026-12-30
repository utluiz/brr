// Command retry runs a command, and runs it again if it fails. The tasks
// that test call it: a step that depends on timing can fail once on a busy
// machine.
//
//	go run ./tools/retry -- go test ./core/...
//	go run ./tools/retry -attempts 3 -- go test ./core/...
//
// BRR_TEST_ATTEMPTS is how many times the command may run in all, and
// -attempts takes its place. Without either the command runs once, so a
// failure shows at once on a developer's machine. The workflows set 3.
//
// A command that passed only when run again is not hidden: retry says so
// at the end, and on GitHub it adds a warning to the run and a line to the
// job's summary. A command that was interrupted, or that cannot start, is
// not run again. The exit status is that of the command's last run.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// setting names the variable that holds the number of attempts.
const setting = "BRR_TEST_ATTEMPTS"

func main() {
	wanted := flag.Int("attempts", 0, "how many times the command may run in all (default: "+setting+", or 1)")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "usage: retry [-attempts N] -- command [arguments]")
	}
	flag.Parse()
	if flag.NArg() == 0 {
		flag.Usage()
		os.Exit(2)
	}
	attempts, err := allowed(*wanted, os.Getenv(setting))
	if err != nil {
		fmt.Fprintln(os.Stderr, "retry:", err)
		os.Exit(2)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	status := run(ctx, flag.Args(), attempts, execute, func(text string) {
		fmt.Fprintln(os.Stderr, "retry: "+text)
	}, func(text string) {
		flaky(os.Stderr, os.Stdout, os.Getenv, text)
	})
	stop()
	os.Exit(status)
}

// allowed is how many times the command may run: what -attempts says, or
// else the setting, or else once.
func allowed(wanted int, set string) (int, error) {
	switch {
	case wanted > 0:
		return wanted, nil
	case wanted < 0:
		return 0, fmt.Errorf("-attempts must be 1 or more, not %d", wanted)
	case set == "":
		return 1, nil
	}
	n, err := strconv.Atoi(set)
	if err != nil || n < 1 {
		return 0, fmt.Errorf("%s must be a number, 1 or more, not %q", setting, set)
	}
	return n, nil
}

// run runs the command until it passes, at most attempts times, and
// returns its last exit status. once runs it one time; say reports what
// happens between two runs, and passedLate a command that passed only when
// run again.
func run(ctx context.Context, command []string, attempts int, once func(context.Context, []string) (int, error), say, passedLate func(string)) int {
	line := strings.Join(command, " ")
	for attempt := 1; ; attempt++ {
		status, err := once(ctx, command)
		switch {
		case err != nil: // it did not start, and would not the next time
			say(err.Error())
			return 127
		case status == 0:
			if attempt > 1 {
				passedLate(fmt.Sprintf("%s: failed, then passed on attempt %d of %d. It fails only sometimes: the failed run is in the log above", line, attempt, attempts))
			}
			return 0
		case ctx.Err() != nil: // interrupted: whoever did it wants it to stop
			return status
		case attempt >= attempts:
			if attempts > 1 {
				say(fmt.Sprintf("failed %d times: %s", attempts, line))
			}
			return status
		}
		say(fmt.Sprintf("attempt %d of %d failed with exit status %d. Running it again: %s", attempt, attempts, status, line))
	}
}

// execute runs the command once, on this program's input and output, and
// returns its exit status. The error is for a command that did not start.
func execute(ctx context.Context, command []string) (int, error) {
	cmd := exec.CommandContext(ctx, command[0], command[1:]...) //nolint:gosec // running the command it is given is what it is for
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	// An interrupt asks the command to stop, as Ctrl+C in a terminal does.
	// One that goes on regardless is ended.
	cmd.Cancel = func() error {
		if runtime.GOOS == "windows" {
			return cmd.Process.Kill() // Windows has no signal to ask with
		}
		return cmd.Process.Signal(os.Interrupt)
	}
	cmd.WaitDelay = 10 * time.Second
	err := cmd.Run()
	var failed *exec.ExitError
	switch {
	case err == nil:
		return 0, nil
	case errors.As(err, &failed):
		if code := failed.ExitCode(); code > 0 {
			return code, nil
		}
		return 1, nil // ended by a signal
	case errors.Is(err, context.Canceled):
		return 1, nil // interrupted before it started, or as it ended
	}
	return 0, err
}

// flaky reports a command that passed only when run again. On GitHub the
// report is also a warning on the run's page and a line of the job's
// summary. The summary is a file: a task's output can carry the task's
// name before each line, and GitHub does not read a warning written so.
func flaky(log, out io.Writer, env func(string) string, text string) {
	_, _ = fmt.Fprintln(log, "retry: "+text)
	if env("GITHUB_ACTIONS") != "true" {
		return
	}
	_, _ = fmt.Fprintln(out, "::warning title=A test passed only when run again::"+text)
	summary := env("GITHUB_STEP_SUMMARY")
	if summary == "" {
		return
	}
	f, err := os.OpenFile(summary, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return // the warning is in the log all the same
	}
	_, _ = fmt.Fprintln(f, "> [!WARNING]\n> A test passed only when run again: "+text+"\n")
	_ = f.Close()
}
