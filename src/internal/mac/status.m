// The menu bar item: what the AI is doing, and the person's controls over it.
#import <AppKit/AppKit.h>

#include <signal.h>

#include "mac.h"
#include "tl_internal.h"

static NSStatusItem *gItem = nil;
static BOOL gCanQueue = NO, gCanSwitch = NO;
// These stay while the rest of the menu is made anew. They're hidden until there's
// something to say.
static NSMenuItem *gLatest = nil, *gChecking = nil;
// What the person chose and Go hasn't collected yet: @[command, text].
static NSMutableArray<NSArray *> *gCommands = nil;

void tl_choose(int command, NSString *text) {
    @synchronized(gCommands) {
        [gCommands addObject:@[ @(command), text ]];
    }
}

@interface TLMenuTarget : NSObject
@end

@implementation TLMenuTarget

- (void)choose:(NSMenuItem *)sender {
    tl_choose((int)sender.tag, @"");
}

- (void)toggleWidget:(id)sender {
    tl_widget_show(!tl_widget_visible());
}

// The same way out as from outside, which lets go of any button or key held down.
- (void)quit:(id)sender {
    kill(getpid(), SIGTERM);
}

// Typing needs the focus, so this is the one place TooLazy takes it, and it gives
// it back after.
- (void)addTask:(id)sender {
    NSRunningApplication *previous = NSWorkspace.sharedWorkspace.frontmostApplication;
    NSAlert *alert = [[[NSAlert alloc] init] autorelease];
    alert.messageText = @"What should I do next?";
    alert.informativeText = @"It runs after the tasks already waiting.";
    [alert addButtonWithTitle:@"Add Task"];
    [alert addButtonWithTitle:@"Cancel"];
    NSTextField *field = [[[NSTextField alloc] initWithFrame:NSMakeRect(0, 0, 320, 24)] autorelease];
    alert.accessoryView = field;
    alert.window.initialFirstResponder = field;
    [NSApp activateIgnoringOtherApps:YES];
    if ([alert runModal] == NSAlertFirstButtonReturn && field.stringValue.length > 0) {
        tl_choose(TL_COMMAND_ADD, field.stringValue);
    }
    [previous activateWithOptions:0];
}

@end

static TLMenuTarget *gTarget = nil;

static NSString *text_of(const char *text) {
    NSString *copied = text == NULL ? nil : [NSString stringWithUTF8String:text];
    return copied ?: @"";
}

static void add_line(NSMenu *menu, NSString *text) {
    if (text.length == 0) return;
    [menu addItemWithTitle:text action:nil keyEquivalent:@""].enabled = NO;
}

static NSMenuItem *add_choice(NSMenu *menu, NSString *title, int command) {
    NSMenuItem *item = [menu addItemWithTitle:title action:@selector(choose:) keyEquivalent:@""];
    item.target = gTarget;
    item.tag = command;
    return item;
}

static void add_version(NSMenu *menu) {
    [menu addItem:gLatest];
    [menu addItem:gChecking];
}

void tl_status_init(int can_queue, int can_switch) {
    tl_on_main(^{
        if (gItem != nil) return;
        gCommands = [[NSMutableArray alloc] init];
        gTarget = [[TLMenuTarget alloc] init];
        gCanQueue = can_queue ? YES : NO;
        gCanSwitch = can_switch ? YES : NO;
        gItem = [[NSStatusBar.systemStatusBar statusItemWithLength:NSVariableStatusItemLength] retain];
        gItem.menu = [[[NSMenu alloc] init] autorelease];
        gItem.menu.autoenablesItems = NO;
        gLatest = [add_choice(gItem.menu, @"", TL_COMMAND_NEWS) retain];
        gChecking = [add_choice(gItem.menu, @"Check for Updates Daily", TL_COMMAND_CHECKING) retain];
        gLatest.hidden = gChecking.hidden = YES;
    });
}

void tl_status_set(const char *symbol, const char *state, const char *task, int paused, const char *const *queue,
                   int count) {
    // The caller waits for this block, so its strings are safe to read inside.
    tl_on_main(^{
        if (gItem == nil) return;
        gItem.button.title = text_of(symbol);
        NSMenu *menu = gItem.menu;
        [menu removeAllItems];
        add_line(menu, text_of(state));
        add_line(menu, text_of(task));
        [menu addItem:NSMenuItem.separatorItem];
        add_choice(menu, paused ? @"Resume" : @"Pause", paused ? TL_COMMAND_RESUME : TL_COMMAND_PAUSE);
        add_choice(menu, @"Stop", TL_COMMAND_STOP);
        NSString *widget = tl_widget_visible() ? @"Hide Widget" : @"Show Widget";
        [menu addItemWithTitle:widget action:@selector(toggleWidget:) keyEquivalent:@""].target = gTarget;
        if (!gCanQueue) {
            add_version(menu);
            return;
        }
        [menu addItem:NSMenuItem.separatorItem];
        for (int index = 0; index < count; index++) {
            add_line(menu, [NSString stringWithFormat:@"%d. %@", index + 1, text_of(queue[index])]);
        }
        [menu addItemWithTitle:@"Add Task…" action:@selector(addTask:) keyEquivalent:@""].target = gTarget;
        if (count > 0) add_choice(menu, @"Clear Waiting Tasks", TL_COMMAND_CLEAR);
        [menu addItem:NSMenuItem.separatorItem];
        if (gCanSwitch) add_choice(menu, @"Switch Model…", TL_COMMAND_MODEL);
        add_version(menu);
        [menu addItemWithTitle:@"Quit TooLazy" action:@selector(quit:) keyEquivalent:@""].target = gTarget;
    });
}

void tl_status_version(const char *latest, int checking) {
    tl_on_main(^{
        if (gItem == nil) return;
        NSString *version = text_of(latest);
        gLatest.title = [NSString stringWithFormat:@"Version %@ Is Available…", version];
        gLatest.hidden = version.length == 0;
        gChecking.state = checking ? NSControlStateValueOn : NSControlStateValueOff;
        gChecking.hidden = NO;
    });
}

int tl_status_poll(char *text, int capacity) {
    if (gCommands == nil) return TL_COMMAND_NONE;
    @autoreleasepool {
        @synchronized(gCommands) {
            if (gCommands.count == 0) return TL_COMMAND_NONE;
            NSArray *oldest = gCommands.firstObject;
            int command = [oldest[0] intValue];
            tl_copy(text, (size_t)capacity, [oldest[1] UTF8String]);
            [gCommands removeObjectAtIndex:0];
            return command;
        }
    }
}
