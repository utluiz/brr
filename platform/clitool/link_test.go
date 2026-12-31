//go:build !windows

package clitool

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// place makes a tool in a folder of its own and names a folder for its
// link, which is not there yet. Both are named as the disk does.
func place(t *testing.T) (tool, bin string) {
	t.Helper()
	dir := t.TempDir()
	if resolved, err := filepath.EvalSymlinks(dir); err == nil {
		dir = resolved
	}
	return file(t, filepath.Join(dir, "app", Name), 0o755), filepath.Join(dir, "bin")
}

func stands(t *testing.T, what string, got Status, state State) {
	t.Helper()
	if got.State != state {
		t.Fatalf("%s: the tool is %s, want %s: %+v", what, got.State, state, got)
	}
}

// Install makes a link to the tool, and Remove takes it away again.
func TestTheLinkIsMadeAndTakenAway(t *testing.T) {
	path, bin := place(t)
	tool := At(path, bin)
	link := filepath.Join(bin, Name)

	before := tool.Status()
	stands(t, "at first", before, Absent)
	want := "mkdir -p " + bin + " && ln -sfn " + path + " " + link
	if before.How != Link || before.Tool != path || before.Place != link || before.ByHand != want || before.Admin || before.Fixed || !before.Searched || before.Profile != nil {
		t.Errorf("at first: %+v; by hand %q, want %q", before, before.ByHand, want)
	}
	if err := tool.Remove(""); !errors.Is(err, ErrNotOurs) {
		t.Errorf("removing what is not there: %v", err)
	}

	if err := tool.Install(""); err != nil {
		t.Fatal(err)
	}
	after := tool.Status()
	stands(t, "after Install", after, Ready)
	if target, err := os.Readlink(link); err != nil || target != path || after.Fixed {
		t.Errorf("after Install the link leads to %q (%v): %+v", target, err, after)
	}
	if got, _ := os.ReadFile(link); !strings.HasPrefix(string(got), Name+" in ") {
		t.Errorf("through the link: %q", got)
	}
	if err := tool.Install(""); err != nil {
		t.Errorf("Install, a second time: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(bin, "*")); len(left) != 1 {
		t.Errorf("the folder of the link holds %v", left)
	}

	if err := tool.Remove(""); err != nil {
		t.Fatal(err)
	}
	stands(t, "after Remove", tool.Status(), Absent)
	if _, err := os.Lstat(link); err == nil {
		t.Error("after Remove the link is still there")
	}
	if _, err := os.Stat(path); err != nil {
		t.Errorf("after Remove the tool is gone: %v", err)
	}
	// The folder is there by now: the command no longer makes it.
	if got, want := tool.Status().ByHand, "ln -sfn "+path+" "+link; got != want {
		t.Errorf("by hand %q, want %q", got, want)
	}
}

// A link of another copy is pointed here; a file of another program is left alone.
func TestWhatHasTheName(t *testing.T) {
	path, bin := place(t)
	tool := At(path, bin)
	link := filepath.Join(bin, Name)
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}

	// A link to a copy that moved away leads nowhere: nothing answers.
	if err := os.Symlink(filepath.Join(bin, "gone", Name), link); err != nil {
		t.Fatal(err)
	}
	stands(t, "a link to nothing", tool.Status(), Absent)
	if err := tool.Install(""); err != nil {
		t.Fatal(err)
	}
	stands(t, "Install over a link to nothing", tool.Status(), Ready)

	// A link to the tool of another copy of the app.
	other := file(t, filepath.Join(filepath.Dir(bin), "older", Name), 0o755)
	_ = os.Remove(link)
	if err := os.Symlink(other, link); err != nil {
		t.Fatal(err)
	}
	elsewhere := tool.Status()
	stands(t, "a link to another copy", elsewhere, Elsewhere)
	if elsewhere.Other != other {
		t.Errorf("a link to another copy: it leads to %q, want %q", elsewhere.Other, other)
	}
	if err := tool.Remove(""); !errors.Is(err, ErrNotOurs) {
		t.Errorf("removing the link of another copy: %v", err)
	}
	if err := tool.Install(""); err != nil {
		t.Fatal(err)
	}
	stands(t, "Install over the link of another copy", tool.Status(), Ready)
	if _, err := os.Stat(other); err != nil {
		t.Errorf("the other copy is gone: %v", err)
	}

	// A link written from its own folder leads to the tool too.
	_ = os.Remove(link)
	if err := os.Symlink(filepath.Join("..", "app", Name), link); err != nil {
		t.Fatal(err)
	}
	stands(t, "a link written from its folder", tool.Status(), Ready)

	// A file that is no link: another program, or a copy put there by hand.
	_ = os.Remove(link)
	file(t, link, 0o755)
	taken := tool.Status()
	stands(t, "a file of its own", taken, Taken)
	if taken.Other != link {
		t.Errorf("a file of its own: %+v", taken)
	}
	if err := tool.Install(""); !errors.Is(err, ErrTaken) {
		t.Errorf("Install over a file: %v", err)
	}
	if err := tool.Remove(""); !errors.Is(err, ErrNotOurs) {
		t.Errorf("Remove of a file: %v", err)
	}
	if info, err := os.Lstat(link); err != nil || !info.Mode().IsRegular() {
		t.Errorf("the file was touched: %v", err)
	}
}

// A tool that a package put where terminals look is ready, and not the app's to change.
func TestAToolWhereTerminalsLook(t *testing.T) {
	path, _ := place(t)
	tool := At(path, filepath.Dir(path))
	got := tool.Status()
	stands(t, "a tool in a folder that is searched", got, Ready)
	if !got.Fixed || got.Place != path || got.ByHand != "" || !got.Searched {
		t.Errorf("%+v", got)
	}
	if err := tool.Install(""); err != nil {
		t.Errorf("Install: %v", err)
	}
	if err := tool.Remove(""); !errors.Is(err, ErrNotOurs) {
		t.Errorf("Remove: %v", err)
	}

	// The tool put by hand where its link would go, a folder that no terminal
	// searches yet: it is the tool, not a file in the way, and stays.
	t.Setenv("SHELL", "/bin/bash")
	tool.searched = func() []string { return []string{"/usr/bin"} }
	got = tool.Status()
	stands(t, "a tool where its link would go", got, Ready)
	if !got.Fixed || got.Searched || got.Profile == nil || got.Profile.Folder != filepath.Dir(path) || got.Profile.File != "~/.bashrc" {
		t.Errorf("%+v, %+v", got, got.Profile)
	}
	if err := tool.Remove(""); !errors.Is(err, ErrNotOurs) {
		t.Errorf("Remove: %v", err)
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		t.Errorf("the tool was touched: %v", err)
	}
}

// Where the folder is the system's, the system asks, and what it is told to run is the same step.
func TestAFolderOfTheSystem(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("an administrator may write anywhere")
	}
	path, bin := place(t)
	link := filepath.Join(bin, Name)
	if err := os.MkdirAll(bin, 0o555); err != nil {
		t.Fatal(err)
	}
	defer func() { _ = os.Chmod(bin, 0o755) }() // so that the test's folder can be removed
	var ran, told []string
	refuse := false
	tool := At(path, bin)
	tool.asAdmin = func(command, why string) error {
		ran, told = append(ran, command), append(told, why)
		if refuse {
			return ErrCancelled
		}
		// What an administrator would do, done by the owner of the folder.
		if err := os.Chmod(bin, 0o755); err != nil {
			return err
		}
		defer func() { _ = os.Chmod(bin, 0o555) }() // as it was
		if strings.HasPrefix(command, "/bin/rm ") {
			return os.Remove(link)
		}
		return os.Symlink(path, link)
	}

	before := tool.Status()
	stands(t, "at first", before, Absent)
	if !before.Admin || before.ByHand != "sudo ln -sfn "+path+" "+link {
		t.Errorf("at first: %+v", before)
	}
	refuse = true
	if err := tool.Install("why"); !errors.Is(err, ErrCancelled) {
		t.Errorf("a question that is turned down: %v", err)
	}
	stands(t, "after a question that is turned down", tool.Status(), Absent)
	refuse = false
	if err := tool.Install("to install"); err != nil {
		t.Fatal(err)
	}
	stands(t, "after Install", tool.Status(), Ready)
	if err := tool.Remove("to remove"); err != nil {
		t.Fatal(err)
	}
	stands(t, "after Remove", tool.Status(), Absent)
	wantRan := []string{"/bin/ln -sfn " + path + " " + link, "/bin/ln -sfn " + path + " " + link, "/bin/rm -f " + link}
	if strings.Join(ran, "\n") != strings.Join(wantRan, "\n") || strings.Join(told, ", ") != "why, to install, to remove" {
		t.Errorf("the system was asked to run %q, saying %q; want %q", ran, told, wantRan)
	}

	// A folder that is not there yet is made in the same step.
	deep := At(path, filepath.Join(bin, "deeper"))
	deep.asAdmin = func(command, why string) error { ran = append(ran, command); return ErrCancelled }
	if got := deep.Status(); !got.Admin || !strings.HasPrefix(got.ByHand, "sudo mkdir -p "+deep.Bin+" && sudo ln -sfn ") {
		t.Errorf("a folder to make: %+v", got)
	}
	_ = deep.Install("")
	if got, want := ran[len(ran)-1], "/bin/mkdir -p "+deep.Bin+" && /bin/ln -sfn "+path+" "+filepath.Join(deep.Bin, Name); got != want {
		t.Errorf("a folder to make: the system was asked to run %q, want %q", got, want)
	}

	// Without a way to ask, as on Linux, the system's refusal is the answer.
	plain := At(path, bin)
	if got := plain.Status(); got.Admin {
		t.Errorf("without a way to ask: %+v", got)
	}
	if err := plain.Install(""); err == nil {
		t.Error("a folder that cannot be written took the link")
	}
	if left, _ := filepath.Glob(filepath.Join(bin, "*")); len(left) != 0 {
		t.Errorf("a folder that cannot be written holds %v", left)
	}

	// What the system refuses is passed on, in the system's words.
	refused := errors.New("ln: " + link + ": Read-only file system")
	tool.asAdmin = func(string, string) error { return refused }
	if err := tool.Install(""); !errors.Is(err, refused) {
		t.Errorf("a step that the system refused: %v", err)
	}
	// A step that is reported as done and made no link is not taken for done.
	tool.asAdmin = func(string, string) error { return nil }
	if err := tool.Install(""); err == nil {
		t.Error("a step that made no link was taken for done")
	}
	stands(t, "after a step that made no link", tool.Status(), Absent)
}

// A link that cannot be made is said, and nothing is left half done.
func TestALinkThatCannotBeMade(t *testing.T) {
	path, bin := place(t)
	link, draft := filepath.Join(bin, Name), filepath.Join(bin, Name+".new")

	// A file stands where the folder of the link would be made.
	blocked := At(path, filepath.Join(path, "bin"))
	stands(t, "a folder that cannot be made", blocked.Status(), Absent)
	if err := blocked.Install(""); err == nil {
		t.Error("a folder that cannot be made took the link")
	}
	if info, err := os.Lstat(path); err != nil || !info.Mode().IsRegular() {
		t.Errorf("the tool was touched: %v", err)
	}

	// What an earlier try left behind is not in the way, and does not stay.
	if err := os.MkdirAll(bin, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(bin, "nowhere"), draft); err != nil {
		t.Fatal(err)
	}
	tool := At(path, bin)
	if err := tool.Install(""); err != nil {
		t.Fatal(err)
	}
	stands(t, "after Install over what an earlier try left", tool.Status(), Ready)
	if left, _ := filepath.Glob(filepath.Join(bin, "*")); len(left) != 1 || left[0] != link {
		t.Errorf("the folder of the link holds %v", left)
	}

	// A folder has the name: it is no link of this app's, and stays.
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(link, "inside"), 0o755); err != nil {
		t.Fatal(err)
	}
	stands(t, "a folder with the name", tool.Status(), Taken)
	if err := tool.Install(""); !errors.Is(err, ErrTaken) {
		t.Errorf("Install over a folder: %v", err)
	}
	if err := tool.Remove(""); !errors.Is(err, ErrNotOurs) {
		t.Errorf("Remove of a folder: %v", err)
	}
	if _, err := os.Stat(filepath.Join(link, "inside")); err != nil {
		t.Errorf("the folder was touched: %v", err)
	}
}

// An app on its disk image is told apart, and a folder that no terminal searches gets its line.
func TestWhereNothingLasts(t *testing.T) {
	path, bin := place(t)
	tool := At(path, bin)
	tool.adrift = func(string) bool { return true }
	stands(t, "an app on its disk image", tool.Status(), Adrift)
	if err := tool.Install(""); !errors.Is(err, ErrAdrift) {
		t.Errorf("Install from a disk image: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(bin, Name)); err == nil {
		t.Error("Install from a disk image made a link")
	}

	t.Setenv("SHELL", "/bin/zsh")
	unsearched := At(path, bin)
	unsearched.searched = func() []string { return []string{"/usr/bin", "", "/bin"} }
	got := unsearched.Status()
	stands(t, "a folder no terminal searches", got, Absent)
	if got.Searched || got.Profile == nil || got.Profile.Folder != bin || got.Profile.File != "~/.zshrc" || !strings.Contains(got.Profile.Line, bin) && !strings.Contains(got.Profile.Line, "$HOME/") {
		t.Errorf("a folder no terminal searches: %+v, %+v", got, got.Profile)
	}
}

// The tool of this system goes where its terminals look.
func TestThisSystemsFolder(t *testing.T) {
	path, _ := place(t)
	tool := New(path)
	if !filepath.IsAbs(tool.Bin) || tool.Path != path {
		t.Fatalf("%+v", tool)
	}
	// Asking changes nothing, whatever stands in the system's folder.
	got := tool.Status()
	if got.Tool != path || got.How != Link || got.State == Ready {
		t.Errorf("%+v", got)
	}
}
