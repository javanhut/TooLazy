// Core Foundation and Accessibility: one batched read per element, so a
// traversal is one round trip to the app rather than thirteen.
#import <Foundation/Foundation.h>

#include <stdio.h>
#include <string.h>

#include "mac.h"
#include "tl_internal.h"

// MARK: Core Foundation

CFTypeRef tl_cf_retain(CFTypeRef value) { return value == NULL ? NULL : CFRetain(value); }

void tl_cf_release(CFTypeRef value) {
    if (value != NULL) CFRelease(value);
}

static int is_array(CFTypeRef value) {
    return value != NULL && CFGetTypeID(value) == CFArrayGetTypeID();
}

int tl_cf_count(CFTypeRef array) {
    return is_array(array) ? (int)CFArrayGetCount((CFArrayRef)array) : 0;
}

CFTypeRef tl_cf_at(CFTypeRef array, int index) {
    if (!is_array(array) || index < 0 || index >= tl_cf_count(array)) return NULL;
    return CFArrayGetValueAtIndex((CFArrayRef)array, index);
}

uintptr_t tl_cf_hash(CFTypeRef value) { return value == NULL ? 0 : (uintptr_t)CFHash(value); }

int tl_cf_same(CFTypeRef a, CFTypeRef b) {
    if (a == NULL || b == NULL) return 0;
    return CFEqual(a, b) ? 1 : 0;
}

// Keeps as much as fits, cutting between characters.
static void copy_string(CFTypeRef value, char *out, size_t capacity) {
    if (out == NULL || capacity == 0) return;
    out[0] = '\0';
    if (value == NULL || CFGetTypeID(value) != CFStringGetTypeID()) return;
    // Composed, so that an accented word always compares equal to itself. Only a
    // bounded part, because a document can be huge.
    CFIndex length = MIN(CFStringGetLength((CFStringRef)value), (CFIndex)capacity);
    CFStringRef part = CFStringCreateWithSubstring(NULL, (CFStringRef)value, CFRangeMake(0, length));
    if (part == NULL) return;
    CFMutableStringRef text = CFStringCreateMutableCopy(NULL, 0, part);
    CFRelease(part);
    if (text == NULL) return;
    CFStringNormalize(text, kCFStringNormalizationFormC);
    CFIndex used = 0;
    CFStringGetBytes(text, CFRangeMake(0, CFStringGetLength(text)), kCFStringEncodingUTF8, '?', false, (UInt8 *)out,
                     (CFIndex)capacity - 1, &used);
    out[used] = '\0';
    CFRelease(text);
}

// MARK: Accessibility

static CFTypeRef copy_attribute(CFTypeRef element, CFStringRef attribute) {
    if (element == NULL || CFGetTypeID(element) != AXUIElementGetTypeID() || attribute == NULL) return NULL;
    CFTypeRef value = NULL;
    if (AXUIElementCopyAttributeValue((AXUIElementRef)element, attribute, &value) != kAXErrorSuccess) return NULL;
    return value;  // retained by the copy
}

CFTypeRef tl_ax_app(int pid) { return AXUIElementCreateApplication((pid_t)pid); }

CFTypeRef tl_ax_focused_window(CFTypeRef app) { return copy_attribute(app, kAXFocusedWindowAttribute); }

CFTypeRef tl_ax_windows(CFTypeRef app) { return copy_attribute(app, kAXWindowsAttribute); }

CFTypeRef tl_ax_focused_element(CFTypeRef app) { return copy_attribute(app, kAXFocusedUIElementAttribute); }

// Text ranges and their bounds are in the focused app's own coordinate system
// and global screen points respectively. A caret can have zero width.
int tl_caret(CFTypeRef element, double *x, double *y) {
    CFTypeRef range = copy_attribute(element, kAXSelectedTextRangeAttribute);
    if (range == NULL) return 0;
    CFTypeRef bounds = NULL;
    AXError status = AXUIElementCopyParameterizedAttributeValue(
        (AXUIElementRef)element, kAXBoundsForRangeParameterizedAttribute, range, &bounds);
    CFRelease(range);
    if (status != kAXErrorSuccess || bounds == NULL) return 0;
    CGRect rect;
    BOOL valid = CFGetTypeID(bounds) == AXValueGetTypeID() &&
                 AXValueGetValue((AXValueRef)bounds, kAXValueCGRectType, &rect) && rect.size.height > 0;
    CFRelease(bounds);
    if (!valid) return 0;
    *x = CGRectGetMinX(rect);
    *y = CGRectGetMaxY(rect);
    return 1;
}

// 0 means unsupported. Once a write was attempted, never retry with
// keystrokes on timeout: the app could already have inserted the text.
int tl_insert_text(CFTypeRef element, const uint16_t *units, int count) {
    if (element == NULL || units == NULL || count <= 0) return 0;
    AXUIElementRef field = (AXUIElementRef)element;
    Boolean writable = false;
    if (AXUIElementIsAttributeSettable(field, kAXSelectedTextAttribute, &writable) != kAXErrorSuccess ||
        !writable) return 0;
    CFStringRef text = CFStringCreateWithCharacters(NULL, units, count);
    if (text == NULL) return -1;
    AXError result = AXUIElementSetAttributeValue(field, kAXSelectedTextAttribute, text);
    CFRelease(text);
    return result == kAXErrorSuccess ? 1 : -1;
}

CFTypeRef tl_ax_parent(CFTypeRef element) { return copy_attribute(element, kAXParentAttribute); }

CFTypeRef tl_ax_children(CFTypeRef element) { return copy_attribute(element, kAXChildrenAttribute); }

CFTypeRef tl_ax_default_button(CFTypeRef window) { return copy_attribute(window, kAXDefaultButtonAttribute); }

static int is_role(CFTypeRef element, CFStringRef wanted) {
    CFTypeRef role = copy_attribute(element, kAXRoleAttribute);
    int same = role != NULL && CFEqual(role, wanted);
    if (role != NULL) CFRelease(role);
    return same;
}

CFTypeRef tl_ax_dialog(CFTypeRef window) {
    if (window == NULL) return NULL;
    CFTypeRef children = tl_ax_children(window);
    for (int index = 0; index < tl_cf_count(children); index++) {
        CFTypeRef child = tl_cf_at(children, index);
        if (is_role(child, kAXSheetRole)) {
            CFRetain(child);
            CFRelease(children);
            return child;
        }
    }
    if (children != NULL) CFRelease(children);

    CFTypeRef modal = copy_attribute(window, kAXModalAttribute);
    CFTypeRef subrole = copy_attribute(window, kAXSubroleAttribute);
    int blocks = (modal != NULL && CFEqual(modal, kCFBooleanTrue)) ||
                 (subrole != NULL && CFEqual(subrole, kAXSystemDialogSubrole)) || is_role(window, kAXSheetRole);
    if (modal != NULL) CFRelease(modal);
    if (subrole != NULL) CFRelease(subrole);
    return blocks ? CFRetain(window) : NULL;
}

void tl_ax_set_timeout(float seconds) {
    AXUIElementRef system = AXUIElementCreateSystemWide();
    if (system == NULL) return;
    AXUIElementSetMessagingTimeout(system, seconds);
    CFRelease(system);
}

void tl_ax_enable_manual_accessibility(CFTypeRef element) {
    if (element == NULL) return;
    // Chromium and Electron only build their accessibility tree when asked.
    AXUIElementSetAttributeValue((AXUIElementRef)element, CFSTR("AXManualAccessibility"), kCFBooleanTrue);
}

CFTypeRef tl_ax_hit_test(double x, double y) {
    AXUIElementRef system = AXUIElementCreateSystemWide();
    if (system == NULL) return NULL;
    AXUIElementRef found = NULL;
    AXError status = AXUIElementCopyElementAtPosition(system, (float)x, (float)y, &found);
    CFRelease(system);
    if (status != kAXErrorSuccess) return NULL;
    return found;
}

int tl_ax_pid(CFTypeRef element) {
    if (element == NULL || CFGetTypeID(element) != AXUIElementGetTypeID()) return 0;
    pid_t pid = 0;
    if (AXUIElementGetPid((AXUIElementRef)element, &pid) != kAXErrorSuccess) return 0;
    return (int)pid;
}

static int read_frame(CFTypeRef position, CFTypeRef size, double *x, double *y, double *w, double *h) {
    if (position == NULL || size == NULL) return 0;
    if (CFGetTypeID(position) != AXValueGetTypeID() || CFGetTypeID(size) != AXValueGetTypeID()) return 0;
    CGPoint origin;
    CGSize extent;
    if (!AXValueGetValue((AXValueRef)position, kAXValueCGPointType, &origin)) return 0;
    if (!AXValueGetValue((AXValueRef)size, kAXValueCGSizeType, &extent)) return 0;
    *x = origin.x;
    *y = origin.y;
    *w = extent.width;
    *h = extent.height;
    return 1;
}

int tl_ax_frame(CFTypeRef element, double *x, double *y, double *w, double *h) {
    CFTypeRef position = copy_attribute(element, kAXPositionAttribute);
    CFTypeRef size = copy_attribute(element, kAXSizeAttribute);
    int ok = read_frame(position, size, x, y, w, h);
    if (position != NULL) CFRelease(position);
    if (size != NULL) CFRelease(size);
    return ok;
}

// An attribute the element lacks comes back as an error value, not NULL, so the
// type has to be checked before reading it.
static int read_bool(CFTypeRef value, int fallback) {
    if (value == NULL || CFGetTypeID(value) != CFBooleanGetTypeID()) return fallback;
    return CFBooleanGetValue((CFBooleanRef)value) ? 1 : 0;
}

static int is_blank(const char *text) { return text[strspn(text, " \t\r\n")] == '\0'; }

void tl_ax_read(CFTypeRef element, tl_element *out, CFTypeRef *children) {
    if (children != NULL) *children = NULL;
    if (out == NULL) return;
    memset(out, 0, sizeof(*out));
    if (element == NULL || CFGetTypeID(element) != AXUIElementGetTypeID()) return;

    // The values come back in this order.
    const void *names[] = {
        kAXRoleAttribute, kAXSubroleAttribute, kAXTitleAttribute, kAXDescriptionAttribute,
        kAXValueAttribute, kAXPositionAttribute, kAXSizeAttribute, kAXEnabledAttribute,
        kAXFocusedAttribute, kAXPlaceholderValueAttribute, kAXSelectedAttribute,
        kAXVisibleRowsAttribute, kAXChildrenAttribute,
    };
    // The last two can be long, so only ask for them when they're wanted.
    const CFIndex count = (CFIndex)(sizeof(names) / sizeof(names[0])) - (children == NULL ? 2 : 0);
    CFArrayRef nameList = CFArrayCreate(NULL, names, count, &kCFTypeArrayCallBacks);
    if (nameList == NULL) return;

    CFArrayRef values = NULL;
    AXError status = AXUIElementCopyMultipleAttributeValues((AXUIElementRef)element, nameList, 0, &values);
    CFRelease(nameList);
    if (status != kAXErrorSuccess || values == NULL) return;
    if (CFArrayGetCount(values) != count) {
        CFRelease(values);
        return;
    }

    CFTypeRef role = CFArrayGetValueAtIndex(values, 0);
    CFTypeRef subrole = CFArrayGetValueAtIndex(values, 1);
    CFTypeRef title = CFArrayGetValueAtIndex(values, 2);
    CFTypeRef description = CFArrayGetValueAtIndex(values, 3);
    CFTypeRef value = CFArrayGetValueAtIndex(values, 4);
    CFTypeRef position = CFArrayGetValueAtIndex(values, 5);
    CFTypeRef size = CFArrayGetValueAtIndex(values, 6);
    CFTypeRef enabled = CFArrayGetValueAtIndex(values, 7);
    CFTypeRef focused = CFArrayGetValueAtIndex(values, 8);
    CFTypeRef placeholder = CFArrayGetValueAtIndex(values, 9);
    CFTypeRef selected = CFArrayGetValueAtIndex(values, 10);

    out->has_frame = read_frame(position, size, &out->x, &out->y, &out->w, &out->h);
    out->enabled = read_bool(enabled, 1);
    out->focused = read_bool(focused, 0);
    out->selected = read_bool(selected, 0);

    copy_string(role, out->role, sizeof(out->role));
    copy_string(subrole, out->subrole, sizeof(out->subrole));
    out->secure = CFEqual(subrole, kAXSecureTextFieldSubrole) ? 1 : 0;

    // The label is the first of title, description and placeholder that says
    // something.
    CFTypeRef labels[3] = {title, description, placeholder};
    for (int index = 0; index < 3 && is_blank(out->label); index++) {
        copy_string(labels[index], out->label, sizeof(out->label));
    }

    // A password field's contents must never be sent to the model.
    if (out->secure) {
        tl_copy(out->value, sizeof(out->value), "(hidden)");
    } else if (CFGetTypeID(value) == CFStringGetTypeID()) {
        copy_string(value, out->value, sizeof(out->value));
    } else if (CFGetTypeID(value) == CFNumberGetTypeID() || CFGetTypeID(value) == CFBooleanGetTypeID()) {
        @autoreleasepool {
            tl_copy(out->value, sizeof(out->value), ((NSNumber *)value).stringValue.UTF8String);
        }
    }

    if (children != NULL) {
        CFTypeRef rows = CFArrayGetValueAtIndex(values, 11);
        CFTypeRef all = CFArrayGetValueAtIndex(values, 12);
        if (is_array(rows)) {
            *children = CFRetain(rows);
        } else if (is_array(all)) {
            *children = CFRetain(all);
        }
    }

    CFRelease(values);
}

static const char *const tl_controls[] = {
    "AXButton", "AXMenuItem", "AXMenuBarItem", "AXLink", "AXPopUpButton",
    "AXMenuButton", "AXCheckBox", "AXRadioButton", "AXDisclosureTriangle",
};

static int is_control(const char *role) {
    if (role == NULL) return 0;
    for (size_t index = 0; index < sizeof(tl_controls) / sizeof(tl_controls[0]); index++) {
        if (strcmp(role, tl_controls[index]) == 0) return 1;
    }
    return 0;
}

// Whether an element says it can be pressed. Web pages and custom interfaces make
// buttons out of anything, so the role alone isn't enough.
static int is_pressable(CFTypeRef element) {
    CFArrayRef actions = NULL;
    if (AXUIElementCopyActionNames((AXUIElementRef)element, &actions) != kAXErrorSuccess || actions == NULL) return 0;
    int found = CFArrayContainsValue(actions, CFRangeMake(0, CFArrayGetCount(actions)), kAXPressAction) ? 1 : 0;
    CFRelease(actions);
    return found;
}

// Adds a part to a space-separated text, if it says anything.
static void append(char *text, size_t capacity, const char *part) {
    if (is_blank(part)) return;
    size_t used = strlen(text);
    if (used > 0 && used + 1 < capacity) {
        text[used++] = ' ';
        text[used] = '\0';
    }
    tl_copy(text + used, capacity - used, part);
}

static void append_attribute(char *text, size_t capacity, CFTypeRef element, CFStringRef attribute) {
    char part[TL_LABEL_MAX];
    CFTypeRef value = copy_attribute(element, attribute);
    copy_string(value, part, sizeof(part));
    if (value != NULL) CFRelease(value);
    append(text, capacity, part);
}

// The caller owns what comes back, and gives up its hold on the element.
static CFTypeRef move_up(CFTypeRef element) {
    CFTypeRef parent = copy_attribute(element, kAXParentAttribute);
    CFRelease(element);
    return parent;
}

void tl_ax_control(CFTypeRef element, tl_control *out) {
    if (out == NULL) return;
    memset(out, 0, sizeof(*out));
    // Clicks often land on the text or icon inside a button, so walk up.
    CFTypeRef current = tl_cf_retain(element);
    for (int depth = 0; depth < 6 && current != NULL; depth++) {
        tl_element info;
        tl_ax_read(current, &info, NULL);
        if (strcmp(info.role, "AXWindow") == 0 || strcmp(info.role, "AXWebArea") == 0 ||
            strcmp(info.role, "AXApplication") == 0) {
            break;
        }
        // Text contributes what it says; other things contribute their label.
        append(out->label, sizeof(out->label), strcmp(info.role, "AXStaticText") == 0 ? info.value : info.label);
        if (is_control(info.role) || is_pressable(current)) {
            out->found = 1;
            tl_copy(out->role, sizeof(out->role), info.role);
            CFStringRef hidden[] = {kAXDescriptionAttribute, kAXHelpAttribute, kAXIdentifierAttribute,
                                    CFSTR("AXDOMIdentifier")};
            for (size_t index = 0; index < sizeof(hidden) / sizeof(hidden[0]); index++) {
                append_attribute(out->hints, sizeof(out->hints), current, hidden[index]);
            }
            CFRelease(current);
            return;
        }
        current = move_up(current);
    }
    tl_cf_release(current);
    // No control above the point: clicking plain text triggers nothing.
    out->label[0] = '\0';
}

static int is_inside(CFTypeRef element, CFTypeRef container) {
    CFTypeRef current = tl_cf_retain(element);
    for (int depth = 0; depth < 12 && current != NULL; depth++) {
        if (CFEqual(current, container)) {
            CFRelease(current);
            return 1;
        }
        current = move_up(current);
    }
    tl_cf_release(current);
    return 0;
}

int tl_ax_related(CFTypeRef a, CFTypeRef b) {
    if (a == NULL || b == NULL) return 0;
    return is_inside(a, b) || is_inside(b, a);
}

int tl_ax_in_web(CFTypeRef element) {
    CFTypeRef current = tl_cf_retain(element);
    for (int depth = 0; depth < 40 && current != NULL; depth++) {
        // Browsers give every element of a page this one, so it usually ends here.
        CFTypeRef classes = copy_attribute(current, CFSTR("AXDOMClassList"));
        int found = classes != NULL || is_role(current, CFSTR("AXWebArea"));
        if (classes != NULL) CFRelease(classes);
        if (found) {
            CFRelease(current);
            return 1;
        }
        current = move_up(current);
    }
    tl_cf_release(current);
    return 0;
}
