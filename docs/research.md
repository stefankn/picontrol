# Research: how the Pironman 5 software and hardware work

This document describes how SunFounder's software drives the Pironman 5 case, and what is known about the hardware on the tested Pi. It is the basis for picontrol.

## Sources

| Repository | Branch | Commit | Role |
|---|---|---|---|
| [sunfounder/pironman5](https://github.com/sunfounder/pironman5) | `v1` | `20c0d1e` | Product wrapper, installer, systemd service |
| [sunfounder/pm_auto](https://github.com/sunfounder/pm_auto) | `v2` | `9b0df0c` | Hardware drivers: fan, LEDs, OLED, power button |
| [sunfounder/pm_dashboard](https://github.com/sunfounder/pm_dashboard) | `v2` | `8e98232` | Flask web UI and REST API, InfluxDB history |
| [sunfounder/sf_rpi_status](https://github.com/sunfounder/sf_rpi_status) | `main` | `06e40b4` | System stats: CPU, memory, disk, network |

All four are licensed GPL-2.0.

## Software architecture

`pironman5` itself is mostly glue:

1. **Variant detection.** The case model is read from `/opt/pironman5/.variant`. If the file is missing or empty, the model is `base` (the standard Pironman 5). Each model in `pironman5/variants/products.py` lists the *modules* it has (`core`, `oled`, `ws2812`, `pwm_fan`, `gpio_fan`, `pi5_power_button`, ...). Each module adds *peripherals*, default config, and button event mappings.
2. **Config.** The modules' defaults are merged with the variant's overrides and the user's `/opt/pironman5/config.json`, and the result is written back to that file.
3. **Runtime.** `PMAuto` (from `pm_auto`) starts one asyncio "addon" per feature. Addons talk to each other over an in-process event bus (`data_changed`, `oled_wake_page_next`, `shutdown`, ...).
4. **Web UI.** `PMDashboard` (from `pm_dashboard`) serves a pre-built React bundle and a REST API under `/api/v1.0/` (`get-config`, `set-config`, `get-history`, `get-log`, ...) with Flask on port 34001. History goes to a local InfluxDB.
5. **Service.** `bin/pironman5.service` runs `pironman5 start` as **root**, ordered after `influxdb.service`.

The installer (`install.sh`) creates a Python venv in `/opt/pironman5/venv`, installs the three libraries from git, installs a device-tree overlay, and adds udev rules (`bin/99-com.rules`) that give the `gpio`, `spi`, `i2c` and `input` groups access to those devices.

The dashboard's REST API has no login, `set-config` included.

### Standard Pironman 5 (`base`) module set

```
core, network_info, history, oled, ws2812, pwm_fan, gpio_fan, pi5_power_button
```

The Max adds `gpio_fan_led` (fan LED on GPIO 5). The Mini has no OLED or power-button module. The Pro Max has 18 LEDs with a custom position map.

**Checking the model on a Pi:** with current versions, `cat /opt/pironman5/.variant`. The current installer always writes this file (`install.sh:653`). A missing file means an older install (see below), and then the file says nothing about the model.

### Older versions (1.2.x)

pironman5 **1.2.7** (commit `3b64a13`) differs from the current code:

- **No Max support.** The Max came in a later version (`c131a3f`). 1.2.7 knows only the Pironman 5 and the Mini.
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
- **Config file** is stored inside the installed package: `/opt/pironman5/venv/lib/python3.11/site-packages/pironman5/config.json`, not `/opt/pironman5/config.json`. The settings sit under a `system` key, beside `data_interval`.
- **Extra OLED options:** `oled_disk` (such as `total`) and `oled_network_interface` (such as `eth0`) choose which disk and which network interface the OLED shows. The current code has no such options.
- **SPI stays open when the LEDs are off** (see "RGB LEDs").

## Hardware, part by part

### OLED display

- **Chip:** SSD1306, 128×64, monochrome.
- **Bus:** I2C bus 1 (`/dev/i2c-1`), address `0x3C` (`0x3D` is defined as an alternative).
- **Driver:** `pm_auto/libs/ssd1306.py`, a copy of Adafruit's MIT-licensed driver, over `smbus2`. Frames are drawn with Pillow and pushed as a 1-bit buffer.
- **Pages** (`pm_auto/addons/oled/pages/`): `mix` (CPU %, temperature, RAM, IP), `performance`, `ips`, `disk`, plus a `power_off` screen. The default order is `mix, performance, ips, disk`.
- **Config keys:** `oled_enable`, `oled_rotation` (0/90/180/270; pm_auto's driver only does 0 and 180), `oled_sleep_timeout` (seconds, 0–3600, default 10), `scroll_interval` (default 3 s), `oled_pages` (ordered list), `temperature_unit` (`C`/`F`).
- **Behaviour:** redraws every 1 s; asks for IP addresses every 5 s; turns the display off after the sleep timeout and wakes on a button event.
- **Details from pm_auto v2** (`addons/oled`):
  - Pages never advance by themselves. Only the button events "next" and "prev" change them, wrapping around at either end. `scroll_interval` is used *inside* pages: `mix` shows one IP at a time, while `ips` and `disk` show three rows at a time; each moves on every `scroll_interval`.
  - `oled_sleep_timeout` 0 means never sleep. The timer restarts on wake, on any page change, when the page list changes and when the OLED is enabled.
  - A click while asleep wakes the display on the current page without advancing; a click while awake advances. "prev" while asleep is ignored. Sleeping clears the screen and sends display off (0xAE).
  - At shutdown, a "POWER OFF" screen is shown for 2 s and then the screen is cleared. At stop, the screen is cleared and switched off.
  - Layouts on 128×64: `mix` has the IP with a LAN/Wi-Fi icon at the top ("DISCONNECTED" with an error icon when there is none), CPU % and temperature in the middle, RAM % at the bottom. `performance` has CPU and temperature at the top, RAM % with used/total and the fan's RPM below. `ips` has three rows of icon and address. `disk` has three rows of icon, used/total and a 100×5 bar.
  - The panel is initialised with: `AE`, `D5 80`, `A8 3F`, `D3 00`, `40`, `8D 14` (charge pump), `20 00` (horizontal addressing), `A1`, `C8`, `DA 12`, `81 CF`, `D9 F1`, `DB 40`, `A4`, `A6`, then `AF`. A frame sets the window with `21 00 7F` and `22 00 07` and then writes the 1024 bytes of data (control byte `0x40`). This is the standard sequence from the SSD1306 datasheet.
- **On the tested Pi:** the display is at `0x3C` on `/dev/i2c-1`. picontrol's four pages show correctly, as do rotation 180 and °F. SunFounder's `mix` layout, with labels, leaves the rows too close together, so picontrol uses its own layout.
- **I2C speed on the tested Pi:** `/sys/class/i2c-adapter/i2c-1/of_node/clock-frequency` doesn't exist, so the device tree sets no speed and the bus most likely runs at the kernel's default of 100 kHz (`config.txt` has no `i2c_arm_baudrate`). A whole frame is about 1 KiB, roughly 95 ms on the bus. That is why `ssd1306.Show` sends only the pages that changed: a scrolling line is 2–3 of the 8 pages.
- **CPU use while text scrolls** (10 frames a second): about 2 % in `top` for the picontrol process.

### RGB LEDs

- **Chips:** 4× WS2812, GRB colour order (`rgb_led_count: 4`, `rgb_led_count_min: 4`). An RGB OUT header allows chaining more LEDs, in which case the count is raised.
- **Bus:** SPI0 (`/dev/spidev0.0`), MOSI only. The WS2812 timing is produced by sending the bit pattern over SPI (`adafruit-circuitpython-neopixel-spi`), so no PWM or DMA is needed.
- **Effects** (`pm_auto/addons/ws2812.py`, v2), each one an async loop. `speed` maps linearly onto the delay per frame; brightness scales each channel as `int(x · b / 100)`, without gamma:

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
- **Detail:** in pm_auto v2, when RGB is disabled at startup, SPI is never opened. **Not so in 1.2.7:** with `rgb_enable: false`, its service (`pironman5-servi`, root) still holds `/dev/spidev0.0` open and keeps writing to it. spidev doesn't stop two processes writing to the same device, so another writer's colours alternate with off in a beat between the two. With `pironman5` stopped, the interference is gone.
- **SPI encoding** (`neopixel_spi.py`, Adafruit, MIT):
  - The SPI clock is 6.4 MHz (`frequency=6400000`), so one SPI bit lasts 156.25 ns.
  - Each WS2812 data bit becomes one SPI byte, MSB first: `0b11000000` for 0 (about 312 ns high) and `0b11110000` for 1 (about 625 ns high). One colour byte is 8 SPI bytes, so one LED is 24 SPI bytes.
  - Bytes go in GRB order.
  - The data is sent with a reset of 80 µs of zero bytes both before and after it: `round(freq * 80e-6 / 8)` = 64 bytes at 6.4 MHz. The leading reset is there because MOSI may rest high.
  - The bit patterns are fixed. The reset length uses the requested clock, because Blinka's `frequency` returns the requested value, not the one the kernel actually set.
- **On the tested Pi** (with `pironman5` stopped):
  - picontrol's encoding works: a solid red at brightness 50 is steady and the right colour, and the animated effects run.
  - `/dev/spidev0.0` is `crw-rw---- root spi`, and spidev's `bufsiz` is 4096.
  - picontrol sends a 300 µs reset (WS2812B datasheet: at least 280 µs) instead of neopixel_spi's 80 µs. It's within spec, though nothing seen required it.

### Case fans (GPIO)

- **Pin:** BCM GPIO 6, digital on/off (`gpio_fan_pin: 6`), **high = on**. No speed control.
- **GPIO chip:** on the Pi 5 the header is **`gpiochip15`**, label `pinctrl-rp1`, 54 lines. The other chips (`gpiochip11`–`14`, `gpio-brcmstb@…`) belong to the SoC itself. `/dev/gpiochip0` is a symlink to `gpiochip15`, from Raspberry Pi OS's `99-rp1-gpiochip0.rules`. Since the number is neither 0 nor 4, the chip must be found by its label.
- **A released line keeps its last value** on the Pi 5, and doesn't go back to an input: after picontrol sets GPIO 6 high and exits, `pinctrl get 6` still shows `op dh`, and the fans keep running.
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

- The official Pi 5 4-pin fan is driven by the **kernel** `pwm-fan` driver, which is linked to the CPU thermal zone (`thermal_zone0`, type `cpu-thermal`).
- **Cooling device:** `/sys/class/thermal/cooling_device*/` where `type` is `pwm-fan`. `cur_state` is the speed step and `max_state` the highest step. On the tested Pi it is `cooling_device0`, with `max_state` 4.
  - The numbering is **not stable**. On Ubuntu 26.04 `cooling_device0` is a PCIe link-speed cooler, and writing fan levels to it changed the NVMe link speed. Always find the device by its `type`.
- **Tachometer:** `/sys/devices/platform/cooling_fan/hwmon/hwmon*/fan1_input` (RPM). It reads 0 at step 0.
- **Presence check:** a `pwm-fan` cooling device exists *and* `/sys/devices/platform/cooling_fan` exists.
- **Thermal governor:** `policy` is `step_wise`, and `available_policies` lists **only** `step_wise`. The `user_space` governor is not built into the Raspberry Pi OS kernel, so user space can't take the fan over through a governor.
- **SunFounder's behaviour:** on Raspberry Pi OS the kernel controls this fan and pm_auto only reads `cur_state` to drive the case fans from it. On Ubuntu, pm_auto writes `cur_state` itself. pm_auto clamps writes to 0–3, although `max_state` is 4, so SunFounder never uses the top speed step.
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

They are the **same as the Pi 5 kernel's own fan curve**, which `/sys/class/thermal/thermal_zone0/` holds as trip points:

| Trip | Type | Temperature | Hysteresis | Fan step |
|---|---|---|---|---|
| 0 | `critical` | 110 °C | 0 | — (emergency shutdown) |
| 1 | `active` | 50 °C | 5 °C | 1 |
| 2 | `active` | 60 °C | 5 °C | 2 |
| 3 | `active` | 67.5 °C | 5 °C | 3 |
| 4 | `active` | 75 °C | 5 °C | 4 |

The fan goes to step N when the temperature passes trip N, and back down when it falls below trip N minus the hysteresis. Values in sysfs are in millidegrees (`50000` = 50 °C).

What can be changed at runtime:

- `trip_point_N_temp` is **writable by root**: the kernel is built with writable trips. The files are `root:root`, mode `0644`, and sysfs resets that at every boot. picontrol's `grant-trips` makes trips 1–4 `root:picontrol`, mode `0664`; trip 0 (critical) stays `root:root 0644`.
- `trip_point_N_hyst` is **read-only**, so the hysteresis stays 5 °C unless changed at boot with `dtparam=fan_tempN_hyst=…` in `config.txt`.
- `trip_point_N_type` and the `cdevN_trip_point` bindings are read-only.
- Written values are lost on reboot.
- SunFounder's 1.2.7 service doesn't overwrite trips that another program writes.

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

- **On the tested Pi:**
  - `/proc/bus/input/devices`: name `pwr_button`, `Phys=gpio-keys/input0`, handlers `kbd event0` (`/dev/input/event0`). `EV=3` means key and sync events only, with **no autorepeat**, so a long press has to be timed from the press event. The `KEY` bitmap `10000000000000 0` is two 64-bit words, high word first: 1 << 52 in the second word is bit 116, **`KEY_POWER`**, the only key.
  - logind has no overrides (every `Handle*` line in `logind.conf` is commented out), so its defaults apply: **`HandlePowerKey=poweroff`**, `HandlePowerKeyLongPress=ignore`, `PowerKeyIgnoreInhibited=no`. Without a grab, one short press shuts the Pi down.
  - `systemd-logind` and `thd` (triggerhappy, user `nobody`) hold every event node open, but neither grabs it. With picontrol's `EVIOCGRAB` held, they get no events: no press powers the Pi off.
  - Closing the device ends a blocked `Read`.

### Device-tree overlay

`overlays/sunfounder-pironman5.dtbo`, installed into the firmware overlays. Its readable strings show four fragments: two that set some node's `status` to `okay` (most likely I2C and SPI), and a `gpio-ir-receiver` on GPIO 13 (`rc-rc6-mce` keymap) with its pin setup. The IR receiver is out of scope for picontrol.

**The HAT EEPROM loads the overlay**, not `config.txt`. The firmware log (`sudo vclog --msg`) shows `Loaded overlay 'bcm2712d0'`, then `Loaded overlay 'sunfounder-pironman5.dtbo'`, and only then the `config.txt` lines. The HAT overlay comes before `config.txt` is applied, and its name is logged with the `.dtbo` extension, unlike overlays from `config.txt`.

So I2C and SPI are on because the overlay's `status = "okay"` fragments switch them on, even though `config.txt` enables neither. If the `.dtbo` file is removed, for example by uninstalling the SunFounder software, the firmware finds nothing to load for the HAT, and I2C and SPI are presumably gone after the next reboot. That is why picontrol's installer adds `dtparam=i2c_arm=on` and `dtparam=spi=on` to `config.txt`. They are harmless alongside the overlay.

### System stats

`sf_rpi_status` reads CPU %, CPU and GPU temperature, memory, disks, network throughput and IP/MAC addresses, mostly from `/proc`, `/sys` and `psutil`. These feed the OLED pages and the dashboard.

**Listening ports and their owners** (picontrol's own work; SunFounder has nothing like it). Tools like `ss -p` find a socket's process by reading the links in every `/proc/<pid>/fd/`. The kernel allows that only for your own processes, or with `CAP_SYS_PTRACE`, which picontrol doesn't have. On the tested Pi (kernel `6.12.119+rpt-rpi-2712`):

- `ss -tulpen` run as a normal user shows `cgroup:/system.slice/<unit>` for every TCP listener, but no process. `ss` gets this from netlink sock_diag (`NETLINK_SOCK_DIAG`), which answers any user. For each socket it returns the UID, the inode and `INET_DIAG_CGROUP_ID`, without being asked (Linux 5.9 and later). `tcp_diag` and `inet_diag` are loaded.
- A cgroup's ID is the inode number of its directory under `/sys/fs/cgroup` (`ls -di /sys/fs/cgroup/system.slice/ssh.service` gives 2486). picontrol stats the cgroups of the running processes to map IDs to paths.
- The kernel has no `udp_diag`, not even as a module (`modinfo udp_diag`: not found). UDP sockets come only from `/proc/net/udp` and `udp6`, which give address, port, state (`07` for unconnected), UID and inode, but no cgroup. `ss` falls back to that file, which is why its UDP lines show no `ino`, `uid` or `cgroup`.
- `/proc/net/tcp` and `udp` print each address as 32-bit words in the CPU's byte order (`0100007F` is 127.0.0.1 on the little-endian Pi), and the port as a hex number.

picontrol therefore names the owner of UDP sockets by inference (see `match` in `GET /api/ports`): from a TCP listener with the same port and UID, or from the one unit all processes of a non-root UID run in. Kernel sockets such as WireGuard's (51820) seem to belong to root and have an inode, like any socket, so they can't be told apart from root's unknown sockets.

**Open connections** (picontrol's own work, from the kernel headers; not yet checked on the Pi). The same sock_diag dump gives the established TCP connections (`idiag_states` bit 1, `TCP_ESTABLISHED`), with the remote address at offset 24 of `inet_diag_msg` and the remote port at 6. Asked for with `idiag_ext` bit `1<<(INET_DIAG_INFO-1)`, each socket comes with its `struct tcp_info`, which `ss -ti` shows to any user: `tcpi_bytes_acked` (sent) is the u64 at offset 120 and `tcpi_bytes_received` the u64 at 128, in kernels since 4.2. The dump covers picontrol's own network namespace only, so the connections of containers on Docker's bridge networks don't show, only what `docker-proxy` forwards for them. An IPv4 connection to a dual-stack listener on `::` comes as an IPv6 socket with `::ffff:` mapped addresses.

**Docker containers** (picontrol's own work). On the tested Pi (Docker 29.10.2, API 1.57):

- The Engine's socket `/var/run/docker.sock` is `root:docker`, mode `0660`. Membership of `docker` is as good as root: whoever can talk to the socket can start a privileged container that mounts `/`. So picontrol asks Docker only when the user adds `picontrol` to the group by hand. A service gets its user's groups when it starts, so that takes a restart of picontrol. Docker 29 accepts API versions from 1.44 on; picontrol asks for 1.44.
- The containers run in the cgroups `/sys/fs/cgroup/system.slice/docker-<id>.scope` (the systemd driver). picontrol finds each one from `/proc/<pid>/cgroup` of the container's main process, the `State.Pid` of `GET /containers/{id}/json`, so the cgroupfs driver's `/docker/<id>` works too.
- The kernel runs with `cgroup_disable=memory` (on `/proc/cmdline`, from the firmware), so the root cgroup's and the containers' `cgroup.controllers` are `cpuset cpu io pids`: there is no `memory.current`, `memory.max` or `memory.events`. `docker stats` shows no memory for this reason, and memory limits aren't enforced. picontrol adds up the resident memory (`/proc/<pid>/statm`) of the processes in each container's `cgroup.procs` instead. `cgroup_enable=memory` in `cmdline.txt` would turn the controller on.
- As `picontrol`, `cpu.stat` (`usage_usec`), `pids.current` and `io.stat` can be read. `io.stat` has a line per device, such as `259:0 rbytes=59893248 wbytes=66048 rios=1557 wios=83 dbytes=0 dios=0`; `259:0` is the NVMe disk.
- `/proc/<pid>/net/dev` of a container's process can be read as `picontrol` too, and shows the container's own network namespace: `lo` and its `eth0`. For a container with the host's network it would show the Pi's interfaces, so picontrol leaves those out, by the container's `NetworkMode`.
- Containers on a bridge network publish ports through `docker-proxy`, which runs in `docker.service`: sock_diag gives such a listener the cgroup of `docker.service`, not the container's. picontrol gives those ports to the container from the `Ports` of `GET /containers/json`.

**Network interfaces.** All of these can be read by any user. On the tested Pi:

- `/sys/class/net/<name>` links to the device. For the Pi's own interfaces it goes under `/devices/platform/` (eth0 is `…/1f00100000.ethernet/net/eth0`, wlan0 is on `mmc1`). For the kernel's interfaces it goes under `/devices/virtual/net/`: lo, wg0, docker0, the `br-*` bridges and the `veth*` links.
- The kind is in `uevent` as `DEVTYPE`: `wlan` for wlan0, `bridge` for docker0 and `br-*`, `wireguard` for wg0. eth0 and the veths have no `DEVTYPE`. `type` is 1 (Ethernet) for all of them except lo (772) and wg0 (65534, no hardware address, so `address` is empty).
- `speed` and `duplex`:
  - eth0 reports `1000` and `full`.
  - The bridges and veths make up `10000`, or `-1` when down, with duplex `unknown`.
  - lo, wg0 and wlan0 give EINVAL.
  - So picontrol shows a speed only for physical links.
- `operstate` is `up` for eth0, `down` for wlan0 (which isn't connected) and for bridges with no member, and `unknown` for lo and wg0 while they work. `carrier` is 1 for wg0.
- `/proc/net/wireless` has only its two header lines while wlan0 isn't connected. The layout of a row, with the signal level in dBm in the fourth column (`-52.`), is not yet verified on the Pi.
- `/proc/net/route`: the default route is destination and mask `00000000` with flags `0003` (up, gateway); the gateway `0100A8C0` is 192.168.0.1, in the same byte order as `/proc/net/tcp`. `/proc/net/ipv6_route` writes addresses as plain hex in network order. On the tested Pi its only `::/0` routes are two reject routes on lo (flags `00200200`, no gateway flag), so the Pi has no IPv6 default route.
- `/etc/resolv.conf` is written by NetworkManager: `nameserver 192.168.0.1` and `nameserver fe80::ca54:4bff:fe92:e710%eth0`, with the interface after the link-local address.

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

Raspberry Pi OS already gives the devices to these groups, so **no udev rules of picontrol's own are needed**: `/dev/gpiochip11`–`15` are `root:gpio`, `/dev/spidev0.0` and `0.1` are `root:spi`, `/dev/i2c-1` is `root:i2c`, and `/dev/input/event*` are `root:input`, all mode `0660`. The groups exist: `gpio` (993), `spi` (995), `i2c` (994), `input` (102).

polkit is version 122, so rules are JavaScript `.rules` files. `/etc/polkit-1/rules.d` exists and is empty, and `/usr/share/polkit-1/rules.d` holds the distribution's rules. On Debian both are readable by root and `polkitd` only, so a normal user's `ls` shows nothing.

With picontrol installed, the service user `picontrol` in the four groups, inside the unit's sandbox, opens every device, and the trip points are writable without root (see "Temperature levels"). `systemd-analyze security picontrol` rates the unit's exposure **3.7 OK**.

## The tested Pi

| Item | Value |
|---|---|
| Board | Raspberry Pi 5, official 4-pin fan |
| Case | Pironman 5, first revision: HAT `product_id` `0x0132` (306), `product_ver` `0x000a` (10), part number **`0306V10`**, so no fan LED and no vibration switch |
| OS | Raspberry Pi OS on Debian 12, systemd 252 |
| SunFounder software | pironman5 1.2.7 in `/opt/pironman5/venv`, Python 3.11; no `/opt/pironman5/.variant` |
| `config.txt` | Raspberry Pi OS's defaults only, no I2C, SPI or SunFounder lines (see "Device-tree overlay") |
| Port 8080 | taken by another program, so picontrol listens on `:8081` |

`/proc/device-tree/hat/` shows `vendor` SunFounder and `product` Pironman 5.

`/proc` is mounted without `hidepid` (`proc on /proc type proc (rw,relatime)`), and the unit runs with systemd's defaults `ProtectProc=default` and `ProcSubset=all`. So the `picontrol` user sees every process, root's and those in Docker containers included: `sudo -u picontrol ps -eo pid,user,%cpu,rss,comm` lists them all. Users that only exist in a container show as their UID, such as `65499`. Per-process I/O, open files and the environment of other users' processes stay unreadable, as they need ptrace access.

What works with picontrol on it (with `pironman5` stopped and disabled):

- the OLED pages, the LEDs, the case fans following the fan step, and the power button's gestures;
- writing the fan curve to the trip points, and `restore-trips` putting back the kernel's;
- the HTTP API and WebSocket: a `PATCH` applies at once, `null` restores a default, out-of-range values get 400, a foreign `Host` 421 and a foreign `Origin` 403, and `POST /api/system/restart` makes picontrol exit with status 3;
- the web UI, served from the binary;
- a release tarball from GitHub Actions: `sha256sum -c` passes and `picontrol version` prints the tag;
- `install.sh`: the unit is enabled and active, `grant-trips` exits 0, the process runs as `picontrol`, and `config.txt` ends with `[all]`, a `# picontrol` comment, `dtparam=i2c_arm=on` and `dtparam=spi=on`;
- picontrol coming up by itself after a reboot, with `pironman5` still disabled;
- a long press and release shutting the Pi down cleanly with `systemctl poweroff`, as root;
- `picontrol update`: `-check` works without root, and the update downloads the release, checks it, runs its `install.sh` over the existing install, and keeps the config;
- the OpenAPI spec at `/api/openapi.yaml` and Swagger UI at `/api-docs.html`;
- the "vX.Y.Z available" badge in the web UI's header when a newer release is out.

## Not yet verified

- The fan's RPM at higher steps, and a written curve changing the fan's step.
- The clock the Pi 5's RP1 SPI really runs at for a 6.4 MHz request, since it divides its own clock. A somewhat lower clock still fits the WS2812 timing.
- Power-off and reboot as `picontrol` through the polkit rule, from the UI and the button.
- `uninstall.sh`.
- The rollback of `picontrol update` after a failed `install.sh`, and `-version` to go back to an older release.
- That I2C and SPI stay on after the SunFounder overlay is removed.
- The "Check now" button on the System page (not in a release yet).
- The Processes screen against `top`, the unit and container badges from `/proc/<pid>/cgroup`, and picontrol's CPU use while the screen is open.
- The Wi-Fi signal from `/proc/net/wireless`, with wlan0 connected.
- The traffic rates from the `statistics/rx_bytes` and `tx_bytes` counters, against `sar -n DEV 1`.
- The Network screen: that sock_diag answers the `picontrol` user inside the unit's sandbox (otherwise TCP falls back to `/proc/net/tcp` and the owners are only inferred, with a warning in the log), and the list against `sudo ss -tulpen`.
- The Containers tab: the access states (`denied` before `usermod -aG docker picontrol`, `ok` after and a restart), the figures against `docker stats --no-stream`, the memory against the processes' RSS, and the names on the Processes, Ports and Connections badges.
- The Connections tab: the list against `ss -tni state established` (`bytes_acked`, `bytes_received`) and the owners against `ss -tn state established -e`, and the `tcp_info` offsets above.
