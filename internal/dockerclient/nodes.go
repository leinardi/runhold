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
	"fmt"

	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"

	"github.com/leinardi/runhold/internal/platformname"
)

const nanoCPUsPerCPU = 1_000_000_000

// NodeInfo holds the relevant facts about a Swarm node.
type NodeInfo struct {
	NodeID        string
	Hostname      string
	Role          string
	Availability  string
	Status        string
	ManagerStatus string
	EngineVersion string
	OS            string
	Arch          string
	Addr          string
	Labels        map[string]string
	CPUCount      int64
	MemBytes      int64
	Version       int64 // Swarm's own raft object version (Meta.Version.Index) — see ServiceInfo.Version
}

// NodeList returns the list of Swarm nodes visible to a manager-role engine.
// On worker nodes or non-Swarm engines this call will fail with a permission error.
func (cli *Client) NodeList(ctx context.Context) ([]NodeInfo, error) {
	listed, err := cli.docker.NodeList(ctx, client.NodeListOptions{})
	if err != nil {
		return nil, fmt.Errorf("node list: %w", err)
	}

	nodes := listed.Items

	result := make([]NodeInfo, 0, len(nodes))

	for idx := range nodes {
		node := &nodes[idx]
		result = append(result, NodeInfo{
			NodeID:        node.ID,
			Hostname:      node.Description.Hostname,
			Role:          string(node.Spec.Role),
			Availability:  string(node.Spec.Availability),
			Status:        string(node.Status.State),
			ManagerStatus: resolveManagerStatus(node.ManagerStatus),
			EngineVersion: node.Description.Engine.EngineVersion,
			OS:            node.Description.Platform.OS,
			Arch: platformname.Arch(
				node.Description.Platform.OS,
				node.Description.Platform.Architecture,
			),
			Addr:     node.Status.Addr,
			Labels:   node.Spec.Labels,
			CPUCount: node.Description.Resources.NanoCPUs / nanoCPUsPerCPU,
			MemBytes: node.Description.Resources.MemoryBytes,
			Version:  int64(node.Version.Index), //nolint:gosec // raft index fits int64
		})
	}

	return result, nil
}

func resolveManagerStatus(mgrStatus *swarm.ManagerStatus) string {
	if mgrStatus == nil {
		return ""
	}

	if mgrStatus.Leader {
		return "leader"
	}

	if mgrStatus.Reachability == swarm.ReachabilityReachable {
		return "reachable"
	}

	return "unavailable"
}
