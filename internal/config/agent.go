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
	"path/filepath"
	"sort"
	"time"
)

// ErrInvalidComposeProject is returned for any compose_projects entry that cannot mean what it
// says. It is a startup error: the agent does not come up with a Compose capability it could not
// honor.
var ErrInvalidComposeProject = errors.New("invalid compose project")

// errInvalidVolumeInterval is returned for a telemetry.volume_interval the agent cannot honor.
var errInvalidVolumeInterval = errors.New("invalid telemetry.volume_interval")

const defaultAgentConfigYAML = `
controller:
  url: "ws://localhost:8080"
  bootstrap_token: ""
  heartbeat_interval: 30s
  tls:
    ca_file: ""
    skip_verify: false
telemetry:
  disk_interval: 10m
  volume_interval: 6h
log:
  format: plain
  level: info
  include_time: true
data_dir: /var/lib/runhold/agent
`

// ControllerTLSConfig holds TLS options for the controller connection.
type ControllerTLSConfig struct {
	// CAFile is the path to a PEM-encoded CA certificate used to verify the controller's TLS certificate.
	// Use this for self-signed or internal CA deployments instead of skip_verify.
	CAFile     string `koanf:"ca_file"`
	SkipVerify bool   `koanf:"skip_verify"`
}

// ControllerConnectionConfig holds settings for connecting to the controller.
type ControllerConnectionConfig struct {
	URL            string `koanf:"url"`
	BootstrapToken string `koanf:"bootstrap_token"`
	// HeartbeatInterval is how often this agent pushes a heartbeat. It is the agent's own report of
	// Docker health and node identity, and is deliberately separate from the controller's liveness
	// probe (agents.ping_interval): one says "here is what I currently see", the other asks "is this
	// socket still carrying messages", and a half-open connection answers the first and not the
	// second.
	HeartbeatInterval time.Duration       `koanf:"heartbeat_interval"`
	TLS               ControllerTLSConfig `koanf:"tls"`
}

// AgentTelemetryConfig holds what this agent samples about its own host.
type AgentTelemetryConfig struct {
	// DiskInterval is how often the host's disk is sampled. Its own cadence rather than the
	// heartbeat's: a disk reading costs a statfs and a `docker system df`, which is far too much to
	// pay every 30 seconds for a number that moves on the timescale of an image pull. Zero disables
	// sampling entirely, and an agent that samples nothing simply reports no reading -- which the
	// controller stores as absent, never as "no disk pressure".
	DiskInterval time.Duration `koanf:"disk_interval"`
	// VolumeInterval is how long a measured volume figure is reused before the engine is asked to
	// size volumes again. Sizing volumes makes the daemon walk every volume directory -- nearly the
	// whole cost of the reclaimable estimate -- so it is measured on this slower cadence and the rest
	// of the estimate every DiskInterval. Zero means the engine's reclaimable estimate is not sampled
	// at all; the filesystem reading is unaffected.
	VolumeInterval time.Duration `koanf:"volume_interval"`
}

// ComposeProjectConfig describes one Compose project this agent may refresh.
//
// Its presence is the authority: a Compose workload with no entry here is observed but never
// refreshed, whatever labels its containers carry. Labels can be set by anything, so they
// corroborate identity — they do not establish it.
type ComposeProjectConfig struct {
	// ProjectName is the Compose project name, as Compose itself knows it. It is matched against
	// the com.docker.compose.project label, so a mismatch means this entry describes a different
	// project than the containers do.
	ProjectName string `koanf:"project_name"`
	// WorkingDir is the absolute directory Compose is invoked from. Absolute because a relative
	// one would resolve against whatever the agent's working directory happens to be, which is not
	// a property of the project.
	WorkingDir string `koanf:"working_dir"`
	// ConfigFiles are the project's Compose files, relative to WorkingDir.
	ConfigFiles []string `koanf:"config_files"`
	// EnvFiles are the project's env files, relative to WorkingDir. Their contents are never read
	// by Runhold — only their paths matter, and only to prove the agent and the daemon see the
	// same files.
	EnvFiles []string `koanf:"env_files"`
	// Profiles are the Compose profiles to activate.
	Profiles []string `koanf:"profiles"`
}

// AgentConfig is the root configuration for the agent binary.
type AgentConfig struct {
	Controller ControllerConnectionConfig `koanf:"controller"`
	Telemetry  AgentTelemetryConfig       `koanf:"telemetry"`
	Log        LogConfig                  `koanf:"log"`
	DataDir    string                     `koanf:"data_dir"`
	// ComposeProjects is keyed by an operator-chosen name; the project it describes is
	// ProjectName. Empty by default — Compose refresh is opt-in, per project, and unconfigured
	// projects stay observation-only.
	ComposeProjects map[string]ComposeProjectConfig `koanf:"compose_projects"`
}

// LoadAgent builds an AgentConfig from defaults, an optional YAML file, and environment variables.
func LoadAgent(configPath string) (*AgentConfig, error) {
	kfg, err := loadKoanf(defaultAgentConfigYAML, configPath)
	if err != nil {
		return nil, fmt.Errorf("load agent config: %w", err)
	}

	var cfg AgentConfig

	err = kfg.Unmarshal("", &cfg)
	if err != nil {
		return nil, fmt.Errorf("unmarshal agent config: %w", err)
	}

	err = validateController(&cfg.Controller)
	if err != nil {
		return nil, err
	}

	err = validateTelemetry(&cfg.Telemetry)
	if err != nil {
		return nil, err
	}

	err = validateComposeProjects(cfg.ComposeProjects)
	if err != nil {
		return nil, err
	}

	return &cfg, nil
}

// minHeartbeatInterval is the floor on controller.heartbeat_interval. Below it an agent spends its
// session re-reporting facts that change on the timescale of minutes, and every heartbeat costs the
// controller a write; the controller's own liveness probe is what detects a dead socket quickly, so
// nothing is gained by beating faster.
const minHeartbeatInterval = 5 * time.Second

// validateController rejects a heartbeat cadence the agent must not run at. Refused at load rather
// than clamped silently: an operator who wrote a value is owed the answer that it was not accepted.
func validateController(cfg *ControllerConnectionConfig) error {
	if cfg.HeartbeatInterval < minHeartbeatInterval {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"controller.heartbeat_interval %q: must be at least %s",
			cfg.HeartbeatInterval,
			minHeartbeatInterval,
		)
	}

	return nil
}

// minDiskInterval is the floor on telemetry.disk_interval when sampling is enabled at all. A disk
// reading costs a statfs plus a full `docker system df` on the engine, and it answers a question
// that moves on the timescale of an image pull; below this the agent spends its time re-measuring a
// number that has not changed.
const minDiskInterval = time.Minute

// validateTelemetry rejects a sampling cadence the agent must not run at. Zero is accepted and
// means disabled -- an operator who wants no sampling has to be able to say so, and that is a
// different statement from "sample as fast as possible". Anything else below the floor is refused
// rather than clamped: an operator who wrote a value is owed the answer that it was not accepted.
func validateTelemetry(cfg *AgentTelemetryConfig) error {
	err := validateVolumeInterval(cfg)
	if err != nil {
		return err
	}

	if cfg.DiskInterval == 0 {
		return nil
	}

	if cfg.DiskInterval < minDiskInterval {
		return fmt.Errorf( //nolint:err113 // dynamic value from user config
			"telemetry.disk_interval %q: must be 0 (disabled) or at least %s",
			cfg.DiskInterval,
			minDiskInterval,
		)
	}

	return nil
}

// validateVolumeInterval refuses a negative volume_interval whatever disk_interval is, and a
// positive one shorter than a non-zero disk_interval: volumes are sized at most once per sample, so
// a shorter interval would claim a cadence the agent cannot keep.
func validateVolumeInterval(cfg *AgentTelemetryConfig) error {
	if cfg.VolumeInterval < 0 {
		return fmt.Errorf("%w %q: must be 0 (disabled) or positive",
			errInvalidVolumeInterval, cfg.VolumeInterval)
	}

	if cfg.VolumeInterval > 0 && cfg.DiskInterval > 0 && cfg.VolumeInterval < cfg.DiskInterval {
		return fmt.Errorf("%w %q: must be 0 (disabled) or at least telemetry.disk_interval (%s)",
			errInvalidVolumeInterval, cfg.VolumeInterval, cfg.DiskInterval)
	}

	return nil
}

// validateComposeProjects rejects a Compose project entry that cannot mean what it says.
//
// Everything here is refused at load rather than at refresh time on purpose: a malformed entry
// discovered during a refresh is discovered while an operator is waiting for one, and an agent that
// starts with it has already advertised a capability it cannot honor.
func validateComposeProjects(projects map[string]ComposeProjectConfig) error {
	seen := make(map[string]string, len(projects))

	for _, key := range sortedKeys(projects) {
		project := projects[key]

		if project.ProjectName == "" {
			return fmt.Errorf("%w: compose_projects.%s: project_name is required",
				ErrInvalidComposeProject, key)
		}

		// Two entries naming one project would each claim to describe it, and nothing decides
		// which one a refresh should use.
		if first, duplicate := seen[project.ProjectName]; duplicate {
			return fmt.Errorf(
				"%w: compose_projects.%s: project_name %q is already declared by compose_projects.%s",
				ErrInvalidComposeProject,
				key,
				project.ProjectName,
				first,
			)
		}

		seen[project.ProjectName] = key

		if !filepath.IsAbs(project.WorkingDir) {
			return fmt.Errorf(
				"%w: compose_projects.%s: working_dir %q must be absolute — a relative one resolves "+
					"against the agent's working directory, which is not a property of the project",
				ErrInvalidComposeProject,
				key,
				project.WorkingDir,
			)
		}

		if len(project.ConfigFiles) == 0 {
			return fmt.Errorf("%w: compose_projects.%s: config_files must name at least one file",
				ErrInvalidComposeProject, key)
		}

		err := validateProjectPaths(key, "config_files", project.ConfigFiles)
		if err != nil {
			return err
		}

		err = validateProjectPaths(key, "env_files", project.EnvFiles)
		if err != nil {
			return err
		}
	}

	return nil
}

// validateProjectPaths enforces the one-path-root policy at its earliest point: every configured
// path is relative, so it can only ever resolve beneath working_dir. An absolute entry is refused
// here rather than canonicalized and checked later — there is no branch in this design that accepts
// a path outside the project root.
func validateProjectPaths(key, field string, paths []string) error {
	for _, path := range paths {
		if path == "" {
			return fmt.Errorf("%w: compose_projects.%s: %s contains an empty entry",
				ErrInvalidComposeProject, key, field)
		}

		if filepath.IsAbs(path) {
			return fmt.Errorf(
				"%w: compose_projects.%s: %s entry %q must be relative to working_dir",
				ErrInvalidComposeProject, key, field, path,
			)
		}
	}

	return nil
}

func sortedKeys(projects map[string]ComposeProjectConfig) []string {
	keys := make([]string, 0, len(projects))
	for key := range projects {
		keys = append(keys, key)
	}

	sort.Strings(keys)

	return keys
}
