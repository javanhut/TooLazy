#!/bin/sh
# Installs Tailscale if this Mac doesn't have it. Phones reach TooLazy over it, see
# docs/REMOTE.md. It comes from Homebrew, whose cask is Tailscale's own installer.
#
# TooLazy works without it, so nothing that goes wrong here stops a build: this always
# succeeds, and says what's left to do. Signing in is up to the person.
set -u
[ "$(uname -s)" = Darwin ] || exit 0

# The app from any source, or only its command. The folder is for the test.
apps=${TOOLAZY_APPLICATIONS:-/Applications}
if [ -d "$apps/Tailscale.app" ] || [ -d "$HOME/Applications/Tailscale.app" ] || command -v tailscale >/dev/null; then
    exit 0
fi
later() {
    echo "$1 TooLazy works without Tailscale, except from your phone. Get it with: brew install --cask tailscale-app
or from https://tailscale.com/download" >&2
    exit 0
}
command -v brew >/dev/null || later "Tailscale isn't installed, and neither is Homebrew."
# Its installer asks for an administrator's password.
[ -t 0 ] || sudo -n true 2>/dev/null || later "Tailscale isn't installed, and there's no terminal here to ask for your password."
echo "Installing Tailscale, which connects your phone to TooLazy. macOS needs your password for it."
brew install --cask tailscale-app || later "Tailscale wasn't installed."
echo "Tailscale is installed. Open it and sign in when you want to use TooLazy from your phone."
