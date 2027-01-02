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
# image-test-controls.sh: the negative controls of scripts/image-test.sh
# (docs/internal/history/rust-port.md, M6 phase 8 and M7's cleanup ledger row 3), on one prebuilt
# image of the host's platform that passes its tiers (make image-test-controls, after make
# image-build-test). Each control breaks one fact and requires the tier to fail with the check that
# fact belongs to, so a control cannot pass because an earlier check failed:
#
#   tampered   a release asset with one byte added fails smoke, at the binary's sha256;
#   revision   a commit the image was not built from fails smoke, at the revision label;
#   dynamic    the image with a dynamically linked binary of the host's machine in place of its own
#              (docker commit, and the same file as the asset) fails reduced, as not static;
#   foreign    a full tier on a foreign platform is refused before anything runs.
#
# And on the controller image alone, for the checks it alone has:
#
#   identity   the controller asset handed as the agent (IMAGE_TEST_AGENT_BINARY) fails full, at
#              testenv's identity check;
#   zoneinfo   the image with Asia/Tokyo's zone file in place of Europe/Berlin's fails full, at
#              Europe/Berlin's next fire;
#   trust      the image with a root store of one unrelated self-signed CA in place of its own fails
#              full, at the trust-roots lookup;
#   source     the image with one byte added to its binary fails the source build (--source-build,
#              make image-source-check's mode), at the build stage's sha256. It builds the
#              controller's build stage (IMAGE_TEST_CONTROLLER_DOCKERFILE).
#
# The full tier's guard in image.mk is held by meta/tests/image_tests.rs.
#
# Usage:
#   scripts/image-test-controls.sh --image IMAGE --platform os/arch --binary FILE \
#     [--expect-version "VERSION COMMIT DATE"]
#
# The arguments are image-test.sh's, for the image as built. Without --expect-version the stamps
# are read from the image's own version, revision and created labels: the controls prove that
# each check fails on its own fault, not that the image carries this make run's stamps, which
# make image-build-test has already checked and which a later make run would take from a new
# clock (BUILD_DATE). The controller's controls read
# image-test.sh's IMAGE_TEST_AGENT_BINARY and IMAGE_TEST_CONTROLLER_DOCKERFILE from the
# environment. The committed images are removed on exit. Needs docker, readelf and openssl.

set -euo pipefail
export LC_ALL=C

script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
readonly IMAGE_TEST="${script_dir}/image-test.sh"

usage() {
  sed -n '/^# Usage:/,/^# The arguments/p' "${BASH_SOURCE[0]}" | sed '$d' | sed 's/^# \{0,1\}//' >&2
  exit 2
}

die() {
  echo "image-test-controls: FAIL: $*" >&2
  exit 1
}

image="" platform="" binary="" expect_version=""
while [[ $# -gt 0 ]]; do
  case "$1" in
    --image) image="${2:-}" ;;
    --platform) platform="${2:-}" ;;
    --binary) binary="${2:-}" ;;
    --expect-version) expect_version="${2:-}" ;;
    *) usage ;;
  esac
  shift 2 || usage
done
[[ -n ${image} && -n ${platform} && -n ${binary} ]] || usage
if [[ -z ${expect_version} ]]; then
  expect_version="$(docker image inspect --format \
    '{{ index .Config.Labels "org.opencontainers.image.version" }} {{ index .Config.Labels "org.opencontainers.image.revision" }} {{ index .Config.Labels "org.opencontainers.image.created" }}' \
    "${image}")" || die "cannot read the stamps of ${image}"
fi
read -r version commit date <<<"${expect_version}"
[[ -n ${date:-} ]] || die "--expect-version takes \"VERSION COMMIT DATE\", got '${expect_version}'"

host_platform="linux/$(uname -m | sed 's/^x86_64$/amd64/; s/^aarch64$/arm64/')"
[[ ${platform} == "${host_platform}" ]] ||
  die "the controls run on the host's platform (${host_platform}), not ${platform}"

# The repository keeps the image's own name in a committed image, so image-test.sh reads the same
# IMAGES row.
repository="${image%@*}"
[[ ${repository##*/} == *:* ]] && repository="${repository%:*}"

work="$(mktemp -d)"
committed=()
committed_ref=""
cleanup() {
  local -a ids
  mapfile -t ids < <(docker ps -aq --filter "name=^rhimgctl-$$-")
  if ((${#ids[@]} > 0)); then
    docker rm -f -v "${ids[@]}" >/dev/null 2>&1 || true
  fi
  if ((${#committed[@]} > 0)); then
    docker image rm "${committed[@]}" >/dev/null 2>&1 || true
  fi
  rm -rf "${work}"
}
trap cleanup EXIT

# control <name> <wanted message> <image-test.sh arguments...>: the tier must fail (exit 1) with the
# wanted message, and with no other failure before it.
control() {
  local name="$1" wanted="$2" code=0
  shift 2
  "${IMAGE_TEST}" "$@" >"${work}/${name}.out" 2>"${work}/${name}.err" || code=$?
  if [[ ${code} != 1 ]]; then
    cat "${work}/${name}.out" "${work}/${name}.err" >&2
    die "${name}: image-test.sh exited ${code}, want 1"
  fi
  if ! grep -q "^image-test: FAIL: .*${wanted}" "${work}/${name}.err"; then
    cat "${work}/${name}.err" >&2
    die "${name}: image-test.sh failed, but not with '${wanted}'"
  fi
  echo "image-test-controls: ok: ${name}: $(grep '^image-test: FAIL: ' "${work}/${name}.err")"
}

# commit_with <name> <file> <path>: the image with <file> at <path> and nothing else changed,
# committed as a tag of the image's own repository, left in committed_ref. Called in the shell
# itself, not in a command substitution, whose subshell would lose the tag from the cleanup list.
commit_with() {
  local name="$1" source="$2" path="$3" tag
  tag="${repository}:controls-${name}-$$"
  docker create --name "rhimgctl-$$-${name}" "${image}" >/dev/null
  docker cp "${source}" "rhimgctl-$$-${name}:${path}"
  docker commit "rhimgctl-$$-${name}" "${tag}" >/dev/null
  committed+=("${tag}")
  committed_ref="${tag}"
}

entrypoint="$(docker image inspect -f '{{index .Config.Entrypoint 0}}' "${image}")"

cp "${binary}" "${work}/tampered"
printf '\0' >>"${work}/tampered"
control tampered "is sha256 .*, the release asset ${work}/tampered is " \
  --tier smoke --image "${image}" --platform "${platform}" --binary "${work}/tampered" \
  --expect-version "${expect_version}"

control revision "the label org.opencontainers.image.revision is '${commit}', want '0000000000ff'" \
  --tier smoke --image "${image}" --platform "${platform}" --binary "${binary}" \
  --expect-version "${version} 0000000000ff ${date}"

# A dynamically linked executable of the host's machine: the host's own true(1).
dynamic_source="$(readlink -f "$(type -P true)")"
grep -q INTERP < <(readelf -lW "${dynamic_source}") ||
  die "the host's ${dynamic_source} is static; the dynamic control needs a dynamically linked binary"
cp "${dynamic_source}" "${work}/dynamic"
chmod 0755 "${work}/dynamic"
commit_with dynamic "${work}/dynamic" "${entrypoint}"
dynamic="${committed_ref}"
control dynamic "has a program interpreter: it is not static" \
  --tier reduced --image "${dynamic}" --platform "${platform}" --binary "${work}/dynamic" \
  --expect-version "${expect_version}"

case "${host_platform}" in
  linux/amd64) foreign=linux/arm64 ;;
  *) foreign=linux/amd64 ;;
esac
control foreign "the full tier runs on the host's platform (${host_platform}), not ${foreign}" \
  --tier full --image "${image}" --platform "${foreign}" --binary "${binary}" \
  --expect-version "${expect_version}"

if [[ ${repository##*/} != *controller ]]; then
  echo "image-test-controls: every control failed as it must for ${image}"
  exit 0
fi

# --- the controller's own checks ---------------------------------------------------------------------

[[ -x ${IMAGE_TEST_AGENT_BINARY:-} ]] ||
  die "the controller's controls need IMAGE_TEST_AGENT_BINARY, the host's agent asset"
[[ -f ${IMAGE_TEST_CONTROLLER_DOCKERFILE:-} ]] ||
  die "the controller's controls need IMAGE_TEST_CONTROLLER_DOCKERFILE, the controller's Dockerfile"

# The controller asset stands in for the agent: a Rust binary of another role.
IMAGE_TEST_AGENT_BINARY="${binary}" control identity "identity: testenv refuses " \
  --tier full --image "${image}" --platform "${platform}" --binary "${binary}" \
  --expect-version "${expect_version}"

# Another zone's rules under Europe/Berlin's name: the zone still loads, and fires at the wrong hour.
zone_source=/usr/share/zoneinfo/Asia/Tokyo
[[ -f ${zone_source} ]] || die "the zoneinfo control needs the host's ${zone_source}"
commit_with zoneinfo "${zone_source}" /usr/share/zoneinfo/Europe/Berlin
zoneinfo="${committed_ref}"
control zoneinfo "zoneinfo: Europe/Berlin: a 0 3 \\* \\* \\* job's nextRun is " \
  --tier full --image "${zoneinfo}" --platform "${platform}" --binary "${binary}" \
  --expect-version "${expect_version}"

# A well-formed root store that trusts nothing a public registry presents.
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes -days 1 \
  -subj /CN=runhold-image-test-control -keyout "${work}/control.key" -out "${work}/roots.crt" \
  >/dev/null 2>&1 || die "openssl could not make the trust control's CA"
chmod 0644 "${work}/roots.crt"
commit_with trust "${work}/roots.crt" /etc/ssl/certs/ca-certificates.crt
trust="${committed_ref}"
control trust "trust roots: .* did not look up through the image's own roots" \
  --tier full --image "${trust}" --platform "${platform}" --binary "${binary}" \
  --expect-version "${expect_version}"

cp "${binary}" "${work}/source-tampered"
printf '\0' >>"${work}/source-tampered"
chmod 0755 "${work}/source-tampered"
commit_with source "${work}/source-tampered" "${entrypoint}"
source_tampered="${committed_ref}"
control source "is sha256 .*, the build stage's out/controller is " \
  --tier smoke --source-build "${IMAGE_TEST_CONTROLLER_DOCKERFILE}" --image "${source_tampered}" \
  --platform "${platform}" --expect-version "${expect_version}"

echo "image-test-controls: every control failed as it must for ${image}"
