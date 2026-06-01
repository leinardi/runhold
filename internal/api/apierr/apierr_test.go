/*
 * This file is part of DriftLock.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * DriftLock is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 *
 * DriftLock is distributed in the hope that it will be useful,
 * but WITHOUT ANY WARRANTY; without even the implied warranty of
 * MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE.  See the
 * GNU General Public License for more details.
 *
 * You should have received a copy of the GNU General Public License
 * along with DriftLock.  If not, see <http://www.gnu.org/licenses/>.
 */

package apierr_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/leinardi/driftlock/internal/api/apierr"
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
