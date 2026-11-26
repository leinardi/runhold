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
# image-test-controls.sh: the negative controls of scripts/image-test.sh (docs/rust-port.md, M6
# phase 8), on one prebuilt image of the host's platform that passes its tiers (make
# image-test-controls, after make image-build-test). Each control breaks one fact and requires the
# tier to fail with the check that fact belongs to, so a control cannot pass because an earlier
# check failed:
#
#   tampered   a release asset with one byte added fails smoke, at the binary's sha256;
#   revision   a commit the image was not built from fails smoke, at the revision label;
#   dynamic    the image with a dynamically linked binary of the host's machine in place of its own
#              (docker commit, and the same file as the asset) fails reduced, as not static;
#   foreign    a full tier on a foreign platform is refused before anything runs.
#
# The full tier's guard in image.mk is held by meta/tests/release_images.rs.
#
# Usage:
#   scripts/image-test-controls.sh --image IMAGE --platform os/arch --binary FILE \
#     --expect-version "VERSION COMMIT DATE"
#
# The arguments are image-test.sh's, for the image as built. The committed image is removed on exit.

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
[[ -n ${image} && -n ${platform} && -n ${binary} && -n ${expect_version} ]] || usage
read -r version commit date <<<"${expect_version}"
[[ -n ${date:-} ]] || die "--expect-version takes \"VERSION COMMIT DATE\", got '${expect_version}'"

host_platform="linux/$(uname -m | sed 's/^x86_64$/amd64/; s/^aarch64$/arm64/')"
[[ ${platform} == "${host_platform}" ]] ||
  die "the controls run on the host's platform (${host_platform}), not ${platform}"

work="$(mktemp -d)"
committed=""
cleanup() {
  docker rm -f "rhimgctl-$$-dynamic" >/dev/null 2>&1 || true
  if [[ -n ${committed} ]]; then
    docker image rm "${committed}" >/dev/null 2>&1 || true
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
readelf -lW "${dynamic_source}" | grep -q INTERP ||
  die "the host's ${dynamic_source} is static; the dynamic control needs a dynamically linked binary"
entrypoint="$(docker image inspect -f '{{index .Config.Entrypoint 0}}' "${image}")"
cp "${dynamic_source}" "${work}/dynamic"
chmod 0755 "${work}/dynamic"
docker create --name "rhimgctl-$$-dynamic" "${image}" >/dev/null
docker cp "${work}/dynamic" "rhimgctl-$$-dynamic:${entrypoint}"
# The repository keeps the image's own name, so image-test.sh reads the same IMAGES row.
committed="${image%@*}"
[[ ${committed##*/} == *:* ]] && committed="${committed%:*}"
committed="${committed}:controls-dynamic-$$"
docker commit "rhimgctl-$$-dynamic" "${committed}" >/dev/null
control dynamic "has a program interpreter: it is not static" \
  --tier reduced --image "${committed}" --platform "${platform}" --binary "${work}/dynamic" \
  --expect-version "${expect_version}"

case "${host_platform}" in
  linux/amd64) foreign=linux/arm64 ;;
  *) foreign=linux/amd64 ;;
esac
control foreign "the full tier runs on the host's platform (${host_platform}), not ${foreign}" \
  --tier full --image "${image}" --platform "${foreign}" --binary "${binary}" \
  --expect-version "${expect_version}"

echo "image-test-controls: every control failed as it must for ${image}"
