//go:build linux || windows

package launch

import (
	"io"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"brr/core"
)

// The test's own program stands in for the app, where the app is a program
// that is run: started with the name of a file in standInSays, it writes
// there what it was started with, and ends. So a test sees that the app was
// started, and with what, on a machine that has no app.
const standInSays = "BRR_TEST_APP_SAYS"

func TestMain(m *testing.M) {
	if says := os.Getenv(standInSays); says != "" {
		// Whole or not at all: the test reads the file while this runs.
		if err := os.WriteFile(says+".new", []byte(strings.Join(os.Args[1:], "\n")), 0o600); err != nil {
			os.Exit(1)
		}
		if err := os.Rename(says+".new", says); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// appName is the name of the app's program in a folder.
func appName() string {
	if runtime.GOOS == "windows" {
		return Program + ".exe"
	}
	return Program
}

// standIn puts the stand-in in a folder, under the app's name. It returns
// the file where the stand-in says what it was started with: see startedWith.
func standIn(t *testing.T, folder string) (says string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	from, err := os.Open(self)
	if err != nil {
		t.Fatal(err)
	}
	defer from.Close()
	to, err := os.OpenFile(filepath.Join(folder, appName()), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(to, from); err != nil {
		t.Fatal(err)
	}
	if err := to.Close(); err != nil {
		t.Fatal(err)
	}
	says = filepath.Join(t.TempDir(), "said")
	t.Setenv(standInSays, says)
	return says
}

// startedWith waits for the stand-in, which is another program, and returns
// what it was started with. The next start is then seen anew.
func startedWith(t *testing.T, says string) []string {
	t.Helper()
	for range 1200 {
		if got, err := os.ReadFile(says); err == nil {
			if err := os.Remove(says); err != nil {
				t.Fatal(err)
			}
			if len(got) == 0 {
				return nil
			}
			return strings.Split(string(got), "\n")
		}
		time.Sleep(25 * time.Millisecond)
	}
	t.Fatal("the app was not started")
	return nil
}

// The app beside the tool is started with the folder as one word, whatever
// is in its name, and with nothing when no folder is named.
func TestStartRunsTheAppWithTheFolder(t *testing.T) {
	dir := t.TempDir()
	says := standIn(t, dir)
	tool := filepath.Join(dir, core.ProgramName)
	folder := filepath.Join(dir, "photos of mine", `it's "here"`)
	if runtime.GOOS == "windows" {
		folder = filepath.Join(dir, "photos of mine", "it's here") // no name has a quote there
	}
	if err := start(tool, folder); err != nil {
		t.Fatal(err)
	}
	if got := startedWith(t, says); !reflect.DeepEqual(got, []string{folder}) {
		t.Errorf("the app was started with %q, want %q alone", got, folder)
	}
	if err := start(tool, ""); err != nil {
		t.Fatal(err)
	}
	if got := startedWith(t, says); len(got) != 0 {
		t.Errorf("no folder named: the app was started with %q", got)
	}
}

// Open looks for the app from where the program that asks is. That is the
// test here, with no app beside it: the app is the one on the PATH.
func TestOpenStartsTheAppOfTheProgramThatAsks(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if isFile(filepath.Join(filepath.Dir(self), appName())) {
		t.Skip("an app is beside the test: Open would start that one")
	}
	noEntry(t) // nor is the app of the file manager's menu the one
	dir := t.TempDir()
	says := standIn(t, dir)
	t.Setenv("PATH", dir)
	folder := filepath.Join(dir, "photos of mine")
	if err := Open(folder); err != nil {
		t.Fatal(err)
	}
	if got := startedWith(t, says); !reflect.DeepEqual(got, []string{folder}) {
		t.Errorf("the app was started with %q, want %q alone", got, folder)
	}
	t.Setenv("PATH", t.TempDir())
	if err := Open(folder); err == nil || !strings.Contains(err.Error(), "was not found") {
		t.Errorf("no app anywhere: %v", err)
	}
}
