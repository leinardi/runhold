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
	"strings"
	"time"

	"github.com/robfig/cron/v3"

	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/clientip"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/registry/hostnorm"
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

// errAuthModeEmpty is returned when auth.mode is not set. There is no default mode: an unset one
// used to mean "unauthenticated", which a missing config file or a typo could select silently.
var errAuthModeEmpty = errors.New(
	"auth.mode: must be set to one of none, reverse_proxy, local_admin, api_tokens " +
		"(none disables authentication and is for local development only)",
)

// errAuthReverseProxyNoTrustedProxies is returned in reverse_proxy mode without trusted proxies.
var errAuthReverseProxyNoTrustedProxies = errors.New(
	"server.trusted_proxies: required when auth.mode is reverse_proxy — list the CIDR networks of " +
		"the proxies that set the user header; the header is ignored from any other peer",
)

// errAuthLocalAdminMissingPasswordFile is returned in local_admin mode without a password file.
var errAuthLocalAdminMissingPasswordFile = errors.New(
	"auth.local_admin.password_file: required when auth.mode is local_admin",
)

// errAuthAPITokensEmpty is returned in api_tokens mode without any configured token.
var errAuthAPITokensEmpty = errors.New(
	"auth.api_tokens: at least one token is required when auth.mode is api_tokens",
)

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

	if c.Auth.Mode == AuthModeNone {
		warnings = append(warnings,
			"auth.mode is none: authentication is disabled and every request is served as an "+
				"anonymous admin; use it only for local development",
		)
	}

	unenforced := unenforcedTerminalPolicy(&c.Terminal)
	if c.Terminal.Enabled && len(unenforced) > 0 {
		verb := "is"
		if len(unenforced) > 1 {
			verb = "are"
		}

		warnings = append(warnings,
			strings.Join(unenforced, " and ")+" "+verb+" accepted but not enforced: the "+
				"controller does not re-authenticate an operator before a terminal session, and "+
				"records nothing about a session beyond the terminal audit events it always "+
				"writes; do not count either as a control until the terminal security policy "+
				"work lands (roadmap §16.8)",
		)
	}

	return warnings
}

// unenforcedTerminalPolicy names the terminal policy keys that are true in the effective
// configuration and implemented nowhere.
//
// It reads the effective value rather than tracking whether an operator wrote the key down,
// because both default to true: the deployment most likely to be relying on a promise the
// controller does not keep is the one that never touched the section and read the default from
// the documentation.
func unenforcedTerminalPolicy(cfg *TerminalConfig) []string {
	var keys []string

	if cfg.RequireReauth {
		keys = append(keys, "terminal.require_reauth")
	}

	if cfg.RecordMetadata {
		keys = append(keys, "terminal.record_metadata")
	}

	return keys
}

// validateAll runs every section validator in turn.
//
// It is one function rather than a chain inline in Load because the chain is the whole of Load's
// branching: each new configuration section added a branch to a function whose actual job is two
// steps, and the count is what a complexity limit is for.
func validateAll(cfg *Config) error {
	validators := []func() error{
		func() error { return validateServer(&cfg.Server) },
		func() error { return validateAuth(&cfg.Auth, &cfg.Server) },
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

// validateAuth rejects an auth configuration the controller cannot enforce.
//
// The mode has no default and an empty one is refused rather than read as "no authentication":
// a controller that silently serves every request as admin because a key was misspelled or a file
// was not mounted is the failure this check exists for. Turning authentication off is spelled out
// as mode none. Each mode's own required fields are checked here too, so a mode that would reject
// every request (a missing password file, no tokens) fails at startup instead of at first login.
func validateAuth(cfg *AuthConfig, server *ServerConfig) error {
	switch cfg.Mode {
	case AuthModeNone:
		return nil
	case AuthModeReverseProxy:
		// The user header is believed only from a trusted peer, so with no trusted proxy every
		// request would be refused.
		if len(server.TrustedProxies) == 0 {
			return errAuthReverseProxyNoTrustedProxies
		}

		return validateRoleMap(cfg.ReverseProxy.RoleMap)
	case AuthModeLocalAdmin:
		if strings.TrimSpace(cfg.LocalAdmin.PasswordFile) == "" {
			return errAuthLocalAdminMissingPasswordFile
		}

		return nil
	case AuthModeAPITokens:
		return validateAPITokens(cfg.APITokens)
	case "":
		return errAuthModeEmpty
	default:
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"auth.mode %q: must be one of none, reverse_proxy, local_admin, api_tokens",
			cfg.Mode,
		)
	}
}

// validateServer rejects a trusted_proxies entry that is not a CIDR network.
func validateServer(cfg *ServerConfig) error {
	for idx, cidr := range cfg.TrustedProxies {
		_, err := clientip.ParsePrefixes([]string{cidr})
		if err != nil {
			return fmt.Errorf(
				"server.trusted_proxies[%d] %q: must be a CIDR network: %w",
				idx,
				cidr,
				err,
			)
		}
	}

	return nil
}

// validateRoleMap rejects a reverse-proxy role mapping to anything but the two roles. An unknown
// role would otherwise be read as viewer, silently demoting an actor the operator meant to promote.
func validateRoleMap(roleMap map[string]string) error {
	for actor, role := range roleMap {
		if !isValidRole(role) {
			return fmt.Errorf( //nolint:err113 // dynamic value from user config
				"auth.reverse_proxy.role_map[%q] %q: must be viewer or admin",
				actor,
				role,
			)
		}
	}

	return nil
}

// validateAPITokens requires at least one fully specified token in api_tokens mode: with none, every
// request would be rejected.
func validateAPITokens(tokens []APITokenAuthConfig) error {
	if len(tokens) == 0 {
		return errAuthAPITokensEmpty
	}

	for idx := range tokens {
		token := &tokens[idx]

		if strings.TrimSpace(token.Name) == "" {
			return fmt.Errorf( //nolint:err113 // dynamic value: index into user config
				"auth.api_tokens[%d].name: must not be empty",
				idx,
			)
		}

		if strings.TrimSpace(token.TokenFile) == "" {
			return fmt.Errorf( //nolint:err113 // dynamic value: index into user config
				"auth.api_tokens[%d].token_file: must not be empty",
				idx,
			)
		}

		if !isValidRole(token.Role) {
			return fmt.Errorf( //nolint:err113 // dynamic value from user config
				"auth.api_tokens[%d].role %q: must be viewer or admin",
				idx,
				token.Role,
			)
		}
	}

	return nil
}

// isValidRole reports whether role names one of the two roles.
func isValidRole(role string) bool {
	return role == string(identity.RoleViewer) || role == string(identity.RoleAdmin)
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

// errDiskStaleAfter is returned for a telemetry.disk.stale_after that is not a window.
var errDiskStaleAfter = errors.New("telemetry.disk.stale_after")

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

	if cfg.Disk.StaleAfter <= 0 {
		return fmt.Errorf(
			"%w %q: must be a positive duration",
			errDiskStaleAfter,
			cfg.Disk.StaleAfter,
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
