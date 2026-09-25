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

package dockerclient

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/client"
)

// maxConcurrentStatsSamples bounds the fan-out of ContainerStats. Each sample keeps a Docker
// API request open for a full collection cycle, so an unbounded fan-out over a large service
// would open one connection per replica at once.
const maxConcurrentStatsSamples = 8

// percent converts a usage ratio to the percentage figure `docker stats` prints.
const percent = 100.0

// ContainerStats is one on-demand CPU/memory sample for a single container.
//
// A zero CPUPercent is a real reading (an idle container), not a missing one — Err is the only
// signal that a sample failed. Callers that surface "—" must branch on Err, not on the numbers.
// The json tags are load-bearing: this struct is the stats.containers action's OutputRef payload,
// so the agent and the controller must agree on the field names.
type ContainerStats struct {
	ContainerID      string  `json:"containerId"`
	Name             string  `json:"name,omitempty"`
	CPUPercent       float64 `json:"cpuPercent"`
	MemoryBytes      uint64  `json:"memoryBytes"`
	MemoryLimitBytes uint64  `json:"memoryLimitBytes"`
	SampledAt        string  `json:"sampledAt"` // RFC 3339 UTC
	// Err is an engine/decoding failure for this container; empty on success.
	Err string `json:"err,omitempty"`
}

// ContainerStats samples CPU and memory for the given containers and returns one entry per
// requested ID, in the requested order. It is the API equivalent of `docker stats --no-stream`:
// read-only, one reading, nothing retained.
//
// A per-container failure (the container exited or was removed between listing and sampling) is
// reported in that entry's Err rather than failing the whole batch, so one dead replica does not
// blank out a service aggregate. The returned error covers only whole-batch failures.
func (cli *Client) ContainerStats(
	ctx context.Context,
	containerIDs []string,
) ([]ContainerStats, error) {
	if len(containerIDs) == 0 {
		return nil, nil
	}

	results := make([]ContainerStats, len(containerIDs))
	sem := make(chan struct{}, maxConcurrentStatsSamples)

	var wgrp sync.WaitGroup

	for idx, containerID := range containerIDs {
		wgrp.Go(func() {
			sem <- struct{}{}
			defer func() { <-sem }()

			results[idx] = cli.sampleContainer(ctx, containerID)
		})
	}

	wgrp.Wait()

	err := ctx.Err()
	if err != nil {
		return nil, fmt.Errorf("container stats: %w", err)
	}

	return results, nil
}

// sampleContainer takes one reading, converting any failure into a populated Err field.
func (cli *Client) sampleContainer(ctx context.Context, containerID string) ContainerStats {
	sample := ContainerStats{
		ContainerID: containerID,
		SampledAt:   time.Now().UTC().Format(time.RFC3339),
	}

	// stream=false without one-shot: the daemon collects two cycles and returns the second, so
	// PreCPUStats is populated and the CPU delta is a real instantaneous reading. The one-shot
	// variant returns immediately with a zeroed PreCPUStats, which would turn CPUPercent into a
	// since-boot average — a number that looks live but is not. IncludePreviousSample is what keeps
	// the client from asking for one-shot.
	reader, err := cli.docker.ContainerStats(ctx, containerID, client.ContainerStatsOptions{
		Stream:                false,
		IncludePreviousSample: true,
	})
	if err != nil {
		sample.Err = err.Error()

		return sample
	}

	body := newEndingStream(ctx, reader.Body)

	defer func() { _ = body.Close() }()

	var stats container.StatsResponse

	err = json.NewDecoder(body).Decode(&stats)
	if err != nil {
		sample.Err = fmt.Sprintf("decode stats: %v", err)

		return sample
	}

	sample.Name = trimContainerName(stats.Name)
	sample.CPUPercent = cpuPercent(&stats)
	sample.MemoryBytes = memoryUsage(&stats.MemoryStats)
	sample.MemoryLimitBytes = stats.MemoryStats.Limit

	return sample
}

// cpuPercent mirrors the Docker CLI's Linux calculation: the container's CPU-time delta over the
// host's total CPU-time delta, scaled by the number of online CPUs. The result is a share of the
// whole host, so a container saturating two of eight cores reads 200, not 25.
func cpuPercent(stats *container.StatsResponse) float64 {
	cpuDelta := float64(stats.CPUStats.CPUUsage.TotalUsage) -
		float64(stats.PreCPUStats.CPUUsage.TotalUsage)
	systemDelta := float64(stats.CPUStats.SystemUsage) - float64(stats.PreCPUStats.SystemUsage)

	onlineCPUs := float64(stats.CPUStats.OnlineCPUs)
	if onlineCPUs == 0 {
		onlineCPUs = float64(len(stats.CPUStats.CPUUsage.PercpuUsage))
	}

	if systemDelta <= 0 || cpuDelta <= 0 {
		return 0
	}

	return cpuDelta / systemDelta * onlineCPUs * percent
}

// memoryUsage subtracts the page cache from the reported usage, as `docker stats` does —
// otherwise a container that has merely read a large file looks like it is holding that memory.
// The cache key differs between cgroup v1 (total_inactive_file) and v2 (inactive_file).
func memoryUsage(mem *container.MemoryStats) uint64 {
	cacheV1, okV1 := mem.Stats["total_inactive_file"]
	if okV1 && cacheV1 < mem.Usage {
		return mem.Usage - cacheV1
	}

	cacheV2, okV2 := mem.Stats["inactive_file"]
	if okV2 && cacheV2 < mem.Usage {
		return mem.Usage - cacheV2
	}

	return mem.Usage
}

// trimContainerName strips the leading slash the stats endpoint reports names with.
func trimContainerName(name string) string {
	if name != "" && name[0] == '/' {
		return name[1:]
	}

	return name
}
