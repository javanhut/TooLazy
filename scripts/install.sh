#!/bin/sh
# Installs TooLazy as an app in /Applications, or in ~/Applications if you can't write
# there, with a toolazy command in Go's bin directory. As an app it gets macOS permissions of its own, instead of sharing those
# of the terminal or AI app that starts it.
#
# TOOLAZY_SIGN_IDENTITY picks the certificate to sign with. By default that's the first
# one from Apple in your keychain, else the local one from scripts/dev-key.sh.
set -eu
cd "$(dirname "$0")/.."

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
go build -o "$contents/MacOS/toolazy" ./src/cmd/toolazy
cp src/internal/mac/Info.plist "$contents/Info.plist"
cp src/internal/mac/AppIcon.icns "$contents/Resources/"

identity=${TOOLAZY_SIGN_IDENTITY:-}
if [ -z "$identity" ]; then
    identity=$(security find-identity -v -p codesigning | awk '/"(Developer ID Application|Apple Development): /{print $2; exit}')
fi
if [ -z "$identity" ]; then
    # Not a trusted root, so it isn't among the valid ones. macOS still knows it again.
    identity=$(security find-identity -p codesigning | awk '/"TooLazy Dev Local Signing"/{print $2; exit}')
fi
codesign --force --timestamp=none --sign "${identity:--}" "$build/TooLazy.app"

# What macOS recognizes an app by: its certificate, or without one this exact build.
identity_of() { codesign -d -r- "$1" 2>/dev/null || true; }
old=$app
[ -d "$old" ] || old=$home # where it used to go
before=$(identity_of "$old")
after=$(identity_of "$build/TooLazy.app")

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

echo "Installed $app, and the command $bin/toolazy. Open it like any other app."
if [ "$before" != "$after" ]; then
    # macOS takes this for another app. Its old permissions would still look on in
    # System Settings without working, so clear them. These are only TooLazy's own.
    tccutil reset Accessibility toolazy >/dev/null 2>&1 || true
    tccutil reset ScreenCapture toolazy >/dev/null 2>&1 || true
    cat <<'END'

TooLazy needs your permission. When it starts, it opens System Settings and
shows its icon: drag that into the list. To do it now, run: toolazy doctor --request
END
    if [ -z "$identity" ]; then
        echo "To make it last across builds, run scripts/dev-key.sh once and install again."
    fi
fi
