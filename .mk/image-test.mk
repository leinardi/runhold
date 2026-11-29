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
# The prebuilt images' tiers (scripts/image-test.sh, through make-common's image.mk): build the
# release assets first, then build and test every image, or one, for the host or another platform:
#
#   make rust-release-dist
#   make image-build-test                                                   # amd64, full tier
#   make image-build-test IMAGE_PLATFORM=linux/arm64 IMAGE_TEST_TIER=reduced # arm64, under QEMU
#   make image-build-test-agent                                             # one image
#   make image-test-controls                                                # the negative controls
#   make image-source-check                     # the controller's runtime image against its build stage
#
# image.mk's targets cover the three images, the Makefile's DOCKER_TARGETS.
IMAGE_TEST_IMAGES := controller agent agent-compose

# The agents' full tier runs each agent beside the prebuilt controller of the same platform, so
# their tests build it first, whichever way they are reached: make image-build-test-agent alone
# builds the controller too. The script finds it by its tag.
.PHONY: image-test-agent image-test-agent-compose
image-test-agent: image-build-prebuilt-controller
image-test-agent-compose: image-build-prebuilt-controller
export IMAGE_TEST_CONTROLLER_IMAGE = $(PREBUILT_IMAGE_controller)

# The controller's full tier also proves the identity of the image's binary and of the agent asset
# that collects its trust-roots container (scripts/image-test.sh), both of the host's platform,
# the only one the full tier runs on.
export IMAGE_TEST_AGENT_BINARY = $(call rust_release_asset,$(IMAGE_HOST_PLATFORM),agent)

# The source build (scripts/image-test.sh --source-build): the controller's runtime image, which a
# local build makes, holds the binary its own build stage exports with --target build from the same
# inputs, byte for byte, in the reduced tier. It never runs on a prebuilt image, which the tiers
# hold to dist/, and builds nothing else.
export IMAGE_TEST_CONTROLLER_DOCKERFILE = $(REPO_ROOT)/$(DOCKERFILE_controller)

.PHONY: image-source-check
image-source-check: docker-build-controller ## Build the controller runtime image and hold its binary to its build stage (requires Docker and the network)
	"$(IMAGE_TEST_SCRIPT)" --tier reduced --source-build "$(IMAGE_TEST_CONTROLLER_DOCKERFILE)" \
	  --image "$(IMAGE_NAME_controller):$(IMAGE_TAG)" --platform "$(IMAGE_HOST_PLATFORM)" \
	  --expect-version "$(GIT_VERSION) $(GIT_COMMIT) $(BUILD_DATE)"

# The negative controls of scripts/image-test.sh (scripts/image-test-controls.sh), on the host
# platform's prebuilt images, which make image-build-test leaves in the image store. The
# controller's include the source build's, which builds the controller's build stage. The controls
# take the stamps from each image's labels, not from this make run, whose BUILD_DATE is a new
# clock reading unless it is passed (finding 257).
.PHONY: image-test-controls
image-test-controls: ## Run image-test.sh's negative controls on the host platform's prebuilt images
	$(foreach t,$(IMAGE_TEST_IMAGES),"$(REPO_ROOT)/scripts/image-test-controls.sh" --image "$(PREBUILT_IMAGE_$(t))" \
	  --platform "$(IMAGE_HOST_PLATFORM)" --binary "$(call rust_release_asset,$(IMAGE_HOST_PLATFORM),$(IMAGE_BIN_$(t)))" &&) true

endif  # MK_LOCAL_IMAGE_TEST_INCLUDED
