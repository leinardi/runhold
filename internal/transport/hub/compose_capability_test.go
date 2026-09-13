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

package hub_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/coder/websocket/wsjson"

	"github.com/leinardi/runhold/internal/composecap"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// capabilityReport is one agent's Compose capability, as an agent would send it.
func capabilityReport(hosts ...string) *wire.ComposeCapability {
	return &wire.ComposeCapability{
		Version:    wire.ComposeCapabilityVersion,
		CLIVersion: "2.40.0",
		Projects: []wire.ComposeProjectCapability{
			{ProjectName: "media", RefreshEligible: true},
		},
		CapabilityComplete:  true,
		CredentialHosts:     hosts,
		CredentialsComplete: true,
	}
}

func TestHeartbeat_PersistsComposeCapabilityAgainstItsSession(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialAgent(ctx, t, srv.URL, agentID)
	defer conn.CloseNow()

	sendEnvelope(ctx, t, conn, wire.TypeHello, wire.HelloPayload{
		DockerAvailable: true,
		EngineVersion:   "27.0.0",
		Hostname:        "hub-test-host",
		ProtocolVersion: wire.ProtocolVersion,
	})

	sendEnvelope(ctx, t, conn, wire.TypeHeartbeat, wire.HeartbeatPayload{
		DockerAvailable: true,
		Report: wire.AgentReport{
			Version: wire.AgentReportVersion,
			// Two spellings of the same registry, which must land as one normalized host.
			Compose: capabilityReport("GHCR.io", "https://ghcr.io"),
		},
	})

	agent := readAgent(ctx, t, queries, agentID)

	// What the agent said about itself, which is what tells "will never report" from "has not
	// reported yet" apart.
	if agent.ProtocolVersion != wire.ProtocolVersion {
		t.Errorf("protocol version = %d, want %d", agent.ProtocolVersion, wire.ProtocolVersion)
	}

	if agent.ComposeCLIVersion.String != "2.40.0" {
		t.Errorf("cli version = %q, want 2.40.0", agent.ComposeCLIVersion.String)
	}

	if !agent.ComposeCapability.Valid {
		t.Fatal("the capability report was not persisted")
	}

	// Stamped with the session, so a reader can prove the report belongs to the connection it is
	// about to act on rather than trusting that the connect-time clear ran.
	if agent.ComposeCapabilitySession.String == "" {
		t.Error("the persisted report names no session")
	}

	var stored composecap.Capability

	err := json.Unmarshal([]byte(agent.ComposeCapability.String), &stored)
	if err != nil {
		t.Fatalf("decode stored capability: %v", err)
	}

	if len(stored.Projects) != 1 || !stored.Projects[0].RefreshEligible {
		t.Errorf("stored projects = %+v, want media reported eligible", stored.Projects)
	}

	// Stored sanitized, not verbatim: everything in the report is operator-controlled input from a
	// separate program, and the host set is compared against a workload's own registry.
	if len(stored.CredentialHosts) != 1 || stored.CredentialHosts[0] != "ghcr.io" {
		t.Errorf("stored hosts = %v, want the two spellings normalized into one",
			stored.CredentialHosts)
	}
}

func TestHeartbeat_WithoutACapabilityReportPersistsNothing(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialAgent(ctx, t, srv.URL, agentID)
	defer conn.CloseNow()

	sendEnvelope(ctx, t, conn, wire.TypeHeartbeat, wire.HeartbeatPayload{
		DockerAvailable: true,
		Report:          wire.AgentReport{Version: wire.AgentReportVersion},
	})

	// An absent report is not an absence of capability. Persisting "none" here would turn "has not
	// reported yet" — transient — into an answer the console would act on.
	agent := readAgent(ctx, t, queries, agentID)
	if agent.ComposeCapability.Valid {
		t.Errorf("a heartbeat with no report persisted %q", agent.ComposeCapability.String)
	}
}

func TestHeartbeat_RejectsACapabilityVersionThisBuildCannotRead(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialAgent(ctx, t, srv.URL, agentID)
	defer conn.CloseNow()

	future := capabilityReport()
	future.Version = wire.ComposeCapabilityVersion + 1

	sendEnvelope(ctx, t, conn, wire.TypeHeartbeat, wire.HeartbeatPayload{
		DockerAvailable: true,
		Report:          wire.AgentReport{Version: wire.AgentReportVersion, Compose: future},
	})

	// A newer agent may mean something different by the same field. Storing it anyway is how that
	// difference goes unnoticed; leaving it unstored reads as not-yet-reported, which offers nothing.
	agent := readAgent(ctx, t, queries, agentID)
	if agent.ComposeCapability.Valid {
		t.Errorf("a report from a future schema was stored as %q", agent.ComposeCapability.String)
	}
}

func TestConnect_InvalidatesThePreviousSessionsCapability(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	first := dialAgent(ctx, t, srv.URL, agentID)

	sendEnvelope(ctx, t, first, wire.TypeHeartbeat, wire.HeartbeatPayload{
		DockerAvailable: true,
		Report: wire.AgentReport{
			Version: wire.AgentReportVersion,
			Compose: capabilityReport(),
		},
	})

	if agent := readAgent(ctx, t, queries, agentID); !agent.ComposeCapability.Valid {
		t.Fatal("the first session's report was not persisted, so there is nothing to invalidate")
	}

	first.CloseNow()

	// The agent reconnects and has not reported yet. Heartbeats are periodic, so without the
	// connect-time clear the console would keep offering a refresh based on the previous
	// connection's facts — on an agent that may have restarted precisely because its Compose
	// tooling changed.
	second := dialAgent(ctx, t, srv.URL, agentID)
	defer second.CloseNow()

	agent := readAgent(ctx, t, queries, agentID)
	if agent.ComposeCapability.Valid {
		t.Errorf("a reconnect left the previous session's capability in place: %q",
			agent.ComposeCapability.String)
	}

	if agent.ComposeCapabilitySession.Valid || agent.ComposeCLIVersion.Valid {
		t.Error("a reconnect left the previous session's capability metadata in place")
	}
}

func TestDisconnect_InvalidatesTheCapabilityItsSessionReported(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialAgent(ctx, t, srv.URL, agentID)

	sendEnvelope(ctx, t, conn, wire.TypeHeartbeat, wire.HeartbeatPayload{
		DockerAvailable: true,
		Report: wire.AgentReport{
			Version: wire.AgentReportVersion,
			Compose: capabilityReport(),
		},
	})

	if agent := readAgent(ctx, t, queries, agentID); !agent.ComposeCapability.Valid {
		t.Fatal("the report was not persisted, so there is nothing to invalidate")
	}

	conn.Close(websocket.StatusNormalClosure, "test done")

	// Clearing only on connect would leave a disconnected agent carrying a report stamped with a
	// dead session for as long as it stayed away — forever, if it never came back — and a reader
	// that only checked for a non-NULL report would offer a refresh on an agent that is not there.
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if !readAgent(ctx, t, queries, agentID).ComposeCapability.Valid {
			return
		}

		time.Sleep(20 * time.Millisecond)
	}

	t.Errorf("a disconnect left the session's capability in place: %q",
		readAgent(ctx, t, queries, agentID).ComposeCapability.String)
}

func dialAgent(ctx context.Context, t *testing.T, serverURL, agentID string) *websocket.Conn {
	t.Helper()

	conn, resp, err := websocket.Dial(ctx, "ws"+serverURL[4:]+"/connect", &websocket.DialOptions{
		HTTPHeader: http.Header{
			"Authorization": []string{"Bearer " + agentID + ":rawtoken"},
		},
	})
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}

	if err != nil {
		t.Fatalf("dial: %v", err)
	}

	// The hub registers the session on its own goroutine; nothing it persists is observable until
	// it has.
	time.Sleep(50 * time.Millisecond)

	return conn
}

func sendEnvelope(ctx context.Context, t *testing.T, conn *websocket.Conn,
	kind wire.MessageType, payload any,
) {
	t.Helper()

	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal %s: %v", kind, err)
	}

	err = wsjson.Write(ctx, conn, wire.Envelope{
		Type:    kind,
		ID:      string(kind) + "-test",
		TS:      time.Now().UTC(),
		Payload: raw,
	})
	if err != nil {
		t.Fatalf("write %s: %v", kind, err)
	}

	time.Sleep(50 * time.Millisecond)
}

func readAgent(ctx context.Context, t *testing.T, queries *db.Queries, agentID string) db.Agent {
	t.Helper()

	agent, err := queries.GetAgentByID(ctx, agentID)
	if err != nil {
		t.Fatalf("get agent: %v", err)
	}

	return *agent
}
