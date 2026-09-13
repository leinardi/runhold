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

package containers_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/containers"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

func TestContainersList_Empty(t *testing.T) {
	hdl := containers.New(dbtest.Queries(t), nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/containers",
		http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)
}

func TestContainersGet_NotFound(t *testing.T) {
	hdl := containers.New(dbtest.Queries(t), nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(),
		http.MethodGet,
		"/api/containers/nope",
		http.NoBody,
	)
	req = apitest.WithChiParam(req, "id", "nope")
	rec := httptest.NewRecorder()
	hdl.Get(rec, req)

	apitest.RequireStatus(t, rec, http.StatusNotFound)
}
