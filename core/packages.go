package core

import (
	"path/filepath"
	"runtime"
	"strings"
)

// packagesAreItems is true where some folders stand for one thing: on
// macOS an application or a photo library is a folder that the Finder
// shows as a file. Renaming what is inside breaks it, so a search of
// subfolders stays out. Tests change it.
var packagesAreItems = runtime.GOOS == "darwin"

// packageExtensions lists the endings of macOS packages, in lower case.
// The system knows a package by a flag or by the program that declares
// its type; reading either for every folder would slow a scan, and the
// ending says the same for the kinds people have.
var packageExtensions = func() map[string]bool {
	m := map[string]bool{}
	for _, ext := range strings.Fields(`
		.app .appex .bundle .framework .plugin .kext .xpc .component
		.prefpane .saver .qlgenerator .mdimporter .wdgt .workflow
		.photoslibrary .photolibrary .aplibrary .migratedphotolibrary .migratedaplibrary
		.fcpbundle .fcpxmld .imovielibrary .theater .tvlibrary .musiclibrary
		.logicx .band
		.xcodeproj .xcworkspace .xcarchive .xcdatamodeld .xcdatamodel .xcappdata
		.playground .dsym .docset .scptd
		.rtfd .pages .numbers .key .textbundle .scriv
		.pkg .mpkg .sparsebundle .download .nib .lrdata
		.vmwarevm .pvm .utm`) {
		m[ext] = true
	}
	return m
}()

// isPackage reports whether a folder with this name is a macOS package,
// to be offered as one item and not searched. It goes by the name alone.
func isPackage(name string) bool {
	return packagesAreItems && packageExtensions[strings.ToLower(filepath.Ext(name))]
}
