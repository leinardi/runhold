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
