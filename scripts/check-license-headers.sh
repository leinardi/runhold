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
# Governed: Rust, shell, SQL, TypeScript, JavaScript and Vue sources, Dockerfiles, the Makefile,
# the repo-local .mk fragments, and the Rust configuration files by name (Cargo.toml, clippy.toml,
# deny*.toml, rustfmt.toml, rust-toolchain.toml, .cargo/config.toml). Exempt, each for a stated
# reason: the make-common files the bootstrap fetches (upstream, named in the Makefile's
# MK_COMMON_FILES) and the bootstrap script itself (make-common's own header), generated code
# (the OpenAPI types), the shadcn-vue components (generated from
# upstream templates), the vendored skills pinned in skills-lock.json and the design snapshot
# under docs/design_system, copied from its artifacts unedited. Runhold's own skills are governed
# like any source.
#
# A file adapted from a sibling project says so below the notice, in one line of a fixed shape
# (docs/internal/history/rust-port.md, Licence and provenance):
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

# The separator of read_headers' fields (ASCII unit separator).
FIELD=$'\x1f'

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
	*.rs | *.sh | *.sql | *.ts | *.tsx | *.mts | *.cts | *.js | *.mjs | *.cjs | *.vue | .mk/*.mk)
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

# Reads the header window of every file named on stdin, NUL-separated, in one awk process: one per
# file made this the slowest of the hooks that run on every commit. Prints "header path" for a
# file holding every required line and "provenance path text" for each line that starts a provenance
# line ("Adapted from") once its comment marker is stripped, the fields separated by FIELD, since a
# path may hold a space or a tab. A file awk cannot read, or an
# empty one, prints nothing, so it counts as missing its header. The leading ./ of each path keeps awk
# from reading one with an = in it as an assignment.
read_headers() {
	# shellcheck disable=SC2016 # the $ are awk's; ShellCheck knows awk's program only without xargs
	LC_ALL=C xargs -0 -r awk -v OFS="${FIELD}" -v window="${HEADER_WINDOW}" -v required="$(printf '%s\t' "${REQUIRED_LINES[@]}")" '
		BEGIN { wanted = split(required, lines, "\t") - 1 }
		FNR == 1 { path = substr(FILENAME, 3); found = 0; for (i = 1; i <= wanted; i++) seen[i] = 0 }
		FNR > window { nextfile }
		{
			for (i = 1; i <= wanted; i++)
				if (!seen[i] && index($0, lines[i])) {
					seen[i] = 1
					if (++found == wanted) print "header", path
				}
			text = $0
			sub(/^[[:space:]]+/, "", text)
			sub(/^\/\*/, "", text)
			sub(/^\/\/!/, "", text)
			sub(/^\/\//, "", text)
			sub(/^\*/, "", text)
			sub(/^#/, "", text)
			sub(/^[[:space:]]+/, "", text)
			if (index(text, "Adapted from") == 1) print "provenance", path, text
		}
	'
}

COMMON_FILES="$(mk_common_files)"
governed=()
missing=()
malformed=()
declare -A headed=()

while IFS= read -r -d '' path; do
	if ! is_governed "${path}" || is_exempt "${path}"; then
		continue
	fi

	# A tracked file deleted in the working tree is not this check's concern.
	if [[ -f ${path} ]]; then
		governed+=("${path}")
	fi
done < <(git ls-files -z)

while IFS="${FIELD}" read -r kind path text; do
	if [[ ${kind} == header ]]; then
		headed["${path}"]=1
	elif ! [[ ${text} =~ ${PROVENANCE_RE} ]]; then
		malformed+=("${path}: ${text}")
	fi
done < <(printf './%s\0' "${governed[@]}" | read_headers)

for path in "${governed[@]}"; do
	if [[ -z ${headed["${path}"]:-} ]]; then
		missing+=("${path}")
	fi
done

if [[ ${#malformed[@]} -gt 0 ]]; then
	echo "These files carry a provenance line without the required shape:" >&2
	printf '  %s\n' "${malformed[@]}" >&2
	echo "Write it as: Adapted from <repo>/<path> at <commit>, originally <GPL-3.0-or-later|Apache-2.0|MIT>, Copyright (c) <year> Roberto Leinardi." >&2
fi

if [[ ${#missing[@]} -gt 0 ]]; then
	echo "These files lack the Runhold GPL-3.0-or-later header:" >&2
	printf '  %s\n' "${missing[@]}" >&2
	echo "Copy the header from any Rust or shell file (IntelliJ: the GNU GPLv3 copyright profile)." >&2
fi

if [[ ${#missing[@]} -gt 0 || ${#malformed[@]} -gt 0 ]]; then
	exit 1
fi

echo "License headers: ${#governed[@]} files checked, all carry the GPL-3.0-or-later header."
