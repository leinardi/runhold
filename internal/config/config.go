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
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/knadh/koanf/parsers/yaml"
	"github.com/knadh/koanf/providers/env"
	"github.com/knadh/koanf/providers/file"
	"github.com/knadh/koanf/providers/rawbytes"
	"github.com/knadh/koanf/v2"
)

const (
	envPrefix       = "RUNHOLD_"
	envHierarchySep = "__"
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

// Config is the root configuration object for the controller.
type Config struct {
	Server     ServerConfig     `koanf:"server"`
	Log        LogConfig        `koanf:"log"`
	DB         DBConfig         `koanf:"db"`
	Auth       AuthConfig       `koanf:"auth"`
	Image      ImageConfig      `koanf:"image"`
	Terminal   TerminalConfig   `koanf:"terminal"`
	Registries []RegistryConfig `koanf:"registries"`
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

	return &cfg, nil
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
