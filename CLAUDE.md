# picontrol

A replacement for SunFounder's Pironman 5 software: one Go service, with an embedded Svelte web UI, that controls the case's OLED display, RGB LEDs and fans on a Raspberry Pi 5.

## Documentation

- `README.md`: features, install, development, the API routes.
- `docs/research.md`: how the SunFounder software and the case hardware work, and everything verified on the tested Pi. When a new fact about the hardware is found, add it there.
- `internal/web/openapi.yaml`: the HTTP API, served with Swagger UI at `/api-docs.html`.

## Target device

A Pironman 5, first revision (HAT part number `0306V10`), on a Raspberry Pi 5 with SunFounder's pironman5 1.2.7 still installed. Details are in `docs/research.md` under "The tested Pi".

Development happens on a Mac that can't reach the Pi. To check something on the device, give a read-only command to run there and paste back. Ask before suggesting anything that changes the Pi.

While testing on the Pi, keep `pironman5` stopped and disabled (`sudo systemctl disable --now pironman5`): it writes to SPI and holds GPIO 6. picontrol serves on `:8081` there.

## Layout

- `cmd/picontrol`: the service, and the commands `probe [-watch 1s]` (prints the hardware status), `grant-trips`, `restore-trips`, `update`, `render` (draws an OLED page from a request on stdin, with example figures; no hardware) and `version`.
- `internal/config`: the JSON config (`/etc/picontrol/config.json`), validation, atomic saves, JSON merge patches (`config.Store.Patch`), subscribers.
- `internal/hw`: the drivers, all pure Go:
  - `hat`: the HAT revision from the device tree;
  - `cpufan`: thermal zone, trip points, pwm-fan step, RPM; `SetCurve`, `SaveOriginal`/`RestoreOriginal`, `GrantTrips`;
  - `gpio`: lines by chip label (go-gpiocdev), for the case fans;
  - `ws2812`: the LED encoder over raw spidev;
  - `ssd1306`: the OLED over raw i2c-dev;
  - `evdev`: the power button, raw evdev with an exclusive grab.
- `internal/control`: case fans (follow the fan step, fail on), the seven LED effects with SunFounder's timing, OLED paging, sleep and wake, button gestures (click, double click, long press) and their actions, power-off and reboot (`power.go`, shared by the button and the API).
- `internal/oled`: the five built-in pages (`mix`, `performance`, `ips`, `disk`, `traffic`) and custom pages from `oled.custom_pages` (`custom.go`: elements and placeholders, parsed by `config.ParseText`), the variables scripts set through the API (`vars.go`, in memory only), text boxes, scrolling and shrinking (`text.go`), own icons, Go Medium font. Golden ASCII tests: `go test ./internal/oled -update` rewrites them.
- `internal/stats`: CPU, memory, IPs and disks from `/proc` and `/sys`; the process list (`processes.go`: CPU use between lists, systemd unit or container from `/proc/<pid>/cgroup`) for `GET /api/processes` (`internal/web/processes.go`); the listening ports (`ports.go`: TCP over netlink sock_diag in `sockdiag*.go` with each socket's cgroup, UDP from `/proc/net/udp` with inferred owners) for `GET /api/ports` (`internal/web/ports.go`); the open TCP connections (`connections.go`: the same sock_diag dump with `tcp_info`, direction from the listeners, rates between lists) for `GET /api/connections` (`internal/web/connections.go`); the interfaces, gateways and DNS servers (`interfaces.go`, from `/sys/class/net`, `/proc/net/route` and `/etc/resolv.conf`) for `GET /api/network` (`internal/web/network.go`); the traffic rates (`traffic.go`) for the status and, summed over the physical interfaces, the history; Docker (`docker.go`: a read-only Engine API client over the socket, with the access state `absent`, `denied`, `ok` or `error`, the containers' names and published ports, and the counts for the OLED; `containers.go`: the containers with CPU, PIDs, disk I/O and network from their cgroups and `/proc/<pid>/net/dev`, memory as summed RSS without the memory controller) for `GET /api/containers` (`internal/web/containers.go`). picontrol asks Docker only once the user adds `picontrol` to the `docker` group; nothing installs that.
- `internal/history`: the last hour of status samples in memory, for `GET /api/history` and the charts.
- `internal/update`: `picontrol update` (download, checksum, run the release's `install.sh`, roll back the binary on failure) and `update.Checker`, which looks for new releases for the web UI.
- `internal/web`: routes, the guard (Host and Origin checks, JSON content type on writes; there is no login), the status hub, the WebSocket, the placeholder page for builds without the UI, `/api/oled/vars` (`vars.go`), `/api/oled/render` (`render.go`, shared with `picontrol render`). `POST /api/system/restart` exits with status 3, which systemd restarts.
- `web/`: Svelte 5, Tailwind CSS, daisyUI, Lucide, LayerChart. Seven screens (Status, Processes with a Containers tab when `info.docker` is `ok` (`ProcContainers.svelte`), Network, Fan, LEDs, Display, System), the LED preview in the browser, the OLED page editor (`PageEditor.svelte`, routed as `#/display/edit/<name>`) and preview (`OledPreview.svelte`), Swagger UI as a second page. `web/mock` is the mock backend for `just ui-dev` (`MOCK_DOCKER=denied` shows the UI without Docker access); it builds `picontrol render` with Go for OLED previews. Package `web` embeds `web/dist` (`webui.FS()`).
- `deploy/`: `picontrol.service` (runs as user `picontrol`, sandboxed; `ExecStartPre=+-… grant-trips`, `Conflicts=pironman5`), `picontrol.sysusers`, the polkit rule `50-picontrol.rules` (power-off and reboot), `install.sh` and `uninstall.sh`. No udev rules are needed (research.md).

## Not yet verified on the Pi

- The fan's RPM at higher steps, and a written curve changing the fan's step.
- Power-off and reboot as `picontrol` through the polkit rule, from the UI and the button.
- Reinstall, and `uninstall.sh`.
- The rollback of `picontrol update` after a failed `install.sh`, and `-version` to go back to an older release.
- The history charts, and the "Check now" button.
- The Processes screen: figures against `top`, the unit and container badges.
- Docker: the access states before and after `usermod -aG docker picontrol`, the Containers tab against `docker stats --no-stream`, the container names on the badges, and the published ports given to their containers.
- The Network screen: sock_diag as `picontrol` in the sandbox, the ports against `sudo ss -tulpen`, the interfaces against `ip -br addr`, the Wi-Fi signal with wlan0 connected, and the traffic rates against `sar -n DEV 1`, the connections against `ss -tni state established`.

## Building and checking

- `just build-pi` cross-compiles for the Pi (`GOOS=linux GOARCH=arm64 CGO_ENABLED=0`), after building the UI; it needs Node and npm. Use pure Go libraries only.
- `just vet test check` runs the Go checks and type-checks the UI; `just lint-sh` runs shellcheck on the deploy scripts. CI runs the same.
- `just ui-dev` runs Vite with the mock backend, for work on the UI without a Pi.
- `just screenshots` (`web/scripts/screenshots.ts`) retakes the README's screenshots in `docs/assets/screenshots` from the mock backend, in light and dark; it needs Google Chrome, which doesn't start in Claude's sandbox. Rerun it after visible changes to the Status, Fan, LEDs or Network screens or the OLED page editor.

## Rules for changes

- `web/src/lib/ledPreview.ts` ports `control.Frame` (`internal/control/leds.go`): change both together.
- `internal/web/openapi.yaml` describes the API: change it with the handlers in `internal/web` and the types they send, then run `just gen-types` and commit `web/src/lib/api.gen.ts`. The tests in `internal/web` check routes and answers against the spec.
- Before changing the web UI, read https://daisyui.com/llms.txt (daisyUI 5) and follow its rules.
- New install files go into the release tarball in the justfile's `dist` recipe.
- Don't copy code from the SunFounder repositories: they are GPL-2.0 and picontrol is MIT. Use them only to learn how the hardware behaves.

## Releases

- `just release X.Y.Z` tags `main` as `vX.Y.Z` and pushes the tag. `.github/workflows/release.yml` then builds and publishes the GitHub release. `just dist` builds the same tarball locally into `dist/`.
- To redo a failed release: fix the problem, delete the tag (`git tag -d vX.Y.Z && git push origin :refs/tags/vX.Y.Z`) and run `just release X.Y.Z` again. To build an existing tag again, run the workflow by hand with that tag.
- `.github/workflows/ci.yml` runs the checks on pushes to `main` and on pull requests.

## SunFounder sources

The research was done against these repositories; the commits are listed in `docs/research.md`. Clone them into a temporary directory when needed, never into this project:

- https://github.com/sunfounder/pironman5 (branch `v1`; version 1.2.7, as installed on the Pi, is commit `3b64a13`)
- https://github.com/sunfounder/pm_auto (branch `v2`): the hardware drivers
- https://github.com/sunfounder/pm_dashboard (branch `v2`): their web UI
- https://github.com/sunfounder/sf_rpi_status (branch `main`): system stats
