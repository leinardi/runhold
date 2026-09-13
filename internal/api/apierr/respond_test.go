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
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/leinardi/runhold/internal/api/apierr"
)

func TestRespondPage(t *testing.T) {
	t.Parallel()

	rows := []int{1, 2, 3, 4, 5}
	double := func(row *int) string { return strconv.Itoa(*row * 2) }

	cases := []struct {
		name  string
		query string
		want  string
	}{
		{name: "page", query: "?limit=2&offset=1", want: `{"items":["4","6"],"total":5}` + "\n"},
		{
			name:  "beyond the end is an empty page",
			query: "?offset=10",
			want:  `{"items":[],"total":5}` + "\n",
		},
		{name: "defaults", query: "", want: `{"items":["2","4","6","8","10"],"total":5}` + "\n"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			rec := httptest.NewRecorder()
			req := httptest.NewRequestWithContext(
				t.Context(),
				http.MethodGet,
				"/items"+tc.query,
				http.NoBody,
			)

			apierr.RespondPage(rec, req, "encode items", rows, double)

			assert.Equal(t, http.StatusOK, rec.Code)
			assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
			assert.Equal(t, tc.want, rec.Body.String())
		})
	}
}

func TestWriteAccepted(t *testing.T) {
	t.Parallel()

	rec := httptest.NewRecorder()

	apierr.WriteAccepted(rec, "op-1", map[string]string{"operationId": "op-1"})

	assert.Equal(t, http.StatusAccepted, rec.Code)
	assert.Equal(t, "/api/audit/op-1", rec.Header().Get("Location"))
	assert.Equal(t, "application/json", rec.Header().Get("Content-Type"))
	assert.JSONEq(t, `{"operationId":"op-1"}`, rec.Body.String())
	assert.NotContains(t, rec.Body.String(), "\n")
}
