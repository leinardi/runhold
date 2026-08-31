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
	"errors"
	"fmt"

	"github.com/leinardi/runhold/internal/db/sqlcgen"
)

// ComposeDeclarationSnapshot is one agent's whole Compose project set, as applied.
type ComposeDeclarationSnapshot struct {
	AgentID          string
	SessionID        string
	Generation       int64
	Complete         bool
	IncompleteReason string
	CollectedAt      string // RFC 3339 UTC
	Projects         []ComposeProjectDeclaration
}

// ApplyComposeDeclarations records one snapshot, whole, and returns whether it was applied.
//
// The two envelope kinds do different things, and the difference is the whole point of the design:
//
//   - A *complete* snapshot replaces this agent's entire project set. Everything it did not name is
//     deleted, which is how a project that vanished from the agent's configuration stops being
//     claimed as a consumer. Nothing else can retract it — a per-project message would simply stop
//     arriving, and silence retracts nothing.
//   - An *incomplete* snapshot writes what it carries and **deletes nothing**, recording that
//     coverage is unknown. An acquisition that failed halfway must never be read as "those projects
//     are gone", because that reading ends with a network being called safe to remove on the
//     strength of a failure.
//
// Fencing is by session. A generation is monotonic within one connection and meaningless across
// connections, so a snapshot is compared only against a generation recorded by the same session; a
// reconnect resets the comparison. That is also why no tombstones are needed: a project name may
// legitimately reappear later, and a permanent tombstone would have blocked it forever.
//
// The whole application runs in one transaction, so no reader ever sees a project set mid-replace.
func (qrs *Queries) ApplyComposeDeclarations(
	ctx context.Context,
	snapshot *ComposeDeclarationSnapshot,
	updatedAt string,
) (applied bool, err error) {
	applyTx, qtx, err := qrs.BeginTx(ctx)
	if err != nil {
		return false, err
	}

	defer func() { _ = applyTx.Rollback() }() // no-op once Commit has succeeded

	stale, err := qtx.staleGeneration(ctx, snapshot)
	if err != nil {
		return false, err
	}

	if stale {
		return false, nil
	}

	err = qtx.writeComposeProjects(ctx, snapshot)
	if err != nil {
		return false, err
	}

	if snapshot.Complete {
		err = qtx.generated.DeleteComposeProjectDeclarationsFromOtherGenerations(
			ctx,
			sqlcgen.DeleteComposeProjectDeclarationsFromOtherGenerationsParams{
				AgentID:    snapshot.AgentID,
				SessionID:  snapshot.SessionID,
				Generation: snapshot.Generation,
			})
		if err != nil {
			return false, fmt.Errorf(
				"retract compose declarations for %q: %w",
				snapshot.AgentID,
				err,
			)
		}
	}

	err = qtx.generated.UpsertComposeDeclarationCoverage(
		ctx,
		sqlcgen.UpsertComposeDeclarationCoverageParams{
			AgentID:          snapshot.AgentID,
			SessionID:        snapshot.SessionID,
			Generation:       snapshot.Generation,
			Complete:         boolToInt(snapshot.Complete),
			IncompleteReason: nullString(snapshot.IncompleteReason),
			CollectedAt:      snapshot.CollectedAt,
			UpdatedAt:        updatedAt,
		})
	if err != nil {
		return false, fmt.Errorf("record compose declaration coverage for %q: %w",
			snapshot.AgentID, err)
	}

	err = applyTx.Commit()
	if err != nil {
		return false, fmt.Errorf("commit compose declarations for %q: %w", snapshot.AgentID, err)
	}

	return true, nil
}

// staleGeneration reports whether this snapshot has already been superseded within its own session.
func (qrs *Queries) staleGeneration(
	ctx context.Context,
	snapshot *ComposeDeclarationSnapshot,
) (bool, error) {
	current, err := qrs.generated.GetComposeDeclarationCoverage(ctx, snapshot.AgentID)
	if errors.Is(err, sql.ErrNoRows) {
		return false, nil
	}

	if err != nil {
		return false, fmt.Errorf("read compose declaration coverage for %q: %w",
			snapshot.AgentID, err)
	}

	// A generation from another session says nothing about this one: the counter restarts on every
	// connection, so comparing across them would let a fresh session's first snapshot look older
	// than the previous session's last and be dropped.
	if current.SessionID != snapshot.SessionID {
		return false, nil
	}

	return snapshot.Generation <= current.Generation, nil
}

// writeComposeProjects upserts every project the snapshot carries.
func (qrs *Queries) writeComposeProjects(
	ctx context.Context,
	snapshot *ComposeDeclarationSnapshot,
) error {
	for idx := range snapshot.Projects {
		project := &snapshot.Projects[idx]

		services, err := encodeNames(project.Services)
		if err != nil {
			return err
		}

		networks, err := encodeNames(project.NetworkKeys)
		if err != nil {
			return err
		}

		volumes, err := encodeNames(project.VolumeKeys)
		if err != nil {
			return err
		}

		err = qrs.generated.UpsertComposeProjectDeclarations(
			ctx,
			sqlcgen.UpsertComposeProjectDeclarationsParams{
				AgentID:     snapshot.AgentID,
				Project:     project.Project,
				Services:    services,
				NetworkKeys: networks,
				VolumeKeys:  volumes,
				CollectedAt: snapshot.CollectedAt,
				SessionID:   snapshot.SessionID,
				Generation:  snapshot.Generation,
			})
		if err != nil {
			return fmt.Errorf("upsert compose declarations %q/%q: %w",
				snapshot.AgentID, project.Project, err)
		}
	}

	return nil
}

// ListComposeProjectDeclarations returns every agent's declared projects.
func (qrs *Queries) ListComposeProjectDeclarations(
	ctx context.Context,
) ([]ComposeProjectDeclaration, error) {
	rows, err := qrs.generated.ListComposeProjectDeclarations(ctx)
	if err != nil {
		return nil, fmt.Errorf("list compose project declarations: %w", err)
	}

	projects := make([]ComposeProjectDeclaration, 0, len(rows))

	for idx := range rows {
		decoded, decodeErr := composeDeclarationFromRow(&rows[idx])
		if decodeErr != nil {
			return nil, decodeErr
		}

		projects = append(projects, decoded)
	}

	return projects, nil
}

// ListComposeDeclarationCoverage returns every agent's declaration coverage row.
func (qrs *Queries) ListComposeDeclarationCoverage(
	ctx context.Context,
) ([]ComposeDeclarationCoverage, error) {
	rows, err := qrs.generated.ListComposeDeclarationCoverage(ctx)
	if err != nil {
		return nil, fmt.Errorf("list compose declaration coverage: %w", err)
	}

	coverage := make([]ComposeDeclarationCoverage, 0, len(rows))

	for idx := range rows {
		coverage = append(coverage, ComposeDeclarationCoverage{
			AgentID:          rows[idx].AgentID,
			SessionID:        rows[idx].SessionID,
			Generation:       rows[idx].Generation,
			Complete:         rows[idx].Complete != 0,
			IncompleteReason: rows[idx].IncompleteReason.String,
			CollectedAt:      rows[idx].CollectedAt,
			UpdatedAt:        rows[idx].UpdatedAt,
		})
	}

	return coverage, nil
}

func composeDeclarationFromRow(
	row *sqlcgen.ListComposeProjectDeclarationsRow,
) (ComposeProjectDeclaration, error) {
	services, err := decodeNames(row.Services)
	if err != nil {
		return ComposeProjectDeclaration{}, err
	}

	networks, err := decodeNames(row.NetworkKeys)
	if err != nil {
		return ComposeProjectDeclaration{}, err
	}

	volumes, err := decodeNames(row.VolumeKeys)
	if err != nil {
		return ComposeProjectDeclaration{}, err
	}

	return ComposeProjectDeclaration{
		AgentID:     row.AgentID,
		Project:     row.Project,
		Services:    services,
		NetworkKeys: networks,
		VolumeKeys:  volumes,
		CollectedAt: row.CollectedAt,
	}, nil
}

func encodeNames(names []string) (string, error) {
	if len(names) == 0 {
		return "[]", nil
	}

	encoded, err := json.Marshal(names)
	if err != nil {
		return "", fmt.Errorf("encode compose declaration names: %w", err)
	}

	return string(encoded), nil
}

func decodeNames(encoded string) ([]string, error) {
	if encoded == "" {
		return nil, nil
	}

	var names []string

	err := json.Unmarshal([]byte(encoded), &names)
	if err != nil {
		return nil, fmt.Errorf("decode compose declaration names: %w", err)
	}

	return names, nil
}

func boolToInt(value bool) int64 {
	if value {
		return 1
	}

	return 0
}

func nullString(value string) sql.NullString {
	return sql.NullString{String: value, Valid: value != ""}
}
