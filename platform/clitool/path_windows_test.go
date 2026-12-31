//go:build windows

package clitool

import (
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"

	"golang.org/x/sys/windows/registry"
)

// The registry itself: what path_test.go tries with a store in memory is
// tried here where Windows keeps the variable. The test keeps its variable
// under a key of its own: the user's Path is the user's. Nothing is told
// to the programs that run.
func TestTheUsersPathVariable(t *testing.T) {
	const folder = `C:\Users\Ana\Apps\brr\bin`
	key := fmt.Sprintf(`Software\brr-test-%d`, os.Getpid())
	defer func() { _ = registry.DeleteKey(registry.CURRENT_USER, key) }()
	told, system := 0, ""
	vars := &registryPath{key: key, computer: func() string { return system }, told: func() { told++ }}
	tool := &Tool{Path: folder + `\brr.exe`, vars: vars}
	kept := func() (string, uint32) {
		t.Helper()
		list, kind, err := vars.user()
		if err != nil {
			t.Fatal(err)
		}
		return list, kind
	}

	// A user without the variable, and without the key, has an empty one.
	if list, kind := kept(); list != "" || kind != registry.EXPAND_SZ {
		t.Errorf("without a variable: %q, of kind %d", list, kind)
	}
	before := tool.Status()
	if before.State != Absent || before.How != PathVariable || before.Tool != tool.Path || before.Place != folder || before.ByHand != folder || before.Fixed || before.Admin || !before.Searched {
		t.Errorf("at first: %+v", before)
	}
	if err := tool.Remove(""); !errors.Is(err, ErrNotOurs) {
		t.Errorf("removing what is not there: %v", err)
	}
	if told != 0 {
		t.Errorf("the programs were told %d times of nothing", told)
	}

	if err := tool.Install(""); err != nil {
		t.Fatal(err)
	}
	if list, kind := kept(); list != folder || kind != registry.EXPAND_SZ || told != 1 {
		t.Errorf("after Install the variable is %q, of kind %d, told %d times", list, kind, told)
	}
	if got := tool.Status(); got.State != Ready || got.Fixed {
		t.Errorf("after Install: %+v", got)
	}

	// Among other folders, written another way: it goes first, once, and
	// the rest stays, in the kind of text it was.
	if err := vars.set(`C:\one;"c:\users\ana\APPS\brr\bin\";%SystemRoot%\two`, registry.SZ); err != nil {
		t.Fatal(err)
	}
	if got := tool.Status(); got.State != Ready {
		t.Errorf("written another way: %+v", got)
	}
	if err := tool.Install(""); err != nil {
		t.Fatal(err)
	}
	if list, kind := kept(); list != folder+`;C:\one;%SystemRoot%\two` || kind != registry.SZ {
		t.Errorf("after Install among others the variable is %q, of kind %d", list, kind)
	}
	if err := tool.Remove(""); err != nil {
		t.Fatal(err)
	}
	if list, kind := kept(); list != `C:\one;%SystemRoot%\two` || kind != registry.SZ || told != 4 {
		t.Errorf("after Remove the variable is %q, of kind %d, told %d times", list, kind, told)
	}
	if got := tool.Status(); got.State != Absent {
		t.Errorf("after Remove: %+v", got)
	}

	// The variable of the whole computer names the folder: nothing to do, nothing to take away.
	system = `C:\Windows;` + folder
	if got := tool.Status(); got.State != Ready || !got.Fixed {
		t.Errorf("named by the computer's variable: %+v", got)
	}
	if err := tool.Install(""); err != nil {
		t.Fatal(err)
	}
	if list, _ := kept(); list != `C:\one;%SystemRoot%\two` || told != 4 {
		t.Errorf("Install changed the user's variable to %q, told %d times", list, told)
	}
	if err := tool.Remove(""); !errors.Is(err, ErrNotOurs) {
		t.Errorf("removing what the computer's variable names: %v", err)
	}

	// A folder named through a variable of Windows is found as Windows reads it.
	root := vars.expand(`%SystemRoot%`)
	if root == "" || strings.Contains(root, "%") {
		t.Fatalf("%%SystemRoot%% is written out as %q", root)
	}
	inner := &Tool{Path: root + `\brr-test\brr.exe`, vars: vars}
	system = ""
	if err := vars.set(`C:\one;%SystemRoot%\brr-test`, registry.EXPAND_SZ); err != nil {
		t.Fatal(err)
	}
	if got := inner.Status(); got.State != Ready || got.Fixed {
		t.Errorf("named through %%SystemRoot%%: %+v", got)
	}
	if err := inner.Remove(""); err != nil {
		t.Fatal(err)
	}
	if list, kind := kept(); list != `C:\one` || kind != registry.EXPAND_SZ {
		t.Errorf("after Remove of a folder named through a variable: %q, of kind %d", list, kind)
	}
}

// The variable of the whole computer can be read by anyone, and the tool
// of the app is named in the user's own variables.
func TestTheComputersPathVariable(t *testing.T) {
	if systemPath() == "" {
		t.Error("the Path variable of the computer reads as empty")
	}
	tool := New(`C:\nowhere\bin\brr.exe`)
	vars, ok := tool.vars.(*registryPath)
	if !ok || vars.key != "Environment" || vars.told == nil || vars.system() != systemPath() {
		t.Fatalf("%+v", tool.vars)
	}
	// Asking changes nothing, whatever the user's variable holds.
	if got := tool.Status(); got.State != Absent || got.Place != `C:\nowhere\bin` {
		t.Errorf("%+v", got)
	}
	if err := tool.Remove(""); !errors.Is(err, ErrNotOurs) {
		t.Errorf("removing a folder that the user's variable does not name: %v", err)
	}
}
