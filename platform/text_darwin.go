//go:build darwin

package platform

/*
#cgo CFLAGS: -x objective-c -fobjc-arc
#cgo LDFLAGS: -framework Foundation -framework CoreGraphics -framework ImageIO -framework Vision

#import <Foundation/Foundation.h>
#import <ImageIO/ImageIO.h>
#import <Vision/Vision.h>
#include <math.h>
#include <stdlib.h>
#include <string.h>

// readText reads the text in n parts of a picture with Vision, the
// system's reader of text in pictures. A part is four numbers: its left,
// its top, its width and its height, as parts of the picture counted from
// the top left corner. well asks for Vision's accurate reading, which is
// slower and takes a long time to start; without it the fast one reads.
//
// The answer is JSON: the size of the picture and, for each part, its
// lines with their places in the whole picture. When it is NULL, *failure
// says why. The caller frees both.
static char *readText(const char *path, const double *parts, int n, int well, char **failure) {
	@autoreleasepool {
		@try {
			NSURL *url = [NSURL fileURLWithPath:[NSString stringWithUTF8String:path]];
			CGImageSourceRef source = CGImageSourceCreateWithURL((__bridge CFURLRef)url, NULL);
			if (!source) {
				*failure = strdup("the file is not a picture");
				return NULL;
			}
			CGImageRef image = CGImageSourceCreateImageAtIndex(source, 0, NULL);
			NSDictionary *about = CFBridgingRelease(CGImageSourceCopyPropertiesAtIndex(source, 0, NULL));
			CFRelease(source);
			if (!image) {
				*failure = strdup("the picture cannot be opened");
				return NULL;
			}
			// A picture may be stored on its side and say so: it is read
			// the way it is meant to be seen.
			int turned = [about[(__bridge NSString *)kCGImagePropertyOrientation] intValue];
			if (turned < 1 || turned > 8) turned = 1;
			size_t width = CGImageGetWidth(image), height = CGImageGetHeight(image);
			if (turned >= 5) {
				size_t side = width;
				width = height;
				height = side;
			}
			NSMutableArray<VNRecognizeTextRequest *> *requests = [NSMutableArray arrayWithCapacity:n];
			for (int i = 0; i < n; i++) {
				const double *part = parts + 4 * i;
				VNRecognizeTextRequest *request = [[VNRecognizeTextRequest alloc] init];
				request.recognitionLevel = well ? VNRequestTextRecognitionLevelAccurate : VNRequestTextRecognitionLevelFast;
				// A page number is no word: nothing is to be made a word of.
				request.usesLanguageCorrection = NO;
				// Vision counts from the bottom left corner.
				request.regionOfInterest = CGRectMake(part[0], fmax(0, 1 - part[1] - part[3]), part[2], part[3]);
				[requests addObject:request];
			}
			VNImageRequestHandler *handler = [[VNImageRequestHandler alloc] initWithCGImage:image
				orientation:(CGImagePropertyOrientation)turned options:@{}];
			NSError *error = nil;
			BOOL done = [handler performRequests:requests error:&error];
			CGImageRelease(image);
			if (!done) {
				*failure = strdup((error.localizedDescription ?: @"Vision gave no reason").UTF8String);
				return NULL;
			}
			NSMutableArray *read = [NSMutableArray arrayWithCapacity:n];
			for (int i = 0; i < n; i++) {
				const double *part = parts + 4 * i;
				NSMutableArray *lines = [NSMutableArray array];
				for (VNRecognizedTextObservation *seen in requests[i].results) {
					VNRecognizedText *best = [seen topCandidates:1].firstObject;
					if (!best) continue;
					// The box is a part of the part, from its bottom left corner.
					CGRect box = seen.boundingBox;
					[lines addObject:@{
						@"text": best.string,
						@"x": @(part[0] + box.origin.x * part[2]),
						@"y": @(part[1] + (1 - box.origin.y - box.size.height) * part[3]),
						@"w": @(box.size.width * part[2]),
						@"h": @(box.size.height * part[3]),
					}];
				}
				[read addObject:lines];
			}
			NSData *json = [NSJSONSerialization dataWithJSONObject:@{@"width": @(width), @"height": @(height), @"parts": read}
				options:0 error:&error];
			if (!json) {
				*failure = strdup((error.localizedDescription ?: @"the text cannot be written").UTF8String);
				return NULL;
			}
			char *out = malloc(json.length + 1);
			memcpy(out, json.bytes, json.length);
			out[json.length] = 0;
			return out;
		} @catch (NSException *e) {
			*failure = strdup((e.reason ?: @"the text could not be read").UTF8String);
			return NULL;
		}
	}
}
*/
import "C"

import (
	"encoding/json"
	"errors"
	"unsafe"
)

// CanReadText reports whether this system reads the text of pictures: a
// Mac does, with Vision.
func CanReadText() bool { return true }

// ReadText reads the text printed in parts of a picture file. well asks
// for the slower and better of the system's two readings: its first use
// in a run takes about half a minute, where the quick one starts at once.
func ReadText(path string, parts []Part, well bool) (Text, error) {
	if len(parts) == 0 {
		return Text{}, errors.New("no part of the picture given")
	}
	flat := make([]C.double, 0, 4*len(parts))
	for _, part := range parts {
		flat = append(flat, C.double(part.X), C.double(part.Y), C.double(part.W), C.double(part.H))
	}
	cPath := C.CString(path)
	defer C.free(unsafe.Pointer(cPath))
	level := C.int(0)
	if well {
		level = 1
	}
	var failure *C.char
	out := C.readText(cPath, &flat[0], C.int(len(parts)), level, &failure)
	if out == nil {
		defer C.free(unsafe.Pointer(failure))
		return Text{}, errors.New(C.GoString(failure))
	}
	defer C.free(unsafe.Pointer(out))
	var text Text
	if err := json.Unmarshal([]byte(C.GoString(out)), &text); err != nil {
		return Text{}, err
	}
	return text, nil
}
