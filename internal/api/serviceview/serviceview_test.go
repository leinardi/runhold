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

package serviceview_test

import (
	"database/sql"
	"testing"

	"github.com/stretchr/testify/assert"

	"github.com/leinardi/runhold/internal/api/serviceview"
	"github.com/leinardi/runhold/internal/imagecheck/checkmodel"
)

func TestFlags(t *testing.T) {
	t.Parallel()

	managed := sql.NullString{String: `{"runhold.managed":"true"}`, Valid: true}

	cases := []struct {
		name string
		base []string
		cond serviceview.Conditions
		want []string
	}{
		{name: "managed and quiet", cond: serviceview.Conditions{Labels: managed}, want: nil},
		{
			name: "every condition, in badge order",
			cond: serviceview.Conditions{
				UpdateState:  checkmodel.StateUpdateAvailable,
				Rollback:     true,
				AgentOffline: true,
			},
			want: []string{
				"image-digest-drift",
				"rollback-detected",
				"unmanaged-resource",
				"agent-offline",
			},
		},
		{
			name: "base badges are kept and not repeated",
			base: []string{"orphaned-compose-container", "agent-offline"},
			cond: serviceview.Conditions{Labels: managed, AgentOffline: true},
			want: []string{"orphaned-compose-container", "agent-offline"},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			assert.Equal(t, tc.want, serviceview.Flags(tc.base, &tc.cond))
		})
	}
}
