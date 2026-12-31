//go:build !windows

package clitool

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

// Tool is the command line tool that came with the app. A terminal finds
// it through a link in a folder that terminals search. New names that
// folder for this system.
type Tool struct {
	// Path is the tool.
	Path string
	// Bin is the folder the link goes in.
	Bin string
	// searched lists the folders that terminals search, as far as this
	// program can tell.
	searched func() []string
	// asAdmin runs a command as an administrator, once the system has
	// asked the user, saying why. It is nil where the folder is the user's.
	asAdmin func(command, why string) error
	// adrift reports whether a file is in a place that does not last.
	adrift func(path string) bool
}

// At returns the tool at path, with its link in bin, a folder that is
// taken to be searched. The tests and the window check use it: they leave
// the folders of the system alone.
func At(path, bin string) *Tool {
	return &Tool{Path: path, Bin: bin, searched: func() []string { return []string{bin} }}
}

func (t *Tool) link() string { return filepath.Join(t.Bin, Name) }

// Status says how the tool stands. It changes nothing.
func (t *Tool) Status() Status {
	s := Status{How: Link, Tool: t.Path, Place: t.link(), Searched: true}
	folders := t.searched()
	// unsearched notes that terminals do not search a folder, and how they would.
	unsearched := func(folder string) {
		if s.Searched = among(folders, folder); !s.Searched {
			home, _ := os.UserHomeDir()
			s.Profile = profileFor(os.Getenv("SHELL"), home, folder)
		}
	}
	if own := filepath.Dir(t.Path); among(folders, own) || among([]string{t.Bin}, own) {
		// The tool lies where terminals look, or where its link would go: a
		// package put it there, or the user. It needs no link, and is not
		// the app's to take away.
		s.State, s.Fixed, s.Place = Ready, true, t.Path
		unsearched(own)
		return s
	}
	if t.adrift != nil && t.adrift(t.Path) {
		s.State = Adrift
		return s
	}
	s.State, s.Other = t.state()
	s.Admin = t.asAdmin != nil && !writable(t.Bin)
	s.ByHand = t.byHand(s.Admin)
	unsearched(t.Bin)
	return s
}

// state reads the link.
func (t *Tool) state() (State, string) {
	link := t.link()
	info, err := os.Lstat(link)
	if err != nil {
		return Absent, ""
	}
	if info.Mode()&os.ModeSymlink == 0 {
		return Taken, link
	}
	target, err := os.Readlink(link)
	if err != nil {
		return Taken, link
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(t.Bin, target)
	}
	theirs, err := os.Stat(target)
	if err != nil {
		// It leads nowhere: what is left of a copy of the app that moved.
		return Absent, ""
	}
	if ours, err := os.Stat(t.Path); err == nil && os.SameFile(theirs, ours) {
		return Ready, ""
	}
	return Elsewhere, filepath.Clean(target)
}

// byHand is the command that does in a terminal what Install does.
func (t *Tool) byHand(admin bool) string {
	sudo := ""
	if admin {
		sudo = "sudo "
	}
	command := sudo + "ln -sfn " + quote(t.Path) + " " + quote(t.link())
	if _, err := os.Stat(t.Bin); err != nil {
		command = sudo + "mkdir -p " + quote(t.Bin) + " && " + command
	}
	return command
}

// Install makes the link, in place of one that leads elsewhere. A file
// that is no link is left alone. why is what the system tells the user
// when it asks for an administrator's password.
func (t *Tool) Install(why string) error {
	s := t.Status()
	switch s.State {
	case Ready:
		return nil
	case Adrift:
		return ErrAdrift
	case Taken:
		return ErrTaken
	}
	var err error
	if s.Admin {
		command := "/bin/ln -sfn " + quote(t.Path) + " " + quote(t.link())
		if _, missing := os.Stat(t.Bin); missing != nil {
			command = "/bin/mkdir -p " + quote(t.Bin) + " && " + command
		}
		err = t.asAdmin(command, why)
	} else {
		err = t.makeLink()
	}
	if err != nil {
		return err
	}
	if state, _ := t.state(); state != Ready {
		return errors.New("the link was not made")
	}
	return nil
}

// makeLink puts the link in place in one step, so that the name never
// stands for nothing.
func (t *Tool) makeLink() error {
	if err := os.MkdirAll(t.Bin, 0o755); err != nil {
		return err
	}
	draft := t.link() + ".new"
	_ = os.Remove(draft)
	if err := os.Symlink(t.Path, draft); err != nil {
		return err
	}
	if err := os.Rename(draft, t.link()); err != nil {
		_ = os.Remove(draft)
		return err
	}
	return nil
}

// Remove takes the link away. It touches only a link that leads to this
// tool.
func (t *Tool) Remove(why string) error {
	s := t.Status()
	if s.Fixed || s.State != Ready {
		return ErrNotOurs
	}
	if s.Admin {
		return t.asAdmin("/bin/rm -f "+quote(t.link()), why)
	}
	return os.Remove(t.link())
}

// among reports whether a folder is one of a list, whatever links lead to it.
func among(folders []string, folder string) bool {
	actual := func(path string) string {
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			return resolved
		}
		return filepath.Clean(path)
	}
	want := actual(folder)
	for _, one := range folders {
		if one != "" && actual(one) == want {
			return true
		}
	}
	return false
}

// writable reports whether the user may put a file in a folder, or make
// the folder where it does not exist yet.
func writable(folder string) bool {
	for {
		if _, err := os.Stat(folder); err == nil {
			const write = 2 // W_OK
			return syscall.Access(folder, write) == nil
		}
		parent := filepath.Dir(folder)
		if parent == folder {
			return false
		}
		folder = parent
	}
}
