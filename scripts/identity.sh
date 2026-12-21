#!/bin/sh
# Prints the identity to sign TooLazy's apps with. Every build script uses this, because
# macOS ties permissions such as Accessibility and Screen Recording to it: sign with
# another one, or with none, and it asks for them all over again.
#
# TOOLAZY_SIGN_IDENTITY picks one yourself; "-" signs without any (ad hoc). Otherwise
# it's the local key from scripts/dev-key.sh, or else one from Apple in your keychain.
set -eu
identity=${TOOLAZY_SIGN_IDENTITY:-}
if [ -z "$identity" ]; then
    # Not a trusted root, so it isn't among the valid ones (-v). It works all the same.
    # This only lists certificates that have their private key here too.
    identity=$(security find-identity -p codesigning | awk '/"TooLazy Dev Local Signing"/{print $2; exit}')
fi
if [ -z "$identity" ]; then
    identity=$(security find-identity -v -p codesigning | awk '/"(Developer ID Application|Apple Development): /{print $2; exit}')
fi
if [ -z "$identity" ]; then
    cat >&2 <<'END'
There's no key to sign TooLazy with, so macOS would forget its permissions with every
build. Make one, once:

    sh scripts/dev-key.sh

Or build without one this time: TOOLAZY_SIGN_IDENTITY=- in front of the command.
END
    exit 1
fi
printf '%s\n' "$identity"
