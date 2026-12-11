#!/usr/bin/env bash
# Installs or updates picontrol on a Raspberry Pi 5 in a Pironman 5 case
# (D7, D9). Run it as root from the unpacked release:
#
#   sudo ./install.sh
#
# From a checkout, give the binary: sudo deploy/install.sh bin/picontrol
#
# Running it again updates picontrol and keeps its config.
set -euo pipefail

here="$(cd "$(dirname "$0")" && pwd)"
bin="${1:-$here/picontrol}"
if [[ -f "$here/picontrol.service" ]]; then
    deploy="$here"
else
    deploy="$here/deploy"
fi

say() { printf '==> %s\n' "$*"; }
fail() { printf 'install.sh: %s\n' "$*" >&2; exit 1; }

[[ $EUID -eq 0 ]] || fail "run it as root: sudo $0"
[[ "$(uname -m)" == aarch64 ]] || fail "picontrol is built for a 64-bit Raspberry Pi OS (aarch64), not $(uname -m)"
[[ -d /run/systemd/system ]] || fail "systemd isn't running"
[[ -x "$bin" ]] || fail "no picontrol binary at $bin"
for f in picontrol.service picontrol.sysusers 50-picontrol.rules; do
    [[ -f "$deploy/$f" ]] || fail "missing $deploy/$f"
done
[[ -d /etc/polkit-1/rules.d ]] || fail "no /etc/polkit-1/rules.d; is polkit installed?"

say "Installing $("$bin" version) to /usr/local/bin/picontrol"
# install unlinks the old file first, so this works while it runs.
install -m 0755 "$bin" /usr/local/bin/picontrol

say "Creating the picontrol user (groups gpio, spi, i2c, input)"
install -D -m 0644 "$deploy/picontrol.sysusers" /etc/sysusers.d/picontrol.conf
systemd-sysusers /etc/sysusers.d/picontrol.conf

# picontrol saves its config as a temporary file renamed over config.json,
# so it needs to own the directory. A missing config.json means the
# defaults; the first change in the web UI writes it.
install -d -o picontrol -g picontrol -m 0755 /etc/picontrol
if [[ -f /etc/picontrol/config.json ]]; then
    chown picontrol:picontrol /etc/picontrol/config.json
fi

say "Installing the polkit rule and the systemd unit"
install -m 0644 "$deploy/50-picontrol.rules" /etc/polkit-1/rules.d/50-picontrol.rules
install -m 0644 "$deploy/picontrol.service" /etc/systemd/system/picontrol.service
systemctl daemon-reload

# I2C (OLED) and SPI (LEDs) are on today because the HAT EEPROM loads
# SunFounder's overlay. These lines keep them on without it (D9).
config_txt=/boot/firmware/config.txt
[[ -f $config_txt ]] || config_txt=/boot/config.txt
if [[ -f $config_txt ]]; then
    missing=()
    grep -Eq '^[[:space:]]*dtparam=([^#]*,)?i2c(_arm)?(=on)?([,[:space:]#]|$)' "$config_txt" ||
        missing+=(dtparam=i2c_arm=on)
    grep -Eq '^[[:space:]]*dtparam=([^#]*,)?spi(=on)?([,[:space:]#]|$)' "$config_txt" ||
        missing+=(dtparam=spi=on)
    if ((${#missing[@]})); then
        say "Adding ${missing[*]} to $config_txt"
        [[ -f $config_txt.picontrol-bak ]] || cp -p "$config_txt" "$config_txt.picontrol-bak"
        {
            printf '\n[all]\n# picontrol: I2C for the OLED, SPI for the LEDs\n'
            printf '%s\n' "${missing[@]}"
        } >>"$config_txt"
        echo "    No reboot needed while I2C and SPI are already on."
    fi
else
    echo "    No config.txt found; make sure I2C and SPI are enabled."
fi

if systemctl cat pironman5.service >/dev/null 2>&1; then
    say "Stopping and disabling pironman5 (the SunFounder service)"
    systemctl disable --now pironman5.service
fi

say "Starting picontrol"
systemctl enable picontrol.service
systemctl restart picontrol.service
sleep 2
if ! systemctl is-active --quiet picontrol.service; then
    journalctl -u picontrol.service -n 20 --no-pager || true
    fail "picontrol didn't stay up; see the log above"
fi

say "Done. The web UI: http://$(hostname).local:8081/ (or the port in server.listen)"
echo "    Logs: journalctl -u picontrol -f"
