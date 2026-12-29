//go:build !darwin && !windows && !linux

package platform

// Icon returns the system's icon for a kind of file, as a PNG.
func Icon(ext string, folder bool, size int) ([]byte, error) { return nil, ErrUnsupported }

// Reveal shows the items in the system's file manager.
func Reveal(paths []string) error { return ErrUnsupported }

// Open opens the items as a double click would.
func Open(paths []string) error { return ErrUnsupported }

// Apps lists the apps that can open a file, the usual one first.
func Apps(path string) []App { return nil }

// OpenWith opens the items with an app.
func OpenWith(app string, paths []string) error { return ErrUnsupported }

// ChooseApp lets the user pick an app to open a file with.
func ChooseApp(path string) error { return ErrUnsupported }

// QuickLook previews the items.
func QuickLook(paths []string) error { return ErrUnsupported }

// Info shows the system's window of details about the items.
func Info(paths []string) error { return ErrUnsupported }

// CopyFiles puts the files on the clipboard, to paste in the file manager.
func CopyFiles(paths []string, cut bool) error { return ErrUnsupported }
