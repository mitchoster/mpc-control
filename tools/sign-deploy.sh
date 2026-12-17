#!/bin/sh
# Fallback for a box with no Go and no docker: sign an ALREADY-BUILT .lua next to its .ini and copy
# the pair into the MPC script folder. busybox only (sha256sum, sed, cp).
#
#   sign-deploy.sh Console1FaderMk1.lua [salt.private]
#   DEST="/media/az01-internal-sd/MPC Documents/Devices" sign-deploy.sh build/X.lua
#
# This mirrors install.py's sign+copy+verify. It does NOT generate the .lua — run gen.py for that,
# or use the app's Deploy button, which does both in one step.
set -eu

LUA=${1:?usage: sign-deploy.sh <file.lua> [salt.private]}
SALT=${2:-/data/mpc-control/salt.private}
DEST=${DEST:-/media/az01-internal-sd/MPC Documents/Devices}
INI=${LUA%.lua}.ini

[ -f "$LUA" ] || { echo "no such lua: $LUA" >&2; exit 1; }
[ -f "$INI" ] || { echo "no ini next to it: $INI (generate the pair with gen.py)" >&2; exit 1; }
[ -f "$SALT" ] || { echo "no salt at $SALT — this script never invents one" >&2; exit 1; }

RAW=$(mktemp)
trap 'rm -f "$RAW"' EXIT
tr -d '\r\n' < "$SALT" > "$RAW"
SIZE=$(wc -c < "$RAW" | tr -d ' ')
[ "$SIZE" -eq 36 ] || { echo "salt must be 36 bytes, $SALT has $SIZE" >&2; exit 1; }

SUM=$(cat "$LUA" "$RAW" | sha256sum | cut -d' ' -f1)
if grep -q '^checksum=' "$INI"; then
    sed -i "s|^checksum=.*|checksum=$SUM|" "$INI"
else
    printf 'checksum=%s\n' "$SUM" >> "$INI"
fi
grep -q "^checksum=$SUM\$" "$INI" || { echo "checksum did not stick in $INI" >&2; exit 1; }

mkdir -p "$DEST"
cp "$LUA" "$DEST/"
cp "$INI" "$DEST/"
NAME=$(basename "$LUA")

GOT=$(cat "$DEST/$NAME" "$RAW" | sha256sum | cut -d' ' -f1)
[ "$GOT" = "$SUM" ] || { echo "verify failed: $DEST/$NAME hashes to $GOT, expected $SUM" >&2; exit 1; }
grep -q "^checksum=$SUM\$" "$DEST/$(basename "$INI")" || { echo "verify failed: checksum missing in the copied ini" >&2; exit 1; }

echo "signed $NAME: $SUM"
echo "copied and verified in $DEST"
echo "restart the app to load it:  systemctl restart acvs"
