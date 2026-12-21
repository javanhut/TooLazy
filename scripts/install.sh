#!/bin/sh
# Installs TooLazy as an app in /Applications, or in ~/Applications if you can't write
# there, with a toolazy command in Go's bin directory. As an app it gets macOS permissions of its own, instead of sharing those
# of the terminal or AI app that starts it.
#
# scripts/identity.sh says what it's signed with.
set -eu
cd "$(dirname "$0")/.."
identity=$(sh scripts/identity.sh)

home="$HOME/Applications/TooLazy.app"
app="/Applications/TooLazy.app"
[ -w /Applications ] || app=$home
bin=$(go env GOBIN)
if [ -z "$bin" ]; then
    bin=$(go env GOPATH)
    bin="${bin%%:*}/bin"
fi

build=$(mktemp -d)
trap 'rm -rf "$build"' EXIT
contents="$build/TooLazy.app/Contents"
mkdir -p "$contents/MacOS" "$contents/Resources"
sh scripts/build-overlay.sh "$contents/MacOS"
go build -o "$contents/MacOS/toolazy" ./src/cmd/toolazy
cp src/internal/mac/Info.plist "$contents/Info.plist"
version=$(sh scripts/version.sh)
plutil -replace CFBundleShortVersionString -string "$version" "$contents/Info.plist"
plutil -replace CFBundleVersion -string "$version" "$contents/Info.plist"
cp src/internal/mac/AppIcon.icns "$contents/Resources/"

codesign --force --timestamp=none --sign "$identity" "$build/TooLazy.app"

# What macOS recognizes an app by: its certificate, or without one this exact build.
identity_of() { codesign -d -r- "$1" 2>/dev/null || true; }
old=$app
[ -d "$old" ] || old=$home # where it used to go
before=$(identity_of "$old")
after=$(identity_of "$build/TooLazy.app")

# For scripts/update.sh: wait until the TooLazy that's running says so.
if [ -n "${TOOLAZY_UPDATE:-}" ]; then
    if [ "$before" != "$after" ]; then
        echo "The new TooLazy is signed with another key, so macOS would forget its permissions. Install it yourself." >&2
        exit 1
    fi
    : >"$TOOLAZY_UPDATE/ready"
    while [ ! -e "$TOOLAZY_UPDATE/go" ]; do
        kill -0 "$TOOLAZY_UPDATE_PID" 2>/dev/null || {
            echo "TooLazy quit before it was updated. Nothing was installed." >&2
            exit 1
        }
        sleep 1
    done
fi

# An app that's running stays the old one, and opening it again only brings that back.
# MCP servers have arguments, so this leaves them to the AI apps that use them.
for running in "$app" "$home"; do
    if pkill -xf "$running/Contents/MacOS/toolazy"; then
        echo "Quit the TooLazy that was running. Open it again for the new one."
    fi
done

mkdir -p "$(dirname "$app")" "$bin"
rm -rf "$app" "$home" # never two of them
mv "$build/TooLazy.app" "$app"
ln -sf "$app/Contents/MacOS/toolazy" "$bin/toolazy"
# So Finder, Spotlight and System Settings know its name and icon.
touch "$app"
/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -f "$app" || true

echo "Installed TooLazy $version as $app, and the command $bin/toolazy. Open it like any other app."
if [ "$before" != "$after" ]; then
    # macOS takes this for another app. Its old permissions would still look on in
    # System Settings without working, so clear them. These are only TooLazy's own.
    tccutil reset Accessibility toolazy >/dev/null 2>&1 || true
    tccutil reset ScreenCapture toolazy >/dev/null 2>&1 || true
    cat <<'END'

TooLazy needs your permission. When it starts, it opens System Settings and
shows its icon: drag that into the list. To do it now, run: toolazy doctor --request
END
    if [ "$identity" = - ]; then
        echo "To make it last across builds, run scripts/dev-key.sh once and install again."
    fi
fi
