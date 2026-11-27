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

# Local snippet (NOT part of make-common): the shipped container images' checks.
#
# The controller image's acceptance (scripts/rust-controller-image-check.sh): what the image adds
# to the controller's runtime needs. Two modes (M6 decision 9): this target's --source-build holds
# the runtime image to its own --target build export, and rust-controller-image-parity's --parity
# runs the identity, zoneinfo and trust-root checks on the prebuilt image, as the full image tier's
# extra step, each against its expected value. Every input reaches the script through its
# environment, as docker-run's do.
.PHONY: rust-controller-image-check
rust-controller-image-check: docker-build-controller rust-test-agent-build ## Build the controller runtime image and hold its binary to its build stage (requires Docker and the network)
	RUST_CONTROLLER_IMAGE='$(IMAGE_NAME_controller):$(IMAGE_TAG)' \
	RUST_CONTROLLER_DOCKERFILE='$(DOCKERFILE_controller)' \
	EXPECTED_VERSION='$(GIT_VERSION)' \
	RUST_AGENT_BINARY='$(REPO_ROOT)/target/release/agent' \
	  "$(REPO_ROOT)/scripts/rust-controller-image-check.sh" --source-build

# The prebuilt images' tiers (scripts/image-test.sh, through make-common's image.mk): build the
# release assets first, then build and test every image, or one, for the host or another platform:
#
#   make rust-release-dist
#   make image-build-test                                                   # amd64, full tier
#   make image-build-test IMAGE_PLATFORM=linux/arm64 IMAGE_TEST_TIER=reduced # arm64, under QEMU
#   make image-build-test-agent                                             # one image
#   make image-test-controls                                                # the negative controls
#
# image.mk's targets cover the three images (the Makefile's split, M6 decision 4).
IMAGE_TEST_IMAGES := controller agent agent-compose

# The agents' full tier runs each agent beside the prebuilt controller of the same platform, so
# their tests build it first, whichever way they are reached: make image-build-test-agent alone
# builds the controller too. The script finds it by its tag.
.PHONY: image-test-agent image-test-agent-compose
image-test-agent: image-build-prebuilt-controller
image-test-agent-compose: image-build-prebuilt-controller
export IMAGE_TEST_CONTROLLER_IMAGE = $(PREBUILT_IMAGE_controller)

# The full tier's extra step (image.mk's IMAGE_TEST_FULL_EXTRA, run on every image the full tier
# passes): the controller's parity checks on the controller's prebuilt image only. An agent image
# has none, and any other image is refused, so a renamed tag cannot skip the controller's.
IMAGE_TEST_FULL_EXTRA = image-test-full-extra IMAGE_TEST_IMAGE=$(IMAGE_TEST_IMAGE)

.PHONY: image-test-full-extra
image-test-full-extra: ## The full tier's extra step for IMAGE_TEST_IMAGE (image.mk runs it)
	@case "$(IMAGE_TEST_IMAGE)" in \
	  "$(PREBUILT_IMAGE_controller)") \
	    $(MAKE) --no-print-directory rust-controller-image-parity IMAGE_TEST_IMAGE="$(IMAGE_TEST_IMAGE)" ;; \
	  "$(PREBUILT_IMAGE_agent)"|"$(PREBUILT_IMAGE_agent-compose)") \
	    echo "image-test-full-extra: $(IMAGE_TEST_IMAGE) is an agent image; the parity checks are the controller's" ;; \
	  *) echo "image-test-full-extra: '$(IMAGE_TEST_IMAGE)' is not a prebuilt image" >&2; exit 1 ;; \
	esac

# The parity checks on a prebuilt controller image (IMAGE_TEST_IMAGE), against the host platform's
# release assets: its binary must be the controller asset, and the agent asset collects the
# trust-roots container.
.PHONY: rust-controller-image-parity
rust-controller-image-parity: ## Run the controller's parity checks on the prebuilt image IMAGE_TEST_IMAGE (requires Docker and the network)
	@test -n "$(IMAGE_TEST_IMAGE)" || { echo "rust-controller-image-parity needs IMAGE_TEST_IMAGE, a prebuilt controller image" >&2; exit 1; }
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
