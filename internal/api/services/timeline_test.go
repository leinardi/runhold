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

package services_test

import (
	"context"
	"database/sql"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/services"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

type timelineEntry struct {
	ID      string         `json:"id"`
	At      string         `json:"at"`
	Source  string         `json:"source"`
	Kind    string         `json:"kind"`
	Action  string         `json:"action"`
	Summary string         `json:"summary"`
	Node    string         `json:"node"`
	Result  string         `json:"result"`
	Outcome *audit.Outcome `json:"outcome"`
}

type timelineResponse struct {
	Items []timelineEntry `json:"items"`
	Total int             `json:"total"`
}

func TestServicesTimeline_NotFound(t *testing.T) {
	queries := dbtest.Queries(t)
	hdl := services.New(queries, nil, nil, nil, nil, nil)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/services/nonexistent/timeline",
		http.NoBody,
	)
	req = apitest.WithChiParam(req, "id", "nonexistent")
	rec := httptest.NewRecorder()
	hdl.Timeline(rec, req)

	apitest.RequireStatus(t, rec, http.StatusNotFound)
}

func TestServicesTimeline_MergesAllLanes(t *testing.T) {
	queries := dbtest.Queries(t)
	seedTimelineFixture(t, queries)

	resp := getTimeline(t, queries, "")

	if resp.Total != len(resp.Items) {
		t.Errorf("total: got %d want %d", resp.Total, len(resp.Items))
	}

	bySource := map[string]timelineEntry{}
	for _, item := range resp.Items {
		if _, seen := bySource[item.Source]; !seen {
			bySource[item.Source] = item
		}
	}

	for _, source := range []string{"audit", "task", "docker", "swarm", "notify"} {
		if _, ok := bySource[source]; !ok {
			t.Errorf("source %q missing from timeline: %#v", source, resp.Items)
		}
	}

	// Newest first.
	for idx := 1; idx < len(resp.Items); idx++ {
		prev := parseAt(t, resp.Items[idx-1].At)

		cur := parseAt(t, resp.Items[idx].At)
		if cur.After(prev) {
			t.Fatalf(
				"entries out of order: %s (%s) before %s (%s)",
				resp.Items[idx-1].ID, resp.Items[idx-1].At,
				resp.Items[idx].ID, resp.Items[idx].At,
			)
		}
	}

	if got := bySource["task"]; got.Node != "pollux" {
		t.Errorf("task node: got %q want %q (hostname, not node ID)", got.Node, "pollux")
	}

	if got := bySource["docker"]; got.Node != "pollux" {
		t.Errorf("docker node: got %q want %q (hostname, not agent ID)", got.Node, "pollux")
	}

	if got := bySource["swarm"]; got.Kind != "danger" {
		t.Errorf("swarm rollback_started kind: got %q want %q", got.Kind, "danger")
	}
}

// TestServicesTimeline_SwarmLaneShowsFullRolloutHistory guards against the swarm lane collapsing
// a multi-phase rollout (updating -> paused -> rollback_started -> rollback_completed) down to
// just start+current: the services row only ever holds the current state, so the lane must be
// built from the persisted service_update_transitions history, not derived from svc alone.
func TestServicesTimeline_SwarmLaneShowsFullRolloutHistory(t *testing.T) {
	queries := dbtest.Queries(t)
	seedTimelineFixture(t, queries)

	ctx := context.Background()

	transitions := []struct {
		state    string
		previous string
		message  string
		at       time.Time
	}{
		{"updating", "", "", time.Date(2026, time.January, 2, 15, 0, 0, 0, time.UTC)},
		{
			"paused",
			"updating",
			"task failed",
			time.Date(2026, time.January, 2, 15, 2, 0, 0, time.UTC),
		},
		{"rollback_started", "paused", "", time.Date(2026, time.January, 2, 15, 4, 0, 0, time.UTC)},
		{
			"rollback_completed",
			"rollback_started",
			"",
			time.Date(2026, time.January, 2, 15, 6, 0, 0, time.UTC),
		},
	}

	for _, tr := range transitions {
		err := queries.InsertServiceUpdateTransition(ctx, &db.InsertServiceUpdateTransitionParams{
			ServiceID:     "svc-1",
			State:         tr.state,
			PreviousState: tr.previous,
			Message:       tr.message,
			OccurredAt:    tr.at,
		})
		if err != nil {
			t.Fatalf("insert service update transition %s: %v", tr.state, err)
		}
	}

	resp := getTimeline(t, queries, "")

	var swarmActions []string

	for _, item := range resp.Items {
		if item.Source == "swarm" {
			swarmActions = append(swarmActions, item.Action)
		}
	}

	want := []string{"rollback_completed", "rollback_started", "paused", "updating"} // newest first
	if len(swarmActions) != len(want) {
		t.Fatalf("swarm lane entries: got %v want %v", swarmActions, want)
	}

	for idx, action := range want {
		if swarmActions[idx] != action {
			t.Errorf(
				"swarm lane[%d]: got %q want %q (full: %v)",
				idx,
				swarmActions[idx],
				action,
				swarmActions,
			)
		}
	}
}

// TestServicesTimeline_AuditLaneScopedByTargetType guards against an audit event for a different
// resource type reusing the same target_id (e.g. a node ID that happens to collide with a
// service ID) leaking into the service timeline — target_id alone is not unique across resource
// types, so the lookup must also scope by target_type.
func TestServicesTimeline_AuditLaneScopedByTargetType(t *testing.T) {
	queries := dbtest.Queries(t)
	seedTimelineFixture(t, queries)

	err := queries.InsertAuditEvent(context.Background(), &db.InsertAuditEventParams{
		OperationID: "op-node-collision",
		Trigger:     "manual",
		Actor:       "roberto",
		TargetType:  "node",
		TargetID:    "svc-1",
		Action:      "node_drain",
		Result:      "success",
		StartedAt:   time.Date(2026, time.January, 2, 15, 4, 55, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("insert colliding audit event: %v", err)
	}

	resp := getTimeline(t, queries, "")

	for _, item := range resp.Items {
		if item.Source == "audit" && item.Action == "node_drain" {
			t.Errorf("service timeline leaked a node-scoped audit event: %#v", item)
		}
	}
}

// TestServicesTimeline_NotifyLaneScopedByTargetType guards against a dispatch record for a
// different resource type reusing the same target_id (e.g. an agent ID that happens to collide
// with a service ID) leaking into the service timeline — target_id alone is not unique across
// resource types, so the lookup must also scope by target_type.
// insertRawAuditEvent writes a row straight to the table, bypassing db.Queries.InsertAuditEvent and
// therefore its redaction — which is how rows stored before that redaction existed still look.
func insertRawAuditEvent(t *testing.T, database *sql.DB, operationID, errorDetails string) {
	t.Helper()

	_, err := database.ExecContext(
		context.Background(),
		`INSERT INTO audit_events
		 (operation_id, trigger, actor, target_type, target_id, action, result, error_details, started_at)
		 VALUES (?, 'manual', 'roberto', 'service', 'svc-1', 'service.restart', 'failure', ?, ?)`,
		operationID,
		errorDetails,
		"2026-01-02T15:04:50Z",
	)
	if err != nil {
		t.Fatalf("insert raw audit event: %v", err)
	}
}

// TestServicesTimeline_AuditLaneRedactsStoredCredentials pins that the audit lane redacts on the
// way out, not only at the insert site: a row written before that redaction existed still carries
// a DOCKER_HOST credential (security.md §5.7).
func TestServicesTimeline_AuditLaneRedactsStoredCredentials(t *testing.T) {
	database := dbtest.Open(t)
	queries := db.New(database)
	seedTimelineFixture(t, queries)
	insertRawAuditEvent(
		t,
		database,
		"op-raw-credential",
		"Cannot connect to the Docker daemon at tcp://user:secret@host:2376",
	)

	resp := getTimeline(t, queries, "")

	found := false

	for _, item := range resp.Items {
		if item.Source != "audit" {
			continue
		}

		if strings.Contains(item.Summary, "secret") {
			t.Errorf("credential leaked to the timeline: %q", item.Summary)
		}

		if strings.Contains(item.Summary, "tcp://***@host:2376") {
			found = true
		}
	}

	if !found {
		t.Error("redacted error details did not reach the timeline summary")
	}
}

func TestServicesTimeline_NotifyLaneScopedByTargetType(t *testing.T) {
	queries := dbtest.Queries(t)
	seedTimelineFixture(t, queries)

	err := queries.InsertNotificationDispatch(
		context.Background(),
		&db.InsertNotificationDispatchParams{
			Event:        "agent.offline",
			Severity:     "warning",
			TargetType:   "agent",
			TargetID:     "svc-1",
			Channel:      "webhook",
			Outcome:      "success",
			Summary:      "agent offline",
			DispatchedAt: time.Date(2026, time.January, 2, 15, 4, 50, 0, time.UTC),
		},
	)
	if err != nil {
		t.Fatalf("insert colliding notification dispatch: %v", err)
	}

	resp := getTimeline(t, queries, "")

	for _, item := range resp.Items {
		if item.Source == "notify" && item.Action == "agent.offline" {
			t.Errorf("service timeline leaked an agent-scoped notification: %#v", item)
		}
	}
}

func TestServicesTimeline_LimitApplies(t *testing.T) {
	queries := dbtest.Queries(t)
	seedTimelineFixture(t, queries)

	resp := getTimeline(t, queries, "?limit=1")

	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(resp.Items))
	}

	// The newest fixture entry is the task failure at 15:04:30Z.
	if resp.Items[0].Source != "task" || resp.Items[0].Action != "failed" {
		t.Errorf(
			"newest entry: got %s/%s want task/failed",
			resp.Items[0].Source,
			resp.Items[0].Action,
		)
	}
}

// The task lane is bounded in SQL, so the tasks it keeps must be the most recently
// transitioned ones — not an arbitrary slice of a long history. A wrong ORDER BY would drop
// exactly the entries the operator came to look at.
func TestServicesTimeline_TaskLaneKeepsNewestTransitions(t *testing.T) {
	queries := dbtest.Queries(t)
	ctx := context.Background()

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID: "svc-1",
		Name:      "web",
		ImageRef:  "nginx:1.27",
	})

	// Same collected_at for every task — a snapshot timestamp says nothing about ordering.
	for idx, finished := range []string{
		"2026-01-02T15:00:00Z",
		"2026-01-02T15:10:00Z",
		"2026-01-02T15:20:00Z",
	} {
		err := queries.UpsertTask(ctx, &db.UpsertTaskParams{
			TaskID:       "task-" + strconv.Itoa(idx),
			ServiceID:    sql.NullString{String: "svc-1", Valid: true},
			ImageRef:     "nginx:1.27",
			CurrentState: "shutdown",
			DesiredState: "shutdown",
			CollectedAt:  "2026-01-02T15:30:00Z",
			FinishedAt:   sql.NullString{String: finished, Valid: true},
		})
		if err != nil {
			t.Fatalf("upsert task %d: %v", idx, err)
		}
	}

	resp := getTimeline(t, queries, "?limit=1")

	if len(resp.Items) != 1 {
		t.Fatalf("items: got %d want 1", len(resp.Items))
	}

	if resp.Items[0].At != "2026-01-02T15:20:00Z" {
		t.Errorf("newest entry: got %q want the latest task transition", resp.Items[0].At)
	}
}

func getTimeline(t *testing.T, queries *db.Queries, query string) timelineResponse {
	t.Helper()

	const serviceID = "svc-1"

	hdl := services.New(queries, nil, nil, nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/services/"+serviceID+"/timeline"+query,
		http.NoBody,
	)
	req = apitest.WithChiParam(req, "id", serviceID)
	rec := httptest.NewRecorder()
	hdl.Timeline(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	return apitest.Decode[timelineResponse](t, rec)
}

// seedTimelineFixture writes one row into every lane the timeline merges: a node/agent pair for
// hostname resolution, a rolling-back service, a failed task, an audit entry and a raw Docker
// event.
func seedTimelineFixture(t *testing.T, queries *db.Queries) {
	t.Helper()

	ctx := context.Background()

	apitest.SeedNode(t, queries, &db.UpsertNodeParams{
		NodeID:        "node-1",
		Hostname:      "pollux",
		EngineVersion: "27.4.0",
	})

	apitest.SeedAgent(t, queries, &db.InsertAgentParams{
		AgentID:   "agent-1",
		TokenHash: "hash",
		Hostname:  "pollux",
	})

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID:       "svc-1",
		Name:            "web",
		ImageRef:        "nginx:1.27",
		UpdateState:     sql.NullString{String: "rollback_started", Valid: true},
		UpdateMsg:       sql.NullString{String: "update paused: task failed", Valid: true},
		UpdateStartedAt: sql.NullString{String: "2026-01-02T15:04:00Z", Valid: true},
	})

	err := queries.UpsertTask(ctx, &db.UpsertTaskParams{
		TaskID:       "task-1",
		ServiceID:    sql.NullString{String: "svc-1", Valid: true},
		NodeID:       sql.NullString{String: "node-1", Valid: true},
		Slot:         sql.NullInt64{Int64: 2, Valid: true},
		ImageRef:     "nginx:1.27",
		CurrentState: "failed",
		DesiredState: "shutdown",
		Error:        sql.NullString{String: "healthcheck failed", Valid: true},
		CollectedAt:  "2026-01-02T15:04:35Z",
		StartedAt:    sql.NullString{String: "2026-01-02T15:04:10Z", Valid: true},
		FinishedAt:   sql.NullString{String: "2026-01-02T15:04:30Z", Valid: true},
	})
	if err != nil {
		t.Fatalf("upsert task: %v", err)
	}

	err = queries.InsertAuditEvent(ctx, &db.InsertAuditEventParams{
		OperationID: "op-1",
		Trigger:     "manual",
		Actor:       "roberto",
		TargetType:  "service",
		TargetID:    "svc-1",
		NodeID:      sql.NullString{String: "node-1", Valid: true},
		Action:      "service_restart",
		Result:      "success",
		StartedAt:   time.Date(2026, time.January, 2, 15, 3, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("insert audit event: %v", err)
	}

	err = queries.InsertDockerEvent(ctx, &db.InsertDockerEventParams{
		AgentID:     "agent-1",
		Type:        "container",
		Action:      "die",
		ActorID:     "cnt-1",
		ActorName:   "web.2.abc",
		ServiceID:   "svc-1",
		ContainerID: "cnt-1",
		Scope:       "swarm",
		Attributes:  map[string]string{"exitCode": "137"},
		OccurredAt:  time.Date(2026, time.January, 2, 15, 4, 20, 0, time.UTC),
		ReceivedAt:  time.Date(2026, time.January, 2, 15, 4, 21, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("insert docker event: %v", err)
	}

	err = queries.InsertNotificationDispatch(ctx, &db.InsertNotificationDispatchParams{
		Event:        "service.rolled_back",
		Severity:     "warning",
		TargetType:   "service",
		TargetID:     "svc-1",
		Channel:      "webhook",
		Outcome:      "success",
		Summary:      "web rolled back",
		DispatchedAt: time.Date(2026, time.January, 2, 15, 4, 25, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("insert notification dispatch: %v", err)
	}
}

func parseAt(t *testing.T, value string) time.Time {
	t.Helper()

	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		t.Fatalf("parse %q: %v", value, err)
	}

	return parsed
}

// insertRawTimelineOutcome writes a row with a stored outcome straight to the table, so a test can
// store one the writing side would never produce — including one that does not validate.
func insertRawTimelineOutcome(
	t *testing.T,
	database *sql.DB,
	operationID, outcome, errorDetails string,
) {
	t.Helper()

	_, err := database.ExecContext(
		context.Background(),
		`INSERT INTO audit_events
		 (operation_id, trigger, actor, target_type, target_id, action, result, error_details,
		  started_at, outcome)
		 VALUES (?, 'manual', 'roberto', 'service', 'svc-1', 'service.restart', ?, ?, ?, ?)`,
		operationID,
		"success",
		errorDetails,
		"2026-01-02T15:04:52Z",
		outcome,
	)
	if err != nil {
		t.Fatalf("insert raw audit event with outcome: %v", err)
	}
}

func timelineRow(t *testing.T, resp timelineResponse, operationID string) timelineEntry {
	t.Helper()

	for idx := range resp.Items {
		if resp.Items[idx].ID == "audit:"+operationID {
			return resp.Items[idx]
		}
	}

	t.Fatalf("no audit entry for %q in %#v", operationID, resp.Items)

	return timelineEntry{}
}

// TestServicesTimeline_AuditLaneCarriesOutcome: the timeline renders the same phrase the Activity
// list does, from the same field, rather than a second English sentence built in Go.
func TestServicesTimeline_AuditLaneCarriesOutcome(t *testing.T) {
	database := dbtest.Open(t)
	queries := db.New(database)
	seedTimelineFixture(t, queries)
	insertRawTimelineOutcome(
		t, database, "op-outcome",
		`{"kind":"lifecycle","lifecycle":{"op":"restart","objectKind":"service","mode":"rolling"}}`,
		"",
	)

	row := timelineRow(t, getTimeline(t, queries, ""), "op-outcome")

	if row.Outcome == nil || row.Outcome.Lifecycle == nil {
		t.Fatalf("outcome = %+v, want a lifecycle arm", row.Outcome)
	}

	if row.Outcome.Lifecycle.Mode != audit.ModeRolling {
		t.Errorf("mode = %q, want %q", row.Outcome.Lifecycle.Mode, audit.ModeRolling)
	}
}

// TestServicesTimeline_OutcomeReplacesErrorInSummary: with a phrase to render, the raw error is not
// appended beside it. The row would otherwise say the same thing twice, the second time in the
// agent's own words.
func TestServicesTimeline_OutcomeReplacesErrorInSummary(t *testing.T) {
	database := dbtest.Open(t)
	queries := db.New(database)
	seedTimelineFixture(t, queries)
	insertRawTimelineOutcome(
		t, database, "op-outcome-and-error",
		`{"kind":"error","error":{"code":"timeout"}}`,
		"context deadline exceeded",
	)

	row := timelineRow(t, getTimeline(t, queries, ""), "op-outcome-and-error")

	if row.Outcome == nil || row.Outcome.Error == nil {
		t.Fatalf("outcome = %+v, want an error arm", row.Outcome)
	}

	if strings.Contains(row.Summary, "context deadline exceeded") {
		t.Errorf("summary = %q, want the phrase to stand alone", row.Summary)
	}

	// Without a phrase, the error is still the only detail there is.
	insertRawAuditEvent(t, database, "op-error-only", "context deadline exceeded")

	bare := timelineRow(t, getTimeline(t, queries, ""), "op-error-only")
	if !strings.Contains(bare.Summary, "context deadline exceeded") {
		t.Errorf("summary = %q, want the error when there is no phrase", bare.Summary)
	}
}

// TestServicesTimeline_InvalidOutcomeOmitted: part of an outcome originates in an agent's answer,
// and this endpoint reads back what is stored. One it cannot name is omitted — never returned, and
// never a 500.
func TestServicesTimeline_InvalidOutcomeOmitted(t *testing.T) {
	cases := map[string]string{
		"a bare JSON string":                    `"secret"`,
		"a kind and a mismatched arm":           `{"kind":"digest","lifecycle":{"op":"restart","objectKind":"service"}}`,
		"an agent-supplied error code of prose": `{"kind":"error","error":{"code":"tcp://user:pw@host failed"}}`,
		"a negative count":                      `{"kind":"run","run":{"scanned":-1,"updated":0,"skipped":0,"failed":0}}`,
		"a malformed digest":                    `{"kind":"digest","digest":{"change":"refreshed","to":"sha256:nope"}}`,
		"truncated JSON":                        `{"kind":"run","run":{`,
	}

	idx := 0

	for name, stored := range cases {
		idx++

		t.Run(name, func(t *testing.T) {
			database := dbtest.Open(t)
			queries := db.New(database)
			seedTimelineFixture(t, queries)

			operationID := fmt.Sprintf("op-invalid-%d", idx)
			insertRawTimelineOutcome(t, database, operationID, stored, "")

			row := timelineRow(t, getTimeline(t, queries, ""), operationID)
			if row.Outcome != nil {
				t.Errorf("outcome = %+v, want it omitted", row.Outcome)
			}
		})
	}
}

// TestServicesTimeline_IndeterminateKind: an unresolved outcome is an absence of knowledge, so it
// gets the neutral dot rather than the amber one a degraded action would.
func TestServicesTimeline_IndeterminateKind(t *testing.T) {
	database := dbtest.Open(t)
	queries := db.New(database)
	seedTimelineFixture(t, queries)

	_, err := database.ExecContext(
		context.Background(),
		`INSERT INTO audit_events
		 (operation_id, trigger, actor, target_type, target_id, action, result, started_at)
		 VALUES ('op-indeterminate', 'manual', 'roberto', 'service', 'svc-1', 'service.restart',
		         'indeterminate', '2026-01-02T15:04:53Z')`,
	)
	if err != nil {
		t.Fatalf("insert indeterminate audit event: %v", err)
	}

	row := timelineRow(t, getTimeline(t, queries, ""), "op-indeterminate")
	if row.Kind != "info" {
		t.Errorf("kind = %q, want info", row.Kind)
	}

	// The result travels with the entry because the phrase depends on it: the console renders
	// "timed out" for a reported failure and "timed out — outcome unknown" for this, and the two
	// carry the same error code.
	if row.Result != string(audit.ResultIndeterminate) {
		t.Errorf("result = %q, want %q", row.Result, audit.ResultIndeterminate)
	}
}

// TestServicesTimeline_ResultOnlyOnTheAuditLane: no other lane settles an audit result, and a
// value there would be Runhold inventing one for the daemon's own events.
func TestServicesTimeline_ResultOnlyOnTheAuditLane(t *testing.T) {
	queries := dbtest.Queries(t)
	seedTimelineFixture(t, queries)

	resp := getTimeline(t, queries, "")

	for idx := range resp.Items {
		item := &resp.Items[idx]

		if item.Source != sourceAuditLane && item.Result != "" {
			t.Errorf("%s entry carries result %q", item.Source, item.Result)
		}
	}
}

// sourceAuditLane is the lane name the handler uses for Runhold's own records.
const sourceAuditLane = "audit"

// TestServicesTimeline_RolloutSummaryDropsARepeatedState: Swarm writes "update completed" beside the
// completed state, and the row's label already says "Update completed". The repeat goes; a message
// that adds something stays as Swarm wrote it.
func TestServicesTimeline_RolloutSummaryDropsARepeatedState(t *testing.T) {
	queries := dbtest.Queries(t)
	seedTimelineFixture(t, queries)

	ctx := context.Background()
	base := time.Date(2026, time.January, 2, 15, 0, 0, 0, time.UTC)

	transitions := []struct{ state, message string }{
		{"updating", "update in progress"},
		{"paused", "update paused due to failure or early termination of task abc123"},
		{"completed", "Update completed."},
		{"rollback_completed", "update rolled back"},
	}

	for idx, tr := range transitions {
		err := queries.InsertServiceUpdateTransition(ctx, &db.InsertServiceUpdateTransitionParams{
			ServiceID:  "svc-1",
			State:      tr.state,
			Message:    tr.message,
			OccurredAt: base.Add(time.Duration(idx) * time.Minute),
		})
		if err != nil {
			t.Fatalf("insert service update transition %s: %v", tr.state, err)
		}
	}

	summaries := map[string]string{}

	for _, item := range getTimeline(t, queries, "").Items {
		if item.Source == "swarm" {
			summaries[item.Action] = item.Summary
		}
	}

	want := map[string]string{
		"updating":           "",
		"paused":             "update paused due to failure or early termination of task abc123",
		"completed":          "",
		"rollback_completed": "",
	}

	for action, summary := range want {
		if got, ok := summaries[action]; !ok || got != summary {
			t.Errorf("%s summary: got %q (present %v), want %q", action, got, ok, summary)
		}
	}
}

// TestServicesTimeline_FallbackRolloutSummaryDropsARepeatedState: a service with no transition rows
// yet is read from its current-state columns, and the same rule applies there: "update completed"
// beside the completed state is a repeat.
func TestServicesTimeline_FallbackRolloutSummaryDropsARepeatedState(t *testing.T) {
	queries := dbtest.Queries(t)
	seedTimelineFixture(t, queries)

	apitest.SeedService(t, queries, &db.UpsertServiceParams{
		ServiceID:         "svc-1",
		Name:              "web",
		ImageRef:          "nginx:1.27",
		UpdateState:       sql.NullString{String: "completed", Valid: true},
		UpdateMsg:         sql.NullString{String: "update completed", Valid: true},
		UpdateStartedAt:   sql.NullString{String: "2026-01-02T15:04:00Z", Valid: true},
		UpdateCompletedAt: sql.NullString{String: "2026-01-02T15:06:00Z", Valid: true},
	})

	found := false

	for _, item := range getTimeline(t, queries, "").Items {
		if item.Source != "swarm" || item.Action != "completed" {
			continue
		}

		found = true

		if item.Summary != "" {
			t.Errorf("completed summary: got %q, want none", item.Summary)
		}
	}

	if !found {
		t.Fatal("the fallback path produced no completed row")
	}
}
