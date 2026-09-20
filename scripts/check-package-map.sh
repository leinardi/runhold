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
# Package map checker.
#
# AGENTS.md carries a map of every package under internal/. A map is only worth reading if it is
# complete and current, and neither property survives by itself: a new package is added without a
# row, a deleted one keeps its row, and after a while the map describes a repository that no longer
# exists. This compares the table against the compiler's answer and fails both ways.
#
# The authoritative set is `go list` over internal/, with the integration build tag so packages that
# only build under it are still seen, minus two kinds of package that are deliberately unmapped:
# generated code, which nobody here wrote, and test-only helpers, which are scaffolding rather than
# architecture. Both are listed explicitly below rather than pattern-matched, so adding one is a
# decision someone made on purpose.
#
# The table lives between the package-map markers in AGENTS.md. Its first column is the path
# relative to internal/, and a trailing "/*" covers a whole subtree: `api/*` maps every package
# under internal/api. A subtree row that covers nothing is as stale as a missing package, and fails
# the same way.

set -euo pipefail

DOC_FILE="${PACKAGE_MAP_DOC:-AGENTS.md}"
MARKER_START="<!-- package-map start -->"
MARKER_END="<!-- package-map end -->"

# Packages the map deliberately does not carry.
#
# db/sqlcgen is generated from the queries; the rest are helpers that exist only so tests can be
# written, and a map of them would describe the test suite rather than the product.
EXCLUDED_PACKAGES=(
	"db/sqlcgen"
	"api/apitest"
	"api/resourceremove/resourceremovetest"
	"audit/audittest"
	"consumers/consumerstest"
	"db/dbtest"
	"logtest"
	"testsync"
)

usage() {
	cat <<'EOF'
Usage: scripts/check-package-map.sh

Compares the package map in AGENTS.md against `go list` over internal/, and fails on a package
with no row or a row naming a package that no longer exists.
EOF
}

# is_excluded answers whether a package is one the map deliberately omits.
is_excluded() {
	local package="$1" excluded

	for excluded in "${EXCLUDED_PACKAGES[@]}"; do
		if [[ $package == "$excluded" ]]; then
			return 0
		fi
	done

	return 1
}

# actual_packages prints every mapped package, one per line, sorted.
#
# The listing is captured rather than piped in: a process substitution's failure is invisible to
# errexit, and a go that is missing from the hook's PATH would otherwise look exactly like a
# repository whose every package had been deleted -- fifty stale rows and advice to remove them.
actual_packages() {
	local package listed

	if ! listed="$(go list -tags=integration ./internal/... 2>&1)"; then
		printf 'go list failed, so there is nothing to compare the map against:\n%s\n' \
			"$listed" >&2
		return 1
	fi

	# The module path is not spelled out here: everything after the first "/internal/" is the path
	# the map's first column holds, whatever the module is called. A listed path without that
	# segment is not something this map describes.
	while IFS= read -r package; do
		[[ $package == */internal/* ]] || continue

		package="${package#*/internal/}"

		is_excluded "$package" && continue

		printf '%s\n' "$package"
	done < <(printf '%s\n' "$listed" | LC_ALL=C sort)
}

# mapped_rows prints the first column of every table row between the markers, sorted.
#
# A row is a line starting with "|" whose first cell is a backquoted path; the header and its
# separator are not, so they filter themselves out.
mapped_rows() {
	awk -v start="$MARKER_START" -v end="$MARKER_END" '
		index($0, start) { inside = 1; next }
		index($0, end)   { inside = 0; next }
		!inside { next }
		/^\|/ {
			line = $0
			sub(/^\|[[:space:]]*/, "", line)
			if (substr(line, 1, 1) != "`") next
			line = substr(line, 2)
			cell = substr(line, 1, index(line, "`") - 1)
			if (cell != "") print cell
		}
	' "$DOC_FILE" | LC_ALL=C sort
}

# covers answers whether one row covers one package.
covers() {
	local row="$1" package="$2"

	if [[ $row == "$package" ]]; then
		return 0
	fi

	if [[ $row == */\* && $package == "${row%/\*}"/* ]]; then
		return 0
	fi

	return 1
}

main() {
	case "${1-}" in
	-h | --help)
		usage
		return 0
		;;
	"") ;;
	*)
		printf 'unknown argument: %s\n\n' "$1" >&2
		usage >&2
		return 2
		;;
	esac

	if ! grep -qF -- "$MARKER_START" "$DOC_FILE" || ! grep -qF -- "$MARKER_END" "$DOC_FILE"; then
		printf '%s has no package-map markers, so there is no table to check.\n' "$DOC_FILE" >&2
		return 1
	fi

	local packages rows failed=0
	packages="$(actual_packages)" || return 1
	rows="$(mapped_rows)"

	if [[ -z $rows ]]; then
		printf 'the package map in %s has no rows between its markers.\n' "$DOC_FILE" >&2
		return 1
	fi

	if [[ -z $packages ]]; then
		printf 'go list reported no packages under internal/, which is not a map problem.\n' >&2
		return 1
	fi

	local package row covered

	while IFS= read -r package; do
		[[ -n $package ]] || continue
		covered=0

		while IFS= read -r row; do
			[[ -n $row ]] || continue

			if covers "$row" "$package"; then
				covered=1
				break
			fi
		done <<<"$rows"

		if ((covered == 0)); then
			printf 'internal/%s: no row in the package map\n' "$package" >&2
			failed=1
		fi
	done <<<"$packages"

	while IFS= read -r row; do
		[[ -n $row ]] || continue
		covered=0

		while IFS= read -r package; do
			[[ -n $package ]] || continue

			if covers "$row" "$package"; then
				covered=1
				break
			fi
		done <<<"$packages"

		if ((covered == 0)); then
			printf '%s: row in the package map covers no package that exists\n' "$row" >&2
			failed=1
		fi
	done <<<"$rows"

	if ((failed != 0)); then
		printf '\nThe package map in %s and internal/ disagree. Add, remove or rename the rows\n' \
			"$DOC_FILE" >&2
		printf 'named above, between the package-map markers. A package that is genuinely not\n' >&2
		printf 'worth mapping -- generated code, a test-only helper -- goes in EXCLUDED_PACKAGES\n' >&2
		printf 'in scripts/check-package-map.sh, which is a decision a reviewer can see.\n' >&2
		return 1
	fi

	return 0
}

main "$@"
