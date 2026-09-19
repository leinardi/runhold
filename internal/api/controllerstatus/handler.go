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

// Package controllerstatus serves GET /api/controller/status: what the controller itself can say
// about its own health, for the browser's connection model (D7).
//
// The endpoint answers 200 whenever the HTTP layer can run at all, and reports every dependency
// failure inside the body. That is the whole contract: the client reads a failed request as
// "controller unreachable" and a 200 carrying db.ok=false as "degraded", so turning a broken
// database into a 5xx would tell an operator the controller is gone when it is answering.
package controllerstatus

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/api/stream"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/buildinfo"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/maintenance"
)

// probeTimeout bounds each dependency lookup separately.
//
// Separately, because this endpoint is a diagnostic: one wedged query must still leave the others
// able to answer, and the whole response has to arrive well inside the client's poll interval. A
// section that misses its budget is reported as unknown rather than waited for.
const probeTimeout = 2 * time.Second

// Pinger is the liveness half of the database dependency. *sql.DB satisfies it.
type Pinger interface {
	PingContext(ctx context.Context) error
}

// Queries is the read half. Every method is counted rather than listed, so a status probe never
// pulls the whole agent inventory through the API layer.
type Queries interface {
	CountAgentsByStatus(ctx context.Context) (map[string]int64, error)
	CountRevokedAgents(ctx context.Context) (int64, error)
	LatestOpsRunByJobType(ctx context.Context, jobType string) (db.OpsHistory, error)
}

// dbJSON reports whether the database answered, and how quickly.
type dbJSON struct {
	OK        bool     `json:"ok"`
	LatencyMs *float64 `json:"latencyMs,omitempty"`
	// Error is a class, never a driver message: this endpoint is reachable by any viewer, and a
	// raw error can carry a file path or a connection string.
	Error string `json:"error,omitempty"`
}

// agentsJSON is the fleet in five numbers. Null, not zeros, when the count could not be read —
// "no agents enrolled" and "could not ask" are different answers and the UI renders them
// differently.
//
// Revoked agents are counted on their own and in nothing else, Total included: their rows survive
// for the history attached to them, but a withdrawn credential is not part of the fleet an
// operator watches, and counting it as an offline agent would show a permanent outage for every
// agent ever retired.
type agentsJSON struct {
	Total    int64 `json:"total"`
	Online   int64 `json:"online"`
	Degraded int64 `json:"degraded"`
	Offline  int64 `json:"offline"`
	Revoked  int64 `json:"revoked"`
}

// lastScanJSON is the most recent image scan, whatever its outcome.
type lastScanJSON struct {
	RunID      string     `json:"runId"`
	Status     string     `json:"status"`
	FinishedAt *time.Time `json:"finishedAt,omitempty"`
}

// auditSinkJSON mirrors the shape /readyz reports, so an operator comparing the two is comparing
// the same fields.
type auditSinkJSON struct {
	Type        string     `json:"type"`
	Target      string     `json:"target"`
	Healthy     bool       `json:"healthy"`
	LastError   string     `json:"lastError,omitempty"`
	LastAttempt *time.Time `json:"lastAttempt,omitempty"`
	Dropped     int64      `json:"dropped,omitempty"`
}

// streamJSON tells the browser how often to expect a heartbeat, so "overdue" is the server's
// definition rather than a constant duplicated in the client.
type streamJSON struct {
	HeartbeatIntervalSeconds int `json:"heartbeatIntervalSeconds"`
}

type statusJSON struct {
	Version string `json:"version"`
	// TargetAgentVersion is the agent build this controller expects: its own. Settings -> Agents
	// marks an agent whose reported build differs from it.
	TargetAgentVersion string          `json:"targetAgentVersion"`
	StartedAt          time.Time       `json:"startedAt"`
	UptimeSeconds      int64           `json:"uptimeSeconds"`
	DB                 dbJSON          `json:"db"`
	Agents             *agentsJSON     `json:"agents"`
	LastScan           *lastScanJSON   `json:"lastScan"`
	AuditSinks         []auditSinkJSON `json:"auditSinks"`
	Stream             streamJSON      `json:"stream"`
}

// Handler serves GET /api/controller/status.
type Handler struct {
	pinger    Pinger
	queries   Queries
	sinks     audit.SinkStatusProvider
	startedAt time.Time
	version   string
	now       func() time.Time
}

// New returns a Handler. sinks may be nil when no audit sink is configured.
func New(
	pinger Pinger,
	queries Queries,
	sinks audit.SinkStatusProvider,
	startedAt time.Time,
) *Handler {
	return &Handler{
		pinger:    pinger,
		queries:   queries,
		sinks:     sinks,
		startedAt: startedAt,
		version:   buildinfo.Version(),
		now:       time.Now,
	}
}

// SetSinkStatus attaches the audit-sink health provider once the server knows whether its auditor
// has one. Separate from New because the auditor is type-asserted after the handlers are built.
func (hdl *Handler) SetSinkStatus(sinks audit.SinkStatusProvider) {
	hdl.sinks = sinks
}

// Status serves GET /api/controller/status.
//
// It never fails: every section is optional, and the response says which ones could not be
// established. See the package comment for why a dependency failure is not a 5xx here.
func (hdl *Handler) Status(resp http.ResponseWriter, req *http.Request) {
	ctx := req.Context()
	now := hdl.now()

	out := statusJSON{
		Version:            hdl.version,
		TargetAgentVersion: hdl.version,
		StartedAt:          hdl.startedAt.UTC(),
		UptimeSeconds:      int64(now.Sub(hdl.startedAt).Seconds()),
		AuditSinks:         hdl.auditSinks(),
		Stream: streamJSON{
			HeartbeatIntervalSeconds: int(stream.HeartbeatInterval.Seconds()),
		},
	}

	out.DB = hdl.pingDB(ctx)

	agents, agentsErr := hdl.agentCounts(ctx)
	out.Agents = agents

	scan, scanErr := hdl.lastScan(ctx)
	out.LastScan = scan

	// A section that could not be read is a database that is not fully answering, whatever the
	// ping said: a ping proves a connection, not that queries complete.
	failure := firstError(agentsErr, scanErr)
	if failure != nil {
		out.DB.OK = false
		if out.DB.Error == "" {
			out.DB.Error = errorClass(failure)
		}
	}

	apierr.WriteJSONStatus(resp, http.StatusOK, "encode controller status", out)
}

// pingDB measures the round trip rather than only reporting a boolean: a database that answers in
// two seconds is a different problem from one that does not answer, and both are healthy to a
// check that only asks whether the call returned.
func (hdl *Handler) pingDB(ctx context.Context) dbJSON {
	if hdl.pinger == nil {
		return dbJSON{OK: false, Error: "unconfigured"}
	}

	pingCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	start := hdl.now()

	err := hdl.pinger.PingContext(pingCtx)
	if err != nil {
		return dbJSON{OK: false, Error: errorClass(err)}
	}

	latency := float64(hdl.now().Sub(start).Microseconds()) / 1000

	return dbJSON{OK: true, LatencyMs: &latency}
}

func (hdl *Handler) agentCounts(ctx context.Context) (*agentsJSON, error) {
	if hdl.queries == nil {
		return nil, errNoQueries
	}

	queryCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	counts, err := hdl.queries.CountAgentsByStatus(queryCtx)
	if err != nil {
		//nolint:wrapcheck // the class, not the message, is what leaves this package
		return nil, err
	}

	// Both counts come from the same query context: a summary that reported a live fleet and a
	// stale revoked number would be worse than no summary at all.
	revoked, err := hdl.queries.CountRevokedAgents(queryCtx)
	if err != nil {
		//nolint:wrapcheck // the class, not the message, is what leaves this package
		return nil, err
	}

	out := agentsJSON{
		Online:   counts["online"],
		Degraded: counts["degraded"],
		Offline:  counts["offline"],
		Revoked:  revoked,
	}

	// Total is summed over what the database reports rather than over the three named states, so a
	// status this build does not know about still counts as an enrolled agent. Revoked rows are
	// not in that map at all (CountAgentsByStatus excludes them), so they are outside this sum by
	// construction.
	for _, count := range counts {
		out.Total += count
	}

	return &out, nil
}

// lastScan reports the most recent scan run, or nothing when the controller has never run one.
// Never having scanned is an answer, not a failure, so it leaves db.ok alone.
func (hdl *Handler) lastScan(ctx context.Context) (*lastScanJSON, error) {
	if hdl.queries == nil {
		return nil, errNoQueries
	}

	queryCtx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()

	run, err := hdl.queries.LatestOpsRunByJobType(queryCtx, string(maintenance.JobTypeScan))
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil //nolint:nilnil // no scan yet is an answer, and it has no error
		}

		//nolint:wrapcheck // the class, not the message, is what leaves this package
		return nil, err
	}

	out := lastScanJSON{RunID: run.RunID, Status: run.Status}
	if run.EndedAt.Valid {
		finished := run.EndedAt.Time.UTC()
		out.FinishedAt = &finished
	}

	return &out, nil
}

func (hdl *Handler) auditSinks() []auditSinkJSON {
	if hdl.sinks == nil {
		return []auditSinkJSON{}
	}

	statuses := hdl.sinks.SinkStatus()
	out := make([]auditSinkJSON, 0, len(statuses))

	for idx := range statuses {
		status := &statuses[idx]
		sink := auditSinkJSON{
			Type:      status.Type,
			Target:    status.Target,
			Healthy:   status.Healthy,
			LastError: status.LastError,
			Dropped:   status.Dropped,
		}

		if !status.LastAttempt.IsZero() {
			attempt := status.LastAttempt.UTC()
			sink.LastAttempt = &attempt
		}

		out = append(out, sink)
	}

	return out
}

var errNoQueries = errors.New("no database configured")

// errorClass reduces a driver error to something safe to hand a browser. The distinctions kept are
// the ones an operator acts on differently: a timeout means the database is slow or wedged, a
// closed pool means the controller is shutting down, anything else means the query itself failed.
func errorClass(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, context.Canceled):
		return "canceled"
	case errors.Is(err, sql.ErrConnDone), errors.Is(err, errNoQueries):
		return "unavailable"
	default:
		return "query_failed"
	}
}

func firstError(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}

	return nil
}
