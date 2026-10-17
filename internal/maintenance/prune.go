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
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/metrics"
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
	pruneParamUntil           = "until"
	pruneParamContainers      = "containers"
	pruneParamNetworks        = "networks"
	pruneParamImages          = "images"
	pruneParamBuildCache      = "build_cache"
	pruneParamAllImages       = "all_images"
	pruneParamVolumes         = "volumes"
	pruneParamDryRun          = "dry_run"
	pruneParamProtectOverride = "protect_override"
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
// populated TargetResult. override drops runhold.prune.protect enforcement for this dispatch only
// — callers must gate it to manual triggers (labels.md: scheduled prune never overrides). It never
// returns an error — dispatch failures are captured in the returned TargetResult (Result ==
// resultFailed) so callers can aggregate uniformly with digest refresh's per-target outcomes.
func (pr *Pruner) Prune(
	ctx context.Context,
	node *db.Node,
	policy config.PrunePolicyConfig,
	dryRun, override bool,
) TargetResult {
	start := time.Now()

	target := newTargetResult(NodeTarget(node), "")
	target.Node = node.NodeID

	result, err := pr.disp.Run(ctx, &dispatcher.Options{
		AgentID:    node.AgentID.String,
		Action:     wire.ActionNodePrune,
		TargetID:   node.NodeID,
		TargetType: audit.TargetNode,
		TargetName: node.Hostname,
		NodeID:     node.NodeID,
		Params:     prunePolicyParams(policy, dryRun, override),
		// The counts and bytes are in the agent's own answer, so the outcome is derived from it
		// rather than supplied beforehand. The dispatcher decodes nothing: this package owns the
		// payload shape, and an error here says the payload could not be read at all.
		OutcomeFn: pruneOutcomeFn(dryRun),
		// A dry run asks the agent what a prune would remove and removes nothing, so it must not
		// take the node's dispatch lease or be refused while the node is quarantined — seeing what
		// a prune would do is exactly the diagnostic an operator needs before acknowledging one.
		ReadOnly: dryRun,
	})

	switch {
	case errors.Is(err, dispatcher.ErrTargetBusy),
		errors.Is(err, dispatcher.ErrTargetQuarantined):
		// A guard doing its job is not a failed prune. Reported as a failure it would set
		// metrics.RecordPruneRun(true), fire the critical prune.failed notification and raise a
		// Dashboard problem — paging someone because the controller correctly declined to run a
		// second prune against a node whose last one is unaccounted for.
		target.Result = resultSkipped
		target.Detail = "skipped: " + err.Error()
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

	// A skipped target was never dispatched, so it is not a prune run at all — counting it would
	// inflate the prune-run total with work that did not happen, and the sibling guard in
	// Runner.evaluatePruneTarget (which returns before reaching here) records nothing either.
	if target.Result == resultSkipped {
		return target
	}

	metrics.RecordPruneRun(target.Result == resultFailed)

	// Only a real run reclaims anything: for a dry run target.Prune is the estimate.
	if target.Result == pruneResultPruned && target.Prune != nil {
		metrics.AddPruneReclaimedBytes(reclaimedBytes(target.Prune))
	}

	return target
}

// reclaimedBytes totals SpaceReclaimed across the categories a prune result reports. Categories
// the policy left disabled are nil and contribute nothing.
func reclaimedBytes(result *dockerclient.PruneResult) uint64 {
	var total uint64

	categories := []*dockerclient.PruneCategoryResult{
		result.Containers, result.Networks, result.Images, result.BuildCache, result.Volumes,
	}

	for _, category := range categories {
		if category != nil {
			total += category.SpaceReclaimed
		}
	}

	return total
}

// pruneDispatchEnvelope mirrors internal/agent/executor's prunePlanEnvelope — the node.prune wire
// action's OutputRef payload shape.
type pruneDispatchEnvelope struct {
	Plan   *dockerclient.PruneResult `json:"plan,omitempty"`
	Result *dockerclient.PruneResult `json:"result"`
}

// fillPruneOutcome sets target.Result/Detail/Prune/PrunePlan for a successful (non-error,
// non-failure) dispatch. For a real run, PrunePlan carries the preview the executor computed
// immediately before executing (maintenance.md §10.6); for a dry run, Plan is absent and Result
// already is the preview.
func fillPruneOutcome(target *TargetResult, result *wire.ActionResultPayload, dryRun bool) {
	target.Result = pruneResultPruned
	if dryRun {
		target.Result = pruneResultWouldPrune
	}

	envelope, err := decodePruneEnvelope(result)
	if err != nil {
		// The target result stays "pruned": the agent said the prune ran, and only its report of
		// what it removed is unreadable. The audit row is stricter — the dispatcher settles an
		// unreadable payload as indeterminate — and the two are deliberately allowed to differ.
		// Calling this a failed target here would fire the prune.failed notification and raise a
		// Dashboard problem for a prune that did happen, which is a louder claim than the evidence
		// supports.
		target.Detail = err.Error()

		return
	}

	if envelope == nil {
		return
	}

	target.Prune = envelope.Result
	target.PrunePlan = envelope.Plan

	if envelope.Result != nil {
		target.Detail = formatPruneDetail(envelope.Result)
	}
}

// decodePruneEnvelope reads the node.prune answer. One decoder for both readers — the target
// result above and the audit outcome below — so a phrase and a per-category breakdown can never be
// built from different readings of the same payload.
//
// A nil envelope with no error means the agent reported no payload at all, which is not the same
// as one that could not be read: the first leaves the record without a phrase, the second is an
// outcome Runhold does not have.
func decodePruneEnvelope(result *wire.ActionResultPayload) (*pruneDispatchEnvelope, error) {
	if result.OutputRef == nil || len(result.OutputRef.Inline) == 0 {
		return nil, nil //nolint:nilnil // no payload and no error: nothing was reported
	}

	var envelope pruneDispatchEnvelope

	err := json.Unmarshal(result.OutputRef.Inline, &envelope)
	if err != nil {
		return nil, fmt.Errorf("decode prune result: %w", err)
	}

	return &envelope, nil
}

// pruneOutcomeFn builds the audit outcome from the agent's own answer.
//
// A failed prune is described by its error, never by counts. The agent reports a bare failure with
// no payload to build a phrase from, and one that somehow carried both still did not reclaim what
// it listed — "reclaimed 1.84 GB" beside a failed action would be the wrong sentence twice over.
// Returning nothing lets the dispatcher fall back to the code the agent reported.
func pruneOutcomeFn(dryRun bool) func(*wire.ActionResultPayload) (*audit.Outcome, error) {
	return func(result *wire.ActionResultPayload) (*audit.Outcome, error) {
		if result.Status == wire.ActionStatusFailure {
			return nil, nil
		}

		envelope, err := decodePruneEnvelope(result)
		if err != nil {
			return nil, err
		}

		if envelope == nil || envelope.Result == nil {
			return nil, nil
		}

		return pruneOutcomeOf(envelope.Result, dryRun), nil
	}
}

// pruneOutcomeOf totals the categories the policy left enabled. A prune that removed nothing still
// records an outcome — "nothing to prune" is a result, not the absence of one.
func pruneOutcomeOf(result *dockerclient.PruneResult, dryRun bool) *audit.Outcome {
	arm := &audit.PruneOutcome{DryRun: dryRun}

	categories := []struct {
		result *dockerclient.PruneCategoryResult
		count  *int64
	}{
		{result.Containers, &arm.Containers},
		{result.Networks, &arm.Networks},
		{result.Images, &arm.Images},
		{result.BuildCache, &arm.BuildCache},
		{result.Volumes, &arm.Volumes},
	}

	var reclaimed uint64

	for _, category := range categories {
		if category.result == nil {
			continue
		}

		*category.count = int64(category.result.Count)
		arm.Removed += int64(category.result.Count)
		reclaimed += category.result.SpaceReclaimed
		arm.ProtectedSkipped += int64(category.result.ProtectedSkipped)
	}

	// Clamped once, on the total rather than per category: clamping each term would still let the
	// sum wrap negative, and a negative byte count fails the outcome's own validation — costing
	// the row the phrase the clamp exists to keep. No real prune reclaims eight exabytes.
	arm.ReclaimedBytes = clampToInt64(reclaimed)

	return &audit.Outcome{Kind: audit.KindPrune, Prune: arm}
}

// clampToInt64 caps a value that cannot be represented signed.
func clampToInt64(val uint64) int64 {
	if val > math.MaxInt64 {
		return math.MaxInt64
	}

	return int64(val)
}

// formatPruneDetail renders a human-readable per-category summary (maintenance.md §10.6: "Would
// remove: 12 stopped containers, ..."). Categories the policy left disabled are nil and omitted.
// The structured per-category breakdown (including protected-skipped counts, where computed) is
// also available on TargetResult.Prune for API/UI consumers that need more than this string.
func formatPruneDetail(result *dockerclient.PruneResult) string {
	parts := make([]string, 0, 5) //nolint:mnd // 5 possible prune categories, not a magic threshold

	appendCategory := func(name string, cat *dockerclient.PruneCategoryResult) {
		if cat == nil {
			return
		}

		detail := fmt.Sprintf("%s: %d (%s)", name, cat.Count, formatBytes(cat.SpaceReclaimed))
		if cat.ProtectedSkipped > 0 {
			detail += fmt.Sprintf(", %d protected skipped", cat.ProtectedSkipped)
		}

		parts = append(parts, detail)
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
func prunePolicyParams(policy config.PrunePolicyConfig, dryRun, override bool) map[string]string {
	params := map[string]string{
		pruneParamContainers:      strconv.FormatBool(policy.Containers),
		pruneParamNetworks:        strconv.FormatBool(policy.Networks),
		pruneParamImages:          strconv.FormatBool(policy.Images),
		pruneParamBuildCache:      strconv.FormatBool(policy.BuildCache),
		pruneParamAllImages:       strconv.FormatBool(policy.AllImages),
		pruneParamVolumes:         strconv.FormatBool(policy.Volumes),
		pruneParamDryRun:          strconv.FormatBool(dryRun),
		pruneParamProtectOverride: strconv.FormatBool(override),
	}

	if policy.Until > 0 {
		params[pruneParamUntil] = policy.Until.String()
	}

	return params
}

// PrunePolicySummary echoes the resolved prune policy for a run or preview so API consumers can
// show the label/age filters that produced it (maintenance.md §10.6: "Label filters and age
// filters should be shown in the preview").
type PrunePolicySummary struct {
	Until      string `json:"until,omitempty"`
	Containers bool   `json:"containers"`
	Networks   bool   `json:"networks"`
	Images     bool   `json:"images"`
	BuildCache bool   `json:"buildCache"`
	AllImages  bool   `json:"allImages"`
	Volumes    bool   `json:"volumes"`
}

// NewPrunePolicySummary converts a resolved config.PrunePolicyConfig into its JSON-friendly echo.
func NewPrunePolicySummary(policy config.PrunePolicyConfig) PrunePolicySummary {
	summary := PrunePolicySummary{
		Containers: policy.Containers,
		Networks:   policy.Networks,
		Images:     policy.Images,
		BuildCache: policy.BuildCache,
		AllImages:  policy.AllImages,
		Volumes:    policy.Volumes,
	}

	if policy.Until > 0 {
		summary.Until = compactDuration(policy.Until)
	}

	return summary
}

// compactDuration spells a duration the way an operator configures it and reads it back: 168h,
// 1h30m, 45s. time.Duration's own String always carries the zero minutes and seconds ("168h0m0s").
// Only trailing zero units go, so 1h0m5s keeps its 0m and the result still parses back.
func compactDuration(duration time.Duration) string {
	text := duration.String()
	if strings.HasSuffix(text, "m0s") {
		text = strings.TrimSuffix(text, "0s")
	}

	if strings.HasSuffix(text, "h0m") {
		text = strings.TrimSuffix(text, "0m")
	}

	return text
}

// NodePrunePlan is the node-scoped prune preview response (maintenance.md §10.6; ui/maintenance.md
// "Node detail's Prune preview"): the same TargetResult shape as the prune job's own dry run, plus
// the policy that produced it.
type NodePrunePlan struct {
	TargetResult

	PrunePolicy PrunePolicySummary `json:"prunePolicy"`
}
