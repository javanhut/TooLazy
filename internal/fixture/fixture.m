#import <AppKit/AppKit.h>

#include <stdio.h>

static void report(const char *what) {
    printf("%s\n", what);
    fflush(stdout);
}

@interface FixtureCanvas : NSView
@end

@implementation FixtureCanvas

- (BOOL)isFlipped { return YES; }
- (BOOL)isAccessibilityElement { return NO; }

- (void)drawRect:(NSRect)dirtyRect {
    [NSColor.darkGrayColor setFill];
    NSRectFill(self.bounds);
    [NSColor.systemGreenColor setFill];
    NSRectFill(NSMakeRect(150, 100, 100, 60));
}

- (void)mouseDown:(NSEvent *)event {
    NSPoint at = [self convertPoint:event.locationInWindow fromView:nil];
    report(NSPointInRect(at, NSMakeRect(150, 100, 100, 60)) ? "canvas hit" : "canvas missed");
}

@end

@interface Fixture : NSObject <NSApplicationDelegate, NSTextFieldDelegate>
@property(nonatomic, retain) NSWindow *window;
@property(nonatomic, retain) NSTextField *field;
@property(nonatomic) BOOL canvas;
@property(nonatomic) BOOL second;
@end

@implementation Fixture

- (void)deletePressed:(id)sender { report("deleted"); }
- (void)plainPressed:(id)sender { report("plain"); }

- (void)controlTextDidChange:(NSNotification *)notification {
    report([@"text " stringByAppendingString:self.field.stringValue].UTF8String);
}

- (void)askPressed:(id)sender {
    NSAlert *alert = [[[NSAlert alloc] init] autorelease];
    alert.messageText = @"Are you sure you want to delete the fixture?";
    [alert addButtonWithTitle:@"OK"];
    [alert addButtonWithTitle:@"Cancel"];
    report("asked");
    [alert beginSheetModalForWindow:self.window
                  completionHandler:^(NSModalResponse response) {
                      report(response == NSAlertFirstButtonReturn ? "agreed" : "cancelled");
                  }];
}

- (void)applicationDidFinishLaunching:(NSNotification *)notification {
    NSScreen *screen = NSScreen.screens.firstObject;
    if (self.second && NSScreen.screens.count > 1) screen = NSScreen.screens[1];
    NSRect area = NSMakeRect(NSMidX(screen.frame) - 200, NSMidY(screen.frame) - 130, 400, 260);
    self.window = [[[NSWindow alloc] initWithContentRect:area
                                               styleMask:NSWindowStyleMaskTitled
                                                 backing:NSBackingStoreBuffered
                                                   defer:NO] autorelease];
    self.window.title = @"TooLazy fixture";
    if (self.canvas) {
        self.window.contentView = [[[FixtureCanvas alloc] initWithFrame:NSMakeRect(0, 0, 400, 260)] autorelease];
    } else {
        self.field = [NSTextField textFieldWithString:@""];
        self.field.placeholderString = @"Name";
        self.field.delegate = self;
        [self.field.widthAnchor constraintEqualToConstant:260].active = YES;
        NSStackView *stack = [NSStackView stackViewWithViews:@[
            self.field, [NSButton buttonWithTitle:@"Plain" target:self action:@selector(plainPressed:)],
            [NSButton buttonWithTitle:@"Delete" target:self action:@selector(deletePressed:)],
            [NSButton buttonWithTitle:@"Ask" target:self action:@selector(askPressed:)],
            [NSTextField labelWithString:@"Some text"], [NSTextField labelWithString:@"More text"]
        ]];
        stack.orientation = NSUserInterfaceLayoutOrientationVertical;
        stack.edgeInsets = NSEdgeInsetsMake(20, 20, 20, 20);
        self.window.contentView = stack;
        [self.window setContentSize:NSMakeSize(400, 260)];
        self.window.initialFirstResponder = self.field;
    }
    [self.window makeKeyAndOrderFront:nil];
    [NSApp activateIgnoringOtherApps:YES];
    report("ready");
}

@end

void fixture_run(const char *kind, int second_display) {
    @autoreleasepool {
        [NSApplication sharedApplication];
        [NSApp setActivationPolicy:NSApplicationActivationPolicyRegular];
        Fixture *fixture = [[Fixture alloc] init];
        fixture.canvas = strcmp(kind, "canvas") == 0;
        fixture.second = second_display != 0;
        NSApp.delegate = fixture;
        [NSApp run];
    }
}

void fixture_nudge(void) {
    CGEventRef now = CGEventCreate(NULL);
    CGPoint at = CGEventGetLocation(now);
    CFRelease(now);
    CGEventRef event = CGEventCreateMouseEvent(NULL, kCGEventMouseMoved, CGPointMake(at.x + 20, at.y + 20),
                                               kCGMouseButtonLeft);
    CGEventSetIntegerValueField(event, kCGMouseEventDeltaX, 20);
    CGEventSetIntegerValueField(event, kCGMouseEventDeltaY, 20);
    CGEventPost(kCGHIDEventTap, event);
    CFRelease(event);
}
