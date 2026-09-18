# syntax=docker/dockerfile:1.7

########################
# deps: cache modules
########################
FROM --platform=$BUILDPLATFORM dhi.io/golang:1-alpine3.23-dev AS deps
WORKDIR /src
RUN --mount=type=cache,target=/var/cache/apk \
	apk add --no-cache git
COPY go.mod go.sum ./
# Use a named cache so we can reuse it in the build stage (no COPY needed)
RUN --mount=type=cache,target=/go/pkg/mod,id=gomodcache \
	go mod download

########################
# build: compile static binary
########################
FROM --platform=$BUILDPLATFORM dhi.io/golang:1-alpine3.23-dev AS build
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
FROM dhi.io/static:20250419

# hadolint ignore=DL3050
LABEL org.opencontainers.image.title="runhold-agent" \
	org.opencontainers.image.description="IaC-safe Docker Swarm and Compose runtime console — node agent component" \
	org.opencontainers.image.source="https://github.com/leinardi/runhold" \
	org.opencontainers.image.licenses="GPL-3.0-only"

COPY --from=build /out/agent /usr/local/bin/agent

# The agent requires access to the Docker socket on the host node.
# Mount /var/run/docker.sock at runtime — see docker-run-agent in .mk/docker-run.mk.
# For Swarm deployments, run as a global service with the socket bind-mounted.

# hadolint ignore=DL3002
USER 0
ENTRYPOINT ["/usr/local/bin/agent"]
