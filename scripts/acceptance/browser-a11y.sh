#!/usr/bin/env bash
# The browser checks over the design harness (frontend/e2e): axe with colour
# contrast in light, dark and every theme, the same under forced colours, and
# the keyboard-only flows. They run in Playwright's own image, at the
# version the lockfile pins, so no browser is installed on the host; the
# harness is served from inside the container.
set -euo pipefail

ROOT="$(cd "$(dirname "$0")/../.." && pwd)"
FRONTEND="$ROOT/frontend"
PW_VERSION="$(node -p 'require(process.argv[1]).packages["node_modules/@playwright/test"].version' "$FRONTEND/package-lock.json")"
IMAGE="${PLAYWRIGHT_IMAGE:-mcr.microsoft.com/playwright:v$PW_VERSION-resolute}"
NAME="agentry-desktop-a11y-$$"

[ -d "$FRONTEND/node_modules/@playwright/test" ] || { echo "run npm ci in frontend first"; exit 1; }

cleanup() { docker rm -fv "$NAME" >/dev/null 2>&1 || true; }
trap cleanup EXIT

echo "== browser accessibility checks (Chromium, Playwright $PW_VERSION) =="
# label=disable: on a host whose Docker daemon enforces SELinux the mount is
# otherwise unreadable to the container.
# network none: the harness and the browser meet on the container's own
# loopback. On the host's network Chromium drops every request under way
# (net::ERR_NETWORK_CHANGED) whenever another container starts or stops, and
# a page that lost one of its modules that way draws nothing.
docker run --rm --init --name "$NAME" --network none --shm-size=512m \
  --security-opt label=disable \
  --user "$(id -u):$(id -g)" -e HOME=/tmp -e CI="${CI:-}" \
  -v "$FRONTEND:$FRONTEND" -w "$FRONTEND" "$IMAGE" \
  ./node_modules/.bin/playwright test -c e2e/playwright.config.ts "$@"
