//go:build darwin

package mac

import (
	"github.com/ebitengine/purego"
	"os"
	"path/filepath"
	"unsafe"
)

// These structs match the external UI host v1 ABI. The host copies all
// buffers before returning. Strings returned by it use the system allocator.
type nativeDisplay struct {
	id    uint32
	x     float64
	y     float64
	w     float64
	h     float64
	scale float64
	main  int32
}
type nativeElement struct {
	has_frame int32
	x         float64
	y         float64
	w         float64
	h         float64
	selected  int32
	enabled   int32
	focused   int32
	secure    int32
	role      [TL_ROLE_MAX]byte
	subrole   [TL_ROLE_MAX]byte
	label     [TL_LABEL_MAX]byte
	value     [TL_VALUE_MAX]byte
}
type nativeControl struct {
	found int32
	role  [TL_ROLE_MAX]byte
	label [2 * TL_LABEL_MAX]byte
	hints [2 * TL_LABEL_MAX]byte
}
type nativeMark struct {
	kind         int32
	x            float64
	y            float64
	w            float64
	h            float64
	label        *byte
	color        *byte
	fill         *byte
	background   *byte
	font         *byte
	font_size    float64
	stroke_width float64
	inside       int32
}
type nativeWidgetState struct {
	mood       int32
	microphone int32
	working    int32
	paused     int32
	level      float64
	caption    *byte
}
type nativeApp struct {
	pid    int32
	name   [TL_NAME_MAX]byte
	bundle [TL_NAME_MAX]byte
	path   [TL_PATH_MAX]byte
}

const TL_NAME_MAX = 512
const TL_PATH_MAX = 4096
const TL_ROLE_MAX = 64
const TL_LABEL_MAX = 1024
const TL_VALUE_MAX = 8192
const TL_AUDIO_RATE = 24000
const TL_COMMAND_NONE = 0
const TL_COMMAND_PAUSE = 1
const TL_COMMAND_RESUME = 2
const TL_COMMAND_STOP = 3
const TL_COMMAND_ADD = 4
const TL_COMMAND_CLEAR = 5
const TL_COMMAND_MICROPHONE = 6
const TL_COMMAND_SAY = 7
const TL_COMMAND_MODEL = 8
const TL_COMMAND_NEWS = 9
const TL_COMMAND_CHECKING = 10
const TL_MOOD_ASLEEP = 0
const TL_MOOD_LISTENING = 1
const TL_MOOD_THINKING = 2
const TL_MOOD_ACTING = 3
const TL_MOOD_ASKING = 4
const TL_MOOD_SPEAKING = 5
const TL_MOOD_PAUSED = 6

var (
	nativePrepare                     func()
	nativeRun                         func()
	nativeTrustedAx                   func() int32
	nativeTrustedScreen               func() int32
	nativeRequestAx                   func()
	nativeRequestScreen               func()
	nativeRestart                     func(*byte, **byte) int32
	nativeLauncher                    func(*byte, int32) int32
	nativeAlert                       func(*byte)
	nativeOpenPrivacy                 func(*byte)
	nativeOpenVoiceControl            func()
	nativeGuideShow                   func(*byte)
	nativeGuideHide                   func()
	nativeDisplays                    func(*nativeDisplay, int32) int32
	nativeCfRetain                    func(uintptr) uintptr
	nativeCfRelease                   func(uintptr)
	nativeCfCount                     func(uintptr) int32
	nativeCfAt                        func(uintptr, int32) uintptr
	nativeCfHash                      func(uintptr) uintptr
	nativeCfSame                      func(uintptr, uintptr) int32
	nativeAxApp                       func(int32) uintptr
	nativeAxFocusedWindow             func(uintptr) uintptr
	nativeAxWindows                   func(uintptr) uintptr
	nativeAxFocusedElement            func(uintptr) uintptr
	nativeAxDefaultButton             func(uintptr) uintptr
	nativeAxDialog                    func(uintptr) uintptr
	nativeAxHitTest                   func(float64, float64) uintptr
	nativeAxParent                    func(uintptr) uintptr
	nativeAxChildren                  func(uintptr) uintptr
	nativeAxSetTimeout                func(float32)
	nativeAxEnableManualAccessibility func(uintptr)
	nativeAxPid                       func(uintptr) int32
	nativeAxFrame                     func(uintptr, *float64, *float64, *float64, *float64) int32
	nativeAxRead                      func(uintptr, *nativeElement, *uintptr)
	nativeAxControl                   func(uintptr, *nativeControl)
	nativeAxRelated                   func(uintptr, uintptr) int32
	nativeAxInWeb                     func(uintptr) int32
	nativeKeyboardLoad                func() int32
	nativeKeyChar                     func(uint16, int32, *byte, int32) int32
	nativeMouseMove                   func(float64, float64)
	nativeMouseDown                   func(float64, float64, int32, int32)
	nativeMouseUp                     func(float64, float64, int32, int32)
	nativeMouseDrag                   func(float64, float64)
	nativeScroll                      func(float64, float64)
	nativeKey                         func(uint16, uint64, int32)
	nativeCaret                       func(uintptr, *float64, *float64) int32
	nativeInsertText                  func(uintptr, *uint16, int32) int32
	nativeTypeUtf16                   func(*uint16, int32)
	nativeCharacters                  func(*uint16, int32, *int32) int32
	nativeReleaseHeld                 func()
	nativeUserStart                   func() int32
	nativeUserWatching                func() int32
	nativeUserStop                    func()
	nativeUserIdleSeconds             func() float64
	nativeUserCheck                   func(float64) int32
	nativeUserResume                  func()
	nativeScreenStart                 func(uint32, *int32, int32, int32, int32, *byte, int32) int32
	nativeScreenRefresh               func(*int32, int32, *byte, int32) int32
	nativeScreenStop                  func()
	nativeReadPixels                  func(*byte, int32, *byte, int32) int32
	nativeScreenCopy                  func(*byte, int32, int32) int32
	nativeScreenLastChange            func() float64
	nativeNotesShow                   func(*nativeMark, int32)
	nativeNotesCount                  func() int32
	nativeApproveStart                func(*byte, *byte, *byte, float64)
	nativeApprovePoll                 func() int32
	nativeApproveCancel               func()
	nativeStatusInit                  func(int32, int32)
	nativeStatusSet                   func(*byte, *byte, *byte, int32, **byte, int32)
	nativeStatusVersion               func(*byte, int32)
	nativeStatusPoll                  func(*byte, int32) int32
	nativeMicrophonePermission        func() int32
	nativeRequestMicrophone           func()
	nativeAudioStart                  func(int32, int32, *byte, int32) int32
	nativeAudioStop                   func()
	nativeAudioRead                   func(*int16, int32) int32
	nativeAudioPlay                   func(*int16, int32)
	nativeAudioPosition               func(*int64, *int64)
	nativeAudioFlush                  func()
	nativeAudioStartOffline           func() int32
	nativeAudioRender                 func(*int16, int32) int32
	nativeCompanionMove               func(float64, float64)
	nativeCompanionClick              func(float64, float64)
	nativeCompanionHide               func()
	nativeWidgetInit                  func(int32, int32)
	nativeWidgetSet                   func(*nativeWidgetState)
	nativeWidgetVisible               func() int32
	nativeWidgetShow                  func(int32)
	nativeCaptionStyle                func(*byte, float64, int32, int32, *byte, int32) int32
	nativeWidgetAvoid                 func(float64, float64) int32
	nativeWidgetRender                func(*nativeWidgetState, float64, int32, int32, *byte) int32
	nativeAppFront                    func(*nativeApp) int32
	nativeAppPid                      func(int32, *nativeApp) int32
	nativeAppNamed                    func(*byte, *nativeApp) int32
	nativeAppFind                     func(*byte, *byte, int32) int32
	nativeAppLaunch                   func(*byte, *nativeApp, *byte, int32) int32
	nativeAppPids                     func(**byte, int32, *int32, int32) int32
	nativeAppsOpen                    func(*byte, int32)
	nativeSecretExists                func(*byte) int32
	nativeSecretRead                  func(*byte, **byte) int32
	nativeSecretSave                  func(*byte, *byte) int32
	nativeSecretProblem               func(int32) *byte
	nativeChooseModel                 func(*byte, *byte, *byte) *byte
	nativeRememberModel               func(*byte)
)
var freeHost func(unsafe.Pointer)

func init() {
	home, err := os.UserHomeDir()
	if err != nil {
		panic(err)
	}
	path := filepath.Join(home, "Library", "Application Support", "TooLazy", "Host", "TooLazyUI-v1.dylib")
	h, err := purego.Dlopen(path, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		panic("Install the external TooLazy UI host v1: " + err.Error())
	}
	purego.RegisterLibFunc(&freeHost, purego.RTLD_DEFAULT, "free")
	purego.RegisterLibFunc(&nativePrepare, h, "tl_prepare")
	purego.RegisterLibFunc(&nativeRun, h, "tl_run")
	purego.RegisterLibFunc(&nativeTrustedAx, h, "tl_trusted_ax")
	purego.RegisterLibFunc(&nativeTrustedScreen, h, "tl_trusted_screen")
	purego.RegisterLibFunc(&nativeRequestAx, h, "tl_request_ax")
	purego.RegisterLibFunc(&nativeRequestScreen, h, "tl_request_screen")
	purego.RegisterLibFunc(&nativeRestart, h, "tl_restart")
	purego.RegisterLibFunc(&nativeLauncher, h, "tl_launcher")
	purego.RegisterLibFunc(&nativeAlert, h, "tl_alert")
	purego.RegisterLibFunc(&nativeOpenPrivacy, h, "tl_open_privacy")
	purego.RegisterLibFunc(&nativeOpenVoiceControl, h, "tl_open_voice_control")
	purego.RegisterLibFunc(&nativeGuideShow, h, "tl_guide_show")
	purego.RegisterLibFunc(&nativeGuideHide, h, "tl_guide_hide")
	purego.RegisterLibFunc(&nativeDisplays, h, "tl_displays")
	purego.RegisterLibFunc(&nativeCfRetain, h, "tl_cf_retain")
	purego.RegisterLibFunc(&nativeCfRelease, h, "tl_cf_release")
	purego.RegisterLibFunc(&nativeCfCount, h, "tl_cf_count")
	purego.RegisterLibFunc(&nativeCfAt, h, "tl_cf_at")
	purego.RegisterLibFunc(&nativeCfHash, h, "tl_cf_hash")
	purego.RegisterLibFunc(&nativeCfSame, h, "tl_cf_same")
	purego.RegisterLibFunc(&nativeAxApp, h, "tl_ax_app")
	purego.RegisterLibFunc(&nativeAxFocusedWindow, h, "tl_ax_focused_window")
	purego.RegisterLibFunc(&nativeAxWindows, h, "tl_ax_windows")
	purego.RegisterLibFunc(&nativeAxFocusedElement, h, "tl_ax_focused_element")
	purego.RegisterLibFunc(&nativeAxDefaultButton, h, "tl_ax_default_button")
	purego.RegisterLibFunc(&nativeAxDialog, h, "tl_ax_dialog")
	purego.RegisterLibFunc(&nativeAxHitTest, h, "tl_ax_hit_test")
	purego.RegisterLibFunc(&nativeAxParent, h, "tl_ax_parent")
	purego.RegisterLibFunc(&nativeAxChildren, h, "tl_ax_children")
	purego.RegisterLibFunc(&nativeAxSetTimeout, h, "tl_ax_set_timeout")
	purego.RegisterLibFunc(&nativeAxEnableManualAccessibility, h, "tl_ax_enable_manual_accessibility")
	purego.RegisterLibFunc(&nativeAxPid, h, "tl_ax_pid")
	purego.RegisterLibFunc(&nativeAxFrame, h, "tl_ax_frame")
	purego.RegisterLibFunc(&nativeAxRead, h, "tl_ax_read")
	purego.RegisterLibFunc(&nativeAxControl, h, "tl_ax_control")
	purego.RegisterLibFunc(&nativeAxRelated, h, "tl_ax_related")
	purego.RegisterLibFunc(&nativeAxInWeb, h, "tl_ax_in_web")
	purego.RegisterLibFunc(&nativeKeyboardLoad, h, "tl_keyboard_load")
	purego.RegisterLibFunc(&nativeKeyChar, h, "tl_key_char")
	purego.RegisterLibFunc(&nativeMouseMove, h, "tl_mouse_move")
	purego.RegisterLibFunc(&nativeMouseDown, h, "tl_mouse_down")
	purego.RegisterLibFunc(&nativeMouseUp, h, "tl_mouse_up")
	purego.RegisterLibFunc(&nativeMouseDrag, h, "tl_mouse_drag")
	purego.RegisterLibFunc(&nativeScroll, h, "tl_scroll")
	purego.RegisterLibFunc(&nativeKey, h, "tl_key")
	purego.RegisterLibFunc(&nativeCaret, h, "tl_caret")
	purego.RegisterLibFunc(&nativeInsertText, h, "tl_insert_text")
	purego.RegisterLibFunc(&nativeTypeUtf16, h, "tl_type_utf16")
	purego.RegisterLibFunc(&nativeCharacters, h, "tl_characters")
	purego.RegisterLibFunc(&nativeReleaseHeld, h, "tl_release_held")
	purego.RegisterLibFunc(&nativeUserStart, h, "tl_user_start")
	purego.RegisterLibFunc(&nativeUserWatching, h, "tl_user_watching")
	purego.RegisterLibFunc(&nativeUserStop, h, "tl_user_stop")
	purego.RegisterLibFunc(&nativeUserIdleSeconds, h, "tl_user_idle_seconds")
	purego.RegisterLibFunc(&nativeUserCheck, h, "tl_user_check")
	purego.RegisterLibFunc(&nativeUserResume, h, "tl_user_resume")
	purego.RegisterLibFunc(&nativeScreenStart, h, "tl_screen_start")
	purego.RegisterLibFunc(&nativeScreenRefresh, h, "tl_screen_refresh")
	purego.RegisterLibFunc(&nativeScreenStop, h, "tl_screen_stop")
	purego.RegisterLibFunc(&nativeReadPixels, h, "tl_read_pixels")
	purego.RegisterLibFunc(&nativeScreenCopy, h, "tl_screen_copy")
	purego.RegisterLibFunc(&nativeScreenLastChange, h, "tl_screen_last_change")
	purego.RegisterLibFunc(&nativeNotesShow, h, "tl_notes_show")
	purego.RegisterLibFunc(&nativeNotesCount, h, "tl_notes_count")
	purego.RegisterLibFunc(&nativeApproveStart, h, "tl_approve_start")
	purego.RegisterLibFunc(&nativeApprovePoll, h, "tl_approve_poll")
	purego.RegisterLibFunc(&nativeApproveCancel, h, "tl_approve_cancel")
	purego.RegisterLibFunc(&nativeStatusInit, h, "tl_status_init")
	purego.RegisterLibFunc(&nativeStatusSet, h, "tl_status_set")
	purego.RegisterLibFunc(&nativeStatusVersion, h, "tl_status_version")
	purego.RegisterLibFunc(&nativeStatusPoll, h, "tl_status_poll")
	purego.RegisterLibFunc(&nativeMicrophonePermission, h, "tl_microphone_permission")
	purego.RegisterLibFunc(&nativeRequestMicrophone, h, "tl_request_microphone")
	purego.RegisterLibFunc(&nativeAudioStart, h, "tl_audio_start")
	purego.RegisterLibFunc(&nativeAudioStop, h, "tl_audio_stop")
	purego.RegisterLibFunc(&nativeAudioRead, h, "tl_audio_read")
	purego.RegisterLibFunc(&nativeAudioPlay, h, "tl_audio_play")
	purego.RegisterLibFunc(&nativeAudioPosition, h, "tl_audio_position")
	purego.RegisterLibFunc(&nativeAudioFlush, h, "tl_audio_flush")
	purego.RegisterLibFunc(&nativeAudioStartOffline, h, "tl_audio_start_offline")
	purego.RegisterLibFunc(&nativeAudioRender, h, "tl_audio_render")
	purego.RegisterLibFunc(&nativeCompanionMove, h, "tl_companion_move")
	purego.RegisterLibFunc(&nativeCompanionClick, h, "tl_companion_click")
	purego.RegisterLibFunc(&nativeCompanionHide, h, "tl_companion_hide")
	purego.RegisterLibFunc(&nativeWidgetInit, h, "tl_widget_init")
	purego.RegisterLibFunc(&nativeWidgetSet, h, "tl_widget_set")
	purego.RegisterLibFunc(&nativeWidgetVisible, h, "tl_widget_visible")
	purego.RegisterLibFunc(&nativeWidgetShow, h, "tl_widget_show")
	purego.RegisterLibFunc(&nativeCaptionStyle, h, "tl_caption_style")
	purego.RegisterLibFunc(&nativeWidgetAvoid, h, "tl_widget_avoid")
	purego.RegisterLibFunc(&nativeWidgetRender, h, "tl_widget_render")
	purego.RegisterLibFunc(&nativeAppFront, h, "tl_app_front")
	purego.RegisterLibFunc(&nativeAppPid, h, "tl_app_pid")
	purego.RegisterLibFunc(&nativeAppNamed, h, "tl_app_named")
	purego.RegisterLibFunc(&nativeAppFind, h, "tl_app_find")
	purego.RegisterLibFunc(&nativeAppLaunch, h, "tl_app_launch")
	purego.RegisterLibFunc(&nativeAppPids, h, "tl_app_pids")
	purego.RegisterLibFunc(&nativeAppsOpen, h, "tl_apps_open")
	purego.RegisterLibFunc(&nativeSecretExists, h, "tl_secret_exists")
	purego.RegisterLibFunc(&nativeSecretRead, h, "tl_secret_read")
	purego.RegisterLibFunc(&nativeSecretSave, h, "tl_secret_save")
	purego.RegisterLibFunc(&nativeSecretProblem, h, "tl_secret_problem")
	purego.RegisterLibFunc(&nativeChooseModel, h, "tl_choose_model")
	purego.RegisterLibFunc(&nativeRememberModel, h, "tl_remember_model")
}

func terminated(s string) *byte { return &append([]byte(s), 0)[0] }
func fromHost(p *byte) string {
	if p == nil {
		return ""
	}
	n := 0
	for *(*byte)(unsafe.Add(unsafe.Pointer(p), n)) != 0 {
		n++
	}
	return string(unsafe.Slice(p, n))
}
