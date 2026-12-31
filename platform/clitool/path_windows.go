//go:build windows

package clitool

import (
	"errors"
	"path/filepath"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// Tool is the command line tool that came with the app. A terminal finds
// it once its folder is in the Path variable of the user's account, which
// Windows keeps in the registry, under the user's Environment key. What
// is done with the variable is in path.go.
type Tool struct {
	// Path is the tool.
	Path string
	// vars is where the Path variables are kept.
	vars pathStore
}

// variable is the name of the variable, as Windows writes it.
const variable = "Path"

// New returns the tool at path, to be named in the user's Path variable.
func New(path string) *Tool {
	return &Tool{Path: path, vars: &registryPath{key: "Environment", computer: systemPath, told: tellPrograms}}
}

// Under returns the tool at path with the user's Path variable kept under
// another key of the user's part of the registry, and no program told of a
// change. The window check uses it: the user's own variable stays as it is.
func Under(path, key string) *Tool {
	return &Tool{Path: path, vars: &registryPath{key: key}}
}

// inPath is the tool with its folder and the registry: path.go.
func (t *Tool) inPath() inPath {
	return inPath{tool: t.Path, folder: filepath.Dir(t.Path), vars: t.vars}
}

// Status says how the tool stands. It changes nothing.
func (t *Tool) Status() Status { return t.inPath().status() }

// Install puts the tool's folder first in the user's Path variable. The
// text it takes is for a system that asks the user first, which Windows
// does not for a user's own variables.
func (t *Tool) Install(string) error { return t.inPath().install() }

// Remove takes the tool's folder out of the user's Path variable.
func (t *Tool) Remove(string) error { return t.inPath().remove() }

// registryPath is the Path variables where Windows keeps them.
type registryPath struct {
	// key is where the user's variables are, in the user's part of the registry.
	key string
	// computer reads the Path variable of the whole computer.
	computer func() string
	// told tells the programs that run that the variables changed, so that
	// a terminal opened from now on has the new ones.
	told func()
}

// user reads the user's Path variable, and whether it is kept as a text
// that names other variables. A user without one has an empty one.
func (r *registryPath) user() (list string, kind uint32, err error) {
	key, err := registry.OpenKey(registry.CURRENT_USER, r.key, registry.QUERY_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return "", registry.EXPAND_SZ, nil
	}
	if err != nil {
		return "", 0, err
	}
	defer key.Close()
	list, kind, err = key.GetStringValue(variable)
	if errors.Is(err, registry.ErrNotExist) {
		return "", registry.EXPAND_SZ, nil
	}
	return list, kind, err
}

// set writes the user's Path variable, as the kind of text it was.
func (r *registryPath) set(list string, kind uint32) error {
	key, _, err := registry.CreateKey(registry.CURRENT_USER, r.key, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	if kind == registry.SZ {
		err = key.SetStringValue(variable, list)
	} else {
		err = key.SetExpandStringValue(variable, list)
	}
	if err == nil && r.told != nil {
		r.told()
	}
	return err
}

func (r *registryPath) system() string {
	if r.computer == nil {
		return ""
	}
	return r.computer()
}

// expand writes out the variables that an entry names: %LocalAppData%.
func (r *registryPath) expand(entry string) string {
	if out, err := registry.ExpandString(entry); err == nil {
		return out
	}
	return entry
}

// systemPath reads the Path variable of the whole computer. Only an
// administrator writes it; anyone reads it.
func systemPath() string {
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`, registry.QUERY_VALUE)
	if err != nil {
		return ""
	}
	defer key.Close()
	list, _, _ := key.GetStringValue(variable)
	return list
}

var procSendMessageTimeout = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW")

// tellPrograms sends every window the message that Windows sends when a
// variable is changed in its settings. Explorer reads the variables again,
// so a terminal opened from then on has them. One that is open keeps its own.
func tellPrograms() {
	const (
		everyWindow   = 0xffff // HWND_BROADCAST
		settingChange = 0x001a // WM_SETTINGCHANGE
		skipHung      = 0x0002 // SMTO_ABORTIFHUNG
		wait          = 5000   // milliseconds, for each window
	)
	what, err := windows.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	var answer uintptr
	procSendMessageTimeout.Call(everyWindow, settingChange, 0, uintptr(unsafe.Pointer(what)), skipHung, wait, uintptr(unsafe.Pointer(&answer)))
}
