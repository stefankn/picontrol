#!/usr/bin/env bash
# Removes picontrol and puts back the CPU fan trip points the kernel had
# at boot. Keeps the config, the state, the picontrol user and the
# config.txt lines; it prints how to remove them.
#
#   sudo ./uninstall.sh
set -euo pipefail

say() { printf '==> %s\n' "$*"; }
[[ $EUID -eq 0 ]] || { echo "uninstall.sh: run it as root: sudo $0" >&2; exit 1; }

if systemctl cat picontrol.service >/dev/null 2>&1; then
    say "Stopping picontrol"
    systemctl disable --now picontrol.service
fi

if [[ -x /usr/local/bin/picontrol ]]; then
    say "Restoring the CPU fan trip points"
    /usr/local/bin/picontrol restore-trips -state-dir /var/lib/picontrol ||
        echo "    Couldn't restore them; a reboot puts back the kernel's defaults."
fi

say "Removing the binary, the unit, the polkit rule and the sysusers file"
rm -f /usr/local/bin/picontrol /usr/local/bin/picontrol.previous \
    /etc/systemd/system/picontrol.service \
    /etc/polkit-1/rules.d/50-picontrol.rules \
    /etc/sysusers.d/picontrol.conf
systemctl daemon-reload

cat <<'EOF'
==> Done. Kept, to remove by hand if you want:
    config:        sudo rm -r /etc/picontrol
    state:         sudo rm -r /var/lib/picontrol
    user:          sudo userdel picontrol
    config.txt:    the "# picontrol" lines in /boot/firmware/config.txt
                   (a backup is in config.txt.picontrol-bak)
    SunFounder:    sudo systemctl enable --now pironman5
EOF
