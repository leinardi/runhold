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
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/config"
)

func TestLoad_TerminalDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if !cfg.Terminal.Enabled {
		t.Error("default Terminal.Enabled should be true")
	}

	wantShells := []string{"/bin/bash", "/bin/sh"}
	if len(cfg.Terminal.DefaultShells) != len(wantShells) {
		t.Fatalf("default DefaultShells = %v, want %v", cfg.Terminal.DefaultShells, wantShells)
	}

	for i, shell := range wantShells {
		if cfg.Terminal.DefaultShells[i] != shell {
			t.Errorf("DefaultShells[%d] = %q, want %q", i, cfg.Terminal.DefaultShells[i], shell)
		}
	}

	if cfg.Terminal.MaxIdle != 30*time.Minute {
		t.Errorf("default MaxIdle = %v, want 30m", cfg.Terminal.MaxIdle)
	}

	if cfg.Terminal.MaxSessionLifetime != 4*time.Hour {
		t.Errorf("default MaxSessionLifetime = %v, want 4h", cfg.Terminal.MaxSessionLifetime)
	}

	if !cfg.Terminal.RequireReauth {
		t.Error("default Terminal.RequireReauth should be true")
	}

	if !cfg.Terminal.RecordMetadata {
		t.Error("default Terminal.RecordMetadata should be true")
	}
}

func TestLoad_TerminalYAMLOverride(t *testing.T) {
	t.Parallel()

	yamlCfg := `
terminal:
  enabled: false
  max_session_lifetime: 1h
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeFile(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(tmp)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Terminal.Enabled {
		t.Error("Terminal.Enabled should be false")
	}

	if cfg.Terminal.MaxSessionLifetime != time.Hour {
		t.Errorf("MaxSessionLifetime = %v, want 1h", cfg.Terminal.MaxSessionLifetime)
	}
}

// TestLoad_TerminalDefaultShellsEnvOverride exercises koanf's env-provider slice parsing
// (mapstructure WeaklyTypedInput splits a comma-separated string into []string): the terminal
// config's default_shells is the only []string field in Config, so this is the one place that
// path can silently regress.
func TestLoad_MaintenanceDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Maintenance.Timezone != "UTC" {
		t.Errorf("default Maintenance.Timezone = %q, want UTC", cfg.Maintenance.Timezone)
	}

	if cfg.Maintenance.DigestRefresh.Enabled {
		t.Error("default DigestRefresh.Enabled should be false")
	}

	if cfg.Maintenance.DigestRefresh.Schedule != "0 4 * * *" {
		t.Errorf(
			"default DigestRefresh.Schedule = %q, want \"0 4 * * *\"",
			cfg.Maintenance.DigestRefresh.Schedule,
		)
	}

	if cfg.Maintenance.DigestRefresh.Concurrency != 1 {
		t.Errorf(
			"default DigestRefresh.Concurrency = %d, want 1",
			cfg.Maintenance.DigestRefresh.Concurrency,
		)
	}

	if !cfg.Maintenance.DigestRefresh.Targets.SwarmServices.Enabled {
		t.Error("default Targets.SwarmServices.Enabled should be true")
	}

	if cfg.Maintenance.DigestRefresh.Targets.ComposeContainers.Enabled {
		t.Error("default Targets.ComposeContainers.Enabled should be false")
	}

	if cfg.Maintenance.ImageScan.Mode != config.ImageScanModeMonitorOnly {
		t.Errorf(
			"default ImageScan.Mode = %q, want %q",
			cfg.Maintenance.ImageScan.Mode,
			config.ImageScanModeMonitorOnly,
		)
	}
}

func TestLoad_MaintenanceInvalidCron(t *testing.T) {
	t.Parallel()

	yamlCfg := `
maintenance:
  digest_refresh:
    schedule: "not a cron expression"
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeFile(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	_, err = config.Load(tmp)
	if err == nil {
		t.Fatal("Load: want error for invalid cron schedule, got nil")
	}
}

func TestLoad_MaintenanceInvalidTimezone(t *testing.T) {
	t.Parallel()

	yamlCfg := `
maintenance:
  timezone: "Not/A_Zone"
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeFile(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	_, err = config.Load(tmp)
	if err == nil {
		t.Fatal("Load: want error for invalid timezone, got nil")
	}
}

func TestLoad_MaintenanceEmptyTimezoneNormalizesToUTC(t *testing.T) {
	t.Parallel()

	yamlCfg := `
maintenance:
  timezone: ""
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeFile(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(tmp)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Maintenance.Timezone != "UTC" {
		t.Errorf("Maintenance.Timezone = %q, want normalized \"UTC\"", cfg.Maintenance.Timezone)
	}
}

func TestLoad_MaintenanceSwarmServicesDisabledRejected(t *testing.T) {
	t.Parallel()

	yamlCfg := `
maintenance:
  digest_refresh:
    targets:
      swarm_services:
        enabled: false
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeFile(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	_, err = config.Load(tmp)
	if err == nil {
		t.Fatal("Load: want error for swarm_services.enabled=false, got nil")
	}
}

func TestLoad_MaintenanceComposeTargetsRejected(t *testing.T) {
	t.Parallel()

	yamlCfg := `
maintenance:
  digest_refresh:
    targets:
      compose_containers:
        enabled: true
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeFile(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	_, err = config.Load(tmp)
	if err == nil {
		t.Fatal("Load: want error for compose_containers.enabled=true, got nil")
	}
}

func TestLoad_MaintenanceInvalidScanMode(t *testing.T) {
	t.Parallel()

	yamlCfg := `
maintenance:
  image_scan:
    mode: "aggressive"
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeFile(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	_, err = config.Load(tmp)
	if err == nil {
		t.Fatal("Load: want error for invalid image_scan.mode, got nil")
	}
}

func TestLoad_MaintenanceScheduleEnvOverride(t *testing.T) {
	t.Setenv("RUNHOLD_MAINTENANCE__DIGEST_REFRESH__SCHEDULE", "*/5 * * * *")

	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Maintenance.DigestRefresh.Schedule != "*/5 * * * *" {
		t.Errorf(
			"DigestRefresh.Schedule = %q, want \"*/5 * * * *\"",
			cfg.Maintenance.DigestRefresh.Schedule,
		)
	}
}

func TestLoad_TerminalDefaultShellsEnvOverride(t *testing.T) {
	t.Setenv("RUNHOLD_TERMINAL__DEFAULT_SHELLS", "/bin/ash,/bin/dash")

	cfg, err := config.Load("")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	want := []string{"/bin/ash", "/bin/dash"}
	if len(cfg.Terminal.DefaultShells) != len(want) {
		t.Fatalf("DefaultShells = %v, want %v", cfg.Terminal.DefaultShells, want)
	}

	for i, shell := range want {
		if cfg.Terminal.DefaultShells[i] != shell {
			t.Errorf("DefaultShells[%d] = %q, want %q", i, cfg.Terminal.DefaultShells[i], shell)
		}
	}
}
