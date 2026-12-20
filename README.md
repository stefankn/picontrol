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

This is an unofficial project. It isn't affiliated with or endorsed by SunFounder.

<a href="docs/assets/screenshots/status-light.png?raw=true">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screenshots/status-dark.png">
    <img src="docs/assets/screenshots/status-light.png" alt="Status screen: temperature, fan speed, CPU, storage, network traffic and history">
  </picture>
</a>

<table>
  <tr>
    <td width="50%" align="center">
      <a href="docs/assets/screenshots/fan-light.png?raw=true">
        <picture>
          <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screenshots/fan-dark.png">
          <img src="docs/assets/screenshots/fan-light.png" alt="Fan screen: the curve editor and the temperature history">
        </picture>
      </a>
      <br>Fan curve
    </td>
    <td width="50%" align="center">
      <a href="docs/assets/screenshots/leds-light.png?raw=true">
        <picture>
          <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screenshots/leds-dark.png">
          <img src="docs/assets/screenshots/leds-light.png" alt="LEDs screen: a live preview with the effect, colour, brightness and speed">
        </picture>
      </a>
      <br>LEDs
    </td>
  </tr>
  <tr>
    <td width="50%" align="center">
      <a href="docs/assets/screenshots/display-light.png?raw=true">
        <picture>
          <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screenshots/display-dark.png">
          <img src="docs/assets/screenshots/display-light.png" alt="Display screen: the editor for a custom OLED page, with a live preview">
        </picture>
      </a>
      <br>OLED page editor
    </td>
    <td width="50%" align="center">
      <a href="docs/assets/screenshots/network-light.png?raw=true">
        <picture>
          <source media="(prefers-color-scheme: dark)" srcset="docs/assets/screenshots/network-dark.png">
          <img src="docs/assets/screenshots/network-light.png" alt="Network screen: the listening ports with the service behind each one">
        </picture>
      </a>
      <br>Network
    </td>
  </tr>
</table>

## Features

- **One binary.** A statically linked `linux/arm64` executable, a systemd unit and a JSON config file.
- **Your fan curve.** Set the four CPU fan temperatures yourself. picontrol writes them to the kernel's thermal trip points, so the kernel keeps controlling the fan even if picontrol stops. The case fans follow the same steps.
- **Live changes.** Settings changed in the web UI apply at once, without a restart.
- **Your own OLED pages.** Lay out text, icons, bars, lines and boxes with live values such as `{cpu}`, `{temp}`, `{ip}` or `{net_rx}`, through the API (see [Custom OLED pages](#custom-oled-pages)).
- **Least privilege.** It runs as its own user, not as root. Only the thermal trip point files are made writable for it.
- **Web UI** with these screens:
  - **Status:** temperatures, fan speeds, CPU, memory, disk, IP addresses and network traffic.
  - **Processes:** the running processes with their CPU and memory use, systemd unit or container, searchable and sortable; and, if you allow it, the Docker containers with their state, health, CPU, memory, network and disk use (see [Docker containers](#docker-containers)).
  - **Network:** the ports the Pi listens on, with the systemd unit or container behind each one; the open TCP connections, incoming and outgoing, with their traffic; the interfaces with their state, speed, addresses and live traffic, a chart of the last hour's traffic, the gateway and DNS servers.
  - **Fan:** curve editor and case fan mode.
  - **LEDs:** colour, effect, speed and brightness.
  - **Display:** pages, rotation and sleep timeout, a live preview, and an editor for your own pages.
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
v=0.4.0   # the latest release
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

`picontrol update` looks up the latest release on GitHub, downloads it with its `SHA256SUMS`, checks the checksum and runs the release's own `install.sh`, so a new unit file or polkit rule comes along too. It keeps the config. The binary it replaces stays in `/usr/local/bin/picontrol.previous`; if `install.sh` fails, for example because picontrol doesn't stay up, it puts that binary back and restarts it. To install a particular release, also to go back to an earlier one: `sudo picontrol update -version v0.3.0`.

**Uninstall:** `sudo ./uninstall.sh`. It stops picontrol, puts the kernel's fan trip points back and removes what `install.sh` installed. It keeps the config, the state, the user and the `config.txt` lines, and prints how to remove them. To bring the SunFounder service back, run `sudo systemctl enable --now pironman5`.

## Docker containers

picontrol shows Docker containers only if you allow it to ask Docker. Add the `picontrol` user to the `docker` group and restart picontrol:

```sh
sudo usermod -aG docker picontrol
sudo systemctl restart picontrol
```

The Processes screen then has a Containers tab, the process, port and connection badges show the containers' names, and custom OLED pages can show `{containers}`. **Membership of `docker` is the same as root access:** anyone who can talk to Docker can take over the Pi through it. picontrol only reads from Docker, but a flaw in picontrol could be used through it, and the web UI has no login. To take the access away again: `sudo gpasswd -d picontrol docker`, then restart picontrol. `install.sh` never adds the group, and leaves it alone when it is there.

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
just screenshots # retake this page's screenshots from the mock backend; needs Google Chrome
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
docs/               research on the SunFounder software and the hardware
.github/workflows/  ci (checks on main and pull requests) and release (on v* tags)
```

To release, run `just release X.Y.Z` on a clean, pushed `main`. It runs the checks, tags `vX.Y.Z` and pushes the tag. GitHub Actions then builds the tarball and publishes the release.

The config file is `/etc/picontrol/config.json`. It has one section per part: `server`, `hardware`, `fan`, `leds`, `oled` and `button`. Keys missing from the file take their default values.

### API

picontrol serves its API on `server.listen` (default `:8081`). There is no login, so keep it on the home network. `/` serves the web UI. A binary built without the UI (`just go` with an empty `web/dist`) shows a placeholder page there instead, with the live status and config.

| Route | Does |
|---|---|
| `GET /api/info` | version, HAT part number, the values the config allows, and picontrol's access to Docker |
| `GET /api/config` | the config |
| `PATCH /api/config` | change it with a JSON merge patch; `null` restores a default. Invalid values give 400 with `{"errors": [{"path", "message"}]}` |
| `GET /api/status` | temperature, CPU fan, case fans, CPU, memory, disks, IPs, network traffic per interface |
| `GET /api/processes` | the running processes with their CPU and memory use, busiest first |
| `GET /api/containers` | the Docker containers with their state and figures, once picontrol may ask Docker (see [Docker containers](#docker-containers)) |
| `GET /api/network` | the network interfaces with their addresses and traffic, the default gateways and the DNS servers |
| `GET /api/ports` | the listening TCP and UDP ports with their systemd unit or container |
| `GET /api/connections` | the open TCP connections with their direction, owner and traffic |
| `POST /api/oled/render` | draw a page, saved or not, as a PNG with the live values: `{"page": "mix"}` or `{"custom_page": {...}}` |
| `GET /api/oled/vars` | the variables custom pages show with `{var:<name>}` |
| `PATCH /api/oled/vars` | set variables (`{"vars": {"name": "value"}}`), delete them with `null`; optional `ttl_s` and `wake` |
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

### Custom OLED pages

The Display screen has an editor for them: add and arrange elements, pick live values, and see the page as the display will draw it before you save. The same can be done through the API, as below. `picontrol render -png < request.json > page.png` draws a page with example values on any machine, without a Pi.

Besides the five built-in pages, `oled.custom_pages` holds pages of your own, by name. `oled.pages` shows one as `custom:<name>`. A page is a list of elements, drawn in order on the 128×64 screen:

```sh
curl -X PATCH -H 'Content-Type: application/json' http://pi.local:8081/api/config -d '{"oled": {
  "pages": ["mix", "custom:home"],
  "custom_pages": {"home": {"elements": [
    {"type": "text", "x": 64, "y": 0, "size": 14, "align": "center", "text": "{hostname}"},
    {"type": "line", "x": 0, "y": 19, "x2": 127, "y2": 19},
    {"type": "icon", "x": 0, "y": 24, "icon": "cpu_small"},
    {"type": "text", "x": 24, "y": 29, "size": 14, "text": "{cpu}  {temp}"},
    {"type": "bar", "x": 0, "y": 52, "w": 128, "h": 8, "value": "mem"}
  ]}}}}'
```

| Element | Fields |
|---|---|
| `text` | `x`, `y` (the top of the capital letters), `size` (8–32 px), `align` (`left`, `center` or `right` of `x`), `text`, and optionally `w` (a box from `x`) and `overflow` (`clip`, `scroll` or `shrink`) |
| `icon` | `x`, `y`, `icon`: `cpu`, `temp`, `ram`, `fan` (24 px), `lan`, `wifi`, `error`, `power`, `sd`, `nvme`, `usb`, `cpu_small`, `temp_small`, `ram_small` (20 px) |
| `bar` | `x`, `y`, `w`, `h`, `value`: `cpu`, `mem`, `disk` (the root disk) or `disk:<name>` |
| `line` | from `x`, `y` to `x2`, `y2` |
| `rect` | `x`, `y`, `w`, `h`, `fill` |

Text can hold placeholders: `{cpu}`, `{temp}`, `{mem}`, `{mem_used}`, `{fan_rpm}`, `{ip}` (each IP in turn), `{hostname}`, `{uptime}`, `{time}`, `{date}`, `{disk}`, `{disk:<name>}`, such as `{disk:sda}`, `{net_rx}` and `{net_tx}` (what the Pi receives and sends, such as `12.3 Mb/s`; `{net_rx:wg0}` for one interface), `{containers}` (running and all Docker containers, such as `4/5`) and `{containers_unhealthy}`, and `{var:<name>}`, a variable set through the API (see below). A value that isn't known or set shows `--`; `{{` and `}}` are braces. The font has arrows, so `↓{net_rx} ↑{net_tx}` fits on one line at size 14. `null` deletes a page: `{"oled": {"custom_pages": {"home": null}}}`, after taking it out of `pages`. The OpenAPI spec has the full rules.

Text that is wider than its box is cut off, unless `overflow` says otherwise. The box runs from `x` to the right edge for left-aligned text (from the left edge to `x` for `right`, both sides of `x` for `center`); `w` makes it `x` to `x+w`, with `align` inside it, so text can sit beside an icon without running over it. With `"overflow": "scroll"`, text that doesn't fit pauses for 2 s, then runs left and comes round again, like a car radio's display; it starts over when the text changes, and the display redraws 10 times a second while it moves. With `"overflow": "shrink"`, it is drawn in smaller type, down to 10 px.

#### Variables

Scripts can put their own text on a custom page through variables. `PATCH /api/oled/vars` sets the variables it names and leaves the others alone; `null` deletes one. Variables live in memory only: setting them never writes to the SD card, and they are gone after picontrol restarts. `ttl_s` makes the variables a request sets expire, so stale values don't stay on screen, and `"wake": true` wakes the display. Names are 1 to 32 of `a-z`, `0-9` and `_`; values are at most 256 bytes; at most 32 variables are kept.

For example, the current song of an MPD radio, on a page such as:

```json
{"elements": [
  {"type": "text", "x": 0, "y": 0, "size": 10, "text": "NOW PLAYING"},
  {"type": "line", "x": 0, "y": 14, "x2": 127, "y2": 14},
  {"type": "text", "x": 0, "y": 22, "size": 14, "text": "{var:artist}", "overflow": "shrink"},
  {"type": "text", "x": 0, "y": 44, "size": 12, "text": "{var:title}", "overflow": "scroll"}
]}
```

with a loop on the Pi that updates it on every change (needs `mpc` and `jq`):

```sh
while mpc idle player >/dev/null; do
  curl -s -o /dev/null -X PATCH -H 'Content-Type: application/json' http://localhost:8081/api/oled/vars \
    -d "$(jq -n --arg a "$(mpc current -f %artist%)" --arg t "$(mpc current -f %title%)" \
          '{vars: {artist: $a, title: $t}, ttl_s: 3600, wake: true}')"
done
```

### Background

- [docs/research.md](docs/research.md): how the SunFounder software and the case hardware work.

picontrol is a clean implementation. The SunFounder repositories (GPL-2.0) were used to learn how the hardware behaves; no code was copied from them.

## Disclaimer

picontrol is provided "as is", without warranty of any kind. You use it at your own risk. It changes how the hardware behaves: it sets the CPU fan curve in the kernel's thermal trip points, switches the case fans, and can power off or reboot the Pi. A wrong setting or a bug can let the Pi run hot, shut it down unexpectedly or lose unsaved data. The author is not responsible for any damage to your hardware, loss of data or other harm that comes from using it.

## License

[MIT](LICENSE).
