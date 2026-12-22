#!/bin/sh
# Tests scripts/tailscale.sh with a stand-in for Homebrew. It installs nothing.
set -eu
cd "$(dirname "$0")/.."
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
mkdir "$work/bin" "$work/none" "$work/home"
failed=0

# try NAME WANTED-TEXT WANTED-CALLS: runs it, which must succeed whatever happens.
try() {
    : >"$work/calls"
    code=0
    said=$(HOME="$work/home" TOOLAZY_APPLICATIONS="$apps" PATH="$work/bin:/usr/bin:/bin" sh scripts/tailscale.sh 2>&1 </dev/null) || code=$?
    calls=$(cat "$work/calls")
    case $said in *"$2"*) ;; *) code="$code, said: $said" ;; esac
    [ -n "$2" ] || [ -z "$said" ] || code="$code, said: $said"
    if [ "$code" != 0 ] || [ "$calls" != "$3" ]; then
        echo "FAIL $1: exit $code, called: $calls"
        failed=1
    else
        echo "ok   $1"
    fi
}
# command NAME EXIT-CODE: a stand-in that notes how it was called.
command() {
    printf '#!/bin/sh\necho "%s $*" >>"%s/calls"\nexit %s\n' "$1" "$work" "$2" >"$work/bin/$1"
    chmod +x "$work/bin/$1"
}
sudo="sudo -n true"
brew="brew install --cask tailscale-app"

apps=$work/none
try "no Homebrew" "neither is Homebrew" ""
command brew 0
command sudo 1
try "nobody to ask for a password" "no terminal here" "$sudo"
command sudo 0
try "installs it from Homebrew" "Open it and sign in" "$sudo
$brew"
command brew 1
try "Homebrew fails, the build goes on" "wasn't installed" "$sudo
$brew"
command tailscale 0
try "has only the command" "" ""
rm "$work/bin/tailscale"
apps=$work/apps
mkdir -p "$apps/Tailscale.app"
try "has the app" "" ""
apps=$work/none
mkdir -p "$work/home/Applications/Tailscale.app"
try "has the app at home" "" ""
exit $failed
