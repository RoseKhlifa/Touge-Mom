// The macOS window's native parts: menus, so that copy and paste shortcuts
// reach the page; a question before quitting stops answer jobs; a window
// that fits the screen; and error alerts.

#import <Cocoa/Cocoa.h>
#import <objc/runtime.h>
#include <math.h>
#include "_cgo_export.h"

static NSString *tmString(const char *text) { return [NSString stringWithUTF8String:text] ?: @""; }

// Quitting stops answer jobs, so while any are in flight the student confirms.
static BOOL tmMayQuit(void) {
	if (!tmClientBusy()) {
		return YES;
	}
	NSAlert *alert = [[NSAlert alloc] init];
	alert.alertStyle = NSAlertStyleWarning;
	alert.messageText = @"还有作业正在做";
	alert.informativeText = @"退出后这些作业会停止，已经完成的关卡不受影响。";
	[alert addButtonWithTitle:@"继续做"];
	[alert addButtonWithTitle:@"退出"];
	return [alert runModal] == NSAlertSecondButtonReturn;
}

static BOOL tmWindowShouldClose(id self, SEL cmd, id sender) { return tmMayQuit(); }

static NSApplicationTerminateReply tmApplicationShouldTerminate(id self, SEL cmd, id sender) {
	return tmMayQuit() ? NSTerminateNow : NSTerminateCancel;
}

// tmTeach adds a delegate method to the class of webview's own delegate.
static void tmTeach(id delegate, Protocol *protocol, SEL selector, IMP implementation) {
	struct objc_method_description description = protocol_getMethodDescription(protocol, selector, NO, YES);
	if (delegate != nil && description.types != NULL) {
		class_addMethod([delegate class], selector, implementation, description.types);
	}
}

static void tmAddItem(NSMenu *menu, NSString *title, SEL action, NSString *key, id target) {
	NSMenuItem *item = [menu addItemWithTitle:title action:action keyEquivalent:key];
	item.target = target;
}

static NSMenu *tmSubmenu(NSMenu *bar, NSString *title) {
	NSMenuItem *item = [bar addItemWithTitle:title action:nil keyEquivalent:@""];
	NSMenu *menu = [[NSMenu alloc] initWithTitle:title];
	item.submenu = menu;
	return menu;
}

void tmPrepareWindow(void *handle, int width, int height) {
	NSWindow *window = (__bridge NSWindow *)handle;
	NSApplication *app = [NSApplication sharedApplication];

	// AppKit caches which methods a delegate implements when it is set, so
	// each delegate is set again after it learns the new method.
	id windowDelegate = window.delegate;
	tmTeach(windowDelegate, @protocol(NSWindowDelegate), @selector(windowShouldClose:), (IMP)tmWindowShouldClose);
	window.delegate = nil;
	window.delegate = windowDelegate;
	id appDelegate = app.delegate;
	tmTeach(appDelegate, @protocol(NSApplicationDelegate), @selector(applicationShouldTerminate:), (IMP)tmApplicationShouldTerminate);
	app.delegate = nil;
	app.delegate = appDelegate;

	// WKWebView receives Command-C, Command-V and the other editing keys only
	// through menu items. Quit closes the window, which asks first and then
	// lets the program shut the service down in order.
	[NSWindow setAllowsAutomaticWindowTabbing:NO];
	NSMenu *bar = [[NSMenu alloc] init];
	NSMenu *appMenu = tmSubmenu(bar, @"头歌妈妈");
	tmAddItem(appMenu, @"隐藏头歌妈妈", @selector(hide:), @"h", nil);
	[appMenu addItem:[NSMenuItem separatorItem]];
	tmAddItem(appMenu, @"退出头歌妈妈", @selector(performClose:), @"q", window);
	NSMenu *editMenu = tmSubmenu(bar, @"编辑");
	tmAddItem(editMenu, @"撤销", @selector(undo:), @"z", nil);
	tmAddItem(editMenu, @"重做", @selector(redo:), @"Z", nil);
	[editMenu addItem:[NSMenuItem separatorItem]];
	tmAddItem(editMenu, @"剪切", @selector(cut:), @"x", nil);
	tmAddItem(editMenu, @"拷贝", @selector(copy:), @"c", nil);
	tmAddItem(editMenu, @"粘贴", @selector(paste:), @"v", nil);
	tmAddItem(editMenu, @"全选", @selector(selectAll:), @"a", nil);
	NSMenu *windowMenu = tmSubmenu(bar, @"窗口");
	tmAddItem(windowMenu, @"最小化", @selector(performMiniaturize:), @"m", nil);
	tmAddItem(windowMenu, @"关闭窗口", @selector(performClose:), @"w", nil);
	app.mainMenu = bar;
	app.windowsMenu = windowMenu;

	NSScreen *screen = window.screen ?: NSScreen.mainScreen;
	if (screen != nil) {
		NSRect visible = screen.visibleFrame;
		CGFloat w = MIN((CGFloat)width, floor(visible.size.width * 0.92));
		CGFloat h = MIN((CGFloat)height, floor(visible.size.height * 0.92));
		[window setFrame:NSMakeRect(visible.origin.x, visible.origin.y, w, h) display:YES];
		[window center];
	}
}

void tmAlert(const char *title, const char *text) {
	@autoreleasepool {
		NSApplication *app = [NSApplication sharedApplication];
		if (app.activationPolicy == NSApplicationActivationPolicyProhibited) {
			[app setActivationPolicy:NSApplicationActivationPolicyRegular];
		}
#pragma clang diagnostic push
#pragma clang diagnostic ignored "-Wdeprecated-declarations"
		[app activateIgnoringOtherApps:YES];
#pragma clang diagnostic pop
		NSAlert *alert = [[NSAlert alloc] init];
		alert.alertStyle = NSAlertStyleCritical;
		alert.messageText = tmString(title);
		alert.informativeText = tmString(text);
		[alert addButtonWithTitle:@"好"];
		[alert runModal];
	}
}
