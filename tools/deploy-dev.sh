#!/bin/sh
# Copy the built app, the salt and (optionally) a mapping to the MPC.
#
#   DEVICE=root@<mpc-ip> ./tools/deploy-dev.sh
#   SALT_FILE=/path/to/salt.private MAPPING=./mapping.json ./tools/deploy-dev.sh
#
# This script only copies. It starts nothing, restarts nothing and touches no MPC script folder —
# that is what the app's Deploy button is for, and the owner presses it.
set -eu
cd "$(dirname "$0")/.."

DEVICE=${DEVICE:?set DEVICE to root@<mpc-ip>}
REMOTE=${REMOTE:-/data/mpc-control}
BIN=dist/mpc-control-armv7
SALT_FILE=${SALT_FILE:-"../VST/XTouch Map/template/salt.private"}
MAPPING=${MAPPING:-}
PASSWD=${PASSWD:-}

[ -f "$BIN" ] || { echo "no $BIN — run ./build.sh first" >&2; exit 1; }
[ -f "$SALT_FILE" ] || {
    echo "no salt at $SALT_FILE." >&2
    echo "The salt is never bundled: point SALT_FILE at the 36-byte file (mpc-controller-scripts/salt.private)." >&2
    exit 1
}
SIZE=$(tr -d '\r\n' < "$SALT_FILE" | wc -c | tr -d ' ')
[ "$SIZE" -eq 36 ] || { echo "salt must be 36 bytes, $SALT_FILE has $SIZE" >&2; exit 1; }

echo "copying to $DEVICE:$REMOTE"
ssh -o BatchMode=yes "$DEVICE" "mkdir -p '$REMOTE'"
scp -q "$BIN" "$DEVICE:$REMOTE/mpc-control"
scp -q "$SALT_FILE" "$DEVICE:$REMOTE/salt.private"
ssh -o BatchMode=yes "$DEVICE" "chmod 700 '$REMOTE/mpc-control' && chmod 600 '$REMOTE/salt.private'"

if [ -n "$MAPPING" ]; then
    [ -f "$MAPPING" ] || { echo "no mapping at $MAPPING" >&2; exit 1; }
    scp -q "$MAPPING" "$DEVICE:$REMOTE/mapping.json"
    echo "mapping copied to $REMOTE/mapping.json"
fi
if [ -n "$PASSWD" ]; then
    [ -f "$PASSWD" ] || { echo "no password file at $PASSWD" >&2; exit 1; }
    scp -q "$PASSWD" "$DEVICE:$REMOTE/passwd"
    ssh -o BatchMode=yes "$DEVICE" "chmod 600 '$REMOTE/passwd'"
    echo "password file copied (auth is on for the next request)"
fi

cat <<EOF

copied. Nothing was started.

start it now, in the foreground of an ssh shell:
  ssh $DEVICE '$REMOTE/mpc-control -addr 0.0.0.0:8099'

or as a runtime unit (survives until the next reboot, / is read-only so /etc is not an option):
  scp mpc-control.service $DEVICE:/run/systemd/system/
  ssh $DEVICE 'systemctl daemon-reload && systemctl enable --now mpc-control && systemctl status mpc-control --no-pager'

then open http://<mpc-ip>:8099/
EOF
