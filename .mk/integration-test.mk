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
# Local snippet (NOT part of make-common): run integration tests against a
# live Docker daemon. Tests carry //go:build integration and exercise the
# controller or agent binary.
#
# Prerequisites: a running Docker daemon and the binaries from go-build.
#
# Override RUNHOLD_TEST_BINARY to use a custom binary:
#   make go-test-integration RUNHOLD_TEST_BINARY=/path/to/controller
#
# Override INTEGRATION_TIMEOUT to change the per-test timeout:
#   make go-test-integration INTEGRATION_TIMEOUT=240s
#
# Override RUN to select specific tests:
#   make go-test-integration RUN=TestController_SomeTest

INTEGRATION_TIMEOUT ?= 10m
INTEGRATION_PKG     ?= ./test/integration/...

# go test changes CWD to the package dir, so the binary path must be absolute.
export RUNHOLD_TEST_BINARY      ?= $(REPO_ROOT)/$(DIST_DIR)/controller
export RUNHOLD_TEST_PROVIDER    ?= dind
export RUNHOLD_TEST_MANAGERS    ?= 1
export RUNHOLD_TEST_WORKERS     ?= 2
export RUNHOLD_TEST_KEEP_ON_FAILURE ?= false

.PHONY: go-test-integration
go-test-integration: go-build ## Run integration tests (DinD provider — fast, requires Docker)
	$(GO) test \
	  -tags=integration \
	  -timeout=$(INTEGRATION_TIMEOUT) \
	  -v \
	  $(if $(RUN),-run $(RUN),) \
	  $(INTEGRATION_PKG)

# TestStats_NoCgroupAccounting skips in the ordinary run when the host cannot start its rootless
# engine (dockerd-rootless.sh, rootlesskit, newuidmap); this target makes that fixture mandatory,
# so a host that cannot run it fails instead of skipping.
.PHONY: go-test-integration-nocgroup
go-test-integration-nocgroup: go-build ## Run the cgroup-driver-none stats test, failing when its rootless engine cannot start
	RUNHOLD_TEST_REQUIRE_NOCGROUP=1 \
	$(GO) test \
	  -tags=integration \
	  -timeout=$(INTEGRATION_TIMEOUT) \
	  -v \
	  -run TestStats_NoCgroupAccounting \
	  $(INTEGRATION_PKG)

.PHONY: go-vet-integration
go-vet-integration: ## Static checks for the integration-tagged packages
	$(GO) vet -tags=integration $(GO_PKG)

.PHONY: go-test-integration-vm
go-test-integration-vm: go-build ## Run integration tests with real VMs (Multipass provider — requires multipass)
	RUNHOLD_TEST_PROVIDER=multipass \
	$(GO) test \
	  -tags=integration \
	  -timeout=$(INTEGRATION_TIMEOUT) \
	  -v \
	  $(if $(RUN),-run $(RUN),) \
	  $(INTEGRATION_PKG)

# Up already sweeps on its own, but only what is provably abandoned: older than
# RUNHOLD_TEST_STALE_AFTER (default 1h), not kept by RUNHOLD_TEST_KEEP_ON_FAILURE, and owned by a
# process on this host that is gone. This target is the unconditional version: every labelled
# container and network goes, kept ones and a running suite's included.
.PHONY: sweep-test-leaks
sweep-test-leaks: ## Remove every DinD container and network the integration tests created (kept and running ones too)
	docker ps -a --filter "label=runhold.it.envid" --format "{{.ID}}" | xargs -r docker rm -f; \
	docker network ls --filter "label=runhold.it.envid" --format "{{.ID}}" | xargs -r docker network rm; true
