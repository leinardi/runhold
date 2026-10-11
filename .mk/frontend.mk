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

ifndef MK_LOCAL_FRONTEND_INCLUDED
MK_LOCAL_FRONTEND_INCLUDED := 1

FRONTEND_DIR := $(REPO_ROOT)/web

.PHONY: frontend-install
frontend-install: ## Install frontend npm dependencies
	cd "$(FRONTEND_DIR)" && npm install

# Alias rather than a second npm audit line: one question deserves one answer, at one threshold.
# The real target lives in audit-deps.mk alongside the Go half.
.PHONY: frontend-audit
frontend-audit: audit-deps-web ## Audit frontend npm dependencies for vulnerabilities (alias of audit-deps-web)

.PHONY: frontend-update
frontend-update: ## Update frontend npm dependencies within declared version ranges
	cd "$(FRONTEND_DIR)" && npm update

.PHONY: frontend-dev
frontend-dev: ## Start Vite dev server (http://localhost:5173)
	cd "$(FRONTEND_DIR)" && npm run dev

.PHONY: frontend-demo
frontend-demo: frontend-install ## Start Vite dev server with demo data (http://localhost:5173)
	cd "$(FRONTEND_DIR)" && npm run dev:demo

.PHONY: frontend-build
frontend-build: ## Build frontend for production (outputs to web/dist/)
	cd "$(FRONTEND_DIR)" && npm run build

.PHONY: frontend-lint
frontend-lint: ## Run ESLint on frontend source
	cd "$(FRONTEND_DIR)" && npm run lint

.PHONY: frontend-typecheck
frontend-typecheck: ## Run TypeScript type check on frontend source
	cd "$(FRONTEND_DIR)" && npm run typecheck

.PHONY: api-types
api-types: ## Regenerate TypeScript types from api/openapi.yaml
	cd "$(FRONTEND_DIR)" && npx openapi-typescript "$(REPO_ROOT)/api/openapi.yaml" -o src/api/types.gen.ts

# Production binary: build the SPA first so web/dist/ is populated for go:embed.
.PHONY: build
build: frontend-build go-build ## Build frontend + controller binary (production)

endif  # MK_LOCAL_FRONTEND_INCLUDED
