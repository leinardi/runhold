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
# Regenerates (or, with --check, verifies) sqlx's offline query cache, .sqlx/, which the query!
# macros are checked against with SQLX_OFFLINE=true (.cargo/config.toml). The database is a
# scratch SQLite file migrated from crates/runhold-controller/migrations, removed on exit, so the
# cache never depends on a developer's database.
#
# cargo sqlx prepare updates the modification time of the crates' root files to make them compile
# again, and would leave every later clippy, test and doc run to rebuild the controller. A --check
# therefore compiles in a target directory of its own and gives the files their times back. A prepare
# does neither: it may change .sqlx/, and the crates must then compile against the new one.
#
# Until the controller has migrations (M4 phase 2), there is nothing to prepare: the script then
# requires .sqlx/ to be absent or empty, since a cache without migrations is stale, and passes.

set -euo pipefail

usage() {
	cat <<'EOF'
Usage: scripts/sqlx-prepare.sh [--check]

Runs cargo sqlx prepare over the workspace against a scratch SQLite database migrated from
crates/runhold-controller/migrations. With --check, fails if .sqlx/ is not what prepare would
write, and writes nothing.
EOF
}

check=()
case $# in
0) ;;
1)
	if [[ $1 != "--check" ]]; then
		usage >&2
		exit 2
	fi
	check=(--check)
	;;
*)
	usage >&2
	exit 2
	;;
esac

cd "$(git rev-parse --show-toplevel)"

MIGRATIONS=crates/runhold-controller/migrations
CACHE=.sqlx

if [[ ! -d ${MIGRATIONS} ]]; then
	if [[ -d ${CACHE} && -n "$(ls -A -- "${CACHE}")" ]]; then
		echo "sqlx-prepare: ${CACHE}/ holds query data but ${MIGRATIONS} does not exist" >&2
		echo "Remove ${CACHE}/, or add the migrations it was prepared from." >&2
		exit 1
	fi
	echo "sqlx-prepare: no migrations yet (${MIGRATIONS}), and ${CACHE}/ is empty: nothing to prepare."
	exit 0
fi

if ! command -v rsync >/dev/null 2>&1; then
	echo "sqlx-prepare needs rsync" >&2
	exit 1
fi
for tool in sqlx cargo-sqlx; do
	if ! command -v "${tool}" >/dev/null 2>&1; then
		echo "sqlx-prepare needs ${tool}: cargo install sqlx-cli --locked --no-default-features --features sqlite,rustls" >&2
		exit 1
	fi
done

scratch="$(mktemp -d)"
trap cleanup EXIT

# Gives each source back its time from the copy in the scratch directory, unless its content changed
# meanwhile (an edit made while the check ran must still rebuild), then removes that directory.
cleanup() {
	local status=$? copy source
	if [[ -d ${scratch}/sources ]]; then
		while IFS= read -r -d '' copy; do
			source="${copy#"${scratch}/sources/"}"
			if [[ ${source} -nt ${copy} ]] && cmp -s -- "${source}" "${copy}"; then
				touch -r "${copy}" -- "${source}"
				# An edit between the comparison and the touch had its time taken back: renew it. A
				# later edit sets its own.
				cmp -s -- "${source}" "${copy}" || touch -- "${source}"
			fi
		done < <(find "${scratch}/sources" -type f -print0)
	fi
	rm -rf -- "${scratch}"
	exit "${status}"
}

if [[ ${#check[@]} -gt 0 ]]; then
	git ls-files -z --cached --others --exclude-standard -- '*.rs' |
		rsync --archive --from0 --files-from=- --ignore-missing-args ./ "${scratch}/sources/"
	export CARGO_TARGET_DIR="${CARGO_TARGET_DIR:-target}/sqlx-prepare"
fi

export DATABASE_URL="sqlite://${scratch}/prepare.db"
export SQLX_OFFLINE=false

sqlx database create
sqlx migrate run --source "${MIGRATIONS}"
cargo sqlx prepare --workspace "${check[@]}" -- --all-targets --all-features --locked
