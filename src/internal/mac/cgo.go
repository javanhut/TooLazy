// Package mac is the only place that talks to macOS. Plain-C frameworks
// (Accessibility, CoreGraphics, Carbon) are reached through cgo; the parts
// that only exist as Objective-C (AppKit windows, ScreenCaptureKit,
// NSWorkspace) live in .m files in this same package.
//
// Threading contract: exactly one goroutine owns the process main thread and
// runs the NSApplication loop. Every UI call from any other goroutine is
// marshalled onto that thread with tl_on_main and blocks for the result.
// The main thread must never block waiting on Go code, or this deadlocks.
//
// Info.plist is linked into the program because macOS only lets one listen if it
// carries the reason for it.
package mac

// #cgo CFLAGS: -I${SRCDIR}
// #cgo LDFLAGS: -framework AppKit -framework ApplicationServices -framework CoreGraphics -framework Carbon -framework ScreenCaptureKit -framework CoreMedia -framework CoreVideo -framework QuartzCore -framework AVFoundation -framework Vision
// #cgo LDFLAGS: -Wl,-sectcreate,__TEXT,__info_plist,${SRCDIR}/Info.plist
// #include "mac.h"
import "C"
