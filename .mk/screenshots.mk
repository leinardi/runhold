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

ifndef MK_LOCAL_SCREENSHOTS_INCLUDED
MK_LOCAL_SCREENSHOTS_INCLUDED := 1

# Local snippet (NOT part of make-common): the documentation site's screenshots of the console,
# taken by web/playwright.screenshots.config.ts from the demo build (VITE_DEMO=1) in the light and
# the dark theme. Uses the Chromium of demo-parity-browsers (parity.mk), installed when missing;
# optipng, when installed, then shrinks the PNGs without loss. locale-screenshots takes the whole
# console in one language the same way, for reviewing its translation: never committed.

SCREENSHOTS_DIR ?= $(REPO_ROOT)/docs/assets/screenshots

.PHONY: docs-screenshots
docs-screenshots: demo-parity-browsers ## Regenerate the docs site's console screenshots into docs/assets/screenshots
	SCREENSHOTS_DIR="$(SCREENSHOTS_DIR)" npm --prefix "$(WEB_DIR)" run screenshots
	@if command -v optipng >/dev/null; then optipng -quiet -o2 "$(SCREENSHOTS_DIR)"/*.png; \
	  else echo "optipng not installed: the PNGs are left as Chromium wrote them" >&2; fi

LOCALE_SCREENSHOTS_DIR ?= $(WEB_DIR)/test-results/locales

.PHONY: locale-screenshots
locale-screenshots: demo-parity-browsers ## Screenshot the console in one language (LOCALE=it) into web/test-results/locales
	$(if $(LOCALE),,$(error LOCALE is not set: make locale-screenshots LOCALE=it))
	out="$$(realpath -m -- "$(LOCALE_SCREENSHOTS_DIR)/$(LOCALE)")" && \
	  SCREENSHOTS_DIR="$$out" SCREENSHOTS_LOCALE="$(LOCALE)" npm --prefix "$(WEB_DIR)" run screenshots:locale

endif  # MK_LOCAL_SCREENSHOTS_INCLUDED
