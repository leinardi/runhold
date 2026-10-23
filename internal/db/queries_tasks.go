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

// UpsertTaskParams holds the parameters for UpsertTask.
type UpsertTaskParams struct {
	TaskID       string
	ServiceID    sql.NullString
	NodeID       sql.NullString
	AgentID      sql.NullString
	Slot         sql.NullInt64
	ImageRef     string
	ImageDigest  sql.NullString
	CurrentState string
	DesiredState string
	Error        sql.NullString
	ExitCode     sql.NullInt64
	ContainerID  sql.NullString
	CollectedAt  string         // RFC 3339 UTC
	CreatedAt    sql.NullString // RFC 3339 UTC
	StartedAt    sql.NullString // RFC 3339 UTC
	FinishedAt   sql.NullString // RFC 3339 UTC
	Version      int64          // Swarm raft object version; see dockerclient.ServiceInfo.Version
}

// UpsertTask inserts or updates a task row identified by task_id. The update branch is a no-op
// when params.CollectedAt is older than the row's current collected_at (see the guard on the
// underlying query) — callers that need to detect that no-op use UpsertTaskRows instead.
func (qrs *Queries) UpsertTask(ctx context.Context, params *UpsertTaskParams) error {
	_, err := qrs.UpsertTaskRows(ctx, params)

	return err
}

// UpsertTaskRows is UpsertTask's rows-affected variant: the returned count is 0 when the update
// branch was skipped as stale (see UpsertTask), letting the caller — inventorystore's UpsertTask —
// detect and skip the transition logic a stale write would otherwise trigger.
//
// wrappers around a generated rows-affected upsert, one per table.
//

func (qrs *Queries) UpsertTaskRows(ctx context.Context, params *UpsertTaskParams) (int64, error) {
	rowsAffected, err := qrs.generated.UpsertTask(ctx, sqlcgen.UpsertTaskParams{
		TaskID:       params.TaskID,
		ServiceID:    params.ServiceID,
		NodeID:       params.NodeID,
		AgentID:      params.AgentID,
		Slot:         params.Slot,
		ImageRef:     params.ImageRef,
		ImageDigest:  params.ImageDigest,
		CurrentState: params.CurrentState,
		DesiredState: params.DesiredState,
		Error:        params.Error,
		ExitCode:     params.ExitCode,
		ContainerID:  params.ContainerID,
		CollectedAt:  params.CollectedAt,
		Version:      params.Version,
		CreatedAt:    params.CreatedAt,
		StartedAt:    params.StartedAt,
		FinishedAt:   params.FinishedAt,
	})
	if err != nil {
		return 0, fmt.Errorf("upsert task %q: %w", params.TaskID, err)
	}

	return rowsAffected, nil
}

// GetTaskByID returns the task with the given ID, or sql.ErrNoRows if not found.
func (qrs *Queries) GetTaskByID(ctx context.Context, taskID string) (*Task, error) {
	row, err := qrs.generated.GetTaskByID(ctx, taskID)
	if err != nil {
		return nil, fmt.Errorf("get task %q: %w", taskID, err)
	}

	t := taskFromRow(&row)

	return &t, nil
}

// ListTasks returns all tasks ordered by collected_at DESC.
func (qrs *Queries) ListTasks(ctx context.Context) ([]Task, error) {
	rows, err := qrs.generated.ListTasks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}

	tasks := make([]Task, 0, len(rows))

	for idx := range rows {
		tasks = append(tasks, taskFromRow(&rows[idx]))
	}

	return tasks, nil
}

// TaskState is one Swarm task's current and desired state.
type TaskState struct {
	Current string
	Desired string
}

// TaskStatesByID returns every task's current and desired state keyed by task id, without loading
// the rest of each row.
func (qrs *Queries) TaskStatesByID(ctx context.Context) (map[string]TaskState, error) {
	rows, err := qrs.generated.ListTaskStates(ctx)
	if err != nil {
		return nil, fmt.Errorf("list task states: %w", err)
	}

	byID := make(map[string]TaskState, len(rows))
	for idx := range rows {
		byID[rows[idx].TaskID] = TaskState{
			Current: rows[idx].CurrentState,
			Desired: rows[idx].DesiredState,
		}
	}

	return byID, nil
}

// ListRecentTasksByService returns at most limit tasks for the given service, most recently
// transitioned first. Used by the service event timeline, which only ever renders the head of
// the feed and must not read a whole retention window of task history to do it.
func (qrs *Queries) ListRecentTasksByService(
	ctx context.Context,
	serviceID string,
	limit int64,
) ([]Task, error) {
	rows, err := qrs.generated.ListRecentTasksByService(
		ctx,
		sqlcgen.ListRecentTasksByServiceParams{
			ServiceID: sql.NullString{String: serviceID, Valid: true},
			Limit:     limit,
		},
	)
	if err != nil {
		return nil, fmt.Errorf("list recent tasks by service %q: %w", serviceID, err)
	}

	tasks := make([]Task, 0, len(rows))

	for idx := range rows {
		tasks = append(tasks, taskFromRow(&rows[idx]))
	}

	return tasks, nil
}

// ListTasksByNode returns tasks for the given node_id ordered by collected_at DESC.
func (qrs *Queries) ListTasksByNode(ctx context.Context, nodeID string) ([]Task, error) {
	rows, err := qrs.generated.ListTasksByNode(ctx, sql.NullString{String: nodeID, Valid: true})
	if err != nil {
		return nil, fmt.Errorf("list tasks by node %q: %w", nodeID, err)
	}

	tasks := make([]Task, 0, len(rows))

	for idx := range rows {
		tasks = append(tasks, taskFromRow(&rows[idx]))
	}

	return tasks, nil
}

// ListServiceTaskHistory returns every retained task of a service — current ones first, then by
// slot, then newest attempt first — so replaced and failed attempts stay visible. Use
// ListCurrentTasksByService for one task per slot.
func (qrs *Queries) ListServiceTaskHistory(ctx context.Context, serviceID string) ([]Task, error) {
	rows, err := qrs.generated.ListServiceTaskHistory(
		ctx,
		sql.NullString{String: serviceID, Valid: true},
	)
	if err != nil {
		return nil, fmt.Errorf("list task history of service %q: %w", serviceID, err)
	}

	tasks := make([]Task, 0, len(rows))

	for idx := range rows {
		tasks = append(tasks, taskFromRow(&rows[idx]))
	}

	return tasks, nil
}

// ListTasksByState returns tasks with the given current_state ordered by collected_at DESC.
func (qrs *Queries) ListTasksByState(ctx context.Context, currentState string) ([]Task, error) {
	rows, err := qrs.generated.ListTasksByState(ctx, currentState)
	if err != nil {
		return nil, fmt.Errorf("list tasks by state %q: %w", currentState, err)
	}

	tasks := make([]Task, 0, len(rows))

	for idx := range rows {
		tasks = append(tasks, taskFromRow(&rows[idx]))
	}

	return tasks, nil
}

// ListFailedTasks returns all failed/rejected tasks ordered by completion time, newest first. Feeds the
// update/rollback forensic panel's per-task failure timeline (§7.3.1); bounded by the same
// retention window as the rest of the tasks table.
func (qrs *Queries) ListFailedTasks(ctx context.Context) ([]Task, error) {
	rows, err := qrs.generated.ListFailedTasks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list failed tasks: %w", err)
	}

	tasks := make([]Task, 0, len(rows))

	for idx := range rows {
		tasks = append(tasks, taskFromRow(&rows[idx]))
	}

	return tasks, nil
}

// DeleteStaleTasks removes terminal task rows (complete/failed/shutdown/rejected/orphaned/remove)
// whose finished_at (or created_at/collected_at fallback) is before the given RFC 3339
// timestamp.
func (qrs *Queries) DeleteStaleTasks(ctx context.Context, before string) error {
	err := qrs.generated.DeleteStaleTasks(ctx, sql.NullString{String: before, Valid: before != ""})
	if err != nil {
		return fmt.Errorf("delete stale tasks: %w", err)
	}

	return nil
}

// ListServiceTaskNodeIDs returns the IDs of the nodes holding a service task Swarm still wants —
// desired running, or desired complete for a job — once each, in ID order.
func (qrs *Queries) ListServiceTaskNodeIDs(ctx context.Context) ([]string, error) {
	rows, err := qrs.generated.ListServiceTaskNodeIDs(ctx)
	if err != nil {
		return nil, fmt.Errorf("list service task node IDs: %w", err)
	}

	nodeIDs := make([]string, 0, len(rows))
	for idx := range rows {
		nodeIDs = append(nodeIDs, rows[idx].String)
	}

	return nodeIDs, nil
}

// ListCurrentTasksByService returns the most recent task per slot for a service.
// Historical (replaced) tasks for the same slot are excluded.
func (qrs *Queries) ListCurrentTasksByService(
	ctx context.Context,
	serviceID string,
) ([]Task, error) {
	const query = `
		WITH ranked AS (
			SELECT id, task_id, service_id, node_id, agent_id, slot, image_ref, image_digest,
			       current_state, desired_state, error, exit_code, container_id, collected_at,
			       created_at, started_at, finished_at,
			       ROW_NUMBER() OVER (PARTITION BY COALESCE(CAST(slot AS TEXT), 't_' || task_id) ORDER BY
			           CASE WHEN desired_state != 'shutdown' THEN 0 ELSE 1 END ASC,
			           collected_at DESC
			       ) AS rn
			FROM tasks
			WHERE service_id = ?
		)
		SELECT id, task_id, service_id, node_id, agent_id, slot, image_ref, image_digest,
		       current_state, desired_state, error, exit_code, container_id, collected_at,
		       created_at, started_at, finished_at
		FROM ranked
		WHERE rn = 1
		ORDER BY slot ASC NULLS LAST, task_id ASC`

	rows, err := qrs.raw().QueryContext(ctx, query, serviceID)
	if err != nil {
		return nil, fmt.Errorf("list current tasks by service %q: %w", serviceID, err)
	}

	defer rows.Close()

	var tasks []Task

	for rows.Next() {
		var task Task

		scanErr := rows.Scan(
			&task.ID, &task.TaskID, &task.ServiceID, &task.NodeID, &task.AgentID, &task.Slot,
			&task.ImageRef, &task.ImageDigest, &task.CurrentState, &task.DesiredState,
			&task.Error, &task.ExitCode, &task.ContainerID, &task.CollectedAt,
			&task.CreatedAt, &task.StartedAt, &task.FinishedAt,
		)
		if scanErr != nil {
			return nil, fmt.Errorf("scan task row: %w", scanErr)
		}

		tasks = append(tasks, task)
	}

	err = rows.Err()
	if err != nil {
		return nil, fmt.Errorf("iterate task rows: %w", err)
	}

	return tasks, nil
}

func taskFromRow(row *sqlcgen.Task) Task {
	return Task{
		ID:           row.ID,
		TaskID:       row.TaskID,
		ServiceID:    row.ServiceID,
		NodeID:       row.NodeID,
		AgentID:      row.AgentID,
		Slot:         row.Slot,
		ImageRef:     row.ImageRef,
		ImageDigest:  row.ImageDigest,
		CurrentState: row.CurrentState,
		DesiredState: row.DesiredState,
		Error:        row.Error,
		ExitCode:     row.ExitCode,
		ContainerID:  row.ContainerID,
		CollectedAt:  row.CollectedAt,
		Version:      row.Version,
		CreatedAt:    row.CreatedAt,
		StartedAt:    row.StartedAt,
		FinishedAt:   row.FinishedAt,
	}
}

// CountServicesByNode returns how many distinct services have a task Swarm wants running on each
// node, keyed by node id. A node with none is absent rather than zero.
func (qrs *Queries) CountServicesByNode(ctx context.Context) (map[string]int64, error) {
	rows, err := qrs.generated.CountServicesByNode(ctx)
	if err != nil {
		return nil, fmt.Errorf("count services by node: %w", err)
	}

	counts := make(map[string]int64, len(rows))
	for idx := range rows {
		counts[rows[idx].NodeID.String] = rows[idx].ServiceCount
	}

	return counts, nil
}
