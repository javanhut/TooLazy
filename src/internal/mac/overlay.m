// Everything drawn on top of the screen: the AI's annotations, the "in control"
// badge, and the approval prompt. None of it takes focus away from the app
// being used.
#import <AppKit/AppKit.h>

#include <string.h>

#include "mac.h"
#include "tl_internal.h"

#pragma mark - Canvas

static NSColor *ink(NSString *value, NSColor *fallback) {
    if ([value isEqualToString:@"transparent"]) return NSColor.clearColor;
    if (value.length != 7) return fallback;
    unsigned long rgb = strtoul(value.UTF8String + 1, NULL, 16);
    return [NSColor colorWithSRGBRed:((rgb >> 16) & 255) / 255.0
                               green:((rgb >> 8) & 255) / 255.0
                                blue:(rgb & 255) / 255.0 alpha:1];
}

static NSFont *drawing_font(NSDictionary *mark, NSFontWeight weight) {
    CGFloat size = [mark[@"fontSize"] doubleValue] ?: 14;
    NSString *name = mark[@"font"];
    if ([name isEqualToString:@"mono"]) return [NSFont monospacedSystemFontOfSize:size weight:weight];
    if ([name isEqualToString:@"serif"]) name = @"Georgia";
    if (name.length && ![name isEqualToString:@"system"]) {
        NSFont *font = [NSFont fontWithName:name size:size];
        if (font) return font;
    }
    return [NSFont systemFontOfSize:size weight:weight];
}

@interface TLCanvas : NSView
@property(nonatomic) BOOL active;
// The top left of the display being drawn on, in global points.
@property(nonatomic) NSPoint origin;
@property(nonatomic, retain) NSMutableArray *marks;
@end

@implementation TLCanvas

// Top-left origin, like the screen image.
- (BOOL)isFlipped { return YES; }

- (void)drawRect:(NSRect)dirtyRect {
    for (NSDictionary *mark in self.marks) {
        [ink(mark[@"color"], NSColor.systemOrangeColor) setStroke];
        CGFloat width = [mark[@"strokeWidth"] doubleValue];
        NSString *kind = mark[@"kind"];
        NSString *label = mark[@"label"];
        double x = [mark[@"x"] doubleValue] - self.origin.x, y = [mark[@"y"] doubleValue] - self.origin.y;
        double w = [mark[@"w"] doubleValue], h = [mark[@"h"] doubleValue];
        if ([kind isEqualToString:@"line"] || [kind isEqualToString:@"connector"]) {
            NSBezierPath *path = [NSBezierPath bezierPath];
            [path moveToPoint:NSMakePoint(x, y)];
            [path lineToPoint:NSMakePoint(x + w, y + h)];
            path.lineWidth = width ?: 4;
            if ([kind isEqualToString:@"connector"]) {
                double length = hypot(w, h);
                if (length == 0) continue;
                double head = MIN(length * 0.45, 12 + 2 * path.lineWidth);
                double dx = w * head / length, dy = h * head / length;
                [path moveToPoint:NSMakePoint(x + w - dx + dy * 0.45, y + h - dy - dx * 0.45)];
                [path lineToPoint:NSMakePoint(x + w, y + h)];
                [path lineToPoint:NSMakePoint(x + w - dx - dy * 0.45, y + h - dy + dx * 0.45)];
                path.lineJoinStyle = NSLineJoinStyleRound;
            }
            path.lineCapStyle = NSLineCapStyleRound;  // so pieces of a curve join up
            [path stroke];
            [self caption:label style:mark at:NSMakePoint(x, y + 12)];
        } else if ([kind isEqualToString:@"circle"] || [kind isEqualToString:@"box"]) {
            NSRect rect = NSInsetRect(NSMakeRect(x, y, w, h), -10, -10);
            NSBezierPath *ring = [kind isEqualToString:@"box"]
                                     ? [NSBezierPath bezierPathWithRoundedRect:rect xRadius:6 yRadius:6]
                                     : [NSBezierPath bezierPathWithOvalInRect:rect];
            if ([mark[@"fill"] length]) {
                [ink(mark[@"fill"], NSColor.clearColor) setFill];
                [ring fill];
            }
            ring.lineWidth = width ?: 4;
            [ring stroke];
            [self caption:label style:mark at:NSMakePoint(x, y + h + 22)];  // clear of the ring
        } else if ([kind isEqualToString:@"arrow"]) {
            // Point at the target, flipping near the edges so the tail stays visible.
            double dx = x > self.bounds.size.width - 120 ? -1 : 1;
            double dy = y > self.bounds.size.height - 120 ? -1 : 1;
            NSPoint tip = NSMakePoint(x, y);
            NSPoint tail = NSMakePoint(x + 70 * dx, y + 70 * dy);
            NSBezierPath *path = [NSBezierPath bezierPath];
            [path moveToPoint:tail];
            [path lineToPoint:tip];
            [path moveToPoint:NSMakePoint(x + 22 * dx, y + 4 * dy)];
            [path lineToPoint:tip];
            [path lineToPoint:NSMakePoint(x + 4 * dx, y + 22 * dy)];
            path.lineWidth = width ?: 5;
            path.lineCapStyle = NSLineCapStyleRound;
            [path stroke];
            [self caption:label style:mark at:NSMakePoint(tail.x, tail.y + (dy > 0 ? 6 : -34))];
        } else {
            [self caption:label style:mark at:NSMakePoint(x, y)];
        }
    }
    if (self.active) {
        [self caption:@"AI in control · press Esc twice to stop" style:nil
                   at:NSMakePoint(NSMidX(self.bounds) - 140, NSMaxY(self.bounds) - 48)];
    }
}

- (void)caption:(NSString *)text style:(NSDictionary *)mark at:(NSPoint)point {
    if (text.length == 0) return;
    NSDictionary *attributes = @{
        NSFontAttributeName : drawing_font(mark, NSFontWeightMedium),
        NSForegroundColorAttributeName : ink(mark[@"color"], NSColor.whiteColor)
    };
    NSAttributedString *string = [[NSAttributedString alloc] initWithString:text attributes:attributes];
    CGFloat maxWidth = [mark[@"fontSize"] doubleValue] > 0 ? NSWidth(self.bounds) - 32 : 320;
    NSRect box = [string boundingRectWithSize:NSMakeSize(MAX(1, maxWidth), MAX(1, NSHeight(self.bounds) - 24))
                                      options:NSStringDrawingUsesLineFragmentOrigin];
    box.origin = NSMakePoint(MAX(8, MIN(point.x, NSMaxX(self.bounds) - box.size.width - 24)),
                             MAX(8, MIN(point.y, NSMaxY(self.bounds) - box.size.height - 16)));
    [ink(mark[@"background"], [NSColor.blackColor colorWithAlphaComponent:0.82]) setFill];
    NSBezierPath *background = [NSBezierPath bezierPathWithRoundedRect:NSInsetRect(box, -8, -5)
                                                               xRadius:8
                                                               yRadius:8];
    [background fill];
    [string drawWithRect:box options:NSStringDrawingUsesLineFragmentOrigin];
    [string release];
}

- (void)dealloc {
    [_marks release];
    [super dealloc];
}

@end

#pragma mark - Overlay

static NSPanel *gPanel = nil;
static TLCanvas *gCanvas = nil;

void tl_overlay_init(void) {
    tl_on_main(^{
        if (gPanel != nil) return;
        NSRect screen = NSScreen.screens.firstObject.frame;
        gCanvas = [[TLCanvas alloc] initWithFrame:screen];
        gCanvas.marks = [NSMutableArray array];
        gPanel = [[NSPanel alloc] initWithContentRect:screen
                                            styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
                                              backing:NSBackingStoreBuffered
                                                defer:NO];
        gPanel.level = NSScreenSaverWindowLevel;
        gPanel.backgroundColor = NSColor.clearColor;
        gPanel.opaque = NO;
        gPanel.hasShadow = NO;
        gPanel.ignoresMouseEvents = YES;
        gPanel.hidesOnDeactivate = NO;
        gPanel.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces |
                                    NSWindowCollectionBehaviorStationary |
                                    NSWindowCollectionBehaviorFullScreenAuxiliary;
        // It must never be what an accessibility hit test finds under the pointer.
        gPanel.accessibilityElement = NO;
        gPanel.contentView = gCanvas;
    });
}

static void refresh(void) {
    if (gPanel == nil || gCanvas == nil) return;
    gCanvas.needsDisplay = YES;
    if (gCanvas.active || gCanvas.marks.count > 0) {
        [gPanel orderFrontRegardless];
    } else {
        [gPanel orderOut:nil];
    }
}

void tl_overlay_active(int active) {
    tl_on_main(^{
        if (gCanvas == nil) return;
        gCanvas.active = active ? YES : NO;
        refresh();
    });
}

// Global points have their origin at the main display's top left, Cocoa's at its
// bottom left.
static NSRect to_cocoa(double x, double y, double w, double h) {
    return NSMakeRect(x, NSMaxY(NSScreen.screens.firstObject.frame) - y - h, w, h);
}

void tl_overlay_place(double x, double y, double w, double h) {
    tl_on_main(^{
        if (gPanel == nil) return;
        [gPanel setFrame:to_cocoa(x, y, w, h) display:YES];
        gCanvas.origin = NSMakePoint(x, y);
        refresh();
    });
}

// Copies marks, labels included, because the caller's memory is only borrowed.
static NSMutableArray *copy_marks(const tl_mark *marks, int count) {
    NSArray<NSString *> *kinds = @[ @"circle", @"arrow", @"text", @"box", @"line", @"connector" ];
    NSMutableArray *copied = [[NSMutableArray alloc] init];
    for (int index = 0; index < count; index++) @autoreleasepool {
        NSString *kind = kinds[(NSUInteger)marks[index].kind];
        NSString *label = marks[index].label == NULL ? @"" : [NSString stringWithUTF8String:marks[index].label];
        [copied addObject:@{
            @"kind" : kind, @"x" : @(marks[index].x), @"y" : @(marks[index].y),
            @"w" : @(marks[index].w), @"h" : @(marks[index].h), @"label" : label ?: @"",
            @"color" : @(marks[index].color ?: ""), @"fill" : @(marks[index].fill ?: ""),
            @"font" : @(marks[index].font ?: ""), @"background" : @(marks[index].background ?: ""),
            @"fontSize" : @(marks[index].font_size), @"strokeWidth" : @(marks[index].stroke_width)
        }];
    }
    return copied;
}

void tl_overlay_show(const tl_mark *marks, int count) {
    NSMutableArray *copied = copy_marks(marks, count);
    tl_on_main(^{
        if (gCanvas == nil) return;
        [gCanvas.marks setArray:copied];
        refresh();
    });
    [copied release];
}

int tl_overlay_render(const tl_mark *marks, int count, int active, int width, int height, unsigned char *dst) {
    if (dst == NULL || width <= 0 || height <= 0) return 0;
    NSMutableArray *copied = copy_marks(marks, count);
    __block int ok = 0;
    tl_on_main(^{
        CGColorSpaceRef space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
        CGContextRef context = CGBitmapContextCreate(dst, (size_t)width, (size_t)height, 8, (size_t)width * 4, space,
                                                     (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
        CGColorSpaceRelease(space);
        if (context == NULL) return;
        CGContextTranslateCTM(context, 0, height);
        CGContextScaleCTM(context, 1, -1);
        TLCanvas *canvas = [[TLCanvas alloc] initWithFrame:NSMakeRect(0, 0, width, height)];
        canvas.marks = copied;
        canvas.active = active ? YES : NO;
        [NSGraphicsContext saveGraphicsState];
        NSGraphicsContext.currentContext = [NSGraphicsContext graphicsContextWithCGContext:context flipped:YES];
        [canvas drawRect:canvas.bounds];
        [NSGraphicsContext restoreGraphicsState];
        [canvas release];
        CGContextRelease(context);
        ok = 1;
    });
    [copied release];
    return ok;
}

#pragma mark - Notes

static NSMutableArray<NSPanel *> *gNotes = nil;

void tl_notes_show(const tl_mark *notes, int count) {
    NSMutableArray *copied = copy_marks(notes, count);
    tl_on_main(^{
        for (NSPanel *old in gNotes) [old orderOut:nil];
        if (gNotes == nil) gNotes = [[NSMutableArray alloc] init];
        [gNotes removeAllObjects];
        for (NSDictionary *note in copied) {
            NSTextField *text = [NSTextField wrappingLabelWithString:note[@"label"]];
            text.font = drawing_font(note, NSFontWeightRegular);
            text.textColor = ink(note[@"color"], NSColor.labelColor);
            text.preferredMaxLayoutWidth = 260;
            NSStackView *stack = [NSStackView stackViewWithViews:@[ text ]];
            stack.edgeInsets = NSEdgeInsetsMake(10, 12, 12, 12);
            NSSize size = stack.fittingSize;
            NSPanel *panel = [[NSPanel alloc]
                initWithContentRect:NSMakeRect(0, 0, size.width, size.height)
                          styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskClosable | NSWindowStyleMaskUtilityWindow |
                                    NSWindowStyleMaskNonactivatingPanel
                            backing:NSBackingStoreBuffered
                              defer:NO];
            panel.title = @"TooLazy note";
            panel.backgroundColor = ink(note[@"background"], NSColor.windowBackgroundColor);
            panel.level = NSFloatingWindowLevel;
            panel.hidesOnDeactivate = NO;
            panel.releasedWhenClosed = NO;
            panel.movableByWindowBackground = YES;
            panel.collectionBehavior =
                NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorFullScreenAuxiliary;
            panel.contentView = stack;
            NSRect frame = panel.frame;
            frame.origin = to_cocoa([note[@"x"] doubleValue], [note[@"y"] doubleValue], 0, frame.size.height).origin;
            // Keep it on the display it was put on.
            for (NSScreen *screen in NSScreen.screens) {
                NSRect area = screen.visibleFrame;
                if (!NSPointInRect(NSMakePoint(frame.origin.x, NSMaxY(frame) - 1), screen.frame)) continue;
                frame.origin.x = MAX(NSMinX(area), MIN(frame.origin.x, NSMaxX(area) - frame.size.width));
                frame.origin.y = MAX(NSMinY(area), MIN(frame.origin.y, NSMaxY(area) - frame.size.height));
                break;
            }
            [panel setFrame:frame display:NO];
            [panel orderFrontRegardless];
            [gNotes addObject:panel];
            [panel release];
        }
    });
    [copied release];
}

int tl_notes_count(void) {
    __block int count = 0;
    tl_on_main(^{
        for (NSPanel *note in gNotes) count += note.visible ? 1 : 0;
    });
    return count;
}

#pragma mark - Approval

@interface TLAnswer : NSObject
@property(nonatomic) BOOL resolved;
@property(nonatomic) BOOL allowed;
@property(nonatomic) BOOL always;
@end

@implementation TLAnswer

- (void)allowClicked:(id)sender {
    if (self.resolved) return;
    self.resolved = YES;
    self.allowed = YES;
}

- (void)alwaysClicked:(id)sender {
    if (self.resolved) return;
    self.always = YES;
    [self allowClicked:sender];
}

- (void)denyClicked:(id)sender {
    if (self.resolved) return;
    self.resolved = YES;
    self.allowed = NO;
}

@end

static NSPanel *gPrompt = nil;
static TLAnswer *gAnswer = nil;

static void close_prompt(void) {
    [gPrompt orderOut:nil];
    [gPrompt release];
    gPrompt = nil;
    [gAnswer release];
    gAnswer = nil;
}

void tl_approve_start(const char *title, const char *detail, const char *always, double timeout) {
    // The caller waits for this block, so its strings are safe to read inside.
    tl_on_main(^{
        NSString *heading = title == NULL ? @"" : [NSString stringWithUTF8String:title];
        NSString *body = detail == NULL ? @"" : [NSString stringWithUTF8String:detail];
        NSString *third = always == NULL ? @"" : [NSString stringWithUTF8String:always];
        close_prompt();
        gAnswer = [[TLAnswer alloc] init];

        NSPanel *prompt = [[NSPanel alloc] initWithContentRect:NSMakeRect(0, 0, 400, 150)
                                                     styleMask:NSWindowStyleMaskTitled | NSWindowStyleMaskNonactivatingPanel
                                                       backing:NSBackingStoreBuffered
                                                         defer:NO];
        prompt.title = @"TooLazy";
        prompt.level = NSScreenSaverWindowLevel;
        prompt.hidesOnDeactivate = NO;
        prompt.releasedWhenClosed = NO;
        prompt.worksWhenModal = YES;  // or adding a task would lock it

        NSTextField *titleLabel = [NSTextField wrappingLabelWithString:heading ?: @""];
        titleLabel.font = [NSFont boldSystemFontOfSize:14];
        NSTextField *detailLabel = [NSTextField wrappingLabelWithString:body ?: @""];
        titleLabel.preferredMaxLayoutWidth = 368;
        detailLabel.preferredMaxLayoutWidth = 368;

        NSButton *deny = [NSButton buttonWithTitle:@"Don’t Allow" target:gAnswer action:@selector(denyClicked:)];
        NSButton *allow = [NSButton buttonWithTitle:@"Allow" target:gAnswer action:@selector(allowClicked:)];
        NSStackView *buttons = [NSStackView stackViewWithViews:@[ deny, allow ]];
        buttons.orientation = NSUserInterfaceLayoutOrientationHorizontal;
        buttons.spacing = 8;
        if (third.length > 0) {
            [buttons addArrangedSubview:[NSButton buttonWithTitle:third target:gAnswer action:@selector(alwaysClicked:)]];
        }

        NSStackView *stack = [NSStackView stackViewWithViews:@[ titleLabel, detailLabel, buttons ]];
        stack.orientation = NSUserInterfaceLayoutOrientationVertical;
        stack.alignment = NSLayoutAttributeLeading;
        stack.spacing = 12;
        stack.edgeInsets = NSEdgeInsetsMake(16, 16, 16, 16);
        [stack.widthAnchor constraintEqualToConstant:400].active = YES;

        prompt.contentView = stack;
        prompt.contentSize = stack.fittingSize;
        [prompt center];
        [prompt orderFrontRegardless];
        gPrompt = prompt;
        NSBeep();

        TLAnswer *answer = gAnswer;
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, (int64_t)(timeout * NSEC_PER_SEC)),
                       dispatch_get_main_queue(), ^{
                           if (!answer.resolved) {
                               answer.resolved = YES;  // no answer means no
                               answer.allowed = NO;
                           }
                       });
    });
}

int tl_approve_poll(void) {
    __block int verdict = 2;  // never started; treat as declined
    tl_on_main(^{
        if (gAnswer == nil) return;
        if (!gAnswer.resolved) {
            verdict = 0;
            return;
        }
        verdict = !gAnswer.allowed ? 2 : gAnswer.always ? 3 : 1;
        close_prompt();
    });
    return verdict;
}

void tl_approve_cancel(void) {
    tl_on_main(^{
        close_prompt();
    });
}
