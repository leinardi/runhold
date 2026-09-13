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

package labels_test

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/leinardi/runhold/internal/labels"
)

func TestDecodeJSON(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name       string
		raw        string
		wantLoose  map[string]string
		wantStrict map[string]string
	}{
		{name: "empty", raw: "", wantLoose: nil, wantStrict: nil},
		{name: "null", raw: "null", wantLoose: nil, wantStrict: nil},
		{
			name:       "empty object",
			raw:        "{}",
			wantLoose:  map[string]string{},
			wantStrict: map[string]string{},
		},
		{
			name:       "object",
			raw:        `{"a":"1"}`,
			wantLoose:  map[string]string{"a": "1"},
			wantStrict: map[string]string{"a": "1"},
		},
		{name: "malformed", raw: `{"a":`, wantLoose: nil, wantStrict: nil},
		{
			name:       "non-string value",
			raw:        `{"a":1,"b":"2"}`,
			wantLoose:  map[string]string{"a": "", "b": "2"},
			wantStrict: nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.wantLoose, labels.DecodeJSON(tc.raw))
			assert.Equal(t, tc.wantStrict, labels.DecodeJSONStrict(tc.raw))
			assert.Equal(
				t,
				tc.wantLoose,
				labels.DecodeNullJSON(sql.NullString{String: tc.raw, Valid: true}),
			)
			assert.Equal(
				t,
				tc.wantStrict,
				labels.DecodeNullJSONStrict(sql.NullString{String: tc.raw, Valid: true}),
			)
		})
	}
}

func TestDecodeNullJSON_NullYieldsNil(t *testing.T) {
	t.Parallel()

	null := sql.NullString{String: `{"a":"1"}`, Valid: false}

	assert.Nil(t, labels.DecodeNullJSON(null))
	assert.Nil(t, labels.DecodeNullJSONStrict(null))
}
