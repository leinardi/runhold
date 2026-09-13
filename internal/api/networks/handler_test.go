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

package networks_test

import (
	"context"
	"database/sql"
	"testing"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/networks"
	"github.com/leinardi/runhold/internal/api/resourceremove/resourceremovetest"
	"github.com/leinardi/runhold/internal/db"
)

// TestNetworks_Conformance runs the handler cases shared by every removable resource kind. The
// fixture is a local-scope bridge network, which routes to its owning node rather than a manager.
func TestNetworks_Conformance(t *testing.T) {
	resourceremovetest.Run(t, &resourceremovetest.Kind[*networks.Handler]{
		New:      networks.New,
		Seed:     seedNetworkWithLabels,
		Resource: "networks",
		IDPrefix: "net",
		ParamKey: "id",
		IDField:  "networkId",
	})
}

// seedNetworkWithLabels upserts one removal-eligible network owned by coveredAgent.
func seedNetworkWithLabels(
	tb testing.TB,
	queries *db.Queries,
	networkID string,
	labels sql.NullString,
) {
	tb.Helper()

	err := queries.UpsertNetwork(context.Background(), &db.UpsertNetworkParams{
		NetworkID:   networkID,
		AgentID:     sql.NullString{String: coveredAgent, Valid: true},
		Name:        networkID,
		Driver:      "bridge",
		Scope:       "local",
		Labels:      labels,
		CollectedAt: apitest.Now(),
	})
	if err != nil {
		tb.Fatalf("seed network %q: %v", networkID, err)
	}
}
