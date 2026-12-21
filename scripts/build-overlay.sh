#!/bin/sh
# Place the companion executable beside the Go binary.
set -eu
cd "$(dirname "$0")/.."
dest=${1:-"$HOME/.local/bin"}
export CARGO_TARGET_DIR=${CARGO_TARGET_DIR:-"${XDG_CACHE_HOME:-$HOME/.cache}/toolazy-rust"}
if [ "$(uname -s)" = Darwin ] && [ ! -f "$HOME/Library/Application Support/TooLazy/Host/TooLazyUI-v1.dylib" ]; then
    echo 'Install the TooLazy UI host v1 first (see docs/GESTURES.md).' >&2
    exit 1
fi
cargo build --manifest-path host/Cargo.toml --release --locked
mkdir -p "$dest"
stage=$(mktemp "$dest/.toolazy-overlay.XXXXXXXX")
trap 'rm -f "$stage"' EXIT
cp "$CARGO_TARGET_DIR/release/toolazy-overlay" "$stage"
chmod 755 "$stage"
if [ "$(uname -s)" = Darwin ]; then
    codesign --force --timestamp=none --sign "$(sh scripts/identity.sh)" "$stage"
fi
mv "$stage" "$dest/toolazy-overlay"
