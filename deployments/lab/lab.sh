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
# shellcheck source-path=SCRIPTDIR
#
# Runhold lab: deploys a broad, repeatable set of runtime scenarios on the local Docker engine and
# removes exactly what it deployed.
#
#   lab.sh up     [all|standalone|compose|swarm|churn]   deploy (idempotent)
#   lab.sh down                                           remove everything carrying this lab's ID
#   lab.sh status                                         list the lab's objects
#   lab.sh bump                                           publish a new digest for rhlab/app:stable
#   lab.sh reset  [all|standalone|compose|swarm|churn]   down, then up
#
# 'all' settles: every fixture reaches a resting state and stays there. 'churn' is the exception
# and is never part of 'all' — ask for it by name.
#
# Environment: LAB_REGISTRY_PORT (default 5055), LAB_PURGE_IMAGES=1 (down also removes the images
# the lab pulled that were absent before).

set -euo pipefail

LAB_SH_DIR=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd -P)
# shellcheck source=lib.sh
. "$LAB_SH_DIR/lib.sh"
# shellcheck source=registry.sh
. "$LAB_SH_DIR/registry.sh"
# shellcheck source=standalone.sh
. "$LAB_SH_DIR/standalone.sh"
# shellcheck source=churn.sh
. "$LAB_SH_DIR/churn.sh"
# shellcheck source=swarm/post-deploy.sh
. "$LAB_SH_DIR/swarm/post-deploy.sh"

# Every scope 'all' covers, in deployment order. Swarm is last: its preflight may run 'swarm init',
# which must only happen once every other preflight has passed.
#
# 'churn' is a scope but not one of these: every fixture here settles, and churn's do not, so it is
# asked for by name. See churn.sh.
LAB_SCOPES="standalone compose swarm"

usage() {
	sed -n '4,17p' "$LAB_SH_DIR/lab.sh" | sed 's/^# \{0,1\}//' >&2
	exit 2
}

# resolve_scopes SCOPE: prints the scopes a request covers.
resolve_scopes() {
	case "$1" in
	all) echo "$LAB_SCOPES" ;;
	standalone | compose | swarm | churn) echo "$1" ;;
	*) usage ;;
	esac
}

# ---------------------------------------------------------------------------------------------
# Swarm scope
# ---------------------------------------------------------------------------------------------

STACK="rhlab"
STACK_FILE="$LAB_DIR/swarm/stack.yaml"
SWARM_INGRESS_PORT=5056
SWARM_HOST_PORT=5057
# Every service swarm/stack.yaml declares, without the stack prefix.
STACK_SERVICES="replicated replicated-shell logs-levels global scaled-zero job-ok job-fail global-job failed pending
stale-digest outdated bash no-shell rollback update-paused"

swarm_info() { docker info --format '{{.Swarm.LocalNodeState}} {{.Swarm.ControlAvailable}} {{if .Swarm.Cluster}}{{.Swarm.Cluster.ID}}{{end}}'; }

# stack_foreign_services: prints services in the rhlab stack namespace without this lab's ID.
stack_foreign_services() {
	local id
	while IFS= read -r id <&3; do
		[ -n "$id" ] || continue
		[ "$(label_of service "$id")" = "$LAB_ID" ] || describe service "$id"
	done 3<<EOF
$(docker service ls -q --filter "label=com.docker.stack.namespace=$STACK")
EOF
}

# preflight_swarm: every check first, and 'swarm init' (when the engine is not in a swarm) last.
preflight_swarm() {
	preflight_registry
	local node_state control cluster_id foreign svc
	read -r node_state control cluster_id <<EOF
$(swarm_info)
EOF
	case "$LAB_REGISTRY_PORT" in
	"$SWARM_INGRESS_PORT" | "$SWARM_HOST_PORT")
		die "LAB_REGISTRY_PORT=$LAB_REGISTRY_PORT clashes with the stack's published ports ($SWARM_INGRESS_PORT, $SWARM_HOST_PORT)"
		;;
	esac
	# The stack volume is a local volume, so it can exist with or without a swarm.
	guard_names volume "${STACK}_data"
	case "$node_state $control" in
	"inactive "*)
		# No swarm, so no swarm-scoped object can clash; only the published ports can.
		;;
	"active true")
		foreign=$(stack_foreign_services)
		if [ -n "$foreign" ]; then
			printf '%s\n' "$foreign" >&2
			die "stack $STACK holds services this lab did not create; refusing to adopt it"
		fi
		# A same-name service outside the stack namespace would make stack deploy fail halfway.
		for svc in $STACK_SERVICES; do
			guard_names service "${STACK}_$svc"
		done
		guard_names service "$STANDALONE_SVC"
		guard_names network "${STACK}_appnet"
		guard_names secret "${STACK}_token"
		guard_names config "${STACK}_app_conf"
		;;
	"active false")
		die "this engine is a swarm worker; the swarm scope needs a manager (run it on a manager, or leave the swarm)"
		;;
	*)
		die "the swarm on this engine is '$node_state' (control available: '$control'); the swarm scope needs an active manager"
		;;
	esac
	# The stack's published ports, unless this lab's stack already holds them.
	if [ "$(ownership service "${STACK}_replicated" 2>/dev/null)" != mine ] && port_in_use "$SWARM_INGRESS_PORT"; then
		die "port $SWARM_INGRESS_PORT (the stack's ingress port) is taken"
	fi
	if [ "$(ownership service "${STACK}_no-shell" 2>/dev/null)" != mine ] && port_in_use "$SWARM_HOST_PORT"; then
		die "port $SWARM_HOST_PORT (the stack's host-mode port) is taken"
	fi
	if [ "$node_state" = inactive ]; then
		log "no swarm on this engine; running swarm init (down leaves it again)"
		docker swarm init --advertise-addr 127.0.0.1 >/dev/null || die "swarm init failed"
		LAB_SWARM_CREATED_ID=$(docker info --format '{{.Swarm.Cluster.ID}}')
		[ -n "$LAB_SWARM_CREATED_ID" ] || die "swarm init succeeded but reported no cluster ID"
	fi
}

up_swarm() {
	local name
	for name in "$IMG_ALPINE" "$IMG_ALPINE_OLD" "$IMG_BUSYBOX" "$IMG_BASH" "$IMG_WHOAMI" "$IMG_PAUSE"; do
		ensure_image "$name"
	done
	registry_up
	# The stale-digest service declares the plain app:stable tag. docker stack deploy resolves it and
	# pins the digest the registry served into the spec, keeping the tag in com.docker.stack.image,
	# so a later bump leaves the spec behind while the declaration still floats: the shape of every
	# real stack service, and the one Runhold reads as refreshable.

	# A fixture an earlier lab deployed and this stack no longer declares; stack deploy does not prune.
	if [ "$(ownership service "${STACK}_unmanaged")" = mine ]; then
		docker service rm "${STACK}_unmanaged" >/dev/null
	fi

	# Recreate the two update fixtures so a repeated up restarts their failing updates from scratch.
	for name in "${STACK}_rollback" "${STACK}_update-paused"; do
		if [ "$(ownership service "$name")" = mine ]; then
			docker service rm "$name" >/dev/null
			wait_for 60 "$name to be removed" service_gone "$name" || die "$name was not removed in time"
		fi
	done

	log "deploying stack $STACK"
	LAB_ID="$LAB_ID" LAB_APP_IMAGE="$APP_REF" \
		docker stack deploy --detach=true -c "$STACK_FILE" "$STACK" >/dev/null
	post_deploy_swarm
}

stack_quiet() {
	[ -z "$(docker ps -a -q --filter "label=com.docker.stack.namespace=$STACK")" ] &&
		[ -z "$(docker network ls -q --filter "label=com.docker.stack.namespace=$STACK")" ]
}

# stack_down: teardown step 1.
stack_down() {
	local node_state control cluster_id
	read -r node_state control cluster_id <<EOF
$(swarm_info)
EOF
	case "$node_state $control" in
	"inactive "*) return 0 ;;
	"active true") ;;
	*)
		# Swarm objects cannot be listed here, so an empty residue report would prove nothing.
		[ "$LAB_SWARM_USED" = 1 ] || return 0
		warn "the swarm on this engine is '$node_state' (control available: '$control'); cannot see or remove the lab's swarm objects"
		LAB_FAILURES=$((LAB_FAILURES + 1))
		return 0
		;;
	esac
	[ -n "$(docker service ls -q --filter "label=com.docker.stack.namespace=$STACK")" ] || return 0
	local foreign
	foreign=$(stack_foreign_services)
	if [ -n "$foreign" ]; then
		warn "stack $STACK holds services this lab did not create; not removing the stack:"
		printf '%s\n' "$foreign" >&2
		LAB_FAILURES=$((LAB_FAILURES + 1))
		return 0
	fi
	if ! docker stack rm "$STACK" >/dev/null 2>&1; then
		warn "docker stack rm $STACK failed"
		LAB_FAILURES=$((LAB_FAILURES + 1))
		return 0
	fi
	wait_for 90 "stack $STACK's tasks and networks to go" stack_quiet || true
}

# swarm_foreign_objects: every swarm object left once the lab's own are gone, one per line.
# Fails when any listing fails: an unreadable swarm must never read as an empty one.
swarm_foreign_objects() {
	local networks
	docker service ls --format 'service {{.Name}}' || return 1
	docker secret ls --format 'secret {{.Name}}' || return 1
	docker config ls --format 'config {{.Name}}' || return 1
	networks=$(docker network ls --filter scope=swarm --format 'network {{.Name}}') || return 1
	printf '%s\n' "$networks" | grep -vx -e 'network ingress' -e '' || true
}

# swarm_leave: teardown step 8. Leaves only a swarm this lab created, and only once nothing but
# the system objects is left in it.
swarm_leave() {
	[ -n "$LAB_SWARM_CREATED_ID" ] || return 0
	local node_state control cluster_id foreign
	read -r node_state control cluster_id <<EOF
$(swarm_info)
EOF
	case "$node_state $control" in
	"inactive "*)
		log "the swarm the lab created is already gone"
		LAB_SWARM_CREATED_ID=""
		return 0
		;;
	"active true") ;;
	*)
		# Locked, pending, error or no longer a manager: the cluster ID cannot be trusted either
		# way, so the record is kept for a later down.
		warn "the swarm on this engine is '$node_state' (control available: '$control'); cannot tell whether it is the one the lab created, keeping the record"
		LAB_FAILURES=$((LAB_FAILURES + 1))
		return 0
		;;
	esac
	if [ -z "$cluster_id" ]; then
		warn "could not read this engine's swarm cluster ID; keeping the record of the swarm the lab created"
		LAB_FAILURES=$((LAB_FAILURES + 1))
		return 0
	fi
	if [ "$cluster_id" != "$LAB_SWARM_CREATED_ID" ]; then
		warn "this engine is in swarm $cluster_id, not the one the lab created ($LAB_SWARM_CREATED_ID); leaving it alone"
		LAB_SWARM_CREATED_ID=""
		return 0
	fi
	if [ "$LAB_FAILURES" -gt 0 ]; then
		warn "lab cleanup is incomplete; not leaving the swarm the lab created yet"
		return 0
	fi
	if ! foreign=$(swarm_foreign_objects); then
		warn "could not list the swarm's objects; not leaving it"
		LAB_FAILURES=$((LAB_FAILURES + 1))
		return 0
	fi
	if [ -n "$foreign" ]; then
		printf '%s\n' "$foreign" >&2
		warn "the swarm the lab created now holds the objects above, which the lab did not create; keeping the swarm (run down again once they are gone)"
		return 0
	fi
	if docker swarm leave --force >/dev/null 2>&1; then
		log "left the swarm the lab created"
		LAB_SWARM_CREATED_ID=""
	else
		warn "docker swarm leave failed"
		LAB_FAILURES=$((LAB_FAILURES + 1))
	fi
}

# ---------------------------------------------------------------------------------------------
# Compose scope
# ---------------------------------------------------------------------------------------------

COMPOSE_PROJECTS="web jobs"
AGENT_CONFIG="$LAB_STATE_DIR/agent.yaml"

compose_dir() { echo "$LAB_DIR/compose/$1"; }

# compose_cmd PROJ ARGS...: docker compose with exactly the arguments up used, so down and the
# agent's own compose_projects entry resolve the same project.
compose_cmd() {
	local proj=$1 dir
	dir=$(compose_dir "$proj")
	shift
	docker compose --progress quiet -p "rhlab-$proj" --project-directory "$dir" -f "$dir/compose.yaml" \
		--env-file "$dir/.lab.env" "$@"
}

# compose_foreign_containers PROJ: prints containers of project rhlab-PROJ without this lab's ID.
compose_foreign_containers() {
	local id
	while IFS= read -r id <&3; do
		[ -n "$id" ] || continue
		[ "$(label_of container "$id")" = "$LAB_ID" ] || describe container "$id"
	done 3<<EOF
$(docker ps -a -q --no-trunc --filter "label=com.docker.compose.project=rhlab-$1")
EOF
}

preflight_compose() {
	docker compose version >/dev/null 2>&1 || die "the Docker Compose v2 plugin ('docker compose') is required"
	preflight_registry
	local proj foreign
	for proj in $COMPOSE_PROJECTS; do
		foreign=$(compose_foreign_containers "$proj")
		if [ -n "$foreign" ]; then
			printf '%s\n' "$foreign" >&2
			die "Compose project rhlab-$proj holds containers this lab did not create; refusing to adopt it"
		fi
	done
	guard_names network rhlab-web_backend rhlab-jobs_default
	guard_names volume rhlab-web_data
}

# write_lab_env PROJ PINNED: the values the project's compose.yaml interpolates.
write_lab_env() {
	{
		echo "# Generated by lab.sh; the lab's Compose projects and the agent read it."
		echo "LAB_ID=$LAB_ID"
		echo "LAB_REGISTRY_PORT=$LAB_REGISTRY_PORT"
		echo "LAB_PINNED_IMAGE=$2"
	} >"$(compose_dir "$1")/.lab.env"
}

yaml_quote() { printf "'%s'" "$(printf '%s' "$1" | sed "s/'/''/g")"; }

# write_agent_config: compose_projects entries that let 'make lab-run' refresh the lab's projects.
write_agent_config() {
	local proj
	mkdir -p "$LAB_STATE_DIR"
	{
		echo "# Generated by lab.sh; pass to the agent with --config (make lab-run does)."
		echo "compose_projects:"
		for proj in $COMPOSE_PROJECTS; do
			echo "  rhlab-$proj:"
			echo "    project_name: rhlab-$proj"
			echo "    working_dir: $(yaml_quote "$(compose_dir "$proj")")"
			echo "    config_files:"
			echo "      - compose.yaml"
			echo "    env_files:"
			echo "      - .lab.env"
		done
	} >"$AGENT_CONFIG"
}

up_compose() {
	local pinned name id
	for name in "$IMG_ALPINE" "$IMG_BUSYBOX" "$IMG_BASH" "$IMG_WHOAMI"; do
		ensure_image "$name"
	done
	pinned=$(resolve_digest "$IMG_BUSYBOX")
	registry_up

	log "deploying Compose projects rhlab-web and rhlab-jobs"
	for name in $COMPOSE_PROJECTS; do
		write_lab_env "$name" "$pinned"
	done

	# A repeated up would otherwise add a second one-off beside the first.
	while IFS= read -r id <&3; do
		[ -n "$id" ] || continue
		docker rm -f "$id" >/dev/null
	done 3<<EOF
$(docker ps -a -q --filter "label=com.docker.compose.project=rhlab-web" \
		--filter "label=com.docker.compose.oneoff=True" --filter "$(lab_filter)")
EOF

	# The service an earlier lab declared in rhlab-jobs and this file no longer does. Compose's
	# --remove-orphans would go by project membership alone; this takes only this lab's containers.
	while IFS= read -r id <&3; do
		[ -n "$id" ] || continue
		docker rm -f -v "$id" >/dev/null
	done 3<<EOF
$(docker ps -a -q --filter "label=com.docker.compose.project=rhlab-jobs" \
		--filter "label=com.docker.compose.service=unmanaged" --filter "$(lab_filter)")
EOF

	compose_cmd web up -d --quiet-pull
	compose_cmd web stop cache
	compose_cmd web run -d --no-deps api sleep 3600 >/dev/null
	compose_cmd jobs up -d --quiet-pull
	write_agent_config
	log "wrote $AGENT_CONFIG for 'make lab-run'"
}

# compose_down PROJ: teardown step 3 for one project.
compose_down() {
	local proj=$1 dir foreign
	dir=$(compose_dir "$proj")
	foreign=$(compose_foreign_containers "$proj")
	if [ -n "$foreign" ]; then
		warn "Compose project rhlab-$proj holds containers this lab did not create; not running compose down on it:"
		printf '%s\n' "$foreign" >&2
		LAB_FAILURES=$((LAB_FAILURES + 1))
		return 1
	fi
	if [ ! -f "$dir/.lab.env" ]; then
		# Without the env file the spec cannot be rendered; the lab-labeled objects are removed by
		# the later steps instead.
		return 0
	fi
	if ! compose_cmd "$proj" down -v --remove-orphans --timeout 5 >/dev/null 2>&1; then
		warn "compose down failed for rhlab-$proj"
		LAB_FAILURES=$((LAB_FAILURES + 1))
		return 1
	fi
	rm -f "$dir/.lab.env"
}

compose_down_all() {
	local proj ok=1
	if ! docker compose version >/dev/null 2>&1; then
		warn "the Docker Compose plugin is missing; skipping compose down, lab-labeled objects are still removed"
		return 0
	fi
	for proj in $COMPOSE_PROJECTS; do
		compose_down "$proj" || ok=0
	done
	[ "$ok" = 0 ] || rm -f "$AGENT_CONFIG"
}

cmd_up() {
	local scopes scope
	scopes=$(resolve_scopes "${1:-all}")
	preflight_docker
	state_load
	state_new_id
	# Every check runs before the first object is created, so a refused up leaves nothing behind.
	guard_foreign_labs
	for scope in $scopes; do
		"preflight_$scope"
		# churn puts a service in the swarm too when the engine has one. The flag is what lets
		# teardown warn about swarm objects it can no longer see, so it has to cover both.
		if [ "$scope" = swarm ] || { [ "$scope" = churn ] && swarm_is_manager; }; then
			LAB_SWARM_USED=1
		fi
	done
	state_save
	log "lab ID $LAB_ID; deploying: $scopes"
	for scope in $scopes; do
		"up_$scope"
	done
	log "lab is up; run 'lab.sh status' to see it"
}

# purge_pulled_images: removes the images the lab pulled that were absent before (LAB_PURGE_IMAGES=1).
purge_pulled_images() {
	local ref err keep=""
	for ref in $LAB_PULLED_IMAGES; do
		image_present "$ref" || continue
		if err=$(docker rmi "$ref" 2>&1 >/dev/null); then
			log "purged $ref"
			continue
		fi
		case "$err" in
		*"No such"* | *"not found"*) ;;
		*conflict* | *"being used"* | *"is using"*)
			warn "kept $ref: it is used outside the lab now ($err)"
			;;
		*)
			warn "could not purge $ref: $err"
			LAB_FAILURES=$((LAB_FAILURES + 1))
			keep="${keep:+$keep }$ref"
			;;
		esac
	done
	LAB_PULLED_IMAGES=$keep
}

cmd_down() {
	if [ ! -f "$LAB_STATE_FILE" ]; then
		log "no lab state in this checkout; nothing to remove"
		return 0
	fi
	preflight_docker
	state_load
	LAB_FAILURES=0
	log "removing lab $LAB_ID"

	stack_down
	rm_labeled service
	compose_down_all
	rm_labeled container
	local kind
	for kind in volume network secret config; do
		rm_labeled "$kind"
	done
	rm_labeled image
	if [ "$LAB_PURGE_IMAGES" = 1 ]; then
		purge_pulled_images
	fi
	swarm_leave

	local residue
	residue=$(residue_report)
	if [ "$LAB_FAILURES" -gt 0 ] || [ -n "$residue" ]; then
		state_save
		[ -z "$residue" ] || printf 'left behind:\n%s\n' "$residue" >&2
		warn "teardown incomplete ($LAB_FAILURES failure(s)); state kept in $LAB_STATE_FILE, run down again to retry"
		return 1
	fi
	if [ -n "$LAB_SWARM_CREATED_ID" ]; then
		state_save
		warn "lab objects removed; the swarm the lab created is kept, state kept so a later down can leave it"
		return 0
	fi
	if [ -n "$LAB_PULLED_IMAGES" ]; then
		# Deleting the state would forget which cached images the lab pulled, and a later up would
		# find them present and never record them again.
		state_save
		log "lab objects removed; state kept to remember the images the lab pulled"
		log "run 'LAB_PURGE_IMAGES=1 lab.sh down' to remove them too"
		return 0
	fi
	rm -f "$LAB_STATE_FILE"
	rmdir "$LAB_STATE_DIR" 2>/dev/null || true
	log "lab removed"
}

cmd_status() {
	if [ ! -f "$LAB_STATE_FILE" ]; then
		log "no lab state in this checkout"
		return 0
	fi
	preflight_docker
	state_load
	local filter name
	filter=$(lab_filter)
	echo "lab ID: $LAB_ID"
	echo
	echo "== containers"
	docker ps -a --filter "$filter" --format 'table {{.Names}}\t{{.Image}}\t{{.Status}}'
	if docker compose version >/dev/null 2>&1; then
		echo
		echo "== compose projects"
		docker compose ls --all --filter name=rhlab-
	fi
	if [ "$(ownership container rhlab-oom)" = mine ]; then
		docker inspect --format 'rhlab-oom: OOMKilled={{.State.OOMKilled}} ExitCode={{.State.ExitCode}}' rhlab-oom
	fi
	if [ "$(ownership container rhlab-start-failed)" = mine ]; then
		docker inspect --format 'rhlab-start-failed (cannot start, by design): {{.State.Status}} ExitCode={{.State.ExitCode}} Error={{printf "%q" .State.Error}}' rhlab-start-failed
	fi
	if swarm_is_manager; then
		echo
		echo "== services"
		docker service ls --filter "$filter"
		for name in "${STACK}_rollback" "${STACK}_update-paused"; do
			if [ "$(ownership service "$name")" = mine ]; then
				echo "$name: UpdateStatus.State=$(service_update_state "$name")"
			fi
		done
		if [ -n "$LAB_SWARM_CREATED_ID" ]; then
			echo "swarm: created by the lab (cluster $LAB_SWARM_CREATED_ID); down leaves it"
		else
			echo "swarm: pre-existing; down never leaves it"
		fi
	fi
	echo
	echo "== volumes"
	docker volume ls --filter "$filter"
	echo
	echo "== networks"
	docker network ls --filter "$filter"
	echo
	echo "== images"
	docker images -a --filter "$filter"
	if swarm_is_manager; then
		echo
		echo "== secrets"
		docker secret ls --filter "$filter"
		echo
		echo "== configs"
		docker config ls --filter "$filter"
	fi
}

cmd_bump() {
	[ -f "$LAB_STATE_FILE" ] || die "no lab state in this checkout; run 'lab.sh up' first"
	preflight_docker
	state_load
	registry_bump
}

main() {
	[ $# -ge 1 ] || usage
	local cmd=$1
	shift
	case "$cmd" in
	up)
		[ $# -le 1 ] || usage
		cmd_up "$@"
		;;
	down | status | bump)
		[ $# -eq 0 ] || usage
		"cmd_$cmd"
		;;
	reset)
		[ $# -le 1 ] || usage
		resolve_scopes "${1:-all}" >/dev/null
		cmd_down
		cmd_up "$@"
		;;
	-h | --help | help) usage ;;
	*) usage ;;
	esac
}

main "$@"
