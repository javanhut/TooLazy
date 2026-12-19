#!/bin/sh
# Give source runs a stable app path and their own privacy prompts. Keep the
# installed copy and its permissions separate from development builds.
set -eu
cd "$(dirname "$0")/.."
app=".build/TooLazy Dev.app"
contents="$app/Contents"
mkdir -p "$contents/MacOS"
go build -o "$contents/MacOS/toolazy" ./src/cmd/toolazy
cp src/internal/mac/Info.plist "$contents/Info.plist"
plutil -replace CFBundleIdentifier -string toolazy.dev "$contents/Info.plist"
plutil -replace CFBundleName -string "TooLazy Dev" "$contents/Info.plist"
codesign --force --timestamp=none --sign "${TOOLAZY_SIGN_IDENTITY:--}" "$app"
exec "$contents/MacOS/toolazy" "$@"
