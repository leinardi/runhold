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

ifndef MK_LOCAL_VERIFY_INCLUDED
MK_LOCAL_VERIFY_INCLUDED := 1

# Umbrella validation targets — one command per area for fast agent/CI feedback.

# go-vet sees only untagged files. The integration- and image-tagged packages are vetted on their
# own, so a Go change that breaks them fails here and not first on a machine with Docker. go-lint is
# make-common's: the golangci-lint pre-commit hook over the whole module, at the hook's pin.
# The meta-tests under test/ drive golangci-lint, and toolgate skips a test whose tool is missing
# unless RUNHOLD_REQUIRE_TOOLS=1. This target is the strict run the meta-tests commit hook makes:
# it installs the pinned golangci-lint into a versioned, gitignored directory once and puts it
# first on PATH, so the run cannot skip and cannot pick up another version. -count=1 because
# test/docs lists the Markdown it checks through git ls-files, which the test cache cannot see.
GOLANGCI_LINT_VERSION ?= v2.15.0
GOLANGCI_LINT_DIR := $(REPO_ROOT)/.cache/tools/golangci-lint-$(GOLANGCI_LINT_VERSION)

$(GOLANGCI_LINT_DIR)/golangci-lint:
	GOBIN="$(GOLANGCI_LINT_DIR)" $(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

.PHONY: meta-tests
meta-tests: $(GOLANGCI_LINT_DIR)/golangci-lint ## Run the meta-tests under test/ strictly, with the pinned golangci-lint
	PATH="$(GOLANGCI_LINT_DIR):$$PATH" RUNHOLD_REQUIRE_TOOLS=1 $(GO) test -count=1 ./test/...

.PHONY: verify-go
verify-go: go-build go-test go-vet go-vet-integration go-vet-image go-lint meta-tests ## Verify backend: build + unit tests (race) + vet (untagged, integration, image) + lint + meta-tests

.PHONY: verify-web
verify-web: web-lint web-test ## Verify the web code (ESLint, vue-tsc, Vitest)

.PHONY: verify
verify: verify-go verify-web ## Verify everything: backend + web

endif  # MK_LOCAL_VERIFY_INCLUDED
