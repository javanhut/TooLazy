#!/bin/sh
# Builds the native parts from host/ into a folder: the overlay's program, and on macOS
# the library that TooLazy and its menu bar app load. Without a folder they go where plain
# builds and tests look for them (see src/internal/nativehost).
set -eu
cd "$(dirname "$0")/.."
mac=
[ "$(uname -s)" != Darwin ] || mac=1
dest="$HOME/.local/bin"
[ -z "$mac" ] || dest="$HOME/Library/Application Support/TooLazy/Host"
dest=${1:-$dest}
command -v cargo >/dev/null || {
    echo "Building TooLazy's native parts takes Rust: https://rustup.rs" >&2
    exit 1
}
export CARGO_TARGET_DIR=${CARGO_TARGET_DIR:-"${XDG_CACHE_HOME:-$HOME/.cache}/toolazy-rust"}
export MACOSX_DEPLOYMENT_TARGET=14.0
mkdir -p "$dest"
stage=$(mktemp -d "$dest/.host.XXXXXXXX")
trap 'rm -rf "$stage"' EXIT
if [ -n "$mac" ]; then
    cargo build --manifest-path host/Cargo.toml --release --locked --workspace
    cp "$CARGO_TARGET_DIR/release/libtoolazy_ui.dylib" "$stage/TooLazyUI.dylib"
else
    cargo build --manifest-path host/Cargo.toml --release --locked
fi
cp "$CARGO_TARGET_DIR/release/toolazy-overlay" "$stage/toolazy-overlay"
for part in "$stage"/*; do
    chmod 755 "$part"
    if [ -n "$mac" ]; then
        codesign --force --timestamp=none --sign "$(sh scripts/identity.sh)" "$part"
    fi
    # Moved, not copied over: macOS kills programs whose file changes while they run.
    mv "$part" "$dest/"
done
