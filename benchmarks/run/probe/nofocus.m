// nofocus.m is compiled into frames.dylib alongside MyGo's frames.m.
// It always disables AppKit's debug menu via NSUserDefaults (avoiding passing
// "-_NS_4445425547 NO" on the command line, which MTE would treat as a file).
// When BENCH_NO_FOCUS=1 is set, it prevents the benchmarked app from activating,
// taking keyboard focus, or popping over the user's active display: on
// multi-display Macs it places the window on a non-cursor display and orders it
// visible without activating the process.

#import <AppKit/AppKit.h>
#import <objc/runtime.h>
#include <stdlib.h>
#include <string.h>

static BOOL noFocusEnabled;
static char kPlacedKey;

static IMP origSetActivationPolicy;
static IMP origActivateIgnoring;
static IMP origActivate;
static IMP origMakeKeyAndOrderFront;
static IMP origMakeKeyWindow;
static IMP origOrderFront;
static IMP origOrderFrontRegardless;

static void swizzleNF(Class c, SEL s, IMP hook, IMP *orig) {
	Method m = class_getInstanceMethod(c, s);
	if (!m) {
		return;
	}
	IMP old = method_getImplementation(m);
	if (!class_addMethod(c, s, hook, method_getTypeEncoding(m))) {
		old = method_setImplementation(m, hook);
	}
	*orig = old;
}

static void placeOnIdleScreenIfNeeded(NSWindow *win) {
	if (!win || win.level != NSNormalWindowLevel) {
		return;
	}
	if (objc_getAssociatedObject(win, &kPlacedKey)) {
		return;
	}
	objc_setAssociatedObject(win, &kPlacedKey, @YES, OBJC_ASSOCIATION_RETAIN_NONATOMIC);

	NSArray<NSScreen *> *screens = NSScreen.screens;
	if (screens.count <= 1) {
		return;
	}
	NSPoint mouse = NSEvent.mouseLocation;
	NSScreen *target = nil;
	for (NSScreen *sc in screens) {
		if (!NSPointInRect(mouse, sc.frame)) {
			target = sc;
			break;
		}
	}
	if (!target) {
		return;
	}
	NSRect vis = target.visibleFrame;
	NSRect frame = win.frame;
	if (frame.size.width > vis.size.width) {
		frame.size.width = vis.size.width;
	}
	if (frame.size.height > vis.size.height) {
		frame.size.height = vis.size.height;
	}
	frame.origin.x = vis.origin.x + (vis.size.width - frame.size.width) * 0.5;
	frame.origin.y = vis.origin.y + (vis.size.height - frame.size.height) * 0.5;
	[win setFrame:frame display:NO];
}

static BOOL hookSetActivationPolicy(id self, SEL _cmd, NSApplicationActivationPolicy policy) {
	if (noFocusEnabled && policy == NSApplicationActivationPolicyRegular) {
		policy = NSApplicationActivationPolicyAccessory;
	}
	return ((BOOL(*)(id, SEL, NSApplicationActivationPolicy))origSetActivationPolicy)(self, _cmd, policy);
}

static void hookActivateIgnoring(id self, SEL _cmd, BOOL flag) {
	if (noFocusEnabled) {
		return;
	}
	((void (*)(id, SEL, BOOL))origActivateIgnoring)(self, _cmd, flag);
}

static void hookActivate(id self, SEL _cmd) {
	if (noFocusEnabled) {
		return;
	}
	((void (*)(id, SEL))origActivate)(self, _cmd);
}

static void hookMakeKeyWindow(id self, SEL _cmd) {
	if (noFocusEnabled) {
		return;
	}
	((void (*)(id, SEL))origMakeKeyWindow)(self, _cmd);
}

static void hookMakeKeyAndOrderFront(NSWindow *self, SEL _cmd, id sender) {
	if (noFocusEnabled) {
		placeOnIdleScreenIfNeeded(self);
		((void (*)(id, SEL))origOrderFrontRegardless)(self, @selector(orderFrontRegardless));
		return;
	}
	((void (*)(id, SEL, id))origMakeKeyAndOrderFront)(self, _cmd, sender);
}

static void hookOrderFront(NSWindow *self, SEL _cmd, id sender) {
	if (noFocusEnabled) {
		placeOnIdleScreenIfNeeded(self);
		((void (*)(id, SEL))origOrderFrontRegardless)(self, @selector(orderFrontRegardless));
		return;
	}
	((void (*)(id, SEL, id))origOrderFront)(self, _cmd, sender);
}

static void hookOrderFrontRegardless(NSWindow *self, SEL _cmd) {
	if (noFocusEnabled) {
		placeOnIdleScreenIfNeeded(self);
	}
	((void (*)(id, SEL))origOrderFrontRegardless)(self, _cmd);
}

__attribute__((constructor)) static void initNoFocus(void) {
	@autoreleasepool {
		[[NSUserDefaults standardUserDefaults] setBool:NO forKey:@"_NS_4445425547"];
	}

	const char *nf = getenv("BENCH_NO_FOCUS");
	if (!nf || strcmp(nf, "1") != 0) {
		return;
	}
	noFocusEnabled = YES;

	Class appCls = [NSApplication class];
	swizzleNF(appCls, @selector(setActivationPolicy:), (IMP)hookSetActivationPolicy, &origSetActivationPolicy);
	swizzleNF(appCls, @selector(activateIgnoringOtherApps:), (IMP)hookActivateIgnoring, &origActivateIgnoring);
	if (class_getInstanceMethod(appCls, @selector(activate))) {
		swizzleNF(appCls, @selector(activate), (IMP)hookActivate, &origActivate);
	}

	Class winCls = [NSWindow class];
	swizzleNF(winCls, @selector(orderFrontRegardless), (IMP)hookOrderFrontRegardless, &origOrderFrontRegardless);
	swizzleNF(winCls, @selector(makeKeyAndOrderFront:), (IMP)hookMakeKeyAndOrderFront, &origMakeKeyAndOrderFront);
	swizzleNF(winCls, @selector(makeKeyWindow), (IMP)hookMakeKeyWindow, &origMakeKeyWindow);
	swizzleNF(winCls, @selector(orderFront:), (IMP)hookOrderFront, &origOrderFront);
}
