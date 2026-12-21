#!/bin/sh
# Build away from the running app. Leave the signed bundle untouched when
# Go's build ID, the metadata and the selected signing identity are unchanged.
set -eu
cd "$(dirname "$0")/.."
app=".build/TooLazy Dev.app"
bin="Contents/MacOS/toolazy"
mkdir -p .build
stage=$(mktemp -d .build/run.XXXXXXXX)
trap 'rm -r "$stage"' EXIT
next="$stage/TooLazy Dev.app"
mkdir -p "$next/Contents/MacOS" "$next/Contents/Resources"
go build -o "$next/$bin" ./src/cmd/toolazy
plist="$next/Contents/Info.plist"
cp src/internal/mac/Info.plist "$plist"
cp src/internal/mac/AppIcon.icns "$next/Contents/Resources/"
plutil -replace CFBundleIdentifier -string toolazy.dev "$plist"
plutil -replace CFBundleName -string "TooLazy Dev" "$plist"

# A local certificate is intentionally not a trusted root. Look for its
# private key too, so a certificate by itself never selects an identity.
identity=${TOOLAZY_SIGN_IDENTITY:-}
if [ -z "$identity" ]; then
    identity=$(security find-identity -p codesigning | awk '/"TooLazy Dev Local Signing"/{print $2; exit}')
    if [ -z "$identity" ]; then
        identity=$(security find-identity -v -p codesigning | awk '/"(Developer ID Application|Apple Development): /{print $2; exit}')
    fi
fi
identity=${identity:--}

if [ -f "$app/$bin" ] && cmp -s "$plist" "$app/Contents/Info.plist" &&
    [ "$(go tool buildid "$app/$bin")" = "$(go tool buildid "$next/$bin")" ] &&
    [ "$(cat .build/dev-signer 2>/dev/null || true)" = "$identity" ] &&
    codesign --verify --strict "$app" 2>/dev/null; then
    :
else
    codesign --force --timestamp=none --sign "$identity" "$next"
    codesign --verify --strict "$next"
    if [ -d "$app" ]; then mv "$app" "$stage/previous.app"; fi
    if ! mv "$next" "$app"; then
        if [ -d "$stage/previous.app" ]; then mv "$stage/previous.app" "$app"; fi
        exit 1
    fi
    printf '%s\n' "$identity" > .build/dev-signer
fi
rm -r "$stage"
trap - EXIT
exec "$app/$bin" "$@"
