//go:build darwin

package main

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation
#import <Foundation/Foundation.h>
#include <stdlib.h>

// preferredLanguages returns the languages this user prefers, the first
// one first, as tags joined by commas: "pt-BR,en-US". The caller frees it.
static char *preferredLanguages(void) {
	@autoreleasepool {
		NSString *joined = [[NSLocale preferredLanguages] componentsJoinedByString:@","];
		return strdup(joined.UTF8String ?: "");
	}
}
*/
import "C"

import (
	"strings"
	"unsafe"
)

// systemLanguages returns the languages the system prefers, the first one
// first, as tags such as "pt-BR". A language set for this app alone in the
// system's settings comes first.
func systemLanguages() []string {
	joined := C.preferredLanguages()
	defer C.free(unsafe.Pointer(joined))
	return strings.FieldsFunc(C.GoString(joined), func(r rune) bool { return r == ',' })
}
