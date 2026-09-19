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

package controllerstatus_test

import (
	"context"
	"database/sql"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/controllerstatus"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
)

var (
	errDatabaseDown = errors.New("database is down")
	// errLeaky carries what a driver error can carry: the path of the database file. The endpoint
	// must never pass it on.
	errLeaky = errors.New("unable to open database file: /var/lib/runhold/runhold.db")
)

type fakePinger struct{ err error }

func (fpg fakePinger) PingContext(context.Context) error { return fpg.err }

type fakeQueries struct {
	counts     map[string]int64
	countsErr  error
	revoked    int64
	revokedErr error
	run        db.OpsHistory
	runErr     error
}

func (fqr *fakeQueries) CountAgentsByStatus(context.Context) (map[string]int64, error) {
	return fqr.counts, fqr.countsErr
}

func (fqr *fakeQueries) CountRevokedAgents(context.Context) (int64, error) {
	return fqr.revoked, fqr.revokedErr
}

func (fqr *fakeQueries) LatestOpsRunByJobType(
	context.Context,
	string,
) (db.OpsHistory, error) {
	return fqr.run, fqr.runErr
}

type fakeSinks struct{ statuses []audit.SinkStatus }

func (fsk fakeSinks) SinkStatus() []audit.SinkStatus { return fsk.statuses }

// statusBody is what a client actually reads. Decoded from JSON rather than from the handler's own
// types so the field names and the nulls are asserted as they go over the wire.
type statusBody struct {
	Version            string `json:"version"`
	TargetAgentVersion string `json:"targetAgentVersion"`
	StartedAt          string `json:"startedAt"`
	UptimeSeconds      int64  `json:"uptimeSeconds"`
	DB                 struct {
		OK        bool     `json:"ok"`
		LatencyMs *float64 `json:"latencyMs"`
		Error     string   `json:"error"`
	} `json:"db"`
	Agents *struct {
		Total    int64 `json:"total"`
		Online   int64 `json:"online"`
		Degraded int64 `json:"degraded"`
		Offline  int64 `json:"offline"`
		Revoked  int64 `json:"revoked"`
	} `json:"agents"`
	LastScan *struct {
		RunID      string  `json:"runId"`
		Status     string  `json:"status"`
		FinishedAt *string `json:"finishedAt"`
	} `json:"lastScan"`
	AuditSinks []struct {
		Type    string `json:"type"`
		Healthy bool   `json:"healthy"`
	} `json:"auditSinks"`
	Stream struct {
		HeartbeatIntervalSeconds int `json:"heartbeatIntervalSeconds"`
	} `json:"stream"`
}

func serve(t *testing.T, hdl *controllerstatus.Handler) (int, statusBody) {
	t.Helper()

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/controller/status",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.Status(rec, req)

	body := apitest.Decode[statusBody](t, rec)

	return rec.Code, body
}

// TestStatus_ReportsEverySection is the healthy case: the client reads one response and knows the
// build, the uptime, the fleet, the last scan and how often to expect a heartbeat.
func TestStatus_ReportsEverySection(t *testing.T) {
	t.Parallel()

	started := time.Now().UTC().Add(-90 * time.Second)
	finished := time.Now().UTC().Add(-2 * time.Minute)

	hdl := controllerstatus.New(
		fakePinger{},
		&fakeQueries{
			counts:  map[string]int64{"online": 2, "degraded": 1, "offline": 3},
			revoked: 4,
			run: db.OpsHistory{
				RunID:   "run-1",
				JobType: "scan",
				Status:  "ok",
				EndedAt: sql.NullTime{Time: finished, Valid: true},
			},
		},
		fakeSinks{statuses: []audit.SinkStatus{{Type: "webhook", Healthy: true}}},
		started,
	)

	code, body := serve(t, hdl)

	assert.Equal(t, http.StatusOK, code)
	assert.NotEmpty(t, body.Version)
	// The agent build the controller expects is its own: the two are released together.
	assert.Equal(t, body.Version, body.TargetAgentVersion)
	assert.GreaterOrEqual(t, body.UptimeSeconds, int64(90))

	assert.True(t, body.DB.OK)
	require.NotNil(t, body.DB.LatencyMs)
	assert.Empty(t, body.DB.Error)

	require.NotNil(t, body.Agents)
	assert.Equal(t, int64(6), body.Agents.Total, "total counts every live agent, revoked excluded")
	assert.Equal(t, int64(2), body.Agents.Online)
	assert.Equal(t, int64(1), body.Agents.Degraded)
	assert.Equal(t, int64(3), body.Agents.Offline)
	assert.Equal(
		t,
		int64(4),
		body.Agents.Revoked,
		"revoked agents are reported on their own, outside the fleet's total",
	)

	require.NotNil(t, body.LastScan)
	assert.Equal(t, "run-1", body.LastScan.RunID)
	require.NotNil(t, body.LastScan.FinishedAt)

	require.Len(t, body.AuditSinks, 1)
	assert.Equal(t, "webhook", body.AuditSinks[0].Type)

	assert.Equal(t, 15, body.Stream.HeartbeatIntervalSeconds,
		"the client decides overdue from the server's own interval")
}

// TestStatus_BrokenDatabaseIsStillA200 is the contract this endpoint exists for. A client maps a
// failed request to "controller unreachable"; answering 5xx here would report a controller that is
// plainly running as gone, and the operator would go looking for the wrong thing.
func TestStatus_BrokenDatabaseIsStillA200(t *testing.T) {
	t.Parallel()

	hdl := controllerstatus.New(
		fakePinger{err: errDatabaseDown},
		&fakeQueries{countsErr: errDatabaseDown, runErr: errDatabaseDown},
		nil,
		time.Now().UTC().Add(-time.Minute),
	)

	code, body := serve(t, hdl)

	assert.Equal(t, http.StatusOK, code)
	assert.False(t, body.DB.OK)
	assert.Equal(t, "query_failed", body.DB.Error)
	assert.Nil(t, body.Agents, "zeros would claim an empty fleet nobody counted")
	assert.Nil(t, body.LastScan)
	assert.NotEmpty(t, body.Version, "the process still knows what it is")
	assert.Equal(t, 15, body.Stream.HeartbeatIntervalSeconds)
}

// TestStatus_AQueryFailureAloneMarksTheDatabase: a ping proves a connection, not that queries
// complete. A pool that answers a ping while every statement times out is not a healthy database,
// and reporting db.ok=true there would leave the console showing "connected".
func TestStatus_AQueryFailureAloneMarksTheDatabase(t *testing.T) {
	t.Parallel()

	hdl := controllerstatus.New(
		fakePinger{},
		&fakeQueries{countsErr: context.DeadlineExceeded, runErr: context.DeadlineExceeded},
		nil,
		time.Now().UTC(),
	)

	code, body := serve(t, hdl)

	assert.Equal(t, http.StatusOK, code)
	assert.False(t, body.DB.OK)
	assert.Equal(t, "timeout", body.DB.Error)
	assert.Nil(t, body.Agents)
}

// TestStatus_NeverHavingScannedIsNotAFailure: a fresh controller has no scan to report, which says
// nothing about the database. Folding it into db.ok=false would show every new install as degraded.
func TestStatus_NeverHavingScannedIsNotAFailure(t *testing.T) {
	t.Parallel()

	hdl := controllerstatus.New(
		fakePinger{},
		&fakeQueries{counts: map[string]int64{}, runErr: sql.ErrNoRows},
		nil,
		time.Now().UTC(),
	)

	code, body := serve(t, hdl)

	assert.Equal(t, http.StatusOK, code)
	assert.True(t, body.DB.OK)
	assert.Empty(t, body.DB.Error)
	assert.Nil(t, body.LastScan)
	require.NotNil(t, body.Agents, "an empty fleet is an answer; the count succeeded")
	assert.Equal(t, int64(0), body.Agents.Total)
}

// TestStatus_ErrorIsAClassNotADriverMessage: any viewer can read this endpoint, and a driver error
// can carry a database path or a connection string.
func TestStatus_ErrorIsAClassNotADriverMessage(t *testing.T) {
	t.Parallel()

	hdl := controllerstatus.New(
		fakePinger{err: errLeaky},
		&fakeQueries{counts: map[string]int64{}},
		nil,
		time.Now().UTC(),
	)

	code, body := serve(t, hdl)

	assert.Equal(t, http.StatusOK, code)
	assert.Equal(t, "query_failed", body.DB.Error)
	assert.NotContains(t, body.DB.Error, "runhold.db")
}

// TestStatus_ReportsSinksSetAfterConstruction: the server type-asserts its auditor for sink health
// after the handlers are built, so the attachment has to work on an existing handler.
func TestStatus_ReportsSinksSetAfterConstruction(t *testing.T) {
	t.Parallel()

	hdl := controllerstatus.New(
		fakePinger{},
		&fakeQueries{counts: map[string]int64{}},
		nil,
		time.Now().UTC(),
	)

	_, before := serve(t, hdl)
	assert.Empty(t, before.AuditSinks)

	hdl.SetSinkStatus(fakeSinks{statuses: []audit.SinkStatus{{Type: "file", Healthy: false}}})

	_, after := serve(t, hdl)
	require.Len(t, after.AuditSinks, 1)
	assert.False(t, after.AuditSinks[0].Healthy)
}

// TestStatus_RevokedCountFailureIsNotHalfAnAnswer: the two counts are one fact. A summary that
// reported a fleet while the revoked number was unknown would invite the reader to subtract, so a
// failure of either leaves the whole section null and marks the database.
func TestStatus_RevokedCountFailureIsNotHalfAnAnswer(t *testing.T) {
	t.Parallel()

	hdl := controllerstatus.New(
		fakePinger{},
		&fakeQueries{
			counts:     map[string]int64{"online": 1},
			revokedErr: errDatabaseDown,
		},
		nil,
		time.Now().UTC(),
	)

	code, body := serve(t, hdl)

	assert.Equal(t, http.StatusOK, code)
	assert.Nil(t, body.Agents)
	assert.False(t, body.DB.OK)
	assert.Equal(t, "query_failed", body.DB.Error)
}
