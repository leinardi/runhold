#!/usr/bin/env bash
#
# This file is part of Runhold.
#
# Copyright (c) 2026 Roberto Leinardi
#
# Runhold is free software: you can redistribute it and/or modify
# it under the terms of the GNU General Public License as published by
# the Free Software Foundation, either version 3 of the License, or
# (at your option) any later version.
#
# Runhold is distributed in the hope that it will be useful,
# but WITHOUT ANY WARRANTY; without even the implied warranty of
# MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
# GNU General Public License for more details.
#
# You should have received a copy of the GNU General Public License
# along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
#

# screenshot-ui-kit.sh — render the design-system HTML files to PNG screenshots.
#
# Requires:
#   - python3 (starts a local HTTP server so CDN deps load; available on macOS + Linux)
#   - Node.js with playwright module  (preferred — clicks nav items for correct views)
#       playwright is auto-installed into scripts/node_modules/ on first run.
#   - Fallback: chromium / google-chrome in PATH or standard macOS app locations.
#     NOTE: the fallback cannot click nav items so all console screenshots will
#     show the dashboard.  Install Node.js for correct results.
#
# Usage:
#   ./scripts/screenshot-ui-kit.sh
#   make docs-screenshots
#
# Output: docs/design_system/screenshots/{console,preview}/*.png
#
# Compatibility: bash 3.2+ (macOS stock), bash 4/5 (Linux / Homebrew)

set -euo pipefail

REPO_ROOT="$(git rev-parse --show-toplevel)"
SCRIPTS_DIR="$REPO_ROOT/scripts"
DS_DIR="$REPO_ROOT/docs/design_system"
OUT_DIR="$DS_DIR/screenshots"
HTTP_PORT=17373   # arbitrary high port — unlikely to conflict
# Pinned because scripts/package.json is gitignored — this is the only place
# the screenshot tooling version is recorded. Bump deliberately.
PLAYWRIGHT_VERSION=1.60.0

mkdir -p "$OUT_DIR/console" "$OUT_DIR/preview"

# ---------------------------------------------------------------------------
# Start a local HTTP server so CDN requests work in headless browsers.
# file:// origins block external network requests, producing blank screenshots.
# ---------------------------------------------------------------------------
if ! command -v python3 &>/dev/null; then
  echo "ERROR: python3 is required to run a local HTTP server." >&2
  exit 1
fi

echo "Starting HTTP server on http://127.0.0.1:${HTTP_PORT}/ ..."
python3 -m http.server --directory "$DS_DIR" --bind 127.0.0.1 "$HTTP_PORT" &>/dev/null &
HTTP_PID=$!
trap 'kill "$HTTP_PID" 2>/dev/null || true' EXIT
sleep 1   # wait for the server to bind

BASE_URL="http://127.0.0.1:${HTTP_PORT}"

CHROME=""
for candidate in \
  "chromium-browser" \
  "chromium" \
  "google-chrome" \
  "google-chrome-stable" \
  "/Applications/Google Chrome.app/Contents/MacOS/Google Chrome" \
  "/Applications/Chromium.app/Contents/MacOS/Chromium"
do
  if command -v "$candidate" &>/dev/null || [ -x "$candidate" ]; then
    CHROME="$(command -v "$candidate" 2>/dev/null || printf '%s' "$candidate")"
    break
  fi
done

# ---------------------------------------------------------------------------
# Renderer selection.
#
# Option A — Node.js + playwright module (preferred).
#   The Node script (screenshot-playwright.js) clicks nav items to navigate
#   between views, which is required because the app uses React state routing,
#   not URL hashes.  playwright is auto-installed into scripts/node_modules/.
#
# Option B — headless Chrome/Chromium binary (fallback, limited).
#   Cannot click nav items; all console screenshots will show the dashboard.
# ---------------------------------------------------------------------------
if command -v node &>/dev/null; then
  USE_SYSTEM_CHROME=""
  # Ensure playwright npm module is available in scripts/node_modules/
  if ! NODE_PATH="$SCRIPTS_DIR/node_modules" node -e "require('playwright')" 2>/dev/null; then
    echo "Installing playwright@${PLAYWRIGHT_VERSION} into scripts/node_modules/ (one-time setup)..."
    npm install --prefix "$SCRIPTS_DIR" --save-dev "playwright@${PLAYWRIGHT_VERSION}" --silent
  fi

  PLAYWRIGHT_CHROME="$(NODE_PATH="$SCRIPTS_DIR/node_modules" node -e \
    "process.stdout.write(require('playwright').chromium.executablePath())" 2>/dev/null || true)"
  if [[ ! -x "$PLAYWRIGHT_CHROME" ]]; then
    # Install the Chromium browser binary (stored in the OS-level playwright cache)
    if ! NODE_PATH="$SCRIPTS_DIR/node_modules" npx --prefix "$SCRIPTS_DIR" playwright install chromium; then
      if [[ -z "$CHROME" ]]; then
        echo "ERROR: Playwright browser installation failed and no system Chromium/Chrome was found." >&2
        exit 1
      fi
      USE_SYSTEM_CHROME=1
      echo "Playwright browser unavailable; using system browser at $CHROME"
    fi
  fi

  if [[ -n "$USE_SYSTEM_CHROME" ]]; then
    echo "Using Node.js Playwright with system browser (full nav-click support)"
  else
    echo "Using pinned Playwright Chromium (full nav-click support)"
  fi
  PLAYWRIGHT_CHROMIUM_EXECUTABLE="${USE_SYSTEM_CHROME:+$CHROME}" NODE_PATH="$SCRIPTS_DIR/node_modules" \
    node "$SCRIPTS_DIR/screenshot-playwright.js" "$DS_DIR" "$OUT_DIR" "$BASE_URL"

else
  if [[ -z "$CHROME" ]]; then
    echo "ERROR: Node.js is not installed and no Chromium/Chrome binary was found." >&2
    echo "  Install Node.js (https://nodejs.org) for best results." >&2
    exit 1
  fi

  echo "WARNING: Node.js not found — using headless Chrome (fallback)."
  echo "         All console screenshots will show the dashboard."
  echo "         Install Node.js for correct per-view screenshots."

  chrome_shot() {
    local url="$1" out="$2"
    echo "  → $(basename "$out")"
    "$CHROME" \
      --headless \
      --disable-gpu \
      --no-sandbox \
      --window-size=1440,900 \
      --screenshot="$out" \
      --hide-scrollbars \
      "$url" 2>/dev/null
  }

  # Console screens (all will render as dashboard in this fallback mode)
  echo "Capturing console screens (fallback — dashboard only)..."
  SCREEN_NAMES=(dashboard workloads containers nodes resources maintenance activity settings)
  i=0
  while [ $i -lt ${#SCREEN_NAMES[@]} ]; do
    chrome_shot "${BASE_URL}/ui_kits/console/index.html" \
      "$OUT_DIR/console/${SCREEN_NAMES[$i]}.png"
    i=$((i + 1))
  done

  # Preview spec cards
  echo "Capturing preview cards..."
  for html in "$DS_DIR/preview/"*.html; do
    name="$(basename "$html" .html)"
    echo "  → ${name}.png"
    chrome_shot "${BASE_URL}/preview/${name}.html" "$OUT_DIR/preview/${name}.png"
  done

  echo ""
  echo "Screenshots written to: $OUT_DIR"
fi
