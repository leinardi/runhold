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
# Decides whether a pull request needs CI's heavy jobs: the image builds (ci.yaml's image and
# compose-tool-pins) and the black-box suite (integration.yaml). Reads the paths the pull request
# changes, one per line, on stdin, and prints heavy=true or heavy=false, a GITHUB_OUTPUT line.
#
# Only a pull request that changes nothing but documentation (docs/, any .md file) or the web UI
# (web/) is light. Everything else is heavy, and so is anything this script cannot judge: an empty
# list (the listing failed or said nothing) or a list at GitHub's limit of 3000 files, where the
# files past the limit are unknown. A push to main never comes here: it always runs every job,
# since the release gates on ci-result and integration having passed on the commit it releases.
#

set -euo pipefail

# GitHub's pull request files API returns at most this many files.
readonly API_LIMIT=3000

count=0
heavy=false
while IFS= read -r path || [[ -n "${path}" ]]; do
	[[ -z "${path}" ]] && continue
	count=$((count + 1))
	case "${path}" in
	docs/* | web/* | *.md) ;;
	*) heavy=true ;;
	esac
done

if ((count == 0 || count >= API_LIMIT)); then
	heavy=true
fi

echo "heavy=${heavy}"
