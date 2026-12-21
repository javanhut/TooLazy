// mac.h — the whole C ABI between Go and macOS.
//
// cgo parses this as plain C, so nothing here may use Objective-C syntax.
// The .m files that implement it include this header with __OBJC__ defined and
// get the frameworks on top.
#ifndef TOOLAZY_MAC_H
#define TOOLAZY_MAC_H

#include <stdbool.h>
#include <stddef.h>
#include <stdint.h>

#ifdef __OBJC__
#import <AppKit/AppKit.h>
#import <ApplicationServices/ApplicationServices.h>
#import <Carbon/Carbon.h>
#import <CoreGraphics/CoreGraphics.h>
#import <CoreVideo/CoreVideo.h>
#import <ScreenCaptureKit/ScreenCaptureKit.h>
#else
#include <ApplicationServices/ApplicationServices.h>
#include <Carbon/Carbon.h>
#include <CoreGraphics/CoreGraphics.h>
#include <CoreVideo/CoreVideo.h>
#endif

#define TL_NAME_MAX 512
#define TL_PATH_MAX 4096
#define TL_ROLE_MAX 64
#define TL_LABEL_MAX 1024
#define TL_VALUE_MAX 8192

// MARK: Lifecycle

// Creates NSApplication as an accessory app. Call on the main thread before
// tl_run, and before any overlay or approval call.
void tl_prepare(void);

// Runs the application loop. Never returns. Call on the main thread.
void tl_run(void);

// MARK: Permissions

int tl_trusted_ax(void);
int tl_trusted_screen(void);
void tl_request_ax(void);
void tl_request_screen(void);
// Starts this process over as its own app, with the same process id and files, so
// permissions go to it instead of to the app that started it. Only returns, with an
// errno, if that fails. arguments ends with NULL.
int tl_restart(const char *path, char *const *arguments);
// The name of the app that started us, whose permissions ours are
// unless tl_restart changed that. 0 if unknown.
int tl_launcher(char *out, int capacity);
// Shows a message, and waits until the person has read it.
void tl_alert(const char *text);
// Opens System Settings at a page of Privacy & Security, such as "Microphone".
void tl_open_privacy(const char *page);
// Shows our app's icon beside System Settings, for the person to drag into the list
// there. text says what it's for. Does nothing unless we run from an app bundle.
// The person's drag only arrives while tl_run is running.
void tl_guide_show(const char *text);
void tl_guide_hide(void);

// MARK: Display

typedef struct {
    uint32_t id;
    double x, y, w, h;  // global points, origin at the main display's top left
    double scale;       // pixels per point
    int main;
} tl_display;
// Fills out with the displays that are on, the main one first. Returns how many
// were written.
int tl_displays(tl_display *out, int capacity);

// MARK: Core Foundation

CFTypeRef tl_cf_retain(CFTypeRef value);
void tl_cf_release(CFTypeRef value);
int tl_cf_count(CFTypeRef array);
// Borrowed: do not release. NULL when out of range.
CFTypeRef tl_cf_at(CFTypeRef array, int index);
uintptr_t tl_cf_hash(CFTypeRef value);
int tl_cf_same(CFTypeRef a, CFTypeRef b);

// MARK: Accessibility

// All of these return +1 retained, or NULL.
CFTypeRef tl_ax_app(int pid);
CFTypeRef tl_ax_focused_window(CFTypeRef app);
CFTypeRef tl_ax_windows(CFTypeRef app);
CFTypeRef tl_ax_focused_element(CFTypeRef app);
CFTypeRef tl_ax_default_button(CFTypeRef window);
// The dialog that has to be answered before the window can be used: a sheet on
// it, or the window itself if it is modal.
CFTypeRef tl_ax_dialog(CFTypeRef window);
CFTypeRef tl_ax_hit_test(double x, double y);
CFTypeRef tl_ax_parent(CFTypeRef element);

CFTypeRef tl_ax_children(CFTypeRef element);

// How long to wait for an app to answer, for every element we ask about.
void tl_ax_set_timeout(float seconds);
void tl_ax_enable_manual_accessibility(CFTypeRef element);
int tl_ax_pid(CFTypeRef element);
// Re-reads the element's position and size; 1 if both were there.
int tl_ax_frame(CFTypeRef element, double *x, double *y, double *w, double *h);

// Everything one traversal step needs, read in a single round trip.
typedef struct {
    int has_frame;
    double x, y, w, h;
    int selected;
    int enabled;
    int focused;
    int secure;  // a password field
    char role[TL_ROLE_MAX];
    char subrole[TL_ROLE_MAX];
    // label is the title, else description, else placeholder.
    char label[TL_LABEL_MAX];
    // value is the text, or the number written out. Never a password.
    char value[TL_VALUE_MAX];
} tl_element;

// children, unless NULL, receives the visible rows if there are any, else the
// children: an array retained +1, or NULL.
void tl_ax_read(CFTypeRef element, tl_element *out, CFTypeRef *children);

// The control at or above an element, within six levels: something that acts when
// clicked, going by its role or by the actions it offers. found is 0 when there
// is none, because clicking plain text does nothing.
typedef struct {
    int found;
    char role[TL_ROLE_MAX];
    // label is what the control and the things inside it say.
    char label[2 * TL_LABEL_MAX];
    // hints are what it says nowhere visible: its help and its identifiers.
    char hints[2 * TL_LABEL_MAX];
} tl_control;
void tl_ax_control(CFTypeRef element, tl_control *out);

// 1 if either element is inside the other, or they are the same.
int tl_ax_related(CFTypeRef a, CFTypeRef b);
// 1 if the element is part of a web page.
int tl_ax_in_web(CFTypeRef element);

// MARK: Keyboard

// Loads the user's keyboard layout. Must run on the main thread.
int tl_keyboard_load(void);
// The bytes a key types with or without Shift; 0 when it types nothing.
int tl_key_char(uint16_t code, int shift, char *out, int capacity);

// MARK: Input

void tl_mouse_move(double x, double y);
void tl_mouse_down(double x, double y, int right, int clicks);
void tl_mouse_up(double x, double y, int right, int clicks);
void tl_mouse_drag(double x, double y);
void tl_scroll(double dx, double dy);
void tl_key(uint16_t code, uint64_t flags, int down);
// Types one character's UTF-16 units, pressing and releasing once.
int tl_caret(CFTypeRef element, double *x, double *y);
int tl_insert_text(CFTypeRef element, const uint16_t *units, int count);
void tl_type_utf16(const uint16_t *units, int count);
// Splits text into characters as a person sees them, so an emoji made of several
// code points stays whole. lengths needs room for count entries and receives the
// units in each. Returns how many there are.
int tl_characters(const uint16_t *units, int count, int *lengths);
// Lets go of any mouse button or key we are still holding down.
void tl_release_held(void);

// MARK: The person's own input

// Starts watching real input. 1 on success. Without it there is no way for the
// person to interrupt, so the engine refuses to act when it fails.
int tl_user_start(void);
// 1 while that watch is working. macOS can switch it off; this turns it back on.
int tl_user_watching(void);
// Does what pressing Escape twice does.
void tl_user_stop(void);
// Seconds since the person last touched the mouse or keyboard.
double tl_user_idle_seconds(void);
// 0 means carry on, 1 means they stopped the AI, 2 means they took over.
int tl_user_check(double since);
void tl_user_resume(void);

// MARK: Screen capture

// Starts streaming a display into a width x height image, unless that is already
// running; a different display or size replaces the current stream. pids limits it to those apps, so none means an empty picture;
// a count of -1 captures everything but our own windows. 1 on success, else error
// says why.
int tl_screen_start(uint32_t display, const int *pids, int count, int width, int height, char *error, int capacity);
// Re-reads running apps, needed after one launches while capturing. 1 on success.
int tl_screen_refresh(const int *pids, int count, char *error, int capacity);
// Stops streaming and drops the newest frame, so nothing captured so far is used again.
void tl_screen_stop(void);
// Copies the newest frame into dst as tightly packed RGBA. 1 on success, 0 if
// there is none of that size.
int tl_read_pixels(const unsigned char *data, int length, char *out, int capacity);
int tl_screen_copy(unsigned char *dst, int width, int height);
// When the screen last changed, as seconds since 1970; 0 if it never has.
double tl_screen_last_change(void);

// MARK: Overlay

void tl_overlay_init(void);
void tl_overlay_active(int active);
// Moves the drawing to a display, given its area in global points.
void tl_overlay_place(double x, double y, double w, double h);
// kind: 0 circle (x,y,w,h), 1 arrow (x,y), 2 text (x,y), 3 box (x,y,w,h),
// 4 line or 5 connector (from x,y to x+w,y+h).
typedef struct {
    int kind;
    double x, y, w, h;
    const char *label;
    const char *color, *fill, *background, *font;
    double font_size, stroke_width;
} tl_mark;
// Replaces the drawing.
void tl_overlay_show(const tl_mark *marks, int count);
// Draws marks the way the overlay does into a width x height RGBA image, for a
// display of that size. 1 on success. Needs no permission and shows nothing.
int tl_overlay_render(const tl_mark *marks, int count, int active, int width, int height, unsigned char *dst);

// Replaces the notes: small windows the person can drag and close.
void tl_notes_show(const tl_mark *notes, int count);
int tl_notes_count(void);

// Asks the person. Starts the prompt and returns at once; the click comes back
// through tl_approve_poll, because blocking here would stop it arriving. always,
// unless NULL or empty, is the title of a third button.
void tl_approve_start(const char *title, const char *detail, const char *always, double timeout);
// 0 waiting, 1 allowed, 2 declined or timed out, 3 the third button. Any answer
// closes the prompt.
int tl_approve_poll(void);
// Closes the prompt without an answer.
void tl_approve_cancel(void);

// MARK: Status menu

enum { TL_COMMAND_NONE, TL_COMMAND_PAUSE, TL_COMMAND_RESUME, TL_COMMAND_STOP, TL_COMMAND_ADD, TL_COMMAND_CLEAR,
       TL_COMMAND_MICROPHONE, TL_COMMAND_SAY, TL_COMMAND_MODEL, TL_COMMAND_NEWS, TL_COMMAND_CHECKING };

// Puts TooLazy in the menu bar. can_queue adds the task queue to the menu,
// and can_switch the choice of another model.
void tl_status_init(int can_queue, int can_switch);
// symbol is the menu bar's text; state and task are the first lines of the menu.
void tl_status_set(const char *symbol, const char *state, const char *task, int paused, const char *const *queue,
                   int count);
// Offers a newer version in the menu, unless it's "", and says whether TooLazy checks
// for them. Until the first call the menu has nothing about versions.
void tl_status_version(const char *latest, int checking);
// The oldest choice the person made in the menu that hasn't been returned yet.
// text receives the task for TL_COMMAND_ADD.
int tl_status_poll(char *text, int capacity);

// MARK: Voice

// Whether the person allowed it, without asking them: 0 not asked yet, 1 denied or
// restricted, 2 allowed.
int tl_microphone_permission(void);
// Have macOS ask the person. They return at once.
void tl_request_microphone(void);
// MARK: Raw audio, for models that listen and speak themselves
//
// Everything is one channel of 16-bit samples, TL_AUDIO_RATE a second.

#define TL_AUDIO_RATE 24000

// microphone: 1 to record too, asking for permission if needed. 0 is failure, and
// error says why; 1 is started; 2 is started, but the microphone may pick up what
// is played. Starting again with another choice replaces the first.
int tl_audio_start(int microphone, int playback, char *error, int capacity);
void tl_audio_stop(void);
// Takes up to capacity recorded samples and returns how many.
int tl_audio_read(int16_t *out, int capacity);
// Queues samples to play.
void tl_audio_play(const int16_t *samples, int count);
// How many of the samples queued since the last flush have been heard, and how many
// were queued.
void tl_audio_position(int64_t *played, int64_t *queued);
// Stops playing and forgets what's queued.
void tl_audio_flush(void);
// Plays into memory instead of the loudspeaker, for tests.
int tl_audio_start_offline(void);
// Renders count samples of what would be played. 1 on success.
int tl_audio_render(int16_t *out, int count);

// MARK: Pointer

// Draws the AI's companion to the pointer at a place, and shows a click there.
// These return at once.
void tl_companion_move(double x, double y);
void tl_companion_click(double x, double y);
void tl_companion_hide(void);

// MARK: Widget

enum {
    TL_MOOD_ASLEEP, TL_MOOD_LISTENING, TL_MOOD_THINKING, TL_MOOD_ACTING, TL_MOOD_ASKING, TL_MOOD_SPEAKING, TL_MOOD_PAUSED
};
typedef struct {
    int mood;
    int microphone;  // on
    int working;     // there is a task to pause or stop
    int paused;
    double level;    // how loud the person is, from 0 to 1
    const char *caption;
} tl_widget_state;

// Shows the widget. can_listen adds the microphone, can_ask a place to type.
void tl_widget_init(int can_listen, int can_ask);
void tl_widget_set(const tl_widget_state *state);
// Whether the person can see it, and letting them choose.
int tl_widget_visible(void);
void tl_widget_show(int visible);
// Moves the widget out of the way if it's at a point. 1 if it was.
int tl_widget_avoid(double x, double y);
// Draws the widget into a width x height RGBA image, time seconds into its
// animation. 1 on success. Needs no permission and shows nothing.
int tl_widget_render(const tl_widget_state *state, double time, int width, int height, unsigned char *dst);

// MARK: Apps

typedef struct {
    int pid;
    char name[TL_NAME_MAX];
    char bundle[TL_NAME_MAX];
    char path[TL_PATH_MAX];
} tl_app;

// The app in front. 1 if there is one.
int tl_app_front(tl_app *out);
// The app with a process id. 1 if there is one.
int tl_app_pid(int pid, tl_app *out);
// A running app matching the name, bundle identity or file name. 1 if found.
int tl_app_named(const char *name, tl_app *out);
// Finds an app on disk by name or bundle identity. 1 if found.
int tl_app_find(const char *name, char *out, int capacity);
// Opens the bundle at path and waits for it to be running. 1 if it started, else
// error says why.
int tl_app_launch(const char *path, tl_app *out, char *error, int capacity);
// Pids of running apps matching any of names. Returns how many,
// which can be more than fit in capacity.
int tl_app_pids(const char *const *names, int count, int *out, int capacity);

// MARK: Keychain

// Whether a secret was saved. Never has macOS ask the person.
int tl_secret_exists(const char *name);
// Reads a secret, which the caller frees. NULL if there's none. These two return 0, or
// what went wrong, for tl_secret_problem.
int tl_secret_read(const char *name, char **value);
// Replaces a secret. An empty value removes it.
int tl_secret_save(const char *name, const char *value);
// Says what went wrong. The caller frees it.
char *tl_secret_problem(int status);

#endif  // TOOLAZY_MAC_H
