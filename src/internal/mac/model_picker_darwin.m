#import <AppKit/AppKit.h>
#include <string.h>
#include "tl_internal.h"

void tl_remember_model(const char *model) {
    @autoreleasepool {
        [NSUserDefaults.standardUserDefaults setObject:[NSString stringWithUTF8String:model] forKey:@"model"];
    }
}

char *tl_choose_model(const char *host, const char *models, const char *current) {
    __block char *chosen = NULL;
    tl_on_main(^{
        NSRunningApplication *previous = NSWorkspace.sharedWorkspace.frontmostApplication;
        NSString *using = [NSString stringWithUTF8String:current];
        NSAlert *alert = [[NSAlert alloc] init];
        alert.messageText = @"Choose a model for TooLazy";
        NSString *server = [NSString stringWithUTF8String:host];
        NSComboBox *box = [[NSComboBox alloc] initWithFrame:NSMakeRect(0, 0, 340, 26)];
        box.placeholderString = @"Model ID";
        box.accessibilityLabel = @"Model ID";
        if (*models) {
            NSArray *names = [[NSString stringWithUTF8String:models] componentsSeparatedByString:@"\n"];
            [box addItemsWithObjectValues:names];
            // The one in use, else the last one chosen, else the profile made for TooLazy (see scripts/Modelfile).
            NSString *first = using.length > 0 ? using : [NSUserDefaults.standardUserDefaults stringForKey:@"model"];
            if (first == nil || ![names containsObject:first]) {
                first = names.firstObject;
                for (NSString *each in names) {
                    if ([each hasPrefix:@"toolazy-"]) {
                        first = each;
                        break;
                    }
                }
            }
            [box selectItemWithObjectValue:first];
            box.stringValue = first;
            alert.informativeText = [NSString stringWithFormat:
                @"Choose a model from %@ or type a model ID. Desktop actions require tool calling.", server];
        } else {
            alert.informativeText = [NSString stringWithFormat:
                @"No models listed by %@. Check that the server is running, or type a model ID.", server];
        }
        alert.accessoryView = box;
        [alert addButtonWithTitle:using.length > 0 ? @"Switch" : @"Run"];
        [alert addButtonWithTitle:@"Cancel"];
        alert.window.initialFirstResponder = box;
        [NSApp activateIgnoringOtherApps:YES];
        while ([alert runModal] == NSAlertFirstButtonReturn) {
            NSString *model = [box.stringValue stringByTrimmingCharactersInSet:
                NSCharacterSet.whitespaceAndNewlineCharacterSet];
            if (model.length > 0) {
                chosen = strdup(model.UTF8String);
                [NSUserDefaults.standardUserDefaults setObject:model forKey:@"model"];
                break;
            }
            alert.informativeText = @"Choose a model or enter a model ID to continue.";
        }
        [box release];
        [alert release];
        [previous activateWithOptions:0];  // tasks are about the app the person was using
    });
    return chosen;
}
