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
# The dhi.io bases are pinned by an explicit tag and no digest: dhi.io republishes its tags often to
# ship security fixes, so a rebuild picks those up, where a digest pin would turn each republish into
# a pull request. The golang tag stays on the Go line of .go-version (1.26), which CI tests with, so
# the image cannot build with a different Go; a new line is moved by hand in .go-version, go.mod and
# every Dockerfile together (.github/dependabot.yml caps it). The node tag stays on the Node LTS
# line, and the static base on its dated tag. Any other image is pinned by digest, and so is the
# BuildKit frontend on the syntax line above: a parser directive that has to be the first line, and
# that Dependabot does not update, so it is bumped by hand. test/dockerfiles holds all of this.

# The agent, plus the Docker CLI and the Compose v2 plugin it shells out to for a Compose digest
# refresh (v0.6 Phase 5/6). It is a separate image rather than tooling added to `agent.Dockerfile`
# because the default agent must stay what it is: an observer with no Compose CLI on it at all.
# An operator who has not opted into Compose refresh gets no new binaries in their runtime.
#
# Rules this image keeps, which are the reason it exists in this shape:
#
#   * Same runtime, same binary. `dhi.io/static` with no shell and no package manager, and an agent
#     built from this repo at this version — not a different build that happens to be nearby.
#   * Nothing is downloaded at startup. Both tools are baked in at build time, so a node that comes
#     up without registry access still has exactly the tools this image claims.
#   * The two tool images are pinned by digest. A tag can be repointed; a digest names the bytes
#     that were verified, which is what makes "the CLI in this image" a statement about a specific
#     build. The Go builder and the runtime base are the same dhi.io tags `agent.Dockerfile` and
#     `controller.Dockerfile` use — a different pin here alone would build the agent from a
#     different base than the default image and quietly break "same binary".

########################
# build: compile static binary
########################
FROM --platform=$BUILDPLATFORM dhi.io/golang:1.26-alpine3.23-dev AS build
ARG VERSION="dev"
ARG COMMIT="none"
ARG DATE="unknown"

# Buildx provides these automatically for multi-arch builds
ARG TARGETOS
ARG TARGETARCH

ENV CGO_ENABLED=0 \
    GOOS=${TARGETOS} \
    GOARCH=${TARGETARCH}

WORKDIR /src

# Modules first, so a source change does not refetch them. This used to be a separate deps stage,
# which nothing referenced: BuildKit builds only the stages the target needs, so it never ran.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod,id=gomodcache \
	go mod download

# Bring in source
COPY . .

# Reuse the same module & build caches (BuildKit). Identical flags to agent.Dockerfile: this is the
# same agent, and a difference here would make "same binary" a claim rather than a fact.
RUN --mount=type=cache,target=/go/pkg/mod,id=gomodcache \
	--mount=type=cache,target=/root/.cache/go-build \
	go build -trimpath -buildvcs=false \
		-ldflags="-s -w -X 'github.com/leinardi/runhold/internal/buildinfo.version=${VERSION}' -X 'github.com/leinardi/runhold/internal/buildinfo.commit=${COMMIT}' -X 'github.com/leinardi/runhold/internal/buildinfo.date=${DATE}'" \
		-o /out/agent ./cmd/agent

########################
# tools: the pinned upstream sources of the two binaries
#
# docker:28.5.2-cli ships a statically linked Go CLI, and docker/compose-bin ships the plugin as a
# single static binary at /docker-compose. Both are pulled per-platform by BuildKit from the pinned
# multi-arch index, so the amd64 and arm64 images each get their own architecture's build.
########################
FROM docker.io/library/docker:29.9.2-cli@sha256:5e6baf67325a79f64ed3bed6863954d5e05d0f3d4e57cbdb14809346814bbfdb AS docker-cli

# Moving this pin is not a routine dependency bump: the Compose CLI contract this agent depends on
# (config --hash stability and the fields it covers) is classified against this exact plugin build,
# so a version change has to be re-validated against that harness before it ships.
FROM docker.io/docker/compose-bin:v5.6.1@sha256:2aeaeedd4f2d8e2dcb399b2b9723bfaeb6714140cb0657897f5865960f1624ae AS compose-bin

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
FROM --platform=$BUILDPLATFORM docker.io/library/docker:29.9.2-cli@sha256:5e6baf67325a79f64ed3bed6863954d5e05d0f3d4e57cbdb14809346814bbfdb AS verify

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
# runtime: dhi.io hardened static base (distroless-style, no shell).
# The agent binary is CGO_ENABLED=0, and both tools are static Go builds, so no libc is required.
########################
FROM dhi.io/static:20250419
ARG VERSION="dev"
ARG COMMIT="none"
ARG DATE="unknown"

LABEL org.opencontainers.image.title="runhold-agent-compose" \
	org.opencontainers.image.description="IaC-safe Docker Swarm and Compose runtime console — node agent with the Docker CLI and Compose v2 plugin" \
	org.opencontainers.image.source="https://github.com/leinardi/runhold" \
	org.opencontainers.image.version="${VERSION}" \
	org.opencontainers.image.revision="${COMMIT}" \
	org.opencontainers.image.created="${DATE}" \
	org.opencontainers.image.licenses="GPL-3.0-only"

COPY --from=build /out/agent /usr/local/bin/agent

# From the verify stage, so what ships is exactly what was checked — copying from the upstream
# images again would leave the check describing a different set of bytes than the ones installed.
COPY --from=verify /verified/docker /usr/local/bin/docker
COPY --from=verify /verified/cli-plugins/docker-compose /usr/local/lib/docker/cli-plugins/docker-compose

# The agent requires access to the Docker socket on the host node, and a Compose refresh
# additionally requires the project's files mounted at the same absolute path the controller was
# configured with — see docs/features/deployment-example.md.

# droast ignore=DF002 reason="the agent needs the host Docker socket and the Compose project files"
USER 0
ENTRYPOINT ["/usr/local/bin/agent"]
