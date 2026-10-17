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
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/api/apitest"
	"github.com/leinardi/runhold/internal/api/networks"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
)

// networkResponse mirrors only what this test asserts on.
type networkResponse struct {
	NetworkID            string  `json:"networkId"`
	Name                 string  `json:"name"`
	UsedBy               []any   `json:"usedBy"`
	SafeToRemove         string  `json:"safeToRemove"`
	UnknownReason        *string `json:"unknownReason"`
	RemovalEligible      bool    `json:"removalEligible"`
	RemovalBlockedReason *string `json:"removalBlockedReason"`
}

func seedNetwork(t *testing.T, queries *db.Queries, networkID, name, driver, scope string) {
	t.Helper()

	// networks.agent_id is a foreign key, so the owning agent must exist first.
	apitest.SeedAgent(t, queries, &db.InsertAgentParams{AgentID: "agent-1", SwarmRole: "manager"})

	err := queries.UpsertNetwork(context.Background(), &db.UpsertNetworkParams{
		NetworkID:   networkID,
		AgentID:     sql.NullString{String: "agent-1", Valid: true},
		Name:        name,
		Driver:      driver,
		Scope:       scope,
		CollectedAt: time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("seed network %q: %v", networkID, err)
	}
}

// TestNetworksList_CarriesConsumerAndRemovalFields covers the two independent answers the response
// now carries, and that they really are independent: this fixture has no agent session at all, so
// consumer coverage fails and safeToRemove is unknown, while removalEligible is a pure driver/scope
// policy question that is answerable regardless.
func TestNetworksList_CarriesConsumerAndRemovalFields(t *testing.T) {
	queries := dbtest.Queries(t)
	seedNetwork(t, queries, "net-ok", "app_backend", "overlay", "swarm")
	seedNetwork(t, queries, "net-plugin", "weave0", "weaveworks/net-plugin", "local")
	seedNetwork(t, queries, "net-gwbridge", "docker_gwbridge", "bridge", "local")

	hdl := networks.New(queries, apitest.TestProjector(queries), nil, nil, nil)
	req := httptest.NewRequestWithContext(
		context.Background(), http.MethodGet, "/api/networks", http.NoBody,
	)
	rec := httptest.NewRecorder()
	hdl.List(rec, req)

	apitest.RequireStatus(t, rec, http.StatusOK)

	body := apitest.Decode[struct {
		Items []networkResponse `json:"items"`
	}](t, rec)

	byID := make(map[string]networkResponse, len(body.Items))
	for _, item := range body.Items {
		byID[item.NetworkID] = item
	}

	supported := byID["net-ok"]
	if !supported.RemovalEligible {
		t.Errorf("an overlay network must be removal-eligible, got %+v", supported)
	}

	if supported.RemovalBlockedReason != nil {
		t.Errorf("an eligible resource carries no blocked reason, got %q",
			*supported.RemovalBlockedReason)
	}

	plugin := byID["net-plugin"]
	if plugin.RemovalEligible {
		t.Error("an unrecognized plugin driver must not be removal-eligible")
	}

	if plugin.RemovalBlockedReason == nil || *plugin.RemovalBlockedReason == "" {
		t.Error("a blocked resource must explain why")
	}

	// A local bridge by driver and scope, and still Swarm's: the gateway_* endpoints on it are no
	// container's, so nothing else would stop it reading as unused and removable.
	gwbridge := byID["net-gwbridge"]
	if gwbridge.RemovalEligible {
		t.Error("docker_gwbridge must not be removal-eligible")
	}

	if gwbridge.RemovalBlockedReason == nil ||
		!strings.Contains(*gwbridge.RemovalBlockedReason, "Swarm gateway bridge") {
		t.Errorf("docker_gwbridge must say it is Swarm's, got %v", gwbridge.RemovalBlockedReason)
	}

	for id, item := range byID {
		// No live agent session in this fixture, so coverage fails and the honest answer is
		// unknown — never safe.
		if item.SafeToRemove != "unknown" {
			t.Errorf("%s safeToRemove: got %q, want unknown", id, item.SafeToRemove)
		}

		if item.UnknownReason == nil || *item.UnknownReason == "" {
			t.Errorf("%s: unknown must carry a reason", id)
		}

		// Never null: an empty list is a real answer a client acts on, while null would read as
		// "no information".
		if item.UsedBy == nil {
			t.Errorf("%s: usedBy must serialize as [] rather than null", id)
		}
	}
}
