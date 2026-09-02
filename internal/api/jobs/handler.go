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

// Package jobs implements HTTP handlers for /api/jobs and /api/maintenance/runs.
package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/protectoverride"
)

const contentTypeJSON = "application/json"

// scheduler is the subset of *scheduler.Scheduler the handler needs — kept narrow so tests can
// fake it without constructing a real cron.Cron.
type scheduler interface {
	NextRun(jobName string) (time.Time, bool)
}

// runner is the subset of *maintenance.Runner the handler needs.
type runner interface {
	Jobs() []maintenance.JobDefinition
	Run(
		ctx context.Context,
		jobName string,
		opts maintenance.RunOptions,
	) (maintenance.RunReport, error)
	RunAsync(
		ctx context.Context,
		jobName string,
		opts maintenance.RunOptions,
	) (maintenance.RunReport, error)
	ResolveJobTargets(ctx context.Context) (map[string][]maintenance.JobTargetNode, error)
}

type jobRunRequestJSON struct {
	DryRun bool `json:"dryRun"`
}

type jobRunAcceptedJSON struct {
	RunID  string `json:"runId"`
	Status string `json:"status"`
}

type jobJSON struct {
	Name     string              `json:"name"`
	Type     string              `json:"type"`
	Source   string              `json:"source"`
	Enabled  bool                `json:"enabled"`
	Schedule string              `json:"schedule"`
	NextRun  *string             `json:"nextRun,omitempty"`
	LastRun  *maintenanceRunJSON `json:"lastRun,omitempty"`
	// PrunePolicy echoes the configured policy for the prune job (maintenance.md §10.6: policy
	// keys must be visible on the job's own page, not only in a run/preview report). Only set for
	// JobTypePrune; unlike MaintenanceRun.PrunePolicy this is the static config, always present.
	PrunePolicy *maintenance.PrunePolicySummary `json:"prunePolicy,omitempty"`
	// TargetNodes is the node set this job would currently target, with live agent
	// reachability — always [] for scan (never dispatches).
	TargetNodes []jobTargetNodeJSON `json:"targetNodes"`
}

type jobTargetNodeJSON struct {
	// NodeID is empty for a target whose host is not a Swarm node; AgentID names it then. Exactly
	// one of the two is set, so a client can tell which surface an ID belongs to instead of
	// resolving an agent ID as a node and finding nothing.
	NodeID     string `json:"nodeId"`
	AgentID    string `json:"agentId,omitempty"`
	Hostname   string `json:"hostname"`
	AgentState string `json:"agentState"`
}

type jobListJSON struct {
	Items []jobJSON `json:"items"`
	Total int       `json:"total"`
}

type maintenanceRunJSON struct {
	RunID     string                     `json:"runId"`
	JobName   string                     `json:"jobName"`
	JobType   string                     `json:"jobType"`
	Trigger   string                     `json:"trigger"`
	Actor     string                     `json:"actor"`
	Status    string                     `json:"status"`
	DryRun    bool                       `json:"dryRun"`
	StartedAt string                     `json:"startedAt"`
	EndedAt   *string                    `json:"endedAt,omitempty"`
	Summary   *maintenance.RunSummary    `json:"summary,omitempty"`
	Targets   []maintenance.TargetResult `json:"targets,omitempty"`
	// PrunePolicy echoes the applied policy for a prune run (maintenance.md §10.6). Only populated
	// on the live report returned by a manual dry-run trigger — not persisted to ops_history, so
	// GetRun/ListRuns never set it (see maintenance.RunReport.PrunePolicy).
	PrunePolicy *maintenance.PrunePolicySummary `json:"prunePolicy,omitempty"`
}

type maintenanceRunListJSON struct {
	Items []maintenanceRunJSON `json:"items"`
	Total int64                `json:"total"`
}

// Handler serves /api/jobs and /api/maintenance/runs.
type Handler struct {
	runner  runner
	sched   scheduler
	queries *db.Queries
}

// New returns a Handler.
func New(rn runner, sched scheduler, queries *db.Queries) *Handler {
	return &Handler{runner: rn, sched: sched, queries: queries}
}

// List handles GET /api/jobs.
func (hdl *Handler) List(resp http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	defs := hdl.runner.Jobs()

	latest, err := hdl.queries.LatestOpsRunPerJob(ctx)
	if err != nil {
		apierr.WriteInternal(resp, "list latest ops runs", err)

		return
	}

	latestByJob := make(map[string]db.OpsHistory, len(latest))
	for idx := range latest {
		latestByJob[latest[idx].JobName] = latest[idx]
	}

	targetsByJob, err := hdl.runner.ResolveJobTargets(ctx)
	if err != nil {
		apierr.WriteInternal(resp, "resolve job targets", err)

		return
	}

	items := make([]jobJSON, 0, len(defs))

	for idx := range defs {
		def := &defs[idx]

		var nextRun *string

		if next, ok := hdl.sched.NextRun(def.Name); ok {
			formatted := next.UTC().Format(time.RFC3339)
			nextRun = &formatted
		}

		var lastRun *maintenanceRunJSON

		if row, ok := latestByJob[def.Name]; ok {
			converted, convErr := opsHistoryToJSON(&row, false)
			if convErr != nil {
				apierr.WriteInternal(resp, "decode last ops run", convErr)

				return
			}

			lastRun = &converted
		}

		var prunePolicy *maintenance.PrunePolicySummary

		if def.Type == maintenance.JobTypePrune {
			policy := maintenance.NewPrunePolicySummary(def.PrunePolicy)
			prunePolicy = &policy
		}

		targetNodes := make([]jobTargetNodeJSON, 0, len(targetsByJob[def.Name]))
		for _, node := range targetsByJob[def.Name] {
			targetNodes = append(targetNodes, jobTargetNodeJSON{
				NodeID:     node.NodeID,
				AgentID:    node.AgentID,
				Hostname:   node.Hostname,
				AgentState: node.AgentState,
			})
		}

		items = append(items, jobJSON{
			Name:        def.Name,
			Type:        string(def.Type),
			Source:      def.Source,
			Enabled:     def.Enabled,
			Schedule:    def.Schedule,
			NextRun:     nextRun,
			LastRun:     lastRun,
			PrunePolicy: prunePolicy,
			TargetNodes: targetNodes,
		})
	}

	writeJSON(resp, jobListJSON{Items: items, Total: len(items)})
}

// Run handles POST /api/jobs/{jobName}/run.
func (hdl *Handler) Run(resp http.ResponseWriter, req *http.Request) {
	jobName := chi.URLParam(req, "jobName")

	var body jobRunRequestJSON

	// Chunked requests report ContentLength == -1, so gate on the body itself rather than the
	// header — an empty body (no Content-Length and nothing chunked either) decodes as io.EOF,
	// which is not an error here; any other decode failure is a genuine malformed request.
	decErr := json.NewDecoder(req.Body).Decode(&body)
	if decErr != nil && !errors.Is(decErr, io.EOF) {
		apierr.WriteError(resp, http.StatusBadRequest, "invalid_body", "invalid request body")

		return
	}

	ident, _ := identity.FromContext(req.Context())

	actor := ident.Actor
	if actor == "" {
		actor = "unknown"
	}

	// Protect-label override only ever takes effect for a manual prune run (Runner.runTargets
	// gates on job.Type == JobTypePrune too); harmless no-op for every other job.
	override := protectoverride.Requested(req)

	if body.DryRun {
		report, err := hdl.runner.Run(req.Context(), jobName, maintenance.RunOptions{
			Trigger:  audit.TriggerManual,
			Actor:    actor,
			DryRun:   true,
			Persist:  false,
			Override: override,
		})
		if err != nil {
			writeRunError(resp, err)

			return
		}

		converted := runReportToJSON(&report)

		writeJSON(resp, converted)

		return
	}

	report, err := hdl.runner.RunAsync(req.Context(), jobName, maintenance.RunOptions{
		Trigger:  audit.TriggerManual,
		Actor:    actor,
		Persist:  true,
		Override: override,
	})
	if err != nil {
		writeRunError(resp, err)

		return
	}

	writeJSONStatus(resp, http.StatusAccepted, jobRunAcceptedJSON{
		RunID:  report.RunID,
		Status: report.Status,
	})
}

// ListRuns handles GET /api/maintenance/runs.
func (hdl *Handler) ListRuns(resp http.ResponseWriter, req *http.Request) {
	limit, offset := apierr.ParsePagination(req)
	query := req.URL.Query()

	filterParams := db.OpsHistoryFilterParams{
		JobName: query.Get("jobName"),
		JobType: query.Get("jobType"),
		Status:  query.Get("status"),
		Limit:   int64(limit),
		Offset:  int64(offset),
	}

	ctx := req.Context()

	total, err := hdl.queries.CountOpsRuns(ctx, &filterParams)
	if err != nil {
		apierr.WriteInternal(resp, "count ops runs", err)

		return
	}

	rows, err := hdl.queries.ListOpsRuns(ctx, &filterParams)
	if err != nil {
		apierr.WriteInternal(resp, "list ops runs", err)

		return
	}

	items := make([]maintenanceRunJSON, 0, len(rows))

	for idx := range rows {
		converted, convErr := opsHistoryToJSON(&rows[idx], false)
		if convErr != nil {
			apierr.WriteInternal(resp, "decode ops run", convErr)

			return
		}

		items = append(items, converted)
	}

	writeJSON(resp, maintenanceRunListJSON{Items: items, Total: total})
}

// GetRun handles GET /api/maintenance/runs/{runId}.
func (hdl *Handler) GetRun(resp http.ResponseWriter, req *http.Request) {
	runID := chi.URLParam(req, "runId")

	row, err := hdl.queries.GetOpsRunByRunID(req.Context(), runID)
	if err != nil {
		if apierr.IsNotFound(err) {
			apierr.WriteNotFound(resp)

			return
		}

		apierr.WriteInternal(resp, "get ops run", err)

		return
	}

	converted, convErr := opsHistoryToJSON(&row, true)
	if convErr != nil {
		apierr.WriteInternal(resp, "decode ops run", convErr)

		return
	}

	writeJSON(resp, converted)
}

func writeRunError(resp http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, maintenance.ErrUnknownJob):
		apierr.WriteNotFound(resp)
	case errors.Is(err, maintenance.ErrJobLocked):
		apierr.WriteError(
			resp,
			http.StatusConflict,
			"job_locked",
			"a conflicting maintenance job is already running",
		)
	default:
		apierr.WriteInternal(resp, "run maintenance job", err)
	}
}

func runReportToJSON(report *maintenance.RunReport) maintenanceRunJSON {
	summary := report.Summary

	converted := maintenanceRunJSON{
		RunID:       report.RunID,
		JobName:     report.JobName,
		JobType:     string(report.JobType),
		Trigger:     string(report.Trigger),
		Actor:       report.Actor,
		Status:      report.Status,
		DryRun:      report.DryRun,
		StartedAt:   report.Started.UTC().Format(time.RFC3339),
		Summary:     &summary,
		Targets:     report.Targets,
		PrunePolicy: report.PrunePolicy,
	}

	if !report.Ended.IsZero() {
		endedAt := report.Ended.UTC().Format(time.RFC3339)
		converted.EndedAt = &endedAt
	}

	return converted
}

func opsHistoryToJSON(row *db.OpsHistory, includeTargets bool) (maintenanceRunJSON, error) {
	converted := maintenanceRunJSON{
		RunID:     row.RunID,
		JobName:   row.JobName,
		JobType:   row.JobType,
		Trigger:   row.Trigger,
		Actor:     row.Actor,
		Status:    row.Status,
		DryRun:    row.DryRun,
		StartedAt: row.StartedAt.UTC().Format(time.RFC3339),
	}

	if row.EndedAt.Valid {
		endedAt := row.EndedAt.Time.UTC().Format(time.RFC3339)
		converted.EndedAt = &endedAt
	}

	if row.SummaryJSON.Valid && row.SummaryJSON.String != "" {
		var summary maintenance.RunSummary

		err := json.Unmarshal([]byte(row.SummaryJSON.String), &summary)
		if err != nil {
			return maintenanceRunJSON{}, fmt.Errorf("unmarshal run summary: %w", err)
		}

		converted.Summary = &summary
	}

	if includeTargets && row.DetailJSON.Valid && row.DetailJSON.String != "" {
		var targets []maintenance.TargetResult

		err := json.Unmarshal([]byte(row.DetailJSON.String), &targets)
		if err != nil {
			return maintenanceRunJSON{}, fmt.Errorf("unmarshal run targets: %w", err)
		}

		converted.Targets = backfillTargetIdentity(targets, row.JobType)
	}

	return converted, nil
}

// backfillTargetIdentity gives a persisted report line the generic identity it was written without.
//
// Run reports are stored as JSON and served by decoding that JSON, so every report written before
// targets were generic comes back with the type and ID empty. They are not re-derivable from the
// run — the objects may be gone — but they are recoverable from the line itself: a prune job's
// lines have always carried a node in the legacy pair, and every other job's have carried a Swarm
// service.
//
// A line with no legacy identity either is left alone. That is the run-level skip line, which
// genuinely has no target: the run was refused before any was resolved, and inventing one would
// name an object that was never touched.
func backfillTargetIdentity(
	targets []maintenance.TargetResult,
	jobType string,
) []maintenance.TargetResult {
	for idx := range targets {
		target := &targets[idx]

		if target.TargetType != "" || target.ServiceID == "" {
			continue
		}

		target.TargetType = string(audit.TargetService)
		if jobType == string(maintenance.JobTypePrune) {
			target.TargetType = string(audit.TargetNode)
		}

		target.TargetID = target.ServiceID
		target.TargetName = target.Service
	}

	return targets
}

func writeJSON(resp http.ResponseWriter, val any) {
	resp.Header().Set("Content-Type", contentTypeJSON)

	encErr := json.NewEncoder(resp).Encode(val)
	if encErr != nil {
		apierr.WriteInternal(resp, "encode response", encErr)
	}
}

func writeJSONStatus(resp http.ResponseWriter, status int, val any) {
	resp.Header().Set("Content-Type", contentTypeJSON)
	resp.WriteHeader(status)

	encErr := json.NewEncoder(resp).Encode(val)
	if encErr != nil {
		logger.L().Error("encode response", slog.String("err", encErr.Error()))
	}
}
