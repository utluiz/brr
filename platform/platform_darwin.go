//go:build darwin

package platform

/*
#cgo CFLAGS: -x objective-c -fobjc-arc -Wno-deprecated-declarations
#cgo LDFLAGS: -framework Cocoa -framework UniformTypeIdentifiers

#import <Cocoa/Cocoa.h>
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>
#include <stdlib.h>
#include <string.h>

static NSArray<NSURL *> *fileURLs(char **paths, int n) {
	NSMutableArray<NSURL *> *out = [NSMutableArray arrayWithCapacity:n];
	for (int i = 0; i < n; i++) {
		[out addObject:[NSURL fileURLWithPath:[NSString stringWithUTF8String:paths[i]]]];
	}
	return out;
}

// fileIcon draws the icon of a kind of file as a PNG of size x size pixels.
// The caller frees *out.
static int fileIcon(const char *ext, int folder, int size, void **out, int *len) {
	@autoreleasepool {
		@try {
			UTType *type = folder ? UTTypeFolder : nil;
			if (!folder && ext[0]) {
				type = [UTType typeWithFilenameExtension:[NSString stringWithUTF8String:ext]];
			}
			if (!type) type = UTTypeData;
			NSImage *image = [[NSWorkspace sharedWorkspace] iconForContentType:type];
			if (!image) return 0;
			NSBitmapImageRep *rep = [[NSBitmapImageRep alloc]
				initWithBitmapDataPlanes:NULL pixelsWide:size pixelsHigh:size
				bitsPerSample:8 samplesPerPixel:4 hasAlpha:YES isPlanar:NO
				colorSpaceName:NSDeviceRGBColorSpace bytesPerRow:0 bitsPerPixel:0];
			NSGraphicsContext *context = [NSGraphicsContext graphicsContextWithBitmapImageRep:rep];
			if (!context) return 0;
			[NSGraphicsContext saveGraphicsState];
			[NSGraphicsContext setCurrentContext:context];
			context.imageInterpolation = NSImageInterpolationHigh;
			[image drawInRect:NSMakeRect(0, 0, size, size) fromRect:NSZeroRect
				operation:NSCompositingOperationCopy fraction:1];
			[NSGraphicsContext restoreGraphicsState];
			NSData *png = [rep representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
			if (!png.length) return 0;
			*out = malloc(png.length);
			memcpy(*out, png.bytes, png.length);
			*len = (int)png.length;
			return 1;
		} @catch (NSException *e) {
			return 0;
		}
	}
}

static int reveal(char **paths, int n) {
	@autoreleasepool {
		@try {
			[[NSWorkspace sharedWorkspace] activateFileViewerSelectingURLs:fileURLs(paths, n)];
			return 1;
		} @catch (NSException *e) {
			return 0;
		}
	}
}

static int openFiles(char **paths, int n) {
	@autoreleasepool {
		@try {
			int ok = 1;
			for (NSURL *url in fileURLs(paths, n)) {
				if (![[NSWorkspace sharedWorkspace] openURL:url]) ok = 0;
			}
			return ok;
		} @catch (NSException *e) {
			return 0;
		}
	}
}

// appsFor lists the apps that open a file, one path a line, the usual one
// first. The caller frees the result.
static char *appsFor(const char *path) {
	@autoreleasepool {
		@try {
			NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path]];
			NSWorkspace *workspace = [NSWorkspace sharedWorkspace];
			NSMutableArray<NSString *> *out = [NSMutableArray array];
			NSURL *usual = [workspace URLForApplicationToOpenURL:url];
			if (usual.path) [out addObject:usual.path];
			for (NSURL *app in [workspace URLsForApplicationsToOpenURL:url]) {
				if (app.path && ![out containsObject:app.path]) [out addObject:app.path];
			}
			return strdup([[out componentsJoinedByString:@"\n"] UTF8String]);
		} @catch (NSException *e) {
			return strdup("");
		}
	}
}

static int openWith(const char *app, char **paths, int n) {
	@autoreleasepool {
		@try {
			[[NSWorkspace sharedWorkspace] openURLs:fileURLs(paths, n)
				withApplicationAtURL:[NSURL fileURLWithPath:[NSString stringWithUTF8String:app]]
				configuration:[NSWorkspaceOpenConfiguration configuration]
				completionHandler:nil];
			return 1;
		} @catch (NSException *e) {
			return 0;
		}
	}
}

// showInfo opens Finder's Get Info windows, through the service Finder
// offers for it: unlike scripting Finder, that needs no permission.
static int showInfo(char **paths, int n) {
	@autoreleasepool {
		@try {
			NSMutableArray<NSString *> *names = [NSMutableArray arrayWithCapacity:n];
			for (int i = 0; i < n; i++) [names addObject:[NSString stringWithUTF8String:paths[i]]];
			NSPasteboard *board = [NSPasteboard pasteboardWithUniqueName];
			[board declareTypes:@[NSFilenamesPboardType] owner:nil];
			[board setPropertyList:names forType:NSFilenamesPboardType];
			BOOL ok = NSPerformService(@"Finder/Show Info", board);
			[board releaseGlobally];
			if (ok) {
				NSRunningApplication *finder =
					[NSRunningApplication runningApplicationsWithBundleIdentifier:@"com.apple.finder"].firstObject;
				[finder activateWithOptions:0];
			}
			return ok;
		} @catch (NSException *e) {
			return 0;
		}
	}
}

static int copyFiles(char **paths, int n) {
	@autoreleasepool {
		@try {
			NSPasteboard *board = [NSPasteboard generalPasteboard];
			[board clearContents];
			return [board writeObjects:fileURLs(paths, n)];
		} @catch (NSException *e) {
			return 0;
		}
	}
}
*/
import "C"

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unsafe"
)

// cPaths hands paths to C. The caller calls the returned function when done.
func cPaths(paths []string) (**C.char, C.int, func()) {
	size := C.size_t(len(paths)) * C.size_t(unsafe.Sizeof((*C.char)(nil)))
	list := (**C.char)(C.malloc(size))
	items := unsafe.Slice(list, len(paths))
	for i, path := range paths {
		items[i] = C.CString(path)
	}
	return list, C.int(len(paths)), func() {
		for _, item := range items {
			C.free(unsafe.Pointer(item))
		}
		C.free(unsafe.Pointer(list))
	}
}

func call(paths []string, what string, fn func(**C.char, C.int) C.int) error {
	if err := none(paths); err != nil {
		return err
	}
	list, n, free := cPaths(paths)
	defer free()
	if fn(list, n) == 0 {
		return errors.New(what + " did not work")
	}
	return nil
}

// Icon returns the system's icon for a kind of file, as a PNG of size by
// size pixels: a folder, or a file with the extension ext (no dot; empty
// for a file of no known kind).
//
// It needs the window server: where there is none (a sandbox, a bare build
// machine) AppKit ends the process instead of reporting an error.
func Icon(ext string, folder bool, size int) ([]byte, error) {
	cExt := C.CString(ext)
	defer C.free(unsafe.Pointer(cExt))
	var data unsafe.Pointer
	var length C.int
	isFolder := C.int(0)
	if folder {
		isFolder = 1
	}
	if C.fileIcon(cExt, isFolder, C.int(size), &data, &length) == 0 {
		return nil, errors.New("the system gave no icon")
	}
	defer C.free(data)
	return C.GoBytes(data, length), nil
}

// Reveal shows the items in Finder, selected.
func Reveal(paths []string) error {
	return call(paths, "showing the items in Finder", func(list **C.char, n C.int) C.int { return C.reveal(list, n) })
}

// Open opens the items as a double click in Finder would.
func Open(paths []string) error {
	return call(paths, "opening the items", func(list **C.char, n C.int) C.int { return C.openFiles(list, n) })
}

// Apps lists the apps that can open a file: the usual one first, the
// others by name.
func Apps(path string) []App {
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	found := C.appsFor(cPath)
	defer C.free(unsafe.Pointer(found))
	var out []App
	for _, app := range strings.Split(C.GoString(found), "\n") {
		if app != "" {
			out = append(out, App{Name: strings.TrimSuffix(filepath.Base(app), ".app"), Path: app})
		}
	}
	if len(out) > 1 {
		rest := out[1:]
		sort.SliceStable(rest, func(i, j int) bool { return strings.ToLower(rest[i].Name) < strings.ToLower(rest[j].Name) })
	}
	return out
}

// OpenWith opens the items with an app, given by the path of its bundle.
func OpenWith(app string, paths []string) error {
	if _, err := os.Stat(app); err != nil {
		return err
	}
	cApp := C.CString(app)
	defer C.free(unsafe.Pointer(cApp))
	return call(paths, "opening the items", func(list **C.char, n C.int) C.int { return C.openWith(cApp, list, n) })
}

// ChooseApp lets the user pick an app to open a file with. macOS has no
// such dialog; Apps lists the choices.
func ChooseApp(path string) error { return ErrUnsupported }

var (
	lookMu sync.Mutex
	look   *exec.Cmd
)

// QuickLook previews the items in a Quick Look window. A window opened
// before is closed.
func QuickLook(paths []string) error {
	if err := none(paths); err != nil {
		return err
	}
	lookMu.Lock()
	defer lookMu.Unlock()
	if look != nil && look.Process != nil {
		_ = look.Process.Kill()
	}
	cmd := exec.Command("/usr/bin/qlmanage", append([]string{"-p"}, paths...)...)
	if err := cmd.Start(); err != nil {
		return err
	}
	look = cmd
	go func() { _ = cmd.Wait() }()
	return nil
}

// Info opens Finder's Get Info window for each item.
func Info(paths []string) error {
	err := call(paths, "Get Info", func(list **C.char, n C.int) C.int { return C.showInfo(list, n) })
	if err == nil || len(paths) == 0 {
		return err
	}
	// Finder's service can be switched off in System Settings. A script
	// reaches Finder too, once the user has allowed this app to control it.
	// The paths travel as arguments, so nothing in a name is read as script.
	script := []string{
		"on run argv",
		"set found to {}",
		"repeat with p in argv",
		"set end of found to (POSIX file (contents of p)) as alias",
		"end repeat",
		`tell application "Finder"`,
		"activate",
		"repeat with f in found",
		"open information window of f",
		"end repeat",
		"end tell",
		"end run",
	}
	var args []string
	for _, line := range script {
		args = append(args, "-e", line)
	}
	if out, err := exec.Command("/usr/bin/osascript", append(args, paths...)...).CombinedOutput(); err != nil {
		return errors.New("Finder did not open Get Info: " + strings.TrimSpace(string(out)))
	}
	return nil
}

// CopyFiles puts the files on the clipboard, to paste in Finder. Finder
// has no cut: it moves on paste instead.
func CopyFiles(paths []string, cut bool) error {
	if cut {
		return ErrUnsupported
	}
	return call(paths, "copying the items", func(list **C.char, n C.int) C.int { return C.copyFiles(list, n) })
}
