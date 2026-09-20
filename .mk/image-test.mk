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
