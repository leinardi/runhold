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

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/maintenance"
)

func TestJobsFromConfig_ReturnsBothJobsEvenWhenDisabled(t *testing.T) {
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
	}

	jobs, err := maintenance.JobsFromConfig(cfg)
	if err != nil {
		t.Fatalf("JobsFromConfig: %v", err)
	}

	if len(jobs) != 2 {
		t.Fatalf("expected 2 jobs, got %d", len(jobs))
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
