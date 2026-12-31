// The Objective-C side of service_darwin.go: the object that answers the
// app's service. It is a file of its own because a Go file that hands a
// function to C, as service_darwin.go does, may only declare C in itself.

#import <Cocoa/Cocoa.h>
#import <objc/message.h>
#include "_cgo_export.h"

@interface BrrService : NSObject
@end

@implementation BrrService
// The message is launch.FinderMessage: the bundle's Info.plist names it, and
// AppKit calls the method of that name with the items on a pasteboard.
- (void)renameWithBrr:(NSPasteboard *)pasteboard userData:(NSString *)userData error:(NSString **)error {
	NSArray<NSURL *> *items = [pasteboard readObjectsForClasses:@[[NSURL class]]
		options:@{NSPasteboardURLReadingFileURLsOnlyKey: @YES}];
	NSString *path = items.count > 0 ? items[0].path : nil;
	if (!path) {
		// The older form of the same: a list of paths.
		id names = [pasteboard propertyListForType:@"NSFilenamesPboardType"];
		if ([names isKindOfClass:[NSArray class]] && [names count] > 0 && [names[0] isKindOfClass:[NSString class]]) path = names[0];
	}
	if (path) serviceAsked((char *)path.fileSystemRepresentation);
}
@end

static BrrService *service;

// ownArguments keeps AppKit from reading the program's command line. AppKit
// takes what a program was started with for files to open, and hands them
// to the app: the folder of --shots then came to the window as the folder
// to show. The program reads its own command line (given, in arrive.go).
// The answer holds for this run alone: nothing is written to the user's
// preferences. It has to be given before the app runs.
void ownArguments(void) {
	[[NSUserDefaults standardUserDefaults] registerDefaults:@{@"NSTreatUnknownArgumentsAsOpen": @"NO"}];
}

void provideService(void) {
	service = [BrrService new];
	[NSApp setServicesProvider:service];
}

// askService does what choosing the entry in Finder does: it sends the
// provider the message, found by its name, with an item on a pasteboard.
// It returns 0 if the app answers no such message.
int askService(const char *message, const char *path) {
	SEL selector = NSSelectorFromString([NSString stringWithFormat:@"%s:userData:error:", message]);
	id provider = [NSApp servicesProvider];
	if (![provider respondsToSelector:selector]) return 0;
	NSPasteboard *board = [NSPasteboard pasteboardWithUniqueName];
	[board writeObjects:@[[NSURL fileURLWithPath:[NSString stringWithUTF8String:path]]]];
	NSString *error = nil;
	void (*send)(id, SEL, NSPasteboard *, NSString *, NSString **) = (void *)objc_msgSend;
	send(provider, selector, board, @"", &error);
	[board releaseGlobally];
	return 1;
}

// openWith does what macOS does when it hands the app something to open, as
// `open -a` makes it do: it tells the app's delegate. It returns 0 if the
// delegate takes no such thing.
int openWith(const char *path) {
	id<NSApplicationDelegate> delegate = [NSApp delegate];
	if (![delegate respondsToSelector:@selector(application:openFile:)]) return 0;
	return [delegate application:NSApp openFile:[NSString stringWithUTF8String:path]] ? 1 : 0;
}
