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

package apierr_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/leinardi/runhold/internal/api/apierr"
	"github.com/leinardi/runhold/internal/dispatcher"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/logtest"
	"github.com/leinardi/runhold/internal/transport/wire"
)

func TestWriteNotFound(t *testing.T) {
	rec := httptest.NewRecorder()
	apierr.WriteNotFound(rec)

	if rec.Code != http.StatusNotFound {
		t.Errorf("status: got %d want %d", rec.Code, http.StatusNotFound)
	}

	var body struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	}

	err := json.NewDecoder(rec.Body).Decode(&body)
	if err != nil {
		t.Fatalf("decode: %v", err)
	}

	if body.Code != "not_found" {
		t.Errorf("code: got %q want %q", body.Code, "not_found")
	}
}

func TestIsNotFound(t *testing.T) {
	if !apierr.IsNotFound(sql.ErrNoRows) {
		t.Error("should detect sql.ErrNoRows as not-found")
	}

	if apierr.IsNotFound(nil) {
		t.Error("nil should not be not-found")
	}
}

// A request the client abandoned is not a server fault, and logging it at error level fills the
// operator's log with lines nothing went wrong in — one per in-flight query, every time a page
// navigates. The 500 is still written: nobody is left to read it either way.
// Not parallel: it swaps the process-global logger.
func TestWriteInternal_CanceledLogsAtDebug(t *testing.T) {
	logged := captureLogs(t)

	rec := httptest.NewRecorder()
	apierr.WriteInternal(rec, "list services", fmt.Errorf("list services: %w", context.Canceled))

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status: got %d want %d", rec.Code, http.StatusInternalServerError)
	}

	if level := loggedLevel(t, logged.String()); level != slog.LevelDebug.String() {
		t.Errorf("level: got %q want %q", level, slog.LevelDebug.String())
	}
}

// Not parallel: it swaps the process-global logger.
func TestWriteInternal_RealFailureLogsAtError(t *testing.T) {
	logged := captureLogs(t)

	rec := httptest.NewRecorder()
	apierr.WriteInternal(rec, "list services", errBoom)

	if level := loggedLevel(t, logged.String()); level != slog.LevelError.String() {
		t.Errorf("level: got %q want %q", level, slog.LevelError.String())
	}
}

// Not parallel: it swaps the process-global logger.
func TestLogDegraded_Levels(t *testing.T) {
	cases := []struct {
		name  string
		err   error
		level slog.Level
	}{
		{name: "canceled", err: context.Canceled, level: slog.LevelDebug},
		{name: "failure", err: errBoom, level: slog.LevelWarn},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			logged := captureLogs(t)

			apierr.LogDegraded("list agent telemetry", tc.err)

			if level := loggedLevel(t, logged.String()); level != tc.level.String() {
				t.Errorf("level: got %q want %q", level, tc.level.String())
			}
		})
	}
}

// The diagnostic context a caller passes must survive at both levels: dropping it to fit the
// signature would leave a warning that says a read failed without saying for what.
//
// Not parallel: it swaps the process-global logger.
func TestLogDegraded_KeepsAttrs(t *testing.T) {
	for _, err := range []error{context.Canceled, errBoom} {
		t.Run(err.Error(), func(t *testing.T) {
			logged := captureLogs(t)

			apierr.LogDegraded(
				"list service update transitions",
				err,
				slog.String("service_id", "svc-1"),
			)

			//nolint:tagliatelle // the log attribute's own snake_case key
			var record struct {
				ServiceID string `json:"service_id"`
				Err       string `json:"err"`
			}

			decodeErr := json.Unmarshal(logged.Bytes(), &record)
			if decodeErr != nil {
				t.Fatalf("decode log line %q: %v", logged.String(), decodeErr)
			}

			if record.ServiceID != "svc-1" || record.Err != err.Error() {
				t.Errorf("record = %+v, want service_id svc-1 and err %q", record, err.Error())
			}
		})
	}
}

var errBoom = errors.New("boom")

// captureLogs points the global logger at a buffer for the duration of the test.
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()

	previous := logger.L()
	buf := &bytes.Buffer{}

	logger.Set(slog.New(slog.NewJSONHandler(buf, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { logger.Set(previous) })

	return buf
}

// loggedLevel returns the level of the single record captured.
func loggedLevel(t *testing.T, line string) string {
	t.Helper()

	var record struct {
		Level string `json:"level"`
	}

	err := json.Unmarshal([]byte(line), &record)
	if err != nil {
		t.Fatalf("decode log line %q: %v", line, err)
	}

	return record.Level
}

func TestParsePagination_Defaults(t *testing.T) {
	req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", http.NoBody)
	limit, offset := apierr.ParsePagination(req)

	if limit != 100 {
		t.Errorf("default limit: got %d want 100", limit)
	}

	if offset != 0 {
		t.Errorf("default offset: got %d want 0", offset)
	}
}

func TestParsePagination_MaxLimit(t *testing.T) {
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/?limit=9999",
		http.NoBody,
	)
	limit, _ := apierr.ParsePagination(req)

	if limit != 500 {
		t.Errorf("max limit: got %d want 500", limit)
	}
}

func TestPaginate(t *testing.T) {
	items := []int{1, 2, 3, 4, 5}

	page := apierr.Paginate(items, 2, 2)
	if len(page) != 2 || page[0] != 3 || page[1] != 4 {
		t.Errorf("paginate(offset=2,limit=2): got %v", page)
	}

	empty := apierr.Paginate(items, 10, 5)
	if empty != nil {
		t.Errorf("paginate beyond end: got %v want nil", empty)
	}
}

// TestWriteDispatchError_DefaultBranchNamesTheAction: the four recognized dispatch outcomes carry
// their own explanation, so the default branch -- an error nobody has classified -- is the only
// one that has to say what was being dispatched. It is also the only branch that reads the action,
// which is why it is the one pinned here.
//
// Captured with logtest rather than the captureLogs helper above: what matters here is which line
// was written, not at which level, and logtest is the harness the rest of the repository asserts
// messages with. captureLogs stays for the tests that assert a level, which logtest does not keep.
//
// Not parallel: it swaps the process-global logger.
func TestWriteDispatchError_DefaultBranchNamesTheAction(t *testing.T) {
	capture := logtest.Install(t)
	rec := httptest.NewRecorder()

	apierr.WriteDispatchError(rec, "dispatch container.restart", errBoom)

	if rec.Code != http.StatusInternalServerError {
		t.Errorf("status: got %d want 500", rec.Code)
	}

	messages := capture.Messages()
	if len(messages) != 1 || messages[0] != "dispatch container.restart" {
		t.Errorf("logged %v, want one line naming the dispatch", messages)
	}
}

// TestWriteDispatchError_RecognizedOutcomeIsNotAFailure: a busy target is an answer, not a fault,
// so it neither reaches the default branch nor writes a log line an operator has to triage.
//
// Not parallel: it swaps the process-global logger.
func TestWriteDispatchError_RecognizedOutcomeIsNotAFailure(t *testing.T) {
	capture := logtest.Install(t)
	rec := httptest.NewRecorder()

	apierr.WriteDispatchError(rec, "dispatch container.restart",
		fmt.Errorf("restart: %w", dispatcher.ErrTargetBusy))

	if rec.Code != http.StatusConflict {
		t.Errorf("status: got %d want 409", rec.Code)
	}

	if messages := capture.Messages(); len(messages) != 0 {
		t.Errorf("logged %v, want nothing: a busy target is not a controller failure", messages)
	}
}

// TestWriteActionFailure_Status pins which agent refusals are conflicts: a service update the agent
// declined before touching the engine is 409, because the request conflicts with the service as it
// is declared and will keep conflicting until that changes. Every other failure stays 500, and the
// agent's own code and message travel through either way.
func TestWriteActionFailure_Status(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		result     wire.ActionResultPayload
		wantStatus int
		wantCode   string
	}{
		{
			name: "service update refused",
			result: wire.ActionResultPayload{
				Status: wire.ActionStatusFailure,
				Error: &wire.ErrorPayload{
					Code:    wire.ErrorCodeServiceUpdateUnsupported,
					Message: "redeploy the service",
				},
			},
			wantStatus: http.StatusConflict,
			wantCode:   "service_update_unsupported",
		},
		{
			name: "any other agent failure",
			result: wire.ActionResultPayload{
				Status: wire.ActionStatusFailure,
				Error:  &wire.ErrorPayload{Code: wire.ErrorCodeInternal, Message: "boom"},
			},
			wantStatus: http.StatusInternalServerError,
			wantCode:   "internal",
		},
		{
			name:       "a failure with no detail",
			result:     wire.ActionResultPayload{Status: wire.ActionStatusFailure},
			wantStatus: http.StatusInternalServerError,
			wantCode:   apierr.CodeActionFailed,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rec := httptest.NewRecorder()
			apierr.WriteActionFailure(rec, tc.result)

			if rec.Code != tc.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tc.wantStatus)
			}

			var body struct {
				Code string `json:"code"`
			}

			err := json.NewDecoder(rec.Body).Decode(&body)
			if err != nil {
				t.Fatalf("decode body: %v", err)
			}

			if body.Code != tc.wantCode {
				t.Errorf("code = %q, want %q", body.Code, tc.wantCode)
			}
		})
	}
}
