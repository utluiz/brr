//go:build linux

package platform

import (
	"context"
	"errors"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"
	"unsafe"

	"github.com/ebitengine/purego"
	"github.com/godbus/dbus/v5"
)

// Linux has no one file manager. What is here goes through what the
// desktops share: GLib and GTK 4, which the window runs on and which know
// the icons, the apps and the clipboard; and D-Bus, where the file manager
// and the desktop's portal answer. Nothing is linked: the libraries are
// the ones the window has loaded.

// gtkCalls are the functions of GLib, GDK, GSK and GTK that are used here.
type gtkCalls struct {
	free       func(unsafe.Pointer)
	unref      func(unsafe.Pointer)
	errorFree  func(unsafe.Pointer)
	bytesNew   func(data unsafe.Pointer, size uintptr) unsafe.Pointer
	bytesData  func(bytes unsafe.Pointer, size *uintptr) unsafe.Pointer
	bytesUnref func(unsafe.Pointer)

	typeGuess func(name string, data unsafe.Pointer, size uintptr, uncertain unsafe.Pointer) unsafe.Pointer
	typeIcon  func(kind string) unsafe.Pointer
	launch    func(uri string, context unsafe.Pointer, err *unsafe.Pointer) int32

	display      func() unsafe.Pointer
	clipboard    func(display unsafe.Pointer) unsafe.Pointer
	provider     func(mime string, bytes unsafe.Pointer) unsafe.Pointer
	union        func(providers *unsafe.Pointer, n uintptr) unsafe.Pointer
	setClipboard func(clipboard, provider unsafe.Pointer) int32

	theme      func(display unsafe.Pointer) unsafe.Pointer
	hasIcon    func(theme, icon unsafe.Pointer) int32
	lookup     func(theme, icon unsafe.Pointer, size, scale, direction, flags int32) unsafe.Pointer
	symbolic   func(paintable unsafe.Pointer) int32
	snapshot   func() unsafe.Pointer
	draw       func(paintable, snapshot unsafe.Pointer, width, height float64)
	toNode     func(snapshot unsafe.Pointer) unsafe.Pointer
	nodeUnref  func(unsafe.Pointer)
	renderer   func() unsafe.Pointer
	realize    func(renderer, surface unsafe.Pointer, err *unsafe.Pointer) int32
	unrealize  func(unsafe.Pointer)
	render     func(renderer, node, viewport unsafe.Pointer) unsafe.Pointer
	texturePNG func(texture unsafe.Pointer) unsafe.Pointer
}

var gtkOnce = sync.OnceValues(func() (*gtkCalls, error) {
	lib, err := purego.Dlopen("libgtk-4.so.1", purego.RTLD_NOW|purego.RTLD_GLOBAL)
	if err != nil {
		return nil, ErrUnsupported
	}
	g, found := &gtkCalls{}, true
	// A function of GLib is found through GTK, which is built on it.
	for name, fn := range map[string]any{
		"g_free":           &g.free,
		"g_object_unref":   &g.unref,
		"g_error_free":     &g.errorFree,
		"g_bytes_new":      &g.bytesNew,
		"g_bytes_get_data": &g.bytesData,
		"g_bytes_unref":    &g.bytesUnref,

		"g_content_type_guess":              &g.typeGuess,
		"g_content_type_get_icon":           &g.typeIcon,
		"g_app_info_launch_default_for_uri": &g.launch,

		"gdk_display_get_default":            &g.display,
		"gdk_display_get_clipboard":          &g.clipboard,
		"gdk_content_provider_new_for_bytes": &g.provider,
		"gdk_content_provider_new_union":     &g.union,
		"gdk_clipboard_set_content":          &g.setClipboard,

		"gtk_icon_theme_get_for_display": &g.theme,
		"gtk_icon_theme_has_gicon":       &g.hasIcon,
		"gtk_icon_theme_lookup_by_gicon": &g.lookup,
		"gtk_icon_paintable_is_symbolic": &g.symbolic,
		"gtk_snapshot_new":               &g.snapshot,
		"gdk_paintable_snapshot":         &g.draw,
		"gtk_snapshot_free_to_node":      &g.toNode,
		"gsk_render_node_unref":          &g.nodeUnref,
		"gsk_cairo_renderer_new":         &g.renderer,
		"gsk_renderer_realize":           &g.realize,
		"gsk_renderer_unrealize":         &g.unrealize,
		"gsk_renderer_render_texture":    &g.render,
		"gdk_texture_save_to_png_bytes":  &g.texturePNG,
	} {
		symbol, err := purego.Dlsym(lib, name)
		if err != nil {
			found = false // a GTK older than the app is made for
			continue
		}
		purego.RegisterFunc(fn, symbol)
	}
	if !found {
		return nil, ErrUnsupported
	}
	return g, nil
})

// screen returns GTK and the display the window is on. There is none in a
// program that opened no window, such as a test or a run in a terminal.
func screen() (*gtkCalls, unsafe.Pointer, error) {
	g, err := gtkOnce()
	if err != nil {
		return nil, nil, err
	}
	display := g.display()
	if display == nil {
		return nil, nil, ErrUnsupported
	}
	return g, display, nil
}

// cText reads a text that C wrote, up to its closing zero.
func cText(p unsafe.Pointer) string {
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(p, n)) != 0 {
		n++
	}
	return string(unsafe.Slice((*byte)(p), n))
}

// failure makes an error of a GError, whose third field is its message.
func (g *gtkCalls) failure(gerr unsafe.Pointer, otherwise string) error {
	if gerr == nil {
		return errors.New(otherwise)
	}
	defer g.errorFree(gerr)
	if text := cText(*(*unsafe.Pointer)(unsafe.Add(gerr, 8))); text != "" {
		return errors.New(text)
	}
	return errors.New(otherwise)
}

func fileURI(path string) string {
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	return (&url.URL{Scheme: "file", Path: path}).String()
}

func fileURIs(paths []string) []string {
	out := make([]string, len(paths))
	for i, path := range paths {
		out[i] = fileURI(path)
	}
	return out
}

// Icon returns the icon that the desktop's icon theme has for a kind of
// file, as a PNG. A theme may have none in colour for a kind: the caller
// then draws its own. It is called on the thread of the window.
func Icon(ext string, folder bool, size int) ([]byte, error) {
	g, display, err := screen()
	if err != nil {
		return nil, err
	}
	kind := "inode/directory"
	if !folder {
		name := "file"
		if ext != "" {
			name += "." + ext
		}
		guessed := g.typeGuess(name, nil, 0, nil)
		kind = cText(guessed)
		g.free(guessed)
	}
	icon := g.typeIcon(kind)
	if icon == nil {
		return nil, ErrUnsupported
	}
	defer g.unref(icon)
	theme := g.theme(display)
	if theme == nil || g.hasIcon(theme, icon) == 0 {
		return nil, ErrUnsupported
	}
	picture := g.lookup(theme, icon, int32(size), 1, 0, 0)
	if picture == nil {
		return nil, ErrUnsupported
	}
	defer g.unref(picture)
	if g.symbolic(picture) != 0 {
		return nil, ErrUnsupported // one colour, meant for a button, not for a list of files
	}

	// GTK draws the icon as it does in its own windows, into a picture
	// that is never shown.
	snapshot := g.snapshot()
	g.draw(picture, snapshot, float64(size), float64(size))
	node := g.toNode(snapshot)
	if node == nil {
		return nil, ErrUnsupported
	}
	defer g.nodeUnref(node)
	renderer := g.renderer()
	defer g.unref(renderer)
	var gerr unsafe.Pointer
	if g.realize(renderer, nil, &gerr) == 0 {
		return nil, g.failure(gerr, "the icon could not be drawn")
	}
	defer g.unrealize(renderer)
	texture := g.render(renderer, node, nil)
	if texture == nil {
		return nil, errors.New("the icon could not be drawn")
	}
	defer g.unref(texture)
	png := g.texturePNG(texture)
	if png == nil {
		return nil, errors.New("the icon could not be written")
	}
	defer g.bytesUnref(png)
	var length uintptr
	data := g.bytesData(png, &length)
	if data == nil || length == 0 {
		return nil, errors.New("the icon could not be written")
	}
	return append([]byte(nil), unsafe.Slice((*byte)(data), length)...), nil
}

// busWait is how long the file manager or the portal gets to answer. One
// that is not running is started first, which takes a moment.
const busWait = 5 * time.Second

// fileManager asks the desktop's file manager for something about items,
// by the interface that the file managers share on the session bus.
func fileManager(method string, paths []string) error {
	bus, err := dbus.SessionBus()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), busWait)
	defer cancel()
	return bus.Object("org.freedesktop.FileManager1", "/org/freedesktop/FileManager1").
		CallWithContext(ctx, "org.freedesktop.FileManager1."+method, 0, fileURIs(paths), "").Err
}

// Reveal shows the items in the desktop's file manager, selected. Where no
// file manager answers, the folder of the first item is opened.
func Reveal(paths []string) error {
	if err := none(paths); err != nil {
		return err
	}
	if fileManager("ShowItems", paths) == nil {
		return nil
	}
	return Open([]string{filepath.Dir(paths[0])})
}

// Open opens the items as a double click would: each in the app the
// desktop has for its kind.
func Open(paths []string) error {
	if err := none(paths); err != nil {
		return err
	}
	g, err := gtkOnce()
	for _, path := range paths {
		if err != nil {
			// Without GTK, the desktop's own command does the same.
			if err := exec.Command("xdg-open", path).Start(); err != nil {
				return err
			}
			continue
		}
		var gerr unsafe.Pointer
		if g.launch(fileURI(path), nil, &gerr) == 0 {
			return g.failure(gerr, "no app opens "+filepath.Base(path))
		}
	}
	return nil
}

// Apps lists the apps that can open a file. On Linux the desktop shows
// them itself: see ChooseApp.
func Apps(path string) []App { return nil }

// OpenWith opens the items with an app.
func OpenWith(app string, paths []string) error { return ErrUnsupported }

// ChooseApp lets the user pick an app to open a file with, in the
// desktop's own window for it: the portal shows the one of GNOME, of KDE
// or of whichever desktop runs.
func ChooseApp(path string) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	bus, err := dbus.SessionBus()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(context.Background(), busWait)
	defer cancel()
	// The portal takes the open file, not its name, and asks even when
	// the desktop has a usual app for the kind.
	options := map[string]dbus.Variant{"ask": dbus.MakeVariant(true)}
	call := bus.Object("org.freedesktop.portal.Desktop", "/org/freedesktop/portal/desktop").
		CallWithContext(ctx, "org.freedesktop.portal.OpenURI.OpenFile", 0, "", dbus.UnixFD(file.Fd()), options)
	if call.Err != nil {
		return errors.New("this desktop has no window for choosing an app")
	}
	return nil
}

// QuickLook previews the items. The desktops share no such thing.
func QuickLook(paths []string) error { return ErrUnsupported }

// Info shows the file manager's window of properties of the items.
func Info(paths []string) error {
	if err := none(paths); err != nil {
		return err
	}
	if fileManager("ShowItemProperties", paths) != nil {
		return errors.New("the file manager of this desktop does not show the properties of an item")
	}
	return nil
}

// CopyFiles puts the files on the clipboard, to paste in the file manager.
// The file managers do not agree on the form, so the files go in each:
// a list of addresses, which all of them read; the list with "copy" or
// "cut" before it, of GNOME's Files and its relatives; and KDE's mark for
// a cut. It is called on the thread of the window.
func CopyFiles(paths []string, cut bool) error {
	if err := none(paths); err != nil {
		return err
	}
	g, display, err := screen()
	if err != nil {
		return err
	}
	uris, verb := fileURIs(paths), "copy"
	if cut {
		verb = "cut"
	}
	forms := [][2]string{
		{"text/uri-list", strings.Join(uris, "\r\n") + "\r\n"},
		{"x-special/gnome-copied-files", verb + "\n" + strings.Join(uris, "\n")},
	}
	if cut {
		forms = append(forms, [2]string{"application/x-kde-cutselection", "1"})
	}
	providers := make([]unsafe.Pointer, len(forms))
	for i, form := range forms {
		text := []byte(form[1])
		bytes := g.bytesNew(unsafe.Pointer(&text[0]), uintptr(len(text))) // a copy of the text
		providers[i] = g.provider(form[0], bytes)
		g.bytesUnref(bytes)
	}
	all := g.union(&providers[0], uintptr(len(providers))) // the union keeps the providers
	defer g.unref(all)
	if g.setClipboard(g.clipboard(display), all) == 0 {
		return errors.New("the clipboard did not take the files")
	}
	return nil
}
