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
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// Run outcomes recorded for a prune target, alongside the shared resultSkipped/resultFailed
// (runner.go) — a node prune has no "up to date" classification, only pruned or not.
const (
	pruneResultPruned     = "pruned"
	pruneResultWouldPrune = "would_prune"
)

// node.prune wire action Params keys — must match internal/agent/executor's parsePrunePolicy.
const (
	pruneParamUntil      = "until"
	pruneParamContainers = "containers"
	pruneParamNetworks   = "networks"
	pruneParamImages     = "images"
	pruneParamBuildCache = "build_cache"
	pruneParamAllImages  = "all_images"
	pruneParamVolumes    = "volumes"
	pruneParamDryRun     = "dry_run"
)

const bytesUnit = 1000

// Pruner dispatches the node.prune action to a node's owning agent and formats the outcome. It is
// shared by the manual job trigger and the scheduled prune job (maintenance.md §10.5, §10.12) the
// same way Refresher is shared for digest refresh. It reuses the Dispatcher interface defined in
// refresh.go — both share the identical dispatcher.Dispatcher.Run shape.
type Pruner struct {
	disp Dispatcher
}

// NewPruner returns a Pruner.
func NewPruner(disp Dispatcher) *Pruner {
	return &Pruner{disp: disp}
}

// Prune dispatches a node prune (real or dry-run, per dryRun) to node's agent and returns the
// populated TargetResult. It never returns an error — dispatch failures are captured in the
// returned TargetResult (Result == resultFailed) so callers can aggregate uniformly with digest
// refresh's per-target outcomes.
func (pr *Pruner) Prune(
	ctx context.Context,
	node *db.Node,
	policy config.PrunePolicyConfig,
	dryRun bool,
) TargetResult {
	start := time.Now()

	target := TargetResult{ServiceID: node.NodeID, Service: node.Hostname, Node: node.NodeID}

	result, err := pr.disp.Run(ctx, &dispatcher.Options{
		AgentID:    node.AgentID.String,
		Action:     wire.ActionNodePrune,
		TargetID:   node.NodeID,
		TargetType: audit.TargetNode,
		TargetName: node.Hostname,
		NodeID:     node.NodeID,
		Params:     prunePolicyParams(policy, dryRun),
	})

	switch {
	case err != nil:
		target.Result = resultFailed
		target.Detail = err.Error()
	case result.Status == wire.ActionStatusFailure:
		target.Result = resultFailed

		if result.Error != nil {
			target.Detail = result.Error.Message
		}
	default:
		fillPruneOutcome(&target, &result, dryRun)
	}

	target.DurationMS = time.Since(start).Milliseconds()

	return target
}

// fillPruneOutcome sets target.Result/Detail for a successful (non-error, non-failure) dispatch —
// the agent's response always carries a dockerclient.PruneResult, whether the run was real or a
// dry-run preview (maintenance.md §10.6: both share the same per-category count/space shape).
func fillPruneOutcome(target *TargetResult, result *wire.ActionResultPayload, dryRun bool) {
	target.Result = pruneResultPruned
	if dryRun {
		target.Result = pruneResultWouldPrune
	}

	if result.OutputRef == nil || len(result.OutputRef.Inline) == 0 {
		return
	}

	var pruneResult dockerclient.PruneResult

	err := json.Unmarshal(result.OutputRef.Inline, &pruneResult)
	if err != nil {
		target.Detail = "decode prune result: " + err.Error()

		return
	}

	target.Detail = formatPruneDetail(&pruneResult)
}

// formatPruneDetail renders a human-readable per-category summary (maintenance.md §10.6: "Would
// remove: 12 stopped containers, ..."). Categories the policy left disabled are nil and omitted.
//
// Protect-label skip counts are deliberately not included here: dockerclient.PruneResult (v0.4b
// phase B1) reports only what was counted/removed per category — protected resources are excluded
// upstream via the Docker `label!=runhold.prune.protect=true` filter and never surface as a
// separate number. Surfacing a protected-skipped count requires an additional listing pass in
// internal/dockerclient (comparing all-candidates vs. protect-filtered candidates) and a matching
// PruneCategoryResult field; that is deferred to phase B3, which already extends the API DTOs with
// a "protected-skipped count" field (see the phase B2/B3 plan).
func formatPruneDetail(result *dockerclient.PruneResult) string {
	parts := make([]string, 0, 5) //nolint:mnd // 5 possible prune categories, not a magic threshold

	appendCategory := func(name string, cat *dockerclient.PruneCategoryResult) {
		if cat == nil {
			return
		}

		parts = append(
			parts,
			fmt.Sprintf("%s: %d (%s)", name, cat.Count, formatBytes(cat.SpaceReclaimed)),
		)
	}

	appendCategory("containers", result.Containers)
	appendCategory("networks", result.Networks)
	appendCategory("images", result.Images)
	appendCategory("build cache", result.BuildCache)
	appendCategory("volumes", result.Volumes)

	if len(parts) == 0 {
		return "nothing to prune"
	}

	return strings.Join(parts, "; ")
}

// formatBytes renders a byte count as a decimal-unit human string (e.g. "4.7 GB").
func formatBytes(bytesCount uint64) string {
	if bytesCount < bytesUnit {
		return fmt.Sprintf("%d B", bytesCount)
	}

	div, exp := uint64(bytesUnit), 0

	for n := bytesCount / bytesUnit; n >= bytesUnit; n /= bytesUnit {
		div *= bytesUnit
		exp++
	}

	return fmt.Sprintf("%.1f %cB", float64(bytesCount)/float64(div), "KMGTPE"[exp])
}

// prunePolicyParams converts a resolved prune policy into the node.prune wire action's Params.
func prunePolicyParams(policy config.PrunePolicyConfig, dryRun bool) map[string]string {
	params := map[string]string{
		pruneParamContainers: strconv.FormatBool(policy.Containers),
		pruneParamNetworks:   strconv.FormatBool(policy.Networks),
		pruneParamImages:     strconv.FormatBool(policy.Images),
		pruneParamBuildCache: strconv.FormatBool(policy.BuildCache),
		pruneParamAllImages:  strconv.FormatBool(policy.AllImages),
		pruneParamVolumes:    strconv.FormatBool(policy.Volumes),
		pruneParamDryRun:     strconv.FormatBool(dryRun),
	}

	if policy.Until > 0 {
		params[pruneParamUntil] = policy.Until.String()
	}

	return params
}
