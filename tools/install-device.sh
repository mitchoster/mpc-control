#!/bin/sh
# Install MPC Control on an MPC running MPC OS 3.1x, from the device itself.
#
# Run it once, as root:
#   - over SSH:            sh install-device.sh
#   - without SSH:         put this file as autorun.sh on a USB stick and use
#                          Mode Menu -> page 2, slot 8 "Developer" -> run unsigned autorun.sh
#
# It installs:
#   /data/mpc-control/mpc-control          the static armv7 binary (must sit next to this script)
#   /data/mpc-control/salt.private         the 36-byte script salt (optional; deploy needs it)
#   /etc/systemd/system/mpc-control.service            systemd unit
#   /etc/systemd/system/acvs.service.d/95-mpc-control.conf  autostart hook
#
# /etc is a read-only overlay on this firmware. Files are written into the
# overlay's upper layer on /data instead, which is how they persist.
set -eu

HERE=$(cd "$(dirname "$0")" && pwd)
CONF=/data/mpc-control
OVL=/data/system/etc/overlay
PORT=8099

[ -x "$HERE/mpc-control" ] || { echo "mpc-control binary not found next to this script"; exit 1; }

mkdir -p "$CONF"
cp -f "$HERE/mpc-control" "$CONF/mpc-control"
chmod 700 "$CONF/mpc-control"
[ -f "$HERE/salt.private" ] && cp -f "$HERE/salt.private" "$CONF/salt.private" && chmod 600 "$CONF/salt.private"

mkdir -p "$OVL/systemd/system/acvs.service.d"
cat > "$OVL/systemd/system/mpc-control.service" <<UNIT
[Unit]
Description=MPC Control web console (ports, mapping, deploy)
After=network.target

[Service]
Type=simple
WorkingDirectory=$CONF
ExecStart=$CONF/mpc-control -addr 0.0.0.0:$PORT
Restart=on-failure
RestartSec=5

[Install]
WantedBy=multi-user.target
UNIT

# Autostart without "systemctl enable": the wants-symlink cannot be created on the
# read-only overlay, but a drop-in on acvs.service (which already has drop-ins) can.
cat > "$OVL/systemd/system/acvs.service.d/95-mpc-control.conf" <<DROPIN
[Unit]
Wants=mpc-control.service
After=mpc-control.service
DROPIN

systemctl daemon-reload
systemctl restart mpc-control 2>/dev/null || systemctl start mpc-control
sleep 1
systemctl is-active mpc-control
echo "MPC Control: http://$(hostname -I 2>/dev/null | awk '{print $1}'):$PORT/"
echo "It starts with acvs (i.e. with the MPC app) from now on. Remove with uninstall-device.sh."
