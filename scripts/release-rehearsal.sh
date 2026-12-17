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
# release-rehearsal.sh: rehearses the release's image packaging (scripts/release-images.sh, the
# steps release.yaml runs) between local registries, without GitHub
# (docs/internal/history/rust-port.md, M6 decision 8). make release-rehearsal builds the release
# assets with the rehearsal's stamps first.
#
# Every registry is registry:3.1.2, pinned by digest: a source registry, which a fresh runner
# loses, and destinations standing in for GHCR. A marker directory stands in for the Git remote's
# tags, and a throwaway cosign key, made here and deleted on exit, signs without a transparency
# log. It runs:
#
#   1. fresh-runner recovery: a fresh run publishes the controller fully (copied, signed,
#      version-tagged) and stops before the agents; a fresh runner (a new source registry, a new
#      Buildx builder without cache, a new ledger) decides "Recovery, publish", reuses the
#      controller by digest after verifying its signature, without building, copying, signing or
#      tagging it again, and publishes both agents; a third run decides "Recovery, reuse";
#   2. an interrupted copy: a run stops after an untagged copy, before signing; the recovery
#      rebuilds that image and publishes the new digest, and the orphan stays untagged and
#      unsigned;
#   3. the stop rows: a :<version> without the Git tag, a tag on another commit, and a
#      :<version> without a valid signature (none, or another key's) each stop with nothing
#      pushed and no tag touched;
#   4. the order: every step run before the one it needs is refused, with nothing pushed.
#
# Each step is logged passed, or unverified when a rehearsal cannot prove it; nothing unverified
# is ever logged passed.
#
# Usage: scripts/release-rehearsal.sh   (the environment: REHEARSAL_VERSION, REHEARSAL_COMMIT,
#        REHEARSAL_DATE, the stamps of the dist/ assets; REHEARSAL_PORT, the first of four local
#        ports, 5170 by default)

set -euo pipefail
export LC_ALL=C

readonly REGISTRY_IMAGE=registry:3.1.2@sha256:c87f33837722a100572e95d7dc4bf539fc42cf68202b13c3bc03c0ff54c3a649
readonly SKOPEO_IMAGE=quay.io/skopeo/stable:v1.22.3-immutable@sha256:c0ee1f4edca5c01cb8d5611124f92f3cc47196ecab68aee5d0f90834e00574d5
readonly ACCEPT='application/vnd.oci.image.index.v1+json,application/vnd.docker.distribution.manifest.list.v2+json,application/vnd.oci.image.manifest.v1+json,application/vnd.docker.distribution.manifest.v2+json'

repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
script="${repo_root}/scripts/release-images.sh"

version="${REHEARSAL_VERSION:?REHEARSAL_VERSION is the stamped version of the dist assets}"
commit="${REHEARSAL_COMMIT:?REHEARSAL_COMMIT is the stamped commit}"
date="${REHEARSAL_DATE:?REHEARSAL_DATE is the stamped date}"
port="${REHEARSAL_PORT:-5170}"
readonly SRC_PORT="${port}" DST1_PORT="$((port + 1))" DST2_PORT="$((port + 2))" DST3_PORT="$((port + 3))"
run_id="rehearsal-$$"

for tool in docker cosign curl jq sha256sum; do
  command -v "${tool}" >/dev/null 2>&1 || {
    echo "rehearsal: ${tool} is required" >&2
    exit 1
  }
done

work="$(mktemp -d)"
containers=()
builders=()
pulled=()
results=()

remember_pull() {
  if ! docker image inspect "$1" >/dev/null 2>&1; then
    pulled+=("$1")
  fi
}
remember_pull "${REGISTRY_IMAGE}"
remember_pull "${SKOPEO_IMAGE}"
# The docker-container driver's BuildKit image, as buildx pulls it.
remember_pull moby/buildkit:buildx-stable-1

cleanup() {
  local status=$?
  set +e
  for name in "${containers[@]}"; do
    docker rm -f -v "${name}" >/dev/null 2>&1
  done
  for name in "${builders[@]}"; do
    docker buildx rm "${name}" >/dev/null 2>&1
  done
  docker image ls --format '{{.Repository}}:{{.Tag}}' | grep '^runhold-release-smoke/' |
    xargs -r docker image rm >/dev/null 2>&1
  for image in "${pulled[@]}"; do
    docker image rm "${image}" >/dev/null 2>&1
  done
  rm -rf -- "${work}"
  exit "${status}"
}
trap cleanup EXIT

record() {
  results+=("$1: $2")
  echo "rehearsal: $1: $2"
}

fail() {
  record "$1" FAILED
  echo "rehearsal: FAIL: $2" >&2
  exit 1
}

# --- Registries, builders and runners -----------------------------------------------------------

start_registry() {
  local name="${run_id}-$1" port="$2"
  docker rm -f -v "${name}" >/dev/null 2>&1 || true
  docker run -d --name "${name}" -p "127.0.0.1:${port}:5000" "${REGISTRY_IMAGE}" >/dev/null
  containers+=("${name}")
  for _ in $(seq 1 30); do
    if curl -fsS -o /dev/null "http://localhost:${port}/v2/"; then
      return 0
    fi
    sleep 1
  done
  fail "registry $1" "the registry on port ${port} did not come up"
}

# A new builder, with no cache, as BUILDX_BUILDER.
new_builder() {
  local name="${run_id}-$1"
  docker buildx create --name "${name}" --driver docker-container --driver-opt network=host \
    --bootstrap >/dev/null
  builders+=("${name}")
  BUILDX_BUILDER="${name}"
  export BUILDX_BUILDER
}

drop_builder() {
  docker buildx rm "$1" >/dev/null
}

# The digest a registry serves for repo:tag, or nothing.
served() {
  local port="$1" repo="$2" ref="$3" headers
  headers="$(curl -fsS -I -H "Accept: ${ACCEPT}" "http://localhost:${port}/v2/${repo}/manifests/${ref}" 2>/dev/null)" || return 0
  awk -F': ' 'tolower($1) == "docker-content-digest" { gsub(/\r/, "", $2); print $2 }' <<<"${headers}"
}

tags_of() {
  curl -fsS "http://localhost:$1/v2/$2/tags/list" 2>/dev/null | jq -r '.tags // [] | .[]' | sort
}

# Every repository, tag and digest a registry holds, for before-and-after comparisons.
snapshot() {
  local port="$1" repo tag
  for repo in $(curl -fsS "http://localhost:${port}/v2/_catalog" | jq -r '.repositories[]' | sort); do
    for tag in $(tags_of "${port}" "${repo}"); do
      echo "${repo}:${tag} $(served "${port}" "${repo}" "${tag}")"
    done
  done
}

sig_tag() {
  echo "sha256-${1#sha256:}.sig"
}

# runner NAME DEST_PORT MARKER: a fresh runner's environment: its own ledger and a new builder.
runner() {
  export RELEASE_STATE_DIR="${work}/state-$1"
  export RELEASE_DEST_PREFIX="localhost:$2/runhold-"
  export RELEASE_GIT_REMOTE="marker:$3"
  new_builder "$1"
  echo "rehearsal: --- runner $1: destination localhost:$2, builder ${BUILDX_BUILDER} ---"
}

end_runner() {
  echo "rehearsal: ledger of runner $1:"
  "${script}" report | sed 's/^/  /'
  drop_builder "${BUILDX_BUILDER}"
}

# A fresh runner has none of the last one's source registry.
wipe_source() {
  start_registry src "${SRC_PORT}"
}

step() {
  "${script}" "$@"
}

# expect_exit CODE LABEL STEP...: the step must exit CODE, and the destination must not change.
expect_exit() {
  local want="$1" label="$2" port before after status=0
  shift 2
  port="${RELEASE_DEST_PREFIX#localhost:}"
  port="${port%%/*}"
  before="$(snapshot "${port}")"
  "${script}" "$@" || status=$?
  after="$(snapshot "${port}")"
  [[ ${status} -eq ${want} ]] || fail "${label}" "release-images.sh $* exited ${status}, want ${want}"
  [[ ${before} == "${after}" ]] || fail "${label}" "release-images.sh $* changed the destination"
  record "${label}" "passed (exit ${status}, the destination unchanged)"
}

mode_is() {
  [[ "$(cat "${RELEASE_STATE_DIR}/mode")" == "$1" ]] || fail "mode $1" "the mode is $(cat "${RELEASE_STATE_DIR}/mode"), want $1"
}

plan_state() {
  awk -F'\t' -v i="$1" '$1 == i { print $2 }' "${RELEASE_STATE_DIR}/plan.tsv"
}

built_digest() {
  awk -F'\t' -v i="$1" '$1 == i { print $2 }' "${RELEASE_STATE_DIR}/built.tsv" 2>/dev/null || true
}

# --- Setup --------------------------------------------------------------------------------------

export RELEASE_VERSION="${version}" RELEASE_COMMIT="${commit}" RELEASE_DATE="${date}"
export RELEASE_SOURCE_PREFIX="localhost:${SRC_PORT}/runhold-"
export RELEASE_DEST_TLS=false RELEASE_SIGNING=key RELEASE_ATTESTATIONS=unverified
export RELEASE_SCAN=optional COSIGN_PASSWORD=""
(cd "${work}" && cosign generate-key-pair >/dev/null 2>&1)
mkdir -p "${work}/other"
(cd "${work}/other" && cosign generate-key-pair >/dev/null 2>&1)
export RELEASE_COSIGN_KEY="${work}/cosign.key" RELEASE_COSIGN_PUB="${work}/cosign.pub"
record "throwaway cosign keys" "made in ${work}, deleted on exit"
if command -v trivy >/dev/null 2>&1; then
  record "the scan gate" "runs (Trivy $(trivy --version 2>/dev/null | sed -n 's/^Version: //p' | head -n1), the installed release, not necessarily the latest)"
else
  record "the scan gate" "unverified (trivy is not installed)"
fi
start_registry dst1 "${DST1_PORT}"
start_registry dst2 "${DST2_PORT}"
start_registry dst3 "${DST3_PORT}"

# --- 1. Fresh-runner recovery -------------------------------------------------------------------

wipe_source
runner r1 "${DST1_PORT}" "${work}/remote1"
expect_exit 3 "order: copy before mode is refused" copy controller
step mode
mode_is fresh
record "r1 mode" "passed (fresh)"
step match
expect_exit 3 "order: scan before build is refused" scan
expect_exit 3 "order: git-tag before build and scan is refused" git-tag
step build
record "r1 build: three indexes, two platforms, SBOM and mode=max provenance, by digest" passed
expect_exit 3 "order: copy before scan is refused" copy controller
expect_exit 3 "order: tag before sign is refused" tag controller
step scan
record "r1 smoke and scan of every platform digest" passed
expect_exit 3 "order: copy before git-tag is refused" copy controller
expect_exit 3 "order: attest-sign before copy and verify is refused" attest-sign controller
[[ ! -e "${work}/remote1/tags/${version}" ]] || fail "git tag order" "the Git tag marker exists before git-tag"
step git-tag
[[ "$(cat "${work}/remote1/tags/${version}")" == "$(git -C "${repo_root}" rev-parse HEAD)" ]] ||
  fail "git tag" "the marker does not hold HEAD"
record "r1 git-tag (the marker stands in for the pushed tag), after every scan" passed
step copy controller
expect_exit 3 "order: attest-sign before verify is refused" attest-sign controller
step verify controller
expect_exit 3 "order: tag before attest-sign is refused" tag controller
step attest-sign controller
step tag controller
controller_digest="$(built_digest controller)"
[[ "$(served "${DST1_PORT}" runhold-controller "${version}")" == "${controller_digest}" ]] ||
  fail "r1 controller" "runhold-controller:${version} is not the built digest"
for image in agent agent-compose; do
  [[ -z "$(served "${DST1_PORT}" "runhold-${image}" "${version}")" ]] ||
    fail "r1 stop" "runhold-${image}:${version} exists after the run stopped"
done
controller_sig="$(served "${DST1_PORT}" runhold-controller "$(sig_tag "${controller_digest}")")"
[[ -n ${controller_sig} ]] || fail "r1 controller" "the controller carries no signature"
record "r1 controller copied, verified, signed and version-tagged; the run stops before the agents" passed
end_runner r1

wipe_source
runner r2 "${DST1_PORT}" "${work}/remote1"
step mode
mode_is publish
[[ "$(plan_state controller)" == reuse && "$(plan_state agent)" == new && "$(plan_state agent-compose)" == new ]] ||
  fail "r2 plan" "the plan is not: controller reused, both agents new"
record "r2 (fresh runner: new source registry, new builder, new ledger) mode" "passed (publish: the controller reused after its signature verified, both agents new)"
expect_exit 3 "order: a reused image is never rebuilt" build controller
expect_exit 3 "order: git-tag before the reused images are held to dist/ is refused" git-tag
step match
record "r2 the reused controller runs the dist/ binary on every platform" passed
step build
[[ -z "$(built_digest controller)" ]] || fail "r2 build" "the controller was rebuilt"
step scan
step git-tag
step copy
step verify
step attest-sign
step tag
[[ "$(served "${DST1_PORT}" runhold-controller "${version}")" == "${controller_digest}" ]] ||
  fail "r2 controller" "the controller tag moved"
[[ "$(served "${DST1_PORT}" runhold-controller "$(sig_tag "${controller_digest}")")" == "${controller_sig}" ]] ||
  fail "r2 controller" "the controller was signed again"
for image in agent agent-compose; do
  [[ "$(served "${DST1_PORT}" "runhold-${image}" "${version}")" == "$(built_digest "${image}")" ]] ||
    fail "r2 ${image}" "runhold-${image}:${version} is not this run's digest"
done
step final | sed 's/^/  final: /'
record "r2 both agents rebuilt, scanned, copied, verified, signed and tagged; the controller not rebuilt, copied, re-signed or retagged" passed
end_runner r2

runner r3 "${DST1_PORT}" "${work}/remote1"
step mode
mode_is reuse
expect_exit 3 "order: nothing is built in reuse mode" build
expect_exit 3 "order: final before the reused images are held to dist/ is refused" final
mkdir "${work}/other-dist"
for asset in controller agent; do
  for arch in amd64 arm64; do
    echo "another build" >"${work}/other-dist/${asset}-linux-${arch}"
  done
done
RELEASE_DIST="${work}/other-dist" expect_exit 4 "stop: a rebuilt asset that is not the binary of a reused image" match
step match
record "r3 every reused image runs the dist/ binaries" passed
record "r3 mode" "passed (reuse: every image verified by its signature, nothing to build)"
end_runner r3

# --- 2. An interrupted copy ---------------------------------------------------------------------

wipe_source
runner r4 "${DST2_PORT}" "${work}/remote2"
step mode
mode_is fresh
step build
step scan
step git-tag
step copy agent-compose
orphan="$(built_digest agent-compose)"
[[ -n "$(served "${DST2_PORT}" runhold-agent-compose "${orphan}")" ]] || fail "r4 copy" "the copy is not in the destination"
record "r4 copy of agent-compose, untagged; the run stops before signing" passed
end_runner r4

wipe_source
runner r5 "${DST2_PORT}" "${work}/remote2"
step mode
mode_is publish
for image in controller agent agent-compose; do
  [[ "$(plan_state "${image}")" == new ]] || fail "r5 plan" "${image} is not new"
done
record "r5 (fresh runner) mode" "passed (publish: the orphan copy is no verified digest, so agent-compose is rebuilt)"
step build
step scan
step git-tag
step copy
step verify
step attest-sign
step tag
rebuilt="$(built_digest agent-compose)"
[[ "$(served "${DST2_PORT}" runhold-agent-compose "${version}")" == "${rebuilt}" ]] ||
  fail "r5 agent-compose" "the tag is not the rebuilt digest"
if [[ ${rebuilt} != "${orphan}" ]]; then
  [[ "$(served "${DST2_PORT}" runhold-agent-compose "${orphan}")" == "${orphan}" ]] ||
    fail "r5 orphan" "the orphan digest was removed"
  [[ -z "$(served "${DST2_PORT}" runhold-agent-compose "$(sig_tag "${orphan}")")" ]] ||
    fail "r5 orphan" "the orphan was signed"
  for tag in $(tags_of "${DST2_PORT}" runhold-agent-compose); do
    [[ "$(served "${DST2_PORT}" runhold-agent-compose "${tag}")" != "${orphan}" ]] ||
      fail "r5 orphan" "the tag ${tag} points at the orphan"
  done
  record "r5 the rebuilt agent-compose published under a new digest; the orphan untouched, untagged and unsigned" passed
else
  record "r5 the rebuilt agent-compose has the orphan's digest (a reproducible index)" "passed (published once, signed and tagged)"
fi
end_runner r5

# --- 3. The stop rows ---------------------------------------------------------------------------

runner r6 "${DST1_PORT}" "${work}/remote1"
mv "${work}/remote1/tags/${version}" "${work}/held"
expect_exit 4 "stop: a :${version} present with no Git tag stops before tagging" mode
[[ ! -e "${work}/remote1/tags/${version}" ]] || fail "stop row" "a Git tag marker was written"
mv "${work}/held" "${work}/remote1/tags/${version}"
end_runner r6

skopeo_copy() {
  docker run --rm --network host "${SKOPEO_IMAGE}" copy --all --preserve-digests \
    --src-tls-verify=false --dest-tls-verify=false "$1" "$2" >/dev/null
}
mkdir -p "${work}/remote3/tags"
echo 0000000000000000000000000000000000000000 >"${work}/remote3/tags/${version}"
runner r7 "${DST3_PORT}" "${work}/remote3"
expect_exit 4 "stop: the Git tag on another commit" mode
git -C "${repo_root}" rev-parse HEAD >"${work}/remote3/tags/${version}"
end_runner r7
skopeo_copy "docker://localhost:${DST1_PORT}/runhold-controller@${controller_digest}" \
  "docker://localhost:${DST3_PORT}/runhold-controller:${version}"
runner r8 "${DST3_PORT}" "${work}/remote3"
expect_exit 4 "stop: a :${version} without a signature stops for a human" mode
end_runner r8
COSIGN_PASSWORD="" cosign sign --yes --allow-insecure-registry --allow-http-registry \
  --key "${work}/other/cosign.key" --use-signing-config=false --tlog-upload=false \
  "localhost:${DST3_PORT}/runhold-controller@${controller_digest}" >/dev/null 2>&1
runner r9 "${DST3_PORT}" "${work}/remote3"
expect_exit 4 "stop: a :${version} signed by another key stops for a human" mode
end_runner r9

# --- What a rehearsal cannot prove --------------------------------------------------------------

record "GitHub's attest-build-provenance and gh attestation verify" "unverified (they need the Actions OIDC token)"
record "keyless cosign signing and verification (the release's identity)" "unverified (GitHub OIDC; rehearsed with a throwaway key, no transparency log)"
record "the push of the Git tag to origin and the remote tag lookups" "unverified (rehearsed with a marker directory)"
record "GHCR's answers (absent tags and repositories, authentication)" "unverified (rehearsed on registry:3.1.2)"
record "the build job's binaries and toolchain record, and how the release job takes them over" "unverified (release.yaml only; meta/tests/release.rs runs the steps that choose and assemble them)"
record "the release's toolchain recover, binary attestations, release assets and pointers" "unverified (release.yaml only)"

echo
echo "rehearsal: summary"
printf '  %s\n' "${results[@]}"
