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

package maintenance

import (
	"fmt"
	"time"

	"github.com/leinardi/runhold/internal/config"
)

// JobType identifies the kind of maintenance job (maintenance.md §10.1).
type JobType string

const (
	// JobTypeDigestRefresh is the same-reference image digest refresh job.
	JobTypeDigestRefresh JobType = "digest_refresh"
	// JobTypeScan is the monitor-only image scan job — never mutates runtime state.
	JobTypeScan JobType = "scan"
	// JobTypePrune is the node prune job. No job of this type is produced in v0.4a — the constant
	// exists so the JobType enum, lock matrix, and UI group card are ready for v0.4b.
	JobTypePrune JobType = "prune"
)

// Canonical job names — stable identifiers used in the API, ops_history, and audit rows.
const (
	JobNameDigestRefresh = "digest-refresh"
	JobNameImageScan     = "image-scan"
)

// JobDefinition is the normalized, internal form of a configured maintenance job
// (maintenance.md §10.13: config's dedicated `digest_refresh`/`image_scan` keys are normalized to
// this flat shape at startup). Jobs are file-defined only in v0.4a — Source is always "file".
type JobDefinition struct {
	Name        string
	Type        JobType
	Enabled     bool
	Schedule    string
	Location    *time.Location
	Targets     config.TargetsConfig // digest_refresh only; zero value for scan
	Concurrency int
	DryRun      bool
	Source      string
}

// JobsFromConfig normalizes the maintenance config into the internal job list. Both jobs are
// always returned, even when disabled, so the API/UI can render their configuration; Enabled only
// gates whether the scheduler registers a cron entry for them.
func JobsFromConfig(cfg *config.MaintenanceConfig) ([]JobDefinition, error) {
	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		return nil, fmt.Errorf("load maintenance timezone %q: %w", cfg.Timezone, err)
	}

	concurrency := max(cfg.DigestRefresh.Concurrency, 1)

	return []JobDefinition{
		{
			Name:        JobNameDigestRefresh,
			Type:        JobTypeDigestRefresh,
			Enabled:     cfg.DigestRefresh.Enabled,
			Schedule:    cfg.DigestRefresh.Schedule,
			Location:    loc,
			Targets:     cfg.DigestRefresh.Targets,
			Concurrency: concurrency,
			DryRun:      cfg.DigestRefresh.DryRun,
			Source:      "file",
		},
		{
			Name:     JobNameImageScan,
			Type:     JobTypeScan,
			Enabled:  cfg.ImageScan.Enabled,
			Schedule: cfg.ImageScan.Schedule,
			Location: loc,
			Source:   "file",
		},
	}, nil
}

// matchesLabels reports whether svcLabels satisfies include (all key=value pairs must match; an
// empty include map matches everything) and does not match exclude (any key=value pair present in
// svcLabels excludes the target).
func matchesLabels(svcLabels, include, exclude map[string]string) bool {
	for key, val := range include {
		if svcLabels[key] != val {
			return false
		}
	}

	for key, val := range exclude {
		if svcLabels[key] == val {
			return false
		}
	}

	return true
}
