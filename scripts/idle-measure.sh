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
# Idle-cost measurement, the protocol in docs/engineering/health-audit.md made repeatable. Read-only:
# it reads /proc, lists and inspects through the Docker API, and writes nothing but its own
# temporary directory.
#
#   idle-measure.sh windows   CPU windows for the named processes, each with its own event census
#   idle-measure.sh bench     what one call of each endpoint Runhold uses costs dockerd
#
# Inputs, all from the environment (make idle-measure and make idle-bench export them):
#
#   IDLE_PIDS      space-separated name=PID pairs, e.g. "controller=123 agent=456 dockerd=789".
#                  windows takes any number; bench takes exactly one, named dockerd. The caller
#                  resolves the PIDs: this script never guesses which process is which.
#   WINDOWS        windows mode: number of windows (default and minimum 5 -- median and range, or
#                  nothing)
#   WINDOW_S       windows mode: seconds per window (default 660, which holds two 5-minute resyncs
#                  and one 10-minute disk tick)
#   WARMUP_S       windows mode: seconds to wait before the first window (default 95)
#   BATCHES        bench mode: batches per endpoint (default and minimum 5)
#   DOCKER_SOCKET  bench mode: the engine's API socket (default /var/run/docker.sock)
#   BENCH_*_CALLS  bench mode: calls per batch for one endpoint (defaults below)
#
# CPU comes from utime+stime ("own") and cutime+cstime ("children": reaped forks, which the own
# fields never show) in /proc/<pid>/stat, reported as percent of one core.

set -euo pipefail

# EPOCHREALTIME, printf, awk and sort -g all follow the locale's decimal separator; a comma would
# turn every elapsed time into a whole number of seconds.
export LC_ALL=C

readonly MIN_WINDOWS=5
readonly MIN_BATCHES=5
# /proc/<pid>/stat counts in clock ticks, 10 ms on every Linux this runs on. A batch that cost the
# daemon fewer ticks than this is mostly rounding, so it is flagged rather than turned into a number.
readonly MIN_BATCH_TICKS=20

# Calls per bench batch, each sized so a batch costs the daemon well above the tick resolution on a
# host like the lab. A faster host can push an endpoint under it; the output then says so, and the
# matching variable raises that batch.
readonly BENCH_PING_CALLS=${BENCH_PING_CALLS:-2000}
readonly BENCH_INFO_CALLS=${BENCH_INFO_CALLS:-300}
readonly BENCH_RESYNC_CALLS=${BENCH_RESYNC_CALLS:-10}
readonly BENCH_DF_CHEAP_CALLS=${BENCH_DF_CHEAP_CALLS:-30}
readonly BENCH_DF_VOLUME_CALLS=${BENCH_DF_VOLUME_CALLS:-1}
readonly BENCH_DF_ALL_CALLS=${BENCH_DF_ALL_CALLS:-1}

die() {
  echo "idle-measure: $*" >&2
  exit 1
}

usage() {
  echo "usage: IDLE_PIDS='name=PID ...' $0 windows|bench" >&2
  exit 2
}

workdir=$(mktemp -d)

cleanup() {
  local -a pids
  mapfile -t pids < <(jobs -p)
  if ((${#pids[@]} > 0)); then
    kill "${pids[@]}" 2>/dev/null || true
  fi

  rm -rf "${workdir}"
}

trap 'cleanup' EXIT
trap 'exit 130' INT
trap 'exit 143' TERM

hz=$(getconf CLK_TCK)

# require_count refuses a leading zero rather than normalising it: every count is used as given
# afterwards, and bash arithmetic would read 010 as octal 8 and reject 08 outright.
require_count() {
  local name=$1 value=$2 minimum=$3
  [[ ${value} =~ ^(0|[1-9][0-9]*)$ ]] || die "${name} must be a whole number without leading zeros, got '${value}'"
  ((value >= minimum)) || die "${name} must be at least ${minimum}, got ${value}"
}

# names[i] and pids[i] are the processes to read, parsed from IDLE_PIDS.
names=()
pids=()

parse_pids() {
  local pair
  local -a pairs
  read -r -a pairs <<<"${IDLE_PIDS:-}"
  ((${#pairs[@]} > 0)) || die "IDLE_PIDS is empty; name each process as name=PID"

  for pair in "${pairs[@]}"; do
    [[ ${pair} =~ ^([A-Za-z][A-Za-z0-9_-]*)=([0-9]+)$ ]] || die "IDLE_PIDS entry '${pair}' is not name=PID"
    [[ -r /proc/${BASH_REMATCH[2]}/stat ]] || die "no process ${BASH_REMATCH[2]} (${BASH_REMATCH[1]})"
    names+=("${BASH_REMATCH[1]}")
    pids+=("${BASH_REMATCH[2]}")
  done
}

# ticks PID prints "own children" in clock ticks. The command name is field 2 and may hold spaces
# and parentheses, so the fields are counted from after its closing parenthesis.
ticks() {
  local stat rest
  local -a fields
  stat=$(<"/proc/$1/stat") || die "process $1 is gone"
  rest=${stat##*) }
  read -r -a fields <<<"${rest}"
  echo "$((fields[11] + fields[12])) $((fields[13] + fields[14]))"
}

# percent TICKS SECONDS prints TICKS as percent of one core over SECONDS.
percent() {
  awk -v t="$1" -v s="$2" -v hz="${hz}" 'BEGIN { printf "%.2f", t / hz / s * 100 }'
}

# median_range prints "median (min–max)" of the numbers on stdin.
median_range() {
  sort -g | awk '
    { v[NR] = $1 }
    END {
      if (NR == 0) { print "n/a"; exit }
      m = (NR % 2) ? v[(NR + 1) / 2] : (v[NR / 2] + v[NR / 2 + 1]) / 2
      printf "%.2f (%.2f–%.2f)\n", m, v[1], v[NR]
    }'
}

population() {
  printf 'population: %s running / %s containers, %s images, %s volumes\n' \
    "$(docker ps -q | wc -l)" "$(docker ps -aq | wc -l)" \
    "$(docker images -q | wc -l)" "$(docker volume ls -q | wc -l)"
}

# --- windows ----------------------------------------------------------------------------------------

run_windows() {
  local windows=${WINDOWS:-${MIN_WINDOWS}} window_s=${WINDOW_S:-660} warmup_s=${WARMUP_S:-95}
  require_count WINDOWS "${windows}" "${MIN_WINDOWS}"
  require_count WINDOW_S "${window_s}" 1
  require_count WARMUP_S "${warmup_s}" 0
  parse_pids

  population
  echo "warm-up: ${warmup_s}s, then ${windows} windows of ${window_s}s"
  sleep "${warmup_s}"

  local w i started elapsed events_pid total
  local -a b a
  local -a before after own kids
  for ((w = 1; w <= windows; w++)); do
    # Started first, so the census covers the whole CPU window; the Action is cut at its first
    # colon, because an exec event's action carries the command it ran.
    timeout -s INT "${window_s}" docker events --format '{{.Type}} {{.Action}}' >"${workdir}/events.${w}" &
    events_pid=$!

    for i in "${!pids[@]}"; do
      before[i]=$(ticks "${pids[i]}")
    done
    started=${EPOCHREALTIME}

    sleep "${window_s}"

    for i in "${!pids[@]}"; do
      after[i]=$(ticks "${pids[i]}")
    done
    elapsed=$(awk -v a="${started}" -v b="${EPOCHREALTIME}" 'BEGIN { print b - a }')
    wait "${events_pid}" || true

    printf 'window %d/%d (%.0fs):' "${w}" "${windows}" "${elapsed}"
    for i in "${!pids[@]}"; do
      read -r -a b <<<"${before[i]}"
      read -r -a a <<<"${after[i]}"
      own[i]=$(percent $((a[0] - b[0])) "${elapsed}")
      kids[i]=$(percent $((a[1] - b[1])) "${elapsed}")
      echo "${own[i]}" >>"${workdir}/own.${names[i]}"
      echo "${kids[i]}" >>"${workdir}/kids.${names[i]}"
      printf ' %s %s/%s' "${names[i]}" "${own[i]}" "${kids[i]}"
    done

    total=$(wc -l <"${workdir}/events.${w}")
    awk -v n="${total}" -v s="${elapsed}" 'BEGIN { printf "%.2f\n", n / s }' >>"${workdir}/rate"
    printf ' | events %d (%s/s)\n' "${total}" "$(tail -n 1 "${workdir}/rate")"
    sed 's/:.*//' "${workdir}/events.${w}" | sort | uniq -c | sort -rn | sed 's/^/    /'
  done

  echo
  echo "percent of one core, median (range) over ${windows} windows of ${window_s}s:"
  for i in "${!names[@]}"; do
    printf '  %-12s own %s  children %s\n' "${names[i]}" \
      "$(median_range <"${workdir}/own.${names[i]}")" "$(median_range <"${workdir}/kids.${names[i]}")"
  done
  printf '  %-12s %s events/s\n' "events" "$(median_range <"${workdir}/rate")"
  population
}

# --- bench ------------------------------------------------------------------------------------------

socket=${DOCKER_SOCKET:-/var/run/docker.sock}

# write_calls FILE N URL... writes a curl config that requests the URLs, in order, N times over.
write_calls() {
  local file=$1 count=$2 url n
  shift 2
  : >"${file}"
  for ((n = 0; n < count; n++)); do
    for url in "$@"; do
      printf 'url = "http://docker%s"\noutput = "/dev/null"\n' "${url}" >>"${file}"
    done
  done
}

# run_calls FILE: one connection, the calls in FILE in sequence. A non-2xx answer (the Swarm lists
# on an engine outside a Swarm) still costs the daemon a request, which is what is being measured.
run_calls() {
  curl --unix-socket "${socket}" -sS -K "$1"
}

# dockerd_ticks prints the daemon's own ticks; its children are containerd shims, not API work.
dockerd_ticks() {
  local -a t
  read -r -a t <<<"$(ticks "${pids[0]}")"
  echo "${t[0]}"
}

# bench_endpoint LABEL CALLS URL... measures BATCHES batches of CALLS repetitions of the URL set,
# bracketed by two idle controls as long as an uncounted calibration batch.
bench_endpoint() {
  local label=$1 calls=$2 file="${workdir}/calls"
  shift 2
  write_calls "${file}" "${calls}" "$@"

  local started t0 duration c0 c1 n
  local -a batch_ticks batch_secs

  started=${EPOCHREALTIME}
  run_calls "${file}"
  duration=$(awk -v a="${started}" -v b="${EPOCHREALTIME}" 'BEGIN { print b - a }')

  t0=$(dockerd_ticks)
  sleep "${duration}"
  c0=$(($(dockerd_ticks) - t0))

  for ((n = 0; n < batches; n++)); do
    t0=$(dockerd_ticks)
    started=${EPOCHREALTIME}
    run_calls "${file}"
    batch_secs[n]=$(awk -v a="${started}" -v b="${EPOCHREALTIME}" 'BEGIN { print b - a }')
    batch_ticks[n]=$(($(dockerd_ticks) - t0))
  done

  t0=$(dockerd_ticks)
  sleep "${duration}"
  c1=$(($(dockerd_ticks) - t0))

  local rate below=0 per_call=()
  rate=$(awk -v a="${c0}" -v b="${c1}" -v d="${duration}" 'BEGIN { print (a + b) / (2 * d) }')
  for ((n = 0; n < batches; n++)); do
    if ((batch_ticks[n] < MIN_BATCH_TICKS)); then
      below=1
    fi
    per_call[n]=$(awk -v t="${batch_ticks[n]}" -v r="${rate}" -v s="${batch_secs[n]}" -v c="${calls}" -v hz="${hz}" \
      'BEGIN { printf "%.3f", (t - r * s) / c / hz * 1000 }')
  done

  printf '%-24s %5d calls/batch  ' "${label}" "${calls}"
  if ((below)); then
    printf 'below resolution (a batch under %d ticks; raise its batch size)' "${MIN_BATCH_TICKS}"
  else
    printf 'per call %s ms' "$(printf '%s\n' "${per_call[@]}" | median_range)"
  fi
  printf '\n    batch ticks: %s | idle controls (%.1fs each): %d, %d ticks\n' \
    "${batch_ticks[*]}" "${duration}" "${c0}" "${c1}"
}

run_bench() {
  batches=${BATCHES:-${MIN_BATCHES}}
  require_count BATCHES "${batches}" "${MIN_BATCHES}"
  local calls
  for calls in BENCH_PING_CALLS BENCH_INFO_CALLS BENCH_RESYNC_CALLS BENCH_DF_CHEAP_CALLS \
    BENCH_DF_VOLUME_CALLS BENCH_DF_ALL_CALLS; do
    require_count "${calls}" "${!calls}" 1
  done
  parse_pids
  ((${#pids[@]} == 1)) && [[ ${names[0]} == dockerd ]] || die "bench takes exactly one IDLE_PIDS entry, dockerd=PID"
  [[ -S ${socket} ]] || die "DOCKER_SOCKET '${socket}' is not a socket"
  command -v curl >/dev/null 2>&1 || die "curl is required"

  # The population and the resync set's IDs are read through the docker CLI, and must come from the
  # engine curl measures: IDs from another engine would make the resync set a run of 404s, which the
  # bench counts like any other answer.
  export DOCKER_HOST="unix://${socket}"

  population

  # The calls one full resync makes, read from this host's current population: the container list,
  # one inspect per container and per distinct image in use, the other six lists, and the three
  # node lists (node collection, leader check, manager resources).
  local -a resync=("/containers/json?all=1")
  local id
  while read -r id; do
    resync+=("/containers/${id}/json")
  done < <(docker ps -aq --no-trunc)
  while read -r id; do
    resync+=("/images/${id}/json")
  done < <(docker ps -aq | xargs -r docker inspect --format '{{.Image}}' | sort -u)
  resync+=(/networks /volumes "/services?status=true" /tasks /configs /secrets /nodes /nodes /nodes)
  echo "resync set: ${#resync[@]} calls"

  bench_endpoint "GET /_ping" "${BENCH_PING_CALLS}" /_ping
  bench_endpoint "GET /info" "${BENCH_INFO_CALLS}" /info
  bench_endpoint "resync set" "${BENCH_RESYNC_CALLS}" "${resync[@]}"
  bench_endpoint "df type=image" "${BENCH_DF_CHEAP_CALLS}" "/system/df?type=image"
  bench_endpoint "df type=build-cache" "${BENCH_DF_CHEAP_CALLS}" "/system/df?type=build-cache"
  bench_endpoint "df type=container" "${BENCH_DF_CHEAP_CALLS}" "/system/df?type=container"
  bench_endpoint "df type=volume" "${BENCH_DF_VOLUME_CALLS}" "/system/df?type=volume"
  bench_endpoint "df (all types)" "${BENCH_DF_ALL_CALLS}" /system/df
}

case ${1:-} in
  windows) run_windows ;;
  bench) run_bench ;;
  *) usage ;;
esac
