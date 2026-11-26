# syntax=docker/dockerfile:1.7@sha256:a57df69d0ea827fb7266491f2813635de6f17269be881f696fbfdf2d83dda33e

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
# Adapted from bitgauge/deployments/docker/Dockerfile at feaeac0f5634, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
#
# A Rust port agent image (docs/rust-port.md; M3 decision 7), with two targets on one base stage:
# prebuilt, which CI tests and the release ships, COPYs the release asset agent-<os>-<arch>
# unchanged from the dist build context (make image-build-prebuilt), and compiles nothing; runtime,
# the default, compiles the binary here, for a local build. Only the prebuilt image is held to
# dist/ byte for byte (the image tests' smoke tier), and nothing claims that the runtime image
# equals dist/ (M6 decision 7). Built from the repository root, with this file's own .dockerignore
# beside it, which BuildKit reads in place of the root one: the root one keeps the host's target/
# in the context and is written for the Go images.
#
# The dhi.io bases are pinned by an explicit tag and no digest: dhi.io republishes its tags often to
# ship security fixes, so a rebuild picks those up, where a digest pin would turn each republish into
# a pull request. The rust tag names rust-toolchain.toml's exact release, and the static base is the
# Go agent images' dated tag, so both agents run on the same base. Any other image is pinned by
# digest, and so is the BuildKit frontend on the syntax line above: a parser directive that has to
# be the first line, and that Dependabot does not update, so it is bumped by hand. test/dockerfiles
# holds all of this.

# The agent, plus the Docker CLI and the Compose v2 plugin it shells out to for a Compose digest
# refresh: the Rust counterpart of deployments/docker/agent-compose.Dockerfile, under the same
# rules. A separate image, because the default agent ships no Compose CLI at all; nothing is
# downloaded at startup; both tools come from the Go image's stages, pinned by the same digests, so
# the two agent-compose images carry the same tool bytes; and the build stage is
# rust/agent.Dockerfile's, instruction for instruction, so this image ships the same agent binary.

########################
# build: cross-compile a static musl binary for the target platform on the build platform, with
# cargo-zigbuild and zig as the C compiler and linker.
#
# The debian variant, because it carries the upstream toolchain, for which the upstream musl
# standard libraries below fit; the alpine variant's rustc is Alpine's own build for its
# x86_64-alpine-linux-musl host and cannot take another target's standard library. The tag's Rust
# release is rust-toolchain.toml's (test/dockerfiles holds them to one value).
########################
FROM --platform=$BUILDPLATFORM dhi.io/rust:1.98.1-debian13-dev AS build
ARG VERSION="dev"

# The image's own toolchain version: the standard libraries added below must be the same release.
ARG RUST_VERSION=1.98.1
ARG ZIG_VERSION=0.17.0
ARG CARGO_ZIGBUILD_VERSION=0.24.0

SHELL ["/bin/bash", "-o", "pipefail", "-c"]

# curl and xz fetch and unpack zig and the standard libraries; nothing from this stage but the
# binary ships. Unpinned: dhi.io republishes this tag with a refreshed package index, which would
# break any pinned version, and every download below is checked by its own sha256.
RUN apt-get update \
	&& apt-get install -y --no-install-recommends ca-certificates curl xz-utils \
	&& rm -rf /var/lib/apt/lists/*

# zig for the build platform, checked against the sha256 ziglang.org publishes.
ARG BUILDARCH
RUN case "${BUILDARCH}" in \
		amd64) zig_arch=x86_64; zig_sha256=1cbe9df9f27e6b78d14ccbca43b6703a404ef79ef1c463de901d7f088d4e2026 ;; \
		arm64) zig_arch=aarch64; zig_sha256=9e8d11661d4ae3bd57702a3832781e23ad151dde5798e16a5ccd503f65234ff8 ;; \
		*) echo "no zig for build platform ${BUILDARCH}" >&2; exit 1 ;; \
	esac \
	&& curl -fsSL -o /tmp/zig.tar.xz "https://ziglang.org/download/${ZIG_VERSION}/zig-${zig_arch}-linux-${ZIG_VERSION}.tar.xz" \
	&& echo "${zig_sha256}  /tmp/zig.tar.xz" | sha256sum -c - \
	&& mkdir /opt/zig \
	&& tar -xJf /tmp/zig.tar.xz -C /opt/zig --strip-components=1 \
	&& rm /tmp/zig.tar.xz
ENV PATH="/opt/zig:${PATH}"

# cargo-zigbuild's release binary for the build platform, checked against the sha256 its release
# publishes. The release has no aarch64 musl asset, and this stage is glibc-based, so arm64 takes
# the gnu one.
RUN case "${BUILDARCH}" in \
		amd64) zigbuild_asset=x86_64-unknown-linux-musl; zigbuild_sha256=52be2cb85ad3875682564a29bac1832b2ab3db68b1c504765c92d5249cc9b96f ;; \
		arm64) zigbuild_asset=aarch64-unknown-linux-gnu; zigbuild_sha256=de42626985f428033078dfc12ac8a59ee713f8e5627235ec883b1c899bee895c ;; \
		*) echo "no cargo-zigbuild for build platform ${BUILDARCH}" >&2; exit 1 ;; \
	esac \
	&& curl -fsSL -o /tmp/cargo-zigbuild.tar.xz "https://github.com/rust-cross/cargo-zigbuild/releases/download/v${CARGO_ZIGBUILD_VERSION}/cargo-zigbuild-${zigbuild_asset}.tar.xz" \
	&& echo "${zigbuild_sha256}  /tmp/cargo-zigbuild.tar.xz" | sha256sum -c - \
	&& mkdir /tmp/cargo-zigbuild \
	&& tar -xJf /tmp/cargo-zigbuild.tar.xz -C /tmp/cargo-zigbuild --strip-components=1 \
	&& install -m 0755 /tmp/cargo-zigbuild/cargo-zigbuild /usr/local/bin/cargo-zigbuild \
	&& rm -rf /tmp/cargo-zigbuild /tmp/cargo-zigbuild.tar.xz \
	&& cargo-zigbuild --version

# The musl standard library of the target platform, checked against static.rust-lang.org's sha256.
ARG TARGETARCH
RUN case "${TARGETARCH}" in \
		amd64) triple=x86_64-unknown-linux-musl; std_sha256=bd9f35880de21dab0e387e84009c00001ae7836a4ba565cb16823f13f75f325f ;; \
		arm64) triple=aarch64-unknown-linux-musl; std_sha256=7e0ad2e67817f224b7a6331e48d6397303fc050edaccf81784ed786ffddc884a ;; \
		*) echo "no Rust target for platform ${TARGETARCH}" >&2; exit 1 ;; \
	esac \
	&& curl -fsSL -o /tmp/rust-std.tar.xz "https://static.rust-lang.org/dist/rust-std-${RUST_VERSION}-${triple}.tar.xz" \
	&& echo "${std_sha256}  /tmp/rust-std.tar.xz" | sha256sum -c - \
	&& mkdir /tmp/rust-std \
	&& tar -xJf /tmp/rust-std.tar.xz -C /tmp/rust-std --strip-components=1 \
	&& /tmp/rust-std/install.sh --prefix=/usr/local --disable-ldconfig \
	&& rm -rf /tmp/rust-std /tmp/rust-std.tar.xz \
	&& echo "${triple}" > /tmp/triple

WORKDIR /src

# The Rust workspace only: the Dockerfile's own .dockerignore keeps the Go module, the web UI and
# the host's target/ out of the context.
COPY . .

# The registry, the git checkouts (the rust-common crates) and the target directory are BuildKit
# caches, so the binary is copied out of them. The registry and git caches are shared by both
# platforms' builds, which run in parallel: sharing=locked serializes them, since two cargo
# processes unpacking the same crate into one fail with "File exists". The target cache is per
# platform and needs no lock, and both agent images share it, since they build the same binary.
# The paths are remapped as a release build remaps them: the checkout is /src already, the cargo
# home becomes /cargo, and the toolchain's rust-src, when the image has it, the /rustc/<commit> the
# standard library was built with. RUSTFLAGS is set, not inherited, and with --target cargo applies
# it to the binary and not to build scripts. RUNHOLD_VERSION is the one stamp the agent reads
# (runhold_protocol::buildinfo); the commit and the date are the image's labels, in the base stage.
RUN --mount=type=cache,target=/root/.cargo/registry,id=cargo-registry,sharing=locked \
	--mount=type=cache,target=/root/.cargo/git,id=cargo-git,sharing=locked \
	--mount=type=cache,target=/src/target,id=runhold-cargo-target-${TARGETARCH} \
	triple="$(cat /tmp/triple)" \
	&& rust_src="$(rustc --print sysroot)/lib/rustlib/src/rust" \
	&& rustc_hash="$(rustc -vV | sed -n 's/^commit-hash: //p')" \
	&& RUSTFLAGS="--remap-path-prefix=/root/.cargo=/cargo --remap-path-prefix=${rust_src}=/rustc/${rustc_hash}" \
		RUNHOLD_VERSION="${VERSION}" \
		cargo zigbuild --release --locked --target "${triple}" -p runhold-agent --bin agent \
	&& mkdir -p /out \
	&& cp "target/${triple}/release/agent" /out/agent

########################
# tools: the pinned upstream sources of the two binaries
#
# docker:28.5.2-cli ships a statically linked Go CLI, and docker/compose-bin ships the plugin as a
# single static binary at /docker-compose. Both are pulled per-platform by BuildKit from the pinned
# multi-arch index, so the amd64 and arm64 images each get their own architecture's build.
########################
FROM docker.io/library/docker:29.10.0-cli@sha256:34507eb5069d8be82c95dd3b6987d4250fd5fee49b82e2509b7d7a7030740d6d AS docker-cli

# Moving this pin is not a routine dependency bump: the Compose CLI contract this agent depends on
# (config --hash stability and the fields it covers) is classified against this exact plugin build,
# so a version change has to be re-validated against that harness before it ships.
FROM docker.io/docker/compose-bin:v5.8.0@sha256:c9f99a4efa43ca83e5acc056da938c38504010c10a2dd804569032be5d3b0dd5 AS compose-bin

########################
# verify: prove the pinned images contain what this image says they do
#
# The runtime has no shell, so nothing can be checked there — a missing, empty or wrong-architecture
# binary would otherwise surface as a Compose refresh failing on a node at 3am rather than as a
# build failure here.
#
# The checks are structural rather than "run it and read the version", and deliberately so: this
# stage is pinned to the *build* platform, so a cross-architecture build needs no emulation, and
# running a target-architecture binary is exactly what would. What they assert instead are the two
# properties this image depends on and cannot recover from at runtime: that each tool is built for
# TARGETARCH — the thing cross-compilation gets wrong — and that each is statically linked, since
# the runtime base has no libc and no dynamic loader, so a musl- or glibc-linked tool would build
# clean here and fail at exec time on a node with no shell to diagnose it. Both pins are moved by
# automated dependency updates, so these are the checks standing between such an update and a
# broken image.
########################
FROM --platform=$BUILDPLATFORM docker.io/library/docker:29.10.0-cli@sha256:34507eb5069d8be82c95dd3b6987d4250fd5fee49b82e2509b7d7a7030740d6d AS verify

ARG TARGETARCH

COPY --from=docker-cli /usr/local/bin/docker /verified/docker
COPY --from=compose-bin /docker-compose /verified/cli-plugins/docker-compose

# Every pipeline below reads fixed byte offsets out of a file; pipefail makes a failure anywhere in
# one fail the build instead of yielding a value that quietly fails a later comparison.
SHELL ["/bin/ash", "-e", "-o", "pipefail", "-c"]

# One RUN: `file` is installed for this check and nothing else, and a separate layer for it would
# be a layer whose only content is a tool the image never ships.
#
# `file` reports a conventional static binary as "statically linked" and a static PIE as
# "static-pie linked". Both need no interpreter, so both are accepted: rejecting the second would
# fail a legitimate upstream build with a message saying the opposite of what is true of it.
#
# ELF machine values: 0x3e is x86-64, 0xb7 is AArch64 (e_machine, at offset 18 of the header).
RUN set -eu; \
	apk add --no-cache file; \
	case "$TARGETARCH" in \
		amd64) want=3e ;; \
		arm64) want=b7 ;; \
		*) echo "unsupported TARGETARCH $TARGETARCH"; exit 1 ;; \
	esac; \
	for bin in /verified/docker /verified/cli-plugins/docker-compose; do \
		[ -s "$bin" ] || { echo "$bin is missing or empty"; exit 1; }; \
		[ -x "$bin" ] || { echo "$bin is not executable"; exit 1; }; \
		magic="$(dd if="$bin" bs=1 count=4 2>/dev/null | od -An -tx1 | tr -d ' \n')"; \
		[ "$magic" = "7f454c46" ] || { echo "$bin is not an ELF binary"; exit 1; }; \
		machine="$(dd if="$bin" bs=1 skip=18 count=1 2>/dev/null | od -An -tx1 | tr -d ' \n')"; \
		[ "$machine" = "$want" ] || { echo "$bin is built for $machine, not $TARGETARCH"; exit 1; }; \
		file "$bin" | grep -qE 'statically linked|static-pie linked' || \
			{ echo "$bin needs a dynamic loader, and the runtime has none"; exit 1; }; \
	done

########################
# dist: the prebuilt target's binaries. Empty here: make image-build-prebuilt replaces this stage
# with the dist directory (--build-context dist=dist), which holds the release assets
# <bin>-<os>-<arch> that make rust-release-binaries writes. Without that context the prebuilt
# target fails on the missing file instead of pulling anything.
########################
FROM scratch AS dist

########################
# base: dhi.io hardened static base (distroless-style, no shell), shared by both targets, with the
# two verified tools; it compiles nothing. The agent is linked statically against musl, and both
# tools are static Go builds, so no libc is required. The user, labels, paths and entrypoint are
# the Go agent-compose image's runtime stage, whose binary each target adds (test/dockerfiles
# compares them); the entrypoint passes no flag, so the Rust binary's own command line
# (`--config`, long flags only: docs/rust-port.md, difference 2) is the operator's command.
########################
FROM dhi.io/static:20250419 AS base
ARG VERSION="dev"
ARG COMMIT="none"
ARG DATE="unknown"

# The labels carry the same stamps as the binary: the version it reports, and the commit and the
# date it was built from, which only the labels carry.
LABEL org.opencontainers.image.title="runhold-agent-compose" \
	org.opencontainers.image.description="IaC-safe Docker Swarm and Compose runtime console — node agent with the Docker CLI and Compose v2 plugin" \
	org.opencontainers.image.source="https://github.com/leinardi/runhold" \
	org.opencontainers.image.version="${VERSION}" \
	org.opencontainers.image.revision="${COMMIT}" \
	org.opencontainers.image.created="${DATE}" \
	org.opencontainers.image.licenses="GPL-3.0-only"

# From the verify stage, so what ships is exactly what was checked. The plugin path is the one the
# agent resolves first (compose::probe::DEFAULT_PLUGIN_PATH).
COPY --from=verify /verified/docker /usr/local/bin/docker
COPY --from=verify /verified/cli-plugins/docker-compose /usr/local/lib/docker/cli-plugins/docker-compose

# The agent requires access to the Docker socket on the host node, and a Compose refresh
# additionally requires the project's files mounted at the same absolute path the controller was
# configured with — see docs/features/deployment-example.md.

# Root, for the socket; both targets inherit it.
# droast ignore=DF002 reason="the agent needs the host Docker socket and the Compose project files"
USER 0
ENTRYPOINT ["/usr/local/bin/agent"]

########################
# prebuilt: the release asset of the target platform, from the dist context, as the binary.
########################
FROM base AS prebuilt
ARG TARGETOS
ARG TARGETARCH
COPY --from=dist --chmod=0755 agent-${TARGETOS}-${TARGETARCH} /usr/local/bin/agent

########################
# runtime (default, and last: make docker-build passes no --target): the binary the build stage
# compiled.
########################
# droast ignore=DF074 reason="the labels are the base stage's, which this target inherits (meta/tests/dockerfiles.rs)"
FROM base AS runtime
COPY --from=build /out/agent /usr/local/bin/agent
