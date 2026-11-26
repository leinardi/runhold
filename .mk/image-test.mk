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
# image. It does not replace go-test-image, which guards the shipped Go images. Two modes (M6
# decision 9): this target's --source-build holds the runtime image to its own --target build
# export, and rust-controller-image-parity's --parity runs the identity, zoneinfo and trust-root
# checks on the prebuilt image, as the full image tier's extra step. Every input reaches the script
# through its environment, as docker-run's do.
.PHONY: rust-controller-image-check
rust-controller-image-check: docker-build-rust-controller docker-build-controller rust-test-agent-build ## Build the Rust runtime and Go controller images and hold the Rust one's binary to its build stage (requires Docker and the network)
	RUST_CONTROLLER_IMAGE='$(IMAGE_NAME_rust-controller):$(IMAGE_TAG)' \
	GO_CONTROLLER_IMAGE='$(IMAGE_NAME_controller):$(IMAGE_TAG)' \
	RUST_CONTROLLER_DOCKERFILE='$(DOCKERFILE_rust-controller)' \
	EXPECTED_VERSION='$(GIT_VERSION)' \
	RUST_AGENT_BINARY='$(REPO_ROOT)/target/release/agent' \
	  "$(REPO_ROOT)/scripts/rust-controller-image-check.sh" --source-build

# The prebuilt images' tiers (scripts/image-test.sh, through make-common's image.mk): build the
# release assets first, then build and test every image, or one, for the host or another platform:
#
#   make rust-release-dist
#   make image-build-test                                                   # amd64, full tier
#   make image-build-test IMAGE_PLATFORM=linux/arm64 IMAGE_TEST_TIER=reduced # arm64, under QEMU
#   make image-build-test-rust-agent                                        # one image
#   make image-test-controls                                                # the negative controls
#
# image.mk's targets cover the three rust-* images (the Makefile's split, M6 decision 4).
IMAGE_TEST_IMAGES := rust-controller rust-agent rust-agent-compose

# The agents' full tier runs each agent beside the prebuilt controller of the same platform, so
# their tests build it first, whichever way they are reached: make image-build-test-rust-agent
# alone builds the controller too. The script finds it by its tag.
.PHONY: image-test-rust-agent image-test-rust-agent-compose
image-test-rust-agent: image-build-prebuilt-rust-controller
image-test-rust-agent-compose: image-build-prebuilt-rust-controller
export IMAGE_TEST_CONTROLLER_IMAGE = $(PREBUILT_IMAGE_rust-controller)

# The full tier's extra step (image.mk's IMAGE_TEST_FULL_EXTRA, run on every image the full tier
# passes): the controller's parity checks on the controller's prebuilt image only. An agent image
# has none, and any other image is refused, so a renamed tag cannot skip the controller's.
IMAGE_TEST_FULL_EXTRA = image-test-full-extra IMAGE_TEST_IMAGE=$(IMAGE_TEST_IMAGE)

.PHONY: image-test-full-extra
image-test-full-extra: ## The full tier's extra step for IMAGE_TEST_IMAGE (image.mk runs it)
	@case "$(IMAGE_TEST_IMAGE)" in \
	  "$(PREBUILT_IMAGE_rust-controller)") \
	    $(MAKE) --no-print-directory rust-controller-image-parity IMAGE_TEST_IMAGE="$(IMAGE_TEST_IMAGE)" ;; \
	  "$(PREBUILT_IMAGE_rust-agent)"|"$(PREBUILT_IMAGE_rust-agent-compose)") \
	    echo "image-test-full-extra: $(IMAGE_TEST_IMAGE) is an agent image; the parity checks are the controller's" ;; \
	  *) echo "image-test-full-extra: '$(IMAGE_TEST_IMAGE)' is not a prebuilt image" >&2; exit 1 ;; \
	esac

# The parity checks on a prebuilt controller image (IMAGE_TEST_IMAGE), against the Go controller
# image and the host platform's release assets: its binary must be the controller asset, and the
# agent asset collects the trust-roots container.
.PHONY: rust-controller-image-parity
rust-controller-image-parity: docker-build-controller ## Run the Rust controller's parity checks on the prebuilt image IMAGE_TEST_IMAGE (requires Docker and the network)
	@test -n "$(IMAGE_TEST_IMAGE)" || { echo "rust-controller-image-parity needs IMAGE_TEST_IMAGE, a prebuilt controller image" >&2; exit 1; }
	GO_CONTROLLER_IMAGE='$(IMAGE_NAME_controller):$(IMAGE_TAG)' \
	EXPECTED_VERSION='$(GIT_VERSION)' \
	RUST_CONTROLLER_ASSET='$(call rust_release_asset,$(IMAGE_HOST_PLATFORM),controller)' \
	RUST_AGENT_BINARY='$(call rust_release_asset,$(IMAGE_HOST_PLATFORM),agent)' \
	  "$(REPO_ROOT)/scripts/rust-controller-image-check.sh" --parity "$(IMAGE_TEST_IMAGE)"

# The negative controls of scripts/image-test.sh (scripts/image-test-controls.sh), on the host
# platform's prebuilt images, which make image-build-test leaves in the image store.
.PHONY: image-test-controls
image-test-controls: ## Run image-test.sh's negative controls on the host platform's prebuilt images
	$(foreach t,$(IMAGE_TEST_IMAGES),"$(REPO_ROOT)/scripts/image-test-controls.sh" --image "$(PREBUILT_IMAGE_$(t))" \
	  --platform "$(IMAGE_HOST_PLATFORM)" --binary "$(call rust_release_asset,$(IMAGE_HOST_PLATFORM),$(IMAGE_BIN_$(t)))" \
	  --expect-version "$(GIT_VERSION) $(GIT_COMMIT) $(BUILD_DATE)" &&) true

endif  # MK_LOCAL_IMAGE_TEST_INCLUDED
