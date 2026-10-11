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
# Swarm scenarios that a stack file cannot express. Sourced by lab.sh after lib.sh; run after the
# rhlab stack is deployed.

STANDALONE_SVC="rhlab_standalone-svc"

service_update_state() {
	docker service inspect --format '{{if .UpdateStatus}}{{.UpdateStatus.State}}{{end}}' "$1" 2>/dev/null
}

service_converged() {
	[ "$(docker service ls --filter "name=$1" --format '{{.Name}} {{.Replicas}}' | grep -x "$1 .*" | cut -d' ' -f2)" = "1/1" ]
}

update_state_is() { [ "$(service_update_state "$1")" = "$2" ]; }

# start_failing_update SERVICE ACTION: pushes an update whose tasks exit 1, once the service's first
# deployment has converged.
start_failing_update() {
	local svc=$1 action=$2
	wait_for 60 "$svc to converge before its update" service_converged "$svc" ||
		die "$svc did not reach 1/1 before its failing update"
	docker service update --detach --args "sh -c 'exit 1'" \
		--update-failure-action "$action" --update-monitor 5s "$svc" >/dev/null
}

# await_update SERVICE EXPECTED: waits (bounded) for the update to end in EXPECTED.
await_update() {
	local svc=$1 expected=$2
	if wait_for 120 "$svc update to reach $expected" update_state_is "$svc" "$expected"; then
		log "$svc: UpdateStatus.State=$expected"
	else
		die "$svc ended in UpdateStatus.State='$(service_update_state "$svc")', expected $expected"
	fi
}

service_gone() { ! docker service inspect "$1" >/dev/null 2>&1; }

# standalone_svc_up: a service created outside any stack, so it carries no stack namespace.
# Idempotent: the lab's own copy is removed and recreated; anyone else's is refused.
standalone_svc_up() {
	case "$(ownership service "$STANDALONE_SVC")" in
	foreign) die "service $STANDALONE_SVC exists and was not created by this lab; refusing to replace it" ;;
	mine)
		docker service rm "$STANDALONE_SVC" >/dev/null
		wait_for 60 "$STANDALONE_SVC to be removed" service_gone "$STANDALONE_SVC" ||
			die "$STANDALONE_SVC was not removed in time"
		;;
	esac
	docker service create --detach --name "$STANDALONE_SVC" \
		--label "$LAB_LABEL=$LAB_ID" --label "$MANAGED_LABEL" --container-label "$LAB_LABEL=$LAB_ID" \
		"${LOG_ARGS[@]}" --init "$IMG_BUSYBOX" sleep infinity >/dev/null
}

post_deploy_swarm() {
	log "pushing failing updates into rhlab_rollback and rhlab_update-paused (about a minute)"
	start_failing_update rhlab_rollback rollback
	start_failing_update rhlab_update-paused pause
	await_update rhlab_rollback rollback_completed
	await_update rhlab_update-paused paused
	standalone_svc_up
}
