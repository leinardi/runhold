#!/usr/bin/env bash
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
ifndef MK_LOCAL_RELEASE_INCLUDED
MK_LOCAL_RELEASE_INCLUDED := 1

# Local snippet (NOT part of make-common): the release's image packaging, rehearsed without GitHub
# (docs/internal/history/rust-port.md, M6 decision 8). scripts/release-images.sh holds the steps
# release.yaml runs; scripts/release-rehearsal.sh runs them between local registries: a fresh-runner
# recovery, an interrupted copy, the stop rows and the order refusals, each step logged passed or
# unverified.
#
# The release assets are built first with the rehearsal's stamps, in the release's format (the
# commit's first seven characters and its UTC commit date), since the smoke tier checks them.
# Needs Docker with buildx, the dhi.io login, QEMU for arm64, cosign, and Trivy for the scan gate
# (without it the scan is logged unverified).
REHEARSAL_VERSION ?= v0.0.0
REHEARSAL_COMMIT  ?= $(shell git rev-parse HEAD | cut -c1-7)
REHEARSAL_DATE    ?= $(shell TZ=UTC git log -1 --format=%cd --date=format-local:%Y-%m-%dT%H:%M:%SZ)

.PHONY: release-rehearsal
release-rehearsal: ## Rehearse the release's image packaging between local registries (Docker, dhi.io, cosign)
	$(MAKE) --no-print-directory rust-release-dist GIT_VERSION="$(REHEARSAL_VERSION)" \
	  GIT_COMMIT="$(REHEARSAL_COMMIT)" BUILD_DATE="$(REHEARSAL_DATE)"
	REHEARSAL_VERSION="$(REHEARSAL_VERSION)" REHEARSAL_COMMIT="$(REHEARSAL_COMMIT)" \
	REHEARSAL_DATE="$(REHEARSAL_DATE)" "$(REPO_ROOT)/scripts/release-rehearsal.sh"

endif  # MK_LOCAL_RELEASE_INCLUDED
