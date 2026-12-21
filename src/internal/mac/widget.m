// The widget: a small sloth that hangs at the top of the screen, shows what the AI
// is doing, and takes the person's orders. What the AI says appears below it. Clicking it, or its microphone, turns
// listening on or off. It never takes the focus from the app being used, except for
// its text field while somebody types there.
#import <AppKit/AppKit.h>

#include "mac.h"
#include "tl_internal.h"

static const CGFloat kAvatar = 96, kButton = 26, kGap = 3, kWidth = 120, kHeight = 130;
static const CGFloat kCaptionWidth = 640, kCaptionHeight = 420;

static NSColor *shade(int rgb) {
    return [NSColor colorWithSRGBRed:((rgb >> 16) & 255) / 255.0 green:((rgb >> 8) & 255) / 255.0 blue:(rgb & 255) / 255.0 alpha:1];
}

static NSColor *mood_color(int mood) {
    switch (mood) {
        case TL_MOOD_LISTENING: return shade(0x1FA893);
        case TL_MOOD_SPEAKING: return shade(0x3F8CE0);
        case TL_MOOD_THINKING: return shade(0x8A63D2);
        case TL_MOOD_ACTING: return shade(0xF08A24);
        case TL_MOOD_ASKING: return shade(0xE5484D);
        default: return shade(0x8C8C8C);
    }
}

static NSString *mood_name(int mood) {
    switch (mood) {
        case TL_MOOD_LISTENING: return @"listening";
        case TL_MOOD_SPEAKING: return @"speaking";
        case TL_MOOD_THINKING: return @"thinking";
        case TL_MOOD_ACTING: return @"using your Mac";
        case TL_MOOD_ASKING: return @"waiting for your approval";
        case TL_MOOD_PAUSED: return @"paused";
        default: return @"asleep";
    }
}

#pragma mark - The sloth

static void oval(CGFloat x, CGFloat y, CGFloat w, CGFloat h, NSColor *color) {
    [color setFill];
    [[NSBezierPath bezierPathWithOvalInRect:NSMakeRect(x - w / 2, y - h / 2, w, h)] fill];
}

static void curve(NSPoint from, NSPoint one, NSPoint two, NSPoint to, CGFloat width, NSColor *color) {
    NSBezierPath *path = [NSBezierPath bezierPath];
    [path moveToPoint:from];
    [path curveToPoint:to controlPoint1:one controlPoint2:two];
    path.lineWidth = width;
    path.lineCapStyle = NSLineCapStyleRound;
    [color setStroke];
    [path stroke];
}

static void letter(NSString *text, CGFloat x, CGFloat y, CGFloat size, NSColor *color) {
    [text drawAtPoint:NSMakePoint(x, y)
        withAttributes:@{
            NSFontAttributeName : [NSFont systemFontOfSize:size weight:NSFontWeightHeavy],
            NSForegroundColorAttributeName : color
        }];
}

static void arm(CGFloat side, CGFloat lift, NSColor *fur, NSColor *claw) {
    CGFloat top = 13 + lift, x = 48 + side * 27;
    curve(NSMakePoint(48 + side * 21, 58), NSMakePoint(48 + side * 38, 46), NSMakePoint(x + side * 4, 28),
          NSMakePoint(x, top), 10, fur);
    for (int index = -1; index <= 1; index++) {
        CGFloat at = x + index * 3.4;
        curve(NSMakePoint(at, top - 3), NSMakePoint(at, top - 9), NSMakePoint(at - side, top - 9),
              NSMakePoint(at - side * 1.5, top - 1), 2, claw);
    }
}

// Draws in a 96 x 96 space with the origin at the top left.
static void draw_sloth(int mood, double level, double time) {
    NSColor *fur = shade(0xA58467), *dark = shade(0x6A4B37), *face = shade(0xF0DFC4), *ink = shade(0x2B1D16);
    NSColor *accent = mood_color(mood);
    BOOL asleep = mood == TL_MOOD_ASLEEP || mood == TL_MOOD_PAUSED;
    double sway = sin(time * (asleep ? 0.9 : 1.8)) * (asleep ? 2.5 : 4);

    // The glow says what it's doing, and how loud the person is.
    CGFloat glow = 74 + (mood == TL_MOOD_LISTENING ? level * 20 : sin(time * 3) * (asleep ? 0 : 2));
    oval(48, 55, glow, glow, [accent colorWithAlphaComponent:asleep ? 0.16 : 0.30]);

    // The branch stays put while the sloth swings from it.
    curve(NSMakePoint(5, 14), NSMakePoint(30, 11), NSMakePoint(62, 17), NSMakePoint(91, 12), 6, shade(0x7B5B3A));
    [NSGraphicsContext saveGraphicsState];
    NSAffineTransform *leaf = [NSAffineTransform transform];
    [leaf translateXBy:88 yBy:13];
    [leaf rotateByDegrees:20 + sway * 2];
    [leaf concat];
    oval(6, -4, 13, 7, shade(0x5FA55A));
    [NSGraphicsContext restoreGraphicsState];

    [NSGraphicsContext saveGraphicsState];
    NSAffineTransform *swing = [NSAffineTransform transform];
    [swing translateXBy:48 yBy:14];
    [swing rotateByDegrees:sway];
    [swing translateXBy:-48 yBy:-14];
    [swing concat];

    double busy = mood == TL_MOOD_ACTING ? MAX(0, sin(time * 9)) * 7 : 0;
    arm(-1, 0, fur, ink);
    if (mood == TL_MOOD_ASKING) {  // waving
        double wave = sin(time * 7) * 5;
        curve(NSMakePoint(69, 62), NSMakePoint(80, 60), NSMakePoint(86, 50), NSMakePoint(86 + wave, 36), 10, fur);
    } else {
        arm(1, busy, fur, ink);
    }
    oval(48, 58, 62, 54, fur);
    // A tuft that won't lie flat.
    curve(NSMakePoint(46, 34), NSMakePoint(44, 28), NSMakePoint(42, 27), NSMakePoint(39, 28), 3, fur);
    curve(NSMakePoint(49, 34), NSMakePoint(50, 27), NSMakePoint(53, 25), NSMakePoint(56, 27), 3, fur);
    oval(48, 60, 49, 38, face);

    for (int side = -1; side <= 1; side += 2) {
        [NSGraphicsContext saveGraphicsState];
        NSAffineTransform *tilt = [NSAffineTransform transform];
        [tilt translateXBy:48 + side * 13 yBy:57];
        [tilt rotateByDegrees:side * 24];
        [tilt concat];
        oval(1 * side, 1, 19, 12, dark);
        [NSGraphicsContext restoreGraphicsState];
        oval(48 + side * 17, 69, 7, 4, [shade(0xE88F86) colorWithAlphaComponent:0.55]);
    }

    BOOL blink = !asleep && fmod(time, 4.3) > 4.15;
    for (int side = -1; side <= 1; side += 2) {
        CGFloat x = 48 + side * 12, y = 57;
        if (asleep || blink) {
            curve(NSMakePoint(x - 4, y), NSMakePoint(x - 2, y + 3), NSMakePoint(x + 2, y + 3), NSMakePoint(x + 4, y), 2, face);
            continue;
        }
        CGFloat size = mood == TL_MOOD_ASKING ? 11 : 9;
        CGFloat dx = mood == TL_MOOD_THINKING ? 1.5 : mood == TL_MOOD_ACTING ? sin(time * 2.4) * 2 : 0;
        CGFloat dy = mood == TL_MOOD_THINKING ? -1.8 : mood == TL_MOOD_ACTING ? 1 : 0;
        oval(x, y, size, size, NSColor.whiteColor);
        oval(x + dx, y + dy, size * 0.66, size * 0.66, ink);
        oval(x + dx + 1.2, y + dy - 1.4, 2.2, 2.2, NSColor.whiteColor);
    }

    oval(48, 65, 9, 6, ink);
    if (mood == TL_MOOD_SPEAKING) {
        oval(48, 73, 9, 3 + fabs(sin(time * 11)) * 6, shade(0x8E3B3B));
    } else {
        CGFloat smile = asleep ? 1.5 : 4;
        curve(NSMakePoint(40, 71), NSMakePoint(43, 71 + smile), NSMakePoint(53, 71 + smile), NSMakePoint(56, 71), 2, ink);
    }

    if (mood == TL_MOOD_LISTENING) {  // headphones on: it hears you
        curve(NSMakePoint(17, 56), NSMakePoint(18, 22), NSMakePoint(78, 22), NSMakePoint(79, 56), 4.5, ink);
        for (int side = -1; side <= 1; side += 2) {
            NSRect cup = NSMakeRect(48 + side * 31 - 5.5, 49, 11, 19);
            [accent setFill];
            [[NSBezierPath bezierPathWithRoundedRect:cup xRadius:5 yRadius:5] fill];
        }
    }
    [NSGraphicsContext restoreGraphicsState];

    if (mood == TL_MOOD_ASLEEP) {
        for (int index = 0; index < 3; index++) {
            double rise = fmod(time * 0.35 + index / 3.0, 1);
            letter(@"z", 70 + rise * 12, 42 - rise * 22, 9 + rise * 6, [shade(0x7A8CA8) colorWithAlphaComponent:1 - rise * 0.8]);
        }
    } else if (mood == TL_MOOD_PAUSED) {
        [accent setFill];
        for (int bar = 0; bar < 2; bar++) {
            [[NSBezierPath bezierPathWithRoundedRect:NSMakeRect(76 + bar * 8, 26, 5, 15) xRadius:2 yRadius:2] fill];
        }
    } else if (mood == TL_MOOD_THINKING) {
        for (int dot = 0; dot < 3; dot++) oval(72 + dot * 8, 30 - MAX(0, sin(time * 6 - dot)) * 5, 5.5, 5.5, accent);
    } else if (mood == TL_MOOD_ASKING) {
        letter(@"?", 0, 22, 22, accent);
    } else if (mood == TL_MOOD_LISTENING) {
        for (int bar = 0; bar < 4; bar++) {
            double height = 3 + level * 15 * (0.55 + 0.45 * sin(time * 12 + bar * 1.7));
            [accent setFill];
            [[NSBezierPath bezierPathWithRoundedRect:NSMakeRect(37 + bar * 6, 92 - height, 4, height) xRadius:2 yRadius:2] fill];
        }
    }
}

#pragma mark - Views

@interface TLRoundButton : NSButton
@property(nonatomic) BOOL lit;
@end

@implementation TLRoundButton

- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }

- (void)drawRect:(NSRect)dirtyRect {
    NSRect circle = NSInsetRect(self.bounds, 1, 1);
    NSColor *fill = self.lit ? shade(0xD93A3F) : [NSColor.blackColor colorWithAlphaComponent:self.highlighted ? 0.95 : 0.78];
    [fill setFill];
    [[NSBezierPath bezierPathWithOvalInRect:circle] fill];
    NSImage *image = self.image;
    NSSize size = image.size;
    NSRect place = NSMakeRect(NSMidX(circle) - size.width / 2, NSMidY(circle) - size.height / 2, size.width, size.height);
    [image drawInRect:place fromRect:NSZeroRect operation:NSCompositingOperationSourceOver fraction:1 respectFlipped:YES hints:nil];
    if (self.window.firstResponder == self && self.window.keyWindow) {
        [NSColor.keyboardFocusIndicatorColor setStroke];
        [[NSBezierPath bezierPathWithOvalInRect:circle] stroke];
    }
}

@end

@interface TLWidget : NSView <NSTextFieldDelegate>
@property(nonatomic) int mood;
@property(nonatomic) double level;
@property(nonatomic) double time;
@property(nonatomic) BOOL canListen, canAsk, hovering, working, paused, dragged;
@property(nonatomic) NSPoint grabbed;
@property(nonatomic, retain) TLRoundButton *microphone, *ask, *pause, *stop;
@property(nonatomic, copy) NSString *caption;
@end

static TLWidget *gWidget = nil;
static NSPanel *gWidgetPanel = nil;
static NSPanel *gCaptionPanel = nil;
static NSTextField *gCaption = nil;
// Whether the caption is at the bottom of the screen, out of the AI's way.
static BOOL gCaptionLow = NO;
static NSPanel *gAskPanel = nil;
static NSTextField *gAskField = nil;
static NSTimer *gAnimation = nil;
static BOOL gWantsWidget = NO;

static void place_around(void);
static void animate(void);

// A panel that can take typing without bringing our app to the front.
@interface TLKeyPanel : NSPanel
@end
@implementation TLKeyPanel
- (BOOL)canBecomeKeyWindow { return YES; }
@end

static NSImage *symbol(NSString *name) {
    NSImageSymbolConfiguration *look =
        [[NSImageSymbolConfiguration configurationWithPointSize:12 weight:NSFontWeightSemibold]
            configurationByApplyingConfiguration:[NSImageSymbolConfiguration configurationWithHierarchicalColor:NSColor.whiteColor]];
    return [[NSImage imageWithSystemSymbolName:name accessibilityDescription:nil] imageWithSymbolConfiguration:look];
}

@implementation TLWidget

- (instancetype)initWithFrame:(NSRect)frame {
    if ((self = [super initWithFrame:frame])) {
        _microphone = [[self button:@"mic.fill" label:@"Listen" action:@selector(listen:)] retain];
        _ask = [[self button:@"keyboard" label:@"Type a request" action:@selector(type:)] retain];
        _pause = [[self button:@"pause.fill" label:@"Pause" action:@selector(hold:)] retain];
        _stop = [[self button:@"stop.fill" label:@"Stop" action:@selector(halt:)] retain];
        _caption = [@"" copy];
    }
    return self;
}

- (void)dealloc {
    [_microphone release];
    [_ask release];
    [_pause release];
    [_stop release];
    [_caption release];
    [super dealloc];
}

- (BOOL)isFlipped { return YES; }
- (BOOL)acceptsFirstMouse:(NSEvent *)event { return YES; }

- (TLRoundButton *)button:(NSString *)name label:(NSString *)label action:(SEL)action {
    TLRoundButton *button = [[[TLRoundButton alloc] initWithFrame:NSMakeRect(0, kAvatar + 4, kButton, kButton)] autorelease];
    button.bordered = NO;
    button.title = @"";
    button.image = symbol(name);
    button.target = self;
    button.action = action;
    button.toolTip = label;
    button.accessibilityLabel = label;
    [self addSubview:button];
    return button;
}

// Only what's useful now is shown, so it stays small.
- (void)arrange {
    self.microphone.hidden = !self.canListen;
    self.ask.hidden = !self.canAsk || !self.hovering;
    self.pause.hidden = !(self.working || self.paused) && !self.hovering;
    self.stop.hidden = !self.working;
    NSMutableArray<NSView *> *shown = [NSMutableArray array];
    for (NSView *button in @[ self.ask, self.microphone, self.pause, self.stop ]) {
        if (!button.hidden) [shown addObject:button];
    }
    CGFloat x = (kWidth - shown.count * kButton - (shown.count - 1.0) * kGap) / 2;
    for (NSView *button in shown) {
        [button setFrameOrigin:NSMakePoint(x, kAvatar + 4)];
        x += kButton + kGap;
    }
    self.needsDisplay = YES;
}

- (void)apply:(const tl_widget_state *)state {
    self.mood = state->mood;
    self.level = state->level;
    self.working = state->working != 0;
    self.paused = state->paused != 0;
    NSString *caption = state->caption == NULL ? nil : [NSString stringWithUTF8String:state->caption];
    self.caption = caption ?: @"";
    BOOL on = state->microphone != 0;
    if (self.microphone.lit != on || self.microphone.accessibilityValue == nil) {
        self.microphone.lit = on;
        self.microphone.accessibilityLabel = on ? @"Stop listening" : @"Listen";
        self.microphone.accessibilityValue = on ? @"on" : @"off";
        self.microphone.toolTip = on ? @"Listening. Click to turn the microphone off." : @"Click and say what to do";
        self.microphone.needsDisplay = YES;
    }
    NSString *hold = self.paused ? @"Resume" : @"Pause";
    if (![self.pause.accessibilityLabel isEqualToString:hold] || self.pause.image == nil) {
        self.pause.image = symbol(self.paused ? @"play.fill" : @"pause.fill");
        self.pause.accessibilityLabel = self.pause.toolTip = hold;
    }
    [self arrange];
}

- (void)drawRect:(NSRect)dirtyRect {
    [NSGraphicsContext saveGraphicsState];
    NSAffineTransform *center = [NSAffineTransform transform];
    [center translateXBy:(kWidth - kAvatar) / 2 yBy:0];
    [center concat];
    draw_sloth(self.mood, self.level, self.time);
    [NSGraphicsContext restoreGraphicsState];
}

#pragma mark Choices

- (void)listen:(id)sender { tl_choose(TL_COMMAND_MICROPHONE, @""); }
- (void)hold:(id)sender { tl_choose(self.paused ? TL_COMMAND_RESUME : TL_COMMAND_PAUSE, @""); }
- (void)halt:(id)sender { tl_choose(TL_COMMAND_STOP, @""); }
- (void)hide:(id)sender { tl_widget_show(0); }

- (void)type:(id)sender {
    if (gAskPanel.visible) {
        [gAskPanel orderOut:nil];
        return;
    }
    gAskField.stringValue = @"";
    place_around();
    [gAskPanel makeKeyAndOrderFront:nil];
    [gAskPanel makeFirstResponder:gAskField];
}

- (BOOL)control:(NSControl *)control textView:(NSTextView *)view doCommandBySelector:(SEL)command {
    if (command == @selector(insertNewline:)) {
        NSString *text = gAskField.stringValue;
        [gAskPanel orderOut:nil];
        if (text.length > 0) tl_choose(TL_COMMAND_SAY, text);
        return YES;
    }
    if (command == @selector(cancelOperation:)) {
        [gAskPanel orderOut:nil];
        return YES;
    }
    return NO;
}

- (NSMenu *)menuForEvent:(NSEvent *)event {
    NSMenu *menu = [[[NSMenu alloc] init] autorelease];
    [menu addItemWithTitle:@"Hide Widget" action:@selector(hide:) keyEquivalent:@""].target = self;
    return menu;
}

// A click on the sloth is a click on its microphone; a drag moves it.
- (void)mouseDown:(NSEvent *)event {
    self.grabbed = event.locationInWindow;
    self.dragged = NO;
}

- (void)mouseDragged:(NSEvent *)event {
    NSPoint at = NSEvent.mouseLocation;
    NSPoint origin = NSMakePoint(at.x - self.grabbed.x, at.y - self.grabbed.y);
    if (!self.dragged && hypot(origin.x - self.window.frame.origin.x, origin.y - self.window.frame.origin.y) < 4) return;
    self.dragged = YES;
    [self.window setFrameOrigin:origin];
    place_around();
}

- (void)mouseUp:(NSEvent *)event {
    if (!self.dragged && self.canListen) [self listen:nil];
}

- (void)updateTrackingAreas {
    [super updateTrackingAreas];
    for (NSTrackingArea *area in [[self.trackingAreas copy] autorelease]) [self removeTrackingArea:area];
    [self addTrackingArea:[[[NSTrackingArea alloc]
                              initWithRect:self.bounds
                                   options:NSTrackingMouseEnteredAndExited | NSTrackingActiveAlways
                                     owner:self
                                  userInfo:nil] autorelease]];
}

- (void)mouseEntered:(NSEvent *)event {
    self.hovering = YES;
    [self arrange];
}

- (void)mouseExited:(NSEvent *)event {
    self.hovering = NO;
    [self arrange];
}

#pragma mark For people who can't see it

- (BOOL)isAccessibilityElement { return YES; }
- (NSAccessibilityRole)accessibilityRole { return NSAccessibilityGroupRole; }
- (NSString *)accessibilityLabel { return [@"TooLazy, " stringByAppendingString:mood_name(self.mood)]; }
- (id)accessibilityValue { return self.caption; }

@end

#pragma mark - Showing it

static NSPanel *bare_panel(Class kind, NSRect frame) {
    NSPanel *panel = [[kind alloc] initWithContentRect:frame
                                             styleMask:NSWindowStyleMaskBorderless | NSWindowStyleMaskNonactivatingPanel
                                               backing:NSBackingStoreBuffered
                                                 defer:YES];
    panel.level = NSStatusWindowLevel;
    panel.backgroundColor = NSColor.clearColor;
    panel.opaque = NO;
    panel.hidesOnDeactivate = NO;
    panel.releasedWhenClosed = NO;
    panel.collectionBehavior = NSWindowCollectionBehaviorCanJoinAllSpaces | NSWindowCollectionBehaviorFullScreenAuxiliary;
    return panel;
}

// Puts the caption in the middle of the screen, near the top, and the text field at
// the sloth. Neither covers the sloth, or each other.
static void place_around(void) {
    NSRect sloth = gWidgetPanel.frame;
    NSRect screen = (gWidgetPanel.screen ?: NSScreen.screens.firstObject).visibleFrame;

    NSRect caption = gCaptionPanel.frame;
    caption.origin.x = round(NSMidX(screen) - caption.size.width / 2);
    // At the bottom, it stays clear of the "AI in control" badge.
    caption.origin.y = gCaptionLow ? NSMinY(screen) + 80 : NSMaxY(screen) - caption.size.height - 16;
    if (NSIntersectsRect(caption, NSInsetRect(sloth, -8, -8))) {
        caption.origin.y = gCaptionLow ? NSMaxY(sloth) + 8 : NSMinY(sloth) - caption.size.height - 8;
    }
    [gCaptionPanel setFrameOrigin:caption.origin];

    NSRect ask = gAskPanel.frame;
    ask.origin.x = round(NSMidX(sloth) - ask.size.width / 2);
    ask.origin.x = MAX(NSMinX(screen), MIN(ask.origin.x, NSMaxX(screen) - ask.size.width));
    BOOL above = NSMinY(sloth) - ask.size.height - 4 < NSMinY(screen);
    ask.origin.y = above ? NSMaxY(sloth) + 4 : NSMinY(sloth) - ask.size.height - 4;
    if (gCaptionPanel.visible && NSIntersectsRect(ask, NSInsetRect(caption, -4, -4))) {
        ask.origin.y = above ? NSMaxY(caption) + 8 : NSMinY(caption) - ask.size.height - 8;
    }
    [gAskPanel setFrameOrigin:ask.origin];
}

static void show_caption(void) {
    NSString *text = gWidget.caption;
    if (text.length == 0 || !gWantsWidget) {
        [gCaptionPanel orderOut:nil];
        gCaptionLow = NO;
        return;
    }
    if (![gCaption.stringValue isEqualToString:text]) {
        gCaption.stringValue = text;
        // Large enough to read at a glance, unless there's a lot of it.
        gCaption.font = [NSFont systemFontOfSize:text.length > 240 ? 15 : 21 weight:NSFontWeightMedium];
        NSSize size = [gCaption.cell cellSizeForBounds:NSMakeRect(0, 0, kCaptionWidth, kCaptionHeight)];
        size = NSMakeSize(ceil(size.width), MIN(ceil(size.height), kCaptionHeight));
        gCaption.frame = NSMakeRect(22, 12, size.width, size.height);
        [gCaptionPanel setContentSize:NSMakeSize(size.width + 44, size.height + 24)];
        // A pill for one line, and a rounded box for more.
        gCaptionPanel.contentView.layer.cornerRadius = MIN((size.height + 24) / 2, 25);
        [gCaptionPanel invalidateShadow];
    }
    [gCaptionPanel orderFrontRegardless];
    place_around();
}

static void tick(void) {
    gWidget.time += gAnimation.timeInterval;
    [gWidget setNeedsDisplayInRect:NSMakeRect(0, 0, kWidth, kAvatar + 2)];
}

// Moves as much as there's something to show, and not at all for people who asked
// macOS for less motion.
static void animate(void) {
    BOOL still = !gWantsWidget || NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion;
    BOOL calm = gWidget.mood == TL_MOOD_ASLEEP || gWidget.mood == TL_MOOD_PAUSED;
    NSTimeInterval interval = still ? 0 : calm ? 1.0 / 8 : 1.0 / 24;
    if (gAnimation.timeInterval == interval && gAnimation.valid == (interval > 0)) return;
    [gAnimation invalidate];
    [gAnimation release];
    gAnimation = nil;
    if (interval == 0) return;
    gAnimation = [[NSTimer timerWithTimeInterval:interval
                                         repeats:YES
                                           block:^(NSTimer *timer) {
                                               tick();
                                           }] retain];
    gAnimation.tolerance = interval / 4;
    [NSRunLoop.mainRunLoop addTimer:gAnimation forMode:NSRunLoopCommonModes];
}

void tl_widget_init(int can_listen, int can_ask) {
    tl_on_main(^{
        if (gWidget != nil) {
            gWidget.canListen = can_listen != 0;
            gWidget.canAsk = can_ask != 0;
            [gWidget arrange];
            return;
        }
        NSRect screen = NSScreen.screens.firstObject.visibleFrame;
        NSRect frame = NSMakeRect(round(NSMidX(screen) - kWidth / 2), NSMaxY(screen) - kHeight - 4, kWidth, kHeight);
        gWidget = [[TLWidget alloc] initWithFrame:NSMakeRect(0, 0, kWidth, kHeight)];
        gWidget.canListen = can_listen != 0;
        gWidget.canAsk = can_ask != 0;
        gWidgetPanel = bare_panel(TLKeyPanel.class, frame);
        gWidgetPanel.becomesKeyOnlyIfNeeded = YES;
        gWidgetPanel.title = @"TooLazy";
        gWidgetPanel.contentView = gWidget;

        gCaptionPanel = bare_panel(NSPanel.class, NSMakeRect(0, 0, 280, 40));
        gCaptionPanel.ignoresMouseEvents = YES;
        gCaptionPanel.accessibilityElement = NO;  // the sloth says the same
        NSView *bubble = [[[NSView alloc] initWithFrame:NSMakeRect(0, 0, 280, 40)] autorelease];
        bubble.wantsLayer = YES;
        bubble.layer.backgroundColor = NSColor.blackColor.CGColor;
        gCaption = [[NSTextField wrappingLabelWithString:@""] retain];
        gCaption.preferredMaxLayoutWidth = kCaptionWidth;
        gCaption.textColor = NSColor.whiteColor;
        gCaption.selectable = NO;
        [bubble addSubview:gCaption];
        gCaptionPanel.contentView = bubble;

        gAskPanel = bare_panel(TLKeyPanel.class, NSMakeRect(0, 0, 280, 36));
        gAskPanel.title = @"Ask TooLazy";
        gAskField = [[NSTextField alloc] initWithFrame:NSMakeRect(4, 4, 272, 28)];
        gAskField.placeholderString = @"What should I do?";
        gAskField.font = [NSFont systemFontOfSize:14];
        gAskField.bezelStyle = NSTextFieldRoundedBezel;
        gAskField.accessibilityLabel = @"What should TooLazy do?";
        gAskField.delegate = gWidget;
        NSView *holder = [[[NSView alloc] initWithFrame:NSMakeRect(0, 0, 280, 36)] autorelease];
        [holder addSubview:gAskField];
        gAskPanel.contentView = holder;
        tl_widget_state rest = {0};
        [gWidget apply:&rest];
    });
    tl_widget_show(1);
}

void tl_widget_show(int visible) {
    tl_on_main(^{
        if (gWidget == nil) return;
        gWantsWidget = visible ? YES : NO;
        if (visible) {
            [gWidgetPanel orderFrontRegardless];
        } else {
            [gWidgetPanel orderOut:nil];
            [gAskPanel orderOut:nil];
        }
        show_caption();
        animate();
    });
}

int tl_widget_visible(void) { return gWantsWidget ? 1 : 0; }

void tl_widget_set(const tl_widget_state *state) {
    tl_on_main(^{
        if (gWidget == nil) return;
        int before = gWidget.mood;
        [gWidget apply:state];
        // The AI's own typing must never end up in our text field.
        if (state->mood == TL_MOOD_ACTING && gAskPanel.visible) [gAskPanel orderOut:nil];
        show_caption();
        animate();
        if (before != gWidget.mood) {
            NSAccessibilityPostNotification(gWidget, NSAccessibilityTitleChangedNotification);
        }
    });
}

int tl_widget_avoid(double x, double y) {
    if (!gWantsWidget) return 0;
    __block int moved = 0;
    tl_on_main(^{
        NSPoint at = NSMakePoint(x, NSMaxY(NSScreen.screens.firstObject.frame) - y);
        BOOL (^covered)(NSPanel *) = ^BOOL(NSPanel *panel) {
            return panel.visible && NSPointInRect(at, NSInsetRect(panel.frame, -8, -8));
        };
        if (covered(gWidgetPanel) || covered(gAskPanel)) {
            moved = 1;
            // To the other side of the same display.
            NSRect screen = (gWidgetPanel.screen ?: NSScreen.screens.firstObject).visibleFrame;
            NSPoint origin = gWidgetPanel.frame.origin;
            origin.x = at.x > NSMidX(screen) ? NSMinX(screen) + 16 : NSMaxX(screen) - kWidth - 16;
            [gWidgetPanel setFrameOrigin:origin];
            place_around();
        }
        // It stays in the middle, so it goes to the other end. That's checked last,
        // because it takes the sloth's place when that leaves.
        if (covered(gCaptionPanel)) {
            moved = 1;
            gCaptionLow = !gCaptionLow;
            place_around();
        }
    });
    return moved;
}

int tl_widget_render(const tl_widget_state *state, double time, int width, int height, unsigned char *dst) {
    if (state == NULL || dst == NULL || width <= 0 || height <= 0) return 0;
    __block int ok = 0;
    tl_on_main(^{
        TLWidget *widget = [[[TLWidget alloc] initWithFrame:NSMakeRect(0, 0, kWidth, kHeight)] autorelease];
        NSWindow *window = [[[NSWindow alloc] initWithContentRect:widget.frame
                                                        styleMask:NSWindowStyleMaskBorderless
                                                          backing:NSBackingStoreBuffered
                                                            defer:YES] autorelease];
        window.releasedWhenClosed = NO;
        window.contentView = widget;
        widget.canListen = widget.canAsk = widget.hovering = YES;
        widget.time = time;
        [widget apply:state];

        CGColorSpaceRef space = CGColorSpaceCreateWithName(kCGColorSpaceSRGB);
        CGContextRef context = CGBitmapContextCreate(dst, (size_t)width, (size_t)height, 8, (size_t)width * 4, space,
                                                     (CGBitmapInfo)kCGImageAlphaPremultipliedLast);
        CGColorSpaceRelease(space);
        if (context == NULL) return;
        CGContextTranslateCTM(context, 0, height);
        CGContextScaleCTM(context, width / kWidth, -height / kHeight);
        [NSGraphicsContext saveGraphicsState];
        NSGraphicsContext.currentContext = [NSGraphicsContext graphicsContextWithCGContext:context flipped:YES];
        [widget drawRect:widget.bounds];
        for (NSView *button in widget.subviews) {
            if (button.hidden) continue;
            [NSGraphicsContext saveGraphicsState];
            NSAffineTransform *to = [NSAffineTransform transform];
            [to translateXBy:button.frame.origin.x yBy:button.frame.origin.y];
            [to concat];
            [button drawRect:button.bounds];
            [NSGraphicsContext restoreGraphicsState];
        }
        [NSGraphicsContext restoreGraphicsState];
        CGContextRelease(context);
        ok = 1;
    });
    return ok;
}

#pragma mark - The paw beside the pointer

@interface TLPaw : NSView
@property(nonatomic) double ripple;  // how far a click's ring has spread, 0 to 1
@end

@implementation TLPaw
- (BOOL)isFlipped { return YES; }
- (void)drawRect:(NSRect)dirtyRect {
    CGFloat middle = NSMidX(self.bounds);
    if (self.ripple > 0 && self.ripple < 1) {
        CGFloat size = 12 + self.ripple * 44;
        NSBezierPath *ring = [NSBezierPath bezierPathWithOvalInRect:NSMakeRect(middle - size / 2, middle - size / 2, size, size)];
        ring.lineWidth = 3;
        [[shade(0xF08A24) colorWithAlphaComponent:1 - self.ripple] setStroke];
        [ring stroke];
    }
    oval(middle, middle, 26, 26, [shade(0xF08A24) colorWithAlphaComponent:0.28]);
    // A high-contrast pointer. Its tip is the exact action target.
    NSBezierPath *arrow = [NSBezierPath bezierPath];
    [arrow moveToPoint:NSMakePoint(middle, middle)];
    [arrow lineToPoint:NSMakePoint(middle + 4, middle + 23)];
    [arrow lineToPoint:NSMakePoint(middle + 10, middle + 16)];
    [arrow lineToPoint:NSMakePoint(middle + 16, middle + 27)];
    [arrow lineToPoint:NSMakePoint(middle + 22, middle + 24)];
    [arrow lineToPoint:NSMakePoint(middle + 16, middle + 13)];
    [arrow lineToPoint:NSMakePoint(middle + 25, middle + 12)];
    [arrow closePath];
    arrow.lineJoinStyle = NSLineJoinStyleRound;
    arrow.lineWidth = 5;
    [shade(0x2B1D16) setStroke];
    [arrow stroke];
    arrow.lineWidth = 3;
    [NSColor.whiteColor setStroke];
    [arrow stroke];
    [shade(0xF08A24) setFill];
    [arrow fill];
    oval(middle - 17, middle + 20, 17, 15, shade(0xA58467));
    for (int claw = 0; claw < 3; claw++) {
        curve(NSMakePoint(middle - 11 - claw * 5, middle + 15 - claw), NSMakePoint(middle - 9 - claw * 5, middle + 12 - claw),
              NSMakePoint(middle - 8 - claw * 5, middle + 10 - claw), NSMakePoint(middle - 8 - claw * 5, middle + 8 - claw), 2.5,
              shade(0x2B1D16));
    }
}
@end

static const CGFloat kPaw = 64;
static const NSTimeInterval kGlide = 0.12;
static NSPanel *gPawPanel = nil;
static TLPaw *gPaw = nil;
static NSUInteger gPawMoves = 0;

static void show_paw(double x, double y, BOOL click) {
    dispatch_async(dispatch_get_main_queue(), ^{
        if (gPawPanel == nil) {
            gPaw = [[TLPaw alloc] initWithFrame:NSMakeRect(0, 0, kPaw, kPaw)];
            gPawPanel = bare_panel(NSPanel.class, gPaw.frame);
            gPawPanel.level = NSScreenSaverWindowLevel;
            gPawPanel.ignoresMouseEvents = YES;
            gPawPanel.accessibilityElement = NO;
            gPawPanel.contentView = gPaw;
        }
        double top = NSMaxY(NSScreen.screens.firstObject.frame);
        NSRect place = NSMakeRect(x - kPaw / 2, top - y - kPaw / 2, kPaw, kPaw);
        // It glides, so the eye can follow. The real pointer doesn't wait for it.
        BOOL glides = gPawPanel.visible && !NSWorkspace.sharedWorkspace.accessibilityDisplayShouldReduceMotion;
        [NSAnimationContext beginGrouping];
        NSAnimationContext.currentContext.duration = glides ? kGlide : 0;
        [gPawPanel.animator setFrame:place display:YES];
        [NSAnimationContext endGrouping];
        [gPawPanel orderFrontRegardless];
        NSUInteger move = ++gPawMoves;
        int64_t arrival = glides ? (int64_t)(kGlide * NSEC_PER_SEC) : 0;
        for (int step = 1; click && step <= 12; step++) {
            dispatch_after(dispatch_time(DISPATCH_TIME_NOW, arrival + step * 25 * (int64_t)NSEC_PER_MSEC), dispatch_get_main_queue(), ^{
                gPaw.ripple = step / 12.0;
                gPaw.needsDisplay = YES;
            });
        }
        // It's a sign that the AI is using the pointer, so it goes soon after.
        dispatch_after(dispatch_time(DISPATCH_TIME_NOW, 3000 * NSEC_PER_MSEC), dispatch_get_main_queue(), ^{
            if (move == gPawMoves) [gPawPanel orderOut:nil];
        });
    });
}

void tl_companion_move(double x, double y) { show_paw(x, y, NO); }
void tl_companion_click(double x, double y) { show_paw(x, y, YES); }

void tl_companion_hide(void) {
    dispatch_async(dispatch_get_main_queue(), ^{
        [gPawPanel orderOut:nil];
    });
}
