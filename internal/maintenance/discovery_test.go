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

package maintenance_test

import (
	"context"
	"testing"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/maintenance"
)

func TestRunner_Run_LabelFiltering(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(
		t,
		queries,
		"svc-included",
		"agent-1",
		map[string]string{"runhold.scope": "core"},
	)
	insertTestService(
		t,
		queries,
		"svc-excluded",
		"agent-2",
		map[string]string{"runhold.scope": "other"},
	)

	checker := &fakeChecker{byID: map[string]imagecheck.Result{
		"svc-included": {UpdateState: checkmodel.StateUpdateAvailable, RemoteDigest: "sha256:new"},
		"svc-excluded": {UpdateState: checkmodel.StateUpdateAvailable, RemoteDigest: "sha256:new"},
	}}
	disp := &fakeDispatcher{}
	refresher := maintenance.NewRefresher(queries, checker, disp, nil)

	jobs, err := maintenance.JobsFromConfig(&config.MaintenanceConfig{
		Timezone: "UTC",
		DigestRefresh: config.DigestRefreshJobConfig{
			Enabled:     true,
			Schedule:    "0 4 * * *",
			Concurrency: 4,
			Targets: config.TargetsConfig{
				SwarmServices: config.TargetSelectorConfig{
					Enabled:       true,
					IncludeLabels: map[string]string{"runhold.scope": "core"},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("JobsFromConfig: %v", err)
	}

	runner := maintenance.NewRunner(
		queries,
		refresher,
		nil,
		noopAuditor{},
		nil,
		maintenance.NewLockManager(),
		jobs,
	)

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNameDigestRefresh,
		maintenance.RunOptions{
			Trigger: audit.TriggerSchedule, Actor: "scheduler",
		},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(report.Targets) != 1 || report.Targets[0].ServiceID != "svc-included" {
		t.Errorf("targets = %+v, want only svc-included", report.Targets)
	}
}

func TestRunner_Run_LabelFiltering_Exclude(t *testing.T) {
	t.Parallel()

	queries := newTestQueries(t)
	insertTestService(
		t,
		queries,
		"svc-kept",
		"agent-1",
		map[string]string{"runhold.scope": "core"},
	)
	insertTestService(
		t,
		queries,
		"svc-batch",
		"agent-2",
		map[string]string{"runhold.scope": "batch"},
	)

	checker := &fakeChecker{byID: map[string]imagecheck.Result{
		"svc-kept":  {UpdateState: checkmodel.StateUpdateAvailable, RemoteDigest: "sha256:new"},
		"svc-batch": {UpdateState: checkmodel.StateUpdateAvailable, RemoteDigest: "sha256:new"},
	}}
	disp := &fakeDispatcher{}
	refresher := maintenance.NewRefresher(queries, checker, disp, nil)

	jobs, err := maintenance.JobsFromConfig(&config.MaintenanceConfig{
		Timezone: "UTC",
		DigestRefresh: config.DigestRefreshJobConfig{
			Enabled:     true,
			Schedule:    "0 4 * * *",
			Concurrency: 4,
			Targets: config.TargetsConfig{
				SwarmServices: config.TargetSelectorConfig{
					Enabled:       true,
					ExcludeLabels: map[string]string{"runhold.scope": "batch"},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("JobsFromConfig: %v", err)
	}

	runner := maintenance.NewRunner(
		queries,
		refresher,
		nil,
		noopAuditor{},
		nil,
		maintenance.NewLockManager(),
		jobs,
	)

	report, err := runner.Run(
		context.Background(),
		maintenance.JobNameDigestRefresh,
		maintenance.RunOptions{
			Trigger: audit.TriggerSchedule, Actor: "scheduler",
		},
	)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}

	if len(report.Targets) != 1 || report.Targets[0].ServiceID != "svc-kept" {
		t.Errorf("targets = %+v, want only svc-kept", report.Targets)
	}
}
