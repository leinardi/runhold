/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * Runhold is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with Runhold.  If not, see <http://www.gnu.org/licenses/>.
 */

package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/providers/rawbytes"
	"github.com/knadh/koanf/v2"
	"github.com/robfig/cron/v3"

	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/registry/hostnorm"
)

const (
	envPrefix       = "RUNHOLD_"
	envHierarchySep = "__"
)

// errNoDigestRefreshTargets is returned when the digest-refresh job has no target kind enabled.
//
// One rule, not two: both kinds are supported now, so what matters is that at least one is on. The
// pair of independent checks this replaces made a Compose-only configuration impossible to load —
// each was written when the other kind did not exist, and together they demanded Swarm services
// specifically rather than something to act on.
//
// A job with neither kind enabled is refused rather than allowed to run empty. It would succeed on
// every tick while doing nothing, which is the shape of a maintenance job an operator believes is
// keeping their images current.
var errNoDigestRefreshTargets = errors.New(
	"maintenance.digest_refresh.targets: enable swarm_services, compose_containers, or both",
)

// pruneVolumeAcknowledgement is the exact string operators must set in
// maintenance.prune.policy.volume_prune_acknowledgement to enable volume pruning
// (maintenance.md §10.10). This is a deliberate speed bump, not a secret.
const pruneVolumeAcknowledgement = "I_UNDERSTAND_THIS_CAN_DELETE_DATA"

// errNotificationsEmailIncomplete is returned when notifications.channels.email.enabled is true
// without the fields a working SMTP send needs (notifications.md).
var errNotificationsEmailIncomplete = errors.New(
	"notifications.channels.email: enabled requires smtp_host, from, and at least one to address",
)

// errNotificationsWebhookMissingURL is returned when notifications.channels.webhook.enabled is
// true without a url (notifications.md).
var errNotificationsWebhookMissingURL = errors.New(
	"notifications.channels.webhook: enabled requires url",
)

// errNotificationsGotifyMissingURL is returned when notifications.channels.gotify.enabled is true
// without a url (notifications.md).
var errNotificationsGotifyMissingURL = errors.New(
	"notifications.channels.gotify: enabled requires url",
)

// errNotificationsAppriseMissingURL is returned when notifications.channels.apprise.enabled is
// true without a url (notifications.md).
var errNotificationsAppriseMissingURL = errors.New(
	"notifications.channels.apprise: enabled requires url",
)

// errAuditSinkInlineToken is returned when an audit sink carries an inline token instead of
// referencing a token_file — secrets must never be inlined in config (security.md §5.7).
var errAuditSinkInlineToken = errors.New(
	"audit.sinks: inline token is not allowed — use token_file (Docker secret)",
)

// errAuditSinkWebhookMissingURL is returned when a webhook audit sink has no url.
var errAuditSinkWebhookMissingURL = errors.New(
	"audit.sinks: webhook sink requires url",
)

// errAuditSinkURLUserinfo is returned when a webhook audit sink url embeds credentials in its
// userinfo — those would leak through the unauthenticated /readyz status and logs (security.md §5.7).
var errAuditSinkURLUserinfo = errors.New(
	"audit.sinks: webhook url must not embed credentials — use token_file",
)

// errAuditSinkURLInvalid is returned when a webhook audit sink url is not an absolute http(s)
// URL with a host — url.Parse alone accepts relative paths, hostless URLs, and unsupported
// schemes without error, which would otherwise start the controller successfully and then fail
// every sink delivery at runtime.
var errAuditSinkURLInvalid = errors.New(
	"audit.sinks: webhook url must be an absolute http:// or https:// URL with a host",
)

// errAuditSinkSyslogMissingAddress is returned when a syslog audit sink has no address — a remote
// udp:// or tcp:// endpoint is required (the local daemon is not supported).
var errAuditSinkSyslogMissingAddress = errors.New(
	"audit.sinks: syslog sink requires address (udp://host:port or tcp://host:port)",
)

// errTerminalShellsEmpty is returned when the terminal is enabled with no candidate shell: the
// session manager walks default_shells to pick an interpreter, so an empty list makes every
// session start fail at the node instead of at load.
var errTerminalShellsEmpty = errors.New(
	"terminal.default_shells: must list at least one shell when terminal.enabled is true",
)

// errPruneVolumesNeedAcknowledgement is returned when maintenance.prune.policy.volumes is enabled
// without the matching acknowledgement string (maintenance.md §10.10, edge-cases.md §15.10).
var errPruneVolumesNeedAcknowledgement = errors.New(
	`maintenance.prune.policy.volumes: true requires policy.volume_prune_acknowledgement "I_UNDERSTAND_THIS_CAN_DELETE_DATA"`,
)

const defaultConfigYAML = `
server:
  addr: ":8080"
  shutdown_timeout: 30
log:
  format: plain
  level: info
  include_time: true
db:
  path: runhold.db
auth:
  bootstrap_token: ""
image:
  update_policy: ""
  release_check: ""
  release_check_interval: 6h
  release_tag_hard_limit: 50000
agents:
  ping_interval: 30s
  ping_timeout: 10s
telemetry:
  disk:
    warn_used_percent: 85
    critical_used_percent: 95
  container:
    restart_recent_window: 15m
terminal:
  enabled: true
  default_shells: ["/bin/bash", "/bin/sh"]
  max_idle: 30m
  max_session_lifetime: 4h
  max_sessions: 32
  max_sessions_per_owner: 8
  max_sessions_per_agent: 8
  require_reauth: true
  record_metadata: true
maintenance:
  timezone: UTC
  digest_refresh:
    enabled: false
    schedule: "0 4 * * *"
    concurrency: 1
    dry_run: false
    targets:
      swarm_services:
        enabled: true
      compose_containers:
        enabled: false
    notify:
      on_success: false
      on_change: true
      on_failure: true
  image_scan:
    enabled: false
    schedule: "30 8 * * *"
    mode: monitor-only
    notify:
      on_success: false
      on_failure: true
    stale_after: 72h
  prune:
    enabled: false
    schedule: "30 4 * * 0"
    targets:
      nodes: all
    policy:
      until: 168h
      containers: true
      networks: true
      images: true
      build_cache: true
      all_images: false
      volumes: false
    concurrency_per_node: 1
    jitter: 5m
    dry_run: false
    notify:
      on_success: false
      on_reclaimed_space_over: 5GB
      on_failure: true
inventory:
  completeness_stale_after: 15m
resources:
  reclaim_candidate_after: 720h
events:
  retention: 168h
  prune_interval: 1h
tasks:
  retention: 168h
  prune_interval: 1h
service_update_history:
  retention: 168h
  prune_interval: 1h
metrics:
  prometheus:
    enabled: false
    path: /metrics
notifications:
  routes: []
  dedup_window: 15m
  flap_suppression_window: 5m
  history_retention: 720h
  history_prune_interval: 1h
  channels:
    email:
      enabled: false
    webhook:
      enabled: false
    gotify:
      enabled: false
    apprise:
      enabled: false
audit:
  sinks: []
`

// EventsConfig controls retention of the Docker daemon events forwarded by agents and
// persisted for the service event timeline (roadmap §16.5). Unbounded retention is not
// offered: a busy daemon emits events continuously, so the table must be pruned.
type EventsConfig struct {
	// Retention is how long a persisted Docker event is kept, measured from its
	// daemon-reported time.
	Retention time.Duration `koanf:"retention"`
	// PruneInterval is how often the retention sweep runs.
	PruneInterval time.Duration `koanf:"prune_interval"`
}

// InventoryConfig controls freshness thresholds for the per-evidence-source completeness model
// (docs/features/data-model.md "Inventory completeness").
type InventoryConfig struct {
	// CompletenessStaleAfter is how long a kind's last-reported inventory_coverage row may age
	// before that kind's coverage is treated as not-fresh — default 15m, three times the
	// collector's 5-minute defaultResyncInterval, so a single missed resync does not flap every
	// resource of that kind to unknown. Unlike some other stale-after settings in this file, 0
	// does not disable the check: an unbounded freshness window would let coverage for a
	// disconnected agent's inventory read as current indefinitely, violating the invariant that
	// stale, incomplete, offline, or degraded inventory reports unknown, never safe.
	CompletenessStaleAfter time.Duration `koanf:"completeness_stale_after"`
}

// ResourcesConfig controls the consumer projection's reclaim-candidacy judgement
// (docs/features/data-model.md, internal/consumers).
type ResourcesConfig struct {
	// ReclaimCandidateAfter is the single threshold behind reclaim candidacy, and it gates two
	// separate things: how long Runhold must have *observed* a volume before judging it at all,
	// and how long the volume must have gone unused. Default 30 days (720h).
	//
	// The observation-age half is the important one. Without it, "never seen in use" is
	// indistinguishable from "never seen at all", so a long-lived, important named volume that
	// Runhold has only just discovered would be marked reclaimable on its very first collection
	// cycle. 0 does not disable the check — it would remove that guard entirely — so it is
	// rejected at load.
	ReclaimCandidateAfter time.Duration `koanf:"reclaim_candidate_after"`
}

// TasksConfig controls retention of completed/failed Swarm task rows (data-model.md "tasks":
// pruned after a configurable window, default 7 days). Running/pending tasks are never pruned
// by this sweep regardless of age.
type TasksConfig struct {
	// Retention is how long a terminal (complete/failed/shutdown/rejected/orphaned/remove) task
	// row is kept, measured from when it entered that terminal state.
	Retention time.Duration `koanf:"retention"`
	// PruneInterval is how often the retention sweep runs.
	PruneInterval time.Duration `koanf:"prune_interval"`
}

// ServiceUpdateHistoryConfig controls retention of persisted Swarm rollout-state transitions
// (service_update_transitions — the forensics panel and timeline's swarm lane read this table
// for the full updating/paused/rollback_* sequence, not just start+current).
type ServiceUpdateHistoryConfig struct {
	// Retention is how long a persisted transition row is kept, measured from when it was
	// observed.
	Retention time.Duration `koanf:"retention"`
	// PruneInterval is how often the retention sweep runs.
	PruneInterval time.Duration `koanf:"prune_interval"`
}

// MetricsConfig groups the observability endpoints Runhold can expose about itself
// (metrics.md §7.8).
type MetricsConfig struct {
	Prometheus PrometheusConfig `koanf:"prometheus"`
}

// PrometheusConfig gates the Prometheus scrape endpoint. It is disabled by default: the
// endpoint is unauthenticated once enabled, so exposing it is an explicit operator decision
// (metrics.md §7.8 "disabled or protected unless explicitly configured") — put it behind the
// reverse proxy or bind Runhold to a private interface before turning it on.
type PrometheusConfig struct {
	Enabled bool `koanf:"enabled"`
	// Path is where the endpoint is mounted. Defaults to /metrics.
	Path string `koanf:"path"`
}

// ServerConfig holds HTTP server settings.
type ServerConfig struct {
	Addr            string `koanf:"addr"`
	ShutdownTimeout int    `koanf:"shutdown_timeout"`
}

// LogConfig holds logging settings.
type LogConfig struct {
	Format      string `koanf:"format"`
	Level       string `koanf:"level"`
	IncludeTime bool   `koanf:"include_time"`
}

// DBConfig holds database settings.
type DBConfig struct {
	Path string `koanf:"path"`
}

const (
	// AuthModeReverseProxy trusts a header set by an upstream reverse proxy.
	AuthModeReverseProxy = "reverse_proxy"
	// AuthModeLocalAdmin verifies HTTP Basic auth against a bcrypt password file.
	AuthModeLocalAdmin = "local_admin"
	// AuthModeAPITokens authenticates Bearer tokens read from files.
	AuthModeAPITokens = "api_tokens"
)

// ReverseProxyAuthConfig holds reverse-proxy auth settings.
type ReverseProxyAuthConfig struct {
	// TrustedHeaderUser is the header that carries the authenticated username.
	// Defaults to "X-Forwarded-User".
	TrustedHeaderUser string `koanf:"trusted_header_user"`
	// RoleMap maps actor names to roles ("viewer" or "admin").
	RoleMap map[string]string `koanf:"role_map"`
}

// LocalAdminAuthConfig holds local-admin auth settings.
type LocalAdminAuthConfig struct {
	// PasswordFile is the path to a file containing a bcrypt-hashed password.
	PasswordFile string `koanf:"password_file"`
}

// APITokenAuthConfig is a single named API token backed by a file.
type APITokenAuthConfig struct {
	Name      string `koanf:"name"`
	Role      string `koanf:"role"`
	TokenFile string `koanf:"token_file"`
}

// AuthConfig holds controller authentication settings.
type AuthConfig struct {
	// Mode selects the authentication mode: "reverse_proxy", "local_admin",
	// "api_tokens", or "" (unauthenticated — for development only).
	Mode           string                 `koanf:"mode"`
	BootstrapToken string                 `koanf:"bootstrap_token"`
	ReverseProxy   ReverseProxyAuthConfig `koanf:"reverse_proxy"`
	LocalAdmin     LocalAdminAuthConfig   `koanf:"local_admin"`
	APITokens      []APITokenAuthConfig   `koanf:"api_tokens"`
}

// RegistryAuthConfig holds credentials for a single private registry.
// Only file-backed credentials are supported; plaintext passwords are rejected
// at load time to prevent accidental secret exposure via config files or env vars.
type RegistryAuthConfig struct {
	Type         string `koanf:"type"`          // "file" or "env"
	UsernameFile string `koanf:"username_file"` // path to a file containing the username (type=file)
	PasswordFile string `koanf:"password_file"` // path to a file containing the password/token (type=file)
	UsernameEnv  string `koanf:"username_env"`  // env var name containing the username (type=env)
	PasswordEnv  string `koanf:"password_env"`  // env var name containing the password/token (type=env)
	Password     string `koanf:"password"`      // always rejected — use password_file or password_env instead
}

// RegistryConfig holds connection settings for a single private registry host.
type RegistryConfig struct {
	Host string             `koanf:"host"`
	Auth RegistryAuthConfig `koanf:"auth"`
}

// AuditConfig configures export of audit events to external systems (security.md §5.7).
type AuditConfig struct {
	Sinks []AuditSinkConfig `koanf:"sinks"`
}

// AuditSinkConfig describes a single external audit sink. Secrets are supplied via token_file
// (Docker secrets), never inline — an inline Token is always rejected (security.md §5.7).
type AuditSinkConfig struct {
	Type      string `koanf:"type"`       // "webhook" or "syslog"
	URL       string `koanf:"url"`        // endpoint (type=webhook)
	Address   string `koanf:"address"`    // e.g. udp://syslog.local:514 or tcp://host:601 (type=syslog)
	TokenFile string `koanf:"token_file"` // path to a bearer token file (type=webhook)
	Token     string `koanf:"token"`      // always rejected — use token_file instead
}

// ImageConfig controls image-intelligence defaults.
type ImageConfig struct {
	// UpdatePolicy is the controller-wide default for services without a runhold.update label.
	// Allowed values: "digest-refresh", "monitor-only", "disabled", or "" (SourceDefault).
	// Per-service runhold.update labels always take precedence.
	UpdatePolicy string `koanf:"update_policy"`
	// ReleaseCheck is the controller-wide default release-detection strategy for targets
	// without a runhold.release-check label. Allowed values: "semver", "off", or ""
	// (unset — the built-in default, which behaves as "semver" but is reported as coming
	// from the default rather than from configuration).
	// Release detection is informational only: it reports that a newer version exists and
	// never changes a tag.
	ReleaseCheck string `koanf:"release_check"`
	// ReleaseCheckInterval is how long a repository's tag list is reused before it is
	// fetched again. It is deliberately separate from the 5-minute digest cache: a tag list
	// is far more expensive to fetch and far less urgent, since nothing acts on it.
	ReleaseCheckInterval time.Duration `koanf:"release_check_interval"`
	// ReleaseTagHardLimit is the number of tags beyond which a repository is recorded as
	// check-failed rather than listed. It is enforced during pagination — listing stops as
	// soon as the count is exceeded — so a repository past the limit is never silently
	// truncated and never fully downloaded.
	ReleaseTagHardLimit int `koanf:"release_tag_hard_limit"`
}

// AgentsConfig controls controller-side agent-session liveness (v0.7).
//
// The controller probes each agent session itself rather than relying on the agent's own heartbeat:
// a half-open socket absorbs heartbeats silently, so only the absence of an answer to something the
// controller sent is evidence it can act on. See internal/transport/hub.pingLoop.
type AgentsConfig struct {
	// PingInterval is how often each connected agent session is probed.
	PingInterval time.Duration `koanf:"ping_interval"`
	// PingTimeout is how long one probe waits for its pong before counting as missed. Two
	// consecutive misses close the session, so the worst-case detection delay is roughly
	// 2 × (PingInterval + PingTimeout).
	PingTimeout time.Duration `koanf:"ping_timeout"`
}

// TelemetryConfig turns the host readings agents report (migration 038) into the thresholds the
// current-problems projection judges them against.
//
// The thresholds live in controller configuration rather than in the agent because they are a
// judgement, not a measurement: the agent's job is to say how full the disk is, and what counts as
// "too full" differs between a build host that runs at 90% by design and an appliance that should
// never pass 70%. An agent shipping its own opinion would make that operator decision per-host and
// invisible.
type TelemetryConfig struct {
	Disk      TelemetryDiskConfig      `koanf:"disk"`
	Container TelemetryContainerConfig `koanf:"container"`
}

// TelemetryDiskConfig is the two-step disk-pressure ladder: past Warn a node is reported as a
// warning, past Critical as a danger. Both are percentages of the Docker data root's filesystem.
type TelemetryDiskConfig struct {
	// WarnUsedPercent is the used-percentage at or above which a node is reported as under disk
	// pressure with warn severity.
	WarnUsedPercent int `koanf:"warn_used_percent"`
	// CriticalUsedPercent is the used-percentage at or above which the same node is reported with
	// danger severity instead. It must stay strictly above WarnUsedPercent: equal values would
	// make the warn band empty, so an operator would only ever be told once the disk is already
	// critical.
	CriticalUsedPercent int `koanf:"critical_used_percent"`
}

// TelemetryContainerConfig bounds how long an observed restart stays a current problem.
type TelemetryContainerConfig struct {
	// RestartRecentWindow is how recently a container's restart counter must have increased for
	// the container to be reported as restarting. Without a window the signal would be permanent:
	// containers.restart_count is a running total, so a container that crash-looped once last
	// month would be indistinguishable from one crash-looping now.
	RestartRecentWindow time.Duration `koanf:"restart_recent_window"`
}

// TerminalConfig controls browser terminal sessions (roadmap §16.3, v0.3; §16.8 for the resumable
// sessions the limits below bound).
//
// Enforcement lags validation on purpose. Enabled, DefaultShells, and MaxSessionLifetime are
// enforced today. MaxIdle and the three session limits are validated here but only become
// effective once the session manager gains the idle clock and the session reservation
// (v0.8 resumable terminal sessions). RequireReauth and RecordMetadata remain unenforced and are
// deferred to the separate v0.8 terminal security policy work.
type TerminalConfig struct {
	Enabled            bool          `koanf:"enabled"`
	DefaultShells      []string      `koanf:"default_shells"`
	MaxIdle            time.Duration `koanf:"max_idle"`
	MaxSessionLifetime time.Duration `koanf:"max_session_lifetime"`

	// MaxSessions caps live terminal sessions across the whole controller. A session counts
	// while it is starting, attached, detached, or ending — a detached session still holds a
	// PTY on its node, so it has to count against the cap just like an attached one.
	MaxSessions int `koanf:"max_sessions"`

	// MaxSessionsPerOwner caps live sessions for one identity, so a single operator cannot
	// consume the controller-wide budget on their own.
	MaxSessionsPerOwner int `koanf:"max_sessions_per_owner"`

	// MaxSessionsPerAgent caps live sessions on one node, so a single node cannot be loaded
	// with every session the controller allows.
	MaxSessionsPerAgent int `koanf:"max_sessions_per_agent"`

	RequireReauth  bool `koanf:"require_reauth"`
	RecordMetadata bool `koanf:"record_metadata"`
}

// ImageScanModeMonitorOnly is the only supported mode for the image_scan job — scan jobs never
// mutate runtime state (roadmap §16.4a, maintenance.md §10.4).
const ImageScanModeMonitorOnly = "monitor-only"

// TargetSelectorConfig scopes a maintenance job to a subset of targets via label matching.
type TargetSelectorConfig struct {
	Enabled       bool              `koanf:"enabled"`
	IncludeLabels map[string]string `koanf:"include_labels"`
	ExcludeLabels map[string]string `koanf:"exclude_labels"`
}

// TargetsConfig lists the target kinds a digest-refresh job may scope to.
//
// Both kinds are real targets, and a job may enable either or both — a Compose-only deployment is
// as valid a configuration as a Swarm-only one. What it may not do is enable neither.
type TargetsConfig struct {
	SwarmServices     TargetSelectorConfig `koanf:"swarm_services"`
	ComposeContainers TargetSelectorConfig `koanf:"compose_containers"`
}

// DigestRefreshNotifyConfig configures digest-refresh run notifications (maintenance.md §10.3,
// notifications.md). Keys are parsed here and consumed by the notification engine (internal/notify).
type DigestRefreshNotifyConfig struct {
	OnSuccess bool `koanf:"on_success"`
	OnChange  bool `koanf:"on_change"`
	OnFailure bool `koanf:"on_failure"`
}

// DigestRefreshJobConfig configures the scheduled same-reference digest refresh job
// (maintenance.md §10.3).
type DigestRefreshJobConfig struct {
	Enabled     bool                      `koanf:"enabled"`
	Schedule    string                    `koanf:"schedule"`
	Targets     TargetsConfig             `koanf:"targets"`
	Concurrency int                       `koanf:"concurrency"`
	DryRun      bool                      `koanf:"dry_run"`
	Notify      DigestRefreshNotifyConfig `koanf:"notify"`
}

// ImageScanNotifyConfig configures scan-run notifications (maintenance.md §10.4, notifications.md).
// No OnChange key: a monitor-only scan never changes anything, only succeeds or fails.
type ImageScanNotifyConfig struct {
	OnSuccess bool `koanf:"on_success"`
	OnFailure bool `koanf:"on_failure"`
}

// ImageScanJobConfig configures the scheduled monitor-only image scan job (maintenance.md §10.4).
// StaleAfter governs image_check.stale (images.md §9.10.4): an image_checks row with no successful
// check within this window is reported stale at the end of each scan run. 0 disables the check.
type ImageScanJobConfig struct {
	Enabled    bool                  `koanf:"enabled"`
	Schedule   string                `koanf:"schedule"`
	Mode       string                `koanf:"mode"`
	Notify     ImageScanNotifyConfig `koanf:"notify"`
	StaleAfter time.Duration         `koanf:"stale_after"`
}

// pruneTargetAll is the sentinel value for PruneTargetsConfig.Nodes meaning "every node" rather
// than an explicit node-ID list (maintenance.md §10.5).
const pruneTargetAll = "all"

// PruneTargetsConfig selects which nodes a prune job runs against. Nodes is either the
// single-element ["all"] (from the YAML scalar `nodes: all`) or an explicit list of node IDs;
// WeaklyTypedInput (see loadKoanf) auto-wraps a bare YAML scalar into a one-element slice.
// IncludeLabels/ExcludeLabels further scope the Nodes resolution by node label (`runhold.scope`
// and others, maintenance.md §10.8) — e.g. different node classes pruning on different cadences
// via separate prune job entries. Empty maps match every node.
type PruneTargetsConfig struct {
	Nodes         []string          `koanf:"nodes"`
	IncludeLabels map[string]string `koanf:"include_labels"`
	ExcludeLabels map[string]string `koanf:"exclude_labels"`
}

// IsAll reports whether the target selector resolves to every node rather than an explicit list.
func (cfg PruneTargetsConfig) IsAll() bool {
	return len(cfg.Nodes) == 1 && cfg.Nodes[0] == pruneTargetAll
}

// PrunePolicyConfig configures which categories a prune run deletes (maintenance.md §10.5, §10.10).
// It is the config-file form of dockerclient.PrunePolicy.
type PrunePolicyConfig struct {
	Until      time.Duration `koanf:"until"`
	Containers bool          `koanf:"containers"`
	Networks   bool          `koanf:"networks"`
	Images     bool          `koanf:"images"`
	BuildCache bool          `koanf:"build_cache"`
	AllImages  bool          `koanf:"all_images"`
	Volumes    bool          `koanf:"volumes"`
	// VolumePruneAcknowledgement must equal pruneVolumeAcknowledgement when Volumes is true
	// (maintenance.md §10.10).
	VolumePruneAcknowledgement string `koanf:"volume_prune_acknowledgement"`
}

// PruneNotifyConfig configures prune-run notifications (notifications.md). Keys are parsed here
// in v0.4b and consumed by the notification engine in v0.4c.
type PruneNotifyConfig struct {
	OnSuccess bool `koanf:"on_success"`
	// OnReclaimedSpaceOver is a byte-size string (e.g. "5GB"); parsed by the notifier in v0.4c.
	OnReclaimedSpaceOver string `koanf:"on_reclaimed_space_over"`
	OnFailure            bool   `koanf:"on_failure"`
}

// PruneJobConfig configures the scheduled node prune job (maintenance.md §10.5).
type PruneJobConfig struct {
	Enabled            bool               `koanf:"enabled"`
	Schedule           string             `koanf:"schedule"`
	Targets            PruneTargetsConfig `koanf:"targets"`
	Policy             PrunePolicyConfig  `koanf:"policy"`
	ConcurrencyPerNode int                `koanf:"concurrency_per_node"`
	Jitter             time.Duration      `koanf:"jitter"`
	DryRun             bool               `koanf:"dry_run"`
	Notify             PruneNotifyConfig  `koanf:"notify"`
}

// MaintenanceConfig holds the scheduled-maintenance settings (roadmap §16.4a).
// Jobs are file-defined only in v0.4a; UI job creation/editing is deferred.
type MaintenanceConfig struct {
	Timezone      string                 `koanf:"timezone"`
	DigestRefresh DigestRefreshJobConfig `koanf:"digest_refresh"`
	ImageScan     ImageScanJobConfig     `koanf:"image_scan"`
	Prune         PruneJobConfig         `koanf:"prune"`
}

// EmailChannelConfig configures the SMTP notification channel (notifications.md).
type EmailChannelConfig struct {
	Enabled      bool     `koanf:"enabled"`
	SMTPHost     string   `koanf:"smtp_host"`
	SMTPPort     int      `koanf:"smtp_port"`
	From         string   `koanf:"from"`
	To           []string `koanf:"to"`
	PasswordFile string   `koanf:"password_file"`
}

// WebhookChannelConfig configures the generic webhook notification channel (notifications.md).
type WebhookChannelConfig struct {
	Enabled   bool   `koanf:"enabled"`
	URL       string `koanf:"url"`
	TokenFile string `koanf:"token_file"`
}

// GotifyChannelConfig configures the Gotify notification channel (notifications.md).
type GotifyChannelConfig struct {
	Enabled   bool   `koanf:"enabled"`
	URL       string `koanf:"url"`
	TokenFile string `koanf:"token_file"`
}

// AppriseChannelConfig configures the Apprise-API notification channel (notifications.md).
type AppriseChannelConfig struct {
	Enabled bool   `koanf:"enabled"`
	URL     string `koanf:"url"`
}

// NotificationChannelsConfig groups the notification channel configs (notifications.md
// "Notification Channels"). Gotify and Apprise are accepted here ahead of their v0.4c phase C3
// channel implementations, matching digest-refresh/prune landing config ahead of behavior.
type NotificationChannelsConfig struct {
	Email   EmailChannelConfig   `koanf:"email"`
	Webhook WebhookChannelConfig `koanf:"webhook"`
	Gotify  GotifyChannelConfig  `koanf:"gotify"`
	Apprise AppriseChannelConfig `koanf:"apprise"`
}

// NotificationRouteMatch selects which notifications a route applies to. Empty fields are
// wildcards; Event/Severity/ResourceType are matched against the canonical values documented in
// notifications.md (roadmap §16.4c).
type NotificationRouteMatch struct {
	Event        string `koanf:"event"`
	Severity     string `koanf:"severity"`
	ResourceType string `koanf:"resource_type"`
}

// NotificationRouteConfig routes matching notifications to zero or more channels. SendTo is a
// list of channel identifiers ("email", "webhook", "gotify", "apprise", or the no-op sentinel
// "ui-only"); an explicit empty list suppresses delivery for a match (notifications.md
// "Notification Routing").
type NotificationRouteConfig struct {
	Match  NotificationRouteMatch `koanf:"match"`
	SendTo []string               `koanf:"send_to"`
}

// NotificationsConfig is the root `notifications:` config section (notifications.md). DedupWindow
// and FlapSuppressionWindow default to 15m/5m (per notifications.md "Throttling and
// Deduplication") when zero — the notification engine (internal/notify), not this package, applies
// those defaults, since a zero value is also a legitimate "disable this window" choice there.
type NotificationsConfig struct {
	Channels              NotificationChannelsConfig `koanf:"channels"`
	Routes                []NotificationRouteConfig  `koanf:"routes"`
	DedupWindow           time.Duration              `koanf:"dedup_window"`
	FlapSuppressionWindow time.Duration              `koanf:"flap_suppression_window"`
	// HistoryRetention is how long a persisted notification-dispatch record is kept, measured
	// from delivery time (roadmap §16.5). Like the Docker event history, this table is
	// append-only and must be pruned.
	HistoryRetention time.Duration `koanf:"history_retention"`
	// HistoryPruneInterval is how often the notification-history retention sweep runs.
	HistoryPruneInterval time.Duration `koanf:"history_prune_interval"`
}

// Config is the root configuration object for the controller.
type Config struct {
	Server               ServerConfig               `koanf:"server"`
	Log                  LogConfig                  `koanf:"log"`
	DB                   DBConfig                   `koanf:"db"`
	Auth                 AuthConfig                 `koanf:"auth"`
	Image                ImageConfig                `koanf:"image"`
	Agents               AgentsConfig               `koanf:"agents"`
	Telemetry            TelemetryConfig            `koanf:"telemetry"`
	Terminal             TerminalConfig             `koanf:"terminal"`
	Maintenance          MaintenanceConfig          `koanf:"maintenance"`
	Inventory            InventoryConfig            `koanf:"inventory"`
	Resources            ResourcesConfig            `koanf:"resources"`
	Events               EventsConfig               `koanf:"events"`
	Tasks                TasksConfig                `koanf:"tasks"`
	ServiceUpdateHistory ServiceUpdateHistoryConfig `koanf:"service_update_history"`
	Metrics              MetricsConfig              `koanf:"metrics"`
	Notifications        NotificationsConfig        `koanf:"notifications"`
	Audit                AuditConfig                `koanf:"audit"`
	Registries           []RegistryConfig           `koanf:"registries"`
}

// Load builds a Config from defaults, an optional YAML file, and environment variables.
// configPath may be empty; in that case only defaults and env vars are used.
func Load(configPath string) (*Config, error) {
	kfg, err := loadKoanf(defaultConfigYAML, configPath)
	if err != nil {
		return nil, fmt.Errorf("load controller config: %w", err)
	}

	var cfg Config

	err = kfg.Unmarshal("", &cfg)
	if err != nil {
		return nil, fmt.Errorf("unmarshal controller config: %w", err)
	}

	err = validateAll(&cfg)
	if err != nil {
		return nil, err
	}

	return &cfg, nil
}

// Warnings returns configuration that loads and runs but is unlikely to be what an operator
// intended. It is deliberately separate from validation: none of these is severe enough to refuse
// to start, and the controller cannot log them from Load anyway — the logger is configured from
// the very config being loaded, so the caller emits these once logging is up.
func (c *Config) Warnings() []string {
	var warnings []string

	if c.Terminal.Enabled && c.Terminal.MaxIdle == 0 && c.Terminal.MaxSessionLifetime == 0 {
		warnings = append(warnings,
			"terminal.max_idle and terminal.max_session_lifetime are both 0: "+
				"terminal sessions are never expired by time and a detached session lives until "+
				"its agent or the controller restarts, or terminal.max_sessions refuses new ones",
		)
	}

	return warnings
}

// validateAll runs every section validator in turn.
//
// It is one function rather than a chain inline in Load because the chain is the whole of Load's
// branching: each new configuration section added a branch to a function whose actual job is two
// steps, and the count is what a complexity limit is for.
func validateAll(cfg *Config) error {
	validators := []func() error{
		func() error { return validateImage(&cfg.Image) },
		func() error { return validateAgents(&cfg.Agents) },
		func() error { return validateTelemetryThresholds(&cfg.Telemetry) },
		func() error { return validateMaintenance(&cfg.Maintenance) },
		func() error { return validateNotifications(&cfg.Notifications) },
		func() error { return validateInventory(&cfg.Inventory) },
		func() error { return validateResources(&cfg.Resources) },
		func() error { return validateEvents(&cfg.Events) },
		func() error { return validateTerminal(&cfg.Terminal) },
		func() error { return validateTasks(&cfg.Tasks) },
		func() error { return validateServiceUpdateHistory(&cfg.ServiceUpdateHistory) },
		func() error { return validateMetrics(&cfg.Metrics) },
		func() error { return validateAudit(&cfg.Audit) },
		func() error { return validateRegistries(cfg.Registries) },
	}

	for _, validate := range validators {
		err := validate()
		if err != nil {
			return err
		}
	}

	return nil
}

// validateTerminal rejects a terminal policy that cannot be enforced.
//
// The durations are the two ways a session can be bounded in time and the three counters are the
// three ways it can be bounded in number. A negative duration is rejected rather than clamped: it
// reads as "no limit" to an operator and would behave as "expire immediately" to a timer, and
// guessing which one was meant is worse than refusing to start. Zero is accepted and means the
// bound is off, which is a legitimate choice for an isolated lab controller.
//
// The counters must be positive, because zero would mean the terminal feature is enabled and
// every session start is refused — an operator who wants that sets terminal.enabled: false. The
// per-owner and per-agent caps must not exceed the global cap, which would otherwise be a
// silently dead setting.
func validateTerminal(cfg *TerminalConfig) error {
	err := validateTerminalDurations(cfg)
	if err != nil {
		return err
	}

	if cfg.Enabled {
		err = validateTerminalShells(cfg.DefaultShells)
		if err != nil {
			return err
		}
	}

	return validateTerminalLimits(cfg)
}

// validateTerminalDurations rejects a negative idle or lifetime bound.
func validateTerminalDurations(cfg *TerminalConfig) error {
	if cfg.MaxIdle < 0 {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"terminal.max_idle %q: must not be negative (0 disables the idle timeout)",
			cfg.MaxIdle,
		)
	}

	if cfg.MaxSessionLifetime < 0 {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"terminal.max_session_lifetime %q: must not be negative (0 disables the lifetime cap)",
			cfg.MaxSessionLifetime,
		)
	}

	return nil
}

// validateTerminalShells rejects a shell list that cannot produce a working session. The list is
// only meaningful when the terminal is enabled, so the caller gates on that: an operator who has
// turned the feature off should not have to keep a valid shell list around.
func validateTerminalShells(shells []string) error {
	if len(shells) == 0 {
		return errTerminalShellsEmpty
	}

	for idx, shell := range shells {
		if strings.TrimSpace(shell) == "" {
			return fmt.Errorf( //nolint:err113 // dynamic value: index into user config
				"terminal.default_shells[%d]: must not be empty",
				idx,
			)
		}
	}

	return nil
}

// validateTerminalLimits rejects non-positive session counters and per-scope caps above the
// controller-wide one.
func validateTerminalLimits(cfg *TerminalConfig) error {
	limits := []struct {
		key   string
		value int
	}{
		{"terminal.max_sessions", cfg.MaxSessions},
		{"terminal.max_sessions_per_owner", cfg.MaxSessionsPerOwner},
		{"terminal.max_sessions_per_agent", cfg.MaxSessionsPerAgent},
	}

	for _, limit := range limits {
		if limit.value <= 0 {
			return fmt.Errorf( //nolint:err113 // dynamic value from user config
				"%s %d: must be greater than 0 (use terminal.enabled: false to disable terminals)",
				limit.key,
				limit.value,
			)
		}
	}

	for _, limit := range limits[1:] {
		if limit.value > cfg.MaxSessions {
			return fmt.Errorf( //nolint:err113 // dynamic values from user config
				"%s %d: must not exceed terminal.max_sessions %d",
				limit.key,
				limit.value,
				cfg.MaxSessions,
			)
		}
	}

	return nil
}

// validateRegistries rejects an empty or unparseable registries[].host at
// load, using the same internal/registry/hostnorm helper that
// internal/registry.NewCredentialStore keys its credential store on —
// internal/registry itself cannot be imported here (it already imports
// config), but hostnorm has no dependency on either package. A blank host is
// rejected explicitly rather than through hostnorm.Normalize, which treats it
// as the Docker Hub alias rather than a configuration mistake: an operator
// who configures registries[].host must name a registry, not rely on a
// silent default. Duplicate-alias detection still happens in
// NewCredentialStore, which sees the full set of configured hosts.
func validateRegistries(configs []RegistryConfig) error {
	for idx := range configs {
		host := strings.TrimSpace(configs[idx].Host)
		if host == "" {
			return fmt.Errorf( //nolint:err113 // dynamic value: index into user config
				"registries[%d].host: must not be empty",
				idx,
			)
		}

		_, err := hostnorm.Normalize(configs[idx].Host)
		if err != nil {
			return fmt.Errorf("registries[%d].host %q: %w", idx, configs[idx].Host, err)
		}
	}

	return nil
}

// reservedMetricsPaths are controller routes a metrics endpoint may not shadow. Registering a
// duplicate pattern makes chi panic at startup, so this is caught at config load instead.
var reservedMetricsPaths = map[string]bool{"/healthz": true, "/readyz": true}

// validateMetrics checks the Prometheus endpoint path when the endpoint is enabled. A disabled
// endpoint is never mounted, so its path is not validated.
func validateMetrics(cfg *MetricsConfig) error {
	if !cfg.Prometheus.Enabled {
		return nil
	}

	path := cfg.Prometheus.Path
	if !strings.HasPrefix(path, "/") {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"metrics.prometheus.path %q: must be an absolute path starting with /",
			path,
		)
	}

	if reservedMetricsPaths[path] || path == "/api" || strings.HasPrefix(path, "/api/") {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"metrics.prometheus.path %q: must not shadow a controller route (/healthz, /readyz, /api/*)",
			path,
		)
	}

	return nil
}

// validateAudit rejects malformed audit sink definitions: unknown types, webhook sinks without a
// url, and any sink carrying an inline secret instead of a token_file (security.md §5.7).
func validateAudit(cfg *AuditConfig) error {
	for i := range cfg.Sinks {
		sink := &cfg.Sinks[i]

		if sink.Token != "" {
			return errAuditSinkInlineToken
		}

		switch sink.Type {
		case "webhook":
			if sink.URL == "" {
				return errAuditSinkWebhookMissingURL
			}

			parsed, parseErr := url.Parse(sink.URL)
			if parseErr != nil {
				return fmt.Errorf(
					"audit.sinks: webhook url %q: %w",
					sink.URL,
					parseErr,
				)
			}

			if (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" {
				return errAuditSinkURLInvalid
			}

			if parsed.User != nil {
				return errAuditSinkURLUserinfo
			}
		case "syslog":
			if sink.Address == "" {
				return errAuditSinkSyslogMissingAddress
			}
		default:
			return fmt.Errorf( //nolint:err113 // dynamic value from user config
				"audit.sinks: type %q: must be webhook or syslog",
				sink.Type,
			)
		}
	}

	return nil
}

// validateEvents rejects a non-positive Docker-event retention window rather than silently
// treating it as "keep forever", which would let the docker_events table grow without bound.
// validateInventory rejects a non-positive completeness_stale_after: unlike some other
// stale-after settings in this file, 0 does not mean "disabled" here — see InventoryConfig's doc.
func validateInventory(cfg *InventoryConfig) error {
	if cfg.CompletenessStaleAfter <= 0 {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"inventory.completeness_stale_after %q: must be a positive duration",
			cfg.CompletenessStaleAfter,
		)
	}

	return nil
}

// Release-detection bounds. The interval floor is what stops an operator turning tag listing into
// a per-minute crawl of every repository; the tag-limit floor keeps the limit above what a normal
// repository publishes, so it only ever fires on the pathological case it exists for.
const (
	minReleaseCheckInterval = 15 * time.Minute
	minReleaseTagHardLimit  = 1000
)

func validateImage(cfg *ImageConfig) error {
	validPolicies := map[string]bool{
		"":               true,
		"digest-refresh": true,
		"monitor-only":   true,
		"disabled":       true,
	}
	if !validPolicies[cfg.UpdatePolicy] {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"image.update_policy %q: must be one of digest-refresh, monitor-only, disabled, or empty",
			cfg.UpdatePolicy,
		)
	}

	// "" is left as a value rather than normalized to semver, and it is not the same statement as
	// writing semver: an unset key means the operator configured nothing, so a target's policy
	// source is reported as the built-in default rather than as configuration. The effective
	// behavior is identical — labels.Read falls back to semver — but "the operator chose this" and
	// "nobody chose anything" are different facts, and policySource exists to tell them apart.
	validReleaseChecks := map[string]bool{
		"":                                true,
		string(labels.ReleaseCheckSemver): true,
		string(labels.ReleaseCheckOff):    true,
	}
	if !validReleaseChecks[cfg.ReleaseCheck] {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"image.release_check %q: must be semver, off, or empty",
			cfg.ReleaseCheck,
		)
	}

	if cfg.ReleaseCheckInterval < minReleaseCheckInterval {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"image.release_check_interval %q: must be at least %s",
			cfg.ReleaseCheckInterval,
			minReleaseCheckInterval,
		)
	}

	if cfg.ReleaseTagHardLimit < minReleaseTagHardLimit {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"image.release_tag_hard_limit %d: must be at least %d",
			cfg.ReleaseTagHardLimit,
			minReleaseTagHardLimit,
		)
	}

	return nil
}

// Agent-liveness bounds. The interval floor stops an operator turning every agent session into a
// per-second probe exchange; the timeout floor keeps a probe from being declared missed before a
// loaded agent could plausibly have answered one.
const (
	minAgentPingInterval = 5 * time.Second
	minAgentPingTimeout  = 1 * time.Second
)

// validateAgents bounds the liveness probe. The timeout must stay strictly below the interval:
// otherwise a probe would still be awaiting its answer when the next one is sent, and the miss
// counter would be counting overlapping probes rather than consecutive unanswered ones — which is
// what "two consecutive misses" is supposed to mean before a live session is closed.
func validateAgents(cfg *AgentsConfig) error {
	if cfg.PingInterval < minAgentPingInterval {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"agents.ping_interval %q: must be at least %s",
			cfg.PingInterval,
			minAgentPingInterval,
		)
	}

	if cfg.PingTimeout < minAgentPingTimeout {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"agents.ping_timeout %q: must be at least %s",
			cfg.PingTimeout,
			minAgentPingTimeout,
		)
	}

	if cfg.PingTimeout >= cfg.PingInterval {
		return fmt.Errorf( //nolint:err113 // dynamic values from user config
			"agents.ping_timeout %q: must be less than agents.ping_interval %q",
			cfg.PingTimeout,
			cfg.PingInterval,
		)
	}

	return nil
}

// Disk-pressure threshold bounds. Percentages, so 0 and anything past 100 are not thresholds an
// agent's reading could ever cross — 0 would report every node as under pressure the instant it
// reports at all, and 101 would report none of them ever.
const (
	minDiskUsedPercent = 1
	maxDiskUsedPercent = 100
)

// validateTelemetryThresholds bounds the judgements applied to agent-reported host readings. It is
// separate from validateTelemetry in agent.go, which bounds how often an agent takes them: this
// file's telemetry block says what counts as a problem, the agent's says how often to look.
func validateTelemetryThresholds(cfg *TelemetryConfig) error {
	err := validateDiskUsedPercent("warn_used_percent", cfg.Disk.WarnUsedPercent)
	if err != nil {
		return err
	}

	err = validateDiskUsedPercent("critical_used_percent", cfg.Disk.CriticalUsedPercent)
	if err != nil {
		return err
	}

	if cfg.Disk.WarnUsedPercent >= cfg.Disk.CriticalUsedPercent {
		return fmt.Errorf( //nolint:err113 // dynamic values from user config
			"telemetry.disk.warn_used_percent %d: must be less than critical_used_percent %d",
			cfg.Disk.WarnUsedPercent,
			cfg.Disk.CriticalUsedPercent,
		)
	}

	if cfg.Container.RestartRecentWindow <= 0 {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"telemetry.container.restart_recent_window %q: must be a positive duration",
			cfg.Container.RestartRecentWindow,
		)
	}

	return nil
}

func validateDiskUsedPercent(key string, value int) error {
	if value < minDiskUsedPercent || value > maxDiskUsedPercent {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"telemetry.disk.%s %d: must be between %d and %d",
			key,
			value,
			minDiskUsedPercent,
			maxDiskUsedPercent,
		)
	}

	return nil
}

// validateResources rejects a non-positive reclaim_candidate_after. 0 is not "disabled": it would
// remove the observation-age guard that stops a just-discovered volume being judged reclaimable
// because Runhold has never seen it in use — see ResourcesConfig's doc.
func validateResources(cfg *ResourcesConfig) error {
	if cfg.ReclaimCandidateAfter <= 0 {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"resources.reclaim_candidate_after %q: must be a positive duration",
			cfg.ReclaimCandidateAfter,
		)
	}

	return nil
}

func validateEvents(cfg *EventsConfig) error {
	if cfg.Retention <= 0 {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"events.retention %q: must be a positive duration",
			cfg.Retention,
		)
	}

	if cfg.PruneInterval <= 0 {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"events.prune_interval %q: must be a positive duration",
			cfg.PruneInterval,
		)
	}

	return nil
}

// validateTasks rejects a non-positive task-retention window for the same reason validateEvents
// does: an unbounded retention setting would let the tasks table grow without limit.
func validateTasks(cfg *TasksConfig) error {
	if cfg.Retention <= 0 {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"tasks.retention %q: must be a positive duration",
			cfg.Retention,
		)
	}

	if cfg.PruneInterval <= 0 {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"tasks.prune_interval %q: must be a positive duration",
			cfg.PruneInterval,
		)
	}

	return nil
}

// validateServiceUpdateHistory rejects a non-positive retention window for the same reason
// validateTasks/validateEvents do: unbounded retention would let service_update_transitions
// grow without limit.
func validateServiceUpdateHistory(cfg *ServiceUpdateHistoryConfig) error {
	if cfg.Retention <= 0 {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"service_update_history.retention %q: must be a positive duration",
			cfg.Retention,
		)
	}

	if cfg.PruneInterval <= 0 {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"service_update_history.prune_interval %q: must be a positive duration",
			cfg.PruneInterval,
		)
	}

	return nil
}

// validateMaintenance checks the scheduled-maintenance config: timezone, cron expressions, and
// image-scan mode. Schedules are validated even when a job is disabled, so a typo surfaces at
// startup rather than silently on the first would-be run.
func validateMaintenance(cfg *MaintenanceConfig) error {
	timezone := cfg.Timezone
	if timezone == "" {
		timezone = "UTC"
	}

	_, err := time.LoadLocation(timezone)
	if err != nil {
		return fmt.Errorf("maintenance.timezone %q: %w", cfg.Timezone, err)
	}

	cfg.Timezone = timezone

	if cfg.DigestRefresh.Schedule != "" {
		_, err = cron.ParseStandard(cfg.DigestRefresh.Schedule)
		if err != nil {
			return fmt.Errorf(
				"maintenance.digest_refresh.schedule %q: %w",
				cfg.DigestRefresh.Schedule,
				err,
			)
		}
	}

	if !cfg.DigestRefresh.Targets.SwarmServices.Enabled &&
		!cfg.DigestRefresh.Targets.ComposeContainers.Enabled {
		return errNoDigestRefreshTargets
	}

	if cfg.DigestRefresh.Concurrency < 1 {
		cfg.DigestRefresh.Concurrency = 1
	}

	if cfg.ImageScan.Schedule != "" {
		_, err = cron.ParseStandard(cfg.ImageScan.Schedule)
		if err != nil {
			return fmt.Errorf("maintenance.image_scan.schedule %q: %w", cfg.ImageScan.Schedule, err)
		}
	}

	if cfg.ImageScan.Mode == "" {
		cfg.ImageScan.Mode = ImageScanModeMonitorOnly
	} else if cfg.ImageScan.Mode != ImageScanModeMonitorOnly {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"maintenance.image_scan.mode %q: must be %q or empty",
			cfg.ImageScan.Mode, ImageScanModeMonitorOnly,
		)
	}

	// Only 0 is a defined "disabled" value (images.md §9.10.4); a negative duration has no
	// meaning and must not silently behave like disabled.
	if cfg.ImageScan.StaleAfter < 0 {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"maintenance.image_scan.stale_after: must be >= 0, got %s",
			cfg.ImageScan.StaleAfter,
		)
	}

	return validatePrune(&cfg.Prune)
}

// validatePrune checks the prune job config: cron schedule, non-negative age filter, the
// concurrency floor, and the volume-prune acknowledgement gate (maintenance.md §10.10).
func validatePrune(cfg *PruneJobConfig) error {
	if cfg.Schedule != "" {
		_, err := cron.ParseStandard(cfg.Schedule)
		if err != nil {
			return fmt.Errorf("maintenance.prune.schedule %q: %w", cfg.Schedule, err)
		}
	}

	if cfg.Policy.Until < 0 {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"maintenance.prune.policy.until %q: must not be negative",
			cfg.Policy.Until,
		)
	}

	if cfg.Policy.Volumes && cfg.Policy.VolumePruneAcknowledgement != pruneVolumeAcknowledgement {
		return errPruneVolumesNeedAcknowledgement
	}

	if cfg.ConcurrencyPerNode < 1 {
		cfg.ConcurrencyPerNode = 1
	}

	if cfg.Notify.OnReclaimedSpaceOver != "" {
		_, err := ParseByteSize(cfg.Notify.OnReclaimedSpaceOver)
		if err != nil {
			return fmt.Errorf("maintenance.prune.notify.on_reclaimed_space_over %q: %w",
				cfg.Notify.OnReclaimedSpaceOver, err)
		}
	}

	return nil
}

// validChannelIdentifiers are the notification channel names a route's send_to may reference:
// the four channel kinds plus "ui-only", a sentinel meaning "no external delivery" (the browser
// event stream already reflects the underlying job/audit events).
var validChannelIdentifiers = map[string]bool{
	"email": true, "webhook": true, "gotify": true, "apprise": true, "ui-only": true,
}

// validateNotifications checks the notifications config: non-negative windows, required fields
// for each enabled channel, and that routes only reference known channel identifiers.
func validateNotifications(cfg *NotificationsConfig) error {
	if cfg.DedupWindow < 0 {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"notifications.dedup_window %q: must not be negative", cfg.DedupWindow,
		)
	}

	if cfg.FlapSuppressionWindow < 0 {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"notifications.flap_suppression_window %q: must not be negative",
			cfg.FlapSuppressionWindow,
		)
	}

	// A non-positive retention window is rejected rather than treated as "keep forever", which
	// would let the notification_dispatches table grow without bound.
	if cfg.HistoryRetention <= 0 {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"notifications.history_retention %q: must be a positive duration", cfg.HistoryRetention,
		)
	}

	if cfg.HistoryPruneInterval <= 0 {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"notifications.history_prune_interval %q: must be a positive duration",
			cfg.HistoryPruneInterval,
		)
	}

	err := validateNotificationChannels(&cfg.Channels)
	if err != nil {
		return err
	}

	return validateNotificationRoutes(cfg.Routes)
}

// validateNotificationChannels checks that every enabled channel has the fields it needs to
// actually deliver (notifications.md "Notification Channels").
func validateNotificationChannels(cfg *NotificationChannelsConfig) error {
	email := cfg.Email
	if email.Enabled && (email.SMTPHost == "" || email.From == "" || len(email.To) == 0) {
		return errNotificationsEmailIncomplete
	}

	if cfg.Webhook.Enabled && cfg.Webhook.URL == "" {
		return errNotificationsWebhookMissingURL
	}

	if cfg.Gotify.Enabled && cfg.Gotify.URL == "" {
		return errNotificationsGotifyMissingURL
	}

	if cfg.Apprise.Enabled && cfg.Apprise.URL == "" {
		return errNotificationsAppriseMissingURL
	}

	return nil
}

// validNotificationEventNames are the 15 canonical event names from notifications.md "Canonical
// Event Names" — the same set internal/notify.EventNames registers. Duplicated here (rather than
// importing internal/notify) because internal/notify already imports this package for
// NotificationsConfig; keep the two lists in sync when notifications.md's registry changes.
//
// Being a valid name here is not the same as being routable by a wildcard. The two release.* events
// are delivered only to a route that names them (notify.EventName.RequiresExplicitRoute), so a
// route matching on severity or resource type alone will never catch one — configuration accepts
// the name, and routing still requires the operator to ask for it.
var validNotificationEventNames = map[string]bool{
	"digest_refresh.applied":        true,
	"digest_refresh.skipped":        true,
	"digest_refresh.failed":         true,
	"image_scan.completed":          true,
	"image_scan.failed":             true,
	"image_check.stale":             true,
	"release.major_available":       true,
	"release.minor_patch_available": true,
	"prune.completed":               true,
	"prune.threshold_exceeded":      true,
	"prune.failed":                  true,
	"service.update_failed":         true,
	"service.rolled_back":           true,
	"agent.offline":                 true,
	"node.unhealthy":                true,
}

// validNotificationSeverities are the values accepted by `notifications.routes[].match.severity`
// (internal/notify.Severity).
var validNotificationSeverities = map[string]bool{"info": true, "warning": true, "critical": true}

// validateNotificationRoutes checks that every route's match.event/match.severity and send_to
// only reference known values — a typo here (e.g. "digest-refresh.failed" instead of
// "digest_refresh.failed") would otherwise silently create a route that never matches anything.
func validateNotificationRoutes(routes []NotificationRouteConfig) error {
	for idx := range routes {
		route := routes[idx]

		if route.Match.Event != "" && !validNotificationEventNames[route.Match.Event] {
			return fmt.Errorf( //nolint:err113 // dynamic value from user config
				"notifications.routes[%d].match.event: unknown event %q", idx, route.Match.Event,
			)
		}

		if route.Match.Severity != "" && !validNotificationSeverities[route.Match.Severity] {
			return fmt.Errorf( //nolint:err113 // dynamic value from user config
				"notifications.routes[%d].match.severity: unknown severity %q",
				idx,
				route.Match.Severity,
			)
		}

		for _, name := range route.SendTo {
			if !validChannelIdentifiers[name] {
				return fmt.Errorf( //nolint:err113 // dynamic value from user config
					"notifications.routes[%d].send_to: unknown channel %q", idx, name,
				)
			}
		}
	}

	return nil
}

// byteSizeUnits are the decimal (1000-based) suffixes accepted by ParseByteSize, longest first so
// e.g. "GB" is matched before a hypothetical shorter prefix.
var byteSizeUnits = []struct {
	suffix     string
	multiplier float64
}{
	{"PB", 1e15},
	{"TB", 1e12},
	{"GB", 1e9},
	{"MB", 1e6},
	{"KB", 1e3},
	{"B", 1},
}

// ParseByteSize parses a decimal-unit byte-size string (e.g. "5GB", "512MB", "1.5TB") as used by
// maintenance.prune.notify.on_reclaimed_space_over. Suffixes are case-insensitive; a bare number
// is bytes. Units are decimal (1000-based), matching the human-readable size formatting used
// elsewhere in maintenance run reports.
func ParseByteSize(value string) (uint64, error) {
	trimmed := strings.TrimSpace(value)

	plainAmount, plainErr := strconv.ParseFloat(trimmed, 64)
	if plainErr == nil {
		if plainAmount < 0 {
			return 0, fmt.Errorf( //nolint:err113 // dynamic value from user config
				"byte size %q: must not be negative", value,
			)
		}

		return uint64(plainAmount), nil
	}

	upper := strings.ToUpper(trimmed)

	for _, unit := range byteSizeUnits {
		if !strings.HasSuffix(upper, unit.suffix) {
			continue
		}

		numPart := strings.TrimSpace(trimmed[:len(trimmed)-len(unit.suffix)])

		unitAmount, unitErr := strconv.ParseFloat(numPart, 64)
		if unitErr != nil {
			return 0, fmt.Errorf("parse byte size %q: %w", value, unitErr)
		}

		if unitAmount < 0 {
			return 0, fmt.Errorf( //nolint:err113 // dynamic value from user config
				"byte size %q: must not be negative", value,
			)
		}

		return uint64(unitAmount * unit.multiplier), nil
	}

	return 0, fmt.Errorf( //nolint:err113 // dynamic value from user config
		"byte size %q: unrecognized unit", value,
	)
}

// loadKoanf returns a koanf instance seeded with defaults, then overridden by an optional
// config file and finally by environment variables prefixed with RUNHOLD_.
func loadKoanf(defaultsYAML, configPath string) (*koanf.Koanf, error) {
	kfg := koanf.New(".")

	err := kfg.Load(rawbytes.Provider([]byte(defaultsYAML)), yaml.Parser())
	if err != nil {
		return nil, fmt.Errorf("load defaults: %w", err)
	}

	if configPath != "" {
		_, statErr := os.Stat(configPath)
		if statErr == nil {
			err = kfg.Load(file.Provider(configPath), yaml.Parser())
			if err != nil {
				return nil, fmt.Errorf("load config file %q: %w", configPath, err)
			}
		}
	}

	err = kfg.Load(env.ProviderWithValue(envPrefix, ".", func(rawKey, value string) (string, any) {
		key := strings.TrimPrefix(rawKey, envPrefix)
		key = strings.ToLower(key)
		key = strings.ReplaceAll(key, envHierarchySep, ".")

		// terminal.default_shells is the only slice-typed config field; env vars carry it as a
		// comma-separated list since koanf/mapstructure does not split scalar env values.
		if key == "terminal.default_shells" {
			return key, strings.Split(value, ",")
		}

		return key, value
	}), nil)
	if err != nil {
		return nil, fmt.Errorf("load env vars: %w", err)
	}

	return kfg, nil
}
