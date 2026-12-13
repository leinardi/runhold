# Deployment Example

[Feature index](README.md) / Deployment Example

## Example Swarm Deployment Shape

This is an illustrative deployment shape for Docker Swarm. Secrets and TLS certificates must be
provisioned by IaC; this example shows the expected mounts and variables.

Every agent dials the controller (`/api/agents/connect`) and keeps that connection open; the
controller never connects to an agent, and an agent listens on no port. An agent enrolls once with
the controller's bootstrap token, then authenticates with the per-agent token it is issued, which
it keeps in its state file under `data_dir` (`/var/lib/runhold/agent` by default; see
[wire protocol § Enrollment](wire-protocol.md#enrollment)).

```yaml
services:
  runhold-controller:
    image: ghcr.io/example/runhold-controller:latest
    command: ["--config", "/config/runhold.yaml"]
    # The image runs unprivileged as UID/GID 65532 and owns /data, so a fresh volume mounted there
    # inherits that ownership. A volume left over from an earlier image, which declared no /data
    # for Docker to take ownership from, is root-owned instead — see "Volume ownership" below.
    environment:
      RUNHOLD_LOG__LEVEL: info
      # The image already sets RUNHOLD_DB__PATH to /data/runhold.db; set it here only to move the
      # database somewhere else, and mount storage at that path.
      # auth.mode is required and has no default: set it in runhold.yaml, or here as
      # RUNHOLD_AUTH__MODE. The controller refuses to start without it. auth.bootstrap_token is
      # the secret agents enroll with; keep it in runhold.yaml, which IaC provisions.
    volumes:
      - runhold-data:/data
      - ./runhold.yaml:/config/runhold.yaml:ro
    secrets:
      - runhold_audit_webhook_token    # optional: required if audit webhook is set
    networks:
      - runhold
    # The controller's shutdown takes up to 30 s; Swarm's default 10 s would kill it first. See
    # "Stopping the controller" below.
    stop_grace_period: 35s
    deploy:
      placement:
        constraints:
          - node.role == manager
    # Controller is NOT exposed publicly. Place it behind an internal reverse proxy.
    # The reverse proxy forwards X-Forwarded-User and handles TLS termination.

  runhold-agent:
    image: ghcr.io/example/runhold-agent:latest
    # The agent config holds controller.bootstrap_token, so it is a secret, not a bind mount.
    command: ["--config", "/run/secrets/runhold_agent_config"]
    environment:
      RUNHOLD_CONTROLLER__URL: http://runhold-controller:8080  # or https://, with controller.tls
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      # The agent's state, its issued token included, so a restart reconnects without enrolling
      # again. A node-local volume: each agent of the global service keeps its own.
      - runhold-agent-state:/var/lib/runhold/agent
    secrets:
      - runhold_agent_config
    networks:
      - runhold
    deploy:
      mode: global

secrets:
  runhold_audit_webhook_token:
    external: true
  runhold_agent_config:
    external: true

networks:
  runhold:
    driver: overlay
    attachable: false

volumes:
  runhold-data:
  runhold-agent-state:
```

The agent config secret needs only the bootstrap token; with an `https://` controller URL behind a
private CA, it also names that CA:

```yaml
# runhold_agent_config
controller:
  bootstrap_token: "<the controller's auth.bootstrap_token>"
  # tls:
  #   ca_file: /run/secrets/runhold_ca   # mount that secret too
```

---

### Compose Digest Refresh

Same-reference digest refresh for Compose workloads runs **on the agent**, by invoking Compose
against the operator's own project files. It is opt-in per project and needs three things the
examples above do not provide: an agent image that ships the Docker CLI and the Compose plugin, an
agent config listing the projects, and mounts that let the agent and the Docker daemon resolve those
files to the *same* files.

The default `runhold-agent` image ships neither tool on purpose — an operator who has not opted into
Compose refresh gets no new binaries in their runtime. That agent stays fully operational in every
other respect and reports Compose refresh as unavailable, giving the missing CLI as the reason. Use
`runhold-agent-compose` where refresh is wanted.

```yaml
services:
  runhold-agent:
    image: ghcr.io/example/runhold-agent-compose:latest
    # This agent.yaml also carries controller.bootstrap_token: keep it readable by root only.
    command: ["--config", "/etc/runhold/agent.yaml"]
    environment:
      RUNHOLD_CONTROLLER__URL: http://runhold-controller:8080
      # Explicit, not inherited: the runtime image is distroless and may define no $HOME, which is
      # where the Docker CLI would otherwise look for its config.
      DOCKER_CONFIG: /etc/runhold/docker-config
    volumes:
      - /var/run/docker.sock:/var/run/docker.sock
      - /etc/runhold/agent.yaml:/etc/runhold/agent.yaml:ro
      # The project, at the same path on both sides. See "Host and container paths must match".
      - /srv/compose/media:/srv/compose/media:ro
      # Registry credentials, needed only for images that cannot be resolved anonymously.
      - /etc/runhold/docker-config:/etc/runhold/docker-config:ro
      - runhold-agent-state:/var/lib/runhold/agent
    networks:
      - runhold
    deploy:
      mode: global
```

The agent config names the projects this agent may refresh:

```yaml
# /etc/runhold/agent.yaml
compose_projects:
  media:                                  # operator-chosen key; only the fields below are read
    project_name: media                   # must equal the project's com.docker.compose.project label
    working_dir: /srv/compose/media       # absolute
    config_files:                         # relative to working_dir, in Compose's own order
      - compose.yaml
      - compose.prod.yaml
    env_files:                            # optional; contents are never read by Runhold
      - .env
    profiles: []                          # optional; must match how the project is normally started
```

An entry here is the **authority** on whether a project may be refreshed. Container labels
corroborate identity during preflight but never establish it: anything can set a label, so a Compose
workload with no entry is observed and never refreshed.

#### Host and container paths must match

Compose resolves bind sources itself and hands the resulting paths to the daemon, which resolves
them on the **host**. A containerized agent resolves the same paths inside its own mount namespace.
So a relocating mount — `/srv/compose/media` on the host mounted at `/app/media` in the agent —
leaves both sides saying the same path and meaning different files.

The agent refuses rather than assuming: for every path a project depends on, it requires a bind
mount whose source and destination are identical and which contains that path, and it reports the
project ineligible with that reason otherwise. `working_dir` being covered is not enough — an env
file that resolves outside it needs its own identical-path mount. An agent that cannot read its own
`/proc/self` (or, on Linux, finds it missing) cannot tell whether it runs in a container, and is
refused Compose refresh rather than assumed native.

This applies to the project's files only. `DOCKER_CONFIG` is read by the agent and by the process it
starts, both inside the same namespace, so it needs no matching host path.

Read-only mounts are correct: Runhold never writes to a project's files. Refresh runs `up` for one
service with `--pull always` and a pinned argv, and never edits a Compose file, an image tag, or an
environment value.

#### Registry credentials

An image the controller already resolved anonymously needs no credential on the agent. Anything else
needs an **inline** entry for that registry in the agent's Docker config, and a missing one disables
refresh for that workload — naming the registry — rather than for the project.

The mounted `config.json` is validated before Compose is allowed to see it, and only a top-level
`auths` map with inline-auth fields is accepted. Any other key — `credsStore`, `credHelpers`,
`cliPluginsExtraDirs`, `proxies`, or anything this build does not recognize — makes **every**
project on that agent unrefreshable, with the offending key named in the reason. Two consequences
worth planning for:

- **Credential helpers are not supported.** They are external executables, and the image has no
  shell and no package manager. A registry that needs one is reported as having no credential rather
  than being silently invoked.
- **Do not mount a developer's `~/.docker/config.json`.** A CLI that has ever run `docker login` on
  a desktop writes `credsStore`, which is refused. Provision a dedicated file containing only
  `auths`, from IaC, the way any other credential is provisioned.

Credentials are never logged, never persisted, and never copied to a second file — the mounted
directory is used where it is. The agent advertises only the set of registry hosts it holds a
credential for; no usernames and no secret material cross the wire.

#### The Docker endpoint

A refresh runs a child process, and that process is pinned to the **same daemon the agent itself is
connected to**: `DOCKER_HOST` is set explicitly on the child from the endpoint the agent's own
Docker client resolved. Dropping it would leave the child on the default socket while the agent
talks to another one — mutating a different engine than the one Runhold inspected — and comparing
daemon identities afterwards is not possible through the allowlisted Compose subcommands, none of
which reports one.

**Only a `unix://` endpoint is supported.** An agent reaching its daemon over TCP, TLS, or a Docker
context reports **every** configured project as refresh-ineligible with that reason — in its
capability report, so the console shows the action as unavailable rather than offering one that
fails after it is dispatched. Reconstructing a remote endpoint and its material for a child process
is later work.

The rest of the child's environment is **constructed, not inherited**. `COMPOSE_FILE` and
`COMPOSE_PROFILES` in the agent's own environment would silently redirect the operation to another
project or another set of services, and `DOCKER_CONTEXT` would send it to another daemon; none of
them reaches the child. `PATH` is fixed, and `DOCKER_CONFIG` is passed through as configured.

#### What a refresh does about time

| Bound | Value |
| --- | --- |
| `compose up` budget | 10 min — a cold pull of a large image over a slow link is minutes, and killing work that was going to succeed is the expensive mistake here |
| SIGTERM → SIGKILL grace | 10 s |
| Reap wait after SIGKILL | 5 s |
| Post-kill quiescence window | 60 s, judged over 3 consecutive 5 s samples |

The whole process **group** is signalled, not just the plugin process: Compose does its work through
descendants, and signalling the parent alone can leave a `compose up` still pulling and recreating.

A forced termination always reports **unknown**, never "failed". Killing the client does not stop
the daemon — a pull already in flight and a create already queued carry on — and a container sample
that looks stable only shows that nothing has changed *yet*. The quiescence window therefore bounds
how long the agent waits and nothing more; it never upgrades a forced kill into a known outcome. An
unknown outcome quarantines that workload until an operator acknowledges it, because retrying into
an operation that may still be running is how one ambiguous timeout becomes two concurrent
mutations.

Compose's own error text is never logged, sanitized or otherwise: it is arbitrary and can quote the
very values that must not escape — an interpolated environment value, a registry URL with embedded
credentials. It is read once in memory, reduced to a fixed classification (`registry-auth`,
`image-not-found`, `registry-unreachable`, `service-not-found`, `daemon-unreachable`, `timeout`,
`unclassified`), and dropped. The classification and the exit code are what an operator sees.

#### Config changes require a restart

`compose_projects` is read once, at startup. Editing it has no effect until the agent process
restarts, and the agent honestly reports on the configuration it is actually running with rather
than on a file it has not read. What *is* re-evaluated on every heartbeat is runtime capability
against that configuration: whether the CLI is still there, whether the files are still readable,
whether the mounts prove path identity. The agent's own mounts are read once per process, the first
time it establishes its environment completely: a container's mounts are fixed when it is created,
so changing them already forces a recreate, which starts a new agent process.

#### Native (non-containerized) agents

An agent running as a host binary has nothing to prove about paths: it and the daemon share one
filesystem view, so the path-identity check passes trivially and no mounts are involved. A Compose
plugin installed or replaced on the host is noticed on the next heartbeat. Two things still apply:

- Compose must be installed somewhere the agent resolves **itself**: the pinned plugin path the
  container image uses (`/usr/local/lib/docker/cli-plugins/docker-compose`), one of the standard
  system plugin directories, or `docker-compose` on `PATH`. It is never resolved through
  `docker compose`, because plugin resolution consults `$DOCKER_CONFIG/cli-plugins` and honors
  `cliPluginsExtraDirs` from the config file there — which would let that file choose the binary
  this agent runs as root with the Docker socket. A user-local install under `~/.docker/cli-plugins`
  is in that same operator-config territory and is not searched: install it system-wide.
- `DOCKER_CONFIG` should still be set explicitly in the service unit, for the same reason as above
  and so the agent and the operator agree on which credentials are in play.

---

## Stopping the Controller

The controller's graceful shutdown takes up to 30 s: it closes terminals, stops the scheduler,
waits for in-flight actions and maintenance runs, and settles what it can before disconnecting the
agents. Swarm and Compose kill a container 10 s after asking it to stop unless
`stop_grace_period` says otherwise, so set it above 30 s (`35s` above). Killed early, the controller
leaves in-flight actions to the startup sweep, which settles them as indeterminate and quarantines
their targets.

This matters most when a digest refresh updates Runhold itself: the controller's own service is
refreshed last, and the old controller is stopped while the run is still finishing ([Maintenance
§10.14](maintenance.md#1014-runholds-own-services-and-interrupted-runs)).

## Default Ports

| Service | Port | Purpose |
| --- | --- | --- |
| controller | 8080 | HTTP (reverse-proxy only; do not expose to WAN) |

The agent listens on no port: it dials the controller.

## Heads-up

- The agent has Docker socket access and is highly privileged.
- The controller port must not be exposed to the WAN. Use an internal reverse proxy.
- Agents authenticate with the bootstrap token once and their issued token afterwards; an admin
  revokes one with `POST /api/agents/{agentId}/revoke`. See [Security
  model](security.md#54-agent-authentication).
- The controller image runs unprivileged: UID/GID `65532`, with `/data` owned by that user, declared
  as a `VOLUME`, and `RUNHOLD_DB__PATH` set to `/data/runhold.db` inside the image. Mounting a
  volume at `/data` is all a deployment has to do; setting `RUNHOLD_DB__PATH` is only for moving the
  database elsewhere, and whatever path it names must be a directory that user can write to — the
  controller creates its database, never the directories above it.
- Secrets blocks are shown as `external: true` — create them with `docker secret create` from IaC.
- The controller must run on a Swarm manager node for cluster-level operations (service updates,
  `node ls`). The `deploy.placement.constraints` shown above enforces this. See [Swarm operation
  dispatch](architecture.md#48-swarm-operation-dispatch).
- Compose refresh needs the `runhold-agent-compose` image, project mounts at identical host and
  container paths, and an agent restart after any `compose_projects` change. See [Compose digest
  refresh](#compose-digest-refresh).

## Volume Ownership

The controller runs as UID/GID `65532` and cannot chown anything: its image has no shell, and an
unprivileged process could not do it anyway. Docker initializes a **fresh** named volume from the
image's own `/data`, so a new deployment gets the right ownership for free.

An **existing** volume does not: earlier images declared no `/data` of their own, so Docker created
that mount point as `0:0` and the volume it initialized from it is root-owned. The upgraded
container fails to start with `unable to open database file`. Fix it once, from the host, before
starting the new version:

```bash
docker run --rm -v runhold-data:/data alpine chown -R 65532:65532 /data
```

A bind mount is the operator's own directory and is never touched by Docker, so it has to be owned
or made writable the same way:

```bash
sudo chown -R 65532:65532 /srv/runhold/data
```

Kubernetes deployments express the same thing as `securityContext.fsGroup: 65532`, which makes the
kubelet apply the group to the mounted volume; `runAsNonRoot: true` then holds, because the image's
`USER` is numeric.

## Rolling Back an Upgrade

Database migrations are forward-only. A controller refuses at startup a database on which a newer
release applied a migration it does not have, even when the change was only a new nullable column,
so going back to an older image alone does not bring the controller back. Before upgrading, stop
the controller and copy its database: the file `RUNHOLD_DB__PATH` names, `/data/runhold.db`
unless it was moved, together with its `-wal` and `-shm` files.

Rolling back starts the older image on that copy, and the copy knows nothing that happened after
it: revocations, enrollments, quarantines and actions still unsettled are all missing, along with
the audit events and run history, which are lost. So:

1. **Stop the newer controller first**, so nothing more is dispatched, and note the time the copy
   was taken, in UTC.
2. **Read what changed since the copy from the newer, stopped database** (`sqlite3 -readonly` on
   its file, with `<copy>` the copy's time as `YYYY-MM-DDTHH:MM:SSZ`):

   ```sql
   -- every target an action was sent to, settled or not, and every quarantine
   SELECT target_type, target_id, action FROM audit_events WHERE started_at >= '<copy>';
   SELECT target_type, target_id, action FROM action_intents;
   SELECT target_type, target_id, reason FROM action_quarantines;
   -- agents revoked since the copy, re-enrolled since or not, and agents enrolled since it that
   -- are still active
   SELECT target_id, target_name FROM audit_events
     WHERE action = 'agent.revoke' AND started_at >= '<copy>';
   SELECT agent_id, hostname FROM agents WHERE enrolled_at >= '<copy>' AND revoked_at IS NULL;
   ```

3. **Keep agents away from the restored controller.** Stop every agent, and keep the controller
   reachable only from your browser (no published port or network the agents can reach) until the
   revocations are back: the copy still accepts a revoked agent's token.
4. **Disable maintenance in the older controller's configuration**, so no scheduled run starts
   before the checks:

   ```yaml
   maintenance:
     digest_refresh:
       enabled: false
     prune:
       enabled: false
   ```

5. **Start the older image on the copy, and revoke again** every agent revoked since the copy that
   the copy knows. One enrolled and revoked after it has no row there and nothing to revoke: leave
   its host without an agent.
6. **Re-enroll only the agents still active in the newer database that the copy does not accept:**
   those enrolled since the copy, and those revoked again in step 5 that were re-enrolled since it.
   An agent keeps retrying with a token the copy refuses instead of enrolling again: remove its
   stored state and give it the bootstrap token, as for a new agent.
7. **Check every target from step 2 in Docker** and settle it by hand: the copy holds neither its
   quarantine nor the action that caused it, so the older controller would act on it again.
8. **Then open the controller to the agents, start them, and restore the maintenance keys.**

## Upgrading from a Go release

The controller and agent of this release replace the Go binaries with no compatibility path: the
database, the agent credentials and the wire protocol start over, and some configuration that a Go
release accepted is now refused. Plan the upgrade as a fresh install of the same deployment shape.
The numbers below are the rows of the port record's
[differences table](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/rust.md#intended-differences-from-go).

1. **Start the controller on a fresh `/data` volume.** A database migrated by a Go release holds
   goose's `goose_db_version` table and is refused at startup (difference 11):

   ```text
   migrate database: it was migrated by the Go controller (goose_db_version); the Rust controller does not read it: start on a fresh volume
   ```

   Nothing reads the old volume any more; keep it only as a copy of the Go audit log. A fresh named
   volume takes its ownership from the image (see [Volume ownership](#volume-ownership)).
2. **Re-enroll every agent with a new bootstrap token.** The wire protocol is reset to version 1
   (difference 9): an agent of a Go release speaks version 5 and is refused, so every agent runs
   the same release as the controller. Agent tokens are stored as SHA-256 digests (difference 10),
   and the fresh database knows no agent, so no stored token verifies. For each agent:
   1. set a new `auth.bootstrap_token` on the controller (once, for all agents);
   2. remove the agent's stored state, `agent-state.json` in its `data_dir`
      (`/var/lib/runhold/agent` by default), or the volume mounted there;
   3. give the agent the new token as `controller.bootstrap_token` (or
      `RUNHOLD_CONTROLLER__BOOTSTRAP_TOKEN`) and start it: it enrolls and connects.

   An agent that keeps its old stored token is refused with `401` and backs off; it does not
   enroll by itself.
3. **Update the configuration.** Both binaries check their configuration more strictly, and a
   deployment that a Go release started can stop at startup. Change:

| # | Change |
| --- | --- |
| [1](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/rust.md#intended-differences-from-go) | `log.format: plain`, the Go default, is refused: use `text` (the new default) or `json`. A log pipeline that parsed `plain` lines reads `text` or `json` instead, and matches fields by key, not position. |
| [2](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/rust.md#intended-differences-from-go) | Flags are `--` long flags only: `-config` becomes `--config` in `command:` lines, unit files and scripts. A single-dash long form exits with status 2. |
| [3](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/rust.md#intended-differences-from-go) | Durations follow jiff's friendly format with the day unit: a repeated or out-of-order unit (`1h1d`), a fraction before the last unit (`1.5h30m`) and more than nine fraction digits are refused. |
| [4](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/rust.md#intended-differences-from-go) | Cron schedules take the standard 5 fields and the `@` aliases only: `@every`, `CRON_TZ=` and `TZ=` are refused. Set the zone in `maintenance.timezone`. |
| [5](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/rust.md#intended-differences-from-go) | Every config problem is reported at once, with its config path and source, in new wording: update any tooling that matched the Go error texts. |
| [6](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/rust.md#intended-differences-from-go) | `/metrics` is OpenMetrics, without the `go_*` and `promhttp_metric_handler_*` families: move dashboards and alerts that read them to the `process_*` families. |
| [7](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/rust.md#intended-differences-from-go) | A request head over 16 KiB or with more than 100 headers is answered `431`, and an idle keep-alive connection is closed after 5 s: check what a proxy in front of the controller sends. |
| [8](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/rust.md#intended-differences-from-go) | `RUNHOLD_PPROF_ADDR` is an unknown variable and stops startup: remove it. |
| [13](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/rust.md#intended-differences-from-go) | Unknown YAML keys and unknown `RUNHOLD_*` variables stop startup: remove stale keys, such as `server.public_url`, `server.timezone` or `auth.local_admin.enabled`, and fix misspelled variables, such as the agent's `RUNHOLD_CONTROLLER_URL` (`RUNHOLD_CONTROLLER__URL`) or an indexed `RUNHOLD_REGISTRIES__0__HOST`. |
| [14](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/rust.md#intended-differences-from-go) | YAML scalars are typed as written: unquote a quoted number or boolean (`max_sessions: "32"`), give a duration its unit (`30s`, not `30000000000`), quote a label value such as `"true"`, and write environment integers in decimal with no leading zero. |
| [15](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/rust.md#intended-differences-from-go) | The agent dials a `tcp://` `DOCKER_HOST` directly and reads no `*_PROXY` variable for it: an engine reachable only through such a proxy is unavailable. |
| [16](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/rust.md#intended-differences-from-go) | A `DOCKER_HOST` with a path (`tcp://host:2375/prefix`) stops the agent at start. |
| [17](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/rust.md#intended-differences-from-go) | An enrollment answered with a redirect is refused: point `controller.url` at the controller itself. |
| [21](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/rust.md#intended-differences-from-go) | A reverse-proxy user header that is not UTF-8 authenticates nobody. |
| [35](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/rust.md#intended-differences-from-go) | The email channel requires STARTTLS: a relay that does not offer it is refused unless `notifications.channels.email.allow_plaintext: true` opts in, for a trusted network. |
| [37](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/rust.md#intended-differences-from-go) | `--version` prints `controller <version>` or `agent <version>`; `-version` is refused. Use it to check that every node runs the controller's release. |
| [39](https://github.com/leinardi/runhold/blob/main/docs/features/technical-stack/rust.md#intended-differences-from-go) | Two `auth.api_tokens` entries with one `name`, or one token file under two roles (a symlink or a hard link included), stop the controller: give each entry its own name and file. |

## Related

- [Architecture](architecture.md)
- [Security model](security.md)
- [Configuration](configuration.md)
