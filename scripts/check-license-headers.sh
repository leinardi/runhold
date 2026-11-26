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
# Licence header checker.
#
# Runhold is GPL-3.0-or-later, and every source file says so in its own header. This fails on any
# tracked source file whose first lines do not carry the Runhold notice with the "or (at your
# option) any later version" grant, so a header copied from a GPL-3.0-only project, or from another
# project altogether, is caught as surely as a missing one.
#
# Governed: Go, Rust, shell, SQL, TypeScript, JavaScript and Vue sources, Dockerfiles, the Makefile,
# the repo-local .mk fragments, and the Rust configuration files by name (Cargo.toml, clippy.toml,
# deny*.toml, rustfmt.toml, rust-toolchain.toml, .cargo/config.toml). Exempt, each for a stated
# reason: the make-common files the bootstrap fetches (upstream, named in the Makefile's
# MK_COMMON_FILES) and the bootstrap script itself (make-common's own header), generated code
# (sqlc's internal/db/sqlcgen, the OpenAPI types), the shadcn-vue components (generated from
# upstream templates), the vendored skills pinned in skills-lock.json and the design-system export
# under docs/design_system. Runhold's own skills are governed like any source.
#
# A file adapted from a sibling project says so below the notice, in one line of a fixed shape
# (docs/rust-port.md, Licence and provenance):
#
#   Adapted from <repo>/<path> at <commit>, originally <licence>, Copyright (c) <year> Roberto Leinardi.
#
# with the source's licence, GPL-3.0-or-later, Apache-2.0 or MIT. Any line in the header window
# that starts with "Adapted from" must have that shape, so a provenance line without its commit or
# with a licence the source does not carry fails like a missing header.

set -euo pipefail

usage() {
	cat <<'EOF'
Usage: scripts/check-license-headers.sh

Checks every tracked source file for the Runhold GPL-3.0-or-later header and lists the files
that lack it. Run from anywhere inside the repository.
EOF
}

if [[ $# -gt 0 ]]; then
	usage >&2
	exit 2
fi

cd "$(git rev-parse --show-toplevel)"

# How many leading lines the header and its provenance line must sit in: a shebang and a blank
# line may precede the notice.
HEADER_WINDOW=30

# The provenance line, once its comment marker (#, //, //!, /* or *) is stripped.
PROVENANCE_RE='^Adapted from [^[:space:]]+/[^[:space:]]+ at [0-9a-f]{7,40}, originally (GPL-3\.0-or-later|Apache-2\.0|MIT), Copyright \(c\) [0-9]{4} Roberto Leinardi\.$'

REQUIRED_LINES=(
	"This file is part of Runhold."
	"Copyright (c) "
	"it under the terms of the GNU General Public License as published by"
	"the Free Software Foundation, either version 3 of the License, or"
	"(at your option) any later version."
)

# Path prefixes and exact paths that are not Runhold's own source.
EXEMPT_PREFIXES=(
	".agents/skills/fallow/"
	".agents/skills/vue-best-practices/"
	".agents/skills/vue-router-best-practices/"
	".agents/skills/vue-testing-best-practices/"
	"docs/design_system/"
	"internal/db/sqlcgen/"
	"web/src/components/ui/"
)
EXEMPT_PATHS=(
	"scripts/bootstrap-mk-common.sh"
	"web/src/api/types.gen.ts"
)

# The shared make fragments, read from the Makefile so the list cannot drift from what the
# bootstrap actually fetches: the value of MK_COMMON_FILES :=, over its backslash continuation
# lines too, as make reads it.
mk_common_files() {
	awk '
		/^MK_COMMON_FILES[[:space:]]*:=/ {
			sub(/^MK_COMMON_FILES[[:space:]]*:=[[:space:]]*/, "")
			reading = 1
		}
		reading {
			more = sub(/\\$/, "")
			printf "%s ", $0
			if (!more) exit
		}
	' Makefile
}

is_governed() {
	local path="$1" base
	base="${path##*/}"

	case "${path}" in
	*.go | *.rs | *.sh | *.sql | *.ts | *.tsx | *.mts | *.cts | *.js | *.mjs | *.cjs | *.vue | .mk/*.mk)
		return 0
		;;
	.cargo/config.toml | */.cargo/config.toml)
		return 0
		;;
	esac

	case "${base}" in
	Makefile | Dockerfile | *.Dockerfile)
		return 0
		;;
	Cargo.toml | clippy.toml | deny*.toml | rustfmt.toml | rust-toolchain.toml)
		return 0
		;;
	esac

	return 1
}

is_exempt() {
	local path="$1" entry

	for entry in "${EXEMPT_PREFIXES[@]}"; do
		if [[ ${path} == "${entry}"* ]]; then
			return 0
		fi
	done

	for entry in "${EXEMPT_PATHS[@]}"; do
		if [[ ${path} == "${entry}" ]]; then
			return 0
		fi
	done

	for entry in ${COMMON_FILES}; do
		if [[ ${path} == ".mk/${entry}" ]]; then
			return 0
		fi
	done

	return 1
}

has_header() {
	local path="$1" head line
	head="$(head -n "${HEADER_WINDOW}" -- "${path}")"

	for line in "${REQUIRED_LINES[@]}"; do
		if [[ ${head} != *"${line}"* ]]; then
			return 1
		fi
	done

	return 0
}

# Prints each line of the header window that starts a provenance line ("Adapted from") without
# the shape PROVENANCE_RE describes.
bad_provenance() {
	local path="$1" line text
	while IFS= read -r line; do
		text="${line#"${line%%[![:space:]]*}"}"
		text="${text#/\*}"
		text="${text#//!}"
		text="${text#//}"
		text="${text#\*}"
		text="${text#\#}"
		text="${text#"${text%%[![:space:]]*}"}"
		if [[ ${text} == "Adapted from"* ]] && ! [[ ${text} =~ ${PROVENANCE_RE} ]]; then
			printf '%s\n' "${text}"
		fi
	done < <(head -n "${HEADER_WINDOW}" -- "${path}")
}

COMMON_FILES="$(mk_common_files)"
missing=()
malformed=()
checked=0

while IFS= read -r -d '' path; do
	if ! is_governed "${path}" || is_exempt "${path}"; then
		continue
	fi

	# A tracked file deleted in the working tree is not this check's concern.
	if [[ ! -f ${path} ]]; then
		continue
	fi

	checked=$((checked + 1))

	if ! has_header "${path}"; then
		missing+=("${path}")
	fi

	bad="$(bad_provenance "${path}")"
	if [[ -n ${bad} ]]; then
		malformed+=("${path}: ${bad}")
	fi
done < <(git ls-files -z)

if [[ ${#malformed[@]} -gt 0 ]]; then
	echo "These files carry a provenance line without the required shape:" >&2
	printf '  %s\n' "${malformed[@]}" >&2
	echo "Write it as: Adapted from <repo>/<path> at <commit>, originally <GPL-3.0-or-later|Apache-2.0|MIT>, Copyright (c) <year> Roberto Leinardi." >&2
fi

if [[ ${#missing[@]} -gt 0 ]]; then
	echo "These files lack the Runhold GPL-3.0-or-later header:" >&2
	printf '  %s\n' "${missing[@]}" >&2
	echo "Copy the header from any Go or shell file (IntelliJ: the GNU GPLv3 copyright profile)." >&2
fi

if [[ ${#missing[@]} -gt 0 || ${#malformed[@]} -gt 0 ]]; then
	exit 1
fi

echo "License headers: ${checked} files checked, all carry the GPL-3.0-or-later header."
