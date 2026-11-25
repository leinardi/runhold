# Configuration

[Feature index](README.md) / Configuration

## 13. Configuration

### 13.1 Config File First

Runhold should be configurable via a mounted file so IaC remains authoritative.

> **Rust implementation (from the cutover):** durations (`30s`, `10s`, `168h`, `1h`, `30m` and `4h`
> in the example below, and every other duration key) are read in config-layer's duration syntax,
> jiff's friendly format, rather than with Go's loader, which expanded a day unit (`d`, 24 hours)
> and then called `time.ParseDuration`; config-layer keeps the day unit. The example's durations
> stay valid, and so does a bare `0` where this page gives it a meaning (a disabled bound or
> sampler), which jiff's friendly format alone refuses (requirements in the [port
> record](../rust-port.md#findings-during-the-port)); any other spelling only Go accepted is a
> config problem naming its key (difference 3). A leading day part reads as in Go, a fraction
> included (`1.5d12h`), and jiff's grammar decides the rest. For example, a unit that repeats or
> comes after a smaller one (`1d1d`, `1h1d`; Go read 48h and 25h), a fraction on a unit that is
> not the last (`1.5h30m`; Go read 2h) and more than nine fraction digits (Go cut them) are
> refused. After the day part, spaces and commas between parts (`7d 12h`, `1h, 30m`), a comma as
> the decimal point (`1,5h`), unit words (`2 hours`) and `ago` (`2h ago`, a negative duration that
> the key's own bound then refuses), all of which Go refused, are accepted.
>
> **Rust implementation (from the cutover):** YAML scalars are typed as written. Kept from Go's
> loader: a scalar where a list is expected is a one-element list (`nodes: all`, a single
> `trusted_proxies` entry), an integer where text is expected is its decimal text, and a duration,
> which is text, may be a bare `0` or use the day unit (`d`, 24 hours). Refused as config problems
> naming their key, where Go converted them silently: a quoted number or boolean (`max_sessions:
> "32"`, `enabled: "true"`), an integer duration (Go read it as nanoseconds), a boolean or a
> fraction where text is expected (Go wrote `true` as `"1"`, so quote a label value such as
> `"true"`), a number where a boolean is expected or a boolean where a number is expected, an empty
> string where either is expected, and a fraction where an integer is expected (Go truncated it).
> Environment variables, which are always text, are read into their key's type; a boolean takes
> Go's `strconv.ParseBool` spellings (`1`, `t`, `T`, `TRUE`, `true`, `True` and their false forms),
> and an integer is decimal with no leading zero (`0x10`, `010`, `00` and `1_000`, which Go read in
> base 0, are refused). In YAML only `true`, `True`, `TRUE` and their false forms are booleans, as
> in Go. Also refused: a whole float where text is expected (`8.0`; Go wrote `8`), an integer beyond
> the 64-bit range where text is expected (Go wrote the digits of its rounded float value), a
> secret file (`*_file`) that is not UTF-8 (Go kept the bytes), a mapping key that is not text
> (`true:`, `010:`, `null:`; Go took it as text), an alias key that repeats a key (Go let the
> last win), and a file holding a second YAML document (Go read the first and ignored the rest).
> Read differently: `1__0` and `1_0.5` are text (Go read numbers), `!!bool` on another
> case of `true` or `false` (`!!bool tRuE`) is text (Go refused it), and a scalar with a custom tag
> (`!x TRUE`) keeps its typed value (Go read text). A table generated from the Go loader pins every
> case (difference 14).

Example:

```yaml
server:
  public_url: "https://runhold.example.internal"
  timezone: Europe/Berlin
  trusted_proxies: ["10.0.9.2/32"]   # the reverse proxy in front of the controller; see 13.1.2

auth:
  mode: reverse_proxy
  reverse_proxy:
    trusted_header_user: X-Forwarded-User

agents:
  ping_interval: 30s     # controller-side liveness probe; see 13.6
  ping_timeout: 10s

# This is the canonical maintenance config schema. The maintenance.jobs[] array is the
# internal normalized form that Runhold builds from these keys at startup — do not
# author it directly in config files.
maintenance:
  digest_refresh:
    enabled: true
    schedule: "0 4 * * *"
  prune:
    enabled: true
    schedule: "30 4 * * 0"
    policy:
      until: 168h
      volumes: false
      all_images: false

metrics:
  prometheus:
    enabled: false       # default; the endpoint is unauthenticated, so enabling it is explicit
    path: /metrics

audit:
  sinks: []

# Retention windows for controller-side history tables, each with its own background prune
# sweep. events covers persisted Docker daemon events (the timeline's docker lane);
# service_update_history covers persisted Swarm rollout-state transitions (the timeline's swarm
# lane only — the forensics panel renders from the current ServiceForensics shape, not this
# history table); tasks covers terminal (complete/failed/shutdown/rejected/orphaned) task rows.
# All three reject a non-positive retention as invalid config rather than treating it as "keep
# forever".
events:
  retention: 168h
  prune_interval: 1h

tasks:
  retention: 168h
  prune_interval: 1h

service_update_history:
  retention: 168h
  prune_interval: 1h

notifications:
  routes: []
  channels:
    email:
      enabled: false
      # smtp_host: smtp.example.com
      # smtp_port: 587
      # from: runhold@example.com
      # to: [admin@example.com]
      # password_file: /run/secrets/runhold_smtp_password
      # allow_plaintext: false  # Rust controller only: send to a relay that offers no STARTTLS
    webhook:
      enabled: false
      # url: https://example.local/hooks/runhold
      # token_file: /run/secrets/runhold_webhook_token
    gotify:
      enabled: false
      # url: https://gotify.example.local
      # token_file: /run/secrets/runhold_gotify_token
    apprise:
      enabled: false
      # url: https://apprise.example.local

terminal:
  enabled: true
  default_shells: ["/bin/bash", "/bin/sh"]
  max_idle: 30m
  max_session_lifetime: 4h
  max_sessions: 32
  max_sessions_per_owner: 8
  max_sessions_per_agent: 8
  require_reauth: false
  record_metadata: false
```

> **Rust implementation (from the cutover):** `notifications.channels.email.allow_plaintext`
> (default `false`) is read by the Rust controller only; Go has no such key and ignores it. Off,
> an SMTP server that does not offer STARTTLS is refused; on, the channel sends to it in plain
> text, for a relay on a trusted network (difference 35, see
> [Notification Channels](notifications.md#notification-channels)).
>
> **Rust implementation (from the cutover):** the `maintenance.*.schedule` values are read as
> standard 5-field cron with the `@` aliases; `@every` and a `CRON_TZ=` or `TZ=` prefix are refused
> as config problems, since `maintenance.timezone` sets the zone. The dialect is specified in
> [Backend Design § Scheduler](technical-stack/backend.md#scheduler) (difference 4).

`terminal.enabled`, `terminal.default_shells`, `terminal.max_idle`, `terminal.max_session_lifetime`
and the three session limits are enforced. `require_reauth` and `record_metadata` remain
unenforced and are deferred to the separate v0.8 terminal security policy work (see
[Terminal — current behaviour](observability/terminal.md#current-behaviour)).

Both default to `false`, which describes the controller's actual behaviour, so a config that never
mentions them starts quietly. An operator who sets either to `true` gets a startup warning naming
it (when terminals are enabled), so a deployment cannot quietly count on a control that does not
exist yet; turning them on records the intent for when the policy work lands. Neither value
changes anything the controller does today.

Validation rules:

| Setting | Rule |
| --- | --- |
| `max_idle`, `max_session_lifetime` | must not be negative; `0` disables that bound |
| `default_shells` | when `enabled: true`, at least one entry and no blank entry |
| `max_sessions` | live sessions across the controller; must be `> 0` |
| `max_sessions_per_owner` | live sessions for one identity; must be `> 0` and `<= max_sessions` |
| `max_sessions_per_agent` | live sessions on one node; must be `> 0` and `<= max_sessions` |

`max_idle` is measured from the last input the browser sent, or from the last attach — output and
resize do not reset it, and time spent detached counts. A session counts against all three limits
while it is starting, attached, detached, or ending — a detached session still holds a PTY on its
node. Setting `max_idle` and `max_session_lifetime` both to `0` on an enabled terminal logs a
warning at startup: nothing expires a session by time, so a detached session lives until its agent
or the controller restarts, or until `max_sessions` refuses new ones. To turn terminals off, set
`terminal.enabled: false` rather than zeroing a limit.

#### Keys that are planned, not read

Three keys this document used to show in the example above do not exist in the configuration the
controller loads. Setting them changes nothing — koanf maps only the keys
`internal/config/types.go` declares, and an unknown one is dropped without a diagnostic — so they
are listed here rather than in a sample somebody would copy:

| Key | Status |
| --- | --- |
| `auth.oidc.*` | **Planned.** `auth.mode` accepts `none`, `local_admin`, `api_tokens` and `reverse_proxy`; OIDC is a future mode with no configuration surface yet. Until then, put an identity provider in front of the controller and use `reverse_proxy`. |
| `agents.mode` | **Planned.** There is one connectivity model today — the agent dials the controller — so there is nothing to choose. `agents` carries only `ping_interval` and `ping_timeout` (§13.6). |
| `agents.auth` (`mtls`) | **Deferred, not decided.** [Open items](README.md#open-items) revisits mTLS as an alternative agent authentication at v0.8 — that is when the question is reopened, not when it ships. Agents authenticate with tokens today: a bootstrap token at enrollment, then a persistent token hashed at rest. |

> **Rust implementation (from the cutover):** an unknown key is not dropped. Every YAML key and
> every `RUNHOLD_*` variable the configuration does not declare is a config problem, and startup
> fails closed, so setting a key from this table stops the controller, and so do the example's
> `server.public_url` and `server.timezone` at the top of this page, which no Go release declares
> either (finding 20 in the [port record](../rust-port.md#findings-during-the-port)). Two kinds of
> `RUNHOLD_*` variable are not config and stay allowed: one that a `*_env` key of the loaded config
> names, and a fixed list of known non-config variables (`RUNHOLD_DEBUG_ENDPOINTS`). A deployment
> carrying a stale key removes it at the cutover (difference 13).
>
> **Rust implementation (from the cutover):** every config problem is reported, not only the first,
> each with its config path and its source: a YAML problem adds the file and the line:col of its
> span; an environment problem names the variable; a `*_file` problem names the key and the file
> path, never the file's content; a missing required setting names its required config path. No
> line:col is invented where no span exists. Runhold's own rule texts, such as the validation tables
> on this page, are kept; the rest of the wording is Rust's (difference 5).

### 13.1.1 Authentication Mode (`auth.mode`)

`auth.mode` is **required** and has no default. The controller refuses to start when it is empty
or names an unknown mode — a misspelled key or a config file that was not mounted never silently
means "no authentication".

| Mode | Meaning | Required fields |
| --- | --- | --- |
| `reverse_proxy` | Trust the user header set by an upstream proxy; an authenticated user missing from `role_map` is a `viewer` | non-empty `server.trusted_proxies`; `role_map` values must be `viewer` or `admin` |
| `local_admin` | HTTP Basic against a bcrypt password file; only the password is checked, the username is ignored and the actor is always `admin` | `local_admin.password_file` |
| `api_tokens` | Bearer tokens read from files; API only, the console cannot sign in | at least one `api_tokens[]` entry with `name`, `role` (`viewer`/`admin`), `token_file` |
| `none` | Authentication disabled; every request is an anonymous admin | — (logs a startup warning; development only) |

`api_tokens` is an API-only mode for the first release. A browser has no way to present a bearer
token — the console has no token-entry screen — so in this mode the web console cannot be used;
automation and scripts can. Pick `local_admin` or `reverse_proxy` for a controller people operate
through the console. A token-entry screen is later work.

> **Rust implementation (from the cutover):** `api_tokens` refuses to start on two entries with
> one `name`, and on one token file under two roles. Validation reports each clash at the later
> entry, naming the earlier one, and compares the paths after cleaning them (`./t` and `t` are one
> file). The startup read compares the files themselves, by device and inode, so a symlink or a
> hard link to one file is refused as well, and the error names both entries, never the token.
> That read is the only one: the router compares against the bytes it read, so a token file
> replaced afterwards takes effect at the next start. One file under one role with two names, and
> one token in two files, are accepted (difference 39).

An unusable credential file is a startup error. In `local_admin` mode the controller refuses to
start when `password_file` cannot be read, is empty, or does not hold a bcrypt hash (the plaintext
password written where its hash belongs is the usual cause). In `api_tokens` mode it refuses when
any `token_file` cannot be read or is empty. The error names the key, the token and the path, never
the file's content. Validation checks only that the paths are set; the files are read once the
logger is up, before the database is opened.

> **Upgrade notice (breaking).** Earlier versions started with an unreadable, empty or plaintext
> `local_admin.password_file`, or an unreadable or empty `token_file`, and then rejected every
> request that needed it, logging only a Warn. Such a deployment ran locked; it now refuses to
> start until the file holds a bcrypt hash or a token.

A config path passed with `-config` must exist: a missing file is a startup error, not a fall-back
to defaults. Without `-config`, only defaults and environment variables apply, so
`RUNHOLD_AUTH__MODE` must be set (for example `RUNHOLD_AUTH__MODE=none` for local development).

> **Upgrade notice (breaking).** Earlier versions treated an unset `auth.mode` as unauthenticated
> admin access, and ignored a `-config` path that did not exist. Both are now startup errors.
> Existing deployments that relied on the empty mode must set `auth.mode` explicitly — a real mode
> for anything reachable by others, or `none` for a local development controller.

### 13.1.2 Trusted Proxies (`server.trusted_proxies`)

A list of CIDR networks (a bare address is refused; write `/32` or `/128`) whose peers are the
reverse proxies in front of the controller. It is a server setting, not part of
`auth.reverse_proxy`, because the question "which peer may tell me who the client is" arises in
every auth mode — the public agent-enrollment endpoint and the failed-authentication throttle
([Security §5.2](security.md#52-authentication)) need a client address to rate-limit, whichever
mode protects the console. Empty (the default) trusts no peer.

- The effective client address is the immediate peer, unless that peer is trusted. Behind a
  trusted peer, `X-Forwarded-For` is read from the right, skipping trusted proxies; the first
  untrusted hop is the client and anything to its left is ignored.
- In `reverse_proxy` auth mode the user header is accepted only from a trusted peer, and the list
  must not be empty.
- As an env var the list is comma-separated:
  `RUNHOLD_SERVER__TRUSTED_PROXIES=10.0.9.2/32,fd00::2/128`.

> **Rust implementation (from the cutover):** a user header that is not valid UTF-8 authenticates
> nobody, as an empty one does; the Go controller took its bytes as the actor. Replacing the
> invalid bytes instead would let two different names become one actor in the audit log.

Keep the networks as narrow as the proxies themselves. Anything else that can connect to the
controller from inside a trusted network can forge the headers — see
[Security §5.2](security.md#52-authentication).

### 13.2 Default Ports

| Component | Port | Protocol | Purpose |
| --- | --- | --- | --- |
| controller | 8080 | HTTP | Web UI and API (reverse-proxy only; do not expose to WAN) |
| agent | 8090 | HTTP | Internal agent API (controller→agent or agent→controller) |

Ports are configurable via the config file (`server.port`, `agent.port`).

### 13.3 Environment Variables

Use env vars for bootstrap and container deployment convenience. Every config key can be set as
`RUNHOLD_` followed by its path, with nested keys joined by a double underscore; env vars override
the config file. The config file itself is passed with the controller's `-config` flag.

> **Rust implementation (from the cutover):** the flag is `--config <path>`. Both binaries take only
> `--` long flags: a single-dash long form such as `-config` is refused with exit status 2, naming
> the `--` spelling, and `--help` prints the usage on stdout (difference 2). `--version` prints
> `controller <version>` or `agent <version>` on stdout and exits 0 without reading any
> configuration; it has no short form, and with `--help` the first one given wins
> (difference 37).

Path segments are case-insensitive, but a map key keeps the case it is written in: the actor in
`auth.reverse_proxy.role_map`, a label key under any `include_labels` or `exclude_labels`, and a
project name under the agent's `compose_projects`. `RUNHOLD_AUTH__REVERSE_PROXY__ROLE_MAP__Alice`
maps the actor `Alice`, not `alice`. A field below the key, such as a Compose project's
`project_name`, is case-insensitive again.

Examples:

```text
RUNHOLD_AUTH__MODE=local_admin
RUNHOLD_LOG__LEVEL=info
RUNHOLD_DB__PATH=/data/runhold.db
```

> **Rust implementation (from the cutover):** `log.format` takes `text`, the default, or `json`:
> tracing-setup's text lines or flat JSON, with UTC timestamps. Messages, fields and levels are
> kept, and so is `log.include_time`. Go's `plain` format, the Go default, is dropped, and
> `log.format: plain` is a config problem (difference 1). Fields are matched by key, never by
> position: their order within a line is not part of the format and may differ from Go's.
>
> **Rust implementation (from the cutover):** there is no profiling listener. Go reads
> `RUNHOLD_PPROF_ADDR` in a binary built with the `pprof` build tag; the Rust binaries have no such
> build, and the variable is an unknown `RUNHOLD_*` variable that stops startup (differences 8 and
> 13).

`db.path` defaults to the relative `runhold.db`, which resolves against the controller's working
directory — right for a local build, wrong for a container, where that directory is read-only. The
shipped controller image therefore sets `RUNHOLD_DB__PATH=/data/runhold.db` itself and owns `/data`
as the unprivileged user it runs as, so a deployment only has to mount storage there. Setting the
variable is for moving the database elsewhere, and the directory it names must already exist and be
writable by UID/GID 65532: the controller creates its database, never the directories above it. See
[Deployment example — volume ownership](deployment-example.md#volume-ownership).

> **Upgrade notice (breaking).** Docker copies ownership into a volume only when the volume is
> fresh and the image itself carries the directory. Earlier images declared no `/data`, so Docker
> created that mount point as `0:0`, and a volume left over from one is root-owned. The upgraded
> controller runs as 65532 and cannot chown, so it exits with `unable to open database file`.
> Chown such a volume once before the upgrade — the command is in
> [Deployment example — volume ownership](deployment-example.md#volume-ownership).

### 13.4 Registry Credentials (v0.2+)

Runhold resolves remote image digests via the controller. Private registries require
credentials; plaintext `password:` keys are rejected at startup. Two auth types are supported.
Cross-reference `docs/features/images.md` §Images 4.

**type: file** — read credentials from mounted secret files (recommended for Docker Swarm):

```yaml
registries:
  - host: ghcr.io
    auth:
      type: file
      username_file: /run/secrets/ghcr_username
      password_file: /run/secrets/ghcr_token
  - host: registry.example.com
    auth:
      type: file
      username_file: /run/secrets/reg_user
      password_file: /run/secrets/reg_pass
```

**type: env** — read credentials from environment variables (useful in dev / CI):

```yaml
registries:
  - host: ghcr.io
    auth:
      type: env
      username_env: GHCR_USERNAME   # name of the env var, not the value
      password_env: GHCR_TOKEN
```

Credential values are never logged, stored in audit events, or exposed via the API.

Environment override (koanf indexed paths): `RUNHOLD_REGISTRIES__0__HOST`,
`RUNHOLD_REGISTRIES__0__AUTH__PASSWORD_FILE`, etc.

### 13.5 Image Update Policy (v0.2+)

`image.update_policy` sets the controller-wide default update behaviour for resources that have
no explicit `runhold.update` label. If a label is present it always wins.

```yaml
image:
  update_policy: ""   # unspecified (SourceDefault) — equivalent to "digest-refresh"
```

| Value | Behaviour |
| --- | --- |
| `""` / omitted | Unspecified; treated as `digest-refresh` |
| `"digest-refresh"` | Auto-refresh eligible when a new digest is available |
| `"monitor-only"` | Show update state but never auto-refresh |
| `"disabled"` | Skip update checks entirely |

Environment variable override: `RUNHOLD_IMAGE__UPDATE_POLICY`.

Example — opt all services into monitor-only by default, with individual services opting in via
label:

```yaml
image:
  update_policy: monitor-only
```

Service-level override (beats the config default):

```
runhold.update=digest-refresh
```

### 13.5.1 Release Detection (v0.7+)

Release detection reports that a newer version of an image exists. It is informational only:
Runhold never changes a tag, and no release candidate can become a refresh target.

```yaml
image:
  release_check: ""               # unspecified (SourceDefault) — equivalent to "semver"
  release_check_interval: 6h      # tag-list TTL; minimum 15m
  release_tag_hard_limit: 50000   # minimum 1000
```

| Key | Default | Values |
| --- | --- | --- |
| `image.release_check` | `""` | `semver` discovers newer releases from the repository's tags; `off` skips detection; `""` / omitted is unspecified and behaves as `semver`. Digest checks are unaffected either way. Writing `semver` explicitly is not the same statement as leaving it unset: both run the same detection, but only the first makes a target's `policySource` report `config`. |
| `image.release_check_interval` | `6h` | At least `15m`. How long a repository's tag list is reused before it is fetched again — deliberately separate from the 5-minute digest cache, since a tag list is far more expensive to fetch and nothing acts on it. |
| `image.release_tag_hard_limit` | `50000` | At least `1000`. Beyond it a repository is recorded as `check-failed` ("tag list exceeds N entries"). Enforced **during** pagination: listing stops as soon as the count is exceeded, so such a repository is never silently truncated and never fully downloaded. |

Per-resource `runhold.release-check` labels always win over the config default; the resolved
precedence — label > config > built-in default — is reported as the `policySource` of the release
status. An unrecognized label value is logged once and treated as `semver`, because a typo means
the operator asked for detection and misspelled how, and answering with silence would look exactly
like a repository that has no newer releases.

A resource with `runhold.update: disabled` reports its release status as `disabled` as well
(`labels.md`: "ignore for update and image checks"). `monitor-only` is checked normally — it asks
for status without action, which is all release detection ever produces.

Environment variable overrides: `RUNHOLD_IMAGE__RELEASE_CHECK`,
`RUNHOLD_IMAGE__RELEASE_CHECK_INTERVAL`, `RUNHOLD_IMAGE__RELEASE_TAG_HARD_LIMIT` — the double
underscore separates config sections, so a single one would name a top-level key that does not
exist and would be dropped without a diagnostic.

> **Rust implementation (from the cutover):** such a variable is not dropped: it is an unknown
> `RUNHOLD_*` variable, and startup fails naming it (difference 13).

### 13.6 Agent Liveness (v0.7+)

The controller probes each connected agent session itself; the agent separately pushes a heartbeat.
The two are not redundant. A heartbeat says "here is what this agent currently sees" — Docker
health, node identity, Compose capability. The probe asks "is this socket still carrying messages",
and a half-open connection (a dropped NAT entry, a proxy that quietly stopped forwarding) answers
the first and not the second, which is why only the probe can detect one.

Controller side:

```yaml
agents:
  ping_interval: 30s   # minimum 5s
  ping_timeout: 10s    # minimum 1s, and strictly less than ping_interval
```

| Key | Default | Values |
| --- | --- | --- |
| `agents.ping_interval` | `30s` | At least `5s`. How often each connected agent session is probed. |
| `agents.ping_timeout` | `10s` | At least `1s`, and strictly below `ping_interval`. How long one probe waits for its answer before counting as missed. A timeout at or above the interval is rejected at load: a probe still awaiting its answer when the next one is sent would make "two consecutive misses" count overlapping probes rather than consecutive ones. |

Two consecutive missed probes close the session, so an unreachable agent is marked offline within
roughly `2 × (ping_interval + ping_timeout)`. Two rather than one because a single miss is routinely
just a busy agent — one processing a large inventory write is not reading its socket at that moment
— and closing on it would churn sessions on exactly the clusters where reconnects cost the most.

This applies only to agents advertising `hello.protocolVersion >= 2`, i.e. v0.7 or newer. An older
agent is never probed at all, and its half-open sockets are still detected only when the read loop
errors — a pre-v0.7 agent discards the unknown `ping` exactly as the protocol tells it to, and
closing its socket for that would put every not-yet-upgraded agent into a permanent close-and-redial
loop during a controller-first upgrade. See [Wire protocol —
Versioning](wire-protocol.md#versioning).

Agent side:

```yaml
controller:
  heartbeat_interval: 30s   # minimum 5s
```

| Key | Default | Values |
| --- | --- | --- |
| `controller.heartbeat_interval` | `30s` | At least `5s`. How often this agent pushes a heartbeat. A value below the floor is refused at load rather than clamped silently: an operator who wrote a value is owed the answer that it was not accepted. |

Environment variable overrides: `RUNHOLD_AGENTS__PING_INTERVAL`, `RUNHOLD_AGENTS__PING_TIMEOUT` on
the controller, and `RUNHOLD_CONTROLLER__HEARTBEAT_INTERVAL` on the agent.

### 13.6.1 Host Telemetry (v0.7+)

Each agent samples the disk of the host it runs on and attaches the most recent sample to its
heartbeat. The sample is what only that machine can answer: how full the filesystem holding Docker's
data root is, and what a prune would free there. A Swarm manager listing the cluster cannot answer
either — it sees that a node exists, not that node's filesystem — which is why this rides the
agent's heartbeat and not a node record.

```yaml
telemetry:
  disk_interval: 10m   # 0 disables sampling; otherwise at least 1m
  volume_interval: 6h  # 0 skips the engine's reclaimable estimate; otherwise at least disk_interval
```

| Key | Default | Values |
| --- | --- | --- |
| `telemetry.disk_interval` | `10m` | `0` disables sampling entirely; any other value must be at least `1m`. How often this agent samples its host's disk. |
| `telemetry.volume_interval` | `6h` | `0` means the engine's reclaimable estimate is not sampled at all; the filesystem reading is unaffected. Negative is refused; a positive value is refused when shorter than a non-zero `disk_interval`. How long a measured volume figure is reused before volumes are sized again. |

Its own cadence rather than the heartbeat's, because the two cost different amounts: a heartbeat is
a few bytes about liveness every 30 seconds, while a sample runs a `statfs` and asks the engine
what a prune would free. `0` is accepted and
means the operator asked for no sampling — a different statement from "as fast as possible", which
is why it is not treated as below the floor. An agent that samples nothing reports no reading, and
the controller stores that as absent, never as "no disk pressure".

Volumes are sized on their own, slower cadence. Sizing them makes the daemon walk every volume
directory, which is almost the whole cost of the estimate: about 5 s of daemon CPU on a host with
761 volumes, against 56 ms for images, containers and the build cache together. So every sample asks
the engine about those three, and volumes join the same call only when the held volume figure is at
least `volume_interval` old, was never measured, or belongs to another engine or data root. The
volume component is therefore at most `volume_interval` old when a sample is taken, and a sample
rides heartbeats for up to `disk_interval`, so a reader sees it at most
`volume_interval + disk_interval` old. After a failed volume measurement the estimate is absent
rather than old, and the next sample measures again. The volume figure is a lower bound: it counts
the unused volumes whose size the engine reported, and a volume it could not size — typically one of
a non-local driver — is left out rather than counted.

Sampling starts immediately on each connect rather than after the first interval: a reconnect is
exactly when the controller has no reading at all.

> **Rust implementation (from the cutover):** a connect that holds no reading, or one at least
> `disk_interval` old, first waits for the agent's Docker probe to finish its first check, at
> most one `disk_interval`, then samples once; a connect holding a fresher reading takes none. A
> freshly started node therefore reports its disk within one probe, where an agent that connected
> before its probe had seen the engine sampled nothing until the next interval. If the probe never
> checks, the one sample is taken at the bound and the next one interval later; a Docker that is
> down at the first check gives no reading, and the next interval follows (difference 38).

A reading can come back *unavailable*, and that is a normal outcome rather than a failure: the agent
usually runs in a container, and Docker's data root is frequently not mounted into it. The
controller records the unavailability and the path, so the console can say which path could not be
read — mounting the data root read-only into the agent is what makes the figures appear.

Environment variable overrides: `RUNHOLD_TELEMETRY__DISK_INTERVAL`,
`RUNHOLD_TELEMETRY__VOLUME_INTERVAL`.

#### Thresholds (controller)

What counts as too full is a judgement, not a measurement, so it lives in the **controller's**
configuration rather than the agent's: the agent's job is to say how full the disk is, and an
operator running a build host at 90% by design and an appliance that should never pass 70% needs one
place to say so. An agent shipping its own opinion would make that decision per host and invisible.

```yaml
telemetry:
  disk:
    warn_used_percent: 85       # 1-100, strictly below critical
    critical_used_percent: 95   # 1-100
    stale_after: 30m            # must be > 0
  container:
    restart_recent_window: 15m  # must be > 0
```

| Key | Default | Values |
| --- | --- | --- |
| `telemetry.disk.warn_used_percent` | `85` | 1–100, and strictly below `critical_used_percent`. At or above it a node is reported as under disk pressure with warn severity. |
| `telemetry.disk.critical_used_percent` | `95` | 1–100. At or above it the same node is reported with danger severity instead. Equal thresholds are refused at load: a ladder whose steps are the same height has one step. |
| `telemetry.disk.stale_after` | `30m` | Greater than zero. How old a stored reading may be and still count as current. An older one raises no disk-pressure problem and is omitted from the nodes API, so an agent whose sampling was disabled or keeps failing cannot leave its last reading current forever. The controller cannot see an agent's `disk_interval`: an agent sampling less often than a third of this window needs it raised, or one missed sample makes its reading disappear. |
| `telemetry.container.restart_recent_window` | `15m` | Greater than zero. How recently a container's restart counter must have increased for it to be reported as restarting. The counter alone proves nothing — it is a running total that never decreases — so it is only ever read together with when it last moved. |

These are what `GET /api/problems` judges each agent's reading against; the console never compares a
percentage itself, so retuning a threshold moves every surface at once. See
[UI — Dashboard](ui/dashboard.md).

### 13.7 Secrets

Use Docker secrets or mounted secret files for:

- Registry credentials.
- OIDC client secrets (planned — see [Keys that are planned, not
  read](#keys-that-are-planned-not-read)).
- SMTP passwords.
- Webhook tokens.
- Agent tokens.

## Related

- [Security model](security.md)
- [Maintenance](maintenance.md)
- [Notifications](notifications.md)
