<p align="center">
  <img src="docs/assets/icon.svg" width="128" height="128" alt="picontrol icon: a case with a display, a fan and four RGB LEDs">
</p>

<h1 align="center">picontrol</h1>

<p align="center">
  A small, single-binary replacement for the Pironman 5 case software on the Raspberry Pi 5.
</p>

---

picontrol drives the hardware of the [Pironman 5](https://www.sunfounder.com/products/pironman-5) case: the OLED display, the RGB LEDs, the case fans, the CPU fan curve and the power button. It is one Go binary with an embedded web UI. There is no Python, no virtualenv and no database to install.

> **Status: works, not yet installable.** All the parts work and have been tested on a Pironman 5 (`0306V10`): the CPU fan curve, the case fans, the LEDs, the OLED, the power button, the HTTP API and the web UI. Still missing: the installer (systemd unit, polkit rule, install script). Until it exists, picontrol is started by hand, as root, with the SunFounder service stopped.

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

## Try it

### Get the binary

Each [release](https://github.com/stefankn/picontrol/releases) has a `linux_arm64` tarball and a `SHA256SUMS` file. On the Pi:

```sh
v=0.1.0
curl -LO https://github.com/stefankn/picontrol/releases/download/v$v/picontrol_${v}_linux_arm64.tar.gz
curl -LO https://github.com/stefankn/picontrol/releases/download/v$v/SHA256SUMS
sha256sum -c SHA256SUMS
tar xzf picontrol_${v}_linux_arm64.tar.gz
cp picontrol_${v}_linux_arm64/picontrol /tmp/picontrol
/tmp/picontrol version
```

Or build it yourself. You need Go 1.27 or later, Node.js with npm (for the web UI) and [just](https://just.systems/) on the machine you build on:

```sh
just build-pi        # bin/picontrol for linux/arm64, web UI embedded
scp bin/picontrol <pi>:/tmp/picontrol
```

### Look at the hardware

```sh
/tmp/picontrol probe -watch 1s
```

`probe` prints what picontrol finds on the Pi:

- the HAT revision;
- the thermal zone and its trip points;
- the CPU fan's step and RPM;
- the case fan's GPIO line, and who holds it;
- whether the LEDs' SPI device exists;
- whether the OLED's I2C bus exists;
- the power button's input device, and whether it can be read.

It only reads, needs no root, and can run alongside the SunFounder service.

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

### Run the service

Stop the SunFounder service first. Both programs drive the same SPI bus and GPIO line, so the LEDs flicker and the case fans can't be claimed while it runs:

```sh
sudo systemctl stop pironman5
sudo /tmp/picontrol -config /tmp/picontrol.json -state-dir /tmp/picontrol-state
```

The web UI is then at `http://<pi>:8081/`; set `server.listen` in the config if that port is taken. A missing config file means all defaults.

The service needs root for now, because it writes the fan curve from the config (`fan.trips_c`) to the kernel's trip points. It first saves the trips the kernel had in the state directory (default `/var/lib/picontrol`), and `picontrol restore-trips -state-dir …` writes them back. A reboot also resets them to the kernel's defaults. Once installed, picontrol will run as its own user, with only the trip point files made writable for it.

## Development

```sh
just vet test    # go vet, and tests with the race detector
just check       # type-check the web UI
just ui-dev      # the web UI with a mock backend, no Pi needed
just build       # for the development machine
just build-pi    # GOOS=linux GOARCH=arm64 CGO_ENABLED=0
just dist        # the release tarball and SHA256SUMS in dist/
just release 1.2.3   # tag v1.2.3 and push it; GitHub Actions publishes the release
```

The project uses pure Go libraries only, so the binary cross-compiles without a C toolchain.

```
cmd/picontrol/      main, and the probe, restore-trips and version commands
internal/config/    load, validate and save the config; notify subscribers
internal/hw/        hardware drivers
internal/control/   case fans, LED effects, OLED paging, button gestures and actions
internal/oled/      the OLED pages: layout, icons, font
internal/stats/     CPU, memory, IP and disk readings
internal/web/       HTTP API, WebSocket, serving the UI
web/                Svelte 5 UI (Tailwind CSS, daisyUI), embedded from web/dist
web/mock/           mock backend for just ui-dev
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
