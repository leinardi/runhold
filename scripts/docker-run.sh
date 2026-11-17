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
# Containerized dev stack: the controller and agent images, on the local engine, as `make run` runs
# the binaries. Driven by `make docker-run`, which builds and loads the images first.
#
# Every input arrives through the environment (the Makefile exports them) and every docker command
# line is a Bash array with quoted expansions, so no value can become shell syntax and a path with
# spaces works:
#
#   DOCKER_RUN_CONTROLLER_IMAGE  controller image reference (required)
#   DOCKER_RUN_AGENT_REF         agent image reference (required)
#   DOCKER_RUN_AGENT_IMPL        the agent image's implementation, go or rust (required): it picks
#                                the config flag's spelling, -config for Go, --config for Rust
#   DOCKER_RUN_BIND              host address the controller is published on (default 127.0.0.1)
#   CONTROLLER_PORT              host port the controller is published on (default 8080)
#   DOCKER_SOCKET                host Docker socket the agent is given (default /var/run/docker.sock)
#   DOCKER_RUN_TOKEN             enrollment bootstrap token, from DEV_BOOTSTRAP_TOKEN (default dev-bootstrap-token)
#   DOCKER_RUN_AGENT_CONFIG      optional agent config file, bound read-only at the same path
#   DOCKER_RUN_IDENTITY_DIR      optional directory the agent must see at the same absolute path
#
# The run owns only what it creates: two containers and a network with fixed names. It refuses to
# start when any of them already exists, so a second run can never remove the first one's objects,
# and on exit it removes exactly the objects it created.

set -euo pipefail

readonly NETWORK=runhold-dev
readonly CONTROLLER=runhold-dev-controller
readonly AGENT=runhold-dev-agent
readonly HEALTH_TIMEOUT_S=60

created_network=0
created_controller=0
created_agent=0
cleaned=0

die() {
  echo "docker-run: $*" >&2
  exit 1
}

cleanup() {
  if [[ ${cleaned} -eq 1 ]]; then
    return
  fi

  cleaned=1

  # The log followers and container waits are this script's own children; stopping them first keeps
  # them from printing into the terminal after the prompt returns.
  local -a pids
  mapfile -t pids < <(jobs -p)
  if ((${#pids[@]} > 0)); then
    kill "${pids[@]}" 2>/dev/null || true
  fi

  # Containers before the network: a network with an attached container cannot be removed. -v takes
  # the controller's anonymous /data volume with it, so each run starts from fresh state.
  if [[ ${created_agent} -eq 1 ]]; then
    docker rm -f -v "${AGENT}" >/dev/null 2>&1 || true
  fi

  if [[ ${created_controller} -eq 1 ]]; then
    docker rm -f -v "${CONTROLLER}" >/dev/null 2>&1 || true
  fi

  if [[ ${created_network} -eq 1 ]]; then
    docker network rm "${NETWORK}" >/dev/null 2>&1 || true
  fi
}

# Installed before anything is created, so no exit path — an error, Ctrl+C, a container stopping —
# leaves an object behind.
trap 'cleanup' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

# wait -n on named PIDs appeared in Bash 5.1; macOS still ships 3.2 as /bin/bash.
if ((BASH_VERSINFO[0] < 5 || (BASH_VERSINFO[0] == 5 && BASH_VERSINFO[1] < 1))); then
  die "Bash 5.1 or newer is required (this is ${BASH_VERSION})"
fi

controller_image=${DOCKER_RUN_CONTROLLER_IMAGE:?DOCKER_RUN_CONTROLLER_IMAGE is required}
agent_image=${DOCKER_RUN_AGENT_REF:?DOCKER_RUN_AGENT_REF is required}
agent_impl=${DOCKER_RUN_AGENT_IMPL:-}
bind=${DOCKER_RUN_BIND:-127.0.0.1}
port=${CONTROLLER_PORT:-8080}
socket=${DOCKER_SOCKET:-/var/run/docker.sock}
token=${DOCKER_RUN_TOKEN:-dev-bootstrap-token}
agent_config=${DOCKER_RUN_AGENT_CONFIG:-}
identity_dir=${DOCKER_RUN_IDENTITY_DIR:-}

# --- validate every input before anything is created -----------------------------------------------

# Required even without an agent config: a run that cannot say which agent it starts has guessed,
# and the Rust agent refuses Go's single-dash -config.
case ${agent_impl} in
  go) config_flag=-config ;;
  rust) config_flag=--config ;;
  *) die "DOCKER_RUN_AGENT_IMPL must be go or rust, got '${agent_impl}'" ;;
esac

if ! [[ ${port} =~ ^[0-9]{1,5}$ ]] || ((10#${port} < 1 || 10#${port} > 65535)); then
  die "CONTROLLER_PORT must be a port number between 1 and 65535, got '${port}'"
fi

port=$((10#${port}))

valid_ipv4() {
  local IFS=.
  local -a octets
  [[ $1 =~ ^[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}\.[0-9]{1,3}$ ]] || return 1
  read -r -a octets <<<"$1"
  local octet
  for octet in "${octets[@]}"; do
    ((10#${octet} <= 255)) || return 1
  done
}

# An IPv6 literal is bracketed wherever it is joined to a port; the probe address is where the
# controller can be reached from this host, which for a wildcard bind is the matching loopback.
if valid_ipv4 "${bind}"; then
  publish_host=${bind}
  probe_host=${bind}
  [[ ${bind} == 0.0.0.0 ]] && probe_host=127.0.0.1
elif [[ ${bind} =~ ^[0-9A-Fa-f:.]+$ && ${bind} == *:* ]]; then
  publish_host="[${bind}]"
  probe_host="[${bind}]"
  [[ ${bind} == :: ]] && probe_host="[::1]"
else
  die "DOCKER_RUN_BIND must be an IP address literal, got '${bind}'"
fi

# A bind mount written as -v source:target:ro splits on colons, so a path carrying one cannot be
# passed through unambiguously.
require_absolute() {
  local name=$1 path=$2
  [[ ${path} == /* ]] || die "${name} must be an absolute path, got '${path}'"
  [[ ${path} != *:* ]] || die "${name} must not contain a colon, got '${path}'"
}

require_absolute DOCKER_SOCKET "${socket}"
[[ -S ${socket} ]] || die "DOCKER_SOCKET '${socket}' is not a socket"

if [[ -n ${identity_dir} ]]; then
  require_absolute DOCKER_RUN_IDENTITY_DIR "${identity_dir}"
  [[ -d ${identity_dir} ]] || die "DOCKER_RUN_IDENTITY_DIR '${identity_dir}' is not a directory"
fi

if [[ -n ${agent_config} ]]; then
  require_absolute DOCKER_RUN_AGENT_CONFIG "${agent_config}"
  [[ -f ${agent_config} ]] || die "DOCKER_RUN_AGENT_CONFIG '${agent_config}' is not a file"
fi

command -v curl >/dev/null 2>&1 || die "curl is required to wait for the controller"

# --- refuse to touch anything another run (or a crashed one) still owns ----------------------------

for name in "${CONTROLLER}" "${AGENT}"; do
  if docker container inspect "${name}" >/dev/null 2>&1; then
    die "container ${name} already exists; stop the other run or remove it with 'make docker-run-clean'"
  fi
done

if docker network inspect "${NETWORK}" >/dev/null 2>&1; then
  die "network ${NETWORK} already exists; stop the other run or remove it with 'make docker-run-clean'"
fi

# --- controller -----------------------------------------------------------------------------------

docker network create "${NETWORK}" >/dev/null
created_network=1

# Created, then started: a start that fails (the port is taken) still leaves a container this run
# created and must remove. No --rm, so a container that exits early still has logs to show. The
# token is passed by name, so its value never appears on a command line.
controller_args=(
  create
  --name "${CONTROLLER}"
  --network "${NETWORK}"
  -p "${publish_host}:${port}:8080"
  -e RUNHOLD_LOG__LEVEL=debug
  -e RUNHOLD_AUTH__MODE=none
  -e RUNHOLD_AUTH__BOOTSTRAP_TOKEN
  "${controller_image}"
)

RUNHOLD_AUTH__BOOTSTRAP_TOKEN=${token} docker "${controller_args[@]}" >/dev/null
created_controller=1
docker start "${CONTROLLER}" >/dev/null

health_url="http://${probe_host}:${port}/healthz"
deadline=$((SECONDS + HEALTH_TIMEOUT_S))
healthy=0

while ((SECONDS < deadline)); do
  if curl -fsS -o /dev/null --max-time 2 "${health_url}" 2>/dev/null; then
    healthy=1
    break
  fi

  if [[ $(docker container inspect -f '{{.State.Running}}' "${CONTROLLER}" 2>/dev/null) != true ]]; then
    break
  fi

  sleep 1
done

if [[ ${healthy} -ne 1 ]]; then
  echo "docker-run: the controller did not answer ${health_url} within ${HEALTH_TIMEOUT_S}s; its logs:" >&2
  docker logs "${CONTROLLER}" >&2 || true
  exit 1
fi

# --- agent ----------------------------------------------------------------------------------------

agent_args=(
  create
  --name "${AGENT}"
  --network "${NETWORK}"
  -v "${socket}:/var/run/docker.sock"
  -e RUNHOLD_LOG__LEVEL=debug
  -e "RUNHOLD_CONTROLLER__URL=ws://${CONTROLLER}:8080"
  -e RUNHOLD_CONTROLLER__BOOTSTRAP_TOKEN
)

# Same path inside and out: Compose refresh proves the agent reads the files the daemon reads by
# comparing paths, so a directory mounted anywhere else would fail that proof.
if [[ -n ${identity_dir} ]]; then
  agent_args+=(-v "${identity_dir}:${identity_dir}:ro")
fi

if [[ -n ${agent_config} ]]; then
  agent_args+=(-v "${agent_config}:${agent_config}:ro")
fi

agent_args+=("${agent_image}")

if [[ -n ${agent_config} ]]; then
  agent_args+=("${config_flag}" "${agent_config}")
fi

RUNHOLD_CONTROLLER__BOOTSTRAP_TOKEN=${token} docker "${agent_args[@]}" >/dev/null
created_agent=1
docker start "${AGENT}" >/dev/null

echo "Runhold containerized dev stack — http://${probe_host}:${port}  (Ctrl+C to stop)"

# --- follow both, stop when either exits ----------------------------------------------------------

follow_logs() {
  local name=$1 line
  docker logs -f "${name}" 2>&1 | while IFS= read -r line; do
    printf '[%s] %s\n' "${name}" "${line}"
  done
}

follow_logs "${CONTROLLER}" &
follow_logs "${AGENT}" &

docker wait "${CONTROLLER}" >/dev/null &
controller_wait=$!
docker wait "${AGENT}" >/dev/null &
agent_wait=$!

set +e
wait -n "${controller_wait}" "${agent_wait}"
set -e

if ! kill -0 "${controller_wait}" 2>/dev/null; then
  exited=${CONTROLLER}
else
  exited=${AGENT}
fi

# Removed here rather than by the EXIT trap alone, so the reason is the last line printed rather
# than lost among the other container's final log lines. The trap then finds nothing left to do.
cleanup
echo "docker-run: ${exited} exited; the stack has been removed" >&2
exit 1
