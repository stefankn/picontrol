# Decisions

The choices made for picontrol, our replacement for SunFounder's Pironman 5 software. The facts behind them are in [research.md](research.md).

**Status** is either *Decided* (agreed with the owner) or *Proposed* (recommended, not yet confirmed). Proposed decisions can be changed by editing this file.

## Summary

| # | Decision | Status |
|---|---|---|
| D1 | Write our own service instead of modifying SunFounder's | Decided |
| D2 | Target the standard Pironman 5 | Decided |
| D3 | Backend in Go, as a single binary | Decided |
| D4 | Svelte frontend embedded in the binary | Decided |
| D5 | picontrol sets the CPU fan curve through the kernel's trip points | Decided |
| D6 | Home network only, no login | Decided |
| D7 | Run as a dedicated user, not root | Decided |
| D8 | One JSON config file, applied live | Proposed |
| D9 | Replace the SunFounder service, don't run beside it | Decided |
| D10 | Clean implementation, no copied GPL code; MIT license | Decided |
| D11 | Short in-memory history, no InfluxDB | Decided |
| D12 | Go libraries | Proposed |
| D13 | Releases built by GitHub Actions from `v*` tags | Decided |
| D14 | Updates with `picontrol update` | Proposed |
| D15 | API described by a hand-written OpenAPI spec | Proposed |

## D1. Write our own service

**Status:** Decided

SunFounder's stack is four Python packages, a venv, a Flask server, a pre-built React bundle and InfluxDB. All of it exists to drive one I2C display, four SPI LEDs, one GPIO pin, one sysfs fan and one button. We will write one small service that does only that, using the SunFounder code as a reference for how the hardware behaves.

## D2. Target the standard Pironman 5

**Status:** Decided, and confirmed on the device. The case is a Pironman 5, first revision: the HAT reports part number `0306V10`. The fan LED and the vibration switch are not present (see research, "The tested Pi").

Hardware in scope:

- SSD1306 OLED, 128×64, I2C bus 1, `0x3C`
- 4× WS2812 LEDs, GRB, on SPI0
- Case fans, on/off on GPIO 6
- Pi 5 PWM CPU fan through sysfs
- Pi 5 power button through evdev
- If the HAT reports a revision other than V1.0: the fan LED on GPIO 5 and the vibration switch on GPIO 26 (tap to wake the OLED)

picontrol reads the HAT's `product_id` and `product_ver` from the device tree at startup, as 1.2.7 does, and enables the fan LED and the vibration switch only on revisions that have them. The config can override this.

Out of scope: the IR receiver on GPIO 13, and the Max, UPS, NAS, Mini and Pro Max models. Pins, LED count and I2C address are config values rather than constants, so other models can be added later.

## D3. Backend in Go, as a single binary

**Status:** Decided

One statically linked `linux/arm64` binary, cross-compiled on the development Mac with `GOOS=linux GOARCH=arm64 CGO_ENABLED=0`. Nothing to install on the Pi apart from the binary, a systemd unit and a config file. CGO stays off, so every hardware library must be pure Go (see D12).

Rough layout:

```
cmd/picontrol/      main: load config, start drivers and web server
internal/config/    load, validate, save, notify subscribers
internal/hw/        oled, leds, gpiofan, cpufan, button, sensors
internal/control/   fan curve, LED effects, OLED pages, button actions
internal/web/       HTTP API, WebSocket, embedded frontend
web/                Svelte source
```

## D4. Svelte frontend embedded in the binary

**Status:** Decided

- Svelte 5 with Vite, built as a static single-page app. Plain Svelte rather than SvelteKit, since there is no server rendering and no routing beyond a few tabs.
- Styling with Tailwind CSS and daisyUI components. Icons from Lucide (https://lucide.dev/). Chosen by the owner.
- Charts with LayerChart (https://layerchart.com/, MIT, Svelte 5, on d3-scale and d3-shape), chosen by the owner. Its daisyUI 5 preset (`layerchart/daisyui-5.css`) gives it the theme's colours. It costs about 400 kB of JavaScript (about 125 kB gzipped).
- The build output (`web/dist`) is included with `//go:embed` (package `web`, imported as `webui`) and served by the Go server. `web/dist/.gitkeep` is committed, so `go build`, `go vet` and `go test` work without Node; without a UI build the server shows its placeholder page. `index.html` is sent with `Cache-Control: no-cache`, and the hashed files under `assets/` as immutable.
- The build is two steps: `npm run build` in `web/`, then `go build`. A justfile runs them: `just build` and `just build-pi` run both (`just go`/`go-pi` skip the UI); `just check` runs svelte-check. just rather than make, chosen by the owner.
- Routing uses the URL hash (`#/fan`), so the file server needs no fallback to `index.html`.
- The UI gets the config and status from the WebSocket, and the allowed values (styles, pages, gestures, actions) from `GET /api/info`, so it keeps no copy of them. Each screen edits a draft of the config and saves only what changed, as a merge patch; validation errors are shown at their field by path. The LEDs screen saves as you go (debounced by 200 ms), so the case LEDs show a change at once.
- Development on the Mac, which can't reach the Pi: `just ui-dev` runs Vite with a mock backend (`web/mock/plugin.ts`, dev only), which keeps the config in memory, checks some of the values `validate.go` checks, and makes up a status once a second. Chosen by the owner.
- Screens:
  - **Status:** live temperatures, CPU fan RPM and level, case fan state, CPU, RAM, disk, IPs.
  - **Fan:** a curve editor (levels with up and down thresholds), case fan mode, a manual override.
  - **LEDs:** on/off, colour, effect, speed, brightness, with a live preview.
  - **Display:** on/off, rotation, sleep timeout, which pages appear and in what order.
  - **System:** button mapping, restart service, reboot, shut down.
- The LEDs' live preview runs in the browser: `web/src/lib/ledPreview.ts` is a port of `control.Frame` (`internal/control/leds.go`) and must be kept in step with it. It was checked against the Go code frame by frame.
- The Fan screen's manual override is not in the first UI. It needs its own backend, and the mechanism has to be checked on the Pi first (see the open questions). Agreed with the owner.

## D5. picontrol controls the CPU fan

**Status:** Decided, including the mechanism: option A, confirmed possible on the device.

picontrol replaces the kernel's fan curve with its own, configurable one. The same temperature level drives both the CPU fan and the case fans, so they stay in step.

The fan has 5 speed steps (`max_state` 4), which match the 5 levels of the default curve exactly. The default curve copies SunFounder's 5 levels (research, "Temperature levels"), but unlike SunFounder it uses the top step.

**Rejected: switch the thermal policy to `user_space`.** This was the first plan, but the owner's kernel offers only `step_wise`.

**Chosen, option A: program the kernel's trip points.** picontrol writes the curve into the kernel's thermal zone. The kernel then does the actual control, and picontrol only reads `cur_state` to drive the case fans and the UI.

- The curve is 4 temperatures, one per fan step. picontrol finds the trips whose type is `active` and never touches the `critical` trip (110 °C).
- Validation: the 4 values must be strictly increasing and between 30 °C and 90 °C. Values are written in millidegrees. The driver (`cpufan.SetCurve`) checks again, after rounding to millidegrees, and doesn't rely on the config's check.
- Write order: first the trips that go up, from the highest down, then those that go down, from the lowest up. The trips stay strictly increasing after every single write, so the kernel never sees two trips swap places. Trips that keep their value aren't written. After writing, the trips are read back, and any difference is reported.
- The hysteresis is read-only at runtime and stays at 5 °C. `GET /api/info` reports it (`fan_hyst_c`), and the Fan screen draws it as the dashed "coming down" line of the curve, but doesn't let it be edited. Changing it needs `dtparam=fan_tempN_hyst=…` in `config.txt` and a reboot; that is left for later.
- Fail-safe for free: if picontrol stops or crashes, the kernel keeps running the user's curve.
- Trip points reset to the kernel defaults on reboot, so picontrol writes them again at startup. Until then, the defaults apply, which are SunFounder's curve.
- On uninstall, the original trip values are restored. At startup, before the first write, picontrol saves the active trips to `/var/lib/picontrol/original-trips.json`, together with the boot ID (`/proc/sys/kernel/random/boot_id`). A restart in the same boot finds its own boot ID there and leaves the file alone, so the file always holds the kernel's values, not picontrol's. `picontrol restore-trips` writes them back; the uninstall script runs it. picontrol does not restore them when it stops (see fail-safe above).
- If the zone doesn't have exactly 4 active trips, or a write fails, picontrol logs a warning and leaves the kernel's curve as it is.
- The case fans follow the kernel's fan step: they run when `cur_state` is at or above the configured case fan mode, as SunFounder does. Mode 0 means always on. picontrol reads the step once a second and writes GPIO 6 only when the state changes (`internal/control/casefans.go`).
- The case fans fail on, unlike SunFounder, which switches them off (agreed with the owner):
  - the line is requested driven high, so they start on;
  - they stay on while the step can't be read, or when there is no `pwm-fan` or thermal zone;
  - they are switched on before picontrol releases the line at exit.
  On the Pi 5, a released line keeps its last value (research.md), so a clean exit leaves the fans on. After a crash, though, the kernel releases the line with whatever value it had, which may be off. So the unit still gets `ExecStopPost=/usr/bin/pinctrl set 6 op dh` (step 5); systemd runs it after a crash too.
- If the line can't be requested (for example while SunFounder's service holds it), picontrol logs it and tries again every 10 s.
- The fan LED (`hardware.fan_led`, GPIO 5) follows the case fans. It is used only when the HAT has one (later revisions) or the config says so, so the owner's `0306V10` never has pin 5 touched.

**Rejected, option B: overwrite `cur_state` once a second.** This was the fallback in case the trip points were read-only, as pm_auto does on Ubuntu. It races with the kernel, which overwrites the value whenever the temperature crosses one of its own trips. It isn't needed, since the trips are writable.

Also:

- Find the cooling device by `type` `pwm-fan`, never by index.
- If a temperature read fails, go to the highest level rather than the lowest.
- If the `pwm-fan` device is missing, keep running without CPU fan control and show that in the UI.

**LEDs** (not a separate decision; noted here because it sits beside the fans in `internal/control`):

- The effects copy SunFounder's look and timing: the same seven styles, the same cycle lengths for each `speed`, and linear brightness without gamma (research.md, "RGB LEDs").
- Each frame is computed from the time since the effect started, at most 50 frames a second. At high speeds, frames are skipped instead of slowing the cycle down.
- When the LEDs are disabled, and when picontrol stops, they go dark and the SPI device is closed. A change of `spi_device` or `count` reopens it. Changing the style restarts the effect.

**OLED** (also not a separate decision):

- The four pages and their behaviour follow SunFounder (research.md, "OLED display"). Pages change only through the button, never by themselves; `scroll_interval_s` steps through the IPs and disks within a page. The display sleeps after `sleep_timeout_s` (0 = never) and wakes on a click without changing the page.
- The icons are picontrol's own pixel art (`internal/oled/icons.go`), and the font is Go Medium: SunFounder's icons and font come with its GPL package (D10).
- `mix` differs from SunFounder's layout: three evenly spaced rows of a 20 px icon and a value (IP; CPU and temperature; RAM), without the "CPU"/"TEMP"/"RAM" labels. With the labels, the rows touched (owner's feedback on the Pi). `performance` keeps its labels.
- Sizes use powers of 1024, as `df -h` and `free -h` show them. A frame is only sent over I2C when it differs from the last one.
- When disabled, and when picontrol stops, the display is blanked, switched off and the bus released.
- The `show_shutdown_screen` button action wakes the display and shows "POWER OFF" (own power icon) instead of the page. It doesn't sleep, and the next `Next`, `Prev` or `Wake` takes it down on the page it covered; a failed shutdown calls `Wake`.

**Power button** (also not a separate decision):

- picontrol reads the raw evdev node of the device named `button.device_name` (`pwr_button`, `/dev/input/event0` on the owner's Pi) and holds its exclusive grab (`EVIOCGRAB`), so systemd-logind, whose default is `HandlePowerKey=poweroff`, never sees the presses (research.md, "The tested Pi").
- If the grab fails because another process holds it, picontrol doesn't use the button: logind would act on the same presses, so a click to change the page could power the Pi off. It logs an error and tries again every 10 s. SunFounder's library uses the button anyway. Agreed with the owner.
- Gestures use SunFounder's timings: a second press within 250 ms of a click's release makes a double click; holding for 2 s is a long press, reported once while held. A click is reported 250 ms after its release.
- The release after a long press is `long_press_released` whatever the press's length. SunFounder shows "POWER OFF" at 2 s but doesn't shut down when the press lasted over 5 s; picontrol does what the screen says.
- When the button is disabled, picontrol closes the device, and the button goes back to logind: a press then powers the Pi off.

## D6. Home network only, no login

**Status:** Decided

No accounts or passwords. Because a web page on any site the owner visits could still send requests to the Pi's address, the server will:

- reject state-changing requests whose `Origin` header doesn't match the host being served;
- accept only `application/json` bodies on write endpoints, which browsers can't send cross-site without a preflight;
- send no CORS headers.

How the API does it (`internal/web/guard.go`):

- **Host check**, added in step 3. The `Host` header must be an IP address, `localhost`, the Pi's hostname or `<hostname>.local`, or the answer is 421. Without it, a site could point its own domain name at the Pi's address (DNS rebinding): its page's requests would then carry that name in both `Origin` and `Host`, which match, so the Origin check alone would let them through, reads included.
- On anything but GET and HEAD: an `Origin` header, if present, must name the host being served (403 otherwise). curl and other clients that send none are allowed. `Content-Type` must be `application/json` or `application/merge-patch+json` (415 otherwise). This holds for the system routes too (reboot, power off, restart), which have no body, so a cross-site form can't reach them.
- The WebSocket uses the library's own Origin check, behind the same Host check.

The listen address is a config option (default `:8081`; Pi-hole and others often hold 8080), so it can be limited to one interface. It must not be exposed to the internet.

## D7. Run as a dedicated user, not root

**Status:** Decided. Built in step 5 (`deploy/`).

- The service runs as a system user `picontrol` in the groups `gpio`, `spi`, `i2c`, `input`. `deploy/picontrol.sysusers` declares the user, and `systemd-sysusers` creates it. On Raspberry Pi OS the devices are already `root:<group>`, mode `0660`, so no udev rules are needed (research.md).
- State that must outlive a restart lives in `/var/lib/picontrol` (`StateDirectory=picontrol` in the unit; `-state-dir` overrides it). For now that's only the original trip points (D5).
- Root is needed only for the thermal sysfs files. `ExecStartPre=+-/usr/local/bin/picontrol grant-trips -group picontrol` gives the `picontrol` group write access (`chgrp`, mode `0664`) to the `active` trips' `trip_point_N_temp` files (D5). `+` runs that one step as root, outside the sandbox. `-` lets the service start without the fan curve if it fails. It is a picontrol subcommand rather than a shell loop, so it finds the zone and the active trips the same way the service does (`cpufan.GrantTrips`). Nothing else in sysfs needs to be writable.
- The unit is sandboxed: `NoNewPrivileges`, an empty `CapabilityBoundingSet`, `ProtectSystem=strict` with `ReadWritePaths=/etc/picontrol`, `ProtectHome`, `PrivateTmp`, `RestrictAddressFamilies=AF_UNIX AF_INET AF_INET6 AF_NETLINK` and the like. It deliberately leaves out `ProtectKernelTunables` (it makes `/sys` read-only), and `PrivateDevices`, `ProtectClock` and `DeviceAllow` (they cut off the GPIO, SPI, I2C and input devices).
- Reboot and shutdown run `systemctl poweroff` and `systemctl reboot`, which ask logind. A polkit rule allows the `picontrol` user `org.freedesktop.login1.power-off`, `power-off-multiple-sessions`, `reboot` and `reboot-multiple-sessions`. Polkit on the owner's Pi is version 122, so the rule is a JavaScript `.rules` file. Running `systemctl` rather than calling logind over D-Bus saves a dependency; agreed with the owner.

- `POST /api/system/restart` makes picontrol exit with status 3 after the drivers have cleaned up. The unit restarts it (`Restart=on-failure`, or `RestartForceExitStatus=3`), so no polkit rule for `systemctl restart` is needed.

This matters more than usual because of D6: anyone on the network can reach the API, so the process should hold as little power as possible.

## D8. One JSON config file, applied live

**Status:** Proposed

- `/etc/picontrol/config.json`, writable by the `picontrol` user. The installer makes `picontrol` own `/etc/picontrol` itself, since saving renames a temporary file in that directory. It writes no config file: a missing one means the defaults, and the first change from the UI creates it.
- All changes from the UI apply immediately, without a restart. Each driver subscribes to its section of the config. The exception is `server.listen`: it applies at the next start, because a wrong address applied live would lock the UI out.
- The UI changes the config with `PATCH /api/config`, a JSON merge patch (RFC 7396): it sends only the keys to change, such as `{"leds": {"color": "#ff0000"}}`. Objects merge, other values (arrays too) replace the old ones, and `null` puts a key back to its default, so `"hardware": {"fan_led": null}` means "detect from the HAT" again. Unknown keys and values of the wrong type are rejected with their paths, like invalid values. Agreed with the owner.
- Writes are atomic: write a temporary file, then rename it.
- Unknown keys are kept; invalid values are rejected with an error the UI can show.
- JSON rather than TOML, because the file is mostly written by the service and comments would be lost on each save anyway.
- Nested sections, one per driver (`server`, `hardware`, `fan`, `leds`, `oled`, `button`), plus a top-level `temperature_unit`. Agreed with the owner. Pins and bus addresses live in the section of the driver that uses them. The schema and defaults are in `internal/config`.
- `oled.rotation` is 0 or 180 only. SunFounder's keys allow 90 and 270, but its driver only turns the image by 180°, and portrait would need its own page layouts on the 128×64 screen. Agreed with the owner.
- Keys missing from the file take their default values. An invalid file stops the service at startup with the bad fields named.
- No import of the SunFounder settings (decided with the owner): picontrol starts with its own defaults, and the settings are made in the web UI.

## D9. Replace the SunFounder service

**Status:** Decided. Built in step 5: `deploy/install.sh` and `deploy/uninstall.sh`.

The two services can't share GPIO 6, SPI0, the OLED or the power button grab. Seen on the owner's Pi: SunFounder 1.2.7 keeps writing to `/dev/spidev0.0` even with its LEDs disabled, so picontrol's LEDs flicker while it runs (research.md, "RGB LEDs"). The unit has `Conflicts=pironman5.service`, so starting one stops the other. `install.sh`, run as root from the release tarball, will:

1. Stop and disable `pironman5.service`. It leaves `influxdb.service` alone (agreed with the owner): another program might use it. Disabling InfluxDB, and uninstalling the SunFounder software, are left to the owner.
2. Make sure I2C and SPI are enabled in `/boot/firmware/config.txt` (`dtparam=i2c_arm=on`, `dtparam=spi=on`). Today they are on only because the HAT EEPROM makes the firmware load `sunfounder-pironman5.dtbo` (research.md, "The tested Pi"). With these lines they stay on if that file is removed. Lines already present are left as they are. The change needs no reboot while the overlay is still there.
3. Install the binary (`/usr/local/bin/picontrol`), the user, the unit and the polkit rule, then enable and start picontrol. No udev rules are needed: the devices already belong to the `gpio`, `spi`, `i2c` and `input` groups (research.md). No default config is written (D8).

Running `install.sh` again updates picontrol and keeps its config. `uninstall.sh` stops picontrol, runs `restore-trips`, and removes the binary, the unit, the rule and the sysusers file. It keeps the config, the state, the user and the `config.txt` lines, and prints how to remove them.

## D10. Clean implementation, no copied GPL code

**Status:** Decided. picontrol is MIT-licensed (`LICENSE`, copyright "stefankn"), chosen by the owner.

The SunFounder repositories are GPL-2.0. picontrol uses them as documentation of hardware behaviour (addresses, pins, timings, sysfs paths) but does not copy their code, so it can be MIT-licensed. Porting their code directly would make picontrol GPL, so it stays out.

Why MIT: its "as is", no-liability clause covers the README's disclaimer, it adds no obligations beyond those of the dependencies, and it is what a small hobby tool is expected to use. Everything picontrol builds in is already under a permissive license: the Go modules (MIT, ISC, BSD), the Go font (BSD-style), and Svelte, Tailwind CSS, daisyUI, Lucide, LayerChart, d3 and Swagger UI in the web UI (MIT, ISC, BSD-3-Clause, Apache-2.0, and one Unlicense helper in LayerChart's dependencies).

## D11. Short in-memory history, no InfluxDB

**Status:** Decided with the owner. Built; not yet seen on the Pi.

A ring buffer of one hour of samples at 1 s, held in memory (`internal/history`, 3600 samples, about 100 KB) and lost on restart. Agreed with the owner:

- **What:** CPU temperature, the CPU fan's step and RPM, CPU %, memory %, and whether the case fans are on. Disks and IPs are left out: they hardly change.
- **How long:** one hour, a constant, not a config key.
- **Filled by** the hub's 1 s sampler (`internal/web/hub.go`), so nothing else reads the hardware.
- **API:** `GET /api/history?from=&to=` (unix seconds, both optional) answers one array per value, oldest first, with `interval_s`. The time range and `interval_s` let a coarser or longer store answer through the same route later. The UI fetches it on every WebSocket connect (only what it missed after a reconnect) and adds each `status` message itself; there is no new WebSocket message.
- **UI:** charts drawn with LayerChart (D4) in `web/src/lib/TimeChart.svelte`, with a tooltip and crosshair on hover. They were plain SVG at first; the owner chose LayerChart for the tooltips. The Status screen has a History card (5 min, 15 min, 1 h): temperature with the fan step and case fans under it, the fan's RPM, CPU and memory. The Fan screen shows the last 15 minutes of temperature against the curve's trip points.

**Later, if wanted:** a longer history, as a coarser in-memory ring (such as 1-minute averages for 24 h) or SQLite, behind the same route. Prometheus would be a separate `GET /metrics` with the current values, next to this buffer, not in place of it; the D6 Host check has to let a scraper through.

## D12. Go libraries

**Status:** Proposed. All pure Go (D3).

| Need | Library |
|---|---|
| GPIO (case fans) | `github.com/warthog618/go-gpiocdev`. Uses the GPIO character device; finds the RP1 chip by its label `pinctrl-rp1` (`gpiochip15` on the owner's Pi). |
| I2C | Raw i2c-dev through `golang.org/x/sys/unix` (`internal/hw/ssd1306`): select the address with one ioctl, then plain writes. Same reasons as for SPI. |
| SPI | Raw spidev through `golang.org/x/sys/unix` (`internal/hw/ws2812`). The LEDs need only mode 0, 8 bits, the clock and one `write` per frame: about 40 lines, no new dependency and no periph host initialisation. `x/sys` is already there through go-gpiocdev. |
| OLED | Own SSD1306 driver (init sequence from the datasheet). Pages drawn with `image` and `golang.org/x/image/font/opentype`, in Go Medium from `golang.org/x/image/font/gofont` (BSD licence). |
| WS2812 over SPI | Own encoder: each data bit becomes one SPI byte at 6.4 MHz, as `neopixel_spi` does (research.md, "RGB LEDs"). |
| Power button | Raw evdev through `golang.org/x/sys/unix` (`internal/hw/evdev`): find the node in `/proc/bus/input/devices`, `EVIOCGRAB`, then read 24-byte `input_event` records. Like SPI and I2C, no new dependency. Agreed with the owner. |
| System stats | Own small readers of `/proc` and `/sys` (`internal/stats`): CPU from `/proc/stat`, memory from `/proc/meminfo`, disks from `/proc/mounts` and `statfs`, IPs from `net.Interfaces`. gopsutil can still come in if step 3 needs much more. |
| HTTP | standard library `net/http` |
| WebSocket | `github.com/coder/websocket` |
| OpenAPI checks (tests only) | `github.com/pb33f/libopenapi` and `libopenapi-validator` (D15). Imported only by `internal/web`'s tests, so they are not in the binary. |
| Shutdown/reboot | `systemctl poweroff` / `systemctl reboot` through `os/exec` (D7). Agreed with the owner. |

## D13. Releases built by GitHub Actions from `v*` tags

**Status:** Decided. Agreed with the owner; `v0.1.0` was released this way and verified on the Pi (research.md, "The tested Pi").

- A release is a semver tag `vX.Y.Z` on `main`, or `vX.Y.Z-rc.N` and the like for a pre-release. `just release X.Y.Z` checks that the tree is clean, that `main` matches `origin/main` and that the tag is new. It then runs `just vet test check`, creates the annotated tag and pushes it.
- The tag starts `.github/workflows/release.yml`. It runs `just ui vet test check`, then `just dist`, and publishes a GitHub release with generated notes. A tag with a `-` becomes a pre-release. It uses the built-in `GITHUB_TOKEN` and needs no secrets. `workflow_dispatch` with a tag builds an existing tag again and replaces its assets.
- The assets are `picontrol_X.Y.Z_linux_arm64.tar.gz` and `SHA256SUMS`. The tarball holds a folder of the same name with the binary, `README.md`, `install.sh` and `uninstall.sh`, and `deploy/` with the unit, the sysusers file and the polkit rule. Its files belong to root in the archive.
- The binary is built in CI, not on the Mac, so a release doesn't depend on the state of a local checkout. `just dist` builds the same tarball locally. The version comes from `git describe`, as before. `picontrol version` prints it.
- `.github/workflows/ci.yml` runs the same checks on every push to `main` and on pull requests.

## D14. Updates with `picontrol update`

**Status:** Proposed. Agreed with the owner as a plan. The update from `v0.3.0` to `v0.4.0` worked on the Pi (research.md, "The tested Pi"); the rollback is not yet seen. Modelled on `finch-update` in the owner's Finch project.

`sudo picontrol update` updates picontrol to the latest release in one step, instead of downloading the tarball and running `install.sh` by hand.

- A subcommand of the binary, in Go (`internal/update`, `cmd/picontrol/update.go`), not a shell script: Raspberry Pi OS has no `jq`, and the command comes with the binary. Standard library only.
- The repository is public, so it needs no GitHub token. It asks `GET /repos/stefankn/picontrol/releases/latest`, which leaves pre-releases out, or `/releases/tags/<tag>` with `-version`.
- If the release's tag equals the running binary's version, it is up to date and stops. Plain equality: a development build counts as different. `-check` only prints what is installed and what is out, and needs no root.
- It downloads `picontrol_X.Y.Z_linux_arm64.tar.gz` and `SHA256SUMS` (D13) into a temporary folder, checks the checksum and unpacks the tarball. Unpacking writes only folders and regular files, and refuses paths outside the folder.
- It copies `/usr/local/bin/picontrol` to `picontrol.previous`, then runs the release's own `install.sh`. That way changes to the unit, the polkit rule and the sysusers file come along, not just the binary. `install.sh` already fails when picontrol doesn't stay up.
- If `install.sh` fails, it copies `picontrol.previous` back and restarts picontrol. Only the binary is put back; the new release's unit and polkit rule stay. `uninstall.sh` also removes `picontrol.previous`.
- `-version vX.Y.Z` installs a given release, which is also how to go back.

**"New version available" in the web UI.** Built. The header badge works on the Pi (research.md, "The tested Pi"); "Check now" is not yet seen there.

- `update.Checker` (`internal/update/checker.go`) looks up the latest release with `update.Client.Latest` at startup and then every 6 hours, or 30 minutes after a failed lookup. A failed lookup keeps the last result and is logged once per run of failures.
- The config key `updates.check` (on by default, a toggle on the System page) turns it off. Off means no requests to GitHub, and the result is cleared.
- `GET /api/update` returns the cached result and never waits on GitHub. It is a route of its own, not part of `web.Info`, because a release can come out while the UI is open: the UI asks on every WebSocket connect and every 30 minutes. `POST /api/update` can go next to it later.
- "Check now" on the System page sends `POST /api/update/check`, which has `Run` make a lookup at once (`Checker.Check`) and waits for it, so the lookups stay in one goroutine and the next scheduled one moves 6 hours on. It answers 409 while `updates.check` is off and 502 with GitHub's error when the lookup fails. Within a minute of a good lookup it answers from the cache instead, since GitHub allows 60 requests an hour without a token. The button is off unless `updates.check` is on both in the saved config and in the form.
- `update.Newer` compares `vMAJOR.MINOR.PATCH` and ignores what follows, so `v0.4.0-3-gabc123-dirty` counts as `v0.4.0`. A version that doesn't parse, such as `dev`, never shows the notice. `picontrol update` itself still uses plain equality.
- The header shows a badge "vX.Y.Z available" next to the version, linking to the System page. The System page's About card links to the release notes and names `sudo picontrol update`.

**Later:** an Update button in the web UI.

- Button: the service is sandboxed and not root (D7), so it can't install itself. A one-shot `picontrol-update.service` runs `picontrol update` as root, and the polkit rule lets user `picontrol` start just that unit, as it does for power-off and reboot. `POST /api/update` starts it, behind the D6 guard. The update restarts picontrol, so the UI reconnects over the WebSocket and sees the new version. The outcome is in `journalctl -u picontrol-update`.

## D15. API described by a hand-written OpenAPI spec

**Status:** Proposed. Agreed with the owner as a plan. Released in `v0.4.0` and verified on the Pi (research.md, "The tested Pi").

- `internal/web/openapi.yaml` describes the HTTP API in OpenAPI 3.1. It is written by hand (spec-first, no annotations or generator in Go), and embedded in the binary. `GET /api/openapi.yaml` serves it with `info.version` set to the running version. The WebSocket gets a description in prose and a `WSMessage` schema, since OpenAPI can't describe its messages.
- Tests keep it in step with the code. The API routes are a table (`Server.apiRoutes`), and `TestSpecRoutes` checks that the spec lists the same ones. `rig.do` in `server_test.go` checks every answer whose route the spec describes against the spec's schemas and status codes, the guard's 421, 403 and 415 included. `TestSpecIsValid` checks the spec itself. The libraries (pb33f's libopenapi and libopenapi-validator, D12) are used only in tests.
- The UI's types come from the spec: `openapi-typescript` generates `web/src/lib/api.gen.ts`, which is committed, and `types.ts` names its schemas. `just gen-types` regenerates it; `just check`, and so CI, fails when it is out of date. `openapi-typescript` 7 asks for TypeScript 5; an npm `overrides` entry lets it use the UI's TypeScript 6.
- Swagger UI (`swagger-ui-dist`) is built into the UI as a second page, `/api-docs.html`, linked from the header (book icon) and the System screen. It is embedded rather than loaded from a CDN, so it works without internet; it adds about 1.8 MB to the binary. "Try it out" works because the page has the same origin as the API. The page adds `Content-Type: application/json` to writes without a body, which the D6 guard needs. It follows the system's light or dark setting by putting Swagger UI's own `dark-mode` class on `<html>`; Swagger UI has the dark theme but nothing that applies it. `swagger-ui-dist`'s install-time analytics (`@scarf/scarf`) is turned off in `package.json`.
- The spec has no `servers`: the API is always at the root of picontrol's address.

## Open questions

- ~~The project license (D10).~~ Decided with the owner: MIT.
- ~~Should custom OLED pages (free text, extra sensors) be part of the first version?~~ Decided with the owner: the first version has only SunFounder's four pages (`mix`, `performance`, `ips`, `disk`); custom pages come in a later step.
- Should the curve editor offer a separate CPU fan curve, or is one shared level enough? D5 assumes one shared level: the case fans follow the kernel's fan step.
- How should the Fan screen's manual override work, with the kernel controlling the fan (D5, option A)? Candidates: write the pwm-fan cooling device's `cur_state` (the `step_wise` governor may overwrite it at the next poll), or move the trip points for a while. Both need a check on the Pi, and an API route with a time limit, so a forgotten override can't leave the fan off.
