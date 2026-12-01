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
# The documentation of every crate and feature, warnings as errors, as make rust-doc.
#
# rustdoc adds to its search index (doc/search.index) and never drops what a later run replaced, and
# it rewrites the whole index on each run: at 73 MB a run took 30 s, against 5 s on a fresh one. The
# documentation is rebuilt from nothing once the index has grown past INDEX_LIMIT_KIB.

set -euo pipefail

# Several times a fresh index (5 MB), so that a rebuild is rare.
INDEX_LIMIT_KIB=20480

if [[ $# -gt 0 ]]; then
	echo "Usage: scripts/cargo-doc.sh" >&2
	exit 2
fi

cd "$(git rev-parse --show-toplevel)"

# The directory cargo itself uses, which its configuration may move as well as CARGO_TARGET_DIR.
target="$(cargo metadata --no-deps --format-version 1 | sed -n 's/.*"target_directory":"\([^"]*\)".*/\1/p')"
if [[ -z ${target} ]]; then
	echo "cargo-doc: cargo metadata names no target directory" >&2
	exit 1
fi

index="${target}/doc/search.index"
if [[ -d ${index} ]]; then
	size="$(du -sk -- "${index}" | cut -f1)"
	if ((size > INDEX_LIMIT_KIB)); then
		cargo clean --doc
	fi
fi

RUSTDOCFLAGS=-Dwarnings exec cargo doc --workspace --all-features --no-deps --locked
