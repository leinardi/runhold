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
# shellcheck shell=bash
#
# Churn scenarios: fixtures that never settle. Sourced by lab.sh after lib.sh and standalone.sh.
#
# Deliberately outside 'up all'. Every other scope reaches a resting state and stays there, so a
# lab left running costs nothing and a screenshot taken a minute later still matches. These two do
# not: they replace a container every few seconds for as long as they exist, which is worth
# pointing Runhold at on purpose and not worth paying for by default. 'lab.sh up churn' adds them;
# 'lab.sh down' removes them with everything else.

# Singular on purpose: one name, so it is quoted like any other value rather than split like the
# multi-name lists the other scopes keep.
CHURN_CONTAINER="rhlab-restarting"
CHURN_SVC="rhlab-crashloop-svc"

# The delay swarm waits before replacing a failed task. Matches the standalone loop's own pace
# closely enough that the two produce comparable event rates.
CHURN_RESTART_DELAY=5s

preflight_churn() {
	guard_names container "$CHURN_CONTAINER"
	if swarm_is_manager; then
		guard_names service "$CHURN_SVC"
	fi
}

# churn_svc_up: the swarm half — a task that exits 1 and is replaced forever. Created outside the
# stack so the stack file stays the one that only describes fixtures that settle.
churn_svc_up() {
	case "$(ownership service "$CHURN_SVC")" in
	foreign) die "service $CHURN_SVC exists and was not created by this lab; refusing to replace it" ;;
	mine)
		docker service rm "$CHURN_SVC" >/dev/null
		wait_for 60 "$CHURN_SVC to be removed" service_gone "$CHURN_SVC" ||
			die "$CHURN_SVC was not removed in time"
		;;
	esac
	docker service create --detach --name "$CHURN_SVC" \
		--label "$LAB_LABEL=$LAB_ID" --label "$MANAGED_LABEL" --container-label "$LAB_LABEL=$LAB_ID" \
		--restart-condition any --restart-delay "$CHURN_RESTART_DELAY" \
		"${LOG_ARGS[@]}" "$IMG_ALPINE" sh -c 'echo "crashing" >&2; exit 1' >/dev/null
}

up_churn() {
	ensure_image "$IMG_ALPINE"

	log "creating churn fixtures; these never settle, and 'lab.sh down' is what stops them"

	# Restarts in place: the container ID never changes and RestartCount climbs. The swarm half
	# below is the other shape, where every attempt is a new container.
	std_run "$CHURN_CONTAINER" --restart always "$IMG_ALPINE" sh -c 'echo "crashing" >&2; exit 1'

	if swarm_is_manager; then
		churn_svc_up
	else
		log "not a swarm manager: skipping $CHURN_SVC, the task-replacement half of the churn scope"
	fi
}
