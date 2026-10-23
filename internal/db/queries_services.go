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
	CreatedAt        sql.NullString // RFC 3339 UTC; NULL-preserving on update -- see Service.CreatedAt
	Version          int64          // Swarm raft object version; see dockerclient.ServiceInfo.Version

	// Update/rollback forensics (§7.3.1). See Service (models.go) for field semantics.
	UpdateState       sql.NullString
	UpdateMsg         sql.NullString
	UpdateStartedAt   sql.NullString
	UpdateCompletedAt sql.NullString
	PreviousImage     sql.NullString

	// Sanitized consumer references (migration 029) -- JSON arrays of identity-only
	// wire.ObjectRef, never values and never the spec itself. NULL-preserving on update
	// (COALESCE in queries/services.sql) so a pre-2.1 agent's snapshot cannot erase what a 2.1
	// agent already reported for the same service during a rolling upgrade.
	NetworkRefsJSON sql.NullString
	ConfigRefsJSON  sql.NullString
	SecretRefsJSON  sql.NullString
}

// UpsertService inserts or updates a service row identified by service_id. The update branch is a
// no-op when params.CollectedAt is older than the row's current collected_at (see the guard on
// the underlying query) — callers that need to detect that no-op, rather than just ignore it, use
// UpsertServiceRows instead.
func (qrs *Queries) UpsertService(ctx context.Context, params *UpsertServiceParams) error {
	_, err := qrs.UpsertServiceRows(ctx, params)

	return err
}

// UpsertServiceRows is UpsertService's rows-affected variant: the returned count is 0 when the
// update branch was skipped as stale (see UpsertService), letting the caller — hub.go's
// upsertService — detect and skip the transition/notification logic that stale write would
// otherwise have triggered.
func (qrs *Queries) UpsertServiceRows(
	ctx context.Context,
	params *UpsertServiceParams,
) (int64, error) {
	rowsAffected, err := qrs.generated.UpsertService(ctx, sqlcgen.UpsertServiceParams{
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
		Version:           params.Version,
		UpdateState:       params.UpdateState,
		UpdateMsg:         params.UpdateMsg,
		UpdateStartedAt:   params.UpdateStartedAt,
		UpdateCompletedAt: params.UpdateCompletedAt,
		PreviousImage:     params.PreviousImage,
		NetworkRefsJson:   params.NetworkRefsJSON,
		ConfigRefsJson:    params.ConfigRefsJSON,
		SecretRefsJson:    params.SecretRefsJSON,
		CreatedAt:         params.CreatedAt,
	})
	if err != nil {
		return 0, fmt.Errorf("upsert service %q: %w", params.ServiceID, err)
	}

	return rowsAffected, nil
}

// GetServiceByID returns the service with the given ID, or sql.ErrNoRows if not found.
// ReplicasRunning is a live count from tasks, not the stored column — see the comment on
// GetServiceByID in queries/services.sql for why the stored value can't be trusted.
func (qrs *Queries) GetServiceByID(ctx context.Context, serviceID string) (*Service, error) {
	row, err := qrs.generated.GetServiceByID(ctx, serviceID)
	if err != nil {
		return nil, fmt.Errorf("get service %q: %w", serviceID, err)
	}

	svc := serviceFromGetByIDRow(&row)

	return &svc, nil
}

// ListServices returns all services ordered by name ascending. ReplicasRunning is a live count
// from tasks — see GetServiceByID.
func (qrs *Queries) ListServices(ctx context.Context) ([]Service, error) {
	rows, err := qrs.generated.ListServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}

	services := make([]Service, 0, len(rows))

	for idx := range rows {
		services = append(services, serviceFromListRow(&rows[idx]))
	}

	return services, nil
}

// ListServicesByStack returns all services with the given stack label. ReplicasRunning is a
// live count from tasks — see GetServiceByID.
func (qrs *Queries) ListServicesByStack(ctx context.Context, stack string) ([]Service, error) {
	rows, err := qrs.generated.ListServicesByStack(ctx, sql.NullString{String: stack, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("list services by stack %q: %w", stack, err)
	}

	services := make([]Service, 0, len(rows))

	for idx := range rows {
		services = append(services, serviceFromByStackRow(&rows[idx]))
	}

	return services, nil
}

// ServiceLabelsByID returns every service's stored label blob keyed by service id, without
// loading the specs ListServices carries.
func (qrs *Queries) ServiceLabelsByID(ctx context.Context) (map[string]sql.NullString, error) {
	rows, err := qrs.generated.ListServiceLabels(ctx)
	if err != nil {
		return nil, fmt.Errorf("list service labels: %w", err)
	}

	byID := make(map[string]sql.NullString, len(rows))
	for idx := range rows {
		byID[rows[idx].ServiceID] = rows[idx].Labels
	}

	return byID, nil
}

// DeleteServiceByID removes the service row with the given id.
func (qrs *Queries) DeleteServiceByID(ctx context.Context, serviceID string) error {
	err := qrs.generated.DeleteServiceByID(ctx, serviceID)
	if err != nil {
		return fmt.Errorf("delete service %q: %w", serviceID, err)
	}

	return nil
}

// PruneServicesNotIn removes service rows whose service_id is not in keep. Services are a
// cluster-wide Swarm resource every connected manager agent lists in full (not owned by any
// single agent), so this deliberately does not scope by agent_id. Callers must only invoke this
// with a keep list from a snapshot already established as authoritative (the confirmed Swarm
// leader — see internal/transport/hub.clusterWideKindsStep) — see pruneAndTombstone.
func (qrs *Queries) PruneServicesNotIn(ctx context.Context, keep []string) error {
	return qrs.pruneAndTombstone(ctx, "services", "service_id", "service", keep)
}

// serviceFromGetByIDRow, serviceFromListRow and serviceFromByStackRow each map one of
// GetServiceByID/ListServices/ListServicesByStack's row types to Service. The three query-specific
// row types (sqlc generates one per query since each SELECT lists replicas_running as a computed
// subquery rather than the raw column — see queries/services.sql) are structurally identical, but
// Go has no structural typing, so each gets its own thin mapper rather than a shared one.

// by design (see comment above) but maps a distinct generated row type
//
//nolint:dupl // field-for-field row mapper; token-matches serviceFromListRow/serviceFromByStackRow
func serviceFromGetByIDRow(row *sqlcgen.GetServiceByIDRow) Service {
	return Service{
		ID:                row.ID,
		ServiceID:         row.ServiceID,
		AgentID:           row.AgentID,
		Name:              row.Name,
		Mode:              row.Mode,
		ReplicasDesired:   row.ReplicasDesired,
		ReplicasRunning:   sql.NullInt64{Int64: row.ReplicasRunning, Valid: true},
		ImageRef:          row.ImageRef,
		ImageDigest:       row.ImageDigest,
		DeclaredImageRef:  row.DeclaredImageRef,
		Stack:             row.Stack,
		Ports:             row.Ports,
		Labels:            row.Labels,
		SpecJSON:          row.SpecJson,
		CollectedAt:       row.CollectedAt,
		Version:           row.Version,
		UpdateState:       row.UpdateState,
		UpdateMsg:         row.UpdateMsg,
		UpdateStartedAt:   row.UpdateStartedAt,
		UpdateCompletedAt: row.UpdateCompletedAt,
		PreviousImage:     row.PreviousImage,
		NetworkRefsJSON:   row.NetworkRefsJson,
		ConfigRefsJSON:    row.ConfigRefsJson,
		SecretRefsJSON:    row.SecretRefsJson,
		CreatedAt:         row.CreatedAt,
	}
}

// but maps a distinct generated row type (sqlc emits one struct per query)
//
//nolint:dupl // field-for-field row mapper; happens to token-match serviceFromGetByIDRow's shape
func serviceFromListRow(row *sqlcgen.ListServicesRow) Service {
	return Service{
		ID:                row.ID,
		ServiceID:         row.ServiceID,
		AgentID:           row.AgentID,
		Name:              row.Name,
		Mode:              row.Mode,
		ReplicasDesired:   row.ReplicasDesired,
		ReplicasRunning:   sql.NullInt64{Int64: row.ReplicasRunning, Valid: true},
		ImageRef:          row.ImageRef,
		ImageDigest:       row.ImageDigest,
		DeclaredImageRef:  row.DeclaredImageRef,
		Stack:             row.Stack,
		Ports:             row.Ports,
		Labels:            row.Labels,
		SpecJSON:          row.SpecJson,
		CollectedAt:       row.CollectedAt,
		Version:           row.Version,
		UpdateState:       row.UpdateState,
		UpdateMsg:         row.UpdateMsg,
		UpdateStartedAt:   row.UpdateStartedAt,
		UpdateCompletedAt: row.UpdateCompletedAt,
		PreviousImage:     row.PreviousImage,
		NetworkRefsJSON:   row.NetworkRefsJson,
		ConfigRefsJSON:    row.ConfigRefsJson,
		SecretRefsJSON:    row.SecretRefsJson,
		CreatedAt:         row.CreatedAt,
	}
}

// but maps a distinct generated row type (sqlc emits one struct per query)
//
//nolint:dupl // field-for-field row mapper; happens to token-match serviceFromGetByIDRow's shape
func serviceFromByStackRow(row *sqlcgen.ListServicesByStackRow) Service {
	return Service{
		ID:                row.ID,
		ServiceID:         row.ServiceID,
		AgentID:           row.AgentID,
		Name:              row.Name,
		Mode:              row.Mode,
		ReplicasDesired:   row.ReplicasDesired,
		ReplicasRunning:   sql.NullInt64{Int64: row.ReplicasRunning, Valid: true},
		ImageRef:          row.ImageRef,
		ImageDigest:       row.ImageDigest,
		DeclaredImageRef:  row.DeclaredImageRef,
		Stack:             row.Stack,
		Ports:             row.Ports,
		Labels:            row.Labels,
		SpecJSON:          row.SpecJson,
		CollectedAt:       row.CollectedAt,
		Version:           row.Version,
		UpdateState:       row.UpdateState,
		UpdateMsg:         row.UpdateMsg,
		UpdateStartedAt:   row.UpdateStartedAt,
		UpdateCompletedAt: row.UpdateCompletedAt,
		PreviousImage:     row.PreviousImage,
		NetworkRefsJSON:   row.NetworkRefsJson,
		ConfigRefsJSON:    row.ConfigRefsJson,
		SecretRefsJSON:    row.SecretRefsJson,
		CreatedAt:         row.CreatedAt,
	}
}
