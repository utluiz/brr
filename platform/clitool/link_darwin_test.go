//go:build darwin

package clitool

import (
	"errors"
	"testing"
)

// /usr/local/bin is where the link goes because every terminal of a Mac searches it.
func TestTheFolderOfAMac(t *testing.T) {
	tool := New("/Applications/brr.app/Contents/Helpers/brr")
	if tool.Bin != "/usr/local/bin" || tool.asAdmin == nil || tool.adrift == nil {
		t.Fatalf("%+v", tool)
	}
	if !among(searched(), tool.Bin) {
		t.Errorf("/etc/paths does not name %s: %v", tool.Bin, searched())
	}
	for path, want := range map[string]bool{
		"/Applications/brr.app/Contents/Helpers/brr":                                     false,
		"/private/var/folders/xy/T/AppTranslocation/0A1B/d/brr.app/Contents/Helpers/brr": true,
	} {
		if got := adrift(path); got != want {
			t.Errorf("adrift(%s) = %v", path, got)
		}
	}
}

// The command and the question reach AppleScript as they are, quotes and all.
func TestTheQuestionForAnAdministrator(t *testing.T) {
	got := adminScript(`/bin/ln -sfn '/Applications/My "best" apps/brr.app/Contents/Helpers/brr' /usr/local/bin/brr`, `brr wants a link in C:\nowhere.`)
	want := `do shell script "/bin/ln -sfn '/Applications/My \"best\" apps/brr.app/Contents/Helpers/brr' /usr/local/bin/brr"` +
		` with prompt "brr wants a link in C:\\nowhere." with administrator privileges`
	if got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
	if got, want := adminScript("/bin/rm -f /usr/local/bin/brr", ""), `do shell script "/bin/rm -f /usr/local/bin/brr" with administrator privileges`; got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}

// What macOS answers to the question is told apart: a password given, the
// question turned down, and a command that did not work. The test asks
// through a function of its own: no password is ever asked for.
func TestTheAnswerOfMacOS(t *testing.T) {
	var asked []string
	said, failed := "", error(nil)
	ask := asAdmin(func(script string) ([]byte, error) {
		asked = append(asked, script)
		return []byte(said), failed
	})
	const command, why = "/bin/ln -sfn /Applications/brr.app/Contents/Helpers/brr /usr/local/bin/brr", "brr wants to put a link in /usr/local/bin."

	if err := ask(command, why); err != nil {
		t.Errorf("a password that was given: %v", err)
	}
	if len(asked) != 1 || asked[0] != adminScript(command, why) {
		t.Errorf("macOS was asked %q", asked)
	}
	exit := errors.New("exit status 1")
	said, failed = "0:128: execution error: User canceled. (-128)\n", exit
	if err := ask(command, why); !errors.Is(err, ErrCancelled) {
		t.Errorf("a question that was turned down: %v", err)
	}
	said = "0:128: execution error: ln: /usr/local/bin/brr: Read-only file system (1)\n"
	if err := ask(command, why); err == nil || err.Error() != "0:128: execution error: ln: /usr/local/bin/brr: Read-only file system (1)" {
		t.Errorf("a command that did not work: %v", err)
	}
	said = ""
	if err := ask(command, why); !errors.Is(err, exit) {
		t.Errorf("a failure that says nothing: %v", err)
	}
	// The tool of a Mac asks through osascript, and only when Install or Remove is chosen.
	if tool := New("/Applications/brr.app/Contents/Helpers/brr"); tool.asAdmin == nil || len(asked) != 4 {
		t.Errorf("%+v, asked %d times", tool, len(asked))
	}
}
