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

mkdir -p "$HOME/Applications" "$bin"
rm -rf "$app"
mv "$build/TooLazy.app" "$app"
ln -sf "$app/Contents/MacOS/toolazy" "$bin/toolazy"
# So System Settings knows its name.
/System/Library/Frameworks/CoreServices.framework/Frameworks/LaunchServices.framework/Support/lsregister -f "$app" || true

echo "Installed $app, and the command $bin/toolazy."
if [ -z "$identity" ]; then
    cat <<'END'

There's no signing certificate, so macOS takes every changed build for another app.
After one, TooLazy looks allowed in System Settings but isn't. Then run these, and
allow it again:
  tccutil reset Accessibility toolazy
  tccutil reset ScreenCapture toolazy
A free Apple Development certificate (Xcode > Settings > Accounts) avoids this.
END
fi
