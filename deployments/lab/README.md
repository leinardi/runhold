# Runhold lab

One command deploys a broad, repeatable set of runtime scenarios on the local Docker engine: Swarm,
Compose and standalone containers in many states. One command removes exactly what it deployed and
nothing else. Use it to check Runhold by hand without building failure states one at a time.

```bash
make lab-up        # every scope; or lab-up-standalone, lab-up-compose, lab-up-swarm
make lab-status    # what is deployed, and the states worth checking
make lab-run       # make run, with an agent that may refresh the lab's Compose projects
make lab-docker-run # the same, from the container images (make docker-run)
make lab-bump      # publish a new digest so the stale-digest fixtures show an update
make lab-churn     # add the fixtures that never settle; not part of lab-up
make lab-down      # remove everything the lab created, churn included
make lab-reset     # lab-down, then lab-up
```

**`lab-up` settles.** Every fixture it deploys reaches a resting state within about a minute of the
command returning and stays there: a failed service stays failed rather than respawning, and no
container is replaced once the lab is up. Bootstrap churn is expected — the failing updates that
manufacture the `rollback` and `update-paused` fixtures create and shut down tasks on the way — but
it stops. A lab left running overnight costs what an idle one costs, and a screenshot taken a
minute later still matches. The fixtures that cycle forever are real and worth testing against;
they live in the `churn` scope, which `make lab-churn` adds by name and no `lab-up` deploys.

`deployments/lab/lab.sh up|down|status|bump|reset [all|standalone|compose|swarm]` is the same thing
without Make. `down`, `status` and `bump` take no scope: `down` removes every object the lab
created, whichever scope created it, and `reset SCOPE` runs that full `down` before `up SCOPE`.

## Requirements

- The `docker` CLI and the Compose v2 plugin (`docker compose`), talking to a local engine: Docker
  Engine on Linux, or Docker Desktop on macOS. A recent Docker is assumed (the lab is developed
  against 29.x): the stack deploy uses `docker stack deploy --detach`, available from Docker 26, and
  a `stack.yaml` without a `version:` key.
- `curl`, to probe the lab's registry.
- bash 3.2 or later. The scripts run under macOS `/bin/bash` and avoid GNU/BSD-specific flags.
- Network access for the first `up`, which pulls a handful of small multi-arch images (`alpine`,
  `busybox`, `bash`, `traefik/whoami`, `registry.k8s.io/pause`, `gcr.io/distroless/static-debian12`,
  `registry`).
- Free ports on `127.0.0.1`: `5055` for the registry (`LAB_REGISTRY_PORT` moves it; macOS AirPlay
  holds 5000), and `5056` and `5057` for the Swarm stack's ingress and host-mode ports.

## Ownership and teardown

Every object the lab creates carries `runhold.lab.id=<LAB_ID>`: containers, services, volumes,
networks, secrets, configs and the images it builds. `LAB_ID` is six random hex characters generated
on the first `up` and kept in `deployments/lab/.state/lab.env` (gitignored, one per checkout).
Teardown filters on that exact ID and never on a bare `runhold.lab` label.

- **One lab per engine.** `up` refuses when the engine holds objects labeled with a different lab
  ID: another checkout, or a stale lab whose state file is gone, owns the engine. It also refuses,
  rather than adopts, a non-lab object that holds one of the lab's names (`rhlab-*`, the `rhlab`
  stack, the `rhlab-web` and `rhlab-jobs` projects).
- **Nothing half-deployed.** Every requested scope's checks run before the first object is created,
  so a refused `up` leaves nothing behind.
- **Swarm.** On an engine that is not in a swarm, `up swarm` runs
  `swarm init --advertise-addr 127.0.0.1` and records the new cluster ID. On an existing manager it
  uses that swarm and records nothing. A worker, a locked swarm, or any other state fails the swarm
  scope with a clear message. `down` leaves the swarm only when the lab created it (the recorded
  cluster ID is the engine's current one) and nothing but the system objects is left in it. If
  someone created a service, secret, config or swarm network there after `lab-up`, `down` lists it,
  keeps the swarm and its record, and exits 0 with a warning; a later `down` retries the leave.
- **Down is honest.** A "not found" counts as success. Any other failure is reported and teardown
  carries on. If anything failed, or objects with the lab ID remain, `down` lists them, keeps the
  state file, and exits 1; run it again once the cause is fixed. `down` with no state file does
  nothing and exits 0.
- **Pulled images.** `up` records an image in the state file only when it was absent before the lab
  pulled it. They stay cached by default, and the state file is kept to remember them.
  `LAB_PURGE_IMAGES=1 make lab-down` removes them with a plain `docker rmi`; an image a non-lab
  container now uses is kept, with a warning.

## Compose refresh

`make run` starts the agent with no `compose_projects`, so the lab's Compose containers show image
status as informational only. `make lab-run` starts the same dev stack with
`-config deployments/lab/.state/agent.yaml`, which `up compose` writes: one `compose_projects` entry
per project with its absolute `working_dir`, `compose.yaml` and the project's `.lab.env`. That is
what lets Runhold refresh `rhlab-jobs/stale`.

The agent runs natively there, so Compose must be installed where the agent looks for it itself (a
system plugin directory such as `/usr/libexec/docker/cli-plugins` or
`/usr/local/lib/docker/cli-plugins`, or `docker-compose` on `PATH`), not only under
`~/.docker/cli-plugins`.

`make lab-docker-run` runs the same stack from the images, with the `agent-compose` image, which
carries its own plugin. The lab directory and `agent.yaml` are bound read-only into the agent at the
paths they have on the host, which is what its path-identity proof needs; both lab projects report
refresh-eligible. The controller runs in a container there, so the lab registry on the host's
`127.0.0.1:5055` is not reachable from it: `rhlab-jobs/stale` shows a registry error instead of an
update. Use `make lab-run` to exercise that refresh end to end.

Both launches can run the Rust agent instead of the Go one while the port runs
([`docs/rust-port.md`](../../docs/rust-port.md)). `make lab-run AGENT_IMPL=rust` builds and runs
`target/release/agent --config deployments/lab/.state/agent.yaml` (the Rust CLI takes `--config`
only). `make lab-docker-run DOCKER_RUN_AGENT_IMAGE=rust-agent-compose` runs the Rust compose image;
`scripts/docker-run.sh` reads the implementation from `DOCKER_RUN_AGENT_IMPL`, which the make target
derives from the image name, and refuses to start without it.

The Rust controller can stand in the same way: `make lab-run CONTROLLER_IMPL=rust` builds the SPA,
then `target/release/controller`, which embeds it, and runs it with the same environment; with
`AGENT_IMPL=rust` too, the whole stack is Rust. `make lab-docker-run
DOCKER_RUN_CONTROLLER_IMAGE=rust-controller` runs the Rust controller image, which takes the same
environment as the Go one.

## Scenario catalog

All fixtures carry `runhold.managed=true` except exactly one per scope, named `*-unmanaged`. Every
lab container logs through `json-file` capped at `max-size=1m`, `max-file=2`, whatever the daemon's
default driver is; the one exception is `rhlab-logs-none`.

The expected observed states below were recorded on Linux with Docker Engine 29.8.1 (runc).

### Standalone

| Container | Image | Expected observed state |
| --- | --- | --- |
| `rhlab-sh` | `alpine:3.20` | running; terminal with `sh` |
| `rhlab-bash` | `bash:5.2` | running; terminal with `bash` |
| `rhlab-distroless` | `registry.k8s.io/pause:3.10` | running; no shell: Terminal probes and says "No shell could be attached" |
| `rhlab-noshell-http` | `traefik/whoami:v1.10.0` | running; scratch image serving HTTP, no shell |
| `rhlab-completed` | `alpine:3.20` | exited 0 |
| `rhlab-exit-error` | `alpine:3.20` | exited 3 |
| `rhlab-oom` | `alpine:3.20` | exited 137, `OOMKilled=true` (16m memory, no swap, silent allocator); `up` fails if this is not reached within 30 s |
| `rhlab-start-failed` | `gcr.io/distroless/static-debian12:nonroot` | `created`, `ExitCode=127`, `State.Error` set: `exec: "/nonexistent": stat /nonexistent: no such file or directory` (another runtime may leave it `exited` 127) |
| `rhlab-restart-exhausted` | `alpine:3.20` | exited 1 with `RestartCount=3`, restart budget spent (`--restart on-failure:3`) |
| `rhlab-created` | `alpine:3.20` | created, never started |
| `rhlab-paused` | `alpine:3.20` | paused |
| `rhlab-healthy` | `busybox:1.36` | running, healthy (busybox `httpd` probed with `wget`) |
| `rhlab-unhealthy` | `busybox:1.36` | running, unhealthy |
| `rhlab-health-starting` | `busybox:1.36` | running, health `starting` for 24 h (long `start_period`) |
| `rhlab-logs-chatty` | `alpine:3.20` | stdout and stderr, ANSI colour, JSON lines and multiline events every 2 s |
| `rhlab-logs-none` | `alpine:3.20` | `--log-driver none`: no logs to show |
| `rhlab-exec` | `alpine:3.20` | running, with a detached `sleep 3600` exec session |
| `rhlab-cpu` | `alpine:3.20` | `yes > /dev/null` capped at `--cpus 0.05` |
| `rhlab-nonroot` | `alpine:3.20` | runs as user 65534 |
| `rhlab-readonly` | `alpine:3.20` | read-only root filesystem |
| `rhlab-outdated` | `alpine:3.18.0` | release check reports a newer release |
| `rhlab-digest-pinned` | `busybox@sha256:…` (1.35.0) | digest-pinned reference, resolved from `RepoDigests` at `up` |
| `rhlab-latest` | `busybox:latest` | `latest` tag |
| `rhlab-stale-digest` | `localhost:5055/rhlab/app:stable` | up to date until `make lab-bump`, then stale |
| `rhlab-update-digest-refresh` | `busybox:latest` | `runhold.update=digest-refresh` |
| `rhlab-update-monitor-only` | `busybox:latest` | `runhold.update=monitor-only` |
| `rhlab-update-disabled` | `busybox:latest` | `runhold.update=disabled` |
| `rhlab-release-check-off` | `alpine:3.18.0` | `runhold.release-check=off`: no release flag despite the old tag |
| `rhlab-labeled` | `busybox:1.36` | `runhold.scope`, `runhold.group` and `runhold.description` |
| `rhlab-protected` | `alpine:3.20` | exited 0, `runhold.prune.protect=true` |
| `rhlab-unmanaged` | `alpine:3.20` | running, not opted in |
| `rhlab-registry` | `registry:2` | the lab's registry on `127.0.0.1:5055` |

Prune targets: the volume `rhlab-orphan-vol`, the network `rhlab-orphan-net`, and after
`make lab-bump` the untagged new `rhlab/app` image.

### Compose `rhlab-web`

- `web`: `traefik/whoami:v1.10.0` ×2, healthy, each replica publishing 8080 on an ephemeral
  `127.0.0.1` port. The image has no shell, so the health check executes the binary itself.
- `api`: `bash:5.2`, running; starts only once `web` is healthy and `init` completed successfully.
  It mounts the named volume, the file secret (`compose/web/secret.txt`, a dummy value) and the
  config.
- `init`: exited 0.
- `migrate`: exited 1, `restart: "no"`.
- `cache`: stopped after `up` (exited 143).
- A one-off: `compose run -d api sleep 3600`, running.
- The `backend` network and `data` volume, both lab-labeled.

### Compose `rhlab-jobs`

- `crashloop`: `restart: on-failure:5`, restarting, then exited 1 after five attempts.
- `stale`: `localhost:5055/rhlab/app:stable`; stale after `make lab-bump`, and the fixture to run a
  Compose refresh on (`make lab-run`).
- `pinned`: `busybox@sha256:…` (1.36), resolved at `up`.
- `unmanaged`: running, not opted in.

### Swarm stack `rhlab`

| Service | Expected observed state |
| --- | --- |
| `rhlab_replicated` | `traefik/whoami` 3/3, ingress port 5056 |
| `rhlab_replicated-shell` | `alpine:3.20` 3/3; a terminal with `sh` in any of its three tasks |
| `rhlab_logs-levels` | `alpine:3.20` 3/3; DEBUG/INFO/WARN/ERROR/FATAL lines in ANSI colour (basic, bright, 256-colour, truecolour), errors and stack traces on stderr, each tagged with its replica slot, every 2 s |
| `rhlab_global` | `pause`, global 1/1 |
| `rhlab_scaled-zero` | 0/0 |
| `rhlab_job-ok` | replicated job, 1/1 completed |
| `rhlab_job-fail` | replicated job, failed (`non-zero exit (1)`, no restart) |
| `rhlab_global-job` | global job, completed |
| `rhlab_failed` | 0/1, one task failed with `non-zero exit (1)` and no restart (`condition: none`) |
| `rhlab_pending` | 0/1, task pending: `no suitable node` (unsatisfiable placement constraint) |
| `rhlab_stale-digest` | declares `app:stable`, which `docker stack deploy` pins to the registry's digest; up to date until `make lab-bump`, then stale and refreshable |
| `rhlab_outdated` | `alpine:3.18.0` |
| `rhlab_bash` | `bash:5.2`; mounts the stack's volume, secret and config |
| `rhlab_no-shell` | `traefik/whoami`, host-mode port 5057 |
| `rhlab_unmanaged` | not opted in |
| `rhlab_rollback` | a failing update (`--args "sh -c 'exit 1'"`, `failure_action: rollback`, `monitor: 5s`) ends at `UpdateStatus.State=rollback_completed` |
| `rhlab_update-paused` | the same update with `failure_action: pause` ends at `paused`, 0/1, the failed task left in place (`condition: none`, so the paused slot is not respawned forever) |
| `rhlab_standalone-svc` | created with `docker service create`, so it has no stack namespace |

The stack also creates the attachable overlay network `rhlab_appnet`, the volume `rhlab_data`, the
secret `rhlab_token` and the config `rhlab_app_conf`.

### Churn (`make lab-churn`, never part of `lab-up`)

Two fixtures that never settle, for pointing Runhold at state that will not hold still. They are a
scope of their own because they cost something for as long as they exist: each replaces or restarts
a container every few seconds, and left running they are the lab's entire event rate.

| Object | Expected observed state |
| --- | --- |
| `rhlab-restarting` | `alpine:3.20`, `--restart always`, exits 1: restarting forever, the **same container** each time, `RestartCount` climbing |
| `rhlab-crashloop-svc` | a service outside the stack, `--restart-condition any --restart-delay 5s`, exits 1: 0/1 with a **new task and a new container** every five seconds |

The pair is deliberate: those are the two distinct shapes of "will not stay up". Docker restarts a
container in place and its ID never changes; Swarm cannot restart a task at all, so every attempt
is a fresh container and the old one is reaped once the task history limit is reached.

`lab-churn` needs a swarm manager only for `rhlab-crashloop-svc`; on an engine without one it
deploys the standalone half and says which part it skipped. `lab-down` removes both with everything
else — there is no `lab-churn-down`, because `down` has always meant every object carrying this
lab's ID.

## Checking Runhold against the lab

1. `make lab-up`, then `make lab-status`: `rhlab_rollback` is `rollback_completed`,
   `rhlab_update-paused` is `paused`, `rhlab-oom` shows `OOMKilled=true`, `rhlab_pending` is
   pending, and the jobs are complete or failed.
2. `make lab-run` and open <http://localhost:8080>: Swarm, Compose and standalone grouping; the
   unmanaged flag only on the `*-unmanaged` fixtures; a terminal in `bash` and `sh`, and in the
   distroless containers "No shell could be attached" with a custom-command fallback; no logs for
   `rhlab-logs-none`; the release check flagging `3.18.0`; `rhlab-logs-chatty` and
   `rhlab_logs-levels` showing their log lines in colour, with no escape codes.
3. `make lab-bump`, then trigger an image check: the standalone, Compose and Swarm stale fixtures
   show an update. A Compose refresh on `rhlab-jobs/stale` succeeds.
4. A minute after `lab-up` returns, `docker events` reports no container `create`, `start`, `die` or
   `destroy` — only health-check `exec_*`. Anything else means a fixture is cycling that should have
   settled.
5. `make lab-churn`, and the same command reports a steady stream again: `rhlab-restarting`
   restarting in place, `rhlab-crashloop-svc` replacing its task every five seconds. That is what
   the console should be watched against for live-update behaviour.
6. `make lab-down` exits 0 and leaves no object labeled `runhold.lab.id`.
