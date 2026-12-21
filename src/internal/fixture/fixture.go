//go:build darwin

// Package fixture is a small app for the live tests to use, so they never touch
// anyone's real windows. Only tests may import it.
package fixture

// Run shows a window and never returns. It writes a line to stdout for everything
// that happens to it, so tests don't have to take the engine's word. form has a
// text field and buttons; canvas draws its own interface, which accessibility
// can't see. Call it on the main thread.
func Run(kind string, secondDisplay bool) {
	cKind := terminated(kind)
	second := int32(0)
	if secondDisplay {
		second = 1
	}
	nativeFixtureRun(cKind, second)
}

// Nudge moves the mouse the way a person would, as far as the engine can tell.
func Nudge() { nativeFixtureNudge() }
