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

package resourceremove_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/leinardi/runhold/internal/api/resourceremove"
)

// TestIdentityPrevState pins the two fields a config's or a secret's prior state may carry, and
// only those two: this is the shape that exists precisely because the resource's own content must
// never reach an audit event, so a third key appearing here would be the bug.
func TestIdentityPrevState(t *testing.T) {
	t.Parallel()

	var state map[string]any

	require.NoError(t, json.Unmarshal(
		[]byte(resourceremove.IdentityPrevState("db-password", "2026-09-20T10:00:00Z")),
		&state,
	))

	assert.Equal(t, map[string]any{
		"name":      "db-password",
		"createdAt": "2026-09-20T10:00:00Z",
	}, state)
}

// TestIdentityPrevState_MissingCreationTime: a row whose creation time is NULL reads as empty
// here, which is how the handlers have always passed it, and still produces a usable state --
// the name is the part an operator reading the audit log needs.
func TestIdentityPrevState_MissingCreationTime(t *testing.T) {
	t.Parallel()

	assert.JSONEq(
		t,
		`{"name":"tls-cert","createdAt":""}`,
		resourceremove.IdentityPrevState("tls-cert", ""),
	)
}
