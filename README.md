<p align="center">
  <img src="docs/assets/icon.svg" width="128" height="128" alt="picontrol logo: a three-blade fan">
</p>

<h1 align="center">picontrol</h1>

<p align="center">
  A small, single-binary replacement for the Pironman 5 case software on the Raspberry Pi 5.
</p>

<p align="center">
  <a href="https://github.com/stefankn/picontrol/actions/workflows/ci.yml"><img src="https://github.com/stefankn/picontrol/actions/workflows/ci.yml/badge.svg?branch=main" alt="ci"></a>
  <a href="https://github.com/stefankn/picontrol/actions/workflows/release.yml"><img src="https://github.com/stefankn/picontrol/actions/workflows/release.yml/badge.svg" alt="release"></a>
</p>

---

picontrol drives the hardware of the [Pironman 5](https://www.sunfounder.com/products/pironman-5) case: the OLED display, the RGB LEDs, the case fans, the CPU fan curve and the power button. It is one Go binary with an embedded web UI. There is no Python, no virtualenv and no database to install.

> **Status: usable.** All the parts work and have been tested on a Pironman 5 (`0306V10`): the CPU fan curve, the case fans, the LEDs, the OLED, the power button, the HTTP API and the web UI. The installer is new and still being tested on the Pi. It replaces the SunFounder service, which stays installed but is disabled.

This is an unofficial project. It isn't affiliated with or endorsed by SunFounder.

## Goals

- **One binary.** A statically linked `linux/arm64` executable, a systemd unit and a JSON config file.
- **Your fan curve.** Set the four CPU fan temperatures yourself. picontrol writes them to the kernel's thermal trip points, so the kernel keeps controlling the fan even if picontrol stops. The case fans follow the same steps.
- **Live changes.** Settings changed in the web UI apply at once, without a restart.
- **Least privilege.** It runs as its own user, not as root. Only the thermal trip point files are made writable for it.
- **Web UI** with these screens:
  - **Status:** temperatures, fan speeds, CPU, memory, disk and IP addresses.
  - **Fan:** curve editor and case fan mode.
  - **LEDs:** colour, effect, speed and brightness.
  - **Display:** pages, rotation and sleep timeout.
  - **System:** button actions, reboot and shutdown.

## Supported hardware

- Raspberry Pi 5 with the official 4-pin fan, or a compatible one.
- Pironman 5, standard model. The first revision (`0306V10`) is the one tested. Later revisions add a fan LED and a vibration switch; picontrol detects them from the HAT's EEPROM.

| Part | Connection |
|---|---|
| SSD1306 OLED, 128×64 | I2C bus 1, `0x3C` |
| 4× WS2812 RGB LEDs | SPI0, MOSI |
| Case fans (on/off) | GPIO 6 |
| CPU fan | kernel `pwm-fan`, through sysfs |
| Power button | evdev, `pwr_button` |

The Pironman 5 Max, Mini, Pro Max, UPS and NAS models are not supported yet. Pins and addresses are config values, so they can be added later.

## Install

On the Pi, download the latest [release](https://github.com/stefankn/picontrol/releases), check it and run the installer:

```sh
v=0.2.0   # the latest release; the installer is in 0.2.0 and later
curl -LO https://github.com/stefankn/picontrol/releases/download/v$v/picontrol_${v}_linux_arm64.tar.gz
curl -LO https://github.com/stefankn/picontrol/releases/download/v$v/SHA256SUMS
sha256sum -c SHA256SUMS
tar xzf picontrol_${v}_linux_arm64.tar.gz
cd picontrol_${v}_linux_arm64
sudo ./install.sh
```

`install.sh`:

- installs the binary to `/usr/local/bin/picontrol`;
- creates the system user `picontrol`, in the groups `gpio`, `spi`, `i2c` and `input`;
- installs the systemd unit and a polkit rule that lets `picontrol` shut down and reboot;
- adds `dtparam=i2c_arm=on` and `dtparam=spi=on` to `/boot/firmware/config.txt` if they are missing, after backing the file up to `config.txt.picontrol-bak`. The HAT already turns I2C and SPI on through SunFounder's overlay, so no reboot is needed; these lines keep them on if that overlay is ever removed;
- stops and disables `pironman5`, the SunFounder service. It doesn't uninstall it, and it leaves InfluxDB alone;
- starts picontrol, and enables it at boot.

The web UI is then at `http://<hostname>.local:8081/`, and the log is in `journalctl -u picontrol -f`. The settings live in `/etc/picontrol/config.json`. Until the first change in the UI there is no file, and the defaults apply.

**Update:**

```sh
picontrol update -check     # is a newer release out?
sudo picontrol update       # install it
```

`picontrol update` looks up the latest release on GitHub, downloads it with its `SHA256SUMS`, checks the checksum and runs the release's own `install.sh`, so a new unit file or polkit rule comes along too. It keeps the config. The binary it replaces stays in `/usr/local/bin/picontrol.previous`; if `install.sh` fails, for example because picontrol doesn't stay up, it puts that binary back and restarts it. To install a particular release, also to go back to an earlier one: `sudo picontrol update -version v0.2.0`.

Releases before `update` came in (0.2.0 and earlier) don't have the command: update those once by hand, by running `install.sh` from a newer release.

**Uninstall:** `sudo ./uninstall.sh`. It stops picontrol, puts the kernel's fan trip points back and removes what `install.sh` installed. It keeps the config, the state, the user and the `config.txt` lines, and prints how to remove them. To bring the SunFounder service back, run `sudo systemctl enable --now pironman5`.

## Look at the hardware

```sh
picontrol probe -watch 1s
```

`probe` prints what picontrol finds on the Pi:

- the HAT revision;
- the thermal zone and its trip points;
- the CPU fan's step and RPM;
- the case fan's GPIO line, and who holds it;
- whether the LEDs' SPI device exists;
- whether the OLED's I2C bus exists;
- the power button's input device, and whether it can be read.

It only reads, needs no root, and can run alongside the service.

```
HAT:          0306V10 (product_id 306, product_ver 10)
Fan LED:      not on this revision
Vibration:    not on this revision
Thermal zone: thermal_zone0
Trips:
  0  critical   110.0 °C  hyst 0.0 °C
  1  active      50.0 °C  hyst 5.0 °C
  2  active      60.0 °C  hyst 5.0 °C
  3  active      67.5 °C  hyst 5.0 °C
  4  active      75.0 °C  hyst 5.0 °C
CPU fan:      cooling_device0, max_state 4
Case fan:     gpiochip15 line 6, output, used by "picontrol-case-fans"
LEDs:         /dev/spidev0.0 present, spidev buffer 4096 bytes, up to 150 LEDs
OLED:         /dev/i2c-1 present, display expected at 0x3c
Button:       pwr_button at /dev/input/event0, readable
20:25:02  temp 43.5 °C  step 0  rpm 0
20:25:03  temp 43.5 °C  step 0  rpm 0
```

## Development

```sh
just vet test    # go vet, and tests with the race detector
just check       # type-check the web UI, and check web/src/lib/api.gen.ts is current
just gen-types   # regenerate the UI's API types from internal/web/openapi.yaml
just ui-dev      # the web UI with a mock backend, no Pi needed
just build       # for the development machine
just build-pi    # GOOS=linux GOARCH=arm64 CGO_ENABLED=0
just dist        # the release tarball and SHA256SUMS in dist/
just lint-sh     # shellcheck the install scripts
just release 1.2.3   # tag v1.2.3 and push it; GitHub Actions publishes the release
```

The project uses pure Go libraries only, so the binary cross-compiles without a C toolchain.

To try a build on the Pi without installing it, stop the installed service and `pironman5`: they drive the same SPI bus, GPIO line, OLED and button. Then run the binary as root, since it writes the fan curve to the kernel's trip points. It saves the kernel's own trips in the state directory first; `picontrol restore-trips -state-dir …` or a reboot puts them back.

```sh
scp bin/picontrol <pi>:/tmp/picontrol
ssh <pi>
sudo systemctl stop picontrol pironman5
sudo /tmp/picontrol -config /tmp/picontrol.json -state-dir /tmp/picontrol-state
```

To install a build instead, copy `deploy/` along with it and run `sudo deploy/install.sh /tmp/picontrol` on the Pi.

```
cmd/picontrol/      main, and the probe, grant-trips, restore-trips and version commands
internal/config/    load, validate and save the config; notify subscribers
internal/hw/        hardware drivers
internal/control/   case fans, LED effects, OLED paging, button gestures and actions
internal/oled/      the OLED pages: layout, icons, font
internal/stats/     CPU, memory, IP and disk readings
internal/web/       HTTP API (described in openapi.yaml), WebSocket, serving the UI
web/                Svelte 5 UI (Tailwind CSS, daisyUI), embedded from web/dist
web/mock/           mock backend for just ui-dev
deploy/             systemd unit, sysusers file, polkit rule, install.sh, uninstall.sh
docs/               research and design decisions
.github/workflows/  ci (checks on main and pull requests) and release (on v* tags)
```

To release, run `just release X.Y.Z` on a clean, pushed `main`. It runs the checks, tags `vX.Y.Z` and pushes the tag. GitHub Actions then builds the tarball and publishes the release.

The config file is `/etc/picontrol/config.json`. It has one section per part: `server`, `hardware`, `fan`, `leds`, `oled` and `button`. Keys missing from the file take their default values.

### API

picontrol serves its API on `server.listen` (default `:8081`). There is no login, so keep it on the home network (D6). `/` serves the web UI. A binary built without the UI (`just go` with an empty `web/dist`) shows a placeholder page there instead, with the live status and config.

| Route | Does |
|---|---|
| `GET /api/info` | version, HAT part number, and the values the config allows |
| `GET /api/config` | the config |
| `PATCH /api/config` | change it with a JSON merge patch; `null` restores a default. Invalid values give 400 with `{"errors": [{"path", "message"}]}` |
| `GET /api/status` | temperature, CPU fan, case fans, CPU, memory, disks, IPs |
| `POST /api/system/reboot`, `/poweroff` | reboot or shut down, showing "POWER OFF" on the OLED |
| `POST /api/system/restart` | restart picontrol (it exits with status 3; systemd starts it again) |
| `GET /api/ws` | WebSocket: the config, then the status every second and the config after each change |
| `GET /api/openapi.yaml` | this API in OpenAPI 3.1 |

The API is described in OpenAPI 3.1 in `internal/web/openapi.yaml`, which picontrol serves at `/api/openapi.yaml`. `/api-docs.html` shows it in Swagger UI, where requests can be tried; the book icon in the header and the System screen link to it.

Requests that change something must be `Content-Type: application/json`, and requests must address the Pi by IP address, hostname or `<hostname>.local`:

```sh
curl http://pi.local:8081/api/status
curl -X PATCH -H 'Content-Type: application/json' -d '{"leds": {"color": "#ff0000"}}' http://pi.local:8081/api/config
curl -X POST -H 'Content-Type: application/json' http://pi.local:8081/api/system/restart
```

### Background

- [docs/research.md](docs/research.md): how the SunFounder software and the case hardware work.
- [docs/decisions.md](docs/decisions.md): the design decisions and the open questions.

picontrol is a clean implementation. The SunFounder repositories (GPL-2.0) were used to learn how the hardware behaves; no code was copied from them.

## License

Not chosen yet.
