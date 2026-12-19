#!/bin/sh
# Installs TooLazy as an app in ~/Applications, with a toolazy command in Go's bin
# directory. As an app it gets macOS permissions of its own, instead of sharing those
# of the terminal or AI app that starts it.
#
# TOOLAZY_SIGN_IDENTITY picks the certificate to sign with. By default that's the first
# one from Apple in your keychain.
set -eu
cd "$(dirname "$0")/.."

app="$HOME/Applications/TooLazy.app"
bin=$(go env GOBIN)
if [ -z "$bin" ]; then
    bin=$(go env GOPATH)
    bin="${bin%%:*}/bin"
fi

build=$(mktemp -d)
trap 'rm -rf "$build"' EXIT
contents="$build/TooLazy.app/Contents"
mkdir -p "$contents/MacOS"
go build -o "$contents/MacOS/toolazy" ./src/cmd/toolazy
cp src/internal/mac/Info.plist "$contents/Info.plist"

identity=${TOOLAZY_SIGN_IDENTITY:-}
if [ -z "$identity" ]; then
    identity=$(security find-identity -v -p codesigning | awk '/"(Developer ID Application|Apple Development): /{print $2; exit}')
fi
codesign --force --timestamp=none --sign "${identity:--}" "$build/TooLazy.app"

# What macOS recognizes an app by: its certificate, or without one this exact build.
identity_of() { codesign -d -r- "$1" 2>/dev/null || true; }
before=$(identity_of "$app")
after=$(identity_of "$build/TooLazy.app")

mkdir -p "$HOME/Applications" "$bin"
rm -rf "$app"
mv "$build/TooLazy.app" "$app"
ln -sf "$app/Contents/MacOS/toolazy" "$bin/toolazy"
# So System Settings knows its name.
/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -f "$app" || true

echo "Installed $app, and the command $bin/toolazy."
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
        echo "A free Apple Development certificate (Xcode > Settings > Accounts) makes it last across builds."
    fi
fi
