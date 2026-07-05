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
	"os"
	"strings"
	"time"

	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/providers/rawbytes"
	"github.com/knadh/koanf/v2"
	"github.com/robfig/cron/v3"
)

const (
	envPrefix       = "RUNHOLD_"
	envHierarchySep = "__"
)

// errComposeTargetsUnsupported is returned when maintenance.digest_refresh.targets.compose_containers
// is enabled — Compose project/service grouping does not exist until v0.6 (roadmap §16.6).
var errComposeTargetsUnsupported = errors.New(
	"maintenance.digest_refresh.targets.compose_containers: not supported yet — Swarm services only",
)

// errSwarmTargetsDisabled is returned when maintenance.digest_refresh.targets.swarm_services is
// disabled — with compose_containers unsupported (see errComposeTargetsUnsupported above), that
// would leave the job with no eligible target kind at all.
var errSwarmTargetsDisabled = errors.New(
	"maintenance.digest_refresh.targets.swarm_services.enabled: must be true — it is the only supported target kind",
)

// pruneVolumeAcknowledgement is the exact string operators must set in
// maintenance.prune.policy.volume_prune_acknowledgement to enable volume pruning
// (maintenance.md §10.10). This is a deliberate speed bump, not a secret.
const pruneVolumeAcknowledgement = "I_UNDERSTAND_THIS_CAN_DELETE_DATA"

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
terminal:
  enabled: true
  default_shells: ["/bin/bash", "/bin/sh"]
  max_idle: 30m
  max_session_lifetime: 4h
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
  image_scan:
    enabled: false
    schedule: "30 8 * * *"
    mode: monitor-only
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
`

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

// ImageConfig controls image-intelligence defaults.
type ImageConfig struct {
	// UpdatePolicy is the controller-wide default for services without a runhold.update label.
	// Allowed values: "digest-refresh", "monitor-only", "disabled", or "" (SourceDefault).
	// Per-service runhold.update labels always take precedence.
	UpdatePolicy string `koanf:"update_policy"`
}

// TerminalConfig controls browser terminal sessions (roadmap §16.3, v0.3).
// MaxIdle, RequireReauth, and RecordMetadata are accepted and validated but not yet enforced —
// idle timeout, re-authentication, and session metadata recording are deferred to v0.8.
type TerminalConfig struct {
	Enabled            bool          `koanf:"enabled"`
	DefaultShells      []string      `koanf:"default_shells"`
	MaxIdle            time.Duration `koanf:"max_idle"`
	MaxSessionLifetime time.Duration `koanf:"max_session_lifetime"`
	RequireReauth      bool          `koanf:"require_reauth"`
	RecordMetadata     bool          `koanf:"record_metadata"`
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
// ComposeContainers is accepted for forward-compatibility with v0.6 Compose support but must be
// disabled — Compose grouping does not exist yet (roadmap §16.6).
type TargetsConfig struct {
	SwarmServices     TargetSelectorConfig `koanf:"swarm_services"`
	ComposeContainers TargetSelectorConfig `koanf:"compose_containers"`
}

// DigestRefreshJobConfig configures the scheduled same-reference digest refresh job
// (maintenance.md §10.3).
type DigestRefreshJobConfig struct {
	Enabled     bool          `koanf:"enabled"`
	Schedule    string        `koanf:"schedule"`
	Targets     TargetsConfig `koanf:"targets"`
	Concurrency int           `koanf:"concurrency"`
	DryRun      bool          `koanf:"dry_run"`
}

// ImageScanJobConfig configures the scheduled monitor-only image scan job (maintenance.md §10.4).
type ImageScanJobConfig struct {
	Enabled  bool   `koanf:"enabled"`
	Schedule string `koanf:"schedule"`
	Mode     string `koanf:"mode"`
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

// Config is the root configuration object for the controller.
type Config struct {
	Server      ServerConfig      `koanf:"server"`
	Log         LogConfig         `koanf:"log"`
	DB          DBConfig          `koanf:"db"`
	Auth        AuthConfig        `koanf:"auth"`
	Image       ImageConfig       `koanf:"image"`
	Terminal    TerminalConfig    `koanf:"terminal"`
	Maintenance MaintenanceConfig `koanf:"maintenance"`
	Registries  []RegistryConfig  `koanf:"registries"`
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

	validPolicies := map[string]bool{
		"":               true,
		"digest-refresh": true,
		"monitor-only":   true,
		"disabled":       true,
	}
	if !validPolicies[cfg.Image.UpdatePolicy] {
		return nil, fmt.Errorf( //nolint:err113 // dynamic value from user config
			"image.update_policy %q: must be one of digest-refresh, monitor-only, disabled, or empty",
			cfg.Image.UpdatePolicy,
		)
	}

	err = validateMaintenance(&cfg.Maintenance)
	if err != nil {
		return nil, err
	}

	return &cfg, nil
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

	if cfg.DigestRefresh.Targets.ComposeContainers.Enabled {
		return errComposeTargetsUnsupported
	}

	if !cfg.DigestRefresh.Targets.SwarmServices.Enabled {
		return errSwarmTargetsDisabled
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

	return nil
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
