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
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/config"
)

func TestLoadAgent_Defaults(t *testing.T) {
	t.Parallel()

	cfg, err := config.LoadAgent("")
	if err != nil {
		t.Fatalf("LoadAgent: %v", err)
	}

	if cfg.Controller.URL != "ws://localhost:8080" {
		t.Errorf("default URL = %q, want ws://localhost:8080", cfg.Controller.URL)
	}

	if cfg.Controller.TLS.SkipVerify {
		t.Error("default TLS.SkipVerify should be false")
	}

	if cfg.Controller.TLS.CAFile != "" {
		t.Errorf("default TLS.CAFile = %q, want empty", cfg.Controller.TLS.CAFile)
	}
}

func TestLoadAgent_TLSFromYAML(t *testing.T) {
	t.Parallel()

	yaml := `
controller:
  url: "wss://controller.example.com"
  tls:
    ca_file: "/etc/runhold/ca.pem"
    skip_verify: false
`

	tmp := t.TempDir() + "/agent.yaml"

	err := writeFile(tmp, yaml)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.LoadAgent(tmp)
	if err != nil {
		t.Fatalf("LoadAgent: %v", err)
	}

	if cfg.Controller.TLS.CAFile != "/etc/runhold/ca.pem" {
		t.Errorf("TLS.CAFile = %q, want /etc/runhold/ca.pem", cfg.Controller.TLS.CAFile)
	}

	if cfg.Controller.TLS.SkipVerify {
		t.Error("TLS.SkipVerify should be false")
	}
}

func TestLoadAgent_TLSSkipVerify(t *testing.T) {
	t.Parallel()

	yaml := `
controller:
  tls:
    skip_verify: true
`

	tmp := t.TempDir() + "/agent.yaml"

	err := writeFile(tmp, yaml)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.LoadAgent(tmp)
	if err != nil {
		t.Fatalf("LoadAgent: %v", err)
	}

	if !cfg.Controller.TLS.SkipVerify {
		t.Error("TLS.SkipVerify should be true")
	}
}

func TestLoadAgent_ComposeProjects(t *testing.T) {
	t.Parallel()

	yaml := `
compose_projects:
  media:
    project_name: media
    working_dir: /srv/compose/media
    config_files: [compose.yaml, compose.prod.yaml]
    env_files: [.env]
    profiles: [gpu]
`

	tmp := t.TempDir() + "/agent.yaml"

	err := writeFile(tmp, yaml)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.LoadAgent(tmp)
	if err != nil {
		t.Fatalf("LoadAgent: %v", err)
	}

	project, ok := cfg.ComposeProjects["media"]
	if !ok {
		t.Fatalf("compose_projects = %v, want an entry keyed media", cfg.ComposeProjects)
	}

	if project.ProjectName != "media" || project.WorkingDir != "/srv/compose/media" {
		t.Errorf("project = %+v, want project_name media in /srv/compose/media", project)
	}

	if len(project.ConfigFiles) != 2 || project.ConfigFiles[0] != "compose.yaml" {
		t.Errorf("config_files = %v, want both files in order", project.ConfigFiles)
	}

	if len(project.EnvFiles) != 1 || project.EnvFiles[0] != ".env" {
		t.Errorf("env_files = %v, want [.env]", project.EnvFiles)
	}

	if len(project.Profiles) != 1 || project.Profiles[0] != "gpu" {
		t.Errorf("profiles = %v, want [gpu]", project.Profiles)
	}
}

func TestLoadAgent_DefaultsToNoComposeProjects(t *testing.T) {
	t.Parallel()

	// Compose refresh is opt-in per project: an agent that was never told about a project observes
	// it and refreshes nothing.
	cfg, err := config.LoadAgent("")
	if err != nil {
		t.Fatalf("LoadAgent: %v", err)
	}

	if len(cfg.ComposeProjects) != 0 {
		t.Errorf("compose_projects = %v, want none by default", cfg.ComposeProjects)
	}
}

// TestLoadAgent_RejectsUnusableComposeProjects checks each rule at load rather than at refresh
// time: an agent that started with a malformed entry has already advertised a capability it cannot
// honor, and the operator finds out while waiting on a refresh.
func TestLoadAgent_RejectsUnusableComposeProjects(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		yaml     string
		contains string
	}{
		{
			name: "no project name",
			yaml: `
compose_projects:
  media:
    working_dir: /srv/compose/media
    config_files: [compose.yaml]
`,
			contains: "project_name is required",
		},
		{
			// Two entries naming one project would each claim to describe it, and nothing decides
			// which one a refresh uses.
			name: "two entries claiming the same project",
			yaml: `
compose_projects:
  a:
    project_name: media
    working_dir: /srv/compose/a
    config_files: [compose.yaml]
  b:
    project_name: media
    working_dir: /srv/compose/b
    config_files: [compose.yaml]
`,
			contains: "already declared",
		},
		{
			// A relative working_dir resolves against wherever the agent happens to have been
			// started, which is not a property of the project.
			name: "a relative working_dir",
			yaml: `
compose_projects:
  media:
    project_name: media
    working_dir: compose/media
    config_files: [compose.yaml]
`,
			contains: "must be absolute",
		},
		{
			name: "no config files",
			yaml: `
compose_projects:
  media:
    project_name: media
    working_dir: /srv/compose/media
    config_files: []
`,
			contains: "at least one file",
		},
		{
			// The one-path-root policy at its earliest enforceable point: an absolute entry is
			// rejected here rather than canonicalized and checked later.
			name: "an absolute config file",
			yaml: `
compose_projects:
  media:
    project_name: media
    working_dir: /srv/compose/media
    config_files: [/etc/compose.yaml]
`,
			contains: "must be relative",
		},
		{
			name: "an absolute env file",
			yaml: `
compose_projects:
  media:
    project_name: media
    working_dir: /srv/compose/media
    config_files: [compose.yaml]
    env_files: [/etc/media.env]
`,
			contains: "must be relative",
		},
		{
			name: "an empty path entry",
			yaml: `
compose_projects:
  media:
    project_name: media
    working_dir: /srv/compose/media
    config_files: [compose.yaml, ""]
`,
			contains: "empty entry",
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			tmp := t.TempDir() + "/agent.yaml"

			err := writeFile(tmp, testCase.yaml)
			if err != nil {
				t.Fatal(err)
			}

			_, err = config.LoadAgent(tmp)
			if err == nil {
				t.Fatal("LoadAgent accepted a compose project it cannot use")
			}

			if !strings.Contains(err.Error(), testCase.contains) {
				t.Errorf("error %q does not mention %q, so an operator is not told what to change",
					err, testCase.contains)
			}
		})
	}
}

func writeFile(path, content string) error {
	err := os.WriteFile(path, []byte(content), 0o600)
	if err != nil {
		return fmt.Errorf("write file %q: %w", path, err)
	}

	return nil
}

func TestLoadAgent_HeartbeatIntervalDefault(t *testing.T) {
	t.Parallel()

	cfg, err := config.LoadAgent("")
	if err != nil {
		t.Fatalf("LoadAgent: %v", err)
	}

	if cfg.Controller.HeartbeatInterval != 30*time.Second {
		t.Errorf("default controller.heartbeat_interval = %s, want 30s",
			cfg.Controller.HeartbeatInterval)
	}
}

func TestLoadAgent_HeartbeatIntervalFromYAML(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir() + "/agent.yaml"

	err := writeFile(tmp, "controller:\n  heartbeat_interval: 15s\n")
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.LoadAgent(tmp)
	if err != nil {
		t.Fatalf("LoadAgent: %v", err)
	}

	if cfg.Controller.HeartbeatInterval != 15*time.Second {
		t.Errorf("controller.heartbeat_interval = %s, want 15s",
			cfg.Controller.HeartbeatInterval)
	}
}

// TestLoadAgent_HeartbeatIntervalBelowFloorRejected: refused at load rather than clamped, so an
// operator who wrote a value learns it was not accepted instead of running at a cadence nobody chose.
func TestLoadAgent_HeartbeatIntervalBelowFloorRejected(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir() + "/agent.yaml"

	err := writeFile(tmp, "controller:\n  heartbeat_interval: 1s\n")
	if err != nil {
		t.Fatal(err)
	}

	_, err = config.LoadAgent(tmp)
	if err == nil {
		t.Fatal("LoadAgent: want error for a heartbeat interval below the floor, got nil")
	}
}

func TestLoadAgent_DiskIntervalDefault(t *testing.T) {
	t.Parallel()

	cfg, err := config.LoadAgent("")
	if err != nil {
		t.Fatalf("LoadAgent: %v", err)
	}

	if cfg.Telemetry.DiskInterval != 10*time.Minute {
		t.Errorf("default telemetry.disk_interval = %s, want 10m", cfg.Telemetry.DiskInterval)
	}
}

// TestLoadAgent_DiskIntervalZeroDisables: 0 is an operator saying "do not sample", which is a
// different statement from "sample as fast as possible" -- so it is accepted rather than refused by
// the floor, and the agent then reports no reading at all.
func TestLoadAgent_DiskIntervalZeroDisables(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir() + "/agent.yaml"

	err := writeFile(tmp, "telemetry:\n  disk_interval: 0\n")
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.LoadAgent(tmp)
	if err != nil {
		t.Fatalf("LoadAgent: %v", err)
	}

	if cfg.Telemetry.DiskInterval != 0 {
		t.Errorf("telemetry.disk_interval = %s, want 0 (disabled)", cfg.Telemetry.DiskInterval)
	}
}

// TestLoadAgent_DiskIntervalBelowFloorRejected: a sample costs a statfs plus a full `docker system
// df`, and it answers a question that moves on the timescale of an image pull. Refused at load
// rather than clamped, like every other cadence here.
func TestLoadAgent_DiskIntervalBelowFloorRejected(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir() + "/agent.yaml"

	err := writeFile(tmp, "telemetry:\n  disk_interval: 10s\n")
	if err != nil {
		t.Fatal(err)
	}

	_, err = config.LoadAgent(tmp)
	if err == nil {
		t.Fatal("LoadAgent: want error for a disk interval below the floor, got nil")
	}
}

func TestLoadAgent_VolumeIntervalDefault(t *testing.T) {
	t.Parallel()

	cfg, err := config.LoadAgent("")
	if err != nil {
		t.Fatalf("LoadAgent: %v", err)
	}

	if cfg.Telemetry.VolumeInterval != 6*time.Hour {
		t.Errorf("default telemetry.volume_interval = %s, want 6h", cfg.Telemetry.VolumeInterval)
	}
}

// TestLoadAgent_VolumeInterval covers what volume_interval accepts: zero turns the engine's estimate
// off, a negative value is refused whatever disk_interval is, and a positive value shorter than a
// non-zero disk_interval is refused rather than clamped.
func TestLoadAgent_VolumeInterval(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		yaml    string
		wantErr bool
		want    time.Duration
	}{
		{name: "zero disables the estimate", yaml: "  volume_interval: 0\n", want: 0},
		{
			name: "equal to disk_interval",
			yaml: "  disk_interval: 10m\n  volume_interval: 10m\n",
			want: 10 * time.Minute,
		},
		{
			name:    "below disk_interval is refused",
			yaml:    "  disk_interval: 10m\n  volume_interval: 5m\n",
			wantErr: true,
		},
		{
			name:    "negative with disk sampling on is refused",
			yaml:    "  disk_interval: 10m\n  volume_interval: -1h\n",
			wantErr: true,
		},
		{
			name:    "negative with disk sampling off is refused",
			yaml:    "  disk_interval: 0\n  volume_interval: -1h\n",
			wantErr: true,
		},
		{
			name: "any positive value with disk sampling off",
			yaml: "  disk_interval: 0\n  volume_interval: 1m\n",
			want: time.Minute,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			tmp := t.TempDir() + "/agent.yaml"

			err := writeFile(tmp, "telemetry:\n"+tc.yaml)
			if err != nil {
				t.Fatal(err)
			}

			cfg, err := config.LoadAgent(tmp)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("LoadAgent: want an error for %q, got nil", tc.yaml)
				}

				if !strings.Contains(err.Error(), "telemetry.volume_interval") {
					t.Errorf("error %q does not name telemetry.volume_interval", err)
				}

				return
			}

			if err != nil {
				t.Fatalf("LoadAgent: %v", err)
			}

			if cfg.Telemetry.VolumeInterval != tc.want {
				t.Errorf(
					"telemetry.volume_interval = %s, want %s",
					cfg.Telemetry.VolumeInterval,
					tc.want,
				)
			}
		})
	}
}
