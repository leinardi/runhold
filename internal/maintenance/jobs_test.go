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
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/maintenance"
)

func TestJobsFromConfig_ReturnsAllJobsEvenWhenDisabled(t *testing.T) {
	t.Parallel()

	cfg := &config.MaintenanceConfig{
		Timezone: "UTC",
		DigestRefresh: config.DigestRefreshJobConfig{
			Enabled:  false,
			Schedule: "0 4 * * *",
		},
		ImageScan: config.ImageScanJobConfig{
			Enabled:  false,
			Schedule: "30 8 * * *",
		},
		Prune: config.PruneJobConfig{
			Enabled:  false,
			Schedule: "30 4 * * 0",
		},
	}

	jobs, err := maintenance.JobsFromConfig(cfg)
	if err != nil {
		t.Fatalf("JobsFromConfig: %v", err)
	}

	if len(jobs) != 3 {
		t.Fatalf("expected 3 jobs, got %d", len(jobs))
	}

	byName := map[string]maintenance.JobDefinition{}
	for _, job := range jobs {
		byName[job.Name] = job
	}

	digestJob, ok := byName[maintenance.JobNameDigestRefresh]
	if !ok {
		t.Fatal("expected digest-refresh job to be present")
	}

	if digestJob.Enabled {
		t.Error("digest-refresh job should be disabled")
	}

	if digestJob.Type != maintenance.JobTypeDigestRefresh {
		t.Errorf(
			"digest-refresh job type = %q, want %q",
			digestJob.Type,
			maintenance.JobTypeDigestRefresh,
		)
	}

	if digestJob.Source != "file" {
		t.Errorf("digest-refresh job source = %q, want file", digestJob.Source)
	}

	scanJob, ok := byName[maintenance.JobNameImageScan]
	if !ok {
		t.Fatal("expected image-scan job to be present")
	}

	if scanJob.Type != maintenance.JobTypeScan {
		t.Errorf("image-scan job type = %q, want %q", scanJob.Type, maintenance.JobTypeScan)
	}

	pruneJob, ok := byName[maintenance.JobNamePrune]
	if !ok {
		t.Fatal("expected prune job to be present")
	}

	if pruneJob.Enabled {
		t.Error("prune job should be disabled")
	}

	if pruneJob.Type != maintenance.JobTypePrune {
		t.Errorf("prune job type = %q, want %q", pruneJob.Type, maintenance.JobTypePrune)
	}

	if pruneJob.Source != "file" {
		t.Errorf("prune job source = %q, want file", pruneJob.Source)
	}
}

func TestJobsFromConfig_PruneCarriesConfigThrough(t *testing.T) {
	t.Parallel()

	cfg := &config.MaintenanceConfig{
		Timezone: "UTC",
		Prune: config.PruneJobConfig{
			Enabled:  true,
			Schedule: "30 4 * * 0",
			Targets:  config.PruneTargetsConfig{Nodes: []string{"node-1", "node-2"}},
			Policy: config.PrunePolicyConfig{
				Until:      168 * time.Hour,
				Containers: true,
			},
			ConcurrencyPerNode: 2,
			Jitter:             5 * time.Minute,
		},
	}

	jobs, err := maintenance.JobsFromConfig(cfg)
	if err != nil {
		t.Fatalf("JobsFromConfig: %v", err)
	}

	var pruneJob maintenance.JobDefinition

	for _, job := range jobs {
		if job.Name == maintenance.JobNamePrune {
			pruneJob = job
		}
	}

	if pruneJob.Concurrency != 2 {
		t.Errorf("prune Concurrency = %d, want 2", pruneJob.Concurrency)
	}

	if pruneJob.Jitter != 5*time.Minute {
		t.Errorf("prune Jitter = %v, want 5m", pruneJob.Jitter)
	}

	if !pruneJob.PruneTargets.IsAll() && len(pruneJob.PruneTargets.Nodes) != 2 {
		t.Errorf("prune Targets.Nodes = %v, want [node-1 node-2]", pruneJob.PruneTargets.Nodes)
	}

	if !pruneJob.PrunePolicy.Containers {
		t.Error("prune PrunePolicy.Containers should be true")
	}

	if pruneJob.PrunePolicy.Until != 168*time.Hour {
		t.Errorf("prune PrunePolicy.Until = %v, want 168h", pruneJob.PrunePolicy.Until)
	}
}

func TestJobsFromConfig_PruneDefaultsConcurrencyToOne(t *testing.T) {
	t.Parallel()

	cfg := &config.MaintenanceConfig{
		Timezone: "UTC",
		Prune:    config.PruneJobConfig{Schedule: "30 4 * * 0", ConcurrencyPerNode: 0},
	}

	jobs, err := maintenance.JobsFromConfig(cfg)
	if err != nil {
		t.Fatalf("JobsFromConfig: %v", err)
	}

	for _, job := range jobs {
		if job.Name == maintenance.JobNamePrune && job.Concurrency != 1 {
			t.Errorf("prune Concurrency = %d, want 1", job.Concurrency)
		}
	}
}

func TestJobsFromConfig_DefaultsConcurrencyToOne(t *testing.T) {
	t.Parallel()

	cfg := &config.MaintenanceConfig{
		Timezone: "UTC",
		DigestRefresh: config.DigestRefreshJobConfig{
			Schedule:    "0 4 * * *",
			Concurrency: 0,
		},
	}

	jobs, err := maintenance.JobsFromConfig(cfg)
	if err != nil {
		t.Fatalf("JobsFromConfig: %v", err)
	}

	for _, job := range jobs {
		if job.Name == maintenance.JobNameDigestRefresh && job.Concurrency != 1 {
			t.Errorf("digest-refresh Concurrency = %d, want 1", job.Concurrency)
		}
	}
}

func TestJobsFromConfig_InvalidTimezone(t *testing.T) {
	t.Parallel()

	cfg := &config.MaintenanceConfig{Timezone: "Not/A_Zone"}

	_, err := maintenance.JobsFromConfig(cfg)
	if err == nil {
		t.Fatal("expected error for invalid timezone")
	}
}

func TestJobsFromConfig_ImageScanNotifyAndStaleAfterPropagate(t *testing.T) {
	t.Parallel()

	cfg := &config.MaintenanceConfig{
		Timezone: "UTC",
		ImageScan: config.ImageScanJobConfig{
			Enabled:  true,
			Schedule: "30 8 * * *",
			Notify: config.ImageScanNotifyConfig{
				OnSuccess: true,
				OnFailure: true,
			},
			StaleAfter: 24 * time.Hour,
		},
	}

	jobs, err := maintenance.JobsFromConfig(cfg)
	if err != nil {
		t.Fatalf("JobsFromConfig: %v", err)
	}

	var scanJob maintenance.JobDefinition

	found := false

	for _, job := range jobs {
		if job.Name == maintenance.JobNameImageScan {
			scanJob = job
			found = true
		}
	}

	if !found {
		t.Fatal("expected image-scan job to be present")
	}

	if !scanJob.Notify.OnSuccess {
		t.Error("scanJob.Notify.OnSuccess = false, want true")
	}

	if !scanJob.Notify.OnFailure {
		t.Error("scanJob.Notify.OnFailure = false, want true")
	}

	if scanJob.StaleAfter != 24*time.Hour {
		t.Errorf("scanJob.StaleAfter = %s, want 24h", scanJob.StaleAfter)
	}
}
