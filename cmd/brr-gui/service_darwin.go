//go:build darwin

package main

// The app's service: the entry that Finder shows for files and folders in
// its right-click menu and in Finder → Services. The app's Info.plist
// declares it (tools/pack), macOS finds it there, and choosing the entry
// sends the app a message with the items on a pasteboard. macOS starts the
// app first if it is not open. The Objective-C side is service_darwin.m.

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Cocoa
#include <stdlib.h>

void ownArguments(void);
void provideService(void);
int askService(const char *message, const char *path);
int openWith(const char *path);
*/
import "C"

import (
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

// served is the shell that the service's items go to.
var served *shell

// provideService tells macOS, once the app has started, that the app
// answers the service. Before that it tells AppKit that the command line
// is the program's own to read: see ownArguments in service_darwin.m.
func provideService(s *shell) {
	C.ownArguments()
	served = s
	s.app.Event.OnApplicationEvent(events.Common.ApplicationStarted, func(*application.ApplicationEvent) {
		application.InvokeAsync(func() { C.provideService() })
	})
}

// serviceAsked is called with the first of the items that the entry was
// chosen for. AppKit waits for it on the main thread, which arrive needs.
//
//export serviceAsked
func serviceAsked(path *C.char) {
	go served.arrive(C.GoString(path))
}

// askService sends the app's service an item, as Finder does, for the
// check. It reports whether the app answers a service of that message.
func askService(message, path string) bool {
	cMessage, cPath := C.CString(message), C.CString(path)
	defer C.free(unsafe.Pointer(cMessage))
	defer C.free(unsafe.Pointer(cPath))
	return application.InvokeSyncWithResult(func() bool { return C.askService(cMessage, cPath) != 0 })
}

// openWith hands the app a path as macOS does for `open -a`, for the
// check. It reports whether the app took it.
func openWith(path string) bool {
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	return application.InvokeSyncWithResult(func() bool { return C.openWith(cPath) != 0 })
}
