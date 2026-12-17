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
# What this is and is not. npm audit reads the lockfile, so it answers "does a vulnerable version
# appear in the graph" for the frontend; cargo-deny (rust-deny, rust.mk) answers the same question
# for the Rust workspace from Cargo.lock, against the RustSec advisory database.
#
# Both need the network. The pre-commit hooks run these same targets, but only when the dependency
# files themselves change; this target is the one that is run deliberately, and it is a mandatory
# step of the milestone health audit and of the go-public checklist rather than something to
# remember.

# The level at which npm audit fails. high and above is what gets acted on; a moderate advisory in
# a build-time devDependency is not worth failing a commit over.
NPM_AUDIT_LEVEL ?= high

# The advisories the web audit accepts: each one by ID, with its reason and an expiry, for build and
# test tooling only. npm audit cannot accept a single advisory, so scripts/npm-audit.mjs runs it and
# applies this file; the file header lists everything the script refuses.
NPM_AUDIT_EXCEPTIONS ?= $(REPO_ROOT)/.npm-audit-exceptions

.PHONY: audit-deps
audit-deps: audit-deps-web rust-deny ## Scan web and Rust dependencies for known vulnerabilities (network required)

# rust-deny without the advisories: what only a change of this repository can fail, and no network.
# CI's rust job runs it, so a newly published advisory fails the audit and not every pull request.
.PHONY: rust-deny-static
rust-deny-static: ## Check the Rust dependencies' licences, bans and sources (cargo-deny without advisories)
	$(CARGO) deny $(RUST_DENY_ARGS) check bans licenses sources

.PHONY: audit-deps-web
audit-deps-web: ## Run npm audit for the web workspace, with the accepted advisories applied
	node "$(REPO_ROOT)/scripts/npm-audit.mjs" "$(REPO_ROOT)/web" $(NPM_AUDIT_LEVEL) "$(NPM_AUDIT_EXCEPTIONS)"

endif  # MK_LOCAL_AUDIT_DEPS_INCLUDED
