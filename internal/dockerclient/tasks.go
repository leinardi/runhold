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
	"strings"
	"time"

	"github.com/moby/moby/api/types/swarm"
	"github.com/moby/moby/client"
)

// TaskInfo holds Swarm task facts. Manager-only; calling on a worker returns an error.
type TaskInfo struct {
	TaskID       string
	ServiceID    string
	NodeID       string
	Slot         int64
	ImageRef     string
	ImageDigest  string
	CurrentState string
	DesiredState string
	Error        string
	ExitCode     *int64 // nil when task has not exited
	ContainerID  string
	CollectedAt  string // RFC 3339 UTC
	CreatedAt    string // RFC 3339 UTC; "" = unknown
	StartedAt    string // RFC 3339 UTC; "" = unknown
	FinishedAt   string // RFC 3339 UTC; "" = unknown
	Version      int64  // Swarm's own raft object version (Meta.Version.Index) — see ServiceInfo.Version
}

// ListTasks returns all Swarm tasks. Manager-only.
func (cli *Client) ListTasks(ctx context.Context) ([]TaskInfo, error) {
	listed, err := cli.docker.TaskList(ctx, client.TaskListOptions{})
	if err != nil {
		return nil, fmt.Errorf("task list: %w", err)
	}

	tasks := listed.Items
	now := time.Now().UTC().Format(time.RFC3339)
	result := make([]TaskInfo, 0, len(tasks))

	for idx := range tasks {
		result = append(result, taskInfoFromSwarm(&tasks[idx], now))
	}

	return result, nil
}

func taskInfoFromSwarm(task *swarm.Task, collectedAt string) TaskInfo {
	imageRef, imageDigest := resolveTaskImage(task)

	var exitCode *int64

	containerID := ""

	terminal := isTerminalTaskState(task.Status.State)

	if task.Status.ContainerStatus != nil {
		// Swarm reports a zero ExitCode for a container that is still running; only a task that has
		// ended has an exit code to report.
		if terminal {
			code := int64(task.Status.ContainerStatus.ExitCode)
			exitCode = &code
		}

		containerID = task.Status.ContainerStatus.ContainerID
	}

	createdAt := ""
	if !task.CreatedAt.IsZero() {
		createdAt = task.CreatedAt.UTC().Format(time.RFC3339)
	}

	// Status.Timestamp is when the task entered its *current* state, not when it started
	// running — a single Task snapshot carries no state-transition history. So a start is
	// recorded only from a snapshot that can only have been taken while the task ran as asked:
	// running, with Swarm still wanting it running (or complete, for a job's task). A running task
	// Swarm has told to shut down or be removed is on its way out, and its timestamp is that
	// order's, not its start's. A task observed straight from preparing into a terminal state
	// (rejected) never ran and gets no start at all. The DB upsert (tasks.sql) keeps the first
	// start it was given.
	startedAt := ""

	if ranAsAsked(task) && !task.Status.Timestamp.IsZero() {
		startedAt = task.Status.Timestamp.UTC().Format(time.RFC3339)
	}

	finishedAt := ""

	if terminal && !task.Status.Timestamp.IsZero() {
		finishedAt = task.Status.Timestamp.UTC().Format(time.RFC3339)
	}

	return TaskInfo{
		TaskID:       task.ID,
		ServiceID:    task.ServiceID,
		NodeID:       task.NodeID,
		Slot:         int64(task.Slot),
		ImageRef:     imageRef,
		ImageDigest:  imageDigest,
		CurrentState: string(task.Status.State),
		DesiredState: string(task.DesiredState),
		Error:        task.Status.Err,
		ExitCode:     exitCode,
		ContainerID:  containerID,
		CollectedAt:  collectedAt,
		CreatedAt:    createdAt,
		StartedAt:    startedAt,
		FinishedAt:   finishedAt,
		Version:      int64(task.Version.Index), //nolint:gosec // raft index fits int64
	}
}

// ranAsAsked reports whether a task is running with Swarm still wanting it to: desired running, or
// desired complete for a job's task, which Swarm runs to completion.
func ranAsAsked(task *swarm.Task) bool {
	if task.Status.State != swarm.TaskStateRunning {
		return false
	}

	return task.DesiredState == swarm.TaskStateRunning ||
		task.DesiredState == swarm.TaskStateComplete
}

// isTerminalTaskState reports whether a task in this state has ended and will not run again.
func isTerminalTaskState(state swarm.TaskState) bool {
	switch state {
	case swarm.TaskStateComplete, swarm.TaskStateFailed,
		swarm.TaskStateShutdown, swarm.TaskStateRejected, swarm.TaskStateOrphaned,
		swarm.TaskStateRemove:
		return true
	default:
		return false
	}
}

func resolveTaskImage(task *swarm.Task) (imageRef, imageDigest string) {
	if task.Spec.ContainerSpec == nil {
		return "", ""
	}

	image := task.Spec.ContainerSpec.Image
	if parts := strings.SplitN(image, "@", 2); len(parts) == 2 {
		return parts[0], parts[1]
	}

	return image, ""
}
