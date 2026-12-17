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
#
#
# Decides which of CI's jobs a run needs, as three GITHUB_OUTPUT lines:
#
#   heavy  the image builds (ci.yaml's image and compose-tool-pins) and the black-box suite
#          (integration.yaml's suite). False when a pull request changes nothing but documentation
#          (docs/, any .md file) or the web UI (web/).
#   code   ci.yaml's rust and web. False when a pull request changes nothing but documentation that
#          neither job reads: docs/ without docs/design_system/ (web/parity reads the snapshot), and
#          .md files outside the crates and web/.
#   deps   ci.yaml's audit. True when a pull request changes anything the audit reads or is run by.
#          False on a push and a dispatch: the release runs its own audit, and scheduled-scan.yaml
#          audits main every day.
#
# Usage: scripts/ci-changes.sh <event> [<base sha> <head sha>]
#
# The SHAs are the event's own pull_request.base.sha and head.sha, so a rerun judges the revision it
# tests and not what the pull request has become since. The caller needs the full history. Anything
# this script cannot judge (an unknown event, a SHA it cannot diff, an empty diff) needs every job.
#

set -euo pipefail

decide() {
	printf 'heavy=%s\ncode=%s\ndeps=%s\n' "$1" "$2" "$3"
	exit 0
}

everything() {
	echo "ci-changes: $1: every job runs" >&2
	decide true true true
}

event="${1:-}"
base="${2:-}"
head="${3:-}"

case "${event}" in
push | workflow_dispatch) decide true true false ;;
pull_request) ;;
*) everything "unknown event '${event}'" ;;
esac

if [[ ! "${base}" =~ ^[0-9a-f]{40}$ || ! "${head}" =~ ^[0-9a-f]{40}$ ]]; then
	everything "no base and head SHA"
fi

paths="$(mktemp)"
trap 'rm -f "${paths}"' EXIT

# From the merge base, so what main gained since the branch was cut does not count. --no-renames
# lists a rename by both its paths; -z keeps any file name whole.
if ! git diff --no-renames --name-only -z "${base}...${head}" -- >"${paths}"; then
	everything "cannot diff ${base}...${head}"
fi
if [[ ! -s "${paths}" ]]; then
	everything "an empty diff"
fi

heavy=false
code=false
deps=false
while IFS= read -r -d '' path; do
	case "${path}" in
	docs/* | web/* | *.md) ;;
	*) heavy=true ;;
	esac
	case "${path}" in
	docs/design_system/*) code=true ;;
	docs/*) ;;
	crates/* | contract/* | testenv/* | meta/* | web/*) code=true ;;
	*.md) ;;
	*) code=true ;;
	esac
	case "${path}" in
	Cargo.toml | */Cargo.toml | Cargo.lock | deny*.toml | rust-toolchain.toml | \
		.cargo/config | .cargo/config.toml | \
		web/package.json | web/package-lock.json | web/npm-shrinkwrap.json | web/.npmrc | \
		.npm-audit-exceptions | scripts/npm-audit.mjs | Makefile | .mk/* | scripts/bootstrap-mk-common.sh | \
		.github/workflows/ci.yaml | scripts/ci-changes.sh) deps=true ;;
	esac
done <"${paths}"

decide "${heavy}" "${code}" "${deps}"
