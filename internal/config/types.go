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
	"net/netip"
	"time"

	"github.com/leinardi/runhold/internal/clientip"
)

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
	// TrustedProxies lists the CIDR networks of the reverse proxies in front of the controller.
	// Only a peer inside one of them is believed about who the client is (X-Forwarded-For) or,
	// in reverse_proxy auth mode, who the user is. It is server-level rather than part of
	// auth.reverse_proxy because the question arises in every auth mode — the public enrollment
	// endpoint needs a client address to rate-limit whatever mode authenticates the console.
	// Empty means no peer is trusted.
	TrustedProxies []string `koanf:"trusted_proxies"`
}

// TrustedProxyPrefixes returns TrustedProxies parsed. Load has already rejected an invalid entry;
// one that reaches here anyway (a hand-built Config) is dropped, so it is simply not trusted.
func (c *ServerConfig) TrustedProxyPrefixes() []netip.Prefix {
	prefixes := make([]netip.Prefix, 0, len(c.TrustedProxies))

	for _, cidr := range c.TrustedProxies {
		prefix, err := clientip.ParsePrefixes([]string{cidr})
		if err == nil {
			prefixes = append(prefixes, prefix...)
		}
	}

	return prefixes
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
	// AuthModeNone disables authentication: every request is served as an anonymous admin. It is
	// for local development only and must be chosen explicitly — an empty mode is rejected.
	AuthModeNone = "none"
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
	// Mode selects the authentication mode: "reverse_proxy", "local_admin", "api_tokens", or
	// "none" (unauthenticated — for development only). It has no default: an empty or unknown
	// mode fails validation, so a controller never starts unauthenticated by omission.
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
	// StaleAfter is how old a stored reading may be and still count as current. An online agent
	// whose sampling was disabled or keeps failing leaves its last row in place, so without a window
	// that row -- and any problem it raised -- would stay current forever. The controller cannot
	// know an agent's disk_interval, so the window is its own setting: the default of 30 minutes is
	// three default samples, so one missed sample does not make a reading flap.
	StaleAfter time.Duration `koanf:"stale_after"`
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
// Enforcement lags validation on purpose. Enabled, DefaultShells, MaxSessionLifetime, MaxIdle and
// the three session limits are all enforced by the session manager. RequireReauth and
// RecordMetadata are not: they are accepted so an existing config keeps loading, and deferred to
// the separate terminal security policy work. Both default to false, so a config that never
// mentions them claims no policy; when an operator sets either to true, Config.Warnings reports it
// at startup rather than letting a claim the controller does not implement stand unchallenged.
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
