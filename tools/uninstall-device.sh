#!/bin/sh
# Remove MPC Control from the MPC. Keeps /data/mpc-control (binary, mapping, salt) so a
# reinstall is instant; delete that folder by hand if you want it gone entirely.
set -eu

OVL=/data/system/etc/overlay

systemctl stop mpc-control 2>/dev/null || true
rm -f "$OVL/systemd/system/acvs.service.d/95-mpc-control.conf"
rm -f "$OVL/systemd/system/mpc-control.service"
systemctl daemon-reload
echo "MPC Control removed from autostart. /data/mpc-control left in place."
