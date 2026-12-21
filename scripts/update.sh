#!/bin/sh
# Installs this copy of TooLazy in place of the one that's running, and opens it again.
# TooLazy runs this from a fresh download of main (see src/cmd/toolazy/update.go), with a
# folder of its own to work in and its process number.
#
# Everything is built first. Then the folder gets a file "ready", and nothing is replaced
# until TooLazy answers with "go", once it has nothing to do. If TooLazy quits before
# that, nothing changes.
set -eu
cd "$(dirname "$0")/.."
work=$1
trap 'rm -rf "$work"' EXIT
# An app opened from Finder doesn't have the PATH of a terminal.
export PATH="$PATH:/usr/local/go/bin:/opt/homebrew/bin:/usr/local/bin:$HOME/go/bin:$HOME/.cargo/bin"

status=0
TOOLAZY_UPDATE=$work TOOLAZY_UPDATE_PID=$2 sh scripts/install.sh || status=$?
if [ -e "$work/go" ]; then
    # Also if installing failed: whatever is there, the person had TooLazy open.
    for attempt in 1 2 3; do
        sleep 1
        open -b toolazy && break
    done
fi
[ $status = 0 ] || exit $status
for folder in /Applications "$HOME/Applications"; do
    if [ -d "$folder/TooLazy Menu Bar.app" ]; then
        sh menubar/build.sh update
        break
    fi
done
