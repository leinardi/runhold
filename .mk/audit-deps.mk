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

ifndef MK_LOCAL_AUDIT_DEPS_INCLUDED
MK_LOCAL_AUDIT_DEPS_INCLUDED := 1

# Local snippet (NOT part of make-common): check the dependencies this repository ships against
# known vulnerabilities, with the tools their own ecosystems publish.
#
# What this is and is not. govulncheck is source-aware: it reports a vulnerable module only when
# the build actually reaches the affected symbol, so it answers "is this repository exposed", not
# "does a vulnerable version appear in the graph". npm audit is the opposite - it reads the
# lockfile, so it answers the graph question for the frontend.
#
# Both need the network, and govulncheck over every package is far too slow to run on every Go
# change. The pre-commit hooks run these same targets, but only when the dependency files
# themselves change; this target is the one that is run deliberately, and it is a mandatory step of
# the milestone health audit and of the go-public checklist rather than something to remember.
#
# The version is pinned so two runs mean the same thing. Bump it deliberately.

GOVULNCHECK_VERSION ?= v1.8.0
GOVULNCHECK        ?= golang.org/x/vuln/cmd/govulncheck@$(GOVULNCHECK_VERSION)

# The level at which npm audit fails. high and above is what gets acted on; a moderate advisory in
# a build-time devDependency is not worth failing a commit over.
NPM_AUDIT_LEVEL ?= high

# The advisories the web audit accepts: each one by ID, with its reason and an expiry, for build and
# test tooling only. npm audit cannot accept a single advisory, so scripts/npm-audit.mjs runs it and
# applies this file; the file header lists everything the script refuses.
NPM_AUDIT_EXCEPTIONS ?= $(REPO_ROOT)/.npm-audit-exceptions

.PHONY: audit-deps
audit-deps: audit-deps-go audit-deps-web audit-deps-scripts rust-deny ## Scan Go, web and Rust dependencies for known vulnerabilities (network required)

.PHONY: audit-deps-go
# -test: test packages are entry points too, so a vulnerable API reached only from a test is still
# reported.
audit-deps-go: ## Run the pinned govulncheck over every Go package, tests included
	$(GO) run $(GOVULNCHECK) -test ./...

.PHONY: audit-deps-web
audit-deps-web: ## Run npm audit for the web workspace, with the accepted advisories applied
	node "$(REPO_ROOT)/scripts/npm-audit.mjs" "$(REPO_ROOT)/web" $(NPM_AUDIT_LEVEL) "$(NPM_AUDIT_EXCEPTIONS)"

# Kept out of the commit hooks on purpose. scripts/ is a gitignored npm root that exists only once
# the Playwright screenshot tooling has been installed locally, so its advisories are machine-local
# state: gating a commit on them would refuse a change no committed file can fix, and would refuse
# it on one developer's machine and not another's. Skipping it is normal, failing on it is not.
.PHONY: audit-deps-scripts
audit-deps-scripts: ## Run npm audit for the gitignored local scripts root, when it is installed
	@if [ -f "$(REPO_ROOT)/scripts/package-lock.json" ]; then \
	  echo "[audit-deps] scripts/"; \
	  npm --prefix "$(REPO_ROOT)/scripts" audit --audit-level=$(NPM_AUDIT_LEVEL); \
	else \
	  echo "[audit-deps] scripts/ has no lockfile installed, skipping"; \
	fi

endif  # MK_LOCAL_AUDIT_DEPS_INCLUDED
