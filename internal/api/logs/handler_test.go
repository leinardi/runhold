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

package logs_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/logs"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

func decodeErrBody(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()

	body := apitest.Decode[struct {
		Code string `json:"code"`
	}](t, rec)

	return body.Code
}

func TestStartContainerLogs_InvalidBody(t *testing.T) {
	t.Parallel()

	hdl := logs.New(dbtest.Queries(t), nil, nil)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodPost,
		"/api/containers/c1/logs",
		strings.NewReader("{not json"),
	)
	req = apitest.WithChiParam(req, "id", "c1")

	rec := httptest.NewRecorder()
	hdl.StartContainerLogs(rec, req)

	apitest.RequireStatus(t, rec, http.StatusBadRequest)

	if code := decodeErrBody(t, rec); code != "invalid_body" {
		t.Errorf("code: got %q, want %q", code, "invalid_body")
	}
}

func TestStartContainerLogs_TrailingGarbage(t *testing.T) {
	t.Parallel()

	cases := []string{`{"tail":"50"}{"tail":"60"}`, `{"tail":"50"}garbage`}

	for _, body := range cases {
		t.Run(body, func(t *testing.T) {
			t.Parallel()

			hdl := logs.New(dbtest.Queries(t), nil, nil)

			req := httptest.NewRequestWithContext(
				context.Background(),
				http.MethodPost,
				"/api/containers/c1/logs",
				strings.NewReader(body),
			)
			req = apitest.WithChiParam(req, "id", "c1")

			rec := httptest.NewRecorder()
			hdl.StartContainerLogs(rec, req)

			apitest.RequireStatus(t, rec, http.StatusBadRequest)

			if code := decodeErrBody(t, rec); code != "invalid_body" {
				t.Errorf("code: got %q, want %q", code, "invalid_body")
			}
		})
	}
}

func TestStartContainerLogs_InvalidTail(t *testing.T) {
	t.Parallel()

	cases := []string{`{"tail":"-1"}`, `{"tail":"soon"}`, `{"tail":"1.5"}`}

	for _, body := range cases {
		t.Run(body, func(t *testing.T) {
			t.Parallel()

			hdl := logs.New(dbtest.Queries(t), nil, nil)

			req := httptest.NewRequestWithContext(
				context.Background(),
				http.MethodPost,
				"/api/containers/c1/logs",
				strings.NewReader(body),
			)
			req = apitest.WithChiParam(req, "id", "c1")

			rec := httptest.NewRecorder()
			hdl.StartContainerLogs(rec, req)

			apitest.RequireStatus(t, rec, http.StatusBadRequest)

			if code := decodeErrBody(t, rec); code != "invalid_param" {
				t.Errorf("code: got %q, want %q", code, "invalid_param")
			}
		})
	}
}

func TestStartContainerLogs_TailAll(t *testing.T) {
	t.Parallel()

	// "all" is a valid non-numeric tail value and must not be rejected by the
	// numeric-tail validation. The container does not exist in the empty test DB,
	// so a pass-through 404 (not a 400) proves validation succeeded.
	hdl := logs.New(dbtest.Queries(t), nil, nil)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodPost,
		"/api/containers/c1/logs",
		strings.NewReader(`{"tail":"all"}`),
	)
	req = apitest.WithChiParam(req, "id", "c1")

	rec := httptest.NewRecorder()
	hdl.StartContainerLogs(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf(
			"status: got %d, want %d (tail=all must not be rejected as invalid_param, body %s)",
			rec.Code,
			http.StatusNotFound,
			rec.Body.String(),
		)
	}
}

func TestStartContainerLogs_InvalidSinceUntil(t *testing.T) {
	t.Parallel()

	cases := map[string]string{
		"bad since":         `{"since":"not-a-timestamp"}`,
		"bad until":         `{"until":"not-a-timestamp"}`,
		"since after until": `{"since":"2026-01-02T00:00:00Z","until":"2026-01-01T00:00:00Z"}`,
	}

	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			hdl := logs.New(dbtest.Queries(t), nil, nil)

			req := httptest.NewRequestWithContext(
				context.Background(),
				http.MethodPost,
				"/api/containers/c1/logs",
				strings.NewReader(body),
			)
			req = apitest.WithChiParam(req, "id", "c1")

			rec := httptest.NewRecorder()
			hdl.StartContainerLogs(rec, req)

			apitest.RequireStatus(t, rec, http.StatusBadRequest)

			if code := decodeErrBody(t, rec); code != "invalid_param" {
				t.Errorf("code: got %q, want %q", code, "invalid_param")
			}
		})
	}
}

func TestStartContainerLogs_NoBody_DefaultsPreserved(t *testing.T) {
	t.Parallel()

	// An absent body must not be treated as an invalid one — validation should
	// pass straight through to the container lookup (404, not 400).
	hdl := logs.New(dbtest.Queries(t), nil, nil)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodPost,
		"/api/containers/missing/logs",
		http.NoBody,
	)
	req = apitest.WithChiParam(req, "id", "missing")

	rec := httptest.NewRecorder()
	hdl.StartContainerLogs(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf(
			"status: got %d, want %d (body %s)",
			rec.Code,
			http.StatusNotFound,
			rec.Body.String(),
		)
	}
}

func TestStartServiceLogs_InvalidBody(t *testing.T) {
	t.Parallel()

	hdl := logs.New(dbtest.Queries(t), nil, nil)

	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodPost,
		"/api/services/s1/logs",
		strings.NewReader("{not json"),
	)
	req = apitest.WithChiParam(req, "id", "s1")

	rec := httptest.NewRecorder()
	hdl.StartServiceLogs(rec, req)

	apitest.RequireStatus(t, rec, http.StatusBadRequest)

	if code := decodeErrBody(t, rec); code != "invalid_body" {
		t.Errorf("code: got %q, want %q", code, "invalid_body")
	}
}
