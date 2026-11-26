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
# The Rust controller image's acceptance (docs/rust-port.md, M5 phase 13): what the M5 image adds
# to the controller's runtime needs, each checked on the Rust image and, where the two must agree,
# on the Go image too. Two modes (M6 decision 9):
#
#   --source-build   make rust-controller-image-check, on the runtime image it builds: identity,
#                    with the image's binary held to the build stage's, exported with --target
#                    build from the same inputs. Never run against a prebuilt image.
#   --parity IMAGE   the full image tier's IMAGE_TEST_FULL_EXTRA for the controller, on the prebuilt
#                    image it is handed, with no source build: identity, with the image's binary
#                    held to the release asset (RUST_CONTROLLER_ASSET), then runtime, zoneinfo and
#                    trust roots.
#
#   identity    the image's binary, copied out with docker create and docker cp, is the Rust
#               controller by testenv's identity check, and the Go image's binary is the Go one (and
#               is refused as Rust: the negative control); it is static (no PT_INTERP); its sha256 is
#               the build stage's binary's (--source-build) or the release asset's (--parity); the
#               image's --version prints "controller <EXPECTED_VERSION>" (difference 37), and, with
#               --parity, the running controller reports the same stamp (GET
#               /api/controller/status), a second, equal source.
#   runtime     /healthz, /readyz and the SPA index answer; the process runs as 65532; the database
#               on the /data volume survives a new container.
#   zoneinfo    with maintenance.timezone Europe/Berlin, a 03:00 daily job's nextRun is the UTC
#               instant of the next 03:00 Berlin wall time; under UTC it is 03:00Z. Both images must
#               have the same outcome; if both refuse the zone, that is reported for finding 104.
#   trust roots a container from a public TLS registry tag, collected by the Rust agent, is checked
#               from inside the image with its own root store (no SSL_CERT_FILE, no mounted CA): the
#               lookup must succeed with the digest the host resolves for the tag. Both images.
#
# Inputs, from the environment (the make targets set them):
#
#   GO_CONTROLLER_IMAGE    the Go controller image reference (required)
#   EXPECTED_VERSION       the version both images were stamped with (required)
#   RUST_AGENT_BINARY      the Rust agent for the identity check, which also collects the
#                          trust-roots container (required)
#   RUST_CONTROLLER_IMAGE  --source-build: the Rust controller runtime image reference (required)
#   RUST_CONTROLLER_DOCKERFILE  --source-build: the Rust controller's Dockerfile, for the build
#                          stage export (required)
#   RUST_CONTROLLER_ASSET  --parity: the release asset the prebuilt image carries (required)
#   TRUST_IMAGE            --parity: the public tag the trust-roots check looks up (default below)
#
# Everything it creates carries this run's prefix and is removed on exit, whatever the outcome.

set -euo pipefail

readonly HEALTH_TIMEOUT_S=60
readonly COLLECT_TIMEOUT_S=120
readonly TOKEN=image-check-bootstrap-token
# A small multi-platform tag on ghcr.io, a TLS registry with anonymous pulls, that moves rarely. Not a
# semver tag: a semver tag is semver-pinned, whose check looks nothing up.
readonly DEFAULT_TRUST_IMAGE=ghcr.io/containerd/busybox:latest

mode=""
case "${1:-}" in
  --source-build)
    [[ $# -eq 1 ]] && mode=source-build
    ;;
  --parity)
    [[ $# -eq 2 && -n ${2} ]] && mode=parity
    ;;
esac
if [[ -z ${mode} ]]; then
  printf 'usage: %s --source-build | --parity IMAGE\n' "${0##*/}" >&2
  exit 2
fi
if [[ ${mode} == source-build ]]; then
  rust_image=${RUST_CONTROLLER_IMAGE:?RUST_CONTROLLER_IMAGE is required}
  dockerfile=${RUST_CONTROLLER_DOCKERFILE:?RUST_CONTROLLER_DOCKERFILE is required}
else
  rust_image=$2
  asset=${RUST_CONTROLLER_ASSET:?RUST_CONTROLLER_ASSET is required}
  [[ -f ${asset} ]] || { printf 'image-check: RUST_CONTROLLER_ASSET %s does not exist\n' "${asset}" >&2; exit 1; }
fi
go_image=${GO_CONTROLLER_IMAGE:?GO_CONTROLLER_IMAGE is required}
version=${EXPECTED_VERSION:?EXPECTED_VERSION is required}
agent_binary=${RUST_AGENT_BINARY:?RUST_AGENT_BINARY is required}
trust_image=${TRUST_IMAGE:-${DEFAULT_TRUST_IMAGE}}

prefix="rhimgcheck-$$"
work=$(mktemp -d)
agent_pid=""
failures=0

cleanup() {
  if [[ -n ${agent_pid} ]]; then
    kill "${agent_pid}" 2>/dev/null || true
    wait "${agent_pid}" 2>/dev/null || true
  fi
  # By the run's prefix, not by a list: a container created inside a command substitution is
  # created by a subshell, whose list the parent never sees.
  local -a ids
  mapfile -t ids < <(docker ps -aq --filter "name=^${prefix}-")
  if ((${#ids[@]} > 0)); then
    docker rm -f -v "${ids[@]}" >/dev/null 2>&1 || true
  fi
  docker volume rm "${prefix}-data" >/dev/null 2>&1 || true
  rm -rf "${work}"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

say() { printf 'image-check: %s\n' "$*" >&2; }
pass() { say "ok: $*"; }
fail() {
  say "FAIL: $*"
  failures=$((failures + 1))
}
die() {
  say "$*"
  exit 1
}

for tool in docker curl jq sha256sum readelf tar cargo; do
  command -v "${tool}" >/dev/null 2>&1 || die "${tool} is required"
done
[[ -x ${agent_binary} ]] || die "RUST_AGENT_BINARY '${agent_binary}' is not executable"

# --- helpers -----------------------------------------------------------------------------------

# start <image> <name> [docker create options...]: creates and starts a controller container
# published on a random loopback port, in auth mode none with the bootstrap token, and prints the
# port. Further arguments are docker create options (an -e or a -v).
start() {
  local image=$1 name=$2
  shift 2
  docker create --name "${name}" -p 127.0.0.1::8080 \
    -e RUNHOLD_AUTH__MODE=none -e "RUNHOLD_AUTH__BOOTSTRAP_TOKEN=${TOKEN}" \
    "$@" "${image}" >/dev/null
  docker start "${name}" >/dev/null
  docker port "${name}" 8080/tcp | head -n1 | sed 's/.*://'
}

# healthy <name> <port>: waits for /healthz; fails when the container stops first.
healthy() {
  local name=$1 port=$2 deadline=$((SECONDS + HEALTH_TIMEOUT_S))
  while ((SECONDS < deadline)); do
    if curl -fsS -o /dev/null --max-time 2 "http://127.0.0.1:${port}/healthz" 2>/dev/null; then
      return 0
    fi
    if [[ $(docker container inspect -f '{{.State.Running}}' "${name}" 2>/dev/null) != true ]]; then
      return 1
    fi
    sleep 1
  done
  return 1
}

api() {
  local port=$1 method=$2 path=$3
  shift 3
  curl -fsS --max-time 60 -X "${method}" -H 'X-Runhold-CSRF: 1' "$@" \
    "http://127.0.0.1:${port}${path}"
}

# extract <image> <dest>: copies the controller binary out of an image without running it.
extract() {
  local image=$1 dest=$2 name="${prefix}-extract"
  docker create --name "${name}" "${image}" >/dev/null
  docker cp "${name}:/usr/local/bin/controller" "${dest}" >/dev/null
  docker rm -f "${name}" >/dev/null
}

# identity <impl> <binary>: testenv's identity check, in identity-only mode, on one binary.
identity() {
  local implementation=$1 binary=$2
  env RUNHOLD_TEST_IDENTITY_ONLY=true \
    RUNHOLD_TEST_IMPL_CONTROLLER="${implementation}" RUNHOLD_TEST_CONTROLLER_BINARY="${binary}" \
    RUNHOLD_TEST_IMPL_AGENT=rust RUNHOLD_TEST_AGENT_BINARY="${agent_binary}" \
    cargo test --locked -q -p testenv --features integration --test integration \
    >"${work}/identity-${implementation}.log" 2>&1
}

# next_berlin_three: the UTC instant of the next 03:00 Europe/Berlin wall time after now.
next_berlin_three() {
  local now day candidate offset
  now=$(date +%s)
  for offset in 0 1 2; do
    day=$(TZ=Europe/Berlin date -d "@$((now + offset * 86400))" +%F)
    candidate=$(TZ=Europe/Berlin date -d "${day} 03:00" +%s)
    if ((candidate > now)); then
      date -u -d "@${candidate}" +%Y-%m-%dT%H:%M:%SZ
      return
    fi
  done
}

next_utc_three() {
  local now candidate
  now=$(date +%s)
  candidate=$(date -u -d "$(date -u +%F) 03:00" +%s)
  ((candidate > now)) || candidate=$((candidate + 86400))
  date -u -d "@${candidate}" +%Y-%m-%dT%H:%M:%SZ
}

# --- identity --------------------------------------------------------------------------------------

rust_binary="${work}/rust-controller"
go_binary="${work}/go-controller"
extract "${rust_image}" "${rust_binary}"
extract "${go_image}" "${go_binary}"

if identity rust "${rust_binary}"; then
  pass "the Rust image's binary is the Rust controller (testenv identity)"
else
  fail "the Rust image's binary is not the Rust controller: $(tail -n5 "${work}/identity-rust.log")"
fi
if identity go "${go_binary}"; then
  pass "the Go image's binary is the Go controller (testenv identity)"
else
  fail "the Go image's binary is not the Go controller: $(tail -n5 "${work}/identity-go.log")"
fi
if identity rust "${go_binary}"; then
  fail "the identity check took the Go image's binary for the Rust controller"
else
  pass "the identity check refuses the Go image's binary as the Rust controller"
fi

if readelf -lW "${rust_binary}" | grep -q 'INTERP'; then
  fail "the Rust image's binary has a PT_INTERP: it is not static"
else
  pass "the Rust image's binary is static (no PT_INTERP)"
fi

image_sha=$(sha256sum "${rust_binary}" | cut -d' ' -f1)
if [[ ${mode} == source-build ]]; then
  docker buildx build --quiet --target build --build-arg "VERSION=${version}" \
    --output type=tar,dest=- -f "${dockerfile}" . | tar -xO out/controller >"${work}/build-stage-controller"
  build_sha=$(sha256sum "${work}/build-stage-controller" | cut -d' ' -f1)
  if [[ ${image_sha} == "${build_sha}" ]]; then
    pass "the image's binary is the build stage's (sha256 ${image_sha})"
  else
    fail "the image's binary (sha256 ${image_sha}) is not the build stage's (${build_sha})"
  fi
else
  asset_sha=$(sha256sum "${asset}" | cut -d' ' -f1)
  if [[ ${image_sha} == "${asset_sha}" ]]; then
    pass "the image's binary is the release asset ${asset} (sha256 ${image_sha})"
  else
    fail "the image's binary (sha256 ${image_sha}) is not the release asset ${asset} (${asset_sha})"
  fi
fi

# The version from the flag, the first source: docker run --rm <image> --version reads no config and
# starts nothing.
flag_version=$(docker run --rm --name "${prefix}-version" "${rust_image}" --version 2>"${work}/version.stderr") || true
if [[ ${flag_version} == "controller ${version}" ]]; then
  pass "--version prints the stamped version (controller ${version})"
else
  fail "--version prints '${flag_version}' ($(head -c 200 "${work}/version.stderr")), stamped 'controller ${version}'"
fi

# The source build ends here: the runtime, zoneinfo and trust-root checks run on the prebuilt image
# the release ships (--parity), not on the local runtime target.
if [[ ${mode} == source-build ]]; then
  if ((failures > 0)); then
    die "${failures} check(s) failed"
  fi
  say "every check passed (--source-build)"
  exit 0
fi

# --- runtime: health, version, user and the volume ---------------------------------------------------

volume="${prefix}-data"
docker volume create "${volume}" >/dev/null

# trust_check <image> <label>: the trust-roots check against one controller image, with the Rust
# agent collecting the host engine. Leaves the controller running as ${prefix}-<label>-trust and
# prints its port; the Rust image's run uses the named volume, so the persistence check can reuse it.
trust_check() {
  local image=$1 label=$2
  local name="${prefix}-${label}-trust" port expected attempt row got state
  local -a extra=()
  [[ ${label} == rust ]] && extra=(-v "${volume}:/data")
  port=$(start "${image}" "${name}" "${extra[@]}")
  healthy "${name}" "${port}" || {
    fail "${label}: the controller did not become healthy: $(docker logs "${name}" 2>&1 | tail -n5)"
    return 1
  }
  mkdir -p "${work}/agent-${label}"
  env -i PATH="${PATH}" HOME="${work}" RUNHOLD_LOG__LEVEL=info \
    RUNHOLD_CONTROLLER__URL="ws://127.0.0.1:${port}" RUNHOLD_CONTROLLER__BOOTSTRAP_TOKEN="${TOKEN}" \
    RUNHOLD_DATA_DIR="${work}/agent-${label}" "${agent_binary}" >"${work}/agent-${label}.log" 2>&1 &
  agent_pid=$!
  local deadline=$((SECONDS + COLLECT_TIMEOUT_S)) ref
  ref=""
  while ((SECONDS < deadline)); do
    ref=$(api "${port}" GET '/api/images?limit=500' 2>/dev/null |
      jq -r --arg repo "${trust_image%:*}" \
        '(.items // [])[] | select((.registry + "/" + .repository) == $repo or .repository == $repo) | .imageRef' |
      head -n1 || true)
    [[ -n ${ref} ]] && break
    sleep 2
  done
  if [[ -z ${ref} ]]; then
    fail "${label}: the agent did not report ${trust_image} within ${COLLECT_TIMEOUT_S}s"
    return 1
  fi
  for attempt in 1 2; do
    expected=$(docker buildx imagetools inspect "${trust_image}" --format '{{json .Manifest.Digest}}' | jq -r .)
    api "${port}" POST /api/images/check -H 'Content-Type: application/json' \
      -d "$(jq -cn --arg ref "${ref}" '{ref: $ref}')" >"${work}/check-${label}.json"
    row=$(api "${port}" GET '/api/images?limit=500' | jq -c --arg ref "${ref}" '.items[] | select(.imageRef == $ref)')
    state=$(jq -r '.updateState // ""' <<<"${row}")
    got=$(jq -r '.indexDigest // .remoteDigest // ""' <<<"${row}")
    if [[ ${got} == "${expected}" || ${attempt} -eq 2 ]]; then
      break
    fi
    say "${label}: the check saw ${got}, the host ${expected}; the tag may have moved, checking again"
  done
  case ${state} in
    current | update-available | major-available | pinned | semver-pinned | monitor)
      if [[ ${got} == "${expected}" && $(jq -r '.failureClass // ""' <<<"${row}") == "" ]]; then
        pass "${label}: ${ref} looked up through the image's own roots: ${state}, ${got}"
        printf '%s\n' "${got}" >"${work}/digest-${label}"
      else
        fail "${label}: ${ref} looked up as ${got}, the host resolved ${expected}: ${row}"
      fi
      ;;
    *)
      fail "${label}: ${ref} did not look up: ${row}"
      ;;
  esac
  kill "${agent_pid}" 2>/dev/null || true
  wait "${agent_pid}" 2>/dev/null || true
  agent_pid=""
  printf '%s\n' "${port}" >"${work}/port-${label}"
}

trust_name="${prefix}-trust-fixture"
docker run -d --name "${trust_name}" "${trust_image}" sleep 3600 >/dev/null

for label in rust go; do
  image=${rust_image}
  [[ ${label} == go ]] && image=${go_image}
  trust_check "${image}" "${label}" || true
done
if [[ -s ${work}/digest-rust && -s ${work}/digest-go ]]; then
  if [[ $(cat "${work}/digest-rust") == $(cat "${work}/digest-go") ]]; then
    pass "both images resolved the same digest"
  else
    fail "the images resolved different digests"
  fi
fi

rust_trust="${prefix}-rust-trust"
if [[ -s ${work}/port-rust ]]; then
  port=$(cat "${work}/port-rust")
  for path in /healthz /readyz /; do
    if curl -fsS -o "${work}/answer" --max-time 5 "http://127.0.0.1:${port}${path}"; then
      pass "GET ${path} answers"
    else
      fail "GET ${path} does not answer"
    fi
  done
  if grep -qi '<!doctype html' "${work}/answer"; then
    pass "/ is the SPA index"
  else
    fail "/ is not the SPA index"
  fi
  reported=$(api "${port}" GET /api/controller/status | jq -r .version)
  if [[ ${reported} == "${version}" && ${flag_version} == "controller ${reported}" ]]; then
    pass "the controller reports the stamped version ${version}, as --version does"
  else
    fail "the controller reports version '${reported}', stamped '${version}', --version '${flag_version}'"
  fi
  user=$(docker container inspect -f '{{.Config.User}}' "${rust_trust}")
  if [[ ${user} == 65532:65532 ]]; then
    pass "the image runs as 65532:65532"
  else
    fail "the image's user is '${user}', not 65532:65532"
  fi
  uid=$(docker top "${rust_trust}" -o pid,uid | tail -n +2 | awk '{print $2}' | sort -u)
  if [[ ${uid} == 65532 ]]; then
    pass "the process runs as uid 65532"
  else
    fail "the process runs as uid '${uid}'"
  fi
  agents=$(api "${port}" GET /api/agents | jq -c '[.[].agentId] | sort')
  docker rm -f "${rust_trust}" >/dev/null
  port=$(start "${rust_image}" "${prefix}-rust-again" -v "${volume}:/data")
  if healthy "${prefix}-rust-again" "${port}" &&
    [[ $(api "${port}" GET /api/agents | jq -c '[.[].agentId] | sort') == "${agents}" && ${agents} != "[]" && ${agents} != *null* ]]; then
    pass "the database on the volume survives a new container (agents ${agents})"
  else
    fail "the database did not survive a new container on its volume"
  fi
fi

# --- zoneinfo ----------------------------------------------------------------------------------------

# zone_outcome <image> <label> <zone>: the digest refresh job's nextRun, or "refused: <log line>".
zone_outcome() {
  local image=$1 label=$2 zone=$3 name port
  name="${prefix}-${label}-zone-${zone//\//-}"
  port=$(start "${image}" "${name}" -e "RUNHOLD_MAINTENANCE__TIMEZONE=${zone}" \
    -e RUNHOLD_MAINTENANCE__DIGEST_REFRESH__ENABLED=true \
    -e 'RUNHOLD_MAINTENANCE__DIGEST_REFRESH__SCHEDULE=0 3 * * *')
  if ! healthy "${name}" "${port}"; then
    printf 'refused: %s\n' "$(docker logs "${name}" 2>&1 | grep -i 'zone\|timezone' | head -n1)"
    return
  fi
  api "${port}" GET /api/jobs | jq -r '.items[] | select(.schedule == "0 3 * * *") | .nextRun'
}

for zone in Europe/Berlin UTC; do
  if [[ ${zone} == UTC ]]; then
    before=$(next_utc_three)
  else
    before=$(next_berlin_three)
  fi
  rust_next=$(zone_outcome "${rust_image}" rust "${zone}")
  go_next=$(zone_outcome "${go_image}" go "${zone}")
  if [[ ${zone} == UTC ]]; then
    after=$(next_utc_three)
  else
    after=$(next_berlin_three)
  fi
  if [[ ${rust_next} != "${go_next}" ]]; then
    fail "${zone}: the Rust image's nextRun is '${rust_next}', the Go image's '${go_next}'"
  elif [[ ${rust_next} == refused* ]]; then
    say "NOTE: ${zone}: both images refuse the zone (${rust_next}); record it on finding 104 for M6"
    fail "${zone}: no zoneinfo in either image"
  elif [[ ${rust_next} == "${before}" || ${rust_next} == "${after}" ]]; then
    pass "${zone}: a 0 3 * * * job's nextRun is ${rust_next} in both images"
  else
    fail "${zone}: nextRun is ${rust_next} in both images, want ${before}"
  fi
done

if ((failures > 0)); then
  die "${failures} check(s) failed"
fi
say "every check passed (--parity)"
