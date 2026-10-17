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

package audit_test

import (
	"bufio"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/apitest"
	apiAudit "github.com/leinardi/runhold/internal/api/audit"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

func exportAudit(t *testing.T, queries *db.Queries, target string) *httptest.ResponseRecorder {
	t.Helper()

	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, target, http.NoBody)
	rec := httptest.NewRecorder()

	apiAudit.New(queries).Export(rec, req)

	return rec
}

func readCSV(t *testing.T, rec *httptest.ResponseRecorder) [][]string {
	t.Helper()

	records, err := csv.NewReader(strings.NewReader(rec.Body.String())).ReadAll()
	if err != nil {
		t.Fatalf("parse csv export: %v", err)
	}

	return records
}

// TestExport_CSVIsEveryMatchingEvent: the file is the whole filtered answer, not a page of it, so
// an export longer than one batch must still carry every event, once, in the list's order.
func TestExport_CSVIsEveryMatchingEvent(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	aud := audit.New(queries)
	base := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)

	const total = 1203

	for idx := range total {
		insertEvent(t, aud, fmt.Sprintf("op-%04d", idx), "alice", "service", "svc-1",
			"service.restart", "success", base.Add(time.Duration(idx)*time.Millisecond))
	}

	insertEvent(t, aud, "op-bob", "bob", "service", "svc-2", "service.restart", "success", base)

	rec := exportAudit(t, queries, "/api/audit/export?actor=alice")

	apitest.RequireStatus(t, rec, http.StatusOK)

	if got := rec.Header().Get("Content-Type"); got != "text/csv; charset=utf-8" {
		t.Errorf("Content-Type = %q", got)
	}

	disposition := rec.Header().Get("Content-Disposition")
	if !strings.HasPrefix(disposition, `attachment; filename="runhold-audit-`) ||
		!strings.HasSuffix(disposition, `.csv"`) {
		t.Errorf("Content-Disposition = %q", disposition)
	}

	records := readCSV(t, rec)
	if strings.Join(
		records[0],
		",",
	) != "startedAt,endedAt,operationId,runId,trigger,actor,action,result,"+
		"targetType,targetId,targetName,nodeId,errorDetails,outcome" {
		t.Fatalf("header = %v", records[0])
	}

	seen := map[string]bool{}
	for _, row := range records[1:] {
		if seen[row[2]] {
			t.Fatalf("operation %s exported twice", row[2])
		}

		seen[row[2]] = true

		if row[5] != "alice" {
			t.Fatalf("row %v escaped the actor filter", row)
		}
	}

	if len(seen) != total {
		t.Fatalf("exported %d events, want %d", len(seen), total)
	}
}

// TestExport_NDJSONIsTheListShape: one AuditEvent per line, the same object GET /api/audit
// returns, so a script reads the export with the API's own schema.
func TestExport_NDJSONIsTheListShape(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	aud := audit.New(queries)
	now := time.Now().UTC().Truncate(time.Second)

	insertEvent(
		t,
		aud,
		"op-1",
		"alice",
		"service",
		"svc-1",
		"service.restart",
		"success",
		now.Add(-2*time.Minute),
	)
	insertEvent(
		t,
		aud,
		"op-2",
		"alice",
		"service",
		"svc-1",
		"service.remove",
		"failure",
		now.Add(-time.Minute),
	)

	rec := exportAudit(t, queries, "/api/audit/export?format=ndjson&order=asc")

	apitest.RequireStatus(t, rec, http.StatusOK)

	if got := rec.Header().Get("Content-Type"); got != "application/x-ndjson" {
		t.Errorf("Content-Type = %q", got)
	}

	var ids []string

	scanner := bufio.NewScanner(strings.NewReader(rec.Body.String()))
	for scanner.Scan() {
		var evt map[string]any

		err := json.Unmarshal(scanner.Bytes(), &evt)
		if err != nil {
			t.Fatalf("line %q is not JSON: %v", scanner.Text(), err)
		}

		id, _ := evt["operationId"].(string)
		ids = append(ids, id)
	}

	if strings.Join(ids, ",") != "op-1,op-2" {
		t.Errorf("operation ids = %v, want oldest first", ids)
	}
}

// TestExport_CSVNeutralizesFormulas: an actor or a container name is text from outside the
// controller, and a spreadsheet evaluates a cell that starts like a formula.
func TestExport_CSVNeutralizesFormulas(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	aud := audit.New(queries)

	insertEvent(
		t,
		aud,
		"op-1",
		"=HYPERLINK(\"http://x\")",
		"container",
		"+cmd",
		"container.restart",
		"success",
		time.Now().UTC().Add(-time.Minute),
	)

	records := readCSV(t, exportAudit(t, queries, "/api/audit/export"))

	if records[1][5] != `'=HYPERLINK("http://x")` || records[1][9] != "'+cmd" {
		t.Errorf("row = %v, want the formula cells prefixed with an apostrophe", records[1])
	}
}

// TestExport_RedactsStoredCredentials: the export is a projection like the list, and redacts the
// same way on the way out.
func TestExport_RedactsStoredCredentials(t *testing.T) {
	t.Parallel()

	database := dbtest.Open(t)
	queries := db.New(database)

	_, err := database.ExecContext(
		t.Context(),
		`INSERT INTO audit_events
		 (operation_id, trigger, actor, target_type, target_id, action, result, error_details, started_at)
		 VALUES ('op-raw', 'manual', 'alice', 'service', 'svc-1', 'service.restart', 'failure', ?, ?)`,
		"Cannot connect to the Docker daemon at tcp://user:secret@host:2376",
		time.Now().UTC().Add(-time.Minute).Format(time.RFC3339),
	)
	if err != nil {
		t.Fatalf("insert raw audit event: %v", err)
	}

	for _, format := range []string{"csv", "ndjson"} {
		body := exportAudit(t, queries, "/api/audit/export?format="+format).Body.String()
		if strings.Contains(body, "secret") || !strings.Contains(body, "tcp://***@host:2376") {
			t.Errorf("%s export = %q, want the credential redacted", format, body)
		}
	}
}

func TestExport_RejectsAnUnknownFormatOrFilter(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)

	for _, target := range []string{
		"/api/audit/export?format=xml",
		"/api/audit/export?since=yesterday",
		"/api/audit/export?q=" + strings.Repeat("x", 201),
	} {
		apitest.RequireStatus(t, exportAudit(t, queries, target), http.StatusBadRequest)
	}
}

// TestExport_HonorsTheSearch: the export is what the list shows, search included.
func TestExport_HonorsTheSearch(t *testing.T) {
	t.Parallel()

	queries := dbtest.Queries(t)
	aud := audit.New(queries)
	now := time.Now().UTC().Truncate(time.Second)

	insertEvent(
		t,
		aud,
		"op-1",
		"alice",
		"container",
		"3f9c2a71be04",
		"container.restart",
		"success",
		now,
	)
	insertEvent(
		t,
		aud,
		"op-2",
		"bob",
		"container",
		"77aa01bb02cc",
		"container.stop",
		"failure",
		now,
	)

	rec := exportAudit(t, queries, "/api/audit/export?q=77aa01")

	apitest.RequireStatus(t, rec, http.StatusOK)

	records := readCSV(t, rec)
	if len(records) != 2 || records[1][2] != "op-2" {
		t.Fatalf("export under a search = %v, want the header and op-2", records)
	}
}
