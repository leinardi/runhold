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

package quarantines_test

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"github.com/leinardi/runhold/internal/api/quarantines"
	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

const (
	ackTargetType = "service"
	ackTargetID   = "svc-blocked"
	ackPath       = "/api/quarantines/" + ackTargetType + "/" + ackTargetID + "/acknowledge"
)

// recordingPublisher keeps every event the handler announced after a commit.
type recordingPublisher struct {
	mu     sync.Mutex
	events []*audit.Event
}

func (pub *recordingPublisher) PublishAudit(evt *audit.Event) {
	pub.mu.Lock()
	defer pub.mu.Unlock()

	pub.events = append(pub.events, evt)
}

func (pub *recordingPublisher) count() int {
	pub.mu.Lock()
	defer pub.mu.Unlock()

	return len(pub.events)
}

// ackFixture is one acknowledgement test's world: the database it reads, the router that serves
// the endpoint, and the publisher that records what was announced.
type ackFixture struct {
	sqlDB     *sql.DB
	router    *chi.Mux
	publisher *recordingPublisher
}

// newAckFixture builds a migrated database carrying one quarantine, and the handler over it.
func newAckFixture(t *testing.T) *ackFixture {
	t.Helper()

	sqlDB := dbtest.Open(t)
	queries := db.New(sqlDB)

	_, err := sqlDB.ExecContext(
		context.Background(),
		`INSERT INTO action_quarantines
		     (target_type, target_id, operation_id, reason, created_at)
		 VALUES (?, ?, ?, ?, ?)`,
		ackTargetType, ackTargetID, "op-1", "indeterminate",
		time.Now().UTC().Format(time.RFC3339),
	)
	if err != nil {
		t.Fatalf("seed quarantine: %v", err)
	}

	publisher := &recordingPublisher{}
	hdl := quarantines.New(queries, publisher)

	router := chi.NewRouter()
	router.Post("/api/quarantines/{targetType}/{targetId}/acknowledge", hdl.Acknowledge)

	return &ackFixture{sqlDB: sqlDB, router: router, publisher: publisher}
}

// acknowledge serves one acknowledgement and returns the recorded response.
func (fix *ackFixture) acknowledge() *httptest.ResponseRecorder {
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodPost,
		ackPath,
		http.NoBody,
	)

	rec := httptest.NewRecorder()
	fix.router.ServeHTTP(rec, req)

	return rec
}

// abortEveryWriteTo installs a trigger that refuses every write of kind ("INSERT", "DELETE") to
// table, which is how this file makes one half of the transaction fail while the other half is
// perfectly able to succeed. A stubbed query layer could not do that: what is under test is that
// the database rolls the two back together.
func (fix *ackFixture) abortEveryWriteTo(t *testing.T, kind, table string) {
	t.Helper()

	_, err := fix.sqlDB.ExecContext(context.Background(),
		`CREATE TRIGGER refuse_`+kind+`_`+table+` BEFORE `+kind+` ON `+table+`
		 BEGIN SELECT RAISE(ABORT, 'refused'); END`)
	if err != nil {
		t.Fatalf("install %s trigger on %s: %v", kind, table, err)
	}
}

// rows counts what is left in table.
func (fix *ackFixture) rows(t *testing.T, table string) int {
	t.Helper()

	var count int

	err := fix.sqlDB.QueryRowContext(
		context.Background(),
		`SELECT COUNT(*) FROM `+table,
	).Scan(&count)
	if err != nil {
		t.Fatalf("count %s: %v", table, err)
	}

	return count
}

// TestAcknowledge_ClearsTheBlockAndRecordsItOnce is the baseline the failure cases are measured
// against: one acknowledgement clears the block, leaves exactly one audit row, and announces that
// row exactly once.
//
// The count of announcements is the part worth stating. The row is written inside the transaction,
// which bypasses the auditor's own fan-out, so the publisher is the only thing that tells the
// browser stream and the external sinks about it -- and calling Record as well would write a
// second row for one acknowledgement.
func TestAcknowledge_ClearsTheBlockAndRecordsItOnce(t *testing.T) {
	t.Parallel()

	fix := newAckFixture(t)

	rec := fix.acknowledge()

	if rec.Code != http.StatusNoContent {
		t.Fatalf("status: got %d want 204; body: %s", rec.Code, rec.Body.String())
	}

	if left := fix.rows(t, "action_quarantines"); left != 0 {
		t.Errorf("%d quarantines left: the block was not cleared", left)
	}

	if events := fix.rows(t, "audit_events"); events != 1 {
		t.Errorf("%d audit rows, want exactly 1", events)
	}

	if announced := fix.publisher.count(); announced != 1 {
		t.Errorf("announced %d times, want exactly 1", announced)
	}
}

// TestAcknowledge_AuditFailureKeepsTheBlock: the record is not optional. An audit insert that
// fails rolls the delete back with it, so there is no state in which a target was unblocked and
// nobody knows who unblocked it.
func TestAcknowledge_AuditFailureKeepsTheBlock(t *testing.T) {
	t.Parallel()

	fix := newAckFixture(t)
	fix.abortEveryWriteTo(t, "INSERT", "audit_events")

	rec := fix.acknowledge()

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status: got %d want 500; body: %s", rec.Code, rec.Body.String())
	}

	if left := fix.rows(t, "action_quarantines"); left != 1 {
		t.Errorf("%d quarantines left, want the original 1: the delete was not rolled back with "+
			"the audit row that failed", left)
	}

	if announced := fix.publisher.count(); announced != 0 {
		t.Errorf("announced %d times, want none: nothing was committed", announced)
	}
}

// TestAcknowledge_DeleteFailureWritesNoAuditRow is the other direction: a record of an
// acknowledgement that did not clear anything would be a lie, so a failed delete takes the audit
// row with it.
func TestAcknowledge_DeleteFailureWritesNoAuditRow(t *testing.T) {
	t.Parallel()

	fix := newAckFixture(t)
	fix.abortEveryWriteTo(t, "DELETE", "action_quarantines")

	rec := fix.acknowledge()

	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("status: got %d want 500; body: %s", rec.Code, rec.Body.String())
	}

	if events := fix.rows(t, "audit_events"); events != 0 {
		t.Errorf("%d audit rows, want none: nothing was cleared, so nothing may claim it was",
			events)
	}

	if announced := fix.publisher.count(); announced != 0 {
		t.Errorf("announced %d times, want none: nothing was committed", announced)
	}
}

// TestAcknowledge_ConcurrentAcknowledgementsYieldOneSuccessAndOne404: two operators pressing the
// same button is not two acknowledgements. Exactly one clears the block and leaves one record; the
// other is told there is nothing there, and adds nothing to the trail.
func TestAcknowledge_ConcurrentAcknowledgementsYieldOneSuccessAndOne404(t *testing.T) {
	t.Parallel()

	fix := newAckFixture(t)

	var (
		wait  sync.WaitGroup
		codes [2]int
	)

	wait.Add(len(codes))

	for idx := range codes {
		go func() {
			defer wait.Done()

			codes[idx] = fix.acknowledge().Code
		}()
	}

	wait.Wait()

	cleared, missing := 0, 0

	for _, code := range codes {
		switch code {
		case http.StatusNoContent:
			cleared++
		case http.StatusNotFound:
			missing++
		default:
			t.Errorf("unexpected status %d: an acknowledgement either clears the block or finds "+
				"it gone", code)
		}
	}

	if cleared != 1 || missing != 1 {
		t.Errorf("got %d cleared and %d not-found, want exactly one of each", cleared, missing)
	}

	if events := fix.rows(t, "audit_events"); events != 1 {
		t.Errorf("%d audit rows, want exactly 1: only one acknowledgement happened", events)
	}

	if announced := fix.publisher.count(); announced != 1 {
		t.Errorf("announced %d times, want exactly 1", announced)
	}
}
