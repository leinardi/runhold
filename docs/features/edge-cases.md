# Edge Cases

[Feature index](README.md) / Edge Cases

## 15. Edge Cases and Heads-Up List

### 15.1 Swarm Resolved Image Strings

Swarm may show an image as `repo:tag@sha256:digest` even when the user originally declared only
`repo:tag`.

This makes it difficult to know whether the user intentionally digest-pinned the image.

Recommendation:

- Use robust image parsing.
- Preserve same-reference refresh semantics.
- Support explicit labels for policy.
- Show whether the policy was inferred or explicit.

### 15.2 Swarm Jobs

Swarm has replicated-job and global-job modes in newer Docker versions.

Jobs are not long-running services and should be treated differently.

Recommendation:

- Detect job mode.
- Avoid automatic restart/update behavior unless explicitly enabled.
- Show job history clearly.

### 15.3 Failed Updates and Rollbacks

Runhold should explicitly surface:

- Updating.
- Paused update.
- Completed update.
- Rollback started.
- Rollback completed.
- Rollback paused.
- Failed tasks.

This is one of the key gaps in many generic Docker UIs.

### 15.4 Logging Driver Limitations

If Docker is configured with a logging driver that does not support reading logs through the Docker
API, Runhold may not be able to show full logs.

Recommendation:

- Detect and report unsupported drivers where possible.
- Show clear errors instead of empty logs.

### 15.5 Distroless Images and Terminal Access

Many hardened/distroless images have no shell.

Recommendation:

- Try configured shell candidates.
- Allow custom command.
- Show helpful error if no shell exists.
- Do not treat this as a Runhold failure.

### 15.6 Registry Rate Limits

Registry checks can hit rate limits.

Recommendation:

- Cache results.
- Avoid overly frequent checks.
- Support credentials.
- Back off on failures.
- Batch checks by registry.

Implemented (v0.7): the controller's `image/registry/throttle.rs` records a backoff on every `429`,
honoring `Retry-After` in either form and otherwise waiting 30 s doubled per consecutive `429`,
capped at 30 minutes; a host in backoff is refused before a request is made, with an error whose
`is_host_backoff()` is set and whose kind is `Kind::RateLimited`, so the failure keeps the
`rate_limited` class of §9.9. Backoff is keyed by **(host, operation class)** — `manifests` for
digest resolution, `tags` for release-detection tag listing — so a registry that rate-limits Runhold
for listing tags never refuses the digest resolution a same-reference refresh performs immediately
before applying it. Only a success on the class's own endpoint clears a backoff, and only one
recorded before that request started, so a slow request cannot erase a newer backoff; both sides are
timestamps, so the rule holds across a controller restart because the store is database-backed.
Batch-by-registry is a per-host concurrency gate of 2 shared by both classes, taken per request
rather than per operation so a long tag listing never occupies a host's capacity for the whole
listing. A backoff remains a per-image outcome and never aborts a run (§9.10.3).

### 15.7 Private Registries

Private registries may require credentials and may behave differently.

Recommendation:

- Support generic OCI registry auth.
- Store credentials securely.
- Clearly distinguish auth failure from image-not-found.

### 15.8 Compose Update Safety

Compose automated refresh is tricky because Runhold may not know the correct Compose working
directory, env files, profiles, or project options.

Decided (v0.6):

- **An explicit `compose_projects` entry in the agent's configuration is the sole identity gate for
  refresh.** It names the project, its absolute working directory, its config and env files, and its
  profiles. Compose does stamp `com.docker.compose.project.working_dir` and `.config_files` on the
  containers it creates, but those are self-asserted values from an untrusted source; the entry is
  the only authenticated statement of them, it is what grants the agent permission to read those
  paths, and it carries the env files and profiles no label records.
- **Labels corroborate, never establish.** Preflight requires the container's
  `com.docker.compose.project` and `com.docker.compose.service` to match the configured entry, and
  refuses on a mismatch. A label alone nominates nothing: anything can set one with
  `docker run --label`.
- Compose observability and manual container actions need no configuration and are unaffected.
- **Show the command, do not guess at it.** The refresh preflight displays the exact
  `docker compose … up` argv that will run, and any action that removes or recreates a container
  states that IaC — the Compose files themselves — is what recreates it.
- Without an entry, image status stays informational-only and the refresh action is shown disabled
  with its reason, rather than guessed at or hidden. See [Environments
  §3.2](environments.md#32-docker-compose).
- **A refresh never replaces the agent running it.** The agent refuses a refresh whose target
  holds its own container, or any Compose refresh while it runs in a container it could not identify
  (`self-refresh`). Update an agent deployed with Compose through its own IaC.
- **A Compose refresh cannot be pinned to a digest.** `compose pull` and `up` resolve the tag
  when they run, so the digest the controller checked is not necessarily the one that lands; the
  outcome records the digest observed afterwards. For the same reason an interrupted digest refresh
  never resumes a Compose target ([Maintenance
  §10.14](maintenance.md#1014-runholds-own-services-and-interrupted-runs)): it is left to the next
  run.

#### Known limitation: YAML anchors, aliases and merge keys

Before a configured project may be refreshed, the agent scans its own files (`compose::scan`) to
learn every local path the project depends on: the Compose files, `env_file`, `label_file`,
file-backed `configs:` and `secrets:`, and bind-mount sources. It then proves each one is readable
and, for a containerized agent, that it names the same file to the agent as to the daemon. The
Compose CLI cannot answer this question itself, so the scan exists to keep a refresh from reading
one set of files while the daemon reads another. It is fail-closed: a construct it cannot account
for refuses the whole project rather than being scanned partially, because a path it missed is
exactly the path nobody proved.

As of v0.6 the scan refuses **any** YAML anchor (`&name`), alias (`*name`) or merge key (`<<:`),
anywhere in the file, and a project that uses one is observable but not refreshable. The agent's
Compose capability reports the reason, for example `YAML anchors are not supported (&logging)`. The
refusal was the simple way to close two real gaps:

- **An alias can carry a path into a position the scanner does not inspect.** The scan walks the raw
  YAML node tree, where an alias is a reference, not a value: `x-data: &data ./data:/data` followed
  by `volumes: [*data]` puts a bind mount behind the alias.
- **An alias bounds nothing by itself.** The scan's node and depth limits are counted on the raw
  tree, and nested aliases can expand exponentially (the "billion laughs" shape). A merge key adds a
  separate ambiguity: which value wins must match what Compose decides, and the scanner refuses to
  guess, the same reason it refuses a duplicate key.

**Why this should be supported later.** Anchors on `x-` extension fields are a documented Compose
idiom ("fragments"), most often used to share a `logging`, `restart`, `environment` or `deploy`
block between services. Real-world projects use them routinely, so today the refusal quietly
excludes a meaningful share of them from digest refresh, which is the point of configuring a
`compose_projects` entry. The Runhold lab hit it on its own first Compose file and had to repeat its
logging block in every service. Nothing in the refresh's safety model requires the refusal; it is a
limitation of how the scan reads YAML, not an invariant.

**How support can keep the scan fail-closed** (direction, not a committed design):

1. **Resolve, then inspect.** Build an expanded tree first, replacing every alias with a copy of its
   anchored node and applying `<<:` with YAML merge-key semantics (keys written in the mapping win,
   and among several merge sources the earlier one wins). The existing checks then run unchanged on
   the expanded tree, so a path behind an alias lands in a position they already read.
2. **Bound the expansion, not the source.** Count nodes while expanding and refuse the moment the
   existing per-file or aggregate node limit is exceeded; that bounds alias amplification. Alias
   cycles stay refused.
3. **Prove the reading matches Compose's.** Extend the pinned-plugin integration tests
   (`testenv/tests/integration/compose_cli.rs`) with anchored and merged fixtures, and compare the
   paths and images the scan derives against what the pinned `docker compose config` renders. Merge
   semantics are where a hand-written resolver could diverge from compose-go, so this comparison is
   the gate, not a nicety.
4. **Keep refusing what is not proven.** Compose-specific tags such as `!reset` and `!override`
   change merge results and need the same proof before they are accepted.

Separately, and cheaper: the refresh preflight collapses every scan refusal into the generic "the
project's files are a shape this refresh cannot account for". Surfacing the specific scan reason
there, as the capability report already does, would tell an operator which construct to change.

The agent reads a Compose file with its own YAML parser (difference 19). The file must be UTF-8
and hold one YAML document: a UTF-16 file is refused with a hint to save it as UTF-8; a U+2028 or
U+2029 anywhere, which Compose reads as a line break and the agent's parser as text, refuses it (a
NEL is read as a line break, as Compose reads it); and a second document, valid or not, refuses it
with the line it starts on and a hint to split it into its own `-f` file. Two malformed shapes are
refused too: a tag URI holding `]` or `:`, and content on the same line after a flow-mapping root
(`{}services:`). Shapes only libyaml refuses, such as a `%YAML` but 1.1 or a `:` with no key, are
left to Compose, which refuses them, or reads them as the agent does. A YAML refusal gives the
parser's message and line:column. A comment glued to a quoted value (`image: 'nginx:1.29'#pin`)
is read as a comment, as Compose reads it.

The Compose plugin's `version --short` answer must be UTF-8: one that is not is refused as
`` `<plugin> version --short` answered "<text>", which is not UTF-8 ``, and so is a plugin found
through an agent `PATH` entry that is not UTF-8 (difference 18).

### 15.9 Prune vs Active Updates

Prune and image refresh can overlap badly.

Recommendation:

- Do not prune while digest refresh is running.
- Do not prune during active service updates by default.
- Add optional force mode only later.

### 15.10 Volume Safety

Volumes may be unused from Docker's perspective but still important.

Recommendation:

- Disable scheduled volume prune by default.
- Require explicit acknowledgement to enable.
- Prefer manual named-volume deletion with confirmation.

### 15.11 Swarm Reconciliation

Directly stopping/removing containers that belong to Swarm services may cause Swarm to recreate
them.

Recommendation:

- Detect Swarm-managed containers.
- Warn users.
- Prefer service-level restart/remove actions.

### 15.12 Agent Offline

If an agent is offline, the controller may still know Swarm service state but cannot access
node-local logs, terminal, images, or prune.

Recommendation:

- Show degraded state clearly.
- Avoid pretending actions succeeded when agent is unreachable.

### 15.13 Clock and Timezone

Schedulers and logs need consistent time handling.

Recommendation:

- Store timestamps in UTC.
- Display in configured/user timezone.
- Support timezone-aware cron schedules.

### 15.14 Shells That Reprint Their Prompt on Resize

BusyBox ash (busybox, alpine and similar images) prints a fresh prompt on a new line every time the
terminal size changes. Plain `docker exec -it` shows the same thing; it is the shell's reaction to
the resize signal, not something Runhold writes.

Recommendation:

- Still pass every settled size to the process: full-screen programs (`top`, `vi`) need it, and
  withholding it trades a cosmetic line for a real rendering bug.
- Never filter the prompt out of the output: Runhold cannot tell it apart from real output.
- Report a resize once the window settles, not on every step of a drag, so one drag costs at most
  one line.
- A re-attach sends a deliberate resize pair to make full-screen programs redraw, which costs two
  prompt lines on these shells. Accepted; skipping the pair would need tracking whether a
  full-screen program is running.

### 15.15 Services With Legacy Top-Level Networks

Before API 1.44 a service could attach networks through the top-level `Spec.Networks` field instead
of `Spec.TaskTemplate.Networks`. A daemon older than Docker 29 still stores and reports such a
service that way. A restart or a digest refresh is a service update that sends the inspected spec
back, and a Docker SDK that no longer decodes the deprecated field would send it back without those
networks — detaching the service from them, which is a change to declared intent.

Behavior:

- The agent reads the daemon's own inspect bytes and, when the top-level `Networks` list is
  non-empty, refuses the restart or refresh with `service_update_unsupported` before any update is
  sent. The API answers 409 with that code; the audit event carries it; a scheduled refresh records
  the target as failed with the refusal message and goes on with the other targets.
- The message names the remedy and never the networks.
- Docker 29 folds legacy networks into `TaskTemplate.Networks` itself, so on a Docker 29 daemon the
  guard never trips.
- The service stays visible as a consumer of those networks, so their removal preflight still
  blocks.

Repair: redeploy the service from its definition (`docker stack deploy`, or the tool that owns it).
Current tooling writes the networks under the task template, after which restart and refresh work.

### 15.16 Engine API Floor

Runhold requires Docker Engine 19.03 or newer (Engine API 1.40), and is tested on 27.x through 29.x.
The Docker SDK it is built on speaks API 1.40 to 1.56 and negotiates the highest version the
daemon and the SDK share.

Behavior:

- An engine older than 19.03 fails negotiation: the SDK refuses a daemon that offers less than API
  1.40, and every call against it fails, either with that refusal or with the daemon rejecting a
  version it does not know.
- `DOCKER_API_VERSION` turns negotiation off and pins the version. The agent validates it against
  the same range when it starts: a value below 1.40 or above 1.56 is refused with an error naming
  the range, rather than sending requests the SDK does not speak. Unset it to negotiate.
- On Docker 29 the negotiated version is 1.52 or newer, where a service's `SwapBytes` and
  `MemorySwappiness` are part of its spec. A restart or a digest refresh sends them back as
  declared. An agent pinned below 1.52 cannot: the daemon clears both fields on any update sent at
  an older version, so pinning `DOCKER_API_VERSION` that low against Docker 29 would drop a
  service's swap settings on every restart.
- Every request to the engine, the service list included, goes out the same way: the version is
  negotiated with the engine's ping, and the engine is dialled directly, since `HTTP_PROXY`,
  `HTTPS_PROXY` and `NO_PROXY` are not read (difference 15). An engine reachable only through such
  a proxy is unavailable to the agent.
- A `DOCKER_HOST` with a path (`tcp://host:2375/prefix`) is refused when the agent starts, with an
  error naming the variable (difference 16).
- With `DOCKER_TLS_VERIFY` the agent verifies the engine's certificate against the `ca.pem` in
  `DOCKER_CERT_PATH` alone. The system's CAs are not trusted, so an engine whose certificate comes
  from one of them needs that CA in `ca.pem` (difference 57).

### 15.17 Engines That Cannot Confirm Per-Container Accounting

CPU and memory come from the Engine stats API, which reads the container's cgroup. A rootless
engine without systemd reports `Cgroup Driver: none` and the warning "Running in rootless-mode
without cgroups". Whether its containers still get a cgroup of their own depends on whether the
user's cgroup is writable, and the Engine API does not say which. Measured on Docker 29.9.2:

- A rootless engine on the host, started with the `cgroupfs` driver, reports `none`, yet each
  container gets its own cgroup and the stats API returns per-container figures.
- A rootless engine in a container (`docker:dind-rootless`) reports `none`, and its containers
  have no cgroup of their own. The stats API returns the whole engine's usage for every container
  without an error: two idle containers each read about 97 MiB, and when one of them allocated
  200 MB and kept a core busy, both read about 303 MiB and 100 % CPU.

So `none` cannot be told apart from either case, and the figures are shown with a warning rather
than hidden:

- The agent reads `docker info` once per stats batch, then samples as usual. Accounting counts as
  confirmed only when the call succeeds and `CgroupDriver` is `cgroupfs` or `systemd`. Otherwise
  every reading in the batch carries a cause: `cgroup_driver_none`, `cgroup_driver_unknown` (any
  other value, empty included) or `engine_info_failed`. A reading from an agent that predates the
  check carries `agent_unchecked`: no answer is never read as confirmed.
- The container stats API keeps the figures and adds `accountingWarning` with that cause. Container
  Detail shows the figures with a note that they may cover the whole engine rather than this
  container, naming the cause.
- The service stats API adds `unconfirmed`, the number of sampled replicas whose reading carries a
  warning. When it is above zero, the Runtime resources section says that many of the figures may
  include engine-wide usage. Replicas on one such engine can each report the whole engine, so the
  sum can count the same usage more than once.
- Nothing is refused, logged or stored: the warning travels with the reading and lasts as long as
  the page polls.

### 15.18 Runhold Sharing Another Container's Network

Runhold finds the container it runs in from its own cgroup, and failing that from the mount table,
whose injected files (`/etc/hostname`, `/etc/hosts`, `/etc/resolv.conf`) Docker binds out of the
container's own directory. A container that shares another container's network
(`network_mode: container:<name>`, or Compose's `service:<name>`) gets that other container's
files instead. With cgroup v1, or cgroup v2 without a private cgroup namespace, the cgroup still
names the right container, and a mount table that disagrees makes the identity `undetermined`. With
cgroup v2 and a private cgroup namespace (Docker's default there) the cgroup names nothing, and the
mount table is the only evidence: the process is taken for the container whose network it shares.

Running the controller or an agent that way is not supported. Its own container would not be
recognized, so neither the order of a digest refresh nor the Compose self-exclusion
([maintenance](maintenance.md#1014-runholds-own-services-and-interrupted-runs)) would protect it.
Give each Runhold container its own network.

## Related

- [Principles](principles.md)
- [Image intelligence](images.md)
- [Maintenance](maintenance.md)
