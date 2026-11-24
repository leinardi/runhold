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

ifndef MK_LOCAL_IMAGE_TEST_INCLUDED
MK_LOCAL_IMAGE_TEST_INCLUDED := 1

# Local snippet (NOT part of make-common): run the shipped container images and assert what they
# do once started. Tests carry //go:build image and drive the docker CLI.
#
# These are separate from go-test-integration because they test the *images*, not the binaries:
# every one builds a Dockerfile and starts a container, which the integration suite's DinD cluster
# neither needs nor provides.
#
# Prerequisites: a running Docker daemon with buildx, and network access on a cold build cache.
#
# Override RUN to select specific tests:
#   make go-test-image RUN=TestControllerImage_WritesIntoAFreshVolume

IMAGE_TEST_TIMEOUT ?= 20m
IMAGE_TEST_PKG     ?= ./test/image/...

.PHONY: go-test-image
go-test-image: ## Build the shipped images and smoke-test them (requires Docker)
	$(GO) test \
	  -tags=image \
	  -timeout=$(IMAGE_TEST_TIMEOUT) \
	  -v \
	  $(if $(RUN),-run $(RUN),) \
	  $(IMAGE_TEST_PKG)

.PHONY: go-vet-image
go-vet-image: ## Static checks for the image-tagged package
	$(GO) vet -tags=image $(IMAGE_TEST_PKG)

# The Rust controller image's acceptance (scripts/rust-controller-image-check.sh): what M5's image
# adds to the controller's runtime needs, on the Rust image and, where the two must agree, on the Go
# image. It does not replace go-test-image, which guards the shipped images; the Rust image tiers
# come with M6. Every input reaches the script through its environment, as docker-run's do.
.PHONY: rust-controller-image-check
rust-controller-image-check: docker-build-rust-controller docker-build-controller rust-test-agent-build ## Build the Rust and Go controller images and check the Rust one's identity, runtime, zoneinfo and trust roots (requires Docker and the network)
	RUST_CONTROLLER_IMAGE='$(IMAGE_NAME_rust-controller):$(IMAGE_TAG)' \
	GO_CONTROLLER_IMAGE='$(IMAGE_NAME_controller):$(IMAGE_TAG)' \
	RUST_CONTROLLER_DOCKERFILE='$(DOCKERFILE_rust-controller)' \
	EXPECTED_VERSION='$(GIT_VERSION)' \
	RUST_AGENT_BINARY='$(REPO_ROOT)/target/release/agent' \
	  "$(REPO_ROOT)/scripts/rust-controller-image-check.sh"

endif  # MK_LOCAL_IMAGE_TEST_INCLUDED
