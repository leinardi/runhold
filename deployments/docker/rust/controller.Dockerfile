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
# The Rust port's controller image (docs/rust-port.md; M5 decision 2), with two targets on one base
# stage: prebuilt, which CI tests and the release ships, COPYs the release asset
# controller-<os>-<arch> unchanged from the dist build context (make image-build-prebuilt), and
# compiles nothing; runtime, the default, builds the SPA and the binary here, for a local build.
# Only the prebuilt image is held to dist/ byte for byte (the image tests' smoke tier); the runtime
# image is held to its own --target build export (make rust-controller-image-check), and nothing
# claims that it equals dist/ (M6 decision 7). The web stage is the Go controller image's
# (deployments/docker/controller.Dockerfile), the build stage the Rust agent image's
# (rust/agent.Dockerfile), and the base stage the Go file's runtime stage without its binary, so
# the user, the state directory, the database path, the volume and the entrypoint are the ones a
# deployment already relies on. Built from the repository root, with this file's own .dockerignore
# beside it, which BuildKit reads in place of the root one.
#
# The dhi.io bases are pinned by an explicit tag and no digest: dhi.io republishes its tags often to
# ship security fixes, so a rebuild picks those up, where a digest pin would turn each republish into
# a pull request. The rust tag names rust-toolchain.toml's exact release, the node tag the Node LTS
# line of the Go controller image, and the static base the Go controller image's dated tag, so both
# controllers run on the same base. Any other image is pinned by digest, and so is the BuildKit
# frontend on the syntax line above: a parser directive that has to be the first line, and that
# Dependabot does not update, so it is bumped by hand. test/dockerfiles holds all of this.

########################
# web: build the SPA the controller embeds
# Built here rather than copied from the builder's web/dist, so an image always carries a UI built
# from the same source tree as its binary — never a stale or missing one. The build is vite build
# only: type-checking is a CI gate, not a packaging step. Node 24 matches the web workflow.
########################
FROM --platform=$BUILDPLATFORM dhi.io/node:24-alpine3.23-dev AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm,id=npmcache \
	npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build

########################
# build: cross-compile a static musl binary for the target platform on the build platform, with
# cargo-zigbuild and zig as the C compiler and linker. zig also compiles the bundled SQLite
# (libsqlite3-sys), which a plain musl target build has no C compiler for (finding 108).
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

# The Rust workspace and the web sources: the Dockerfile's own .dockerignore keeps the Go module,
# the host's web/dist and the host's target/ out of the context. Then the SPA the web stage built,
# which include_dir! embeds from web/dist (crates/runhold-controller/src/http/spa.rs): the context
# carries no web/dist of its own, so an image always embeds a UI built from its own source tree.
COPY . .
COPY --from=web /src/web/dist ./web/dist

# The registry, the git checkouts (the rust-common crates) and the target directory are BuildKit
# caches, so the binary is copied out of them. The registry and git caches are shared with the
# agent images' builds, and with the other platform's, which may run in parallel: sharing=locked
# serializes them, since two cargo processes unpacking the same crate into one fail with "File
# exists". The target cache is the controller's own, per platform, so it needs no lock and never
# waits for an agent build. The paths are remapped as a release build remaps them: the checkout is
# /src already, the cargo home becomes /cargo, and the toolchain's rust-src, when the image has it,
# the /rustc/<commit> the standard library was built with. RUSTFLAGS is set, not inherited, and
# with --target cargo applies it to the binary and not to build scripts. RUNHOLD_VERSION is the one
# stamp the controller reads (runhold_protocol::buildinfo); the commit and the date are the image's
# labels, in the base stage.
RUN --mount=type=cache,target=/root/.cargo/registry,id=cargo-registry,sharing=locked \
	--mount=type=cache,target=/root/.cargo/git,id=cargo-git,sharing=locked \
	--mount=type=cache,target=/src/target,id=runhold-controller-cargo-target-${TARGETARCH} \
	triple="$(cat /tmp/triple)" \
	&& rust_src="$(rustc --print sysroot)/lib/rustlib/src/rust" \
	&& rustc_hash="$(rustc -vV | sed -n 's/^commit-hash: //p')" \
	&& RUSTFLAGS="--remap-path-prefix=/root/.cargo=/cargo --remap-path-prefix=${rust_src}=/rustc/${rustc_hash}" \
		RUNHOLD_VERSION="${VERSION}" \
		cargo zigbuild --release --locked --target "${triple}" -p runhold-controller --bin controller \
	&& mkdir -p /out \
	&& cp "target/${triple}/release/controller" /out/controller

########################
# data: the empty state directory the base stage owns to the image's user. The base has no shell
# to mkdir with, so the directory is made here and copied with --chown. A stage of its own, which
# compiles nothing, so the prebuilt target never runs the web or the build stage. On the builder
# image the build stage already pulls, so it adds no base; the directory is the same on every
# platform, so it is made on the build platform.
########################
FROM --platform=$BUILDPLATFORM dhi.io/rust:1.98.1-debian13-dev AS data
# The builder's release, declared in every stage on it (test/dockerfiles holds them to one value).
ARG RUST_VERSION=1.98.1
RUN mkdir -p /out/data

########################
# dist: the prebuilt target's binaries. Empty here: make image-build-prebuilt replaces this stage
# with the dist directory (--build-context dist=dist), which holds the release assets
# <bin>-<os>-<arch> that make rust-release-binaries writes, the controller's with the SPA embedded.
# Without that context the prebuilt target fails on the missing file instead of pulling anything.
########################
FROM scratch AS dist

########################
# base: dhi.io hardened static base (distroless-style, no shell), shared by both targets. The
# binary is linked statically against musl, so no libc is required. Every instruction below is the
# Go controller image's runtime stage, but for its binary, which each target adds, and the state
# directory's source stage (test/dockerfiles compares them), so a deployment cannot tell the two
# images apart by their user, state directory, database path, volume, labels or entrypoint.
########################
FROM dhi.io/static:20250419 AS base
ARG VERSION="dev"
ARG COMMIT="none"
ARG DATE="unknown"

# The labels carry the same stamps as the binary: the version it reports, and the commit and the
# date it was built from, which only the labels carry.
LABEL org.opencontainers.image.title="runhold-controller" \
	org.opencontainers.image.description="IaC-safe Docker Swarm and Compose runtime console — controller component" \
	org.opencontainers.image.source="https://github.com/leinardi/runhold" \
	org.opencontainers.image.version="${VERSION}" \
	org.opencontainers.image.revision="${COMMIT}" \
	org.opencontainers.image.created="${DATE}" \
	org.opencontainers.image.licenses="GPL-3.0-only"

# The state directory, owned by the unprivileged user the image runs as. An empty directory copied
# with --chown is the only way to own a path on a base with no shell; a fresh volume mounted over it
# inherits this ownership, which is what lets the controller create its database at all.
COPY --from=data --chown=65532:65532 /out/data /data

# The database lives at an absolute path inside the image because the configuration default is the
# relative `runhold.db`, which would resolve against the working directory — read-only for this
# user, so the controller would fail to start rather than write somewhere surprising. An operator
# who wants it elsewhere sets RUNHOLD_DB__PATH and mounts that path.
ENV RUNHOLD_DB__PATH=/data/runhold.db

# Declared so an operator who forgets to mount storage still gets a volume rather than writing the
# database into the container's writable layer, where a recreate would take it with it.
VOLUME ["/data"]

# Spelled out rather than inherited: the base's default user is this same unprivileged identity, but
# the controller's security posture must not depend on a base image's default, and the group matters
# too — it is what an operator chowns an existing root-owned volume to. Both targets inherit it.
USER 65532:65532

ENTRYPOINT ["/usr/local/bin/controller"]

########################
# prebuilt: the release asset of the target platform, from the dist context, as the binary.
########################
FROM base AS prebuilt
ARG TARGETOS
ARG TARGETARCH
COPY --from=dist --chmod=0755 controller-${TARGETOS}-${TARGETARCH} /usr/local/bin/controller

########################
# runtime (default, and last: make docker-build passes no --target): the binary the build stage
# compiled, with the SPA the web stage built.
########################
# droast ignore=DF074 reason="the labels are the base stage's, which this target inherits (meta/tests/dockerfiles.rs)"
FROM base AS runtime
COPY --from=build /out/controller /usr/local/bin/controller
