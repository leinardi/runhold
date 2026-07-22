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
	"encoding/json"
	"fmt"
	"time"

	"github.com/leinardi/runhold/internal/db/sqlcgen"
)

// dockerEventTimeFormat is a *fixed-width* RFC3339 UTC timestamp.
//
// time.RFC3339Nano must not be used here: it trims trailing zeros from the fraction, so the
// stored text is variable-width. SQLite compares TEXT byte-wise, and '.' (0x2E) sorts before
// 'Z' (0x5A) — so "12:00:00.1Z" would compare *less than* "12:00:00Z". That breaks both
// ORDER BY occurred_at (fractional timestamps jump ahead of later whole-second ones) and the
// retention cutoff (an event 100 ms newer than the cutoff would be pruned as stale).
const dockerEventTimeFormat = "2006-01-02T15:04:05.000000000Z07:00"

// InsertDockerEventParams holds the parameters for InsertDockerEvent.
type InsertDockerEventParams struct {
	AgentID     string
	Type        string
	Action      string
	ActorID     string
	ActorName   string
	ServiceID   string
	ContainerID string
	Scope       string
	Attributes  map[string]string
	OccurredAt  time.Time
	ReceivedAt  time.Time
}

// InsertDockerEvent appends a raw Docker daemon event to the persisted event history.
func (qrs *Queries) InsertDockerEvent(ctx context.Context, params *InsertDockerEventParams) error {
	attributes, err := marshalAttributes(params.Attributes)
	if err != nil {
		return err
	}

	err = qrs.generated.InsertDockerEvent(ctx, sqlcgen.InsertDockerEventParams{
		AgentID:        params.AgentID,
		Type:           params.Type,
		Action:         params.Action,
		ActorID:        params.ActorID,
		ActorName:      params.ActorName,
		ServiceID:      toNullString(params.ServiceID),
		ContainerID:    toNullString(params.ContainerID),
		Scope:          params.Scope,
		AttributesJson: attributes,
		OccurredAt:     params.OccurredAt.UTC().Format(dockerEventTimeFormat),
		ReceivedAt:     params.ReceivedAt.UTC().Format(dockerEventTimeFormat),
	})
	if err != nil {
		return fmt.Errorf("insert docker event %s/%s: %w", params.Type, params.Action, err)
	}

	return nil
}

// ListDockerEventsByService returns the most recent persisted events for a service,
// newest first.
func (qrs *Queries) ListDockerEventsByService(
	ctx context.Context,
	serviceID string,
	limit int64,
) ([]DockerEvent, error) {
	rows, err := qrs.generated.ListDockerEventsByService(
		ctx,
		sqlcgen.ListDockerEventsByServiceParams{
			ServiceID: toNullString(serviceID),
			Limit:     limit,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("list docker events for service %q: %w", serviceID, err)
	}

	return dockerEventsFromRows(rows)
}

// ListDockerEventsByContainer returns the most recent persisted events for a container,
// newest first.
func (qrs *Queries) ListDockerEventsByContainer(
	ctx context.Context,
	containerID string,
	limit int64,
) ([]DockerEvent, error) {
	rows, err := qrs.generated.ListDockerEventsByContainer(
		ctx,
		sqlcgen.ListDockerEventsByContainerParams{
			ContainerID: toNullString(containerID),
			Limit:       limit,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("list docker events for container %q: %w", containerID, err)
	}

	return dockerEventsFromRows(rows)
}

// DeleteStaleDockerEvents removes events that occurred before cutoff.
func (qrs *Queries) DeleteStaleDockerEvents(ctx context.Context, cutoff time.Time) error {
	err := qrs.generated.DeleteStaleDockerEvents(ctx, cutoff.UTC().Format(dockerEventTimeFormat))
	if err != nil {
		return fmt.Errorf("delete stale docker events: %w", err)
	}

	return nil
}

func marshalAttributes(attributes map[string]string) (sql.NullString, error) {
	if len(attributes) == 0 {
		return sql.NullString{}, nil
	}

	encoded, err := json.Marshal(attributes)
	if err != nil {
		return sql.NullString{}, fmt.Errorf("marshal docker event attributes: %w", err)
	}

	return sql.NullString{String: string(encoded), Valid: true}, nil
}

func dockerEventsFromRows(rows []sqlcgen.DockerEvent) ([]DockerEvent, error) {
	result := make([]DockerEvent, 0, len(rows))

	for idx := range rows {
		evt, err := dockerEventFromRow(&rows[idx])
		if err != nil {
			return nil, err
		}

		result = append(result, evt)
	}

	return result, nil
}

func dockerEventFromRow(row *sqlcgen.DockerEvent) (DockerEvent, error) {
	occurredAt, err := time.Parse(dockerEventTimeFormat, row.OccurredAt)
	if err != nil {
		return DockerEvent{}, fmt.Errorf("parse occurred_at %q: %w", row.OccurredAt, err)
	}

	receivedAt, err := time.Parse(dockerEventTimeFormat, row.ReceivedAt)
	if err != nil {
		return DockerEvent{}, fmt.Errorf("parse received_at %q: %w", row.ReceivedAt, err)
	}

	evt := DockerEvent{
		ID:          row.ID,
		AgentID:     row.AgentID,
		Type:        row.Type,
		Action:      row.Action,
		ActorID:     row.ActorID,
		ActorName:   row.ActorName,
		ServiceID:   row.ServiceID,
		ContainerID: row.ContainerID,
		Scope:       row.Scope,
		OccurredAt:  occurredAt,
		ReceivedAt:  receivedAt,
	}

	if row.AttributesJson.Valid {
		attributes := map[string]string{}

		jsonErr := json.Unmarshal([]byte(row.AttributesJson.String), &attributes)
		if jsonErr != nil {
			return DockerEvent{}, fmt.Errorf("unmarshal docker event attributes: %w", jsonErr)
		}

		evt.Attributes = attributes
	}

	return evt, nil
}
