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

.PHONY: verify-web
verify-web: web-lint web-test ## Verify the web code (ESLint, vue-tsc, Vitest)

.PHONY: rust-meta-tests
rust-meta-tests: ## Run the Rust meta-tests (the meta crate)
	$(CARGO) test --locked -p meta

.PHONY: verify
verify: verify-rust rust-test-testenv verify-web ## Verify everything: Rust (with the harness library's unit tests) and web

endif  # MK_LOCAL_VERIFY_INCLUDED
