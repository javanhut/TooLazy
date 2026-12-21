#!/bin/sh
# Prints the version in version.toml. With "patch" it first raises the last number, and
# with a tag such as v0.2.0 it first goes to that, which has to be a higher version.
set -eu
cd "$(dirname "$0")/.."
file=version.toml
# The same form that src/internal/version takes.
now=$(sed -n 's/^version = "\([0-9.]*\)"$/\1/p' "$file")

fail() {
    echo "$1" >&2
    exit 1
}
# Three numbers and nothing else, so they're safe to calculate with.
valid() {
    printf '%s\n' "$1" | grep -Eqx '(0|[1-9][0-9]{0,5})(\.(0|[1-9][0-9]{0,5})){2}' && [ "$(printf '%s\n' "$1" | wc -l)" -eq 1 ]
}
part() { printf '%s\n' "$1" | cut -d. -f"$2"; }

valid "$now" || fail "$file needs one line such as: version = \"0.1.0\""
case ${1:-} in
"")
    echo "$now"
    exit 0
    ;;
patch) next="$(part "$now" 1).$(part "$now" 2).$(($(part "$now" 3) + 1))" ;;
v*)
    next=${1#v}
    valid "$next" || fail "$1 isn't a version. Use a tag such as v0.2.0."
    higher=no
    for at in 1 2 3; do
        a=$(part "$next" $at) b=$(part "$now" $at)
        if [ "$a" -ne "$b" ]; then
            [ "$a" -lt "$b" ] || higher=yes
            break
        fi
    done
    [ $higher = yes ] || fail "$1 isn't higher than the version now, $now."
    ;;
*) fail "Usage: sh scripts/version.sh [patch | vMAJOR.MINOR.PATCH]" ;;
esac

new=$(sed "s/^version = \".*\"\$/version = \"$next\"/" "$file")
printf '%s\n' "$new" >"$file"
echo "$next"
