# picontrol

A replacement for SunFounder's Pironman 5 software: one Go service, with an embedded Svelte web UI, that controls the case's OLED display, RGB LEDs and fans on a Raspberry Pi 5.

## Read first

- `docs/research.md`: how the SunFounder software and the case hardware work, plus everything verified on the owner's Pi.

When a new fact about the hardware is found, add it to `docs/research.md`.

## Status

- Research and design are done.
- Next steps, in order:
  1. ~~Go project skeleton and the config package.~~ Done: `cmd/picontrol`, `internal/config`, `justfile` (`just vet test build-pi`).
  2. Hardware drivers.
     - 2a. ~~Read-only status~~ Done: `internal/hw/hat` (HAT revision), `internal/hw/cpufan` (thermal zone, trips, pwm-fan step, RPM), and `picontrol probe [-watch 1s]`, which prints them. Verified on the owner's Pi (see research.md); the RPM at higher fan steps is still to be seen.
     - 2b. ~~Writing the CPU fan trip points~~ Done: `cpufan.SetCurve`, `SaveOriginal`/`RestoreOriginal`, applied from the config at startup and on change, and `picontrol restore-trips`. Verified on the owner's Pi (see research.md).
     - 2c. ~~Case fans (GPIO)~~ Done: `internal/hw/gpio` (line by chip label, go-gpiocdev), `internal/control/casefans.go` (follows the fan step, fails on), case fan line in `probe`. Verified on the owner's Pi (see research.md).
     - 2d. ~~WS2812 LEDs over SPI~~ Done: `internal/hw/ws2812` (encoder, raw spidev), `internal/control/leds.go` (the seven effects with SunFounder's timing, applied live), LED line in `probe`. Verified on the owner's Pi (see research.md).
     - 2e. ~~OLED~~ Done: `internal/hw/ssd1306` (raw i2c-dev), `internal/stats` (CPU, memory, IPs, disks), `internal/oled` (the four pages, own icons, Go font, golden ASCII tests: `go test ./internal/oled -update` rewrites them), `internal/control/oled.go` (paging, sleep and wake through `Next`/`Prev`/`Wake`), OLED line in `probe`. Verified on the owner's Pi (see research.md).
     - 2f. ~~Power button~~ Done: `internal/hw/evdev` (raw evdev, exclusive grab), `internal/control/gestures.go` (click, double click, long press), `internal/control/button.go` (actions: OLED paging, the "POWER OFF" screen, `systemctl poweroff/reboot`), button line in `probe`. Verified on the owner's Pi (see research.md).
  3. ~~HTTP API and WebSocket~~ Done, verified on the owner's Pi (see research.md; it runs on `:8081` there, since 8080 is taken): `config.Store.Patch` (JSON merge patch), `internal/control/power.go` (shared by the button and the API), `internal/web` (routes, guard with a Host check, status hub, WebSocket, placeholder page), restart via exit status 3, `main.version` from `git describe`. History and the LED preview were left for later (both done since).
  4. ~~Svelte UI.~~ Done, verified on the Mac (`just ui-dev`) and on the owner's Pi (see research.md): `web/` (Svelte 5, Tailwind CSS, daisyUI, Lucide), the five screens, the LED preview in the browser, the embed in package `web` (`webui.FS()`), and the just recipes `ui`, `ui-dev` (Vite with the mock backend in `web/mock`) and `check`.
  5. systemd unit, polkit rule, install script. Built, and the install verified on the owner's Pi (research.md): picontrol runs as `picontrol` and opens every device, and the trips are writable without root. picontrol also comes up after a reboot. Still to see: power-off and reboot through polkit, reinstall, uninstall.
     - `deploy/`: `picontrol.service` (sandboxed; `ExecStartPre=+-… grant-trips`, `Conflicts=pironman5`), `picontrol.sysusers`, `50-picontrol.rules`, `install.sh` and `uninstall.sh`;
     - `picontrol grant-trips` (`cpufan.GrantTrips`);
     - the files in the tarball through `just dist`, and `just lint-sh` (shellcheck, also in CI).
     - No udev rules are needed (research.md), and there is no import of the SunFounder settings.
     - Also checked on the Mac: shellcheck; `systemd-analyze verify` and `systemd-sysusers` in a Debian 12 container (systemd 252, as on the Pi); the polkit rule's logic.
- Decided against: a manual fan override and an Update button in the web UI.
- Done outside the numbered steps: the one-hour history (`internal/history`, `GET /api/history`, charts on the Status and Fan screens; not yet seen on the Pi), the OpenAPI spec, Swagger UI at `/api-docs.html` and the generated TS types (verified on the Pi in `v0.4.0`), releases through GitHub Actions, `picontrol version`, `picontrol update` (`internal/update`, `cmd/picontrol/update.go`; the update from `v0.3.0` to `v0.4.0` verified on the Pi, the rollback not yet seen), the "new version available" notice and the "Check now" button in the web UI (`update.Checker`, `GET /api/update`, `POST /api/update/check`, config key `updates.check`; the notice verified on the Pi, "Check now" not yet seen there). `v0.1.0` was released and verified on the owner's Pi (see research.md).
- The owner keeps `pironman5` disabled while developing (`sudo systemctl disable --now pironman5`): it writes to SPI and holds GPIO 6, which disturbs picontrol's tests.

## The target device

Confirmed on the device: Pironman 5, first revision (HAT part number `0306V10`), Raspberry Pi 5, SunFounder pironman5 1.2.7 still installed. Details are in `docs/research.md` under "The tested Pi".

Development happens on a Mac; this machine can't reach the Pi. To check something on the device, give the owner a read-only command to run and paste back. Ask before suggesting anything that changes the Pi.

## Build constraints

- Cross-compile for the Pi: `GOOS=linux GOARCH=arm64 CGO_ENABLED=0`. Pure Go libraries only.
- The Svelte build (`web/dist`) is embedded with `//go:embed`. `just build-pi` builds the UI first; it needs Node and npm.

- `web/src/lib/ledPreview.ts` ports `control.Frame`: change both together.
- `internal/web/openapi.yaml` describes the API: change it with the handlers in `internal/web` and the types they send, then run `just gen-types` and commit `web/src/lib/api.gen.ts`. The tests in `internal/web` check routes and answers against it.
- Before changing the web UI, read https://daisyui.com/llms.txt (daisyUI 5) and follow its rules.
- Don't copy code from the SunFounder repositories: they are GPL-2.0 and picontrol is MIT. Use them only to learn how the hardware behaves.

## Releases

- `just release X.Y.Z` tags `main` as `vX.Y.Z` and pushes the tag. `.github/workflows/release.yml` then builds and publishes the GitHub release. `just dist` builds the same tarball locally into `dist/`. When step 5 adds install files, put them in the tarball in the `dist` recipe.
- To redo a failed release: fix the problem, delete the tag (`git tag -d vX.Y.Z && git push origin :refs/tags/vX.Y.Z`) and run `just release X.Y.Z` again. To build an existing tag again, run the workflow by hand with that tag.
- `.github/workflows/ci.yml` runs `just ui vet test check` on pushes to `main` and on pull requests.

## SunFounder sources

The research was done against these repositories; the commits are listed in `docs/research.md`. Clone them into a temporary directory when needed, never into this project:

- https://github.com/sunfounder/pironman5 (branch `v1`; version 1.2.7, as installed on the Pi, is commit `3b64a13`)
- https://github.com/sunfounder/pm_auto (branch `v2`): the hardware drivers
- https://github.com/sunfounder/pm_dashboard (branch `v2`): their web UI
- https://github.com/sunfounder/sf_rpi_status (branch `main`): system stats
