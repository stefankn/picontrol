# Research: how the Pironman 5 software and hardware work

This document records how SunFounder's software drives the Pironman 5 case. It is the basis for picontrol, our replacement service. The decisions that follow from it are in [decisions.md](decisions.md).

## Sources

The research was done on 2026-12-10 against these repositories (branch, commit):

| Repository | Branch | Commit | Role |
|---|---|---|---|
| [sunfounder/pironman5](https://github.com/sunfounder/pironman5) | `v1` | `20c0d1e` (2026-12-01) | Product wrapper, installer, systemd service |
| [sunfounder/pm_auto](https://github.com/sunfounder/pm_auto) | `v2` | `9b0df0c` (2026-12-01) | Hardware drivers: fan, LEDs, OLED, power button |
| [sunfounder/pm_dashboard](https://github.com/sunfounder/pm_dashboard) | `v2` | `8e98232` (2026-09-24) | Flask web UI and REST API, InfluxDB history |
| [sunfounder/sf_rpi_status](https://github.com/sunfounder/sf_rpi_status) | `main` | `06e40b4` (2026-11-30) | System stats: CPU, memory, disk, network |

All four are licensed GPL-2.0.

## Software architecture

`pironman5` itself is mostly glue:

1. **Variant detection.** The case model is read from `/opt/pironman5/.variant`. If the file is missing or empty, the model is `base` (the standard Pironman 5). Each model in `pironman5/variants/products.py` lists the *modules* it has (`core`, `oled`, `ws2812`, `pwm_fan`, `gpio_fan`, `pi5_power_button`, ...). Each module adds *peripherals*, default config, and button event mappings.
2. **Config.** The modules' defaults are merged with the variant's overrides and the user's `/opt/pironman5/config.json`, and the result is written back to that file.
3. **Runtime.** `PMAuto` (from `pm_auto`) starts one asyncio "addon" per feature. Addons talk to each other over an in-process event bus (`data_changed`, `oled_wake_page_next`, `shutdown`, ...).
4. **Web UI.** `PMDashboard` (from `pm_dashboard`) serves a pre-built React bundle and a REST API under `/api/v1.0/` (`get-config`, `set-config`, `get-history`, `get-log`, ...) with Flask on port 34001. History goes to a local InfluxDB.
5. **Service.** `bin/pironman5.service` runs `pironman5 start` as **root**, ordered after `influxdb.service`.

The installer (`install.sh`) creates a Python venv in `/opt/pironman5/venv`, installs the three libraries from git, installs a device-tree overlay, and adds udev rules (`bin/99-com.rules`) that give the `gpio`, `spi`, `i2c` and `input` groups access to those devices.

We found no login on the dashboard's REST API, including `set-config`.

### Standard Pironman 5 (`base`) module set

```
core, network_info, history, oled, ws2812, pwm_fan, gpio_fan, pi5_power_button
```

The Max adds `gpio_fan_led` (fan LED on GPIO 5). The Mini has no OLED or power-button module. The Pro Max has 18 LEDs with a custom position map.

**Checking the model on the Pi:** with current versions, `cat /opt/pironman5/.variant`. The current installer always writes this file (`install.sh:653`). A missing file means an older install (see below), and then the file says nothing about the model.

### Older versions (1.2.x)

The owner's Pi runs **pironman5 1.2.7** (released 2025-04-27, commit `3b64a13`). It differs from the current code:

- **No Max support.** The Max was added on 2025-05-30 (`c131a3f`). 1.2.7 knows only the Pironman 5 and the Mini.
- **Model detection from the HAT EEPROM**, not from a file. It reads `/proc/device-tree/hat*/product_id` and `product_ver` (hex) and builds a part number such as `0306V10`. The environment variable `PIRONMAN5_PART_NUMBER` overrides it. If neither is found, it assumes `0306V10`.

  | Part number | Model |
  |---|---|
  | `0306V10` | Pironman 5, first revision |
  | `0306V` + other version | Pironman 5, later revision (`PRODUCT_VERSION = "V2"`) |
  | `0308…` | Pironman 5 Mini |

- **Extra hardware on the later Pironman 5 revision**, not listed for the standard model in the current code:
  - fan LED on **GPIO 5** (`gpio_fan_led: follow`, i.e. lit while the case fans run)
  - vibration switch on **GPIO 26** (`vibration_switch_pull_up: False`), used to wake the OLED by tapping the case
  - `oled_sleep` with `oled_sleep_timeout: 10`
- **Default RGB brightness** is 50, not 100.
- **Defaults for `0306V10`** (`pironman5/variants/pironman5v10.py`): `rgb_enable` true, `rgb_color` `#0a1aff`, `rgb_brightness` 50, `rgb_style` `breathing`, `rgb_speed` 50, `rgb_led_count` 4, `oled_enable` true, `oled_rotation` 0, `temperature_unit` `C`, `gpio_fan_pin` 6, `gpio_fan_mode` 0 (Always On).
- **Config file** is stored inside the installed package: `/opt/pironman5/venv/lib/python3.11/site-packages/pironman5/config.json`, not `/opt/pironman5/config.json`.

## Hardware, part by part

### OLED display

- **Chip:** SSD1306, 128×64, monochrome.
- **Bus:** I2C bus 1 (`/dev/i2c-1`), address `0x3C` (`0x3D` is defined as an alternative).
- **Driver:** `pm_auto/libs/ssd1306.py`, a copy of Adafruit's MIT-licensed driver, over `smbus2`. Frames are drawn with Pillow and pushed as a 1-bit buffer.
- **Pages** (`pm_auto/addons/oled/pages/`): `mix` (CPU %, temperature, RAM, IP), `performance`, `ips`, `disk`, plus a `power_off` screen. The default order is `mix, performance, ips, disk`.
- **Config keys:** `oled_enable`, `oled_rotation` (0/90/180/270; pm_auto's driver only does 0 and 180), `oled_sleep_timeout` (seconds, 0–3600, default 10), `scroll_interval` (default 3 s), `oled_pages` (ordered list), `temperature_unit` (`C`/`F`).
- **Behaviour:** redraws every 1 s; asks for IP addresses every 5 s; turns the display off after the sleep timeout and wakes on a button event.
- **Details from pm_auto v2** (`addons/oled`, read 2026-12-11):
  - Pages never advance by themselves. Only the button events "next" and "prev" change them, wrapping around at either end. `scroll_interval` is used *inside* pages: `mix` shows one IP at a time, while `ips` and `disk` show three rows at a time; each moves on every `scroll_interval`.
  - `oled_sleep_timeout` 0 means never sleep. The timer restarts on wake, on any page change, when the page list changes and when the OLED is enabled.
  - A click while asleep wakes the display on the current page without advancing; a click while awake advances. "prev" while asleep is ignored. Sleeping clears the screen and sends display off (0xAE).
  - At shutdown, a "POWER OFF" screen is shown for 2 s and then the screen is cleared. At stop, the screen is cleared and switched off.
  - Layouts on 128×64: `mix` has the IP with a LAN/Wi-Fi icon at the top ("DISCONNECTED" with an error icon when there is none), CPU % and temperature in the middle, RAM % at the bottom. `performance` has CPU and temperature at the top, RAM % with used/total and the fan's RPM below. `ips` has three rows of icon and address. `disk` has three rows of icon, used/total and a 100×5 bar.
  - The panel is initialised with: `AE`, `D5 80`, `A8 3F`, `D3 00`, `40`, `8D 14` (charge pump), `20 00` (horizontal addressing), `A1`, `C8`, `DA 12`, `81 CF`, `D9 F1`, `DB 40`, `A4`, `A6`, then `AF`. A frame sets the window with `21 00 7F` and `22 00 07` and then writes the 1024 bytes of data (control byte `0x40`). This is the standard sequence from the SSD1306 datasheet.
- **picontrol on the owner's Pi** (2026-12-11, `pironman5` disabled): all four pages show correctly, as do rotation 180 and °F, with the display at `0x3C` on `/dev/i2c-1`. On the first `mix` layout (SunFounder's, with labels) the rows were too close together; it now uses three evenly spaced rows of 20 px icons (decisions.md, OLED note).

### RGB LEDs

- **Chips:** 4× WS2812, GRB colour order (`rgb_led_count: 4`, `rgb_led_count_min: 4`). An RGB OUT header allows chaining more LEDs, in which case the count is raised.
- **Bus:** SPI0 (`/dev/spidev0.0`), MOSI only. The WS2812 timing is produced by sending the bit pattern over SPI (`adafruit-circuitpython-neopixel-spi`), so no PWM or DMA is needed.
- **Effects** (`pm_auto/addons/ws2812.py`; timings read from v2 on 2026-12-11), each one an async loop. `speed` maps linearly onto the delay per frame; brightness scales each channel as `int(x · b / 100)`, without gamma:

  | Style | Delay per frame, speed 0 → 100 | Frames per cycle | Each frame |
  |---|---|---|---|
  | solid | 1 s, no speed | — | the colour |
  | breathing | 0.1 s → 0.001 s | 200 | colour × a linear triangle 0 → 1 → 0 |
  | flow, flow_reverse | 0.5 s → 0.1 s | LED count | only `position[k]` lit, no fade |
  | rainbow, rainbow_reverse | 0.1 s → 0.005 s | 360 | LED `position[i]` gets hue `i · 360 / N + k` |
  | hue_cycle | 0.1 s → 0.005 s | 360 | all LEDs hue `k` |

  Rainbow and hue_cycle use HSV at full saturation, with brightness as the value. Only flow and rainbow use `rgb_position`. When disabled, pm_auto sends one dark frame but keeps SPI open; at stop it sends a dark frame.
  The per-style notes:
  - `solid`: fixed colour, refreshed every 1 s.
  - `breathing`: ramps 0→100→0 % over 200 steps, delay mapped from speed (0.1 s → 0.001 s per step).
  - `flow` / `flow_reverse`: one LED lit, moving along `rgb_position`.
  - `rainbow` / `rainbow_reverse`: hue spread over the LEDs, rotating.
  - `hue_cycle`: all LEDs share one hue, rotating through 360°.
- **Config keys:** `rgb_enable`, `rgb_color` (hex, default `#0a1aff`), `rgb_brightness` (0–100), `rgb_style` (default `breathing`), `rgb_speed` (0–100), `rgb_led_count`, `rgb_position` (physical order).
- **Detail:** in pm_auto v2, when RGB is disabled at startup, SPI is never opened. **Not so in the installed 1.2.7:** on the owner's Pi, with `rgb_enable: false`, `sudo fuser -v /dev/spidev0.0` showed `pironman5-servi` (root) holding the device open, and it kept writing to it. picontrol's solid red alternated with off in a beat between the two writers. With `pironman5` stopped, the off phases disappeared (2026-12-11). spidev doesn't stop two processes writing to the same device.
- **SPI encoding** (`neopixel_spi.py`, Adafruit, MIT; read 2026-12-11):
  - The SPI clock is 6.4 MHz (`frequency=6400000`), so one SPI bit lasts 156.25 ns.
  - Each WS2812 data bit becomes one SPI byte, MSB first: `0b11000000` for 0 (about 312 ns high) and `0b11110000` for 1 (about 625 ns high). One colour byte is 8 SPI bytes, so one LED is 24 SPI bytes.
  - Bytes go in GRB order.
  - The data is sent with a reset of 80 µs of zero bytes both before and after it: `round(freq * 80e-6 / 8)` = 64 bytes at 6.4 MHz. The leading reset is there because MOSI may rest high.
  - The bit patterns are fixed. The reset length uses the requested clock, because Blinka's `frequency` returns the requested value, not the one the kernel actually set.
  - Not yet known: the clock the Pi 5's RP1 SPI really runs at for a 6.4 MHz request, since it divides its own clock. A somewhat lower clock still fits the WS2812 timing.
- **picontrol on the owner's Pi** (2026-12-11, with `pironman5` stopped):
  - A solid red at brightness 50 stayed steady and the right colour: the GRB order, bit patterns, clock and reset all work.
  - Rainbow, breathing and flow ran too. The slight flicker seen then came from SunFounder's service writing to the same device (see "Detail" above).
  - `/dev/spidev0.0` is `crw-rw---- root spi`, and spidev's `bufsiz` is 4096.
  - The reset is 300 µs (WS2812B datasheet: at least 280 µs) instead of neopixel_spi's 80 µs. Not needed to fix anything seen, but in spec.

### Case fans (GPIO)

- **Pin:** BCM GPIO 6, digital on/off (`gpio_fan_pin: 6`), **high = on** (seen on the owner's Pi). No speed control.
- **RGB in the fans:** the case fans have their own LEDs, which cycle through colours by themselves whenever the fans have power. They have no data line, so they can only be switched on and off together with the fans. Don't mistake them for the WS2812 LEDs when testing.
- **Library:** `RPi.GPIO`, or `rpi-lgpio` on the Pi 5 (the installer swaps it in).
- **Control:** the fans follow a temperature *level* (0–4, see below). `gpio_fan_mode` sets the lowest level at which they run:

  | `gpio_fan_mode` | Name | Fans on at level |
  |---|---|---|
  | 0 | Always On | ≥ 0 |
  | 1 | Performance | ≥ 1 (LOW) |
  | 2 | Cool | ≥ 2 (MEDIUM) |
  | 3 | Balanced | ≥ 3 (HIGH) |
  | 4 | Quiet | ≥ 4 (FULL) |

### CPU fan (Pi 5 PWM fan)

- The official Pi 5 4-pin fan is driven by the **kernel** `pwm-fan` driver, which is linked to the CPU thermal zone.
- **Cooling device:** `/sys/class/thermal/cooling_device*/` where `type` is `pwm-fan`. `cur_state` is the speed step and `max_state` the highest step.
  - The numbering is **not stable**. On Ubuntu 26.04 `cooling_device0` is a PCIe link-speed cooler, and writing fan levels to it changed the NVMe link speed. Always find the device by its `type`.
- **Tachometer:** `/sys/devices/platform/cooling_fan/hwmon/hwmon*/fan1_input` (RPM).
- **Presence check:** a `pwm-fan` cooling device exists *and* `/sys/devices/platform/cooling_fan` exists.
- **SunFounder's behaviour:** on Raspberry Pi OS the kernel controls this fan and pm_auto only reads `cur_state` to drive the case fans from it. On Ubuntu, pm_auto writes `cur_state` itself. pm_auto clamps writes to 0–3, although the owner's Pi has `max_state` 4, so SunFounder never uses the top speed step.
- **Who wins when user space writes `cur_state`:** the `step_wise` governor recalculates its target for the fan on each poll and writes it only when the target changes, i.e. when the temperature crosses a trip point. A value written from user space therefore stays until the next crossing, then the kernel overwrites it. This is how pm_auto's Ubuntu mode works, and it is a race with the kernel, not a takeover.
- **Kernel curve:** set by `dtparam=fan_temp0=…`, `fan_temp0_hyst=…`, `fan_temp0_speed=…` (up to `fan_temp3`) in `/boot/firmware/config.txt`.

### Temperature levels (fan curve)

When the kernel does not own the fan, pm_auto reads `/sys/class/thermal/thermal_zone0/temp` once a second and moves one level up or down when the temperature leaves the current level's band. The overlapping bands give hysteresis:

| Level | Name | Leave downwards below | Leave upwards above | Power |
|---|---|---|---|---|
| 0 | OFF | — | 50 °C | 0 % |
| 1 | LOW | 45 °C | 60 °C | 30 % |
| 2 | MEDIUM | 55 °C | 67.5 °C | 50 % |
| 3 | HIGH | 62.5 °C | 75 °C | 70 % |
| 4 | FULL | 70 °C | — | 100 % |

These values are hard-coded in `pm_auto/addons/fan.py`. The web UI cannot change them.

They are the **same as the Pi 5 kernel's own fan curve**. On the owner's Pi, `/sys/class/thermal/thermal_zone0/` holds:

| Trip | Type | Temperature | Hysteresis | Fan step |
|---|---|---|---|---|
| 0 | `critical` | 110 °C | 0 | — (emergency shutdown) |
| 1 | `active` | 50 °C | 5 °C | 1 |
| 2 | `active` | 60 °C | 5 °C | 2 |
| 3 | `active` | 67.5 °C | 5 °C | 3 |
| 4 | `active` | 75 °C | 5 °C | 4 |

The fan goes to step N when the temperature passes trip N, and back down when it falls below trip N minus the hysteresis. Values in sysfs are in millidegrees (`50000` = 50 °C).

What can be changed at runtime:

- `trip_point_N_temp` is **writable by root** (`-rw-r--r--`): the kernel was built with writable trips.
- `trip_point_N_hyst` is **read-only**, so the hysteresis stays 5 °C unless changed at boot with `dtparam=fan_tempN_hyst=…` in `config.txt`.
- `trip_point_N_type` and the `cdevN_trip_point` bindings are read-only.
- Written values are lost on reboot.

### Power button (Pi 5 built-in)

- Read with `evdev` from the input device named `pwr_button`, key `KEY_POWER` (116).
- pm_auto **grabs the device exclusively**, so systemd-logind does not see the press and does not shut down straight away. If the grab fails, it carries on without it.
- Detected gestures: click, double click, long press 2 s, long press 5 s (and their releases).
- **Default mapping** (base model):

  | Gesture | Action |
  |---|---|
  | Click | Wake OLED / next page |
  | Double click | Previous page |
  | Long press | Show shutdown screen on the OLED |
  | Long press released | Shut down |

### Device-tree overlay

`overlays/sunfounder-pironman5.dtbo`, installed into the firmware overlays. On the owner's Pi it is **not** in `config.txt`: the HAT EEPROM names it, and the firmware loads it at boot (see "The owner's Pi"). Its readable strings show four fragments: two that set some node's `status` to `okay` (most likely I2C and SPI), and a `gpio-ir-receiver` on GPIO 13 (`rc-rc6-mce` keymap) with its pin setup. The IR receiver is out of scope for picontrol.

### System stats

`sf_rpi_status` reads CPU %, CPU and GPU temperature, memory, disks, network throughput and IP/MAC addresses, mostly from `/proc`, `/sys` and `psutil`. These feed the OLED pages and the dashboard.

## Permissions

| Resource | Device | Group in SunFounder's udev rules |
|---|---|---|
| GPIO | `/dev/gpiochip*`, `/dev/gpiomem*` | `gpio` |
| SPI | `/dev/spidev0.0` | `spi` |
| I2C | `/dev/i2c-1` | `i2c` |
| Power button | `/dev/input/event*` | `input` |
| Fan cooling device, thermal policy | `/sys/class/thermal/...` | root only |
| Shutdown | logind / systemd | root, or a polkit rule |

Everything except the thermal sysfs files and shutdown works for a normal user in those groups. SunFounder avoids the problem by running as root.

## Things to check on the device

- ~~The output of `cat /opt/pironman5/.variant`, to confirm the model.~~ Done: the file is missing because the Pi runs 1.2.7, and 1.2.7 has no Max support. The model is the standard Pironman 5.
- ~~The HAT revision.~~ Done: `product_id` is `0x0132` (306) and `product_ver` is `0x000a` (10), so the part number is **`0306V10`**, the first revision. It has no fan LED and no vibration switch.

## The owner's Pi

| Item | Value |
|---|---|
| Model | Pironman 5, first revision (`0306V10`) |
| SunFounder software | pironman5 1.2.7 in `/opt/pironman5/venv`, Python 3.11 |
| Config file | `/opt/pironman5/venv/lib/python3.11/site-packages/pironman5/config.json` |

Its current settings:

```json
{
    "system": {
        "data_interval": 1,
        "rgb_color": "#0a1aff",
        "rgb_brightness": 26,
        "rgb_style": "rainbow",
        "rgb_speed": 36,
        "rgb_enable": false,
        "rgb_led_count": 4,
        "temperature_unit": "C",
        "oled_enable": false,
        "oled_rotation": 0,
        "oled_disk": "total",
        "oled_network_interface": "eth0",
        "gpio_fan_pin": 6,
        "gpio_fan_mode": 3
    }
}
```

What they mean:

- **LEDs and OLED are both switched off** (`rgb_enable: false`, `oled_enable: false`). When last on, the LEDs were set to a rainbow at 26 % brightness and speed 36.
- **Case fans are in mode 3, Balanced:** they run only at level 3 (HIGH) or above, which the default curve reaches when the CPU passes 67.5 °C.
- `oled_disk: total` and `oled_network_interface: eth0` are OLED options from the older pm_auto. They choose which disk and which network interface the OLED shows. The current code has no such options.
- ~~`max_state` of the `pwm-fan` cooling device.~~ Done: `cooling_device0` is `pwm-fan`, `max_state` 4, `cur_state` 0 at the time.
- ~~Thermal policies.~~ Done: `policy` is `step_wise` and `available_policies` lists **only** `step_wise`. The `user_space` governor is not built into this kernel, so D5's first plan cannot work.
- ~~Which gpiochip is the RP1 header.~~ Done: **`gpiochip15`**, label `pinctrl-rp1`, 54 lines. The other chips (`gpiochip11`–`14`, `gpio-brcmstb@…`) belong to the SoC itself. The number is neither 0 nor 4, which confirms that the chip must be found by its label.
- ~~Whether the thermal zone's trip points can be written at runtime.~~ Done: trip temperatures are writable by root, hysteresis is not (see "Temperature levels").
- ~~Whether picontrol's read-only probe finds the hardware.~~ Done on 2026-12-10, with `picontrol probe` and SunFounder's service still running:
  - HAT read as `0306V10`.
  - `thermal_zone0` has type `cpu-thermal`.
  - The trips match the table under "Temperature levels".
  - `pwm-fan` is `cooling_device0` with `max_state` 4.
  - `fan1_input` exists and reads 0 RPM at step 0, at about 42 °C.
  - Not yet seen: the RPM at higher steps.
- ~~Whether picontrol can write and restore the fan curve.~~ Done on 2026-12-11, run as root with SunFounder's service still running:
  - The service wrote the curve `[45, 55, 65, 75]`, and `probe` read back 45 / 55 / 65 / 75 °C. The critical trip stayed at 110 °C.
  - `restore-trips` put back 50 / 60 / 67.5 / 75 °C from the state file.
  - SunFounder's service did not overwrite the trips while this ran.
  - The temperature was about 40 °C, so the fan stayed at step 0. The curve has not yet been seen to change the fan's step.
- ~~The SPI clock and bit encoding that `neopixel_spi` uses, to copy in Go.~~ Done: see "RGB LEDs". Still open: the clock the RP1 SPI really runs at.
- ~~What GPIO 6 does when picontrol drives it and releases it.~~ Done on 2026-12-11, with SunFounder's service stopped:
  - In mode 0, picontrol requested line 6 driven high: `pinctrl get 6` showed `op dh pn | hi`. While running, `probe` showed the line as an output used by `picontrol-case-fans`.
  - After SIGINT, picontrol set the line high and released it. A second later the pin was still `op dh`: **on the Pi 5, a released line keeps its last value**, and doesn't go back to an input.
  - In mode 4 at about 39 °C (step 0), picontrol switched the fans off within a second (`case fans off step=0 mode=4`).
- ~~That high means the fans run.~~ Done: after picontrol exits with GPIO 6 high, the case fans run and their RGB LEDs light up.
- ~~How the power button appears to user space.~~ Done on 2026-12-11, read-only, with SunFounder's service stopped:
  - `/proc/bus/input/devices`: name `pwr_button`, `Phys=gpio-keys/input0`, handlers `kbd event0`. `EV=3` means key and sync events only, with **no autorepeat**, so a long press has to be timed from the press event. The `KEY` bitmap `10000000000000 0` is two 64-bit words, high word first: 1 << 52 in the second word is bit 116, **`KEY_POWER`**, the only key.
  - `/dev/input/event*` are `root:input`, mode `0660`. The owner's user is in `input`, so a service in that group can read the button without root.
  - logind has no overrides (every `Handle*` line in `logind.conf` is commented out), so its defaults apply: **`HandlePowerKey=poweroff`**, `HandlePowerKeyLongPress=ignore`, `PowerKeyIgnoreInhibited=no`. Without a grab, one short press shuts the Pi down.
  - `fuser`: `systemd-logind` and `thd` (triggerhappy, user `nobody`) hold every event node open, but neither grabs it. picontrol's `EVIOCGRAB` should succeed and hide the presses from both.
  - polkit is version 122, so rules are JavaScript `.rules` files. `ls` of `/etc/polkit-1/rules.d/` and `/usr/share/polkit-1/rules.d/` printed nothing, with errors hidden. That leaves open whether the directories are empty, missing or unreadable for a normal user; on Debian `/etc/polkit-1/rules.d` is normally readable by root and `polkitd` only.
- ~~Whether picontrol's power button driver works.~~ Done on 2026-12-11, run as root with SunFounder's service stopped:
  - `probe` showed `pwr_button at /dev/input/event0, readable`, and the service logged `power button opened`.
  - Clicks paged the OLED, a double click went back, a 2 s hold showed "POWER OFF", and the release did nothing while `long_press_released` was `none`. **No press powered the Pi off**, so the grab keeps the presses from systemd-logind.
  - `fuser` listed picontrol beside systemd-logind and thd: they keep the node open but get no events while the grab is held.
  - Ctrl-C ended picontrol within a second, so closing the device does end the blocked `Read`.
  - With the default mapping, a long press and release shut the Pi down cleanly (`systemctl poweroff`, as root).
- ~~Whether the HTTP API and WebSocket work on the Pi.~~ Done on 2026-12-11, run as root with SunFounder's service stopped:
  - **Port 8080 is already taken on the owner's Pi** by another program, so the test ran with `server.listen` set to `:8081`.
  - From the Mac, the placeholder page at `http://pi.local:8081/` showed the status every second and the config updating live.
  - A `PATCH` changed the LEDs at once, and `null` put the defaults back. Out-of-range values gave 400, a foreign `Host` gave 421, and a foreign `Origin` gave 403.
  - `POST /api/system/restart` made picontrol exit with status 3.
- ~~Whether the Svelte UI works.~~ Done on 2026-12-11. The owner reported that it works both with `make ui-dev` on the Mac and on the Pi, from the binary `make build-pi` built (UI embedded, on `:8081`). The Makefile has since become a justfile, with the same recipe names.
- ~~Whether a release built by GitHub Actions (D13) runs on the Pi.~~ Done on 2026-12-11. `just release 0.1.0` tagged `v0.1.0`, and the `release` workflow published `picontrol_0.1.0_linux_arm64.tar.gz` with `SHA256SUMS`. On the Pi, the owner downloaded both, `sha256sum -c` printed `OK`, and the unpacked `picontrol version` printed `v0.1.0`.
- ~~The permissions and system facts step 5 (install, D7 and D9) depends on.~~ Done on 2026-12-11, read-only:
  - `/dev/gpiochip11`–`15` are `root:gpio`, `/dev/spidev0.0` and `0.1` are `root:spi`, `/dev/i2c-1` is `root:i2c`, and `/dev/input/event0` is `root:input`. All are mode `0660`. `/dev/gpiochip0` is a symlink to `gpiochip15`, from Raspberry Pi OS's `99-rp1-gpiochip0.rules`. **No udev rules of our own are needed**: membership in the four groups is enough.
  - The groups exist: `gpio` (993), `spi` (995), `i2c` (994), `input` (102).
  - `trip_point_*_temp` are `root:root`, mode `0644`. sysfs resets this at every boot.
  - `/etc/polkit-1/rules.d` exists and is empty. `/usr/share/polkit-1/rules.d` holds the distribution's rules.
  - systemd is version 252 (Debian 12).
  - `pironman5` is disabled. `influxdb` is still enabled, and nothing had a connection open to port 8086.
  - **Port 8080 is taken by Pi-hole** (`pihole-FTL`, on IPv4 and IPv6).
  - **`config.txt` enables neither I2C nor SPI and loads no SunFounder overlay.** Its only active lines are Raspberry Pi OS's defaults (`dtparam=audio=on`, `vc4-kms-v3d`, `arm_64bit`, `arm_boost`, and the `[cm4]` and `[cm5]` sections). Yet `/dev/i2c-1` and `/dev/spidev0.0` exist, and `/boot/firmware/overlays/` holds `sunfounder-pironman5.dtbo` (and `sunfounder-pipower3.dtbo`). There is no other `.txt` config besides `cmdline.txt` and `issue.txt`.
  - **The HAT EEPROM loads the overlay** (confirmed with `sudo vclog --msg`). The firmware log shows `Loaded overlay 'bcm2712d0'`, then `Loaded overlay 'sunfounder-pironman5.dtbo'`, and only then the `config.txt` lines (`dtparam: audio=on`, `vc4-kms-v3d-pi5`). The HAT overlay comes before `config.txt` is applied, and its name is logged with the `.dtbo` extension, unlike overlays from `config.txt`. `/proc/device-tree/hat/` shows `vendor` SunFounder, `product` Pironman 5, `product_id` 0x0132, `product_ver` 0x000a, `uuid` 9daeea78-0000-0132-000a-582369ac3e02.
  - So I2C and SPI are on because the overlay's `status = "okay"` fragments switch them on (see "Device-tree overlay"). If the `.dtbo` file is removed, for example by uninstalling the SunFounder software, the firmware finds nothing to load for the HAT, and I2C and SPI are presumably gone after the next reboot. That is why the installer adds `dtparam=i2c_arm=on` and `dtparam=spi=on` to `config.txt` (D9). They are harmless alongside the overlay. The overlay also adds a `gpio-ir-receiver` on GPIO 13; picontrol doesn't need it.
- ~~Whether the installer (step 5) works.~~ Done on 2026-12-11, with `sudo ./install.sh` from a release candidate:
  - `picontrol.service` is enabled and active. `ExecStartPre` (`grant-trips`) exited 0. The process runs as user `picontrol`, with `-config /etc/picontrol/config.json -state-dir /var/lib/picontrol`.
  - The log at start: the fan curve was set (`[50 60 67.5 75]`, the defaults), and the power button, the case fan line, the LEDs (`/dev/spidev0.0`), the OLED (bus 1, `0x3c`) and the web server on `[::]:8081` all opened. **So the four groups and the sandbox give access to every device, and the trip points are writable without root.**
  - `trip_point_1`–`4_temp` are `root:picontrol`, mode `0664`. `trip_point_0_temp` (critical) stays `root:root 0644`.
  - `id picontrol`: uid and gid 986, groups `input` (102), `spi`, `i2c`, `gpio`.
  - The end of `config.txt` now reads `[all]`, `# picontrol: …`, `dtparam=i2c_arm=on`, `dtparam=spi=on`.
  - `systemd-analyze security picontrol`: exposure **3.7 OK**.
  - The owner reports that everything works.
  - Not yet seen: power-off and reboot as `picontrol` through the polkit rule (from the UI and the button, with an SSH session open), picontrol coming up after a reboot with `pironman5` still off, and `uninstall.sh`. Running `install.sh` a second time was seen through `picontrol update` (below).
- ~~Whether `picontrol update` (D14) works.~~ Done on 2026-12-11, from `v0.3.0` to `v0.4.0`:
  - `picontrol update -check`, without root, reported `v0.3.0` installed and `v0.4.0` available, with the release URL.
  - `sudo picontrol update` downloaded `picontrol_0.4.0_linux_arm64.tar.gz`, checked it against `SHA256SUMS`, and ran the release's `install.sh` over the existing install. Every installer step ran again without errors (user, polkit rule and unit, stopping `pironman5`, starting picontrol). `picontrol version` then printed `v0.4.0`.
  - In the log, systemd stopped the old process cleanly (`shutting down`, then `Deactivated successfully`). `grant-trips` ran again, and the new process opened every device and listened on `[::]:8081`.
  - **The config survived the update**: the new process loaded `/etc/picontrol/config.json` with the owner's changes, such as `case_fan_mode=1` and the `hue_cycle` LED style.
  - Not yet seen: the rollback after a failed `install.sh`, and `-version` to go back to an older release.
- ~~Whether the OpenAPI spec and Swagger UI (D15) work on the Pi.~~ Done on 2026-12-11 with `v0.4.0`: `GET /api/openapi.yaml` served the spec with `version: "v0.4.0"`, and the owner reports that `/api-docs.html` works in the browser.
- That the I2C and SPI overlays are enabled after the SunFounder overlay is removed.
