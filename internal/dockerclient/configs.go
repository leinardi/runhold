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

//nolint:dupl // structurally identical to secrets.go — both collect metadata-only swarm resources
package dockerclient

import (
	"context"
	"fmt"
	"time"

	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"
)

// ConfigInfo holds Swarm config metadata. Values are NEVER included.
// Manager-only; calling on a worker returns an error.
type ConfigInfo struct {
	ConfigID    string            `json:"configId"`
	Name        string            `json:"name"`
	Labels      map[string]string `json:"labels,omitempty"`
	CreatedAt   string            `json:"createdAt"`   // RFC 3339 UTC
	UpdatedAt   string            `json:"updatedAt"`   // RFC 3339 UTC
	CollectedAt string            `json:"collectedAt"` // RFC 3339 UTC
	Version     int64             `json:"version"`     // Swarm raft object version — see ServiceInfo.Version
}

// ListConfigs returns Swarm config metadata. Values are never included. Manager-only.
func (cli *Client) ListConfigs(ctx context.Context) ([]ConfigInfo, error) {
	listed, err := cli.docker.ConfigList(ctx, client.ConfigListOptions{})
	if err != nil {
		return nil, fmt.Errorf("config list: %w", err)
	}

	configs := listed.Items
	now := time.Now().UTC().Format(time.RFC3339)
	result := make([]ConfigInfo, 0, len(configs))

	for idx := range configs {
		result = append(result, configInfoFromSwarm(&configs[idx], now))
	}

	return result, nil
}

// configInfoFromSwarm maps a swarm.Config to ConfigInfo.
// The Spec.Data field is deliberately not accessed — values are never stored.
func configInfoFromSwarm(cfg *swarm.Config, collectedAt string) ConfigInfo {
	return ConfigInfo{
		ConfigID:    cfg.ID,
		Name:        cfg.Spec.Name,
		Labels:      cfg.Spec.Labels,
		CreatedAt:   cfg.Meta.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:   cfg.Meta.UpdatedAt.UTC().Format(time.RFC3339),
		CollectedAt: collectedAt,
		Version:     int64(cfg.Version.Index), //nolint:gosec // raft index fits int64
	}
}
