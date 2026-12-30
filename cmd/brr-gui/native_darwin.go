//go:build darwin

package main

// What the check needs from AppKit to use the hidden window as a person
// does: mouse and key events handed straight to the web view, the menus the
// shell opens caught before they are drawn, and a picture of the web view.
// Only --check calls any of it. See check_native.go.

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa -framework WebKit
#import <Cocoa/Cocoa.h>
#import <WebKit/WebKit.h>
#import <objc/runtime.h>
#include <stdlib.h>

static WKWebView *webViewOf(void *window) {
	return [(__bridge NSWindow *)window valueForKey:@"webView"];
}

// engine names the web view's engine and the system. The caller frees it.
static char *engine(void) {
	NSBundle *kit = [NSBundle bundleForClass:[WKWebView class]];
	NSString *said = [NSString stringWithFormat:@"WebKit %@ of %@, macOS %@", [kit objectForInfoDictionaryKey:@"CFBundleVersion"],
		kit.bundlePath, [NSProcessInfo processInfo].operatingSystemVersionString];
	return strdup(said.UTF8String);
}

// ---- menus that are built and used, but never drawn ----

static NSMutableArray<NSString *> *seenMenus;
static NSString *choice;

// menuOutline lists what a person sees in the menu. Hidden entries are left
// out: AppKit adds some to the Edit menu that only carry another shortcut.
static NSString *menuOutline(NSMenu *menu) {
	NSMutableArray *parts = [NSMutableArray array];
	for (NSMenuItem *item in menu.itemArray) {
		if (item.isHidden) continue;
		if (item.isSeparatorItem) { [parts addObject:@"-"]; continue; }
		NSString *title = item.title;
		if (item.hasSubmenu) title = [NSString stringWithFormat:@"%@ > [%@]", title, menuOutline(item.submenu)];
		[parts addObject:title];
	}
	return [parts componentsJoinedByString:@" | "];
}

// choose does what a click on the entry does: it sends the entry's action.
static BOOL choose(NSMenu *menu, NSString *title) {
	for (NSInteger i = 0; i < menu.numberOfItems; i++) {
		NSMenuItem *item = [menu itemAtIndex:i];
		if (item.isHidden) continue; // nobody can click it
		if (item.hasSubmenu) {
			if (choose(item.submenu, title)) return YES;
		} else if ([item.title isEqualToString:title]) {
			[menu performActionForItemAtIndex:i];
			return YES;
		}
	}
	return NO;
}

// Each menu is one line: where it opened, a tab, what it holds.
static BOOL notePopUp(NSMenu *self, SEL _cmd, NSMenuItem *item, NSPoint location, NSView *view) {
	[seenMenus addObject:[NSString stringWithFormat:@"%.0f,%.0f\t%@", location.x, location.y, menuOutline(self)]];
	if (choice) choose(self, choice);
	return YES;
}

// The web view's own menu: the page should have kept it away.
static void noteContextPopUp(id self, SEL _cmd, NSMenu *menu, NSEvent *event, NSView *view) {
	[seenMenus addObject:[@"own\t" stringByAppendingString:menuOutline(menu)]];
}

// hideMenus replaces the two AppKit calls that put a menu on the screen.
static void hideMenus(void) {
	seenMenus = [NSMutableArray array];
	method_setImplementation(class_getInstanceMethod([NSMenu class], @selector(popUpMenuPositioningItem:atLocation:inView:)), (IMP)notePopUp);
	method_setImplementation(class_getClassMethod([NSMenu class], @selector(popUpContextMenu:withEvent:forView:)), (IMP)noteContextPopUp);
}

static void setChoice(const char *title) { choice = title[0] ? [NSString stringWithUTF8String:title] : nil; }

static char *menusSeen(void) {
	NSString *all = [seenMenus componentsJoinedByString:@"\n"];
	[seenMenus removeAllObjects];
	return strdup(all.UTF8String ?: "");
}

static char *menuBar(void) { return strdup(menuOutline([NSApp mainMenu]).UTF8String ?: ""); }

// The entries of a menu that carry a mark, such as the mode on show.
static void marked(NSMenu *menu, NSMutableArray *into) {
	for (NSMenuItem *item in menu.itemArray) {
		if (item.isHidden) continue;
		if (item.hasSubmenu) marked(item.submenu, into);
		else if (item.state == NSControlStateValueOn) [into addObject:item.title];
	}
}

static char *menuMarks(void) {
	NSMutableArray *titles = [NSMutableArray array];
	marked([NSApp mainMenu], titles);
	return strdup([titles componentsJoinedByString:@" | "].UTF8String ?: "");
}

static int chooseInMenuBar(const char *title) { return choose([NSApp mainMenu], [NSString stringWithUTF8String:title]); }

// keysOf lists the entries of a menu that show a key, one a line, as
// "Rename=cmd+return": what a person reads next to the entry.
static void keysOf(NSMenu *menu, NSMutableArray *out) {
	for (NSMenuItem *item in menu.itemArray) {
		if (item.isHidden) continue;
		if (item.hasSubmenu) { keysOf(item.submenu, out); continue; }
		NSString *key = item.keyEquivalent;
		if (key.length == 0) continue;
		NSEventModifierFlags held = item.keyEquivalentModifierMask;
		unichar c = [key characterAtIndex:0];
		// A capital letter is the letter with Shift.
		BOOL shift = (held & NSEventModifierFlagShift) || (![key isEqualToString:key.lowercaseString]);
		NSString *name = c == '\r' ? @"return" : c == 0x1b ? @"escape" : c == 0x08 || c == 0x7f ? @"delete" : key.lowercaseString;
		[out addObject:[NSString stringWithFormat:@"%@=%@%@%@%@%@", item.title,
			(held & NSEventModifierFlagControl) ? @"ctrl+" : @"", (held & NSEventModifierFlagOption) ? @"option+" : @"",
			shift ? @"shift+" : @"", (held & NSEventModifierFlagCommand) ? @"cmd+" : @"", name]];
	}
}

static char *menuKeys(void) {
	NSMutableArray *out = [NSMutableArray array];
	keysOf([NSApp mainMenu], out);
	return strdup([out componentsJoinedByString:@"\n"].UTF8String ?: "");
}

// ---- input ----

// mouse hands the web view a mouse event at a point of the page, and says
// whether it did. The web view reads which buttons are down from the real
// mouse: with one of them down it takes the release of ours as a move, keeps
// our button as held, and the next press starts nothing. So a release
// waits, unless forced, while the person at this machine holds a button.
static int mouse(void *window, int type, double x, double y, unsigned long flags, int clicks, int force) {
	NSWindow *w = (__bridge NSWindow *)window;
	WKWebView *view = webViewOf(window);
	NSPoint inView = view.isFlipped ? NSMakePoint(x, y) : NSMakePoint(x, view.bounds.size.height - y);
	BOOL up = type == NSEventTypeLeftMouseUp || type == NSEventTypeRightMouseUp;
	if (up && !force && [NSEvent pressedMouseButtons] != 0) return 0;
	NSEvent *e = [NSEvent mouseEventWithType:(NSEventType)type location:[view convertPoint:inView toView:nil]
		modifierFlags:flags timestamp:[NSProcessInfo processInfo].systemUptime windowNumber:w.windowNumber
		context:nil eventNumber:0 clickCount:clicks pressure:up ? 0 : 1];
	switch (type) {
	case NSEventTypeLeftMouseDown: [w makeFirstResponder:view]; [view mouseDown:e]; break;
	case NSEventTypeLeftMouseUp: [view mouseUp:e]; break;
	case NSEventTypeRightMouseDown: [w makeFirstResponder:view]; [view rightMouseDown:e]; break;
	case NSEventTypeRightMouseUp: [view rightMouseUp:e]; break;
	case NSEventTypeLeftMouseDragged: [view mouseDragged:e]; break;
	default: [view mouseMoved:e];
	}
	return 1;
}

// key hands a key press to the web view, by the route AppKit takes: with
// Command held, first as a shortcut of the view, then of the menu bar.
// It returns who took it: 1 the web view as a shortcut, 2 the menu bar,
// 3 the web view as a key.
static int key(void *window, const char *chars, unsigned short code, unsigned long flags) {
	NSWindow *w = (__bridge NSWindow *)window;
	WKWebView *view = webViewOf(window);
	NSString *text = [NSString stringWithUTF8String:chars];
	NSEvent *(^event)(NSEventType) = ^(NSEventType type) {
		return [NSEvent keyEventWithType:type location:NSZeroPoint modifierFlags:flags
			timestamp:[NSProcessInfo processInfo].systemUptime windowNumber:w.windowNumber context:nil
			characters:text charactersIgnoringModifiers:text isARepeat:NO keyCode:code];
	};
	int who = 0;
	if (flags & NSEventModifierFlagCommand) {
		if ([view performKeyEquivalent:event(NSEventTypeKeyDown)]) who = 1;
		else if ([[NSApp mainMenu] performKeyEquivalent:event(NSEventTypeKeyDown)]) who = 2;
	}
	if (!who) { [view keyDown:event(NSEventTypeKeyDown)]; who = 3; }
	[view keyUp:event(NSEventTypeKeyUp)];
	return who;
}

// state: 1 the application is in front, 2 the window shows, 4 the window has the keyboard.
static int state(void *window) {
	NSWindow *w = (__bridge NSWindow *)window;
	return (NSApp.isActive ? 1 : 0) | (w.isVisible ? 2 : 0) | (w.isKeyWindow ? 4 : 0);
}

// snapshot writes a picture of the web view to a PNG file, or why not to file.err.
static void snapshot(void *window, const char *path) {
	WKWebView *view = webViewOf(window);
	NSString *file = [NSString stringWithUTF8String:path];
	[view takeSnapshotWithConfiguration:nil completionHandler:^(NSImage *image, NSError *error) {
		NSData *png = nil;
		if (image) {
			CGImageRef pixels = [image CGImageForProposedRect:NULL context:nil hints:nil];
			if (pixels) png = [[[NSBitmapImageRep alloc] initWithCGImage:pixels] representationUsingType:NSBitmapImageFileTypePNG properties:@{}];
		}
		if (png) [png writeToFile:file atomically:YES];
		else [[(error.localizedDescription ?: @"no picture") dataUsingEncoding:NSUTF8StringEncoding] writeToFile:[file stringByAppendingString:@".err"] atomically:YES];
	}];
}
*/
import "C"

import (
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// nativeInput says that this system's check can use the window itself.
const nativeInput = true

// nativeMouse hands the web view one mouse event at a point of the page.
// kind and flags are AppKit's numbers: see check_native.go.
// A release waits while a button of the real mouse is down, for as long
// as a person may hold one, and is then sent all the same.
func nativeMouse(w *application.WebviewWindow, kind int, at point, flags uint, clicks int) {
	send := func(force int) (sent bool) {
		application.InvokeSync(func() {
			sent = C.mouse(w.NativeWindow(), C.int(kind), C.double(at[0]), C.double(at[1]), C.ulong(flags), C.int(clicks), C.int(force)) != 0
		})
		return sent
	}
	if send(0) {
		return
	}
	mouseWaits.Add(1)
	for deadline := time.Now().Add(15 * time.Second); !send(0); time.Sleep(20 * time.Millisecond) {
		if time.Now().After(deadline) {
			send(1)
			return
		}
	}
}

// mouseWaits counts the releases that waited for the real mouse.
var mouseWaits atomic.Int32

func nativeWaits() int { return int(mouseWaits.Load()) }

// nativeKey presses and releases a key. It returns who took it: see keyTakers.
func nativeKey(w *application.WebviewWindow, chars string, code uint16, flags uint) int {
	text := C.CString(chars)
	defer C.free(unsafe.Pointer(text))
	var who C.int
	application.InvokeSync(func() { who = C.key(w.NativeWindow(), text, C.ushort(code), C.ulong(flags)) })
	return int(who)
}

// hideMenus keeps every menu the application opens from now on off the
// screen: it is noted, and the entry named with chooseNext is chosen.
func hideMenus() { application.InvokeSync(func() { C.hideMenus() }) }

// chooseNext names the entry to choose in the menus that open next; "" for none.
func chooseNext(title string) {
	text := C.CString(title)
	defer C.free(unsafe.Pointer(text))
	application.InvokeSync(func() { C.setChoice(text) })
}

// menusSeen returns the menus opened since the last call.
func menusSeen() (seen []shownMenu) {
	var all *C.char
	application.InvokeSync(func() { all = C.menusSeen() })
	defer C.free(unsafe.Pointer(all))
	for _, line := range strings.Split(C.GoString(all), "\n") {
		if where, outline, ok := strings.Cut(line, "\t"); ok {
			seen = append(seen, shownMenu{where: where, outline: outline})
		}
	}
	return seen
}

// menuBar returns the outline of the menu bar.
func menuBar() string {
	var bar *C.char
	application.InvokeSync(func() { bar = C.menuBar() })
	defer C.free(unsafe.Pointer(bar))
	return C.GoString(bar)
}

// menuMarks returns the entries of the menu bar that carry a mark.
func menuMarks() string {
	var marks *C.char
	application.InvokeSync(func() { marks = C.menuMarks() })
	defer C.free(unsafe.Pointer(marks))
	return C.GoString(marks)
}

// menuKeys returns the key that each entry of the menu bar shows, by the
// entry's title: "cmd+a". An entry without a key is left out.
func menuKeys() map[string]string {
	var all *C.char
	application.InvokeSync(func() { all = C.menuKeys() })
	defer C.free(unsafe.Pointer(all))
	keys := map[string]string{}
	for _, line := range strings.Split(C.GoString(all), "\n") {
		if title, key, ok := strings.Cut(line, "="); ok {
			keys[title] = key
		}
	}
	return keys
}

// chooseInMenuBar chooses an entry of the menu bar by its title.
func chooseInMenuBar(title string) bool {
	text := C.CString(title)
	defer C.free(unsafe.Pointer(text))
	var found C.int
	application.InvokeSync(func() { found = C.chooseInMenuBar(text) })
	return found != 0
}

// windowState returns what a person would notice: 1 the application came
// to the front, 2 the window shows, 4 the window took the keyboard.
func windowState(w *application.WebviewWindow) int {
	var bits C.int
	application.InvokeSync(func() { bits = C.state(w.NativeWindow()) })
	return int(bits)
}

// webEngine names the web view's engine and the system it runs on: what a
// step that fails on one machine only is read against.
func webEngine() string {
	said := C.engine()
	defer C.free(unsafe.Pointer(said))
	return C.GoString(said)
}

// snapshot asks for a picture of the web view. The file, or file.err with
// the reason, appears a moment later.
func snapshot(w *application.WebviewWindow, path string) {
	file := C.CString(path)
	defer C.free(unsafe.Pointer(file))
	application.InvokeSync(func() { C.snapshot(w.NativeWindow(), file) })
}
