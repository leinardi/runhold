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
# The verdict of a required check, ci.yaml's ci-result and integration.yaml's integration: whether
# every job it needs succeeded, or was skipped where a skip is right. GitHub counts a skipped required job as passing, so each skip has to
# be one the event or the changes job (scripts/ci-changes.sh) asked for.
#
# Environment: NEEDS, the job's `toJSON(needs)`; EVENT, the event's name.
#

set -euo pipefail

: "${NEEDS:?the needs context as JSON}" "${EVENT:?the event name}"

# A fork pull request cannot pull dhi.io: when it needs the image job, the skip fails with the reason
# and the merge path, not as a generic skip.
if jq -e '.changes.outputs.heavy == "true" and .credentials.outputs.pull == "false"' \
	<<<"${NEEDS}" >/dev/null; then
	echo "::error title=Fork pull request::The image job was skipped because a pull request from a fork gets no dhi.io credentials. Merge it through a replacement pull request (docs/internal/release.md)."
	exit 1
fi

# An output is only ever compared with "false": a failed changes job leaves it empty, and then every
# skip fails. So does a needs context without the changes job.
failed="$(jq -r --arg event "${EVENT}" '
  (.changes.outputs // {}) as $needed
  | def permitted:
      (. as $job | $event != "pull_request"
        and (["actionlint", "pre-commit-hooks", "markdownlint", "shellcheck", "yamllint",
              "conventional-commits"] | index($job) != null))
      or ($event == "pull_request" and $needed.heavy == "false"
        and (. == "image" or . == "compose-tool-pins" or . == "suite"))
      or ($event == "pull_request" and $needed.code == "false" and (. == "rust" or . == "web"))
      or ($needed.deps == "false" and . == "audit");
  (if has("changes") then empty else "changes: not needed" end),
  (to_entries[]
    | select(.value.result != "success")
    | select((.value.result == "skipped" and (.key | permitted)) | not)
    | "\(.key): \(.value.result)")
' <<<"${NEEDS}")"
if [[ -n "${failed}" ]]; then
	echo "::error::Needed jobs did not succeed:"
	echo "${failed}"
	exit 1
fi
echo "Every needed job succeeded, or was skipped because this run does not need it."
