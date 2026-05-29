# Local snippet (NOT part of make-common): run integration tests against a
# live Docker daemon. Tests carry //go:build integration and exercise the
# controller or agent binary.
#
# Prerequisites: a running Docker daemon and the binaries from go-build.
#
# Override DRIFTLOCK_TEST_BINARY to use a custom binary:
#   make go-test-integration DRIFTLOCK_TEST_BINARY=/path/to/controller
#
# Override INTEGRATION_TIMEOUT to change the per-test timeout:
#   make go-test-integration INTEGRATION_TIMEOUT=240s
#
# Override RUN to select specific tests:
#   make go-test-integration RUN=TestController_SomeTest

INTEGRATION_TIMEOUT ?= 120s
INTEGRATION_PKG     ?= ./test/integration/...

# go test changes CWD to the package dir, so the binary path must be absolute.
export DRIFTLOCK_TEST_BINARY ?= $(REPO_ROOT)/$(DIST_DIR)/controller

.PHONY: go-test-integration
go-test-integration: go-build ## Run integration tests against a live Docker daemon (requires Docker)
	$(GO) test \
	  -tags=integration \
	  -timeout=$(INTEGRATION_TIMEOUT) \
	  -v \
	  $(if $(RUN),-run $(RUN),) \
	  $(INTEGRATION_PKG)
