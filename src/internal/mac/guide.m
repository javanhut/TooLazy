// The helper for permissions that take adding an app to a list in System Settings:
// TooLazy's icon in a small window beside that list, for the person to drag there.
#import <AppKit/AppKit.h>

#include "mac.h"
#include "tl_internal.h"

static const CGFloat kIcon = 64;

static NSPanel *gGuide = nil;
static NSTimer *gFollow = nil;
static NSPoint gPlaced;
static BOOL gDragging = NO;

#pragma mark - The icon

@interface TLAppIcon : NSView <NSDraggingSource>
@property(nonatomic, copy) NSString *path;
@property(nonatomic, retain) NSImage *icon;
@end

@implementation TLAppIcon

- (void)dealloc {
    [_path release];
    [_icon release];
    [super dealloc];
}

- (NSSize)intrinsicContentSize { return NSMakeSize(kIcon, kIcon); }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }
- (BOOL)mouseDownCanMoveWindow { return NO; }
- (void)resetCursorRects { [self addCursorRect:self.bounds cursor:NSCursor.openHandCursor]; }

- (void)drawRect:(NSRect)dirtyRect {
    [self.icon drawInRect:self.bounds fromRect:NSZeroRect operation:NSCompositingOperationSourceOver fraction:1];
}

// Without this, a drag wouldn't be reported to us.
- (void)mouseDown:(NSEvent *)event {
}

- (void)mouseDragged:(NSEvent *)event {
    if (gDragging) return;
    gDragging = YES;
    NSURL *app = [NSURL fileURLWithPath:self.path];
    NSDraggingItem *item = [[[NSDraggingItem alloc] initWithPasteboardWriter:app] autorelease];
    [item setDraggingFrame:self.bounds contents:self.icon];
    [self beginDraggingSessionWithItems:@[ item ] event:event source:self];
}

- (NSDragOperation)draggingSession:(NSDraggingSession *)session
    sourceOperationMaskForDraggingContext:(NSDraggingContext)context {
    return context == NSDraggingContextOutsideApplication ? NSDragOperationCopy : NSDragOperationNone;
}

- (void)draggingSession:(NSDraggingSession *)session endedAtPoint:(NSPoint)point operation:(NSDragOperation)operation {
    gDragging = NO;
}

- (BOOL)isAccessibilityElement { return YES; }
- (NSAccessibilityRole)accessibilityRole { return NSAccessibilityImageRole; }
- (NSString *)accessibilityLabel { return @"TooLazy, to drag into the list in System Settings"; }

@end

#pragma mark - The window

// Where System Settings is, in Cocoa's coordinates. This needs no permission.
static BOOL settings_frame(NSRect *frame) {
    NSRunningApplication *settings =
        [NSRunningApplication runningApplicationsWithBundleIdentifier:@"com.apple.systempreferences"].firstObject;
    if (settings == nil) return NO;
    CFArrayRef windows = CGWindowListCopyWindowInfo(
        kCGWindowListOptionOnScreenOnly | kCGWindowListExcludeDesktopElements, kCGNullWindowID);
    BOOL found = NO;
    for (NSDictionary *window in (__bridge NSArray *)windows) {
        if ([window[(__bridge NSString *)kCGWindowOwnerPID] intValue] != settings.processIdentifier) continue;
        if ([window[(__bridge NSString *)kCGWindowLayer] intValue] != 0) continue;
        CGRect bounds = CGRectZero;
        NSDictionary *raw = window[(__bridge NSString *)kCGWindowBounds];
        if (raw == nil || !CGRectMakeWithDictionaryRepresentation((__bridge CFDictionaryRef)raw, &bounds)) continue;
        if (bounds.size.height < 300) continue;  // a question on top of it
        *frame = NSMakeRect(bounds.origin.x,
                            NSMaxY(NSScreen.screens.firstObject.frame) - bounds.origin.y - bounds.size.height,
                            bounds.size.width, bounds.size.height);
        found = YES;
        break;
    }
    if (windows != NULL) CFRelease(windows);
    return found;
}

// Puts the window below System Settings, or over its bottom edge if there's no room,
// which leaves the list free. Until that's open, it's at the bottom of the screen.
static void place(void) {
    NSRect target = NSZeroRect;
    BOOL open = settings_frame(&target);
    NSScreen *screen = NSScreen.screens.firstObject;
    if (open) {
        for (NSScreen *other in NSScreen.screens) {
            if (NSPointInRect(NSMakePoint(NSMidX(target), NSMidY(target)), other.frame)) screen = other;
        }
    }
    NSRect area = screen.visibleFrame;
    NSSize size = gGuide.frame.size;
    CGFloat x = (open ? NSMidX(target) : NSMidX(area)) - size.width / 2;
    CGFloat y = open ? NSMinY(target) - size.height - 8 : NSMinY(area) + 80;
    x = MAX(NSMinX(area) + 8, MIN(x, NSMaxX(area) - size.width - 8));
    y = MAX(NSMinY(area) + 8, MIN(y, NSMaxY(area) - size.height - 8));
    [gGuide setFrameOrigin:NSMakePoint(x, y)];
    gPlaced = gGuide.frame.origin;
}

static void close_guide(void) {
    [gFollow invalidate];
    gFollow = nil;
    [gGuide orderOut:nil];
    [gGuide release];
    gGuide = nil;
    gDragging = NO;
}

void tl_guide_show(const char *text) {
    // The caller waits for this block, so its string is safe to read inside.
    tl_on_main(^{
        NSString *path = NSBundle.mainBundle.bundlePath;
        close_guide();
        if (![path hasSuffix:@".app"]) return;  // there's no app to drag

        TLAppIcon *icon = [[[TLAppIcon alloc] initWithFrame:NSMakeRect(0, 0, kIcon, kIcon)] autorelease];
        icon.path = path;
        icon.icon = [NSWorkspace.sharedWorkspace iconForFile:path];
        icon.icon.size = NSMakeSize(kIcon, kIcon);
        icon.toolTip = @"Drag me into the list";
        [icon.widthAnchor constraintEqualToConstant:kIcon].active = YES;
        [icon.heightAnchor constraintEqualToConstant:kIcon].active = YES;

        NSTextField *heading = [NSTextField labelWithString:@"Drag TooLazy into the list"];
        heading.font = [NSFont boldSystemFontOfSize:14];
        NSString *body = text == NULL ? nil : [NSString stringWithUTF8String:text];
        NSTextField *detail = [NSTextField wrappingLabelWithString:body ?: @""];
        detail.preferredMaxLayoutWidth = 280;
        NSStackView *words = [NSStackView stackViewWithViews:@[ heading, detail ]];
        words.orientation = NSUserInterfaceLayoutOrientationVertical;
        words.alignment = NSLayoutAttributeLeading;
        words.spacing = 4;

        NSStackView *stack = [NSStackView stackViewWithViews:@[ icon, words ]];
        stack.orientation = NSUserInterfaceLayoutOrientationHorizontal;
        stack.spacing = 14;
        stack.edgeInsets = NSEdgeInsetsMake(12, 16, 16, 16);
        NSSize size = stack.fittingSize;

        gGuide = [[NSPanel alloc]
            initWithContentRect:NSMakeRect(0, 0, size.width, size.height)
                      styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskUtilityWindow |
                                NSWindowStyleMaskNonactivatingPanel
                        backing:NSBackingStoreBuffered
                          defer:NO];
        gGuide.title = @"TooLazy";
        gGuide.level = NSFloatingWindowLevel;
        gGuide.hidesOnDeactivate = NO;
        gGuide.releasedWhenClosed = NO;
        gGuide.collectionBehavior =
            NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorFullScreenAuxiliary;
        gGuide.contentView = stack;
        [gGuide orderFrontRegardless];
        place();

        // System Settings takes a moment to open, and the person may move it.
        gFollow = [NSTimer timerWithTimeInterval:0.3
                                         repeats:YES
                                           block:^(NSTimer *timer) {
                                               if (gGuide == nil || gDragging || !gGuide.visible) return;
                                               // Once they've put it somewhere, it stays there.
                                               if (!NSEqualPoints(gGuide.frame.origin, gPlaced)) return;
                                               place();
                                           }];
        [NSRunLoop.mainRunLoop addTimer:gFollow forMode:NSRunLoopCommonModes];
    });
}

void tl_guide_hide(void) {
    tl_on_main(^{
        close_guide();
    });
}
