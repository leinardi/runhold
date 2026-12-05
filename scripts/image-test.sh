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
# Adapted from bitgauge/scripts/image-test.sh at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
#
# image-test.sh: tests one prebuilt Runhold image (make image-build-prebuilt) of one platform, in
# three tiers, each including the one before it (docs/internal/history/rust-port.md, M6 phase 8):
#
#   smoke    the release's short test: the image is the platform's, its binary is byte for byte
#            the given release asset (sha256), --version prints "<binary> <version>", and the OCI
#            labels carry the version, the commit and the date.
#   reduced  CI's arm64 test, under QEMU: smoke, plus the binary's ELF machine is the platform's,
#            it is static (no interpreter, no shared library), its mode and owner in the image are
#            0755 root:root, and the image config (user, volumes, entrypoint, ports, health check,
#            labels) is the IMAGES table's row below, the values the Dockerfiles write.
#   full     CI's amd64 test, host platform only: reduced, plus a refused command line (-version)
#            exits 2 and a config problem (an unknown key) exits 1, as the binaries define them;
#            then per image:
#            controller     identity: testenv's identity check (testenv/src/identity.rs) holds the
#                           image's binary to the Rust controller and IMAGE_TEST_AGENT_BINARY to the
#                           Rust agent. Then the SPA (/ and every script and stylesheet it links) is
#                           served; the process runs as 65532; a hardened run (read-only root,
#                           no-new-privileges, every capability dropped) on a fresh volume answers
#                           /healthz and /readyz, reports the stamped version (GET
#                           /api/controller/status), and its database outlives the container; an
#                           explicit RUNHOLD_DB__PATH is honoured; a stop (SIGTERM) exits 0.
#                           zoneinfo: with maintenance.timezone Europe/Berlin, a 03:00 daily job's
#                           nextRun is the UTC instant of the next 03:00 Berlin wall time, and
#                           03:00Z under UTC; a refused zone fails (finding 104). trust roots: the
#                           agent asset collects a container of a public ghcr.io tag (TRUST_IMAGE)
#                           from the host's engine, and the controller looks the tag up through the
#                           image's own root store (no SSL_CERT_FILE, no mounted CA), to the digest
#                           the host resolves.
#            agent          beside the prebuilt controller (IMAGE_TEST_CONTROLLER_IMAGE) on a
#                           private network: without the Docker socket it enrolls with a bootstrap
#                           token and is listed degraded with a Docker error, with the socket it is
#                           listed online, and a stop exits 0.
#            agent-compose  the docker CLI and the Compose plugin are byte for byte the binaries
#                           of the images its Dockerfile pins, docker compose version finds the
#                           plugin, and the agent checks above.
#
# The file-level checks of the reduced tier run before anything is started, so a binary that is
# not static fails as one, not as a container that does not start.
#
# --source-build DOCKERFILE (make image-source-check) tests the controller's local runtime image
# (make docker-build-controller) instead of a prebuilt one, in the smoke or reduced tier and on the
# host's platform: the expected binary is not a release asset but the one the Dockerfile's build
# stage exports with --target build from the same inputs (the version build argument), so the
# runtime image's binary is held to its own build stage byte for byte. Never on a prebuilt image,
# which the tiers hold to dist/.
#
# Usage:
#   scripts/image-test.sh --tier smoke|reduced|full --image IMAGE --platform os/arch \
#     --binary FILE --expect-version "VERSION COMMIT DATE"
#   scripts/image-test.sh --tier smoke|reduced --source-build DOCKERFILE --image IMAGE \
#     --platform os/arch --expect-version "VERSION COMMIT DATE"
#
# IMAGE must be in the local image store for PLATFORM, and its repository name must end in
# controller, agent or agent-compose, which selects its IMAGES row. The full tier of an agent image
# needs IMAGE_TEST_CONTROLLER_IMAGE, a prebuilt controller image of the same platform, in the
# environment, and the controller's needs IMAGE_TEST_AGENT_BINARY, the host platform's agent release
# asset, and cargo (the identity check). Everything it starts carries this run's prefix and is
# removed on exit, whatever the outcome. Needs docker, curl, jq, sha256sum, tar and readelf.

set -euo pipefail
# readelf and tar print in the C locale, the one the checks below read.
export LC_ALL=C

readonly TIMEOUT_S=60
readonly TOKEN=image-test-bootstrap-token
readonly UNKNOWN_KEY=RUNHOLD_IMAGE_TEST_UNKNOWN
# The element web/index.html mounts the Vue app on, kept verbatim by the build (test/image).
readonly SPA_MOUNT='<div id="app"></div>'
readonly SOURCE_LABEL=https://github.com/leinardi/runhold
readonly LICENSES_LABEL=GPL-3.0-or-later
# How long the agent may take to report the trust-roots container.
readonly COLLECT_TIMEOUT_S=120
# A small multi-platform tag on ghcr.io, a TLS registry with anonymous pulls, that moves rarely. Not
# a semver tag, which is semver-pinned and looks nothing up, and not a digest reference, which is
# pinned (finding 209): the expected digest is the one the host resolves for the tag.
readonly TRUST_IMAGE=ghcr.io/containerd/busybox:latest

# One row per image, as its Dockerfile's base stage writes it: kind | binary | user | volumes |
# exposed ports | health check | title label | description label. The entrypoint is
# /usr/local/bin/<binary>, with no argument. The runtime behaviour is never changed to fit a test:
# a row changes only with its Dockerfile.
readonly IMAGES='
controller    | controller | 65532:65532 | {"/data":{}} | null | null | runhold-controller    | IaC-safe Docker Swarm and Compose runtime console — controller component
agent         | agent      | 0           | null         | null | null | runhold-agent         | IaC-safe Docker Swarm and Compose runtime console — node agent component
agent-compose | agent      | 0           | null         | null | null | runhold-agent-compose | IaC-safe Docker Swarm and Compose runtime console — node agent with the Docker CLI and Compose v2 plugin
'

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
readonly AGENT_COMPOSE_DOCKERFILE="${repo_root}/deployments/docker/agent-compose.Dockerfile"

usage() {
  sed -n '/^# Usage:/,/^# IMAGE/p' "${BASH_SOURCE[0]}" | sed '$d' | sed 's/^# \{0,1\}//' >&2
  exit 2
}

die() {
  echo "image-test: FAIL: $*" >&2
  exit 1
}

pass() {
  echo "image-test: ok: $*"
}

tier="" image="" platform="" binary="" expect_version="" source_dockerfile=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --tier) tier="${2:-}" ;;
    --source-build) source_dockerfile="${2:-}" ;;
    --image) image="${2:-}" ;;
    --platform) platform="${2:-}" ;;
    --binary) binary="${2:-}" ;;
    --expect-version) expect_version="${2:-}" ;;
    *) usage ;;
  esac
  shift 2 || usage
done
case "${tier}" in
  smoke) level=1 ;;
  reduced) level=2 ;;
  full) level=3 ;;
  *) usage ;;
esac
[[ -n ${image} && -n ${platform} && -n ${expect_version} ]] || usage
if [[ -n ${source_dockerfile} ]]; then
  # The build stage's export takes the release asset's place, so no --binary is handed.
  [[ -z ${binary} ]] || usage
  ((level <= 2)) || die "the source build runs the smoke or reduced tier, not ${tier}"
  [[ -f ${source_dockerfile} ]] || die "the Dockerfile ${source_dockerfile} does not exist"
else
  [[ -n ${binary} ]] || usage
  [[ -f ${binary} ]] || die "the release asset ${binary} does not exist"
fi
read -r want_version want_commit want_date extra <<<"${expect_version}"
[[ -n ${want_date:-} && -z ${extra:-} ]] ||
  die "--expect-version takes \"VERSION COMMIT DATE\", got '${expect_version}'"

for tool in docker curl jq sha256sum tar readelf; do
  command -v "${tool}" >/dev/null 2>&1 || die "${tool} is required"
done

host_platform="linux/$(uname -m | sed 's/^x86_64$/amd64/; s/^aarch64$/arm64/')"
# image.mk refuses a foreign full tier before its build; this is the same lock for a direct call.
if ((level >= 3)) && [[ ${platform} != "${host_platform}" ]]; then
  die "the full tier runs on the host's platform (${host_platform}), not ${platform}"
fi
# The build stage is built for the builder's own platform, the host's.
if [[ -n ${source_dockerfile} && ${platform} != "${host_platform}" ]]; then
  die "the source build runs on the host's platform (${host_platform}), not ${platform}"
fi

# --- The image's row ---------------------------------------------------------------------------

# The repository name, without registry, tag or digest, selects the row: the longest kind it ends
# with, so ...-agent-compose is never read as ...-agent.
repository="${image%@*}"
[[ ${repository##*/} == *:* ]] && repository="${repository%:*}"
repository="${repository##*/}"
kind=""
case "${repository}" in
  *agent-compose) kind=agent-compose ;;
  *agent) kind=agent ;;
  *controller) kind=controller ;;
  *) die "the image repository ${repository} names no controller, agent or agent-compose" ;;
esac
[[ -z ${source_dockerfile} || ${kind} == controller ]] ||
  die "the source build is the controller's, not ${kind}'s"
row="$(awk -F'|' -v kind="${kind}" '{ k = $1; gsub(/^ +| +$/, "", k) } k == kind' <<<"${IMAGES}")"
[[ -n ${row} ]] || die "no IMAGES row for ${kind}"
IFS='|' read -r _ want_bin want_user want_volumes want_ports want_health want_title want_description <<<"${row}"
trim() {
  local value="$1"
  value="${value#"${value%%[! ]*}"}"
  printf '%s' "${value%"${value##*[! ]}"}"
}
want_bin="$(trim "${want_bin}")"
want_user="$(trim "${want_user}")"
want_volumes="$(trim "${want_volumes}")"
want_ports="$(trim "${want_ports}")"
want_health="$(trim "${want_health}")"
want_title="$(trim "${want_title}")"
want_description="$(trim "${want_description}")"
binary_path="usr/local/bin/${want_bin}"

prefix="rhimgtest-$$"
work="$(mktemp -d)"
pulled=()
agent_pid=""
cleanup() {
  if [[ -n ${agent_pid} ]]; then
    kill "${agent_pid}" 2>/dev/null || true
    wait "${agent_pid}" 2>/dev/null || true
  fi
  # By the run's prefix, not by a list: a container made inside a command substitution is made by a
  # subshell, whose list the parent never sees.
  local -a ids
  mapfile -t ids < <(docker ps -aq --filter "name=^${prefix}-")
  if ((${#ids[@]} > 0)); then
    docker rm -f -v "${ids[@]}" >/dev/null 2>&1 || true
  fi
  mapfile -t ids < <(docker volume ls -q --filter "name=^${prefix}-")
  if ((${#ids[@]} > 0)); then
    docker volume rm "${ids[@]}" >/dev/null 2>&1 || true
  fi
  docker network rm "${prefix}-net" >/dev/null 2>&1 || true
  if ((${#pulled[@]} > 0)); then
    docker image rm "${pulled[@]}" >/dev/null 2>&1 || true
  fi
  rm -rf "${work}"
}
trap cleanup EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

inspect() {
  docker image inspect -f "$1" "${image}"
}

# --- smoke: the platform and the binary ----------------------------------------------------------

got_platform="$(inspect '{{.Os}}/{{.Architecture}}')"
[[ ${got_platform} == "${platform}" ]] || die "${image} is ${got_platform}, want ${platform}"
pass "image platform ${got_platform} (${kind})"

# The image's filesystem, exported from a container that never starts, so the binary's bytes, mode
# and owner are read without running anything.
docker create --platform "${platform}" --name "${prefix}-export" "${image}" >/dev/null
docker export -o "${work}/rootfs.tar" "${prefix}-export"
docker rm -f "${prefix}-export" >/dev/null
mkdir "${work}/rootfs"
tar -xf "${work}/rootfs.tar" -C "${work}/rootfs" "${binary_path}" ||
  die "the image has no /${binary_path}"
extracted="${work}/rootfs/${binary_path}"

if [[ -n ${source_dockerfile} ]]; then
  # The stage the runtime target copies its binary from, exported with the build argument it is
  # compiled with; the stamps the labels carry do not reach it.
  binary="${work}/build-stage-controller"
  docker buildx build --quiet --target build --build-arg "VERSION=${want_version}" \
    --output type=tar,dest=- -f "${source_dockerfile}" "${repo_root}" |
    tar -xO out/controller >"${binary}" ||
    die "the build stage of ${source_dockerfile} exported no out/controller"
  expected="the build stage's out/controller"
else
  expected="the release asset ${binary}"
fi
want_sum="$(sha256sum "${binary}")"
want_sum="${want_sum%% *}"
got_sum="$(sha256sum "${extracted}")"
got_sum="${got_sum%% *}"
[[ ${got_sum} == "${want_sum}" ]] ||
  die "/${binary_path} in the image is sha256 ${got_sum}, ${expected} is ${want_sum}"
pass "/${binary_path} is ${expected} (sha256 ${got_sum})"

# --- reduced: the binary as a file ----------------------------------------------------------------

if ((level >= 2)); then
  case "${platform}" in
    linux/amd64) want_machine="Advanced Micro Devices X86-64" ;;
    linux/arm64) want_machine="AArch64" ;;
    *) die "no ELF machine known for ${platform}" ;;
  esac
  header="$(readelf -h "${extracted}")"
  [[ ${header} == *"Machine:"*"${want_machine}"* ]] ||
    die "/${binary_path} is not a ${want_machine} binary"
  program_headers="$(readelf -lW "${extracted}")"
  [[ ${program_headers} != *INTERP* ]] ||
    die "/${binary_path} has a program interpreter: it is not static"
  dynamic="$(readelf -dW "${extracted}")"
  [[ ${dynamic} != *"(NEEDED)"* ]] || die "/${binary_path} needs a shared library: it is not static"
  pass "/${binary_path} is a static ${want_machine} binary"

  listing="$(tar --numeric-owner -tvf "${work}/rootfs.tar" "${binary_path}")"
  read -r mode owner _ <<<"${listing}"
  [[ ${mode} == -rwxr-xr-x && ${owner} == 0/0 ]] ||
    die "/${binary_path} is ${mode} ${owner}, want -rwxr-xr-x 0/0"
  pass "/${binary_path} is ${mode} ${owner}"
fi

# --- smoke: the version and the labels --------------------------------------------------------------

# --version reads no config and starts nothing (difference 37).
got_version="$(docker run --rm --platform "${platform}" --name "${prefix}-version" "${image}" --version 2>"${work}/version.err")" ||
  die "--version failed: $(head -c 300 "${work}/version.err")"
[[ ${got_version} == "${want_bin} ${want_version}" ]] ||
  die "--version prints '${got_version}', want '${want_bin} ${want_version}'"
pass "--version prints '${got_version}'"

label() {
  inspect "{{ index .Config.Labels \"org.opencontainers.image.$1\" }}"
}
for pair in "version=${want_version}" "revision=${want_commit}" "created=${want_date}"; do
  key="${pair%%=*}" want="${pair#*=}"
  got="$(label "${key}")"
  [[ ${got} == "${want}" ]] || die "the label org.opencontainers.image.${key} is '${got}', want '${want}'"
done
pass "labels: version ${want_version}, revision ${want_commit}, created ${want_date}"

# --- reduced: the image config ------------------------------------------------------------------------

if ((level >= 2)); then
  user="$(inspect '{{.Config.User}}')"
  [[ ${user} == "${want_user}" ]] || die "the image runs as '${user}', want '${want_user}'"
  volumes="$(inspect '{{json .Config.Volumes}}')"
  [[ ${volumes} == "${want_volumes}" ]] || die "the image declares the volumes ${volumes}, want ${want_volumes}"
  entrypoint="$(inspect '{{json .Config.Entrypoint}}')"
  [[ ${entrypoint} == "[\"/${binary_path}\"]" ]] ||
    die "the entrypoint is ${entrypoint}, want [\"/${binary_path}\"]"
  command="$(inspect '{{json .Config.Cmd}}')"
  [[ ${command} == null ]] || die "the image passes the arguments ${command}, want none"
  ports="$(inspect '{{json .Config.ExposedPorts}}')"
  [[ ${ports} == "${want_ports}" ]] || die "the exposed ports are ${ports}, want ${want_ports}"
  health="$(inspect '{{json .Config.Healthcheck}}')"
  [[ ${health} == "${want_health}" ]] || die "the health check is ${health}, want ${want_health}"
  for pair in "title=${want_title}" "description=${want_description}" "source=${SOURCE_LABEL}" \
    "licenses=${LICENSES_LABEL}"; do
    key="${pair%%=*}" want="${pair#*=}"
    got="$(label "${key}")"
    [[ ${got} == "${want}" ]] || die "the label org.opencontainers.image.${key} is '${got}', want '${want}'"
  done
  pass "image config: user ${user}, volumes ${volumes}, entrypoint ${entrypoint}, ports ${ports}, health check ${health}, labels"
fi

if ((level < 3)); then
  echo "image-test: ${tier}: every check passed for ${image} (${platform})"
  exit 0
fi

# --- full: the exit codes -------------------------------------------------------------------------------

# exit_code <name> [docker create options and arguments...]: runs the image to its end and prints
# its exit code; the output goes to <work>/<name>.log.
exit_code() {
  local name="$1"
  shift
  docker create --name "${prefix}-${name}" "$@" >/dev/null
  docker start -a "${prefix}-${name}" >"${work}/${name}.log" 2>&1 || true
  docker container inspect -f '{{.State.ExitCode}}' "${prefix}-${name}"
}

code="$(exit_code refused "${image}" -version)"
[[ ${code} == 2 ]] || die "-version exited ${code}, want 2: $(head -c 300 "${work}/refused.log")"
pass "a refused command line (-version) exits 2"

# The controller also refuses a missing auth mode; that is set, so the unknown key is the problem.
if [[ ${kind} == controller ]]; then
  code="$(exit_code unknown -e RUNHOLD_AUTH__MODE=none -e "${UNKNOWN_KEY}=1" "${image}")"
else
  code="$(exit_code unknown -e "${UNKNOWN_KEY}=1" "${image}")"
fi
[[ ${code} == 1 ]] || die "an unknown key exited ${code}, want 1: $(head -c 300 "${work}/unknown.log")"
grep -qF "unknown key (environment variable ${UNKNOWN_KEY})" "${work}/unknown.log" ||
  die "an unknown key exited 1 for another reason: $(head -c 300 "${work}/unknown.log")"
pass "a config problem (an unknown key) exits 1"

# --- full: helpers for a running controller --------------------------------------------------------------

# start_controller <name> <image> [docker run options...]: starts a controller in auth mode none with
# the bootstrap token, published on a free loopback port, and prints that port.
start_controller() {
  local name="$1" controller_image="$2"
  shift 2
  docker run -d --name "${prefix}-${name}" -p 127.0.0.1::8080 \
    -e RUNHOLD_AUTH__MODE=none -e "RUNHOLD_AUTH__BOOTSTRAP_TOKEN=${TOKEN}" \
    "$@" "${controller_image}" >/dev/null
  port_of "${name}"
}

port_of() {
  local mapping
  mapping="$(docker port "${prefix}-$1" 8080/tcp)"
  mapping="${mapping%%$'\n'*}"
  printf '%s' "${mapping##*:}"
}

running() {
  [[ $(docker container inspect -f '{{.State.Running}}' "${prefix}-$1" 2>/dev/null) == true ]]
}

# await_get <name> <port> <path> <out>: waits for a success answer and writes its body to <out>;
# dies when the container stops first or nothing answers in time.
await_get() {
  local name="$1" port="$2" path="$3" out="$4" deadline=$((SECONDS + TIMEOUT_S))
  while ((SECONDS < deadline)); do
    if curl -fsS --max-time 5 -o "${out}" "http://127.0.0.1:${port}${path}" 2>/dev/null; then
      return 0
    fi
    if ! running "${name}"; then
      docker logs "${prefix}-${name}" >&2 || true
      die "${name} stopped before ${path} answered"
    fi
    sleep 1
  done
  docker logs "${prefix}-${name}" >&2 || true
  die "${path} of ${name} did not answer within ${TIMEOUT_S} s"
}

# api <port> <method> <path> [curl options...]
api() {
  local port="$1" method="$2" path="$3"
  shift 3
  curl -fsS --max-time 60 -X "${method}" -H 'X-Runhold-CSRF: 1' "$@" "http://127.0.0.1:${port}${path}"
}

# stop_cleanly <name>: docker stop sends SIGTERM; the process must exit 0 within the grace period.
stop_cleanly() {
  local name="$1" code
  docker stop -t 20 "${prefix}-${name}" >/dev/null
  code="$(docker container inspect -f '{{.State.ExitCode}}' "${prefix}-${name}")"
  [[ ${code} == 0 ]] || die "${name}: docker stop (SIGTERM) exited ${code}, want 0"
  pass "${name}: docker stop (SIGTERM) exits 0"
}

# data_files <name>: the paths under the container's /data, one per line.
data_files() {
  docker cp "${prefix}-$1:/data/." - | tar -tf - | sed 's|^\./||; s|/$||' | grep -v '^\.\{0,1\}$' || true
}

# --- full: the controller --------------------------------------------------------------------------------

check_controller() {
  local port assets asset count=0 uids uid before after secure deadline reported
  # The posture the image is built for: it needs no capability and writes only to its volume.
  docker volume create "${prefix}-data" >/dev/null
  port="$(start_controller hardened "${image}" -v "${prefix}-data:/data" \
    --read-only --security-opt no-new-privileges:true --cap-drop ALL)"
  await_get hardened "${port}" /healthz "${work}/healthz"
  await_get hardened "${port}" /readyz "${work}/readyz"
  pass "a hardened run (read-only root, no-new-privileges, every capability dropped) on a fresh volume answers /healthz and /readyz"

  # The stamp the running controller reports is a second source, beside --version.
  reported="$(api "${port}" GET /api/controller/status | jq -r .version)" ||
    die "GET /api/controller/status failed"
  [[ ${reported} == "${want_version}" ]] ||
    die "the running controller reports the version '${reported}', want '${want_version}'"
  pass "the running controller reports the stamped version ${reported}"

  await_get hardened "${port}" / "${work}/index.html"
  grep -qF "${SPA_MOUNT}" "${work}/index.html" ||
    die "GET / does not serve the SPA: $(head -c 300 "${work}/index.html")"
  assets="$(grep -oE '(src|href)="[^"]*\.(js|css)"' "${work}/index.html" | sed -E 's/^[a-z]+="(.*)"$/\1/' | sort -u)" || true
  [[ -n ${assets} ]] || die "the index page links no script or stylesheet"
  while read -r asset; do
    [[ ${asset} == /* ]] || asset="/${asset#./}"
    curl -fsS --max-time 10 -o "${work}/asset" "http://127.0.0.1:${port}${asset}" ||
      die "GET ${asset}, which the index page links, failed"
    [[ -s ${work}/asset ]] || die "GET ${asset} served an empty body"
    count=$((count + 1))
  done <<<"${assets}"
  pass "the SPA: the index page and the ${count} scripts and stylesheets it links"

  # docker top reports host-side IDs: under userns-remap the container's 65532 is another host ID, so
  # there only non-root is asserted, as test/image does.
  uids="$(docker top "${prefix}-hardened" -o pid,uid | awk 'NR > 1 { print $2 }' | sort -u)"
  [[ -n ${uids} ]] || die "docker top reported no process"
  secure="$(docker info -f '{{json .SecurityOptions}}')"
  for uid in ${uids}; do
    if [[ ${secure} == *userns* ]]; then
      [[ ${uid} != 0 ]] || die "a controller process runs as root"
    else
      [[ ${uid} == 65532 ]] || die "a controller process runs as uid ${uid}, want 65532"
    fi
  done
  pass "the process runs as uid ${uids//$'\n'/ }"

  # The database is where the image's RUNHOLD_DB__PATH says, in WAL mode, and a run recorded in it
  # outlives the container: a new container on the same volume reads it back.
  api "${port}" POST /api/jobs/digest-refresh/run >/dev/null ||
    die "POST /api/jobs/digest-refresh/run failed"
  before='[]'
  deadline=$((SECONDS + TIMEOUT_S))
  while ((SECONDS < deadline)); do
    before="$(api "${port}" GET '/api/audit?action=job.run' | jq -c '[.events[].runId]')" || before='[]'
    [[ ${before} != '[]' ]] && break
    sleep 1
  done
  [[ ${before} != '[]' ]] || die "the maintenance run was not recorded within ${TIMEOUT_S} s"
  data_files hardened >"${work}/data-files"
  grep -qx 'runhold.db' "${work}/data-files" || die "no /data/runhold.db: $(tr '\n' ' ' <"${work}/data-files")"
  grep -qx 'runhold.db-wal' "${work}/data-files" || die "no /data/runhold.db-wal: $(tr '\n' ' ' <"${work}/data-files")"
  stop_cleanly hardened
  docker rm -f "${prefix}-hardened" >/dev/null
  port="$(start_controller again "${image}" -v "${prefix}-data:/data")"
  await_get again "${port}" /healthz "${work}/healthz"
  after="$(api "${port}" GET '/api/audit?action=job.run' | jq -c '[.events[].runId]')"
  [[ ${after} == "${before}" ]] || die "the database did not outlive its container: before ${before}, after ${after}"
  pass "the database on a fresh volume outlives its container (job.run ${before})"

  # An explicit path is honoured, and nothing is written at the image's default.
  docker volume create "${prefix}-path" >/dev/null
  port="$(start_controller path "${image}" -v "${prefix}-path:/data" -e RUNHOLD_DB__PATH=/data/instance-b.db)"
  await_get path "${port}" /healthz "${work}/healthz"
  data_files path >"${work}/path-files"
  grep -qx 'instance-b.db' "${work}/path-files" ||
    die "no database at the explicit RUNHOLD_DB__PATH: $(tr '\n' ' ' <"${work}/path-files")"
  if grep -qx 'runhold.db' "${work}/path-files"; then
    die "a database was created at the image's default path despite RUNHOLD_DB__PATH"
  fi
  pass "an explicit RUNHOLD_DB__PATH is honoured (/data/instance-b.db, none at the default)"
}

# --- full: the controller's identity, zoneinfo and trust roots -------------------------------------

# testenv's identity check, in identity-only mode: each binary must refuse -help with its own role's
# answer, byte for byte, so a stale or swapped binary cannot pass for the controller or the agent.
check_identity() {
  if ! (cd "${repo_root}" && env RUNHOLD_TEST_IDENTITY_ONLY=true \
    RUNHOLD_TEST_CONTROLLER_BINARY="${extracted}" RUNHOLD_TEST_AGENT_BINARY="${agent_binary}" \
    cargo test --locked -q -p testenv --features integration --test integration) \
    >"${work}/identity.log" 2>&1; then
    die "identity: testenv refuses the image's binary or the agent ${agent_binary}: $(grep -m1 'identity: ' "${work}/identity.log" || tail -n 3 "${work}/identity.log")"
  fi
  pass "identity: the image's binary is the Rust controller and ${agent_binary} the Rust agent (testenv)"
}

# next_three <zone> <epoch>: the UTC instant of the first 03:00 wall time in <zone> after <epoch>.
next_three() {
  local zone="$1" now="$2" offset day candidate
  for offset in 0 1 2; do
    day="$(TZ="${zone}" date -d "@$((now + offset * 86400))" +%F)"
    candidate="$(TZ="${zone}" date -d "${day} 03:00" +%s)"
    if ((candidate > now)); then
      date -u -d "@${candidate}" +%Y-%m-%dT%H:%M:%SZ
      return
    fi
  done
}

# The digest refresh job, scheduled at 03:00 daily in maintenance.timezone, must next fire at the
# zone's 03:00 as a UTC instant: the zone is read from the image's own zoneinfo, and a missing zone
# is refused at startup (finding 104).
check_zoneinfo() {
  local zone name port before after next deadline
  for zone in Europe/Berlin UTC; do
    name="zone-${zone//\//-}"
    before="$(next_three "${zone}" "$(date +%s)")"
    port="$(start_controller "${name}" "${image}" -e "RUNHOLD_MAINTENANCE__TIMEZONE=${zone}" \
      -e RUNHOLD_MAINTENANCE__DIGEST_REFRESH__ENABLED=true \
      -e 'RUNHOLD_MAINTENANCE__DIGEST_REFRESH__SCHEDULE=0 3 * * *')"
    deadline=$((SECONDS + TIMEOUT_S))
    until curl -fsS --max-time 5 -o /dev/null "http://127.0.0.1:${port}/healthz" 2>/dev/null; do
      running "${name}" ||
        die "zoneinfo: ${zone}: the controller refuses the zone: $(docker logs "${prefix}-${name}" 2>&1 | tail -n 3)"
      ((SECONDS < deadline)) || die "zoneinfo: ${zone}: /healthz did not answer within ${TIMEOUT_S} s"
      sleep 1
    done
    next="$(api "${port}" GET /api/jobs | jq -r '.items[] | select(.schedule == "0 3 * * *") | .nextRun')" ||
      die "zoneinfo: ${zone}: GET /api/jobs failed"
    after="$(next_three "${zone}" "$(date +%s)")"
    # The next fire can move on between the two reads when 03:00 passes during the check.
    [[ ${next} == "${before}" || ${next} == "${after}" ]] ||
      die "zoneinfo: ${zone}: a 0 3 * * * job's nextRun is '${next}', want ${before}"
    pass "zoneinfo: ${zone}: a 0 3 * * * job's nextRun is ${next}"
    docker rm -f "${prefix}-${name}" >/dev/null
  done
}

# The agent asset, on the host, collects the host's engine into a controller of the image, which
# then looks TRUST_IMAGE up with its own root store: the lookup must succeed, with the digest the
# host resolves for the tag (the index digest of a multi-platform tag, finding 209).
check_trust_roots() {
  local port ref="" deadline attempt expected row="" state got
  if ! docker image inspect "${TRUST_IMAGE}" >/dev/null 2>&1; then
    docker pull -q "${TRUST_IMAGE}" >/dev/null
    pulled+=("${TRUST_IMAGE}")
  fi
  docker run -d --name "${prefix}-trust-fixture" "${TRUST_IMAGE}" sleep 3600 >/dev/null
  port="$(start_controller trust "${image}")"
  await_get trust "${port}" /healthz "${work}/healthz"
  mkdir "${work}/agent"
  env -i PATH="${PATH}" HOME="${work}" RUNHOLD_LOG__LEVEL=info \
    RUNHOLD_CONTROLLER__URL="ws://127.0.0.1:${port}" RUNHOLD_CONTROLLER__BOOTSTRAP_TOKEN="${TOKEN}" \
    RUNHOLD_DATA_DIR="${work}/agent" "${agent_binary}" >"${work}/agent.log" 2>&1 &
  agent_pid=$!
  deadline=$((SECONDS + COLLECT_TIMEOUT_S))
  while ((SECONDS < deadline)); do
    ref="$(api "${port}" GET '/api/images?limit=500' 2>/dev/null |
      jq -r --arg repo "${TRUST_IMAGE%:*}" \
        '(.items // [])[] | select((.registry + "/" + .repository) == $repo or .repository == $repo) | .imageRef' |
      head -n1)" || ref=""
    [[ -n ${ref} ]] && break
    sleep 2
  done
  [[ -n ${ref} ]] ||
    die "trust roots: the agent did not report ${TRUST_IMAGE} within ${COLLECT_TIMEOUT_S} s: $(tail -n 3 "${work}/agent.log")"
  # Once more when the tag moved between the host's resolution and the controller's.
  for attempt in 1 2; do
    expected="$(docker buildx imagetools inspect "${TRUST_IMAGE}" --format '{{json .Manifest.Digest}}' | jq -r .)"
    # A refused lookup is read from the row below, which records why.
    api "${port}" POST /api/images/check -H 'Content-Type: application/json' \
      -d "$(jq -cn --arg ref "${ref}" '{ref: $ref}')" >"${work}/check.json" 2>&1 || true
    row="$(api "${port}" GET '/api/images?limit=500' | jq -c --arg ref "${ref}" '.items[] | select(.imageRef == $ref)')"
    got="$(jq -r '.indexDigest // .remoteDigest // ""' <<<"${row}")"
    [[ ${got} == "${expected}" ]] && break
    ((attempt == 2)) || echo "image-test: trust roots: the controller saw '${got}', the host ${expected}; checking again" >&2
  done
  state="$(jq -r '.updateState // ""' <<<"${row}")"
  case "${state}" in
    current | update-available | major-available | pinned | semver-pinned | monitor) ;;
    *) die "trust roots: ${ref} did not look up through the image's own roots: ${row}" ;;
  esac
  [[ ${got} == "${expected}" && $(jq -r '.failureClass // ""' <<<"${row}") == "" ]] ||
    die "trust roots: ${ref} looked up as '${got}', the host resolved ${expected}: ${row}"
  pass "trust roots: ${ref} looked up through the image's own roots: ${state}, ${got}"
  kill "${agent_pid}" 2>/dev/null || true
  wait "${agent_pid}" 2>/dev/null || true
  agent_pid=""
}

# --- full: the agents --------------------------------------------------------------------------------------

# The Docker socket the host's docker CLI talks to, to mount into the agent.
host_socket() {
  local endpoint
  endpoint="$(docker context inspect -f '{{.Endpoints.docker.Host}}' 2>/dev/null || true)"
  if [[ ${endpoint} == unix://* ]]; then
    printf '%s' "${endpoint#unix://}"
  else
    printf '%s' /var/run/docker.sock
  fi
}

# await_agent <port> <jq filter> <what>: waits for an agent the filter selects in GET /api/agents and
# prints it.
await_agent() {
  local port="$1" filter="$2" what="$3" found="" deadline=$((SECONDS + TIMEOUT_S))
  while ((SECONDS < deadline)); do
    found="$(api "${port}" GET /api/agents | jq -c "[.[] | ${filter}] | first // empty")" || found=""
    if [[ -n ${found} ]]; then
      printf '%s' "${found}"
      return 0
    fi
    sleep 1
  done
  api "${port}" GET /api/agents >&2 || true
  die "no agent ${what} within ${TIMEOUT_S} s"
}

check_agent() {
  local controller_image="${IMAGE_TEST_CONTROLLER_IMAGE:-}" port degraded first online socket
  [[ -n ${controller_image} ]] ||
    die "the full tier of an agent image needs IMAGE_TEST_CONTROLLER_IMAGE, the prebuilt controller"
  docker network create "${prefix}-net" >/dev/null
  port="$(start_controller controller "${controller_image}" --network "${prefix}-net" \
    --network-alias controller)"
  await_get controller "${port}" /healthz "${work}/healthz"

  # Without the socket: the agent enrolls anyway and reports itself degraded, with the Docker error
  # as its lastError.
  docker run -d --name "${prefix}-nosocket" --hostname "${prefix}-nosocket" --network "${prefix}-net" \
    -e RUNHOLD_CONTROLLER__URL=ws://controller:8080 -e "RUNHOLD_CONTROLLER__BOOTSTRAP_TOKEN=${TOKEN}" \
    "${image}" >/dev/null
  degraded="$(await_agent "${port}" 'select(.status == "degraded" and ((.lastError // "") | length) > 0)' \
    "degraded with a Docker error")"
  first="$(jq -r .agentId <<<"${degraded}")"
  pass "without the socket the agent enrolls and is listed degraded ($(jq -r .lastError <<<"${degraded}" | head -c 120))"

  socket="$(host_socket)"
  docker run -d --name "${prefix}-socket" --hostname "${prefix}-socket" --network "${prefix}-net" \
    -v "${socket}:/var/run/docker.sock" \
    -e RUNHOLD_CONTROLLER__URL=ws://controller:8080 -e "RUNHOLD_CONTROLLER__BOOTSTRAP_TOKEN=${TOKEN}" \
    "${image}" >/dev/null
  online="$(await_agent "${port}" "select(.status == \"online\" and .agentId != \"${first}\")" \
    "online with the socket")"
  pass "with the socket the agent is listed online (engine $(jq -r .engineVersion <<<"${online}"))"

  stop_cleanly socket
  stop_cleanly nosocket
}

# pinned_ref <stage>: the image the agent-compose Dockerfile's FROM ... AS <stage> pins by digest.
pinned_ref() {
  local stage="$1" refs
  refs="$(awk -v stage="${stage}" '$1 == "FROM" && $(NF - 1) == "AS" && $NF == stage { print $(NF - 2) }' \
    "${AGENT_COMPOSE_DOCKERFILE}")"
  [[ -n ${refs} && ${refs} != *$'\n'* ]] || die "the agent-compose Dockerfile has no single ${stage} stage"
  [[ ${refs} == *@sha256:* ]] || die "the ${stage} stage's base ${refs} is not pinned by digest"
  printf '%s' "${refs}"
}

check_compose_tools() {
  local tool stage pinned_path image_path ref pin got version
  for tool in cli plugin; do
    if [[ ${tool} == cli ]]; then
      stage=docker-cli pinned_path=/usr/local/bin/docker image_path=usr/local/bin/docker
    else
      stage=compose-bin pinned_path=/docker-compose image_path=usr/local/lib/docker/cli-plugins/docker-compose
    fi
    ref="$(pinned_ref "${stage}")"
    # Pulled only when it is not local, and then removed on exit.
    if ! docker image inspect "${ref}" >/dev/null 2>&1; then
      docker pull -q --platform "${platform}" "${ref}" >/dev/null
      pulled+=("${ref}")
    fi
    # Never started: the command only satisfies docker create on an image without one.
    docker create --platform "${platform}" --name "${prefix}-pin-${tool}" "${ref}" /none >/dev/null
    docker cp "${prefix}-pin-${tool}:${pinned_path}" "${work}/pinned-${tool}" >/dev/null
    docker rm -f "${prefix}-pin-${tool}" >/dev/null
    tar -xf "${work}/rootfs.tar" -C "${work}/rootfs" "${image_path}" || die "the image has no /${image_path}"
    pin="$(sha256sum "${work}/pinned-${tool}")"
    got="$(sha256sum "${work}/rootfs/${image_path}")"
    [[ ${got%% *} == "${pin%% *}" ]] ||
      die "/${image_path} is sha256 ${got%% *}, the pinned ${ref}'s ${pinned_path} is ${pin%% *}"
    pass "/${image_path} is the pinned ${stage} binary (sha256 ${got%% *})"
  done
  version="$(docker run --rm --name "${prefix}-compose" --entrypoint /usr/local/bin/docker "${image}" compose version)" ||
    die "docker compose version failed in the image"
  ref="$(pinned_ref compose-bin)"
  ref="${ref%@*}"
  [[ ${version} == *"Docker Compose version ${ref##*:}"* ]] ||
    die "docker compose version prints '${version}', want the pinned ${ref##*:}"
  pass "docker compose version finds the plugin: ${version}"
}

case "${kind}" in
  controller)
    agent_binary="${IMAGE_TEST_AGENT_BINARY:-}"
    [[ -x ${agent_binary} ]] ||
      die "the full tier of the controller needs IMAGE_TEST_AGENT_BINARY, the host's agent asset, executable; got '${agent_binary}'"
    command -v cargo >/dev/null 2>&1 || die "cargo is required (the identity check)"
    check_identity
    check_controller
    check_zoneinfo
    check_trust_roots
    ;;
  agent)
    check_agent
    ;;
  agent-compose)
    check_compose_tools
    check_agent
    ;;
esac

echo "image-test: ${tier}: every check passed for ${image} (${platform})"
