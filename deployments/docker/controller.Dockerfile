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

########################
# web: build the SPA the controller embeds
# Built here rather than copied from the builder's web/dist, so an image always carries a UI built
# from the same source tree as its binary — never a stale or missing one. build:vite rather than
# build: type-checking is a CI gate, not a packaging step. Node 24 matches the frontend workflow.
########################
FROM --platform=$BUILDPLATFORM dhi.io/node:24-alpine3.23-dev AS web
WORKDIR /src/web
COPY web/package.json web/package-lock.json ./
RUN --mount=type=cache,target=/root/.npm,id=npmcache \
	npm ci --no-audit --no-fund
COPY web/ ./
RUN npm run build:vite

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

# Bring in source, then the SPA the web stage built; the build context carries no web/dist of its own.
COPY . .
COPY --from=web /src/web/dist ./web/dist

# Reuse the same module & build caches (BuildKit).
# The empty data directory is created in the same layer because the runtime base has no shell to
# mkdir with, and its ownership is what a COPY --chown in the runtime stage can then carry over.
RUN --mount=type=cache,target=/go/pkg/mod,id=gomodcache \
	--mount=type=cache,target=/root/.cache/go-build \
	go build -trimpath -buildvcs=false \
		-ldflags="-s -w -X 'github.com/leinardi/runhold/internal/buildinfo.version=${VERSION}' -X 'github.com/leinardi/runhold/internal/buildinfo.commit=${COMMIT}' -X 'github.com/leinardi/runhold/internal/buildinfo.date=${DATE}'" \
		-o /out/controller ./cmd/controller \
	&& mkdir -p /out/data

########################
# runtime: dhi.io hardened static base (distroless-style, no shell).
# The controller binary is CGO_ENABLED=0 so no libc is required.
########################
FROM dhi.io/static:20250419
ARG VERSION="dev"
ARG COMMIT="none"
ARG DATE="unknown"

LABEL org.opencontainers.image.title="runhold-controller" \
	org.opencontainers.image.description="IaC-safe Docker Swarm and Compose runtime console — controller component" \
	org.opencontainers.image.source="https://github.com/leinardi/runhold" \
	org.opencontainers.image.version="${VERSION}" \
	org.opencontainers.image.revision="${COMMIT}" \
	org.opencontainers.image.created="${DATE}" \
	org.opencontainers.image.licenses="GPL-3.0-only"

COPY --from=build /out/controller /usr/local/bin/controller

# The state directory, owned by the unprivileged user the image runs as. An empty directory copied
# with --chown is the only way to own a path on a base with no shell; a fresh volume mounted over it
# inherits this ownership, which is what lets the controller create its database at all.
COPY --from=build --chown=65532:65532 /out/data /data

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
# too — it is what an operator chowns an existing root-owned volume to.
USER 65532:65532

ENTRYPOINT ["/usr/local/bin/controller"]
