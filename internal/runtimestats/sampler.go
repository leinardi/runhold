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

// Package runtimestats samples on-demand container CPU/memory through the agents.
//
// Nothing here is collected on a timer or retained: a sample exists only for the duration of the
// API request that asked for it (v0.5 scope decision — CPU/Mem is on-demand, so there is no
// per-service Prometheus series and no card-grid CPU figure).
package runtimestats

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// statsParamContainerIDs must match the executor's Params key for stats.containers.
const statsParamContainerIDs = "container_ids"

// ErrNoSamples reports that no container could be sampled at all — every owning agent failed or
// the action came back empty. Handlers turn this into an empty reading rather than an error page:
// a detail tile showing "—" is the honest answer, not a 500.
var ErrNoSamples = errors.New("no container stats sampled")

// Sampler asks agents for one-shot container CPU/memory readings.
type Sampler struct {
	disp *dispatcher.Dispatcher
}

// New returns a Sampler that dispatches through disp.
func New(disp *dispatcher.Dispatcher) *Sampler {
	return &Sampler{disp: disp}
}

// SampleAgent asks one agent for readings on the given containers. targetID names the resource
// the request is about (a container or service ID) and is used only for dispatch logging.
//
// The call goes through the dispatcher's read-only path: sampling cannot change engine state, and
// reads are not audited (data-model.md §audit_events), so polling a detail page must not fill the
// audit log with noise.
func (smp *Sampler) SampleAgent(
	ctx context.Context,
	agentID string,
	targetID string,
	containerIDs []string,
) ([]dockerclient.ContainerStats, error) {
	if len(containerIDs) == 0 {
		return nil, nil
	}

	result, err := smp.disp.Call(ctx, &dispatcher.CallOptions{
		AgentID:  agentID,
		Action:   wire.ActionStatsContainers,
		TargetID: targetID,
		Params:   map[string]string{statsParamContainerIDs: strings.Join(containerIDs, ",")},
	})
	if err != nil {
		return nil, fmt.Errorf("dispatch container stats: %w", err)
	}

	if result.Status == wire.ActionStatusFailure {
		return nil, actionError(result)
	}

	if result.OutputRef == nil || len(result.OutputRef.Inline) == 0 {
		return nil, ErrNoSamples
	}

	var samples []dockerclient.ContainerStats

	err = json.Unmarshal(result.OutputRef.Inline, &samples)
	if err != nil {
		return nil, fmt.Errorf("decode container stats: %w", err)
	}

	return samples, nil
}

// SampleAll fans out over the owning agents — one round trip each, not one per container — and
// returns every sample that came back. Agents that fail are logged and skipped: a service
// aggregate should still report the replicas it could reach, and the caller compares the sample
// count against the expected count to tell the operator how complete the figure is.
func (smp *Sampler) SampleAll(
	ctx context.Context,
	targetID string,
	byAgent map[string][]string,
) []dockerclient.ContainerStats {
	var (
		mutex   sync.Mutex
		samples []dockerclient.ContainerStats
		wgrp    sync.WaitGroup
	)

	for agentID, containerIDs := range byAgent {
		wgrp.Go(func() {
			agentSamples, err := smp.SampleAgent(ctx, agentID, targetID, containerIDs)
			if err != nil {
				logger.L().Debug("sample container stats",
					slog.String("agent_id", agentID),
					slog.String("target_id", targetID),
					slog.String("err", err.Error()),
				)

				return
			}

			mutex.Lock()
			defer mutex.Unlock()

			samples = append(samples, agentSamples...)
		})
	}

	wgrp.Wait()

	return samples
}

// AccountingAgentUnchecked is the warning for a reading whose accounting this controller does not
// recognize: in practice an agent that predates the check, whose readings carry no value at all.
const AccountingAgentUnchecked = "agent_unchecked"

// AccountingWarning returns why a successful reading's figures may not be the container's own, or
// "" when the agent confirmed them. Only a confirmation clears it: an absent or unrecognized value
// is a reading nobody checked, and reporting it as confirmed is the failure this exists to prevent.
func AccountingWarning(sample *dockerclient.ContainerStats) string {
	switch sample.Accounting {
	case dockerclient.AccountingConfirmed:
		return ""
	case dockerclient.AccountingCgroupDriverNone,
		dockerclient.AccountingCgroupDriverUnknown,
		dockerclient.AccountingEngineInfoFailed:
		return sample.Accounting
	default:
		return AccountingAgentUnchecked
	}
}

// Aggregate sums the successfully sampled readings. Sampled counts how many contributed, so a
// caller can tell a genuinely idle service from one whose replicas could not be reached, and
// Unconfirmed how many of those carry an accounting warning, whose figures may include the whole
// engine's usage.
type Aggregate struct {
	CPUPercent       float64
	MemoryBytes      uint64
	MemoryLimitBytes uint64
	Sampled          int
	Unconfirmed      int
}

// Sum folds samples into an Aggregate, ignoring entries that carry a per-container error.
func Sum(samples []dockerclient.ContainerStats) Aggregate {
	agg := Aggregate{}

	for idx := range samples {
		sample := &samples[idx]
		if sample.Err != "" {
			continue
		}

		agg.CPUPercent += sample.CPUPercent
		agg.MemoryBytes += sample.MemoryBytes
		agg.MemoryLimitBytes += sample.MemoryLimitBytes
		agg.Sampled++

		if AccountingWarning(sample) != "" {
			agg.Unconfirmed++
		}
	}

	return agg
}

func actionError(result wire.ActionResultPayload) error {
	if result.Error != nil {
		return fmt.Errorf("%w: %s", ErrNoSamples, result.Error.Message)
	}

	return ErrNoSamples
}
