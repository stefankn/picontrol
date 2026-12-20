bin := "bin/picontrol"
pkg := "./cmd/picontrol"
version := `git describe --tags --always --dirty 2>/dev/null || echo dev`
ldflags := "-X main.version=" + version

# List the recipes.
default:
    @just --list

# UI and binary for the development machine.
build: ui go

# UI and static linux/arm64 binary for the Raspberry Pi 5.
build-pi: ui go-pi

# The release tarball and its checksums in dist/, as GitHub Actions publishes them.
dist: build-pi
    #!/usr/bin/env bash
    set -euo pipefail
    name="picontrol_{{trim_start_match(version, "v")}}_linux_arm64"
    rm -rf dist && mkdir -p "dist/$name"
    cp {{bin}} README.md LICENSE deploy/install.sh deploy/uninstall.sh "dist/$name/"
    mkdir "dist/$name/deploy"
    cp deploy/picontrol.service deploy/picontrol.sysusers deploy/50-picontrol.rules "dist/$name/deploy/"
    # Owned by root in the archive, so `sudo tar x` doesn't keep the builder's IDs.
    if tar --version | grep -q GNU; then owner=(--owner=0 --group=0); else owner=(--uid 0 --gid 0); fi
    COPYFILE_DISABLE=1 tar "${owner[@]}" -C dist -czf "dist/$name.tar.gz" "$name"
    rm -r "dist/$name"
    (cd dist && shasum -a 256 "$name.tar.gz" > SHA256SUMS)
    cat dist/SHA256SUMS

# Tag main as vX.Y.Z and push the tag; GitHub Actions builds the release.
release v:
    #!/usr/bin/env bash
    set -euo pipefail
    tag="v{{v}}"
    fail() { echo "release: $*" >&2; exit 1; }
    [[ "{{v}}" =~ ^[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || fail "version must look like 1.2.3 or 1.2.3-rc.1"
    [[ -z "$(git status --porcelain)" ]] || fail "the working tree has changes"
    [[ "$(git branch --show-current)" == main ]] || fail "not on main"
    git fetch --quiet origin main --tags
    [[ "$(git rev-parse HEAD)" == "$(git rev-parse origin/main)" ]] || fail "main and origin/main differ; push or pull first"
    ! git rev-parse --quiet --verify "refs/tags/$tag" >/dev/null || fail "tag $tag exists"
    ! git ls-remote --exit-code --tags origin "refs/tags/$tag" >/dev/null || fail "tag $tag exists on origin"
    just vet test check
    git tag -a "$tag" -m "picontrol $tag"
    git push origin "$tag"
    url="$(gh repo view --json url --jq .url 2>/dev/null || git remote get-url origin | sed -E 's#^git@([^:]+):#https://\1/#; s#\.git$##')"
    echo "Pushed $tag. The build: $url/actions"

# The binary alone, with whatever web/dist holds.
go:
    go build -ldflags="{{ldflags}}" -o {{bin}} {{pkg}}

# The Pi binary alone, with whatever web/dist holds.
go-pi:
    GOOS=linux GOARCH=arm64 CGO_ENABLED=0 go build -trimpath -ldflags="-s -w {{ldflags}}" -o {{bin}} {{pkg}}

# Build the Svelte UI into web/dist, which the binary embeds.
[working-directory: 'web']
ui:
    npm ci
    npm run build

# Vite's dev server with the mock backend (web/mock), for working without the Pi.
[working-directory: 'web']
ui-dev:
    npm install
    npm run dev

# The README's screenshots (docs/assets/screenshots), from the UI with the
# mock backend. Needs Google Chrome.
[working-directory: 'web']
screenshots:
    npm install
    npm run screenshots

# Type-check the UI, after checking that src/lib/api.gen.ts matches the API spec.
[working-directory: 'web']
check:
    npm run gen:types
    git diff --exit-code -- src/lib/api.gen.ts || (echo "src/lib/api.gen.ts is out of date: commit the regenerated file" >&2; exit 1)
    npm run check

# Generate the UI's API types (web/src/lib/api.gen.ts) from internal/web/openapi.yaml.
[working-directory: 'web']
gen-types:
    npm run gen:types

# Go tests with the race detector.
test:
    go test -race ./...

vet:
    go vet ./...

# Check the install scripts with shellcheck.
lint-sh:
    shellcheck deploy/*.sh

clean:
    rm -rf bin dist
    find web/dist -mindepth 1 ! -name .gitkeep -delete
