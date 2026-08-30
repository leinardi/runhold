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

package db //nolint:dupl // structurally identical to queries_configs.go by design — both tables are metadata-only with the same CRUD shape

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/leinardi/runhold/internal/db/sqlcgen"
)

// UpsertSecretParams holds the parameters for UpsertSecret.
// Secret values are NEVER stored — metadata only.
type UpsertSecretParams struct {
	SecretID    string
	AgentID     sql.NullString
	Name        string
	Labels      sql.NullString // JSON object
	CreatedAt   sql.NullString // RFC 3339 UTC
	UpdatedAt   sql.NullString // RFC 3339 UTC
	CollectedAt string         // RFC 3339 UTC
	Version     int64          // Swarm raft object version; see dockerclient.ServiceInfo.Version
}

// UpsertSecret inserts or updates a secret row identified by secret_id.
func (qrs *Queries) UpsertSecret(ctx context.Context, params *UpsertSecretParams) error {
	err := qrs.generated.UpsertSecret(ctx, sqlcgen.UpsertSecretParams{
		SecretID:    params.SecretID,
		AgentID:     params.AgentID,
		Name:        params.Name,
		Labels:      params.Labels,
		CreatedAt:   params.CreatedAt,
		UpdatedAt:   params.UpdatedAt,
		CollectedAt: params.CollectedAt,
		Version:     params.Version,
	})
	if err != nil {
		return fmt.Errorf("upsert secret %q: %w", params.SecretID, err)
	}

	return nil
}

// GetSecretByID returns the secret with the given ID, or sql.ErrNoRows if not found.
func (qrs *Queries) GetSecretByID(ctx context.Context, secretID string) (*Secret, error) {
	row, err := qrs.generated.GetSecretByID(ctx, secretID)
	if err != nil {
		return nil, fmt.Errorf("get secret %q: %w", secretID, err)
	}

	s := secretFromRow(&row)

	return &s, nil
}

// ListSecrets returns all secrets ordered by name ascending.
func (qrs *Queries) ListSecrets(ctx context.Context) ([]Secret, error) {
	rows, err := qrs.generated.ListSecrets(ctx)
	if err != nil {
		return nil, fmt.Errorf("list secrets: %w", err)
	}

	secrets := make([]Secret, 0, len(rows))

	for idx := range rows {
		secrets = append(secrets, secretFromRow(&rows[idx]))
	}

	return secrets, nil
}

// ListSecretsByAgent returns secrets visible to the given agent.
func (qrs *Queries) ListSecretsByAgent(ctx context.Context, agentID string) ([]Secret, error) {
	rows, err := qrs.generated.ListSecretsByAgent(ctx, sql.NullString{String: agentID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("list secrets by agent %q: %w", agentID, err)
	}

	secrets := make([]Secret, 0, len(rows))

	for idx := range rows {
		secrets = append(secrets, secretFromRow(&rows[idx]))
	}

	return secrets, nil
}

// DeleteStaleSecrets removes secret rows collected before the given RFC 3339 timestamp.
func (qrs *Queries) DeleteStaleSecrets(ctx context.Context, before string) error {
	err := qrs.generated.DeleteStaleSecrets(ctx, before)
	if err != nil {
		return fmt.Errorf("delete stale secrets: %w", err)
	}

	return nil
}

// DeleteSecretByID removes the secret row with the given id.
func (qrs *Queries) DeleteSecretByID(ctx context.Context, secretID string) error {
	err := qrs.generated.DeleteSecretByID(ctx, secretID)
	if err != nil {
		return fmt.Errorf("delete secret %q: %w", secretID, err)
	}

	return nil
}

// ForgetSecret removes a secret row and tombstones it, in one transaction.
//
// A manager snapshot collected before the removal can still be in flight, and without the
// tombstone the next upsert would re-insert the secret Runhold has just removed.
func (qrs *Queries) ForgetSecret(ctx context.Context, secretID, collectedAt string) error {
	return qrs.forgetAndTombstone(ctx, "secret", secretID, collectedAt, func(qtx *Queries) error {
		return qtx.DeleteSecretByID(ctx, secretID)
	})
}

func secretFromRow(row *sqlcgen.Secret) Secret {
	return Secret{
		ID:          row.ID,
		SecretID:    row.SecretID,
		AgentID:     row.AgentID,
		Name:        row.Name,
		Labels:      row.Labels,
		CreatedAt:   row.CreatedAt,
		UpdatedAt:   row.UpdatedAt,
		CollectedAt: row.CollectedAt,
		Version:     row.Version,
	}
}

// PruneSecretsNotIn removes secret rows whose secret_id is not in keep. Secrets are a
// cluster-wide Swarm resource every connected manager agent lists in full (not owned by any
// single agent), so this deliberately does not scope by agent_id. Callers must only invoke this
// with a keep list from a snapshot already established as authoritative (the confirmed Swarm
// leader — see internal/transport/hub.clusterWideKindsStep) — see pruneAndTombstone.
func (qrs *Queries) PruneSecretsNotIn(ctx context.Context, keep []string) error {
	return qrs.pruneAndTombstone(ctx, "secrets", "secret_id", "secret", keep)
}
