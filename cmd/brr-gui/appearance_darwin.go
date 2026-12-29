//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#import <Cocoa/Cocoa.h>
#include <stdlib.h>

// setAppearance makes every window, menu and dialog of the app light or
// dark. With no name they follow the system again.
static void setAppearance(const char *name) {
	NSAppearance *appearance = nil;
	if (name[0]) appearance = [NSAppearance appearanceNamed:[NSString stringWithUTF8String:name]];
	NSApp.appearance = appearance;
}

// appearanceIsDark says how the app looks now: dark, or light.
static int appearanceIsDark(void) {
	NSAppearanceName match = [NSApp.effectiveAppearance bestMatchFromAppearancesWithNames:@[NSAppearanceNameAqua, NSAppearanceNameDarkAqua]];
	return [match isEqualToString:NSAppearanceNameDarkAqua];
}
*/
import "C"

import (
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"

	"brr/gui"
)

// setAppearance tells macOS the theme. The web view follows the app's
// appearance, as do the title bar, the menus and the dialogs.
func setAppearance(theme string) {
	name := C.CString(map[string]string{gui.ThemeLight: "NSAppearanceNameAqua", gui.ThemeDark: "NSAppearanceNameDarkAqua"}[theme])
	defer C.free(unsafe.Pointer(name))
	application.InvokeSync(func() { C.setAppearance(name) })
}

// appearanceIsDark reports whether the app looks dark now. The check asks.
func appearanceIsDark() (dark bool) {
	application.InvokeSync(func() { dark = C.appearanceIsDark() != 0 })
	return dark
}
