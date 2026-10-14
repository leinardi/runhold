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
.PHONY: verify-go
verify-go: go-build go-test go-vet go-vet-integration go-vet-image go-lint ## Verify backend: build + unit tests (race) + vet (untagged, integration, image) + lint

.PHONY: verify-web
verify-web: web-lint web-test ## Verify the web code (ESLint, vue-tsc, Vitest)

.PHONY: verify
verify: verify-go verify-web ## Verify everything: backend + web

endif  # MK_LOCAL_VERIFY_INCLUDED
