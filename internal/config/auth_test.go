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

package config_test

import (
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/config"
)

// validAuthYAML is a minimal auth section that passes validation. auth.mode has no default, so
// every controller fixture needs one; local_admin is used rather than none so the fixture adds no
// Warnings() entry of its own to the tests that count them.
const validAuthYAML = "auth:\n" +
	"  mode: local_admin\n" +
	"  local_admin:\n" +
	"    password_file: /run/secrets/runhold_admin_password\n"

// writeControllerConfig writes a controller config file whose auth section is valid, followed by
// content.
func writeControllerConfig(path, content string) error {
	return writeFile(path, validAuthYAML+content)
}

// loadDefaults loads the built-in defaults plus a valid auth section — the smallest config that
// passes validation.
func loadDefaults(t *testing.T) (*config.Config, error) {
	t.Helper()

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, "")
	if err != nil {
		t.Fatal(err)
	}

	return loadFile(tmp)
}

// loadYAML writes content verbatim, with no auth section added, and loads it.
func loadYAML(t *testing.T, content string) (*config.Config, error) {
	t.Helper()

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeFile(tmp, content)
	if err != nil {
		t.Fatal(err)
	}

	return loadFile(tmp)
}

// loadFile is config.Load with the error wrapped for the helpers above.
func loadFile(path string) (*config.Config, error) {
	cfg, err := config.Load(path)
	if err != nil {
		return nil, fmt.Errorf("load %q: %w", path, err)
	}

	return cfg, nil
}

func TestLoad_AuthModeEmptyIsRejected(t *testing.T) {
	t.Parallel()

	_, err := loadYAML(t, "server:\n  addr: \":8080\"\n")
	if err == nil {
		t.Fatal("Load with no auth.mode = nil error, want failure")
	}

	if !strings.Contains(err.Error(), "auth.mode: must be set") {
		t.Errorf("Load error = %q, want it to say auth.mode must be set", err)
	}
}

func TestLoad_AuthModeUnknownIsRejected(t *testing.T) {
	t.Parallel()

	_, err := loadYAML(t, "auth:\n  mode: oidc\n")
	if err == nil {
		t.Fatal("Load with auth.mode oidc = nil error, want failure")
	}

	if !strings.Contains(err.Error(), `auth.mode "oidc"`) {
		t.Errorf("Load error = %q, want it to name the unknown mode", err)
	}
}

func TestLoad_AuthModeNoneIsAcceptedWithWarning(t *testing.T) {
	t.Parallel()

	cfg, err := loadYAML(t, "auth:\n  mode: none\n")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Auth.Mode != config.AuthModeNone {
		t.Fatalf("Auth.Mode = %q, want %q", cfg.Auth.Mode, config.AuthModeNone)
	}

	warnings := cfg.Warnings()
	if len(warnings) != 1 || !strings.Contains(warnings[0], "auth.mode is none") {
		t.Errorf("Warnings() = %v, want exactly the auth.mode none warning", warnings)
	}
}

func TestLoad_MissingConfigFileIsAnError(t *testing.T) {
	t.Parallel()

	_, err := config.Load(t.TempDir() + "/does-not-exist.yaml")
	if err == nil {
		t.Fatal("Load of a missing file = nil error, want failure")
	}

	if !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Load error = %v, want it to wrap fs.ErrNotExist", err)
	}
}

// TestLoad_EmptyPathNeedsAuthModeFromEnv pins that Load("") keeps working for env-only
// configuration, and that it is the env var, not a default, that satisfies auth.mode.
func TestLoad_EmptyPathNeedsAuthModeFromEnv(t *testing.T) {
	t.Setenv("RUNHOLD_AUTH__MODE", "")

	_, err := config.Load("")
	if err == nil {
		t.Fatal(`Load("") with no RUNHOLD_AUTH__MODE = nil error, want failure`)
	}

	t.Setenv("RUNHOLD_AUTH__MODE", config.AuthModeNone)

	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf(`Load("") with RUNHOLD_AUTH__MODE=none: %v`, err)
	}

	if cfg.Auth.Mode != config.AuthModeNone {
		t.Errorf("Auth.Mode = %q, want %q", cfg.Auth.Mode, config.AuthModeNone)
	}
}

// TestLoad_TrustedProxiesFromEnv pins that the list can be set from the environment as a
// comma-separated value, like the other slice-typed key.
func TestLoad_TrustedProxiesFromEnv(t *testing.T) {
	t.Setenv("RUNHOLD_AUTH__MODE", config.AuthModeNone)
	t.Setenv("RUNHOLD_SERVER__TRUSTED_PROXIES", "10.0.0.0/24,fd00::/64")

	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	want := []string{"10.0.0.0/24", "fd00::/64"}
	if strings.Join(cfg.Server.TrustedProxies, ",") != strings.Join(want, ",") {
		t.Errorf("TrustedProxies = %v, want %v", cfg.Server.TrustedProxies, want)
	}

	if got := len(cfg.Server.TrustedProxyPrefixes()); got != len(want) {
		t.Errorf("TrustedProxyPrefixes() has %d entries, want %d", got, len(want))
	}
}

// A map key set from the environment is the operator's data — an actor, a label key, a project
// name — and keeps its case, while the path above it and any field below it are lowercased.
func TestLoad_EnvMapKeysKeepTheirCase(t *testing.T) {
	t.Setenv("RUNHOLD_AUTH__MODE", config.AuthModeReverseProxy)
	t.Setenv("RUNHOLD_SERVER__TRUSTED_PROXIES", "10.0.0.0/8")
	t.Setenv("RUNHOLD_AUTH__REVERSE_PROXY__ROLE_MAP__Alice", "admin")
	t.Setenv(
		"RUNHOLD_MAINTENANCE__DIGEST_REFRESH__TARGETS__SWARM_SERVICES__INCLUDE_LABELS__Com_Example_Tier",
		"Gold",
	)
	t.Setenv("RUNHOLD_MAINTENANCE__PRUNE__TARGETS__EXCLUDE_LABELS__Node_Class", "edge")

	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if got := cfg.Auth.ReverseProxy.RoleMap; got["Alice"] != "admin" || got["alice"] != "" {
		t.Errorf("RoleMap = %v, want the key Alice as written", got)
	}

	include := cfg.Maintenance.DigestRefresh.Targets.SwarmServices.IncludeLabels
	if include["Com_Example_Tier"] != "Gold" {
		t.Errorf("IncludeLabels = %v, want Com_Example_Tier=Gold", include)
	}

	if exclude := cfg.Maintenance.Prune.Targets.ExcludeLabels; exclude["Node_Class"] != "edge" {
		t.Errorf("ExcludeLabels = %v, want Node_Class=edge", exclude)
	}
}

// A Compose project name set from the environment keeps its case; the fields under it are
// lowercased, so they merge with the same fields written in the file.
func TestLoadAgent_EnvComposeProjectKeyKeepsItsCase(t *testing.T) {
	t.Setenv("RUNHOLD_COMPOSE_PROJECTS__MediaStack__PROJECT_NAME", "media")
	t.Setenv("RUNHOLD_COMPOSE_PROJECTS__MediaStack__WORKING_DIR", "/srv/media")
	t.Setenv("RUNHOLD_COMPOSE_PROJECTS__MediaStack__CONFIG_FILES", "compose.yaml")

	cfg, err := config.LoadAgent("")
	if err != nil {
		t.Fatalf("LoadAgent: %v", err)
	}

	project, ok := cfg.ComposeProjects["MediaStack"]
	if !ok || len(cfg.ComposeProjects) != 1 {
		t.Fatalf("ComposeProjects = %+v, want the one key MediaStack", cfg.ComposeProjects)
	}

	if project.ProjectName != "media" || project.WorkingDir != "/srv/media" {
		t.Errorf("project = %+v, want project_name media and working_dir /srv/media", project)
	}
}

func TestLoad_AuthModeRequiredFields(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		yamlCfg string
		wantErr string
	}{
		{
			name:    "LocalAdminWithoutPasswordFile",
			yamlCfg: "auth:\n  mode: local_admin\n",
			wantErr: "auth.local_admin.password_file: required",
		},
		{
			name:    "APITokensWithoutTokens",
			yamlCfg: "auth:\n  mode: api_tokens\n",
			wantErr: "auth.api_tokens: at least one token",
		},
		{
			name: "APITokenWithoutName",
			yamlCfg: "auth:\n  mode: api_tokens\n  api_tokens:\n" +
				"    - role: admin\n      token_file: /run/secrets/t\n",
			wantErr: "auth.api_tokens[0].name",
		},
		{
			name: "APITokenWithoutTokenFile",
			yamlCfg: "auth:\n  mode: api_tokens\n  api_tokens:\n" +
				"    - name: ci\n      role: admin\n",
			wantErr: "auth.api_tokens[0].token_file",
		},
		{
			name: "APITokenWithUnknownRole",
			yamlCfg: "auth:\n  mode: api_tokens\n  api_tokens:\n" +
				"    - name: ci\n      role: owner\n      token_file: /run/secrets/t\n",
			wantErr: `auth.api_tokens[0].role "owner"`,
		},
		{
			name: "ReverseProxyRoleMapWithUnknownRole",
			yamlCfg: "server:\n  trusted_proxies: [10.0.0.0/24]\n" +
				"auth:\n  mode: reverse_proxy\n  reverse_proxy:\n" +
				"    role_map:\n      alice: superuser\n",
			wantErr: `role_map["alice"] "superuser"`,
		},
		{
			name:    "ReverseProxyWithoutTrustedProxies",
			yamlCfg: "auth:\n  mode: reverse_proxy\n",
			wantErr: "server.trusted_proxies: required when auth.mode is reverse_proxy",
		},
		{
			name:    "TrustedProxyNotACIDR",
			yamlCfg: "server:\n  trusted_proxies: [10.0.0.1]\nauth:\n  mode: none\n",
			wantErr: `server.trusted_proxies[0] "10.0.0.1": must be a CIDR network`,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			_, err := loadYAML(t, tc.yamlCfg)
			if err == nil {
				t.Fatalf("Load(%q) = nil error, want failure", tc.yamlCfg)
			}

			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("Load error = %q, want it to mention %q", err, tc.wantErr)
			}
		})
	}
}

func TestLoad_AuthModeValidConfigs(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"ReverseProxy": "server:\n  trusted_proxies: [10.0.0.0/24]\n" +
			"auth:\n  mode: reverse_proxy\n  reverse_proxy:\n" +
			"    role_map:\n      alice: admin\n      bob: viewer\n",
		"LocalAdmin": validAuthYAML,
		"APITokens": "auth:\n  mode: api_tokens\n  api_tokens:\n" +
			"    - name: ci\n      role: viewer\n      token_file: /run/secrets/t\n",
	}

	for name, yamlCfg := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			_, err := loadYAML(t, yamlCfg)
			if err != nil {
				t.Errorf("Load: %v", err)
			}
		})
	}
}
