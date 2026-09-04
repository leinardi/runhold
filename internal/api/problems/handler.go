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

// Package problems implements GET /api/problems — the controller's answer to "what should I look
// at now", read by the Dashboard's Current Problems section and by the sidebar's attention badge.
//
// The handler only gathers and encodes; every rule about what counts as a problem, and about when
// one stops being one, lives in internal/problems so it can be tested without a router.
package problems

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/labels"
	"github.com/leinardi/runhold/internal/problems"
)

const contentTypeJSON = "application/json"

// refreshHistoryLimit is how far back the projection reads refresh runs.
//
// It is generous because the feed deduplicates by target and then drops everything already
// resolved: the rows that survive are far fewer than the rows read, and a limit tight enough to
// truncate would silently drop whichever targets happened to fail longest ago.
const refreshHistoryLimit = 200

// ImageDefaults supplies the controller-wide image policy defaults. It is the same narrow interface
// the services and workloads handlers take, so all three derive a target's update state from the
// identical defaults rather than from three copies of the configuration.
type ImageDefaults interface {
	Defaults() labels.Defaults
}

// Thresholds are the configured judgements applied to agent-reported host readings
// (config.TelemetryConfig).
type Thresholds struct {
	DiskWarnPercent     int
	DiskCriticalPercent int
	RestartWindow       time.Duration
}

// Handler serves /api/problems.
type Handler struct {
	queries    *db.Queries
	defaults   ImageDefaults
	thresholds Thresholds
	// now is the clock the projection is evaluated against. It is a field rather than a direct
	// time.Now call so that one request evaluates every window against a single instant; the seam
	// tests use to place a restart inside or outside a window is problems.Options.Now, one layer
	// down, where the windows are actually applied.
	now func() time.Time
}

// New returns a Handler.
func New(queries *db.Queries, defaults ImageDefaults, thresholds Thresholds) *Handler {
	return &Handler{
		queries:    queries,
		defaults:   defaults,
		thresholds: thresholds,
		now:        time.Now,
	}
}

type problemJSON struct {
	ID         string `json:"id"`
	Kind       string `json:"kind"`
	Severity   string `json:"severity"`
	Title      string `json:"title"`
	Detail     string `json:"detail"`
	TargetType string `json:"targetType"`
	TargetID   string `json:"targetId"`
	NodeID     string `json:"nodeId,omitempty"`
	Since      string `json:"since,omitempty"`
}

type problemListJSON struct {
	Items []problemJSON `json:"items"`
	Total int           `json:"total"`
}

// List handles GET /api/problems.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	snap, err := hdl.readSnapshot(req.Context())
	if err != nil {
		apierr.WriteInternal(resp, "read problems snapshot", err)

		return
	}

	found := problems.Project(snap, &problems.Options{
		Now:                 hdl.now().UTC(),
		Defaults:            hdl.imageDefaults(),
		DiskWarnPercent:     hdl.thresholds.DiskWarnPercent,
		DiskCriticalPercent: hdl.thresholds.DiskCriticalPercent,
		RestartWindow:       hdl.thresholds.RestartWindow,
	})

	items := make([]problemJSON, 0, len(found))
	for idx := range found {
		items = append(items, toJSON(&found[idx]))
	}

	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(problemListJSON{Items: items, Total: len(items)})
	if encErr != nil {
		apierr.WriteInternal(resp, "encode problems", encErr)
	}
}

func toJSON(prob *problems.Problem) problemJSON {
	return problemJSON{
		ID:         prob.ID,
		Kind:       string(prob.Kind),
		Severity:   string(prob.Severity),
		Title:      prob.Title,
		Detail:     prob.Detail,
		TargetType: prob.TargetType,
		TargetID:   prob.TargetID,
		NodeID:     prob.NodeID,
		Since:      prob.Since,
	}
}

func (hdl *Handler) imageDefaults() labels.Defaults {
	if hdl.defaults == nil {
		return labels.Defaults{}
	}

	return hdl.defaults.Defaults()
}

// readSnapshot loads everything the projection reads, in one read transaction.
//
// The transaction is the point: the projection cross-references ten tables — it resolves a refresh
// failure against the target's current check, and suppresses a registry problem against a refresh
// one — and reading them independently would let an inventory cycle land between two of the reads.
// The projection would then be reasoning about a service that already has a newer check, or a
// container that no longer exists, and would answer confidently about a state that never held.
//
// Each load is fatal rather than best-effort: a feed that silently dropped the half it could not
// read would report fewer problems than there are, which is the one failure mode a
// needs-attention surface must not have.
func (hdl *Handler) readSnapshot(ctx context.Context) (*problems.Snapshot, error) {
	readTx, qtx, err := hdl.queries.BeginTx(ctx)
	if err != nil {
		return nil, fmt.Errorf("begin problems read transaction: %w", err)
	}

	defer func() { _ = readTx.Rollback() }()

	snap := &problems.Snapshot{}

	snap.Services, err = qtx.ListServices(ctx)
	if err != nil {
		return nil, fmt.Errorf("list services: %w", err)
	}

	snap.FailedTasks, err = qtx.ListFailedTasks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list failed tasks: %w", err)
	}

	snap.Containers, err = qtx.ListContainers(ctx)
	if err != nil {
		return nil, fmt.Errorf("list containers: %w", err)
	}

	snap.Agents, err = qtx.ListAgents(ctx)
	if err != nil {
		return nil, fmt.Errorf("list agents: %w", err)
	}

	snap.Nodes, err = qtx.ListNodes(ctx)
	if err != nil {
		return nil, fmt.Errorf("list nodes: %w", err)
	}

	snap.ImageChecks, err = qtx.ListImageChecks(ctx)
	if err != nil {
		return nil, fmt.Errorf("list image checks: %w", err)
	}

	return readHistorySnapshot(ctx, qtx, snap)
}

// readHistorySnapshot loads the half of the snapshot that is history rather than inventory. Split
// from readSnapshot only to keep each within the project's complexity budget; it runs on the same
// transaction, so the two halves are still one consistent read.
func readHistorySnapshot(
	ctx context.Context,
	qtx *db.Queries,
	snap *problems.Snapshot,
) (*problems.Snapshot, error) {
	var err error

	snap.RefreshFailures, err = qtx.ListRecentFailedImageUpdateRuns(ctx, refreshHistoryLimit)
	if err != nil {
		return nil, fmt.Errorf("list recent failed refresh runs: %w", err)
	}

	snap.LastApplied, err = qtx.LatestAppliedImageUpdateRunPerTarget(ctx)
	if err != nil {
		return nil, fmt.Errorf("list latest applied refresh runs: %w", err)
	}

	snap.JobRuns, err = qtx.LatestOpsRunPerJob(ctx)
	if err != nil {
		return nil, fmt.Errorf("list latest job runs: %w", err)
	}

	snap.Telemetry, err = qtx.ListAgentTelemetry(ctx)
	if err != nil {
		return nil, fmt.Errorf("list agent telemetry: %w", err)
	}

	return snap, nil
}
