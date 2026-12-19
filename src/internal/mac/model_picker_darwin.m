#import <AppKit/AppKit.h>
#include <string.h>
#include "tl_internal.h"

char *tl_choose_model(const char *host, const char *models) {
    __block char *chosen = NULL;
    tl_on_main(^{
        NSAlert *alert = [[NSAlert alloc] init];
        alert.messageText = @"Choose a model for TooLazy";
        NSString *server = [NSString stringWithUTF8String:host];
        NSComboBox *box = [[NSComboBox alloc] initWithFrame:NSMakeRect(0, 0, 340, 26)];
        box.placeholderString = @"Model ID";
        box.accessibilityLabel = @"Model ID";
        if (*models) {
            NSArray *names = [[NSString stringWithUTF8String:models] componentsSeparatedByString:@"\n"];
            [box addItemsWithObjectValues:names];
            [box selectItemAtIndex:0];
            box.stringValue = names.firstObject;
            alert.informativeText = [NSString stringWithFormat:
                @"Choose a model from %@ or type a model ID. Desktop actions require tool calling.", server];
        } else {
            alert.informativeText = [NSString stringWithFormat:
                @"No models listed by %@. Check that the server is running, or type a model ID.", server];
        }
        alert.accessoryView = box;
        [alert addButtonWithTitle:@"Run"];
        [alert addButtonWithTitle:@"Cancel"];
        alert.window.initialFirstResponder = box;
        [NSApp activateIgnoringOtherApps:YES];
        while ([alert runModal] == NSAlertFirstButtonReturn) {
            NSString *model = [box.stringValue stringByTrimmingCharactersInSet:
                NSCharacterSet.whitespaceAndNewlineCharacterSet];
            if (model.length > 0) {
                chosen = strdup(model.UTF8String);
                break;
            }
            alert.informativeText = @"Choose a model or enter a model ID to continue.";
        }
        [box release];
        [alert release];
    });
    return chosen;
}
