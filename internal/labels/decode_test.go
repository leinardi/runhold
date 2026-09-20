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

// TestIsProtectedJSON pins what the five hand-written copies this replaced all agreed on, and the
// one thing worth stating out loud: a blob that half-decodes carries no protection, so a protect
// label read out of broken JSON is not a protect label.
func TestIsProtectedJSON(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		raw  string
		want bool
	}{
		{name: "empty", raw: "", want: false},
		{name: "null", raw: "null", want: false},
		{name: "no labels", raw: "{}", want: false},
		{name: "other labels", raw: `{"com.example":"1"}`, want: false},
		{name: "protected", raw: `{"runhold.prune.protect":"true"}`, want: true},
		{name: "explicitly not protected", raw: `{"runhold.prune.protect":"false"}`, want: false},
		{name: "not the canonical true", raw: `{"runhold.prune.protect":"True"}`, want: false},
		{name: "malformed", raw: `{"runhold.prune.protect":"true"`, want: false},
		{
			name: "protected alongside a non-string value",
			raw:  `{"runhold.prune.protect":"true","replicas":3}`,
			want: false,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, labels.IsProtectedJSON(tc.raw))
			assert.Equal(
				t,
				tc.want,
				labels.IsProtectedNullJSON(sql.NullString{String: tc.raw, Valid: true}),
			)
		})
	}
}

// TestIsProtectedNullJSON_NullIsUnprotected: a NULL label column is a resource nobody labeled,
// not a resource whose protection is unknown.
func TestIsProtectedNullJSON_NullIsUnprotected(t *testing.T) {
	t.Parallel()

	assert.False(t, labels.IsProtectedNullJSON(sql.NullString{
		String: `{"runhold.prune.protect":"true"}`,
		Valid:  false,
	}))
}
