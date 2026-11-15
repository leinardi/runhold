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
# The meta-tests under test/ read the repository's dotfiles, workflows and Dockerfiles, which the
# test cache cannot see, so this target is the run the meta-tests commit hook makes, with -count=1.
# It still installs the pinned golangci-lint into a versioned, gitignored directory and puts it
# first on PATH, though no meta-test drives the linter any more.
GOLANGCI_LINT_VERSION ?= v2.15.0
GOLANGCI_LINT_DIR := $(REPO_ROOT)/.cache/tools/golangci-lint-$(GOLANGCI_LINT_VERSION)

$(GOLANGCI_LINT_DIR)/golangci-lint:
	GOBIN="$(GOLANGCI_LINT_DIR)" $(GO) install github.com/golangci/golangci-lint/v2/cmd/golangci-lint@$(GOLANGCI_LINT_VERSION)

.PHONY: meta-tests
meta-tests: $(GOLANGCI_LINT_DIR)/golangci-lint ## Run the meta-tests under test/
	PATH="$(GOLANGCI_LINT_DIR):$$PATH" $(GO) test -count=1 ./test/...

.PHONY: verify-go
verify-go: go-build go-test go-vet go-vet-integration go-vet-image go-lint meta-tests ## Verify backend: build + unit tests (race) + vet (untagged, integration, image) + lint + meta-tests

.PHONY: verify-web
verify-web: web-lint web-test ## Verify the web code (ESLint, vue-tsc, Vitest)

.PHONY: rust-meta-tests
rust-meta-tests: ## Run the Rust meta-tests (the meta crate)
	$(CARGO) test --locked -p meta

.PHONY: verify
verify: verify-go verify-rust rust-test-testenv verify-web ## Verify everything: Go, Rust (with the harness library's unit tests) and web

endif  # MK_LOCAL_VERIFY_INCLUDED
