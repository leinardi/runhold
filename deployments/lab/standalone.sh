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
# Standalone container scenarios. Sourced by lab.sh after lib.sh and registry.sh.

STANDALONE_CONTAINERS="rhlab-sh rhlab-bash rhlab-distroless rhlab-noshell-http rhlab-completed
rhlab-exit-error rhlab-oom rhlab-start-failed rhlab-restart-exhausted rhlab-created rhlab-paused
rhlab-healthy rhlab-unhealthy rhlab-health-starting rhlab-logs-chatty rhlab-logs-none rhlab-exec
rhlab-cpu rhlab-nonroot rhlab-readonly rhlab-outdated rhlab-digest-pinned rhlab-latest
rhlab-stale-digest rhlab-update-digest-refresh rhlab-update-monitor-only rhlab-update-disabled
rhlab-release-check-off rhlab-labeled rhlab-protected rhlab-unmanaged"
ORPHAN_VOLUME="rhlab-orphan-vol"
ORPHAN_NETWORK="rhlab-orphan-net"

# Writes stdout and stderr, ANSI colour, JSON lines and a multiline event every two seconds. The
# json-file caps keep the volume bounded however long it runs.
# Read with read -d '' rather than $(cat <<EOF) because bash 3.2 mis-parses a here-document inside $(...).
IFS= read -r -d '' CHATTY_SCRIPT <<'EOF' || true
i=0
while :; do
  i=$((i + 1))
  echo "stdout line $i"
  echo "stderr line $i" >&2
  printf '\033[32mgreen\033[0m \033[1;31mbold red\033[0m \033[33mline %s\033[0m\n' "$i"
  printf '{"level":"info","msg":"request served","seq":%s,"latency_ms":%s}\n' "$i" "$((i % 97))"
  printf 'multiline event %s:\n  at frame one\n  at frame two\n' "$i"
  sleep 2
done
EOF

# Grows a shell string geometrically without printing anything, so the only way out is the OOM
# killer and the log stays empty.
# shellcheck disable=SC2016 # expanded by the container's shell, not here
OOM_SCRIPT='x=a; while :; do x="$x$x"; done'

# A tiny HTTP server so the health check has something real to probe.
HTTPD_SCRIPT='mkdir -p /www && echo ok >/www/index.html && exec httpd -f -p 8080 -h /www'

preflight_standalone() {
	preflight_registry
	# shellcheck disable=SC2086 # word splitting of the name list is intended
	guard_names container $STANDALONE_CONTAINERS
	guard_names volume "$ORPHAN_VOLUME"
	guard_names network "$ORPHAN_NETWORK"
}

# std_replace NAME: removes the lab's own container of that name so up can recreate it. A foreign
# holder of the name was already refused by preflight.
std_replace() {
	if [ "$(ownership container "$1")" = mine ]; then
		docker rm -f -v "$1" >/dev/null
	fi
}

# std_run NAME DOCKER-RUN-ARGS...: a managed fixture with the standard labels and log caps.
std_run() {
	local name=$1
	shift
	std_replace "$name"
	docker run -d --name "$name" --label "$LAB_LABEL=$LAB_ID" --label "$MANAGED_LABEL" \
		"${LOG_ARGS[@]}" "$@" >/dev/null
}

oom_killed() { [ "$(docker inspect --format '{{.State.OOMKilled}}' rhlab-oom 2>/dev/null)" = true ]; }

bash_linked() { docker exec rhlab-bash test -x /bin/bash; }

# The terminal's shell probe tries /bin/bash; a fixture without it reads as a plain sh container.
check_bash() {
	if wait_for 10 "rhlab-bash to have /bin/bash" bash_linked; then
		log "rhlab-bash: /bin/bash present"
		return 0
	fi
	die "rhlab-bash has no /bin/bash"
}

check_oom() {
	log "waiting up to 30s for rhlab-oom to be OOM-killed"
	if wait_for 30 "rhlab-oom to be OOM-killed" oom_killed; then
		log "rhlab-oom: OOMKilled=true"
		return 0
	fi
	docker inspect --format 'rhlab-oom: State.Status={{.State.Status}} ExitCode={{.State.ExitCode}} OOMKilled={{.State.OOMKilled}} Error={{printf "%q" .State.Error}} HostConfig.Memory={{.HostConfig.Memory}}' rhlab-oom >&2 || true
	die "rhlab-oom was not OOM-killed within 30s"
}

up_standalone() {
	local pinned name
	for name in "$IMG_ALPINE" "$IMG_ALPINE_OLD" "$IMG_BUSYBOX" "$IMG_BUSYBOX_OLD" "$IMG_BUSYBOX_LATEST" "$IMG_BASH" \
		"$IMG_WHOAMI" "$IMG_PAUSE" "$IMG_DISTROLESS"; do
		ensure_image "$name"
	done
	pinned=$(resolve_digest "$IMG_BUSYBOX_OLD")
	registry_up

	log "creating standalone fixtures"

	# Started first so its OOM kill has happened by the time everything else is up.
	std_run rhlab-oom --memory 16m --memory-swap 16m "$IMG_ALPINE" sh -c "$OOM_SCRIPT"

	# Running, one per shell shape.
	std_run rhlab-sh "$IMG_ALPINE" sh -c "$IDLE_SCRIPT"
	# The bash image installs bash at /usr/local/bin only, and the terminal's shell probe tries
	# /bin/bash: the link gives the fixture the bash shape the README promises.
	std_run rhlab-bash "$IMG_BASH" bash -c "ln -sf /usr/local/bin/bash /bin/bash && $IDLE_SCRIPT"
	std_run rhlab-distroless "$IMG_PAUSE"
	std_run rhlab-noshell-http "$IMG_WHOAMI"

	# Terminal states.
	std_run rhlab-completed "$IMG_ALPINE" sh -c 'echo "job done"; exit 0'
	std_run rhlab-exit-error "$IMG_ALPINE" sh -c 'echo "something went wrong" >&2; exit 3'
	# on-failure:3 rather than 'always': the fixture is a container that kept failing, and with a
	# bound it reaches that state and stays there. 'always' never stops, and the churn scope owns
	# that shape.
	std_run rhlab-restart-exhausted --restart on-failure:3 "$IMG_ALPINE" \
		sh -c 'echo "crashing" >&2; exit 1'

	std_replace rhlab-created
	docker create --name rhlab-created --label "$LAB_LABEL=$LAB_ID" --label "$MANAGED_LABEL" \
		"${LOG_ARGS[@]}" "$IMG_ALPINE" sh -c "$IDLE_SCRIPT" >/dev/null

	std_replace rhlab-start-failed
	docker create --name rhlab-start-failed --label "$LAB_LABEL=$LAB_ID" --label "$MANAGED_LABEL" \
		"${LOG_ARGS[@]}" --entrypoint /nonexistent "$IMG_DISTROLESS" >/dev/null
	# The start is meant to fail — a container that cannot start is the fixture. The observed state is
	# echoed because a runtime other than runc may land on exited 127 rather than created.
	log "rhlab-start-failed has a missing entrypoint; the runtime error echoed next is the fixture, not a lab failure"
	docker start rhlab-start-failed >/dev/null 2>&1 || true
	docker inspect --format 'rhlab-start-failed: observed State.Status={{.State.Status}} ExitCode={{.State.ExitCode}} Error={{printf "%q" .State.Error}}' rhlab-start-failed >&2

	std_run rhlab-paused "$IMG_ALPINE" sh -c "$IDLE_SCRIPT"
	docker pause rhlab-paused >/dev/null

	# Health.
	std_run rhlab-healthy --health-cmd 'wget -q -O /dev/null http://127.0.0.1:8080/' \
		--health-interval 5s --health-retries 3 "$IMG_BUSYBOX" sh -c "$HTTPD_SCRIPT"
	std_run rhlab-unhealthy --health-cmd 'false' --health-interval 5s --health-retries 1 \
		"$IMG_BUSYBOX" sh -c "$IDLE_SCRIPT"
	std_run rhlab-health-starting --health-cmd 'false' --health-interval 30s \
		--health-start-period 24h "$IMG_BUSYBOX" sh -c "$IDLE_SCRIPT"

	# Logs.
	std_run rhlab-logs-chatty "$IMG_ALPINE" sh -c "$CHATTY_SCRIPT"
	std_replace rhlab-logs-none
	docker run -d --name rhlab-logs-none --label "$LAB_LABEL=$LAB_ID" --label "$MANAGED_LABEL" \
		--log-driver none "$IMG_ALPINE" sh -c 'while :; do echo "nobody sees this"; sleep 5; done' >/dev/null

	# A live exec session and a CPU consumer.
	std_run rhlab-exec "$IMG_ALPINE" sh -c "$IDLE_SCRIPT"
	docker exec -d rhlab-exec sleep 3600
	std_run rhlab-cpu --cpus 0.05 "$IMG_ALPINE" sh -c 'yes >/dev/null'

	# Security shape.
	std_run rhlab-nonroot --user 65534 "$IMG_ALPINE" sh -c "$IDLE_SCRIPT"
	std_run rhlab-readonly --read-only "$IMG_ALPINE" sh -c "$IDLE_SCRIPT"

	# Versions.
	std_run rhlab-outdated "$IMG_ALPINE_OLD" sh -c "$IDLE_SCRIPT"
	std_run rhlab-digest-pinned "$pinned" sh -c "$IDLE_SCRIPT"
	std_run rhlab-latest "$IMG_BUSYBOX_LATEST" sh -c "$IDLE_SCRIPT"
	std_run rhlab-stale-digest "$APP_REF" sh -c "$IDLE_SCRIPT"

	# Label policies. The update labels sit on a floating tag: a semver-pinned tag outranks
	# monitor-only and digest-refresh, so on one they would read as the pin, not the label.
	std_run rhlab-update-digest-refresh --label runhold.update=digest-refresh "$IMG_BUSYBOX_LATEST" sh -c "$IDLE_SCRIPT"
	std_run rhlab-update-monitor-only --label runhold.update=monitor-only "$IMG_BUSYBOX_LATEST" sh -c "$IDLE_SCRIPT"
	std_run rhlab-update-disabled --label runhold.update=disabled "$IMG_BUSYBOX_LATEST" sh -c "$IDLE_SCRIPT"
	std_run rhlab-release-check-off --label runhold.release-check=off "$IMG_ALPINE_OLD" sh -c "$IDLE_SCRIPT"
	std_run rhlab-labeled --label runhold.scope=lab-maintenance --label runhold.group=lab-demo \
		--label 'runhold.description=Runhold lab fixture carrying scope, group and description labels' \
		"$IMG_BUSYBOX" sh -c "$IDLE_SCRIPT"
	std_run rhlab-protected --label runhold.prune.protect=true "$IMG_ALPINE" sh -c 'exit 0'

	# The one standalone fixture that is deliberately not opted in.
	std_replace rhlab-unmanaged
	docker run -d --name rhlab-unmanaged --label "$LAB_LABEL=$LAB_ID" "${LOG_ARGS[@]}" \
		"$IMG_ALPINE" sh -c "$IDLE_SCRIPT" >/dev/null

	# Prune targets. The third one, an untagged image, appears after 'lab.sh bump'.
	if [ "$(ownership volume "$ORPHAN_VOLUME")" = absent ]; then
		docker volume create --label "$LAB_LABEL=$LAB_ID" --label "$MANAGED_LABEL" "$ORPHAN_VOLUME" >/dev/null
	fi
	if [ "$(ownership network "$ORPHAN_NETWORK")" = absent ]; then
		docker network create --label "$LAB_LABEL=$LAB_ID" --label "$MANAGED_LABEL" "$ORPHAN_NETWORK" >/dev/null
	fi

	check_oom
	check_bash
}
