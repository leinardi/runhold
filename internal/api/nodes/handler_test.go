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

package nodes_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/nodes"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	testAgentID = "33333333-3333-4333-8333-333333333333"
	testNodeID  = "node-telemetry"
)

// telemetryJSON mirrors the handler's own nodeTelemetryJSON, which is unexported. Pointers
// throughout so the tests can tell an absent figure from a zero one — the distinction the mapping
// exists to preserve.
type telemetryJSON struct {
	DiskUsedPercent  *float64 `json:"diskUsedPercent"`
	DiskTotalBytes   *int64   `json:"diskTotalBytes"`
	ReclaimableBytes *int64   `json:"reclaimableBytes"`
	CollectedAt      string   `json:"collectedAt"`
}

type nodeJSON struct {
	NodeID    string         `json:"nodeId"`
	Telemetry *telemetryJSON `json:"telemetry"`
}

// testStaleAfter is telemetry.disk.stale_after's default.
const testStaleAfter = 30 * time.Minute

// seedBoundNode creates an agent bound to a node, which is what makes a host reading reachable
// from the node surface at all.
func seedBoundNode(t *testing.T, queries *db.Queries) string {
	t.Helper()

	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)

	apitest.SeedAgent(t, queries, &db.InsertAgentParams{
		AgentID: testAgentID,

		Hostname: "worker-1",
	})

	apitest.SeedNode(t, queries, &db.UpsertNodeParams{
		NodeID:      testNodeID,
		Hostname:    "worker-1.local",
		CollectedAt: now,
	})

	_, err := queries.ApplyAgentNodeBinding(ctx, &db.ApplyAgentNodeBindingParams{
		AgentID:    testAgentID,
		State:      db.AgentNodeBindingStateSwarmNode,
		NodeID:     testNodeID,
		SessionID:  "session-1",
		ObservedAt: now,
	})
	if err != nil {
		t.Fatalf("bind agent to node: %v", err)
	}

	return now
}

func listNodes(t *testing.T, hdl *nodes.Handler) []nodeJSON {
	t.Helper()

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/nodes",
		http.NoBody,
	)
	rec := httptest.NewRecorder()

	hdl.List(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	return apitest.Decode[[]nodeJSON](t, rec)
}

func getNode(t *testing.T, hdl *nodes.Handler) nodeJSON {
	t.Helper()

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/nodes/"+testNodeID,
		http.NoBody,
	)

	req = apitest.WithChiParam(req, "id", testNodeID)

	rec := httptest.NewRecorder()

	hdl.Get(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	return apitest.Decode[nodeJSON](t, rec)
}

// A reading the agent could take reports a percentage against its own total.
func TestNodeTelemetryReported(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	now := seedBoundNode(t, queries)

	const (
		total       = int64(100 * 1024 * 1024 * 1024)
		used        = int64(40 * 1024 * 1024 * 1024)
		reclaimable = int64(4 * 1024 * 1024 * 1024)
		wantPercent = 40.0
	)

	err := queries.UpsertAgentTelemetry(context.Background(), &db.UpsertAgentTelemetryParams{
		AgentID:          testAgentID,
		DiskAvailable:    true,
		DockerRootDir:    "/var/lib/docker",
		DiskTotalBytes:   sql.NullInt64{Int64: total, Valid: true},
		DiskUsedBytes:    sql.NullInt64{Int64: used, Valid: true},
		ReclaimableBytes: sql.NullInt64{Int64: reclaimable, Valid: true},
		CollectedAt:      now,
	})
	if err != nil {
		t.Fatalf("upsert telemetry: %v", err)
	}

	hdl := nodes.New(queries, nil, nil, testStaleAfter)

	// List and Get read the same reading through different queries; they must agree.
	for name, rec := range map[string]nodeJSON{"list": listNodes(t, hdl)[0], "get": getNode(t, hdl)} {
		if rec.Telemetry == nil {
			t.Fatalf("%s: telemetry absent", name)
		}

		if rec.Telemetry.DiskUsedPercent == nil || *rec.Telemetry.DiskUsedPercent != wantPercent {
			t.Errorf(
				"%s: diskUsedPercent = %v, want %v",
				name,
				rec.Telemetry.DiskUsedPercent,
				wantPercent,
			)
		}

		if rec.Telemetry.DiskTotalBytes == nil || *rec.Telemetry.DiskTotalBytes != total {
			t.Errorf("%s: diskTotalBytes = %v, want %d", name, rec.Telemetry.DiskTotalBytes, total)
		}

		if rec.Telemetry.ReclaimableBytes == nil || *rec.Telemetry.ReclaimableBytes != reclaimable {
			t.Errorf(
				"%s: reclaimableBytes = %v, want %d",
				name,
				rec.Telemetry.ReclaimableBytes,
				reclaimable,
			)
		}

		if rec.Telemetry.CollectedAt != now {
			t.Errorf("%s: collectedAt = %q, want %q", name, rec.Telemetry.CollectedAt, now)
		}
	}
}

// A reading the agent could not take reports no bytes at all. Zero would render as a disk that is
// entirely empty; null says nobody measured.
func TestNodeTelemetryUnavailableIsNull(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	now := seedBoundNode(t, queries)

	err := queries.UpsertAgentTelemetry(context.Background(), &db.UpsertAgentTelemetryParams{
		AgentID:       testAgentID,
		DiskAvailable: false,
		DockerRootDir: "/var/lib/docker",
		CollectedAt:   now,
	})
	if err != nil {
		t.Fatalf("upsert telemetry: %v", err)
	}

	rec := getNode(t, nodes.New(queries, nil, nil, testStaleAfter))
	if rec.Telemetry == nil {
		t.Fatal("an unavailable reading is still a reading and must be reported")
	}

	if rec.Telemetry.DiskUsedPercent != nil || rec.Telemetry.DiskTotalBytes != nil {
		t.Errorf("unavailable reading carried bytes: %+v", rec.Telemetry)
	}

	if rec.Telemetry.CollectedAt != now {
		t.Errorf("collectedAt = %q, want %q", rec.Telemetry.CollectedAt, now)
	}
}

// A zero total is a division, not a full disk.
func TestNodeTelemetryZeroTotalIsNull(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	now := seedBoundNode(t, queries)

	err := queries.UpsertAgentTelemetry(context.Background(), &db.UpsertAgentTelemetryParams{
		AgentID:        testAgentID,
		DiskAvailable:  true,
		DockerRootDir:  "/var/lib/docker",
		DiskTotalBytes: sql.NullInt64{Int64: 0, Valid: true},
		DiskUsedBytes:  sql.NullInt64{Int64: 0, Valid: true},
		CollectedAt:    now,
	})
	if err != nil {
		t.Fatalf("upsert telemetry: %v", err)
	}

	rec := getNode(t, nodes.New(queries, nil, nil, testStaleAfter))
	if rec.Telemetry.DiskUsedPercent != nil {
		t.Errorf("diskUsedPercent = %v, want null", *rec.Telemetry.DiskUsedPercent)
	}
}

// An agent that has never reported one is a different fact from a reading that failed.
func TestNodeTelemetryAbsentWhenNeverReported(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedBoundNode(t, queries)

	rec := getNode(t, nodes.New(queries, nil, nil, testStaleAfter))
	if rec.Telemetry != nil {
		t.Errorf("telemetry = %+v, want absent", rec.Telemetry)
	}
}

// --- node prune ---------------------------------------------------------------------------------

// stubPlanner answers the prune endpoints with whatever the test wants, so the handler's own
// contract — status codes and error codes — can be pinned without a real Runner behind it.
type stubPlanner struct {
	report maintenance.RunReport
	runErr error
	nodeID string
	opts   maintenance.RunOptions
}

func (*stubPlanner) PlanNodePrune(
	_ context.Context,
	_ string,
) (maintenance.NodePrunePlan, error) {
	return maintenance.NodePrunePlan{}, nil
}

func (s *stubPlanner) RunNodePrune(
	_ context.Context,
	nodeID string,
	opts maintenance.RunOptions,
) (maintenance.RunReport, error) {
	s.nodeID = nodeID
	s.opts = opts

	return s.report, s.runErr
}

func postPrune(t *testing.T, hdl *nodes.Handler, body string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodPost,
		"/api/nodes/"+testNodeID+"/prune",
		strings.NewReader(body),
	)

	req = apitest.WithChiParam(req, "id", testNodeID)

	rec := httptest.NewRecorder()
	hdl.Prune(rec, req)

	return rec
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()

	body := apitest.Decode[struct {
		Code string `json:"code"`
	}](t, rec)

	return body.Code
}

// A prune is answered with the run it started, not with its outcome: the run is what the operator
// polls, and reclaiming space on a live daemon takes as long as it takes.
func TestNodePruneAcceptedReturnsTheRun(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	planner := &stubPlanner{report: maintenance.RunReport{RunID: "run-1", Status: "running"}}

	rec := postPrune(t, nodes.New(queries, nil, planner, testStaleAfter), `{"override":true}`)

	apitest.RequireStatus(t, rec, http.StatusAccepted)

	body := apitest.Decode[struct {
		RunID  string `json:"runId"`
		Status string `json:"status"`
	}](t, rec)

	if body.RunID != "run-1" || body.Status != "running" {
		t.Errorf("body = %+v, want the started run", body)
	}

	if planner.nodeID != testNodeID {
		t.Errorf("nodeId = %q, want %q", planner.nodeID, testNodeID)
	}

	if !planner.opts.Override {
		t.Error("an override asked for in the body must reach the runner")
	}

	if planner.opts.Trigger != audit.TriggerManual || !planner.opts.Persist {
		t.Errorf("opts = %+v, want a persisted manual run", planner.opts)
	}
}

// An empty body is the ordinary request — a prune with no override — not a malformed one.
func TestNodePruneEmptyBodyIsNoOverride(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	planner := &stubPlanner{report: maintenance.RunReport{RunID: "run-1", Status: "running"}}

	rec := postPrune(t, nodes.New(queries, nil, planner, testStaleAfter), "")

	apitest.RequireStatus(t, rec, http.StatusAccepted)

	if planner.opts.Override {
		t.Error("a request that asked for nothing must not override the protect label")
	}
}

// Each refusal says which one it is: an operator retries a locked prune and fixes an offline agent.
func TestNodePruneConflictsAreDistinguished(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name     string
		err      error
		wantCode string
	}{
		{"locked", maintenance.ErrJobLocked, "job_locked"},
		{"offline", maintenance.ErrAgentOffline, "agent_offline"},
		{"no job", maintenance.ErrUnknownJob, "no_prune_job"},
	}

	for _, tc := range cases {
		queries := dbtest.Queries(t)
		planner := &stubPlanner{runErr: tc.err}

		rec := postPrune(t, nodes.New(queries, nil, planner, testStaleAfter), `{}`)

		if rec.Code != http.StatusConflict {
			t.Errorf("%s: status = %d, want 409: %s", tc.name, rec.Code, rec.Body.String())

			continue
		}

		if got := errorCode(t, rec); got != tc.wantCode {
			t.Errorf("%s: code = %q, want %q", tc.name, got, tc.wantCode)
		}
	}
}

// A node that does not exist is a 404, not a conflict and not an internal error.
func TestNodePruneUnknownNodeIsNotFound(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	planner := &stubPlanner{runErr: sql.ErrNoRows}

	rec := postPrune(t, nodes.New(queries, nil, planner, testStaleAfter), `{}`)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status = %d, want 404: %s", rec.Code, rec.Body.String())
	}
}

// A body that is neither empty nor valid JSON is a malformed request, not a silent default.
func TestNodePruneMalformedBodyIsRejected(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	planner := &stubPlanner{report: maintenance.RunReport{RunID: "run-1", Status: "running"}}

	rec := postPrune(t, nodes.New(queries, nil, planner, testStaleAfter), `{"override":`)

	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400: %s", rec.Code, rec.Body.String())
	}

	if planner.nodeID != "" {
		t.Error("a malformed request must not reach the runner")
	}
}

type countsJSON struct {
	NodeID         string `json:"nodeId"`
	ServiceCount   *int64 `json:"serviceCount"`
	ContainerCount *int64 `json:"containerCount"`
}

func seedCountedNode(t *testing.T, queries *db.Queries) {
	t.Helper()

	ctx := context.Background()
	now := time.Now().UTC().Format(time.RFC3339)

	apitest.SeedNode(t, queries, &db.UpsertNodeParams{NodeID: testNodeID, CollectedAt: now})
	apitest.SeedNode(t, queries, &db.UpsertNodeParams{NodeID: "node-empty", CollectedAt: now})

	for _, svc := range []string{"svc-a", "svc-b"} {
		apitest.SeedService(t, queries, &db.UpsertServiceParams{ServiceID: svc})
	}

	// Two tasks of svc-a count once; a retained shutdown task of svc-b does not count at all.
	tasks := []db.UpsertTaskParams{
		{
			TaskID:       "t1",
			ServiceID:    sql.NullString{String: "svc-a", Valid: true},
			DesiredState: "running",
		},
		{
			TaskID:       "t2",
			ServiceID:    sql.NullString{String: "svc-a", Valid: true},
			DesiredState: "running",
		},
		{
			TaskID:       "t3",
			ServiceID:    sql.NullString{String: "svc-b", Valid: true},
			DesiredState: "shutdown",
		},
	}
	for idx := range tasks {
		tasks[idx].NodeID = sql.NullString{String: testNodeID, Valid: true}
		tasks[idx].ImageRef = "nginx:1"
		tasks[idx].CurrentState = "running"
		tasks[idx].CollectedAt = now

		err := queries.UpsertTask(ctx, &tasks[idx])
		if err != nil {
			t.Fatalf("seed task: %v", err)
		}
	}

	for _, id := range []string{"c1", "c2", "c3"} {
		apitest.SeedContainer(t, queries, &db.UpsertContainerParams{
			ContainerID: id,
			NodeID:      sql.NullString{String: testNodeID, Valid: true},
		})
	}
}

func listCounts(t *testing.T, hdl *nodes.Handler) map[string]countsJSON {
	t.Helper()

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/nodes",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)
	apitest.RequireStatus(t, rec, http.StatusOK)

	byID := map[string]countsJSON{}
	for _, node := range apitest.Decode[[]countsJSON](t, rec) {
		byID[node.NodeID] = node
	}

	return byID
}

func TestNodeCounts(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedCountedNode(t, queries)

	byID := listCounts(t, nodes.New(queries, nil, nil, testStaleAfter))

	busy := byID[testNodeID]
	if busy.ServiceCount == nil || *busy.ServiceCount != 1 {
		t.Errorf(
			"serviceCount = %v, want 1: distinct services with a running-desired task",
			busy.ServiceCount,
		)
	}

	if busy.ContainerCount == nil || *busy.ContainerCount != 3 {
		t.Errorf("containerCount = %v, want 3", busy.ContainerCount)
	}

	empty := byID["node-empty"]
	if empty.ServiceCount == nil || *empty.ServiceCount != 0 || empty.ContainerCount == nil ||
		*empty.ContainerCount != 0 {
		t.Errorf("an empty node counts zero, not null: %+v", empty)
	}
}

// A count that could not be read is null, never zero: zero would claim the node runs nothing.
func TestNodeCountsUnreadableAreNull(t *testing.T) {
	t.Parallel()

	sqlDB := dbtest.Open(t)
	queries := db.New(sqlDB)
	seedCountedNode(t, queries)

	_, err := sqlDB.ExecContext(context.Background(), "DROP TABLE tasks")
	if err != nil {
		t.Fatalf("drop tasks: %v", err)
	}

	busy := listCounts(t, nodes.New(queries, nil, nil, testStaleAfter))[testNodeID]

	if busy.ServiceCount != nil {
		t.Errorf("serviceCount = %d, want null when the count failed", *busy.ServiceCount)
	}

	if busy.ContainerCount == nil || *busy.ContainerCount != 3 {
		t.Errorf(
			"containerCount = %v, want 3: one failed count must not take the other with it",
			busy.ContainerCount,
		)
	}
}

// answeringDispatcher answers every inspect with a fixed payload. It is a dispatcher.Caller only:
// the nodes handler cannot reach an audited dispatch at all.
type answeringDispatcher struct {
	inline []byte
	calls  int
	last   dispatcher.CallOptions
}

func (d *answeringDispatcher) Call(
	_ context.Context,
	opts *dispatcher.CallOptions,
) (wire.ActionResultPayload, error) {
	d.calls++
	d.last = *opts

	return wire.ActionResultPayload{
		Status:    wire.ActionStatusSuccess,
		OutputRef: &wire.OutputRef{Inline: d.inline},
	}, nil
}

func inspectNode(t *testing.T, hdl *nodes.Handler) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(
		context.Background(), http.MethodGet, "/api/nodes/"+testNodeID+"/inspect", http.NoBody,
	)
	req = apitest.WithChiParam(req, "id", testNodeID)

	rec := httptest.NewRecorder()
	hdl.Inspect(rec, req)

	return rec
}

func TestNodeInspectIsDecoratedWithTheAgentsView(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedBoundNode(t, queries)
	apitest.SetAgentStatus(t, queries, testAgentID, "degraded")

	heartbeat := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)

	err := queries.UpdateAgentLastSeen(context.Background(), db.UpdateAgentLastSeenParams{
		AgentID: testAgentID, LastSeenAt: heartbeat,
	})
	if err != nil {
		t.Fatalf("set last seen: %v", err)
	}

	disp := &answeringDispatcher{inline: []byte(`{"ID":"ENGINE","NCPU":8}`)}
	rec := inspectNode(t, nodes.New(queries, disp, nil, testStaleAfter))

	apitest.RequireStatus(t, rec, http.StatusOK)

	//nolint:tagliatelle // the Engine API's own field names, which the document keeps
	doc := apitest.Decode[struct {
		ID      string `json:"ID"`
		NCPU    int    `json:"NCPU"`
		Runhold struct {
			AgentStatus string  `json:"agentStatus"`
			LastSeenAt  *string `json:"lastSeenAt"`
			Leader      bool    `json:"leader"`
			Note        string  `json:"note"`
		} `json:"Runhold"`
	}](t, rec)

	if doc.ID != "ENGINE" || doc.NCPU != 8 {
		t.Errorf("the engine document must pass through: %+v", doc)
	}

	if disp.calls != 1 || disp.last.Action != wire.ActionInspectNode {
		t.Errorf("reads = %d, last = %q; want one inspect.node through Call",
			disp.calls, disp.last.Action)
	}

	apitest.RequireNoAuditRows(t, queries)

	if doc.Runhold.AgentStatus != "degraded" || doc.Runhold.Note == "" {
		t.Errorf("runhold block = %+v, want the agent status and a note", doc.Runhold)
	}

	if doc.Runhold.LastSeenAt == nil || *doc.Runhold.LastSeenAt != heartbeat.Format(time.RFC3339) {
		t.Errorf(
			"lastSeenAt = %v, want the agent heartbeat %s",
			doc.Runhold.LastSeenAt,
			heartbeat.Format(time.RFC3339),
		)
	}
}

func TestNodeInspectRejectsANonObjectPayload(t *testing.T) {
	t.Parallel()

	for _, inline := range []string{`[1,2]`, `"text"`, `not json`, `null`} {
		queries := dbtest.Queries(t)
		seedBoundNode(t, queries)

		rec := inspectNode(
			t,
			nodes.New(queries, &answeringDispatcher{inline: []byte(inline)}, nil, testStaleAfter),
		)

		apitest.RequireStatus(t, rec, http.StatusBadGateway)

		if code := errorCode(t, rec); code != "bad_agent_output" {
			t.Errorf("%s: code = %q, want bad_agent_output", inline, code)
		}
	}
}

// A reading older than telemetry.disk.stale_after is omitted from both the list and the detail: an
// agent that stopped sampling leaves its last row behind, and it is no longer the current disk.
func TestNodeTelemetryStaleIsOmitted(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	seedBoundNode(t, queries)

	old := time.Now().UTC().Add(-testStaleAfter - time.Minute).Format(time.RFC3339)

	err := queries.UpsertAgentTelemetry(context.Background(), &db.UpsertAgentTelemetryParams{
		AgentID:          testAgentID,
		DiskAvailable:    true,
		DockerRootDir:    "/var/lib/docker",
		DiskTotalBytes:   sql.NullInt64{Int64: 100, Valid: true},
		DiskUsedBytes:    sql.NullInt64{Int64: 99, Valid: true},
		ReclaimableBytes: sql.NullInt64{Int64: 1, Valid: true},
		CollectedAt:      old,
	})
	if err != nil {
		t.Fatalf("upsert telemetry: %v", err)
	}

	hdl := nodes.New(queries, nil, nil, testStaleAfter)

	for name, rec := range map[string]nodeJSON{"list": listNodes(t, hdl)[0], "get": getNode(t, hdl)} {
		if rec.Telemetry != nil {
			t.Errorf(
				"%s: telemetry = %+v, want it omitted once older than the window",
				name,
				rec.Telemetry,
			)
		}
	}
}
