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
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/config"
)

func TestLoad_TerminalDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := loadDefaults(t)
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

	if cfg.Terminal.MaxSessions != 32 {
		t.Errorf("default MaxSessions = %d, want 32", cfg.Terminal.MaxSessions)
	}

	if cfg.Terminal.MaxSessionsPerOwner != 8 {
		t.Errorf("default MaxSessionsPerOwner = %d, want 8", cfg.Terminal.MaxSessionsPerOwner)
	}

	if cfg.Terminal.MaxSessionsPerAgent != 8 {
		t.Errorf("default MaxSessionsPerAgent = %d, want 8", cfg.Terminal.MaxSessionsPerAgent)
	}

	// The default config is otherwise quiet, but it does turn on two terminal policy keys the
	// controller does not implement, and that claim is exactly what the warning exists to correct.
	warnings := cfg.Warnings()
	if len(warnings) != 1 {
		t.Fatalf("default config warnings = %v, want exactly the unenforced terminal policy one",
			warnings)
	}

	if !strings.Contains(warnings[0], "terminal.require_reauth and terminal.record_metadata") {
		t.Errorf("warning = %q, want it to name both unenforced keys", warnings[0])
	}
}

// TestLoad_TerminalValidation pins the terminal policy rules that keep an unenforceable
// configuration from starting the controller. Each case is a single field away from the defaults,
// so a failure names the rule that regressed rather than the whole section.
func TestLoad_TerminalValidation(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		yamlCfg string
		wantErr string
	}{
		{
			name:    "negative max_idle rejected",
			yamlCfg: "terminal:\n  max_idle: -1s\n",
			wantErr: "terminal.max_idle",
		},
		{
			name:    "negative max_session_lifetime rejected",
			yamlCfg: "terminal:\n  max_session_lifetime: -1m\n",
			wantErr: "terminal.max_session_lifetime",
		},
		{
			name:    "empty default_shells rejected when enabled",
			yamlCfg: "terminal:\n  enabled: true\n  default_shells: []\n",
			wantErr: "terminal.default_shells",
		},
		{
			name:    "blank shell entry rejected",
			yamlCfg: "terminal:\n  default_shells: [\"/bin/sh\", \"  \"]\n",
			wantErr: "terminal.default_shells[1]",
		},
		{
			name:    "zero max_sessions rejected",
			yamlCfg: "terminal:\n  max_sessions: 0\n",
			wantErr: "terminal.max_sessions",
		},
		{
			name:    "negative max_sessions_per_owner rejected",
			yamlCfg: "terminal:\n  max_sessions_per_owner: -1\n",
			wantErr: "terminal.max_sessions_per_owner",
		},
		{
			name:    "zero max_sessions_per_agent rejected",
			yamlCfg: "terminal:\n  max_sessions_per_agent: 0\n",
			wantErr: "terminal.max_sessions_per_agent",
		},
		{
			name:    "per-owner above global rejected",
			yamlCfg: "terminal:\n  max_sessions: 4\n  max_sessions_per_owner: 5\n",
			wantErr: "must not exceed terminal.max_sessions 4",
		},
		{
			name:    "per-agent above global rejected",
			yamlCfg: "terminal:\n  max_sessions: 4\n  max_sessions_per_agent: 5\n",
			wantErr: "must not exceed terminal.max_sessions 4",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			tmp := t.TempDir() + "/runhold.yaml"

			err := writeControllerConfig(tmp, tc.yamlCfg)
			if err != nil {
				t.Fatal(err)
			}

			_, err = config.Load(tmp)
			if err == nil {
				t.Fatalf("Load(%q) = nil error, want failure", tc.yamlCfg)
			}

			if !strings.Contains(err.Error(), tc.wantErr) {
				t.Errorf("Load error = %q, want it to mention %q", err, tc.wantErr)
			}
		})
	}
}

// TestLoad_TerminalZeroDurationsAccepted pins that 0 means "no bound" rather than "expire
// immediately", and that turning both bounds off is a warning rather than a load failure.
func TestLoad_TerminalZeroDurationsAccepted(t *testing.T) {
	t.Parallel()

	// The two policy keys are off so the warning count below is about the bounds alone.
	yamlCfg := `
terminal:
  max_idle: 0
  max_session_lifetime: 0
  require_reauth: false
  record_metadata: false
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(tmp)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Terminal.MaxIdle != 0 || cfg.Terminal.MaxSessionLifetime != 0 {
		t.Fatalf("MaxIdle = %v, MaxSessionLifetime = %v, want both 0",
			cfg.Terminal.MaxIdle, cfg.Terminal.MaxSessionLifetime)
	}

	warnings := cfg.Warnings()
	if len(warnings) != 1 {
		t.Fatalf("Warnings() = %v, want exactly one", warnings)
	}

	if !strings.Contains(warnings[0], "terminal.max_idle") {
		t.Errorf("warning = %q, want it to name terminal.max_idle", warnings[0])
	}
}

// TestLoad_TerminalDisabledSkipsShellAndWarning pins that an operator who has turned terminals off
// is not held to the shell list, and is warned about neither bounds nor an unenforced policy that
// cannot apply — the policy keys are left at their warning-carrying defaults on purpose.
func TestLoad_TerminalDisabledSkipsShellAndWarning(t *testing.T) {
	t.Parallel()

	yamlCfg := `
terminal:
  enabled: false
  default_shells: []
  max_idle: 0
  max_session_lifetime: 0
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(tmp)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if len(cfg.Warnings()) != 0 {
		t.Errorf("Warnings() = %v, want none when terminal is disabled", cfg.Warnings())
	}
}

// TestLoad_UnenforcedTerminalPolicyWarning pins that the controller says out loud which of the two
// accepted-but-unimplemented terminal policy keys a deployment is relying on. The keys load and
// validate like any other, so the warning is the only thing standing between an operator and the
// assumption that re-authentication or session metadata recording is happening.
func TestLoad_UnenforcedTerminalPolicyWarning(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name  string
		yaml  string
		named []string
	}{
		{
			name:  "both at their true defaults",
			yaml:  "terminal:\n  enabled: true\n",
			named: []string{"terminal.require_reauth", "terminal.record_metadata"},
		},
		{
			name:  "only require_reauth",
			yaml:  "terminal:\n  require_reauth: true\n  record_metadata: false\n",
			named: []string{"terminal.require_reauth"},
		},
		{
			name:  "only record_metadata",
			yaml:  "terminal:\n  require_reauth: false\n  record_metadata: true\n",
			named: []string{"terminal.record_metadata"},
		},
		{
			name: "neither",
			yaml: "terminal:\n  require_reauth: false\n  record_metadata: false\n",
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			tmp := t.TempDir() + "/runhold.yaml"

			err := writeControllerConfig(tmp, testCase.yaml)
			if err != nil {
				t.Fatal(err)
			}

			cfg, err := config.Load(tmp)
			if err != nil {
				t.Fatalf("Load: %v", err)
			}

			warnings := cfg.Warnings()
			if len(testCase.named) == 0 {
				if len(warnings) != 0 {
					t.Fatalf("Warnings() = %v, want none once both keys are off", warnings)
				}

				return
			}

			if len(warnings) != 1 {
				t.Fatalf("Warnings() = %v, want exactly the unenforced terminal policy one",
					warnings)
			}

			for _, key := range testCase.named {
				if !strings.Contains(warnings[0], key) {
					t.Errorf("warning = %q, want it to name %s", warnings[0], key)
				}
			}

			// And not the key that is off: an operator who turned one of them off must not be
			// told they are still relying on it.
			for _, key := range []string{"terminal.require_reauth", "terminal.record_metadata"} {
				if slices.Contains(testCase.named, key) {
					continue
				}

				if strings.Contains(warnings[0], key) {
					t.Errorf("warning = %q, want it to leave out the disabled %s",
						warnings[0], key)
				}
			}

			if !strings.Contains(warnings[0], "not enforced") {
				t.Errorf("warning = %q, want it to say the key is not enforced", warnings[0])
			}
		})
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

	err := writeControllerConfig(tmp, yamlCfg)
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

	cfg, err := loadDefaults(t)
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

	err := writeControllerConfig(tmp, yamlCfg)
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

	err := writeControllerConfig(tmp, yamlCfg)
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

	err := writeControllerConfig(tmp, yamlCfg)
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

// TestLoad_MaintenanceDigestRefreshTargetKinds: both kinds are supported now, so what the config
// has to establish is that the job has something to act on — not that one particular kind is on.
//
// The rule this replaces was two independent checks, each written when the other kind did not
// exist, and together they made a Compose-only deployment impossible to configure: one refused
// Compose targets outright, the other demanded Swarm services specifically. Neither of those is a
// statement anyone would write on purpose today.
func TestLoad_MaintenanceDigestRefreshTargetKinds(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name      string
		swarm     bool
		compose   bool
		wantError bool
	}{
		{name: "swarm only", swarm: true},
		{name: "compose only", compose: true},
		{name: "both kinds", swarm: true, compose: true},
		{
			// Refused rather than allowed to run empty: a job with nothing to act on succeeds on
			// every tick while doing nothing, which is the shape of a maintenance job an operator
			// believes is keeping their images current.
			name:      "neither kind",
			wantError: true,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()

			yamlCfg := fmt.Sprintf(`
maintenance:
  digest_refresh:
    targets:
      swarm_services:
        enabled: %t
      compose_containers:
        enabled: %t
`, testCase.swarm, testCase.compose)

			tmp := t.TempDir() + "/runhold.yaml"

			err := writeControllerConfig(tmp, yamlCfg)
			if err != nil {
				t.Fatal(err)
			}

			cfg, err := config.Load(tmp)

			if testCase.wantError {
				if err == nil {
					t.Fatal("Load: want an error for a job with no target kind, got nil")
				}

				return
			}

			if err != nil {
				t.Fatalf("Load: %v", err)
			}

			targets := cfg.Maintenance.DigestRefresh.Targets
			if targets.SwarmServices.Enabled != testCase.swarm ||
				targets.ComposeContainers.Enabled != testCase.compose {
				t.Errorf("targets = swarm:%t compose:%t, want swarm:%t compose:%t",
					targets.SwarmServices.Enabled, targets.ComposeContainers.Enabled,
					testCase.swarm, testCase.compose)
			}
		})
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

	err := writeControllerConfig(tmp, yamlCfg)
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

	cfg, err := loadDefaults(t)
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

	cfg, err := loadDefaults(t)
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

func TestLoad_PruneDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := loadDefaults(t)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Maintenance.Prune.Enabled {
		t.Error("default Prune.Enabled should be false")
	}

	if cfg.Maintenance.Prune.Schedule != "30 4 * * 0" {
		t.Errorf("default Prune.Schedule = %q, want \"30 4 * * 0\"", cfg.Maintenance.Prune.Schedule)
	}

	if !cfg.Maintenance.Prune.Targets.IsAll() {
		t.Errorf("default Prune.Targets.Nodes = %v, want all", cfg.Maintenance.Prune.Targets.Nodes)
	}

	if cfg.Maintenance.Prune.Policy.Until != 168*time.Hour {
		t.Errorf("default Prune.Policy.Until = %v, want 168h", cfg.Maintenance.Prune.Policy.Until)
	}

	if cfg.Maintenance.Prune.Policy.Volumes {
		t.Error("default Prune.Policy.Volumes should be false")
	}

	if cfg.Maintenance.Prune.ConcurrencyPerNode != 1 {
		t.Errorf(
			"default Prune.ConcurrencyPerNode = %d, want 1",
			cfg.Maintenance.Prune.ConcurrencyPerNode,
		)
	}

	if cfg.Maintenance.Prune.Jitter != 5*time.Minute {
		t.Errorf("default Prune.Jitter = %v, want 5m", cfg.Maintenance.Prune.Jitter)
	}
}

func TestLoad_PruneInvalidCron(t *testing.T) {
	t.Parallel()

	yamlCfg := `
maintenance:
  prune:
    schedule: "not a cron expression"
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	_, err = config.Load(tmp)
	if err == nil {
		t.Fatal("Load: want error for invalid prune cron schedule, got nil")
	}
}

func TestLoad_PruneVolumesWithoutAcknowledgementRejected(t *testing.T) {
	t.Parallel()

	yamlCfg := `
maintenance:
  prune:
    policy:
      volumes: true
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	_, err = config.Load(tmp)
	if err == nil {
		t.Fatal("Load: want error for volumes=true without acknowledgement, got nil")
	}
}

func TestLoad_PruneVolumesWithWrongAcknowledgementRejected(t *testing.T) {
	t.Parallel()

	yamlCfg := `
maintenance:
  prune:
    policy:
      volumes: true
      volume_prune_acknowledgement: "yes please"
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	_, err = config.Load(tmp)
	if err == nil {
		t.Fatal("Load: want error for a wrong acknowledgement string, got nil")
	}
}

func TestLoad_PruneVolumesWithAcknowledgementAccepted(t *testing.T) {
	t.Parallel()

	yamlCfg := `
maintenance:
  prune:
    policy:
      volumes: true
      volume_prune_acknowledgement: "I_UNDERSTAND_THIS_CAN_DELETE_DATA"
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(tmp)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if !cfg.Maintenance.Prune.Policy.Volumes {
		t.Error("expected Prune.Policy.Volumes to be true")
	}
}

func TestLoad_PruneTargetsNodeList(t *testing.T) {
	t.Parallel()

	yamlCfg := `
maintenance:
  prune:
    targets:
      nodes: ["node-1", "node-2"]
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(tmp)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Maintenance.Prune.Targets.IsAll() {
		t.Error("expected an explicit node list, not the all sentinel")
	}

	want := []string{"node-1", "node-2"}
	if len(cfg.Maintenance.Prune.Targets.Nodes) != len(want) {
		t.Fatalf("Targets.Nodes = %v, want %v", cfg.Maintenance.Prune.Targets.Nodes, want)
	}

	for i, nodeID := range want {
		if cfg.Maintenance.Prune.Targets.Nodes[i] != nodeID {
			t.Errorf(
				"Targets.Nodes[%d] = %q, want %q",
				i, cfg.Maintenance.Prune.Targets.Nodes[i], nodeID,
			)
		}
	}
}

func TestLoad_PruneTargetsNodeLabelScope(t *testing.T) {
	t.Parallel()

	yamlCfg := `
maintenance:
  prune:
    targets:
      nodes: all
      include_labels:
        runhold.scope: edge
      exclude_labels:
        runhold.prune.protect: "true"
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(tmp)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if !cfg.Maintenance.Prune.Targets.IsAll() {
		t.Error("expected the all sentinel alongside the label selector")
	}

	if got := cfg.Maintenance.Prune.Targets.IncludeLabels["runhold.scope"]; got != "edge" {
		t.Errorf("IncludeLabels[runhold.scope] = %q, want %q", got, "edge")
	}

	if got := cfg.Maintenance.Prune.Targets.ExcludeLabels["runhold.prune.protect"]; got != "true" {
		t.Errorf("ExcludeLabels[runhold.prune.protect] = %q, want %q", got, "true")
	}
}

func TestLoad_DigestRefreshNotifyDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := loadDefaults(t)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	notifyCfg := cfg.Maintenance.DigestRefresh.Notify
	if notifyCfg.OnSuccess {
		t.Error("default DigestRefresh.Notify.OnSuccess should be false")
	}

	if !notifyCfg.OnChange {
		t.Error("default DigestRefresh.Notify.OnChange should be true")
	}

	if !notifyCfg.OnFailure {
		t.Error("default DigestRefresh.Notify.OnFailure should be true")
	}
}

func TestLoad_ImageScanNotifyDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := loadDefaults(t)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	notifyCfg := cfg.Maintenance.ImageScan.Notify
	if notifyCfg.OnSuccess {
		t.Error("default ImageScan.Notify.OnSuccess should be false")
	}

	if !notifyCfg.OnFailure {
		t.Error("default ImageScan.Notify.OnFailure should be true")
	}
}

func TestLoad_ImageScanStaleAfterDefault(t *testing.T) {
	t.Parallel()

	cfg, err := loadDefaults(t)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if got, want := cfg.Maintenance.ImageScan.StaleAfter, 72*time.Hour; got != want {
		t.Errorf("default ImageScan.StaleAfter = %s, want %s", got, want)
	}
}

func TestLoad_ImageScanStaleAfterZeroDisables(t *testing.T) {
	t.Parallel()

	yamlCfg := `
maintenance:
  image_scan:
    stale_after: 0
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(tmp)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Maintenance.ImageScan.StaleAfter != 0 {
		t.Errorf("StaleAfter = %s, want 0 (disabled)", cfg.Maintenance.ImageScan.StaleAfter)
	}
}

func TestLoad_ImageScanStaleAfterCustom(t *testing.T) {
	t.Parallel()

	yamlCfg := `
maintenance:
  image_scan:
    stale_after: 24h
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(tmp)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if got, want := cfg.Maintenance.ImageScan.StaleAfter, 24*time.Hour; got != want {
		t.Errorf("StaleAfter = %s, want %s", got, want)
	}
}

// TestLoad_StaleAfterValidation pins the stale-after durations that must fail config load. Unlike
// image_scan.stale_after, inventory.completeness_stale_after has no "0 disables" meaning.
func TestLoad_StaleAfterValidation(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		yamlCfg string
		failMsg string
	}{
		{
			name: "ImageScanStaleAfterNegativeRejected",
			yamlCfg: `
maintenance:
  image_scan:
    stale_after: -1h
`,
			failMsg: "Load: want error for a negative stale_after, got nil",
		},
		{
			name: "InventoryCompletenessStaleAfterZeroRejected",
			yamlCfg: `
inventory:
  completeness_stale_after: 0
`,
			failMsg: "Load: want error for completeness_stale_after: 0 (unlike image_scan.stale_after, 0 does not disable this check), got nil",
		},
		{
			name: "InventoryCompletenessStaleAfterNegativeRejected",
			yamlCfg: `
inventory:
  completeness_stale_after: -1m
`,
			failMsg: "Load: want error for a negative completeness_stale_after, got nil",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assertLoadRejects(t, tc.yamlCfg, tc.failMsg)
		})
	}
}

func TestLoad_InventoryCompletenessStaleAfterDefault(t *testing.T) {
	t.Parallel()

	cfg, err := loadDefaults(t)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if got, want := cfg.Inventory.CompletenessStaleAfter, 15*time.Minute; got != want {
		t.Errorf("default Inventory.CompletenessStaleAfter = %s, want %s", got, want)
	}
}

func TestLoad_InventoryCompletenessStaleAfterCustom(t *testing.T) {
	t.Parallel()

	yamlCfg := `
inventory:
  completeness_stale_after: 30m
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(tmp)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if got, want := cfg.Inventory.CompletenessStaleAfter, 30*time.Minute; got != want {
		t.Errorf("CompletenessStaleAfter = %s, want %s", got, want)
	}
}

func TestLoad_PruneNotifyReclaimedSpaceInvalidRejected(t *testing.T) {
	t.Parallel()

	yamlCfg := `
maintenance:
  prune:
    notify:
      on_reclaimed_space_over: "not-a-size"
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	_, err = config.Load(tmp)
	if err == nil {
		t.Fatal("Load: want error for unparsable on_reclaimed_space_over, got nil")
	}
}

func TestLoad_NotificationsDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := loadDefaults(t)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if len(cfg.Notifications.Routes) != 0 {
		t.Errorf("default Notifications.Routes = %v, want empty", cfg.Notifications.Routes)
	}

	if cfg.Notifications.DedupWindow != 15*time.Minute {
		t.Errorf("default Notifications.DedupWindow = %v, want 15m", cfg.Notifications.DedupWindow)
	}

	if cfg.Notifications.FlapSuppressionWindow != 5*time.Minute {
		t.Errorf(
			"default Notifications.FlapSuppressionWindow = %v, want 5m",
			cfg.Notifications.FlapSuppressionWindow,
		)
	}

	if cfg.Notifications.Channels.Email.Enabled {
		t.Error("default Notifications.Channels.Email.Enabled should be false")
	}
}

// TestLoad_NotificationsValidation pins the notifications channel and route rules that must fail
// config load.
func TestLoad_NotificationsValidation(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		yamlCfg string
		failMsg string
	}{
		{
			name: "EmailEnabledRequiresFields",
			yamlCfg: `
notifications:
  channels:
    email:
      enabled: true
`,
			failMsg: "Load: want error for email enabled without smtp_host/from/to, got nil",
		},
		{
			name: "WebhookEnabledRequiresURL",
			yamlCfg: `
notifications:
  channels:
    webhook:
      enabled: true
`,
			failMsg: "Load: want error for webhook enabled without url, got nil",
		},
		{
			name: "RouteUnknownChannelRejected",
			yamlCfg: `
notifications:
  routes:
    - match:
        event: digest_refresh.failed
      send_to: ["email-admin"]
`,
			failMsg: "Load: want error for unknown send_to channel, got nil",
		},
		{
			name: "RouteUnknownEventRejected",
			yamlCfg: `
notifications:
  routes:
    - match:
        event: digest-refresh.failed
      send_to: []
`,
			failMsg: "Load: want error for a match.event typo (hyphen instead of underscore), got nil",
		},
		{
			name: "RouteUnknownSeverityRejected",
			yamlCfg: `
notifications:
  routes:
    - match:
        severity: urgent
      send_to: []
`,
			failMsg: "Load: want error for unknown match.severity, got nil",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assertLoadRejects(t, tc.yamlCfg, tc.failMsg)
		})
	}
}

func TestLoad_NotificationsRouteKnownEventAccepted(t *testing.T) {
	t.Parallel()

	yamlCfg := `
notifications:
  routes:
    - match:
        event: digest_refresh.failed
      send_to: []
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	_, err = config.Load(tmp)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
}

func TestLoad_NotificationsRouteImageScanFailedAndImageCheckStaleAccepted(t *testing.T) {
	t.Parallel()

	yamlCfg := `
notifications:
  routes:
    - match:
        event: image_scan.failed
      send_to: []
    - match:
        event: image_check.stale
      send_to: []
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	_, err = config.Load(tmp)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
}

func TestLoad_NotificationsRouteExplicitSuppressionAccepted(t *testing.T) {
	t.Parallel()

	yamlCfg := `
notifications:
  routes:
    - match:
        event: digest_refresh.skipped
      send_to: []
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(tmp)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if len(cfg.Notifications.Routes) != 1 || len(cfg.Notifications.Routes[0].SendTo) != 0 {
		t.Errorf(
			"Notifications.Routes = %+v, want one route with empty send_to",
			cfg.Notifications.Routes,
		)
	}
}

func TestParseByteSize(t *testing.T) {
	t.Parallel()

	cases := []struct {
		input   string
		want    uint64
		wantErr bool
	}{
		{input: "5GB", want: 5_000_000_000},
		{input: "512MB", want: 512_000_000},
		{input: "1.5GB", want: 1_500_000_000},
		{input: "100", want: 100},
		{input: "0", want: 0},
		{input: "not-a-size", wantErr: true},
		{input: "-5GB", wantErr: true},
	}

	for _, testCase := range cases {
		got, err := config.ParseByteSize(testCase.input)

		if testCase.wantErr {
			if err == nil {
				t.Errorf("ParseByteSize(%q): want error, got nil", testCase.input)
			}

			continue
		}

		if err != nil {
			t.Errorf("ParseByteSize(%q): unexpected error: %v", testCase.input, err)
		}

		if got != testCase.want {
			t.Errorf("ParseByteSize(%q) = %d, want %d", testCase.input, got, testCase.want)
		}
	}
}

func TestLoad_MetricsDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := loadDefaults(t)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Metrics.Prometheus.Enabled {
		t.Error("metrics.prometheus.enabled: want false by default")
	}

	if cfg.Metrics.Prometheus.Path != "/metrics" {
		t.Errorf("metrics.prometheus.path = %q, want /metrics", cfg.Metrics.Prometheus.Path)
	}
}

func TestLoad_MetricsEnabledWithCustomPath(t *testing.T) {
	t.Parallel()

	yamlCfg := `
metrics:
  prometheus:
    enabled: true
    path: /internal/metrics
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(tmp)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if !cfg.Metrics.Prometheus.Enabled {
		t.Error("metrics.prometheus.enabled: want true")
	}

	if cfg.Metrics.Prometheus.Path != "/internal/metrics" {
		t.Errorf(
			"metrics.prometheus.path = %q, want /internal/metrics",
			cfg.Metrics.Prometheus.Path,
		)
	}
}

func TestLoad_MetricsRelativePathRejected(t *testing.T) {
	t.Parallel()

	yamlCfg := `
metrics:
  prometheus:
    enabled: true
    path: metrics
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	_, err = config.Load(tmp)
	if err == nil {
		t.Fatal("Load: want error for a metrics path without a leading slash, got nil")
	}
}

// TestLoad_MetricsReservedPathRejected covers paths that would collide with an existing
// controller route — chi panics on a duplicate pattern, so this must fail at config load.
func TestLoad_MetricsReservedPathRejected(t *testing.T) {
	t.Parallel()

	for _, path := range []string{"/healthz", "/readyz", "/api", "/api/services"} {
		yamlCfg := `
metrics:
  prometheus:
    enabled: true
    path: ` + path + `
`

		tmp := t.TempDir() + "/runhold.yaml"

		err := writeControllerConfig(tmp, yamlCfg)
		if err != nil {
			t.Fatal(err)
		}

		_, err = config.Load(tmp)
		if err == nil {
			t.Errorf("Load: want error for reserved metrics path %q, got nil", path)
		}
	}
}

// TestLoad_MetricsPathNotValidatedWhenDisabled documents that a disabled endpoint is never
// mounted, so its path is not a startup concern.
func TestLoad_MetricsPathNotValidatedWhenDisabled(t *testing.T) {
	t.Parallel()

	yamlCfg := `
metrics:
  prometheus:
    enabled: false
    path: /healthz
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	_, err = config.Load(tmp)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
}

func TestLoad_AuditSinksValid(t *testing.T) {
	t.Parallel()

	yamlCfg := `
audit:
  sinks:
    - type: webhook
      url: https://example.local/audit
      token_file: /run/secrets/audit_token
    - type: syslog
      address: udp://syslog.local:514
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(tmp)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if len(cfg.Audit.Sinks) != 2 {
		t.Fatalf("Audit.Sinks length = %d, want 2", len(cfg.Audit.Sinks))
	}

	if cfg.Audit.Sinks[0].Type != "webhook" ||
		cfg.Audit.Sinks[0].URL != "https://example.local/audit" {
		t.Errorf("webhook sink = %+v", cfg.Audit.Sinks[0])
	}

	if cfg.Audit.Sinks[1].Type != "syslog" ||
		cfg.Audit.Sinks[1].Address != "udp://syslog.local:514" {
		t.Errorf("syslog sink = %+v", cfg.Audit.Sinks[1])
	}
}

// TestLoad_AuditSinkValidation pins the audit sink rules that must fail config load.
func TestLoad_AuditSinkValidation(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		yamlCfg string
		failMsg string
	}{
		{
			name: "InlineTokenRejected",
			yamlCfg: `
audit:
  sinks:
    - type: webhook
      url: https://example.local/audit
      token: super-secret
`,
			failMsg: "Load should reject an inline audit sink token",
		},
		{
			name: "WebhookMissingURLRejected",
			yamlCfg: `
audit:
  sinks:
    - type: webhook
`,
			failMsg: "Load should reject a webhook sink without a url",
		},
		{
			name: "UnknownTypeRejected",
			yamlCfg: `
audit:
  sinks:
    - type: kafka
`,
			failMsg: "Load should reject an unknown audit sink type",
		},
		{
			name: "WebhookURLCredentialsRejected",
			yamlCfg: `
audit:
  sinks:
    - type: webhook
      url: https://user:pass@example.local/audit
`,
			failMsg: "Load should reject a webhook url with embedded credentials",
		},
		{
			name: "SyslogMissingAddressRejected",
			yamlCfg: `
audit:
  sinks:
    - type: syslog
`,
			failMsg: "Load should reject a syslog sink without an address",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assertLoadRejects(t, tc.yamlCfg, tc.failMsg)
		})
	}
}

// TestLoad_AuditSinkWebhookInvalidURLRejected guards against a controller that starts
// successfully with a webhook sink whose url can never actually deliver: url.Parse alone accepts
// relative paths, hostless URLs, and unsupported schemes without error.
func TestLoad_AuditSinkWebhookInvalidURLRejected(t *testing.T) {
	t.Parallel()

	for _, invalidURL := range []string{
		"/audit", "ftp://collector/audit", "https:///audit",
		// Host carries a port but no hostname — parsed.Host is non-empty ("":8080), so the
		// check must use parsed.Hostname(), not parsed.Host, to catch this.
		"http://:8080/audit",
	} {
		yamlCfg := `
audit:
  sinks:
    - type: webhook
      url: ` + invalidURL + `
`

		tmp := t.TempDir() + "/runhold.yaml"

		err := writeControllerConfig(tmp, yamlCfg)
		if err != nil {
			t.Fatal(err)
		}

		_, err = config.Load(tmp)
		if err == nil {
			t.Fatalf("Load should reject webhook url %q", invalidURL)
		}
	}
}

// TestLoad_RegistryValidation pins the registries[].host rules that must fail config load.
func TestLoad_RegistryValidation(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		yamlCfg string
		failMsg string
	}{
		{
			name: "EmptyHostRejected",
			yamlCfg: `
registries:
  - host: ""
    auth:
      type: file
      username_file: /some/user
      password_file: /some/pass
`,
			failMsg: "Load should reject a registries[].host that is empty",
		},
		{
			name: "BlankHostRejected",
			yamlCfg: `
registries:
  - host: "   "
    auth:
      type: file
      username_file: /some/user
      password_file: /some/pass
`,
			failMsg: "Load should reject a registries[].host that is whitespace-only",
		},
		{
			name: "MalformedHostRejected",
			yamlCfg: `
registries:
  - host: "not a valid host/with spaces"
    auth:
      type: file
      username_file: /some/user
      password_file: /some/pass
`,
			failMsg: "Load should reject a registries[].host that is not a valid registry hostname",
		},
		{
			name: "SchemeOnlyHostRejected",
			yamlCfg: `
registries:
  - host: "https://"
    auth:
      type: file
      username_file: /some/user
      password_file: /some/pass
`,
			failMsg: "Load should reject a registries[].host that strips down to an empty authority",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assertLoadRejects(t, tc.yamlCfg, tc.failMsg)
		})
	}
}

func TestLoad_RegistryValidHostAccepted(t *testing.T) {
	t.Parallel()

	yamlCfg := `
registries:
  - host: "ghcr.io"
    auth:
      type: file
      username_file: /some/user
      password_file: /some/pass
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	_, err = config.Load(tmp)
	if err != nil {
		t.Fatalf("Load should accept a valid registries[].host: %v", err)
	}
}

func TestLoad_ReleaseDetectionDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := loadDefaults(t)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	// Unset, not "semver": the effective behavior is semver either way, but an unset key is what
	// makes a target's policy source report the built-in default rather than configuration.
	if cfg.Image.ReleaseCheck != "" {
		t.Errorf("default Image.ReleaseCheck = %q, want empty", cfg.Image.ReleaseCheck)
	}

	if got, want := cfg.Image.ReleaseCheckInterval, 6*time.Hour; got != want {
		t.Errorf("default Image.ReleaseCheckInterval = %s, want %s", got, want)
	}

	if got, want := cfg.Image.ReleaseTagHardLimit, 50000; got != want {
		t.Errorf("default Image.ReleaseTagHardLimit = %d, want %d", got, want)
	}
}

func TestLoad_ReleaseDetectionOverrides(t *testing.T) {
	t.Parallel()

	yamlCfg := `
image:
  release_check: off
  release_check_interval: 24h
  release_tag_hard_limit: 2000
`

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(tmp)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Image.ReleaseCheck != "off" {
		t.Errorf("Image.ReleaseCheck = %q, want off", cfg.Image.ReleaseCheck)
	}

	if got, want := cfg.Image.ReleaseCheckInterval, 24*time.Hour; got != want {
		t.Errorf("Image.ReleaseCheckInterval = %s, want %s", got, want)
	}

	if got, want := cfg.Image.ReleaseTagHardLimit, 2000; got != want {
		t.Errorf("Image.ReleaseTagHardLimit = %d, want %d", got, want)
	}
}

// TestLoad_ReleaseDetectionRejectsOutOfRange covers the three bounds. Each exists to stop a
// setting that would look accepted and then behave badly: an unknown strategy silently doing
// nothing, an interval that turns tag listing into a crawl of every repository, and a tag limit
// low enough to fail ordinary repositories rather than only pathological ones.
func TestLoad_ReleaseDetectionRejectsOutOfRange(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		yaml string
		want string
	}{
		{
			"unknown strategy",
			"image:\n  release_check: latest-tag\n",
			"image.release_check",
		},
		{
			"interval below the floor",
			"image:\n  release_check_interval: 1m\n",
			"image.release_check_interval",
		},
		{
			"tag limit below the floor",
			"image:\n  release_tag_hard_limit: 10\n",
			"image.release_tag_hard_limit",
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			tmp := t.TempDir() + "/runhold.yaml"

			err := writeControllerConfig(tmp, tc.yaml)
			if err != nil {
				t.Fatal(err)
			}

			_, err = config.Load(tmp)
			if err == nil {
				t.Fatal("Load accepted an out-of-range release-detection setting")
			}

			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error %q does not name %s", err, tc.want)
			}
		})
	}
}

// TestLoad_ReleaseCheckEnvOverride pins the environment-variable spelling the documentation
// promises. The separator is a double underscore: a single one would name a top-level key that
// does not exist, and koanf drops such a key without a diagnostic — so an operator following a
// wrong doc would get full tag listing and no sign that their override was ignored.
func TestLoad_ReleaseCheckEnvOverride(t *testing.T) {
	t.Setenv("RUNHOLD_IMAGE__RELEASE_CHECK", "off")
	t.Setenv("RUNHOLD_IMAGE__RELEASE_CHECK_INTERVAL", "12h")
	t.Setenv("RUNHOLD_IMAGE__RELEASE_TAG_HARD_LIMIT", "1500")

	cfg, err := loadDefaults(t)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Image.ReleaseCheck != "off" {
		t.Errorf("Image.ReleaseCheck = %q, want off", cfg.Image.ReleaseCheck)
	}

	if got, want := cfg.Image.ReleaseCheckInterval, 12*time.Hour; got != want {
		t.Errorf("Image.ReleaseCheckInterval = %s, want %s", got, want)
	}

	if got, want := cfg.Image.ReleaseTagHardLimit, 1500; got != want {
		t.Errorf("Image.ReleaseTagHardLimit = %d, want %d", got, want)
	}
}

// TestLoad_ReleaseCheckExplicitSemverIsNotTheSameAsUnset guards the distinction policySource is
// built on: an operator who writes semver has configured a policy, and one who writes nothing has
// not, even though both run the same detection.
func TestLoad_ReleaseCheckExplicitSemverIsNotTheSameAsUnset(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, "image:\n  release_check: semver\n")
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(tmp)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Image.ReleaseCheck != "semver" {
		t.Errorf("Image.ReleaseCheck = %q, want semver", cfg.Image.ReleaseCheck)
	}
}

func TestLoad_AgentsPingDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := loadDefaults(t)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Agents.PingInterval != 30*time.Second {
		t.Errorf("default agents.ping_interval = %s, want 30s", cfg.Agents.PingInterval)
	}

	if cfg.Agents.PingTimeout != 10*time.Second {
		t.Errorf("default agents.ping_timeout = %s, want 10s", cfg.Agents.PingTimeout)
	}
}

// TestLoad_AgentsPingRejected covers the bounds that keep the miss counter meaningful. A timeout at
// or above the interval would leave a probe still awaiting its answer when the next one goes out, so
// "two consecutive missed pongs" would no longer describe two consecutive probes — and that count is
// what closes a live session.
func TestLoad_AgentsPingRejected(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		yaml string
	}{
		{
			name: "interval below the floor",
			yaml: "agents:\n  ping_interval: 1s\n  ping_timeout: 500ms\n",
		},
		{
			name: "timeout below the floor",
			yaml: "agents:\n  ping_interval: 30s\n  ping_timeout: 100ms\n",
		},
		{
			name: "timeout equal to the interval",
			yaml: "agents:\n  ping_interval: 10s\n  ping_timeout: 10s\n",
		},
		{
			name: "timeout above the interval",
			yaml: "agents:\n  ping_interval: 10s\n  ping_timeout: 20s\n",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			tmp := t.TempDir() + "/runhold.yaml"

			err := writeControllerConfig(tmp, tc.yaml)
			if err != nil {
				t.Fatal(err)
			}

			_, err = config.Load(tmp)
			if err == nil {
				t.Fatal("Load: want error, got nil")
			}
		})
	}
}

func TestLoad_AgentsPingYAMLOverride(t *testing.T) {
	t.Parallel()

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, "agents:\n  ping_interval: 45s\n  ping_timeout: 5s\n")
	if err != nil {
		t.Fatal(err)
	}

	cfg, err := config.Load(tmp)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Agents.PingInterval != 45*time.Second {
		t.Errorf("agents.ping_interval = %s, want 45s", cfg.Agents.PingInterval)
	}

	if cfg.Agents.PingTimeout != 5*time.Second {
		t.Errorf("agents.ping_timeout = %s, want 5s", cfg.Agents.PingTimeout)
	}
}

func TestLoad_TelemetryDefaults(t *testing.T) {
	t.Parallel()

	cfg, err := loadDefaults(t)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}

	if cfg.Telemetry.Disk.WarnUsedPercent != 85 {
		t.Errorf(
			"default telemetry.disk.warn_used_percent = %d, want 85",
			cfg.Telemetry.Disk.WarnUsedPercent,
		)
	}

	if cfg.Telemetry.Disk.CriticalUsedPercent != 95 {
		t.Errorf(
			"default telemetry.disk.critical_used_percent = %d, want 95",
			cfg.Telemetry.Disk.CriticalUsedPercent,
		)
	}

	if cfg.Telemetry.Disk.StaleAfter != 30*time.Minute {
		t.Errorf("default telemetry.disk.stale_after = %v, want 30m", cfg.Telemetry.Disk.StaleAfter)
	}

	if cfg.Telemetry.Container.RestartRecentWindow != 15*time.Minute {
		t.Errorf(
			"default telemetry.container.restart_recent_window = %v, want 15m",
			cfg.Telemetry.Container.RestartRecentWindow,
		)
	}
}

func TestLoad_TelemetryRejectsBadThresholds(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"warn below range": `
telemetry:
  disk:
    warn_used_percent: 0
`,
		"critical above range": `
telemetry:
  disk:
    critical_used_percent: 101
`,
		// Equal thresholds leave the warn band empty, so an operator would only ever be told
		// once the disk is already critical.
		"warn equals critical": `
telemetry:
  disk:
    warn_used_percent: 95
    critical_used_percent: 95
`,
		"warn above critical": `
telemetry:
  disk:
    warn_used_percent: 96
    critical_used_percent: 95
`,
		"zero disk stale window": `
telemetry:
  disk:
    stale_after: 0s
`,
		"negative disk stale window": `
telemetry:
  disk:
    stale_after: -5m
`,
		"non-positive restart window": `
telemetry:
  container:
    restart_recent_window: 0s
`,
	}

	for name, yamlCfg := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			tmp := t.TempDir() + "/runhold.yaml"

			err := writeControllerConfig(tmp, yamlCfg)
			if err != nil {
				t.Fatal(err)
			}

			_, err = config.Load(tmp)
			if err == nil {
				t.Fatal("Load: want error, got nil")
			}
		})
	}
}

// assertLoadRejects writes yamlCfg to a temporary config file and fails the test with failMsg when
// Load accepts it.
func assertLoadRejects(t *testing.T, yamlCfg, failMsg string) {
	t.Helper()

	tmp := t.TempDir() + "/runhold.yaml"

	err := writeControllerConfig(tmp, yamlCfg)
	if err != nil {
		t.Fatal(err)
	}

	_, err = config.Load(tmp)
	if err == nil {
		t.Fatal(failMsg)
	}
}
