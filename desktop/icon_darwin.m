//go:build desktop

#import <AppKit/AppKit.h>
#import <dispatch/dispatch.h>

// Load our own bundle resource when the Dock's icon service has no cached icon.
// The queue runs on the AppKit thread after window initialization.
void tokenSaverScheduleIcon(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        NSURL *url = [NSBundle.mainBundle URLForResource:@"TokenSaver" withExtension:@"icns"];
        if (url == nil) return;
        NSImage *icon = [[NSImage alloc] initWithContentsOfURL:url];
        if (icon.isValid) [NSApp setApplicationIconImage:icon];
#if !__has_feature(objc_arc)
        [icon release];
#endif
    });
}

// A template image lets AppKit choose contrast for the menu bar and selection.
static NSImage *tokenSaverMark(void) {
    return [NSImage imageWithSize:NSMakeSize(20, 18) flipped:YES drawingHandler:^BOOL(NSRect bounds) {
        CGMutablePathRef path = CGPathCreateMutable();
        CGPathMoveToPoint(path, NULL, 1, 9);
        CGPathAddCurveToPoint(path, NULL, 10, 8, 11, 8, 13, 1);
        CGPathAddCurveToPoint(path, NULL, 15, 7, 15, 7, 19, 9);
        CGPathAddCurveToPoint(path, NULL, 15, 11, 15, 11, 13, 17);
        CGPathAddCurveToPoint(path, NULL, 11, 10, 10, 10, 1, 9);
        CGPathCloseSubpath(path);
        CGContextRef ctx = NSGraphicsContext.currentContext.CGContext;
        CGContextSetGrayFillColor(ctx, 0, 1);
        CGContextAddPath(ctx, path);
        CGContextFillPath(ctx);
        CGPathRelease(path);
        CGContextSetGrayStrokeColor(ctx, 0, 1);
        CGContextSetLineCap(ctx, kCGLineCapRound);
        CGContextSetLineWidth(ctx, 2.6);
        for (int y = 4; y <= 14; y += 10) {
            CGContextMoveToPoint(ctx, 2, y);
            CGContextAddLineToPoint(ctx, 8, y);
            CGContextStrokePath(ctx);
        }
        return YES;
    }];
}

@interface TSMenuActions : NSObject
@end

@implementation TSMenuActions
- (void)showWindow:(id)sender {
    [NSApp activateIgnoringOtherApps:YES];
    for (NSWindow *window in NSApp.windows) {
        if (!window.miniaturized && !window.canBecomeMainWindow) continue;
        if (window.miniaturized) [window deminiaturize:nil];
        [window makeKeyAndOrderFront:nil];
        break;
    }
}
- (void)quitDesktop:(id)sender {
    NSAlert *alert = [[NSAlert alloc] init];
    alert.messageText = @"Quit TokenSaver?";
    alert.informativeText = @"This closes the desktop window and removes the menu bar icon. Direct agent connections will keep running.";
    [alert addButtonWithTitle:@"Keep Running"];
    [alert addButtonWithTitle:@"Quit"];
    NSModalResponse response = [alert runModal];
#if !__has_feature(objc_arc)
    [alert release];
#endif
    if (response == NSAlertSecondButtonReturn) [NSApp terminate:nil];
}
@end

static NSStatusItem *statusItem;
static NSMenuItem *estimate;
static TSMenuActions *actions;

void tokenSaverSavings(const char *label, const char *compact) {
    @autoreleasepool {
        NSString *detail = [NSString stringWithUTF8String:label];
        NSString *count = [NSString stringWithUTF8String:compact];
        dispatch_async(dispatch_get_main_queue(), ^{
            if (!statusItem) {
                actions = [[TSMenuActions alloc] init];
                statusItem = [NSStatusBar.systemStatusBar statusItemWithLength:NSVariableStatusItemLength];
#if !__has_feature(objc_arc)
                [statusItem retain];
#endif
                NSImage *mark = tokenSaverMark();
                mark.template = YES;
                statusItem.button.image = mark;
                statusItem.button.imagePosition = NSImageLeading;
                statusItem.button.font = [NSFont monospacedDigitSystemFontOfSize:12 weight:NSFontWeightMedium];
                NSMenu *menu = [[NSMenu alloc] initWithTitle:@"TokenSaver"];
                [menu addItemWithTitle:@"TokenSaver" action:NULL keyEquivalent:@""];
                estimate = [menu addItemWithTitle:detail action:NULL keyEquivalent:@""];
                [menu addItem:NSMenuItem.separatorItem];
                [menu addItemWithTitle:@"Open TokenSaver" action:@selector(showWindow:) keyEquivalent:@""].target = actions;
                [menu addItemWithTitle:@"Quit TokenSaver…" action:@selector(quitDesktop:) keyEquivalent:@""].target = actions;
                statusItem.menu = menu;
#if !__has_feature(objc_arc)
                [menu release];
#endif
            }
            estimate.title = detail;
            statusItem.button.title = count;
            statusItem.button.toolTip = [@"TokenSaver • " stringByAppendingString:detail];
        });
    }
}
