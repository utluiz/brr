//go:build windows

package platform

import (
	"bytes"
	"errors"
	"image"
	"image/png"
	"os/exec"
	"path/filepath"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	shell32  = windows.NewLazySystemDLL("shell32.dll")
	user32   = windows.NewLazySystemDLL("user32.dll")
	gdi32    = windows.NewLazySystemDLL("gdi32.dll")
	kernel32 = windows.NewLazySystemDLL("kernel32.dll")

	procSHGetFileInfo    = shell32.NewProc("SHGetFileInfoW")
	procShellExecuteEx   = shell32.NewProc("ShellExecuteExW")
	procGetIconInfo      = user32.NewProc("GetIconInfo")
	procDestroyIcon      = user32.NewProc("DestroyIcon")
	procGetDC            = user32.NewProc("GetDC")
	procReleaseDC        = user32.NewProc("ReleaseDC")
	procOpenClipboard    = user32.NewProc("OpenClipboard")
	procEmptyClipboard   = user32.NewProc("EmptyClipboard")
	procSetClipboardData = user32.NewProc("SetClipboardData")
	procCloseClipboard   = user32.NewProc("CloseClipboard")
	procRegisterFormat   = user32.NewProc("RegisterClipboardFormatW")
	procGetObject        = gdi32.NewProc("GetObjectW")
	procGetDIBits        = gdi32.NewProc("GetDIBits")
	procDeleteObject     = gdi32.NewProc("DeleteObject")
	procGlobalAlloc      = kernel32.NewProc("GlobalAlloc")
	procGlobalLock       = kernel32.NewProc("GlobalLock")
	procGlobalUnlock     = kernel32.NewProc("GlobalUnlock")
	procGlobalFree       = kernel32.NewProc("GlobalFree")
	procMoveMemory       = kernel32.NewProc("RtlMoveMemory")
)

// The structures of the Windows API used below, as it lays them out.
type (
	shFileInfo struct {
		icon        uintptr
		index       int32
		attributes  uint32
		displayName [260]uint16
		typeName    [80]uint16
	}
	iconInfo struct {
		isIcon int32
		x, y   uint32
		mask   uintptr
		color  uintptr
	}
	bitmap struct {
		kind       int32
		width      int32
		height     int32
		widthBytes int32
		planes     uint16
		bitsPixel  uint16
		bits       uintptr
	}
	bitmapInfoHeader struct {
		size          uint32
		width         int32
		height        int32
		planes        uint16
		bitCount      uint16
		compression   uint32
		sizeImage     uint32
		xPelsPerMeter int32
		yPelsPerMeter int32
		clrUsed       uint32
		clrImportant  uint32
	}
	shellExecuteInfo struct {
		size      uint32
		mask      uint32
		window    uintptr
		verb      *uint16
		file      *uint16
		params    *uint16
		directory *uint16
		show      int32
		instance  uintptr
		idList    uintptr
		class     *uint16
		classKey  uintptr
		hotKey    uint32
		icon      uintptr
		process   uintptr
	}
)

const (
	shgfiIcon              = 0x100
	shgfiLargeIcon         = 0x0
	shgfiUseFileAttributes = 0x10
	seeMaskInvokeIDList    = 0xC
	swShowNormal           = 1
	cfHDrop                = 15
	gmemMoveable           = 0x2
	dropEffectCopy         = 1
	dropEffectMove         = 2
)

// Icon returns the system's icon for a kind of file, as a PNG: a folder,
// or a file with the extension ext (no dot). Windows draws it at its own
// large size, 32 pixels on a plain screen, whatever size asks for.
func Icon(ext string, folder bool, size int) ([]byte, error) {
	name, attributes := "file", uint32(windows.FILE_ATTRIBUTE_NORMAL)
	if ext != "" {
		name += "." + ext
	}
	if folder {
		name, attributes = "folder", windows.FILE_ATTRIBUTE_DIRECTORY
	}
	namePtr, err := windows.UTF16PtrFromString(name)
	if err != nil {
		return nil, err
	}
	var info shFileInfo
	found, _, _ := procSHGetFileInfo.Call(uintptr(unsafe.Pointer(namePtr)), uintptr(attributes),
		uintptr(unsafe.Pointer(&info)), unsafe.Sizeof(info), shgfiIcon|shgfiLargeIcon|shgfiUseFileAttributes)
	if found == 0 || info.icon == 0 {
		return nil, errors.New("the system gave no icon")
	}
	defer procDestroyIcon.Call(info.icon)
	return iconPNG(info.icon)
}

// iconPNG reads the pixels of an icon. Old icons carry no transparency of
// their own: for those, the icon's mask says which pixels show.
func iconPNG(icon uintptr) ([]byte, error) {
	var parts iconInfo
	if ok, _, _ := procGetIconInfo.Call(icon, uintptr(unsafe.Pointer(&parts))); ok == 0 {
		return nil, errors.New("the icon cannot be read")
	}
	defer procDeleteObject.Call(parts.mask)
	if parts.color == 0 {
		return nil, errors.New("the icon has no colours")
	}
	defer procDeleteObject.Call(parts.color)

	var shape bitmap
	if n, _, _ := procGetObject.Call(parts.color, unsafe.Sizeof(shape), uintptr(unsafe.Pointer(&shape))); n == 0 {
		return nil, errors.New("the icon cannot be read")
	}
	width, height := int(shape.width), int(shape.height)
	if width <= 0 || height <= 0 || width > 1024 || height > 1024 {
		return nil, errors.New("the icon has an odd size")
	}
	screen, _, _ := procGetDC.Call(0)
	defer procReleaseDC.Call(0, screen)
	pixels := func(handle uintptr) ([]byte, bool) {
		// A negative height asks for the rows top first.
		header := bitmapInfoHeader{width: int32(width), height: int32(-height), planes: 1, bitCount: 32}
		header.size = uint32(unsafe.Sizeof(header))
		out := make([]byte, width*height*4)
		rows, _, _ := procGetDIBits.Call(screen, handle, 0, uintptr(height),
			uintptr(unsafe.Pointer(&out[0])), uintptr(unsafe.Pointer(&header)), 0)
		return out, rows != 0
	}
	colour, ok := pixels(parts.color)
	if !ok {
		return nil, errors.New("the icon cannot be read")
	}
	hasAlpha := false
	for i := 3; i < len(colour); i += 4 {
		if colour[i] != 0 {
			hasAlpha = true
			break
		}
	}
	var mask []byte
	if !hasAlpha {
		if mask, ok = pixels(parts.mask); !ok {
			mask = nil
		}
	}
	picture := image.NewNRGBA(image.Rect(0, 0, width, height))
	for i := 0; i < len(colour); i += 4 {
		blue, green, red, alpha := colour[i], colour[i+1], colour[i+2], colour[i+3]
		if !hasAlpha {
			alpha = 255
			if mask != nil && mask[i] != 0 {
				alpha = 0
			}
		}
		picture.Pix[i], picture.Pix[i+1], picture.Pix[i+2], picture.Pix[i+3] = red, green, blue, alpha
	}
	var out bytes.Buffer
	if err := png.Encode(&out, picture); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// shellVerb asks the shell to do to a file what its menu calls verb.
func shellVerb(verb, path string) error {
	verbPtr, err := windows.UTF16PtrFromString(verb)
	if err != nil {
		return err
	}
	pathPtr, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return err
	}
	dirPtr, err := windows.UTF16PtrFromString(filepath.Dir(path))
	if err != nil {
		return err
	}
	info := shellExecuteInfo{mask: seeMaskInvokeIDList, verb: verbPtr, file: pathPtr, directory: dirPtr, show: swShowNormal}
	info.size = uint32(unsafe.Sizeof(info))
	if ok, _, cause := procShellExecuteEx.Call(uintptr(unsafe.Pointer(&info))); ok == 0 {
		return cause
	}
	return nil
}

func each(paths []string, fn func(string) error) error {
	if err := none(paths); err != nil {
		return err
	}
	var first error
	for _, path := range paths {
		if err := fn(path); err != nil && first == nil {
			first = err
		}
	}
	return first
}

// Reveal shows the first of the items in Explorer, selected.
func Reveal(paths []string) error {
	if err := none(paths); err != nil {
		return err
	}
	// Explorer reads its command line its own way: the path goes in quotes
	// after the comma, which the usual quoting of arguments would break.
	cmd := exec.Command("explorer.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `explorer.exe /select,"` + paths[0] + `"`}
	return cmd.Start()
}

// Open opens the items as a double click in Explorer would.
func Open(paths []string) error {
	return each(paths, func(path string) error { return shellVerb("open", path) })
}

// Apps lists the apps that can open a file. Windows shows them in its own
// dialog: see ChooseApp.
func Apps(path string) []App { return nil }

// OpenWith opens the items with an app. On Windows the user picks the
// app: see ChooseApp.
func OpenWith(app string, paths []string) error { return ErrUnsupported }

// ChooseApp shows the system's "Open with" dialog for a file.
func ChooseApp(path string) error { return shellVerb("openas", path) }

// QuickLook previews the items. Windows has no such thing.
func QuickLook(paths []string) error { return ErrUnsupported }

// Info opens the Properties window of each item.
func Info(paths []string) error {
	return each(paths, func(path string) error { return shellVerb("properties", path) })
}

// CopyFiles puts the files on the clipboard, to paste in Explorer. With
// cut, pasting moves them.
func CopyFiles(paths []string, cut bool) error {
	if err := none(paths); err != nil {
		return err
	}
	// The list of files: a header of 20 bytes that says where the names
	// start and that they are UTF-16, then each name and an empty one.
	var names []uint16
	for _, path := range paths {
		name, err := windows.UTF16FromString(path)
		if err != nil {
			return err
		}
		names = append(names, name...)
	}
	names = append(names, 0)
	list := make([]byte, 20+2*len(names))
	list[0], list[16] = 20, 1
	for i, unit := range names {
		list[20+2*i], list[21+2*i] = byte(unit), byte(unit>>8)
	}
	effect := []byte{dropEffectCopy, 0, 0, 0}
	if cut {
		effect[0] = dropEffectMove
	}
	effectName, err := windows.UTF16PtrFromString("Preferred DropEffect")
	if err != nil {
		return err
	}
	effectFormat, _, _ := procRegisterFormat.Call(uintptr(unsafe.Pointer(effectName)))

	// Another program may hold the clipboard for a moment.
	opened := false
	for try := 0; try < 10 && !opened; try++ {
		if ok, _, _ := procOpenClipboard.Call(0); ok != 0 {
			opened = true
		} else {
			time.Sleep(20 * time.Millisecond)
		}
	}
	if !opened {
		return errors.New("the clipboard is in use")
	}
	defer procCloseClipboard.Call()
	procEmptyClipboard.Call()
	if err := setClipboard(cfHDrop, list); err != nil {
		return err
	}
	if effectFormat != 0 {
		_ = setClipboard(effectFormat, effect)
	}
	return nil
}

// setClipboard hands data to the clipboard, which owns it from then on.
func setClipboard(format uintptr, data []byte) error {
	memory, _, _ := procGlobalAlloc.Call(gmemMoveable, uintptr(len(data)))
	if memory == 0 {
		return errors.New("out of memory")
	}
	target, _, _ := procGlobalLock.Call(memory)
	if target == 0 {
		procGlobalFree.Call(memory)
		return errors.New("out of memory")
	}
	procMoveMemory.Call(target, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)))
	procGlobalUnlock.Call(memory)
	if set, _, _ := procSetClipboardData.Call(format, memory); set == 0 {
		procGlobalFree.Call(memory)
		return errors.New("the clipboard refused the files")
	}
	return nil
}
