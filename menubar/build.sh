#!/bin/sh
# Builds the menu bar app into .build. With "open" it also opens it, and with "install"
# it goes in /Applications, or in ~/Applications if you can't write there. "update" is
# the same, but only opens it if it was running.
set -eu
cd "$(dirname "$0")/.."
name="TooLazy Menu Bar.app"
program="Contents/MacOS/menubar"
action=${1:-build}
case $action in
build | open | install | update) ;;
*)
    echo "Usage: sh menubar/build.sh [open | install]" >&2
    exit 1
    ;;
esac
identity=$(sh scripts/identity.sh)

mkdir -p .build
stage=$(mktemp -d .build/menubar.XXXXXXXX)
trap 'rm -rf "$stage"' EXIT
contents="$stage/$name/Contents"
mkdir -p "$contents/MacOS" "$contents/Resources"
sh scripts/build-overlay.sh "$contents/MacOS"
rm "$contents/MacOS/toolazy-overlay" # only TooLazy itself draws
(cd menubar && go build -o "../$contents/MacOS/menubar" .)
cp menubar/Info.plist "$contents/Info.plist"
version=$(sh scripts/version.sh)
plutil -replace CFBundleShortVersionString -string "$version" "$contents/Info.plist"
plutil -replace CFBundleVersion -string "$version" "$contents/Info.plist"
cp src/internal/mac/AppIcon.icns "$contents/Resources/" # TooLazy's own logo, for the menu bar too
codesign --force --timestamp=none --sign "$identity" "$stage/$name"
codesign --verify --strict "$stage/$name"

folder=$PWD/.build
if [ "$action" = install ] || [ "$action" = update ]; then
    folder=/Applications
    [ -w "$folder" ] || folder=$HOME/Applications
    mkdir -p "$folder"
fi
app="$folder/$name"
opened=
if [ "$action" != build ]; then
    # Only one of them belongs in the menu bar.
    for running in "$PWD/.build" /Applications "$HOME/Applications"; do
        if pkill -xf "$running/$name/$program"; then opened=1; fi
    done
fi
rm -rf "$app"
mv "$stage/$name" "$app"
echo "Built $app"
case $action in
open | install) open "$app" ;;
update) [ -z "$opened" ] || open "$app" ;;
esac
