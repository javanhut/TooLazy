#import <AppKit/AppKit.h>

#include <string.h>

#include "native.h"

static NSString *text_of(const char *text) { return [NSString stringWithUTF8String:text] ?: @""; }

static NSAlert *new_alert(const char *title, const char *detail) {
    NSAlert *alert = [[[NSAlert alloc] init] autorelease];
    alert.messageText = text_of(title);
    alert.informativeText = text_of(detail);
    return alert;
}

// Gives the focus back after, because tasks are about the app the person was using.
static NSModalResponse run(NSAlert *alert) {
    NSRunningApplication *previous = NSWorkspace.sharedWorkspace.frontmostApplication;
    [NSApp activateIgnoringOtherApps:YES];
    NSModalResponse answer = [alert runModal];
    [previous activateWithOptions:0];
    return answer;
}

// Asks with a field to fill in, and returns what's in it.
static char *ask_with(NSAlert *alert, NSTextField *field, const char *button) {
    field.accessibilityLabel = alert.messageText;
    alert.accessoryView = field;
    [alert addButtonWithTitle:text_of(button)];
    [alert addButtonWithTitle:@"Cancel"];
    alert.window.initialFirstResponder = field;
    if (run(alert) != NSAlertFirstButtonReturn) return NULL;
    NSString *text =
        [field.stringValue stringByTrimmingCharactersInSet:NSCharacterSet.whitespaceAndNewlineCharacterSet];
    return text.length > 0 ? strdup(text.UTF8String) : NULL;
}

char *tl_ask(const char *title, const char *detail, const char *suggestions, const char *first, const char *button) {
    __block char *answer = NULL;
    dispatch_sync(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            NSComboBox *box = [[[NSComboBox alloc] initWithFrame:NSMakeRect(0, 0, 340, 26)] autorelease];
            if (*suggestions) [box addItemsWithObjectValues:[text_of(suggestions) componentsSeparatedByString:@"\n"]];
            box.stringValue = text_of(first);
            answer = ask_with(new_alert(title, detail), box, button);
        }
    });
    return answer;
}

char *tl_ask_secret(const char *title, const char *detail, const char *button) {
    __block char *answer = NULL;
    dispatch_sync(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            NSSecureTextField *field =
                [[[NSSecureTextField alloc] initWithFrame:NSMakeRect(0, 0, 340, 24)] autorelease];
            answer = ask_with(new_alert(title, detail), field, button);
            field.stringValue = @"";
        }
    });
    return answer;
}

int tl_confirm(const char *title, const char *detail, const char *button) {
    __block int yes = 0;
    dispatch_sync(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            NSAlert *alert = new_alert(title, detail);
            [alert addButtonWithTitle:text_of(button)];
            [alert addButtonWithTitle:@"Cancel"];
            yes = run(alert) == NSAlertFirstButtonReturn;
        }
    });
    return yes;
}

void tl_tell(const char *title, const char *detail) {
    dispatch_sync(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            run(new_alert(title, detail));
        }
    });
}

char *tl_running_apps(void) {
    __block char *names = NULL;
    dispatch_sync(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            NSMutableArray<NSString *> *found = [NSMutableArray array];
            for (NSRunningApplication *app in NSWorkspace.sharedWorkspace.runningApplications) {
                if (app.activationPolicy == NSApplicationActivationPolicyRegular && app.localizedName.length > 0) {
                    [found addObject:app.localizedName];
                }
            }
            [found sortUsingSelector:@selector(localizedCaseInsensitiveCompare:)];
            names = strdup([found componentsJoinedByString:@"\n"].UTF8String);
        }
    });
    return names;
}

void tl_edit_menu(void) {
    dispatch_sync(dispatch_get_main_queue(), ^{
        @autoreleasepool {
            NSMenu *edit = [[[NSMenu alloc] initWithTitle:@"Edit"] autorelease];
            [edit addItemWithTitle:@"Cut" action:@selector(cut:) keyEquivalent:@"x"];
            [edit addItemWithTitle:@"Copy" action:@selector(copy:) keyEquivalent:@"c"];
            [edit addItemWithTitle:@"Paste" action:@selector(paste:) keyEquivalent:@"v"];
            [edit addItemWithTitle:@"Select All" action:@selector(selectAll:) keyEquivalent:@"a"];
            NSMenu *bar = [[[NSMenu alloc] init] autorelease];
            [bar addItemWithTitle:@"" action:nil keyEquivalent:@""];  // the app's own menu
            [bar addItemWithTitle:@"Edit" action:nil keyEquivalent:@""].submenu = edit;
            NSApp.mainMenu = bar;
        }
    });
}
