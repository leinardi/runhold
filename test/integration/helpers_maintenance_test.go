//go:build integration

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

package integration_test

// prunePolicyPayload mirrors maintenance.PrunePolicySummary — the echoed prune policy on a job
// listing or run report (see internal/maintenance/prune.go).
type prunePolicyPayload struct {
	Until      string `json:"until,omitempty"`
	Containers bool   `json:"containers"`
	Networks   bool   `json:"networks"`
	Images     bool   `json:"images"`
	BuildCache bool   `json:"buildCache"`
	AllImages  bool   `json:"allImages"`
	Volumes    bool   `json:"volumes"`
}

// pruneCategoryPayload mirrors dockerclient.PruneCategoryResult.
type pruneCategoryPayload struct {
	Count            int    `json:"count"`
	SpaceReclaimed   uint64 `json:"spaceReclaimed"`
	ProtectedSkipped int    `json:"protectedSkipped,omitempty"`
}

// pruneResultPayload mirrors dockerclient.PruneResult — the per-category prune outcome nested in
// a prune job's TargetResult (see internal/maintenance/runner.go's TargetResult.Prune/PrunePlan).
type pruneResultPayload struct {
	Containers *pruneCategoryPayload `json:"containers,omitempty"`
	Networks   *pruneCategoryPayload `json:"networks,omitempty"`
	Images     *pruneCategoryPayload `json:"images,omitempty"`
	BuildCache *pruneCategoryPayload `json:"buildCache,omitempty"`
	Volumes    *pruneCategoryPayload `json:"volumes,omitempty"`
}

// maintenanceRunTargetPayload mirrors one entry of maintenance.RunReport.Targets
// (internal/maintenance/runner.go's TargetResult) closely enough for e2e assertions.
type maintenanceRunTargetPayload struct {
	ServiceID string              `json:"serviceId"`
	Service   string              `json:"service"`
	Node      string              `json:"node,omitempty"`
	Image     string              `json:"image"`
	OldDigest string              `json:"oldDigest,omitempty"`
	NewDigest string              `json:"newDigest,omitempty"`
	Result    string              `json:"result"`
	Detail    string              `json:"detail,omitempty"`
	Prune     *pruneResultPayload `json:"prune,omitempty"`
	PrunePlan *pruneResultPayload `json:"prunePlan,omitempty"`
}

// maintenanceRunPayload mirrors the MaintenanceRun schema in api/openapi.yaml, the source of truth
// for this wire shape, closely enough for e2e assertions. It is deliberately a black-box copy
// rather than an import of the handler's DTO, so these tests validate the JSON contract itself.
type maintenanceRunPayload struct {
	RunID     string  `json:"runId"`
	JobName   string  `json:"jobName"`
	JobType   string  `json:"jobType"`
	Trigger   string  `json:"trigger"`
	Actor     string  `json:"actor"`
	Status    string  `json:"status"`
	DryRun    bool    `json:"dryRun"`
	StartedAt string  `json:"startedAt"`
	EndedAt   *string `json:"endedAt,omitempty"`
	Summary   *struct {
		Scanned int `json:"scanned"`
		Updated int `json:"updated"`
		Skipped int `json:"skipped"`
		Failed  int `json:"failed"`
	} `json:"summary,omitempty"`
	Targets     []maintenanceRunTargetPayload `json:"targets,omitempty"`
	PrunePolicy *prunePolicyPayload           `json:"prunePolicy,omitempty"`
}
