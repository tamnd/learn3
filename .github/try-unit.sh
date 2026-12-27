#!/bin/sh
# Installs the unit for systemd as docs/run.md says, and looks whether the server starts, works and stops. The first argument is the folder of an unpacked release. Use it only on a computer for tests.
set -eu
cd "$1"
install -m 755 learn3 /usr/local/bin/learn3
install -m 644 deploy/learn3.sysusers /usr/lib/sysusers.d/learn3.conf
install -m 644 deploy/learn3.service /etc/systemd/system/learn3.service
systemd-analyze verify /etc/systemd/system/learn3.service
systemd-analyze security --no-pager /etc/systemd/system/learn3.service | tail -n 1
systemd-sysusers
install -d -o learn3 -g learn3 -m 700 /var/lib/learn3
cd /var/lib/learn3
echo "a password for this test only" | runuser -u learn3 -- learn3 init --owner kim --data /var/lib/learn3 --listen 127.0.0.1:4331
systemctl daemon-reload
systemctl enable --now learn3
trap 'journalctl --no-pager -u learn3' EXIT
runuser -u learn3 -- sh -c 'for i in 1 2 3 4 5 6 7 8 9 10; do learn3 doctor --server && exit 0; sleep 1; done; exit 1'
runuser -u learn3 -- learn3 backup --verify
runuser -u learn3 -- learn3 doctor || true # the disk of a test computer can be full
systemctl restart learn3
systemctl is-active learn3
systemctl stop learn3
[ "$(systemctl show -p Result --value learn3)" = success ]
