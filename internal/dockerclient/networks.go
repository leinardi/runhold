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
	"time"

	"github.com/moby/moby/api/types/network"
	"github.com/moby/moby/client"
)

// NetworkInfo holds Docker network facts.
type NetworkInfo struct {
	NetworkID   string
	Name        string
	Driver      string
	Scope       string
	IPAM        map[string]any
	Labels      map[string]string
	Internal    bool
	Attachable  bool
	Ingress     bool
	CollectedAt string // RFC 3339 UTC
}

// ListNetworks returns all networks visible on this engine.
func (cli *Client) ListNetworks(ctx context.Context) ([]NetworkInfo, error) {
	listed, err := cli.docker.NetworkList(ctx, client.NetworkListOptions{})
	if err != nil {
		return nil, fmt.Errorf("network list: %w", err)
	}

	networks := listed.Items
	now := time.Now().UTC().Format(time.RFC3339)
	result := make([]NetworkInfo, 0, len(networks))

	for idx := range networks {
		result = append(result, networkInfoFromSummary(&networks[idx], now))
	}

	return result, nil
}

func networkInfoFromSummary(netSummary *network.Summary, collectedAt string) NetworkInfo {
	ipam := buildIPAMMap(&netSummary.IPAM)

	return NetworkInfo{
		NetworkID:   netSummary.ID,
		Name:        netSummary.Name,
		Driver:      netSummary.Driver,
		Scope:       netSummary.Scope,
		IPAM:        ipam,
		Labels:      netSummary.Labels,
		Internal:    netSummary.Internal,
		Attachable:  netSummary.Attachable,
		Ingress:     netSummary.Ingress,
		CollectedAt: collectedAt,
	}
}

func buildIPAMMap(ipam *network.IPAM) map[string]any {
	if ipam == nil {
		return nil
	}

	configs := make([]map[string]string, 0, len(ipam.Config))

	for idx := range ipam.Config {
		config := &ipam.Config[idx]
		entry := map[string]string{
			"subnet":  "",
			"gateway": "",
		}

		// An unset subnet or gateway is the zero netip value, whose String is "invalid Prefix" or
		// "invalid IP": it stays empty, as the daemon sent it.
		if config.Subnet.IsValid() {
			entry["subnet"] = config.Subnet.String()
		}

		if config.Gateway.IsValid() {
			entry["gateway"] = config.Gateway.String()
		}

		configs = append(configs, entry)
	}

	return map[string]any{
		"driver":  ipam.Driver,
		"configs": configs,
	}
}
