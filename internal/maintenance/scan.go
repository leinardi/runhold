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
	"fmt"
	"slices"
	"sort"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/composeplan"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/image"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
	"github.com/leinardi/runhold/internal/registry"
)

// Why a scanned workload gets a line but no check.
const (
	scanSkipMixed = "skipped: the instances run different images; there is no single digest to " +
		"compare"
	scanSkipNoRepository = "skipped: the image names no registry repository to check"
)

// scanWorkload is a workload the image scan checks that is not a Swarm service: a Compose service
// or a standalone container. The workloads view lists both beside the services, so a scan whose
// scope reads "All workloads" has to check both.
type scanWorkload struct {
	ref TargetRef
	// agentID is the agent that reported the workload, which is how a job's target nodes are
	// resolved. node is the Swarm node the workload's container runs on, empty on a host that is not
	// one: a run report's node field names a node, and an agent ID there resolves to nothing.
	agentID  string
	node     string
	imageRef string
	digest   string
	target   checkmodel.CheckTarget
	// skip, when set, is why the workload is reported without being checked.
	skip string
}

// scanWorkloads is every workload in the fleet that is not a Swarm service, drawn the way the
// workloads projection draws them: a Compose service per (agent, project, service), and every other
// container that is neither a Swarm task nor a `compose run` one-off on its own.
func scanWorkloads(containers []db.Container) []scanWorkload {
	composeServices := composeTargets(containers)
	workloads := make([]scanWorkload, 0, len(composeServices))

	for idx := range composeServices {
		workloads = append(workloads, composeScanWorkload(&composeServices[idx]))
	}

	for idx := range containers {
		cont := &containers[idx]
		if isStandalone(cont) {
			workloads = append(workloads, standaloneScanWorkload(cont))
		}
	}

	return workloads
}

// isStandalone reports whether a container is a workload of its own. Both Compose labels or
// neither, as the workloads projection decides it: the project label alone does not mean Compose
// owns the container.
func isStandalone(cont *db.Container) bool {
	if !composeplan.IsBacking(cont) {
		return false
	}

	return cont.ComposeProject.String == "" || cont.ComposeService.String == ""
}

func composeScanWorkload(target *composeTarget) scanWorkload {
	workload := scanWorkload{
		ref:      composeTargetRef(target),
		agentID:  target.agentID,
		node:     composeBackingNode(target),
		imageRef: target.imageRef,
		digest:   image.DigestOf(target.imageDigest),
	}

	if target.mixed {
		workload.skip = scanSkipMixed

		return workload
	}

	if slices.ContainsFunc(target.backing, imagecheck.NamesNoRepository) {
		workload.skip = scanSkipNoRepository

		return workload
	}

	workload.target = composeCheckTarget(target)
	workload.target.Platforms, workload.target.PlatformsComplete = backingPlatforms(target.backing)

	return workload
}

// composeBackingNode is the node a Compose service's containers run on. One agent owns the whole
// group, so any of them answers; a running one is asked first, as composeNode does.
func composeBackingNode(target *composeTarget) string {
	if node := composeNode(target); node != "" {
		return node
	}

	if len(target.backing) == 0 {
		return ""
	}

	return nodeOf(target.backing[0])
}

// backingPlatforms is the platform set a Compose service's containers run, each once, and whether
// every container reported one. Left to the engine, an empty set would be inferred from Swarm tasks
// this workload does not have.
func backingPlatforms(backing []*db.Container) ([]checkmodel.TargetPlatform, bool) {
	var (
		platforms []checkmodel.TargetPlatform
		seen      = map[registry.Platform]bool{}
		complete  = true
	)

	for _, cont := range backing {
		if cont.PlatformOS.String == "" || cont.PlatformArch.String == "" {
			complete = false

			continue
		}

		platform := registry.Platform{OS: cont.PlatformOS.String, Arch: cont.PlatformArch.String}
		if seen[platform] {
			continue
		}

		seen[platform] = true

		platforms = append(platforms, checkmodel.TargetPlatform{
			Platform:      platform,
			RunningDigest: image.DigestOf(cont.ImageDigest.String),
		})
	}

	return platforms, complete && len(platforms) > 0
}

func standaloneScanWorkload(cont *db.Container) scanWorkload {
	workload := scanWorkload{
		ref:      TargetRef{Type: audit.TargetContainer, ID: cont.ContainerID, Name: cont.Name},
		agentID:  cont.AgentID.String,
		node:     nodeOf(cont),
		imageRef: cont.ImageRef,
		digest:   image.DigestOf(cont.ImageDigest.String),
	}

	if imagecheck.NamesNoRepository(cont) {
		workload.skip = scanSkipNoRepository

		return workload
	}

	workload.target = checkmodel.TargetFromContainer(cont)

	return workload
}

// evaluateScanWorkloads checks every workload the service half of a scan does not reach.
//
// As one sweep rather than one check per workload: containers share images far more often than
// services do, and the sweep asks each distinct question once and reconciles each reference once
// (imagecheck.Engine.CheckTargets).
func (rn *Runner) evaluateScanWorkloads(ctx context.Context) ([]TargetResult, RunSummary, error) {
	containers, err := rn.queries.ListContainers(ctx)
	if err != nil {
		return nil, RunSummary{}, fmt.Errorf("list containers: %w", err)
	}

	workloads := scanWorkloads(containers)

	var (
		targets []checkmodel.CheckTarget
		checked []int
	)

	for idx := range workloads {
		if workloads[idx].skip == "" {
			targets = append(targets, workloads[idx].target)
			checked = append(checked, idx)
		}
	}

	start := time.Now()

	evaluations, err := rn.refresher.EvaluateImages(ctx, targets)
	if err != nil {
		return nil, RunSummary{}, err
	}

	// A check two workloads shared has no duration of its own, so each checked line carries the
	// sweep's.
	elapsed := time.Since(start).Milliseconds()

	evaluationOf := make(map[int]*ImageEvaluation, len(checked))
	for pos, idx := range checked {
		evaluationOf[idx] = &evaluations[pos]
	}

	var summary RunSummary

	results := make([]TargetResult, 0, len(workloads))

	for idx := range workloads {
		line := scanLine(&workloads[idx], evaluationOf[idx])
		if evaluationOf[idx] != nil {
			line.DurationMS = elapsed
		}

		summary.add(line.Result)

		results = append(results, line)
	}

	sort.Slice(
		results,
		func(i, j int) bool { return results[i].TargetName < results[j].TargetName },
	)

	return results, summary, nil
}

// scanLine is one scanned workload's line: the reason it was not checked, or what its check found.
// A scan never refreshes, so every classification ends in the line a dry run of a refresh prints.
func scanLine(workload *scanWorkload, evaluation *ImageEvaluation) TargetResult {
	line := newTargetResult(workload.ref, workload.imageRef)
	line.Node = workload.node
	line.OldDigest = workload.digest

	switch {
	case evaluation == nil:
		line.Result = resultSkipped
		line.Detail = workload.skip
	case evaluation.Err != nil:
		line.Result = resultFailed
		line.Detail = evaluation.Err.Error()
	default:
		evaluationLine(&evaluation.Evaluation, &line)
	}

	return line
}

// evaluateConcurrently runs evaluate over every target, at most limit at a time, and tallies the
// lines it returns. The lines come back in completion order; the caller sorts them.
func evaluateConcurrently[T any](
	ctx context.Context,
	limit int,
	targets []T,
	evaluate func(context.Context, *T) TargetResult,
) ([]TargetResult, RunSummary) {
	if limit < 1 {
		limit = defaultConcurrency
	}

	var (
		resultsMu sync.Mutex
		results   = make([]TargetResult, 0, len(targets))
		summary   RunSummary
	)

	grp, gctx := errgroup.WithContext(ctx)
	grp.SetLimit(limit)

	for idx := range targets {
		target := &targets[idx]

		grp.Go(func() error {
			line := evaluate(gctx, target)

			resultsMu.Lock()
			defer resultsMu.Unlock()

			results = append(results, line)
			summary.add(line.Result)

			return nil
		})
	}

	_ = grp.Wait()

	return results, summary
}

// add counts one report line.
func (summary *RunSummary) add(result string) {
	summary.Scanned++

	switch result {
	case resultUpdated, resultWouldRefresh:
		summary.Updated++
	case resultSkipped:
		summary.Skipped++
	case resultFailed:
		summary.Failed++
	}
}

// merge adds another half's counts to this run's.
func (summary *RunSummary) merge(other RunSummary) {
	summary.Scanned += other.Scanned
	summary.Updated += other.Updated
	summary.Skipped += other.Skipped
	summary.Failed += other.Failed
}
