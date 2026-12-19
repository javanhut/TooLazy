// The user's own keyboard layout. Key codes are physical positions, so a
// shortcut only produces the right character with the layout actually in use.
#import <AppKit/AppKit.h>
#import <Carbon/Carbon.h>

#include <string.h>

#include "mac.h"
#include "tl_internal.h"

// TISCopyCurrentASCIICapableKeyboardLayoutInputSource must run on the main
// thread, so the layout is fetched there and kept for later translations.
static CFDataRef layoutData = NULL;

static void load_layout(void) {
    if (layoutData != NULL) {
        CFRelease(layoutData);
        layoutData = NULL;
    }
    TISInputSourceRef source = TISCopyCurrentASCIICapableKeyboardLayoutInputSource();
    if (source == NULL) return;
    CFTypeRef property = TISGetInputSourceProperty(source, kTISPropertyUnicodeKeyLayoutData);
    if (property != NULL) layoutData = (CFDataRef)CFRetain(property);
    CFRelease(source);
}

int tl_keyboard_load(void) {
    __block int ok = 0;
    tl_on_main(^{
        load_layout();
        ok = layoutData != NULL ? 1 : 0;
    });
    return ok;
}

// Translates one key, with or without Shift, into the characters it types.
// Writes up to capacity bytes to out and returns the byte count.
int tl_key_char(uint16_t code, int shift, char *out, int capacity) {
    if (capacity <= 0) return 0;
    out[0] = '\0';
    __block int written = 0;
    tl_on_main(^{
        if (layoutData == NULL) load_layout();
        if (layoutData == NULL) return;
        const UCKeyboardLayout *layout = (const UCKeyboardLayout *)CFDataGetBytePtr(layoutData);
        if (layout == NULL) return;
        UInt32 deadKeyState = 0;
        UniChar characters[4] = {0};
        UniCharCount length = 0;
        OSStatus status = UCKeyTranslate(layout, code, kUCKeyActionDown, shift ? (shiftKey >> 8) : 0,
                                        LMGetKbdType(), kUCKeyTranslateNoDeadKeysMask, &deadKeyState,
                                        (UniCharCount)(sizeof(characters) / sizeof(characters[0])),
                                        &length, characters);
        if (status != noErr || length == 0) return;
        CFStringRef text = CFStringCreateWithCharacters(NULL, characters, (CFIndex)length);
        if (text == NULL) return;
        // The caller only asks for characters a person could type as one key.
        if (!CFStringGetCString(text, out, capacity, kCFStringEncodingUTF8)) out[0] = '\0';
        written = (int)strlen(out);
        CFRelease(text);
    });
    return written;
}
