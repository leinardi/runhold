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
# Every FROM is pinned by digest, because a tag alone can be repointed under a build; Dependabot's
# docker ecosystem updates the digest of a literal FROM line. The golang tag stays on the Go line of
# .go-version (1.26), which CI tests with, so the image cannot build with a different Go; a new line
# is moved by hand in .go-version, go.mod and every Dockerfile together (.github/dependabot.yml caps
# it). The syntax line above pins the BuildKit frontend the same way. It is a parser directive and
# has to be the first line; Dependabot does not update it, so it is bumped by hand.

########################
# build: compile static binary
########################
FROM --platform=$BUILDPLATFORM dhi.io/golang:1.26-alpine3.23-dev@sha256:a9a77245af8877d4b347bfbb30c4131eb087ee25e04c53f7547ce45ce4f3547d AS build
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

# Reuse the same module & build caches (BuildKit)
RUN --mount=type=cache,target=/go/pkg/mod,id=gomodcache \
	--mount=type=cache,target=/root/.cache/go-build \
	go build -trimpath -buildvcs=false \
		-ldflags="-s -w -X 'github.com/leinardi/runhold/internal/buildinfo.version=${VERSION}' -X 'github.com/leinardi/runhold/internal/buildinfo.commit=${COMMIT}' -X 'github.com/leinardi/runhold/internal/buildinfo.date=${DATE}'" \
		-o /out/agent ./cmd/agent

########################
# runtime: dhi.io hardened static base (distroless-style, no shell).
# The agent binary is CGO_ENABLED=0 so no libc is required.
########################
FROM dhi.io/static:20250419@sha256:98ef7a853608577e8d66dad1d25ada75d745d782f28d84e9ecfb85dfeb1f9c98
ARG VERSION="dev"
ARG COMMIT="none"
ARG DATE="unknown"

LABEL org.opencontainers.image.title="runhold-agent" \
	org.opencontainers.image.description="IaC-safe Docker Swarm and Compose runtime console — node agent component" \
	org.opencontainers.image.source="https://github.com/leinardi/runhold" \
	org.opencontainers.image.version="${VERSION}" \
	org.opencontainers.image.revision="${COMMIT}" \
	org.opencontainers.image.created="${DATE}" \
	org.opencontainers.image.licenses="GPL-3.0-only"

COPY --from=build /out/agent /usr/local/bin/agent

# The agent requires access to the Docker socket on the host node.
# Mount /var/run/docker.sock at runtime — see docker-run-agent in .mk/docker-run.mk.
# For Swarm deployments, run as a global service with the socket bind-mounted.

# hadolint ignore=DL3002
USER 0
ENTRYPOINT ["/usr/local/bin/agent"]
