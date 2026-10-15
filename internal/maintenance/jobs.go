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
	// JobTypePrune is the node prune job (maintenance.md §10.5).
	JobTypePrune JobType = "prune"
)

// Canonical job names — stable identifiers used in the API, ops_history, and audit rows.
const (
	JobNameDigestRefresh = "digest-refresh"
	JobNameImageScan     = "image-scan"
	JobNamePrune         = "prune"
)

// Each job's key in the controller's config file. A file-managed job names its key rather than the
// file's path, so the API never tells a viewer where the controller keeps its configuration.
const (
	configKeyDigestRefresh = "maintenance.digest_refresh"
	configKeyImageScan     = "maintenance.image_scan"
	configKeyPrune         = "maintenance.prune"
)

// jobSourceFile is the only JobDefinition.Source value — jobs are file-defined only through
// v0.4b; UI-authored jobs are a later milestone.
const jobSourceFile = "file"

// NotifyPolicy is the normalized form of a job's `notify:` config keys (notifications.md),
// carried on RunReport so internal/notify can classify a completed run without holding its own
// copy of maintenance config. OnChange and OnReclaimedSpaceOver are job-type-specific: OnChange
// only applies to digest-refresh jobs; OnReclaimedSpaceOver only applies to prune jobs. The scan
// job carries OnSuccess/OnFailure only, leaving OnChange/OnReclaimedSpaceOver at their zero value.
type NotifyPolicy struct {
	OnSuccess bool
	OnChange  bool
	OnFailure bool
	// OnReclaimedSpaceOver is a byte-size string (e.g. "5GB"); parsed by internal/notify.
	OnReclaimedSpaceOver string
}

// JobDefinition is the normalized, internal form of a configured maintenance job
// (maintenance.md §10.13: config's dedicated `digest_refresh`/`image_scan`/`prune` keys are
// normalized to this flat shape at startup). Jobs are file-defined only in v0.4a/b — Source is
// always "file".
type JobDefinition struct {
	Name         string
	Type         JobType
	Enabled      bool
	Schedule     string
	Location     *time.Location
	Targets      config.TargetsConfig // digest_refresh only; zero value for scan/prune
	Concurrency  int
	DryRun       bool
	Source       string
	ConfigKey    string                    // the job's key in the config file, e.g. maintenance.prune
	Jitter       time.Duration             // prune only; scheduler start-delay upper bound
	PruneTargets config.PruneTargetsConfig // prune only
	PrunePolicy  config.PrunePolicyConfig  // prune only
	Notify       NotifyPolicy              // OnChange (digest_refresh) / OnReclaimedSpaceOver (prune) unused by scan
	StaleAfter   time.Duration             // scan only; image_check.stale threshold, 0 disables
}

// JobsFromConfig normalizes the maintenance config into the internal job list. All jobs are
// always returned, even when disabled, so the API/UI can render their configuration; Enabled only
// gates whether the scheduler registers a cron entry for them.
func JobsFromConfig(cfg *config.MaintenanceConfig) ([]JobDefinition, error) {
	loc, err := time.LoadLocation(cfg.Timezone)
	if err != nil {
		return nil, fmt.Errorf("load maintenance timezone %q: %w", cfg.Timezone, err)
	}

	concurrency := max(cfg.DigestRefresh.Concurrency, 1)
	concurrencyPerNode := max(cfg.Prune.ConcurrencyPerNode, 1)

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
			Source:      jobSourceFile,
			ConfigKey:   configKeyDigestRefresh,
			Notify: NotifyPolicy{
				OnSuccess: cfg.DigestRefresh.Notify.OnSuccess,
				OnChange:  cfg.DigestRefresh.Notify.OnChange,
				OnFailure: cfg.DigestRefresh.Notify.OnFailure,
			},
		},
		{
			Name:      JobNameImageScan,
			Type:      JobTypeScan,
			Enabled:   cfg.ImageScan.Enabled,
			Schedule:  cfg.ImageScan.Schedule,
			Location:  loc,
			Source:    jobSourceFile,
			ConfigKey: configKeyImageScan,
			Notify: NotifyPolicy{
				OnSuccess: cfg.ImageScan.Notify.OnSuccess,
				OnFailure: cfg.ImageScan.Notify.OnFailure,
			},
			StaleAfter: cfg.ImageScan.StaleAfter,
		},
		{
			Name:         JobNamePrune,
			Type:         JobTypePrune,
			Enabled:      cfg.Prune.Enabled,
			Schedule:     cfg.Prune.Schedule,
			Location:     loc,
			Concurrency:  concurrencyPerNode,
			DryRun:       cfg.Prune.DryRun,
			Source:       jobSourceFile,
			ConfigKey:    configKeyPrune,
			Jitter:       cfg.Prune.Jitter,
			PruneTargets: cfg.Prune.Targets,
			PrunePolicy:  cfg.Prune.Policy,
			Notify: NotifyPolicy{
				OnSuccess:            cfg.Prune.Notify.OnSuccess,
				OnFailure:            cfg.Prune.Notify.OnFailure,
				OnReclaimedSpaceOver: cfg.Prune.Notify.OnReclaimedSpaceOver,
			},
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
