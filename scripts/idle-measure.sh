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
#   idle-measure.sh windows   CPU and resident memory of the named processes over idle windows,
#                             each window with its own Docker event census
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
# fields never show) in /proc/<pid>/stat, reported as percent of one core. Memory comes from
# /proc/<pid>/status: VmRSS at the end of each window, and VmHWM (the peak resident set since the
# process started) once at the end. A process that exits, turns zombie or has its PID recycled
# during a run stops the run: its counters would otherwise read as idle.

set -euo pipefail
# Most readings run inside a command substitution, which does not inherit errexit by default: a
# process that vanished would then die only in the subshell and be read as an empty value.
shopt -s inherit_errexit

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

# The background jobs are this script's own docker events listeners; the array is not named pids,
# which is the global list of measured processes.
cleanup() {
  local -a jobs_left
  mapfile -t jobs_left < <(jobs -p)
  if ((${#jobs_left[@]} > 0)); then
    kill "${jobs_left[@]}" 2>/dev/null || true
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

# names[i], pids[i] and starts[i] are the processes to read, parsed from IDLE_PIDS; starts[i] is
# the process start time, so a PID recycled during a run is not read in place of the original.
names=()
pids=()
starts=()

parse_pids() {
  local pair
  local -a pairs
  read -r -a pairs <<<"${IDLE_PIDS:-}"
  ((${#pairs[@]} > 0)) || die "IDLE_PIDS is empty; name each process as name=PID"

  local name pid seen rest
  local -a fields
  for pair in "${pairs[@]}"; do
    [[ ${pair} =~ ^([A-Za-z][A-Za-z0-9_-]*)=([0-9]+)$ ]] || die "IDLE_PIDS entry '${pair}' is not name=PID"
    name=${BASH_REMATCH[1]}
    pid=${BASH_REMATCH[2]}
    for seen in "${names[@]}"; do
      [[ ${seen} != "${name}" ]] || die "IDLE_PIDS names ${name} twice"
    done
    [[ -r /proc/${pid}/stat ]] || die "no process ${pid} (${name})"
    rest=$(stat_fields "${pid}")
    read -r -a fields <<<"${rest}"
    [[ ${fields[0]} != [ZX] ]] || die "process ${pid} (${name}) is gone"
    names+=("${name}")
    pids+=("${pid}")
    starts+=("${fields[19]}")
  done
}

# stat_fields PID prints /proc/PID/stat from field 3 (the state) on. The command name is field 2
# and may hold spaces and parentheses, so the fields are counted from after its closing parenthesis.
stat_fields() {
  local stat
  stat=$(<"/proc/$1/stat") || die "process $1 is gone"
  echo "${stat##*) }"
}

# ticks I prints "own children" of process I in clock ticks: utime+stime, then cutime+cstime. A
# zombie or dead process, or one whose start time no longer matches (the PID was recycled), is
# gone: its counters would read as idle.
ticks() {
  local rest
  local -a fields
  rest=$(stat_fields "${pids[$1]}")
  read -r -a fields <<<"${rest}"
  [[ ${fields[0]} != [ZX] ]] || die "process ${pids[$1]} (${names[$1]}) is gone"
  [[ ${fields[19]} == "${starts[$1]}" ]] || die "process ${pids[$1]} (${names[$1]}) was replaced"
  echo "$((fields[11] + fields[12])) $((fields[13] + fields[14]))"
}

# status_kib I FIELD prints FIELD (VmRSS, VmHWM) of process I's /proc/PID/status in KiB. Callers
# assign it on its own line, so a failure here stops the run instead of reading as 0.
status_kib() {
  local value
  value=$(awk -v f="$2:" '$1 == f { print $2; found = 1 } END { exit !found }' "/proc/${pids[$1]}/status") ||
    die "process ${pids[$1]} (${names[$1]}) is gone or has no $2"
  echo "${value}"
}

# mib KIB prints KIB in MiB.
mib() {
  awk -v k="$1" 'BEGIN { printf "%.2f", k / 1024 }'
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
  # The census is part of every window, so an engine that does not answer stops the run here
  # rather than reading as a window that saw no events.
  docker info >/dev/null 2>&1 || die "no Docker engine answers 'docker info'; the event census needs one"

  population
  echo "warm-up: ${warmup_s}s, then ${windows} windows of ${window_s}s"
  echo "each window: name, cpu own/children in percent of one core, rss at the window's end"
  sleep "${warmup_s}"

  local w i started elapsed events_pid events_status total kib
  local -a b a
  local -a before after own kids rss
  for ((w = 1; w <= windows; w++)); do
    # Started first, so the census covers the whole CPU window; the Action is cut at its first
    # colon, because an exec event's action carries the command it ran.
    timeout -s INT "${window_s}" docker events --format '{{.Type}} {{.Action}}' >"${workdir}/events.${w}" &
    events_pid=$!

    for i in "${!pids[@]}"; do
      before[i]=$(ticks "${i}")
    done
    started=${EPOCHREALTIME}

    sleep "${window_s}"

    for i in "${!pids[@]}"; do
      after[i]=$(ticks "${i}")
    done
    elapsed=$(awk -v a="${started}" -v b="${EPOCHREALTIME}" 'BEGIN { print b - a }')
    # timeout answers 124 when it ended the listener, which is the normal end of a window; anything
    # else means the census stopped early and the count would understate the window.
    events_status=0
    wait "${events_pid}" || events_status=$?
    ((events_status == 124)) || die "docker events ended early (status ${events_status}); window ${w} has no complete census"

    printf 'window %d/%d (%.0fs):' "${w}" "${windows}" "${elapsed}"
    for i in "${!pids[@]}"; do
      read -r -a b <<<"${before[i]}"
      read -r -a a <<<"${after[i]}"
      own[i]=$(percent $((a[0] - b[0])) "${elapsed}")
      kids[i]=$(percent $((a[1] - b[1])) "${elapsed}")
      kib=$(status_kib "${i}" VmRSS)
      rss[i]=$(mib "${kib}")
      echo "${own[i]}" >>"${workdir}/own.${names[i]}"
      echo "${kids[i]}" >>"${workdir}/kids.${names[i]}"
      echo "${rss[i]}" >>"${workdir}/rss.${names[i]}"
      printf ' %s %s/%s%% %s MiB' "${names[i]}" "${own[i]}" "${kids[i]}" "${rss[i]}"
    done

    total=$(wc -l <"${workdir}/events.${w}")
    awk -v n="${total}" -v s="${elapsed}" 'BEGIN { printf "%.2f\n", n / s }' >>"${workdir}/rate"
    printf ' | events %d (%s/s)\n' "${total}" "$(tail -n 1 "${workdir}/rate")"
    sed 's/:.*//' "${workdir}/events.${w}" | sort | uniq -c | sort -rn | sed 's/^/    /'
  done

  echo
  echo "median (range) over ${windows} windows of ${window_s}s; cpu in percent of one core:"
  local peak
  for i in "${!names[@]}"; do
    ticks "${i}" >/dev/null
    kib=$(status_kib "${i}" VmHWM)
    peak=$(mib "${kib}")
    printf '  %-12s cpu own %s  children %s  rss %s MiB  peak rss %s MiB\n' "${names[i]}" \
      "$(median_range <"${workdir}/own.${names[i]}")" "$(median_range <"${workdir}/kids.${names[i]}")" \
      "$(median_range <"${workdir}/rss.${names[i]}")" "${peak}"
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
  read -r -a t <<<"$(ticks 0)"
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
