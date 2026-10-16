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

package inventorystore

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// ContainerResult is what UpsertContainer changed, for the caller to publish.
type ContainerResult struct {
	// PreviousStatus is the status stored before this upsert, empty for a new container.
	PreviousStatus string
}

// UpsertContainer writes a container record reported by agentID, keeping the stored health verdict
// and restart count when the record carries no reading of them (see ContainerState).
func (st *Store) UpsertContainer(
	ctx context.Context,
	agentID string,
	rec *wire.ContainerRecord,
) (ContainerResult, error) {
	var labelsJSON sql.NullString

	if len(rec.Labels) > 0 {
		data, marshalErr := json.Marshal(rec.Labels)
		if marshalErr != nil {
			return ContainerResult{}, fmt.Errorf("marshal container labels: %w", marshalErr)
		}

		labelsJSON = sql.NullString{String: string(data), Valid: true}
	}

	var portsJSON sql.NullString

	if len(rec.Ports) > 0 {
		data, marshalErr := json.Marshal(rec.Ports)
		if marshalErr != nil {
			return ContainerResult{}, fmt.Errorf("marshal container ports: %w", marshalErr)
		}

		portsJSON = sql.NullString{String: string(data), Valid: true}
	}

	collectedAt := rec.CollectedAt
	if collectedAt == "" {
		collectedAt = time.Now().UTC().Format(time.RFC3339)
	}

	networksJSON, err := marshalRefList(rec.Networks, "container networks")
	if err != nil {
		return ContainerResult{}, err
	}

	mountsJSON, err := marshalRefList(rec.Mounts, "container mounts")
	if err != nil {
		return ContainerResult{}, err
	}

	repoDigestsJSON, err := marshalRepoDigests(rec.RepoDigests)
	if err != nil {
		return ContainerResult{}, err
	}

	reportsEvidence := rec.ReportsConsumerEvidence()

	previous, err := st.PreviousContainer(ctx, rec.ContainerID)
	if err != nil {
		return ContainerResult{}, err
	}

	previousStatus := previous.Status
	health, restarts := ContainerState(rec, &previous)
	run := ContainerRunState(rec, &previous)

	params := &db.UpsertContainerParams{
		ContainerID:    rec.ContainerID,
		AgentID:        sql.NullString{String: agentID, Valid: true},
		NodeID:         sql.NullString{String: rec.NodeID, Valid: rec.NodeID != ""},
		Name:           rec.Name,
		ImageRef:       rec.ImageRef,
		ImageID:        sql.NullString{String: rec.ImageID, Valid: rec.ImageID != ""},
		ImageDigest:    sql.NullString{String: rec.ImageDigest, Valid: rec.ImageDigest != ""},
		Status:         rec.Status,
		HealthStatus:   health,
		RestartCount:   restarts,
		Ports:          portsJSON,
		Labels:         labelsJSON,
		ComposeProject: sql.NullString{String: rec.ComposeProject, Valid: rec.ComposeProject != ""},
		ComposeService: sql.NullString{String: rec.ComposeService, Valid: rec.ComposeService != ""},
		SwarmTaskID:    sql.NullString{String: rec.SwarmTaskID, Valid: rec.SwarmTaskID != ""},
		SwarmServiceID: sql.NullString{String: rec.SwarmServiceID, Valid: rec.SwarmServiceID != ""},
		CreatedAt:      sql.NullString{String: rec.CreatedAt, Valid: rec.CreatedAt != ""},
		StartedAt:      run.StartedAt,
		FinishedAt:     run.FinishedAt,
		CollectedAt:    collectedAt,
		NetworksJSON:   networksJSON,
		MountsJSON:     mountsJSON,
		// Valid is keyed on whether the agent reports the evidence block at all, NOT on whether it
		// found a platform. An agent that reports the block and found none writes the empty string
		// — a non-NULL value, so the COALESCE in queries/containers.sql overwrites, clearing a
		// platform that has genuinely become unknown (a recreated container on a daemon that no
		// longer populates the manifest descriptor). Keying on the value instead would send NULL
		// for that case, which the same COALESCE reads as "not reported" and preserves the stale
		// platform forever. See wire.ContainerRecord.ReportsConsumerEvidence.
		PlatformOS:      sql.NullString{String: rec.PlatformOS, Valid: reportsEvidence},
		PlatformArch:    sql.NullString{String: rec.PlatformArch, Valid: reportsEvidence},
		RepoDigestsJSON: repoDigestsJSON,
		ExitCode:        run.ExitCode,
		OOMKilled:       run.OOMKilled,
		Error:           run.Error,
	}

	err = st.queries.UpsertContainer(ctx, params)
	if err != nil {
		return ContainerResult{}, fmt.Errorf("upsert container %q: %w", rec.ContainerID, err)
	}

	return ContainerResult{PreviousStatus: previousStatus}, nil
}

// marshalRepoDigests stores a container's repo digests as a JSON array, and none at all as NULL,
// matching ImageDigest: an empty list and a failed image inspect both leave nothing to show, so the
// column does not pretend to tell them apart.
func marshalRepoDigests(digests []string) (sql.NullString, error) {
	if len(digests) == 0 {
		return sql.NullString{}, nil
	}

	data, err := json.Marshal(digests)
	if err != nil {
		return sql.NullString{}, fmt.Errorf("marshal container repo digests: %w", err)
	}

	return sql.NullString{String: string(data), Valid: true}, nil
}

// ContainerFacts is what the previous snapshot of a container still says about it: the status a
// transition is measured against, and the two inspect-only fields a snapshot that could not read
// them must not overwrite.
type ContainerFacts struct {
	Status       string
	HealthStatus sql.NullString
	RestartCount int64
	Run          RunState
}

// PreviousContainer returns the previously collected facts for a container, all zero if the
// container is new — mirrors previousServiceState.
func (st *Store) PreviousContainer(
	ctx context.Context,
	containerID string,
) (ContainerFacts, error) {
	cont, err := st.queries.GetContainerByID(ctx, containerID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return ContainerFacts{}, nil
		}

		return ContainerFacts{}, fmt.Errorf("get container %q: %w", containerID, err)
	}

	return ContainerFacts{
		Status:       cont.Status,
		HealthStatus: cont.HealthStatus,
		RestartCount: cont.RestartCount,
		Run: RunState{
			StartedAt:  cont.StartedAt,
			FinishedAt: cont.FinishedAt,
			ExitCode:   cont.ExitCode,
			OOMKilled:  cont.OOMKilled,
			Error:      cont.Error,
		},
	}, nil
}

// ContainerState picks the health verdict and restart count to store for this snapshot.
//
// Both come from a per-container inspect that can fail on its own, and both have a zero value that
// is also a real reading — no healthcheck configured, and never restarted — so a snapshot that did
// not manage the inspect carries no reading at all rather than a zero one. Storing the zero would
// do real damage in both columns: restart_count is compared against its own previous value to
// stamp restart_count_changed_at, so a 0 written over a 7 makes the next successful reading look
// like a restart that never happened, and a blanked health_status flaps a genuinely unhealthy
// container's danger row off and back. Keeping what is already stored says the same thing the
// snapshot does — nothing new was learned about these two fields.
//
// A pre-2.2 agent never populated either field, so its silence lands here too.
func ContainerState(
	rec *wire.ContainerRecord,
	previous *ContainerFacts,
) (health sql.NullString, restartCount int64) {
	if !rec.StateKnown {
		return previous.HealthStatus, previous.RestartCount
	}

	return sql.NullString{String: rec.HealthStatus, Valid: rec.HealthStatus != ""}, rec.RestartCount
}

// RunState is the run-state record of a container as stored: when it last started and stopped, how
// it exited, whether it was OOM-killed (0/1), and the daemon's error string.
type RunState struct {
	StartedAt  sql.NullString
	FinishedAt sql.NullString
	ExitCode   sql.NullInt64
	OOMKilled  sql.NullInt64
	Error      sql.NullString
}

// ContainerRunState picks the run-state record to store for this snapshot, for the same reason
// ContainerState picks health and restarts: it comes from the per-container inspect, and a
// snapshot whose inspect failed has learned nothing about it.
//
// Unlike health and restarts, though, the record describes one particular run, and a listed status
// that differs from the stored one says the run has changed — a running container that has since
// crashed, or an exited one started again. What the stored record says about the old run is then
// not an answer about the new one, so a field this snapshot did not read becomes unknown rather
// than being carried across: a running container's exit 0 kept into an exited row would read as a
// clean finish nobody observed. With the status unchanged, the stored record stands.
//
// Within a snapshot that did read the state, the two times are always the agent's answer — an empty
// one is a container that never started or has never stopped. The exit fields are the agent's
// answer when it sent them; nil is an agent that predates reporting them, whose silence is treated
// like an unread inspect for those three fields. An empty error string is stored as NULL: the daemon
// reports "no error" that way, and the column does not tell the two apart.
func ContainerRunState(rec *wire.ContainerRecord, previous *ContainerFacts) RunState {
	carried := previous.Run
	if rec.Status != previous.Status {
		carried = RunState{}
	}

	if !rec.StateKnown {
		return carried
	}

	run := RunState{
		StartedAt:  sql.NullString{String: rec.StartedAt, Valid: rec.StartedAt != ""},
		FinishedAt: sql.NullString{String: rec.FinishedAt, Valid: rec.FinishedAt != ""},
		ExitCode:   carried.ExitCode,
		OOMKilled:  carried.OOMKilled,
		Error:      carried.Error,
	}

	if rec.ExitCode != nil {
		run.ExitCode = sql.NullInt64{Int64: *rec.ExitCode, Valid: true}
	}

	if rec.OOMKilled != nil {
		var killed int64
		if *rec.OOMKilled {
			killed = 1
		}

		run.OOMKilled = sql.NullInt64{Int64: killed, Valid: true}
	}

	if rec.Error != nil {
		run.Error = sql.NullString{String: *rec.Error, Valid: *rec.Error != ""}
	}

	return run
}
