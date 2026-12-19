#!/bin/sh
# Run once, explicitly. This identity is for local development only.
set -eu
umask 077
name="TooLazy Dev Local Signing"
login="$HOME/Library/Keychains/login.keychain-db"
if security find-certificate -c "$name" "$login" >/dev/null 2>&1; then
    echo "$name already exists in the login keychain."
    exit 0
fi
dir=$(mktemp -d)
trap 'for file in "$dir"/*; do if [ -f "$file" ]; then unlink "$file"; fi; done; rmdir "$dir"' EXIT
export TEMP_PASS=$(/usr/bin/openssl rand -hex 32)
/usr/bin/openssl req -newkey rsa:2048 -x509 -days 3650 -subj "/CN=$name" \
    -addext basicConstraints=critical,CA:false -addext keyUsage=critical,digitalSignature \
    -addext extendedKeyUsage=critical,codeSigning -passout env:TEMP_PASS \
    -keyout "$dir/key" -out "$dir/cert"
/usr/bin/openssl pkcs12 -export -inkey "$dir/key" -in "$dir/cert" -name "$name" \
    -passin env:TEMP_PASS -passout env:TEMP_PASS -out "$dir/identity.p12"
security import "$dir/identity.p12" -k "$login" -P "$TEMP_PASS" -x -T /usr/bin/codesign
