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

package db

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/leinardi/runhold/internal/db/sqlcgen"
)

// UpsertServiceParams holds the parameters for UpsertService.
type UpsertServiceParams struct {
	ServiceID        string
	AgentID          sql.NullString
	Name             string
	Mode             string
	ReplicasDesired  sql.NullInt64
	ReplicasRunning  sql.NullInt64
	ImageRef         string
	ImageDigest      sql.NullString
	DeclaredImageRef sql.NullString // raw spec image, e.g. nginx:1.27@sha256:…
	Stack            sql.NullString
	Ports            sql.NullString // JSON array
	Labels           sql.NullString // JSON object
	SpecJSON         sql.NullString // JSON object (non-secret fields only)
	CollectedAt      string         // RFC 3339 UTC

	// Update/rollback forensics (§7.3.1). See Service (models.go) for field semantics.
	UpdateState       sql.NullString
	UpdateMsg         sql.NullString
	UpdateStartedAt   sql.NullString
	UpdateCompletedAt sql.NullString
	PreviousImage     sql.NullString
}

// UpsertService inserts or updates a service row identified by service_id.
//

func (qrs *Queries) UpsertService(ctx context.Context, params *UpsertServiceParams) error {
	err := qrs.generated.UpsertService(ctx, sqlcgen.UpsertServiceParams{
		ServiceID:         params.ServiceID,
		AgentID:           params.AgentID,
		Name:              params.Name,
		Mode:              params.Mode,
		ReplicasDesired:   params.ReplicasDesired,
		ReplicasRunning:   params.ReplicasRunning,
		ImageRef:          params.ImageRef,
		ImageDigest:       params.ImageDigest,
		DeclaredImageRef:  params.DeclaredImageRef,
		Stack:             params.Stack,
		Ports:             params.Ports,
		Labels:            params.Labels,
		SpecJson:          params.SpecJSON,
		CollectedAt:       params.CollectedAt,
		UpdateState:       params.UpdateState,
		UpdateMsg:         params.UpdateMsg,
		UpdateStartedAt:   params.UpdateStartedAt,
		UpdateCompletedAt: params.UpdateCompletedAt,
		PreviousImage:     params.PreviousImage,
	})
	if err != nil {
		return fmt.Errorf("upsert service %q: %w", params.ServiceID, err)
	}

	return nil
}

// GetServiceByID returns the service with the given ID, or sql.ErrNoRows if not found.
func (qrs *Queries) GetServiceByID(ctx context.Context, serviceID string) (*Service, error) {
	row, err := qrs.generated.GetServiceByID(ctx, serviceID)
	if err != nil {
		return nil, fmt.Errorf("get service %q: %w", serviceID, err)
	}

	svc := serviceFromRow(&row)

	return &svc, nil
}

// ListServices returns all services ordered by name ascending.
func (qrs *Queries) ListServices(ctx context.Context) ([]Service, error) {
	rows, err := qrs.generated.ListServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}

	services := make([]Service, 0, len(rows))

	for idx := range rows {
		services = append(services, serviceFromRow(&rows[idx]))
	}

	return services, nil
}

// ListServicesByStack returns all services with the given stack label.
func (qrs *Queries) ListServicesByStack(ctx context.Context, stack string) ([]Service, error) {
	rows, err := qrs.generated.ListServicesByStack(ctx, sql.NullString{String: stack, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("list services by stack %q: %w", stack, err)
	}

	services := make([]Service, 0, len(rows))

	for idx := range rows {
		services = append(services, serviceFromRow(&rows[idx]))
	}

	return services, nil
}

// DeleteStaleServices removes service rows collected before the given RFC 3339 timestamp.
func (qrs *Queries) DeleteStaleServices(ctx context.Context, before string) error {
	err := qrs.generated.DeleteStaleServices(ctx, before)
	if err != nil {
		return fmt.Errorf("delete stale services: %w", err)
	}

	return nil
}

// DeleteServiceByID removes the service row with the given id.
func (qrs *Queries) DeleteServiceByID(ctx context.Context, serviceID string) error {
	err := qrs.generated.DeleteServiceByID(ctx, serviceID)
	if err != nil {
		return fmt.Errorf("delete service %q: %w", serviceID, err)
	}

	return nil
}

// PruneServicesNotIn removes service rows for the given agent whose service_id
// is not in the provided set. If keep is empty, all services for the agent are
// removed.
func (qrs *Queries) PruneServicesNotIn(ctx context.Context, agentID string, keep []string) error {
	return qrs.pruneByAgentNotIn(ctx, "services", "service_id", agentID, keep)
}

func serviceFromRow(row *sqlcgen.Service) Service {
	return Service{
		ID:                row.ID,
		ServiceID:         row.ServiceID,
		AgentID:           row.AgentID,
		Name:              row.Name,
		Mode:              row.Mode,
		ReplicasDesired:   row.ReplicasDesired,
		ReplicasRunning:   row.ReplicasRunning,
		ImageRef:          row.ImageRef,
		ImageDigest:       row.ImageDigest,
		DeclaredImageRef:  row.DeclaredImageRef,
		Stack:             row.Stack,
		Ports:             row.Ports,
		Labels:            row.Labels,
		SpecJSON:          row.SpecJson,
		CollectedAt:       row.CollectedAt,
		UpdateState:       row.UpdateState,
		UpdateMsg:         row.UpdateMsg,
		UpdateStartedAt:   row.UpdateStartedAt,
		UpdateCompletedAt: row.UpdateCompletedAt,
		PreviousImage:     row.PreviousImage,
	}
}
