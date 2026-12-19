# Portability and desktop verification gaps

Source review, 2026-12-19. The checkout is changing. These findings refer to
the root Go package before the proposed [layout migration](ARCHITECTURE.md#delivery-order).
No builds or tests ran during this review. Keep source moves on hold until
Claude explicitly pauses edits.

## Architecture and build boundaries

| Status | Source evidence | Next check |
|---|---|---|
| Startup integration in progress | `Session.SetMicrophone` now exists in `session.go`, resolving that earlier missing symbol. `main.go` still calls `NewAgent` and `startVoice`. The constructor in `agent.go` is `newAgent`. | Recheck callers and definitions after handoff. Establish a build and simulated test baseline before attributing failures to relocation. |
| Desktop contract tied to Darwin | `main.go` creates `macHost`. The `host.go` interface and result types expose `mac.Display`, `mac.Apps`, `mac.Info` and `mac.Control`. `elements.go` and `interactions.go` retain AX references. | Move shared values into the proposed `src/internal/platform` package. Keep handle lifetime and native queries inside adapters. Verify stale targets, focus and app filtering with a portable fake. |
| Test harness tied to Darwin | `toolazy_test.go` imports the native fixture and loads the keyboard layout. `internal/fixture/fixture.go` links AppKit. | Isolate native startup and live fixtures by OS. Give simulated tests a deterministic keyboard layout and preserve the portable checks on every host. |
| Input and policy need translation | `keyboard.go` uses CoreGraphics flags, `keycodes.go` uses Carbon codes, `quick.go` assumes Command shortcuts and `risk.go` checks Apple bundle IDs. | Test each OS's shortcuts, protected prompts and physical takeover. Disable control if the backend cannot enforce interruption or app restrictions. |

## Dialogs and recycled rows

**Implemented and tested synthetically.** The five `TestPageDialog*` and
`TestRecycled*` cases in `interactions_test.go` passed in an earlier focused
run. They cover dialog selection and batch interruption, row and child control
identity, number replacement and reuse during approval. The tests supply
synthetic trees and simulated focus. They do not establish native AX behavior.

- **Dialog discovery.** `host.go` checks native dialogs and focused web ancestors.
  The fallback uses the first recorded web area in `elements.go`.
  `findPageDialog` in `interactions.go` checks at most 128 nodes and uses a
  60 ms traversal deadline. An unfocused dialog in another web area or beyond
  the budget can be missed. Test both cases and verify that a pending Return
  never reaches a newly opened dialog.
- **Row reuse.** `matchesRow` compares the target reference and the row's roles,
  labels, values and child counts. Reuse of the same reference with identical
  exposed data can remain indistinguishable. In a virtualized table fixture,
  change a sibling cell while approval is open and confirm the old button
  receives no click. Check that a tracked mark disappears with the old row.

## Native verification still required

`lazy.toml` selects a build command per OS. All three currently target `.`.
After relocation, update build and install targets together to `./src/toolazy`.
On each native host, record the revision, OS, desktop session and separate
results for `imlazy --dry-run build`, `imlazy build`, `go test ./...` and
consented fixture checks. Record blocked or skipped checks explicitly.

| Target | Current evidence | Functional check |
|---|---|---|
| macOS | Native implementation present. `internal/mac/cgo.go` links Apple frameworks and embeds Info.plist. Live behavior unverified. | Check launcher attribution, denial, two displays, pointer feedback, approvals, takeover and held-input release. Verify voice separately. |
| Windows | No Windows host found. | Verify UI Automation focus, scaled displays, input delivery and safe refusal at privilege boundaries. |
| Linux X11 | No X11 host found. | Verify AT-SPI targeting, capture, keyboard layout and input release in an isolated session. |
| Linux Wayland | No Wayland host found. | Verify portal consent, cancellation, capture and input on each supported compositor. Record unavailable capabilities. |

An executable that reports unsupported operations qualifies only as a build.
Claim desktop control only for capabilities demonstrated on the target host.
