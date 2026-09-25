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

//nolint:dupl // structurally identical to configs.go — both collect metadata-only swarm resources
package dockerclient

import (
	"context"
	"fmt"
	"time"

	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"
)

// SecretInfo holds Swarm secret metadata. Values are NEVER included.
// Manager-only; calling on a worker returns an error.
type SecretInfo struct {
	SecretID    string            `json:"secretId"`
	Name        string            `json:"name"`
	Labels      map[string]string `json:"labels,omitempty"`
	CreatedAt   string            `json:"createdAt"`   // RFC 3339 UTC
	UpdatedAt   string            `json:"updatedAt"`   // RFC 3339 UTC
	CollectedAt string            `json:"collectedAt"` // RFC 3339 UTC
	Version     int64             `json:"version"`     // Swarm raft object version — see ServiceInfo.Version
}

// ListSecrets returns Swarm secret metadata. Values are never included. Manager-only.
func (cli *Client) ListSecrets(ctx context.Context) ([]SecretInfo, error) {
	listed, err := cli.docker.SecretList(ctx, client.SecretListOptions{})
	if err != nil {
		return nil, fmt.Errorf("secret list: %w", err)
	}

	secrets := listed.Items
	now := time.Now().UTC().Format(time.RFC3339)
	result := make([]SecretInfo, 0, len(secrets))

	for idx := range secrets {
		result = append(result, secretInfoFromSwarm(&secrets[idx], now))
	}

	return result, nil
}

// secretInfoFromSwarm maps a swarm.Secret to SecretInfo.
// The Spec.Data field is deliberately not accessed — secret values are never stored or logged.
func secretInfoFromSwarm(sec *swarm.Secret, collectedAt string) SecretInfo {
	return SecretInfo{
		SecretID:    sec.ID,
		Name:        sec.Spec.Name,
		Labels:      sec.Spec.Labels,
		CreatedAt:   sec.Meta.CreatedAt.UTC().Format(time.RFC3339),
		UpdatedAt:   sec.Meta.UpdatedAt.UTC().Format(time.RFC3339),
		CollectedAt: collectedAt,
		Version:     int64(sec.Version.Index), //nolint:gosec // raft index fits int64
	}
}
