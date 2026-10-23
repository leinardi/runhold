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

package consumers_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/consumers/consumerstest"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/db/dbtest"
	"github.com/leinardi/runhold/internal/transport/wire"
)

const (
	testStaleAfter   = 15 * time.Minute
	testReclaimAfter = 30 * 24 * time.Hour

	agentA = "agent-a"
	agentB = "agent-b"
	sessA  = "sess-a"
	sessB  = "sess-b"
)

// world builds a small deployment fixture and hands back the pieces a test needs to vary.
type world struct {
	t        *testing.T
	ctx      context.Context //nolint:containedctx // fixture convenience; scoped to one test
	queries  *db.Queries
	sessions *consumerstest.FakeSessions
	now      time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()

	sqlDB := dbtest.Open(t)

	ctx := context.Background()

	return &world{
		t:        t,
		ctx:      ctx,
		queries:  db.New(sqlDB),
		sessions: &consumerstest.FakeSessions{Current: map[string]string{}},
		now:      time.Date(2026, 6, 1, 12, 0, 0, 0, time.UTC),
	}
}

func (w *world) projector() *consumers.Projector {
	prj := consumers.New(w.queries, w.sessions, testStaleAfter, testReclaimAfter)
	prj.SetNowForTest(func() time.Time { return w.now })

	return prj
}

func (w *world) project() *consumers.Projection {
	w.t.Helper()

	projection, err := w.projector().Project(w.ctx)
	if err != nil {
		w.t.Fatalf("project: %v", err)
	}

	return projection
}

// addAgent enrolls an agent, sets its status, and registers a live session for it.
func (w *world) addAgent(agentID, status, sessionID string) {
	w.t.Helper()

	// Pre-computed bcrypt hash at MinCost — not a real credential.
	const tokenHash = "$2a$04$QXUmndpEvb66N5iMyaLwveLDXo0FBbJGwkxyT9xZONtDfvxOZnNM."

	err := w.queries.InsertAgent(w.ctx, &db.InsertAgentParams{
		AgentID:       agentID,
		TokenHash:     tokenHash,
		Hostname:      agentID + "-host",
		OS:            "linux",
		Arch:          "amd64",
		EngineVersion: "27.0.0",
		SwarmRole:     "manager",
		EnrolledAt:    w.now,
	})
	if err != nil {
		w.t.Fatalf("insert agent %q: %v", agentID, err)
	}

	err = w.queries.UpdateAgentStatus(w.ctx, db.UpdateAgentStatusParams{
		AgentID: agentID, Status: status,
	})
	if err != nil {
		w.t.Fatalf("set agent %q status: %v", agentID, err)
	}

	if sessionID != "" {
		w.sessions.Current[agentID] = sessionID
	}
}

// cover records a fresh, complete coverage row for every named kind.
func (w *world) cover(
	agentID, sessionID string,
	kinds ...wire.InventoryKind,
) {
	w.t.Helper()

	for _, kind := range kinds {
		err := w.queries.UpsertInventoryCoverage(w.ctx, &db.UpsertInventoryCoverageParams{
			AgentID:     agentID,
			Kind:        string(kind),
			SessionID:   sessionID,
			Generation:  1,
			Complete:    true,
			CollectedAt: w.now.Format(time.RFC3339),
		})
		if err != nil {
			w.t.Fatalf("cover %s/%s: %v", agentID, kind, err)
		}
	}
}

// coverStale records a coverage row whose collected_at is older than the freshness window.
func (w *world) coverStale(agentID, sessionID string, kind wire.InventoryKind) {
	w.t.Helper()

	err := w.queries.UpsertInventoryCoverage(w.ctx, &db.UpsertInventoryCoverageParams{
		AgentID:     agentID,
		Kind:        string(kind),
		SessionID:   sessionID,
		Generation:  1,
		Complete:    true,
		CollectedAt: w.now.Add(-2 * testStaleAfter).Format(time.RFC3339),
	})
	if err != nil {
		w.t.Fatalf("cover stale %s/%s: %v", agentID, kind, err)
	}
}

// coverIncomplete records a coverage row the agent itself marked incomplete.
func (w *world) coverIncomplete(agentID, sessionID string, kind wire.InventoryKind) {
	w.t.Helper()

	err := w.queries.UpsertInventoryCoverage(w.ctx, &db.UpsertInventoryCoverageParams{
		AgentID:     agentID,
		Kind:        string(kind),
		SessionID:   sessionID,
		Generation:  1,
		Complete:    false,
		CollectedAt: w.now.Format(time.RFC3339),
	})
	if err != nil {
		w.t.Fatalf("cover incomplete %s/%s: %v", agentID, kind, err)
	}
}

//nolint:unparam // fixture kept general: network ownership is per agent
func (w *world) addNetwork(networkID, name, agentID string) {
	w.t.Helper()

	w.addScopedNetwork(networkID, name, agentID, "swarm")
}

func (w *world) addScopedNetwork(networkID, name, agentID, scope string) {
	w.t.Helper()

	driver := "overlay"
	if scope == "local" {
		driver = "bridge"
	}

	err := w.queries.UpsertNetwork(w.ctx, &db.UpsertNetworkParams{
		NetworkID:   networkID,
		AgentID:     sql.NullString{String: agentID, Valid: agentID != ""},
		Name:        name,
		Driver:      driver,
		Scope:       scope,
		CollectedAt: w.now.Format(time.RFC3339),
	})
	if err != nil {
		w.t.Fatalf("upsert network %q: %v", networkID, err)
	}
}

func (w *world) addVolume(
	name, agentID string,
	firstSeen, lastUsed time.Time,
	lbls map[string]string,
) {
	w.t.Helper()

	var labelsJSON sql.NullString

	if lbls != nil {
		raw, err := json.Marshal(lbls)
		if err != nil {
			w.t.Fatalf("marshal labels: %v", err)
		}

		labelsJSON = sql.NullString{String: string(raw), Valid: true}
	}

	err := w.queries.UpsertVolume(w.ctx, &db.UpsertVolumeParams{
		VolumeName:  name,
		AgentID:     sql.NullString{String: agentID, Valid: true},
		Driver:      "local",
		Scope:       "local",
		Labels:      labelsJSON,
		CollectedAt: w.now.Format(time.RFC3339),
		FirstSeenAt: sql.NullString{
			String: firstSeen.Format(time.RFC3339),
			Valid:  !firstSeen.IsZero(),
		},
	})
	if err != nil {
		w.t.Fatalf("upsert volume %q: %v", name, err)
	}

	if !lastUsed.IsZero() {
		err = w.queries.MarkVolumeUsed(w.ctx, name, agentID, lastUsed.Format(time.RFC3339))
		if err != nil {
			w.t.Fatalf("mark volume %q used: %v", name, err)
		}
	}
}

// scaleToZero drives the service's replica counts to zero, making the fixture literally the case
// the declared-evidence half exists for: no task is running, and the service still owns what it
// declares — removing it would break the service the moment it scales back up.
func (w *world) scaleToZero(serviceID string) {
	w.t.Helper()

	svc, err := w.queries.GetServiceByID(w.ctx, serviceID)
	if err != nil {
		w.t.Fatalf("get service %q: %v", serviceID, err)
	}

	err = w.queries.UpsertService(w.ctx, &db.UpsertServiceParams{
		ServiceID:       svc.ServiceID,
		Name:            svc.Name,
		Mode:            svc.Mode,
		ImageRef:        svc.ImageRef,
		ReplicasDesired: sql.NullInt64{Int64: 0, Valid: true},
		ReplicasRunning: sql.NullInt64{Int64: 0, Valid: true},
		CollectedAt:     svc.CollectedAt,
		NetworkRefsJSON: svc.NetworkRefsJSON,
		ConfigRefsJSON:  svc.ConfigRefsJSON,
		SecretRefsJSON:  svc.SecretRefsJSON,
	})
	if err != nil {
		w.t.Fatalf("scale %q to zero: %v", serviceID, err)
	}
}

func (w *world) addConfig(configID, name string) {
	w.t.Helper()

	err := w.queries.UpsertConfig(w.ctx, &db.UpsertConfigParams{
		ConfigID:    configID,
		Name:        name,
		CollectedAt: w.now.Format(time.RFC3339),
	})
	if err != nil {
		w.t.Fatalf("upsert config %q: %v", configID, err)
	}
}

func (w *world) addSecret(secretID, name string) {
	w.t.Helper()

	err := w.queries.UpsertSecret(w.ctx, &db.UpsertSecretParams{
		SecretID:    secretID,
		Name:        name,
		CollectedAt: w.now.Format(time.RFC3339),
	})
	if err != nil {
		w.t.Fatalf("upsert secret %q: %v", secretID, err)
	}
}

func mustJSON(t *testing.T, v any) sql.NullString {
	t.Helper()

	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	return sql.NullString{String: string(raw), Valid: true}
}

//nolint:unparam // fixture kept general: a container belongs to exactly one agent
func (w *world) addContainer(
	containerID, name, agentID string,
	nets []wire.ObjectRef,
	mounts []wire.MountRef,
) {
	w.t.Helper()

	err := w.queries.UpsertContainer(w.ctx, &db.UpsertContainerParams{
		ContainerID:  containerID,
		AgentID:      sql.NullString{String: agentID, Valid: true},
		Name:         name,
		ImageRef:     "nginx:1.27",
		Status:       "running",
		CollectedAt:  w.now.Format(time.RFC3339),
		NetworksJSON: mustJSON(w.t, nets),
		MountsJSON:   mustJSON(w.t, mounts),
	})
	if err != nil {
		w.t.Fatalf("upsert container %q: %v", containerID, err)
	}
}

// addComposeContainer adds a running container of a Compose project on agentA.
func (w *world) addComposeContainer(
	containerID, project string,
	nets []wire.ObjectRef,
	mounts []wire.MountRef,
) {
	w.t.Helper()

	err := w.queries.UpsertContainer(w.ctx, &db.UpsertContainerParams{
		ContainerID:    containerID,
		AgentID:        sql.NullString{String: agentA, Valid: true},
		Name:           containerID,
		ImageRef:       "nginx:1.27",
		Status:         "running",
		CollectedAt:    w.now.Format(time.RFC3339),
		NetworksJSON:   mustJSON(w.t, nets),
		MountsJSON:     mustJSON(w.t, mounts),
		ComposeProject: sql.NullString{String: project, Valid: true},
		ComposeService: sql.NullString{String: "web", Valid: true},
	})
	if err != nil {
		w.t.Fatalf("upsert compose container %q: %v", containerID, err)
	}
}

// addTaskContainer adds a Swarm task's container: one carrying its service's ID.
func (w *world) addTaskContainer(containerID, serviceID string, nets []wire.ObjectRef) {
	w.t.Helper()

	err := w.queries.UpsertContainer(w.ctx, &db.UpsertContainerParams{
		ContainerID:    containerID,
		AgentID:        sql.NullString{String: agentA, Valid: true},
		Name:           containerID,
		ImageRef:       "nginx:1.27",
		Status:         "running",
		CollectedAt:    w.now.Format(time.RFC3339),
		NetworksJSON:   mustJSON(w.t, nets),
		MountsJSON:     mustJSON(w.t, []wire.MountRef{}),
		SwarmServiceID: sql.NullString{String: serviceID, Valid: true},
	})
	if err != nil {
		w.t.Fatalf("upsert task container %q: %v", containerID, err)
	}
}

func (w *world) tombstoneService(serviceID string) {
	w.t.Helper()

	err := w.queries.UpsertResourceTombstone(w.ctx, &db.UpsertResourceTombstoneParams{
		Kind:        "service",
		ResourceID:  serviceID,
		Version:     1,
		CollectedAt: w.now.Format(time.RFC3339),
	})
	if err != nil {
		w.t.Fatalf("tombstone service %q: %v", serviceID, err)
	}
}

func (w *world) addService(serviceID, name string, netRefs, cfgRefs, secRefs []wire.ObjectRef) {
	w.t.Helper()

	err := w.queries.UpsertService(w.ctx, &db.UpsertServiceParams{
		ServiceID:       serviceID,
		Name:            name,
		Mode:            "replicated",
		ImageRef:        "nginx:1.27",
		CollectedAt:     w.now.Format(time.RFC3339),
		NetworkRefsJSON: mustJSON(w.t, netRefs),
		ConfigRefsJSON:  mustJSON(w.t, cfgRefs),
		SecretRefsJSON:  mustJSON(w.t, secRefs),
	})
	if err != nil {
		w.t.Fatalf("upsert service %q: %v", serviceID, err)
	}
}

// fullyCoveredSingleHost is the common baseline: one online non-Swarm agent with fresh, complete
// coverage of every kind it reports.
func fullyCoveredSingleHost(t *testing.T) *world {
	t.Helper()

	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.cover(agentA, sessA,
		wire.KindContainer, wire.KindNetwork, wire.KindVolume,
		wire.KindService, wire.KindConfig, wire.KindSecret)
	// A v0.6 agent that has reached Docker reports definitively whether it is in a Swarm. Without
	// that report the projection cannot tell "not in a Swarm" from "has not said yet", and
	// correctly refuses to grant vacuous leader coverage.
	w.bindNonSwarm(agentA)

	return w
}

func (w *world) bind(agentID, nodeID string) {
	w.t.Helper()

	w.applyBinding(agentID, db.AgentNodeBindingStateSwarmNode, nodeID, w.sessions.Current[agentID])
}

// bindNonSwarm records the definitive "this host is not in a Swarm" report a v0.6 agent sends once
// it has reached Docker. Nothing else can establish Swarm absence — silence never does.
//
//nolint:unparam // fixture kept general on purpose: a binding is per agent
func (w *world) bindNonSwarm(agentID string) {
	w.t.Helper()

	w.applyBinding(agentID, db.AgentNodeBindingStateNonSwarm, "", w.sessions.Current[agentID])
}

func (w *world) applyBinding(agentID, state, nodeID, sessionID string) {
	w.t.Helper()

	_, err := w.queries.ApplyAgentNodeBinding(w.ctx, &db.ApplyAgentNodeBindingParams{
		AgentID:    agentID,
		State:      state,
		NodeID:     nodeID,
		SessionID:  sessionID,
		ObservedAt: w.now.Format(time.RFC3339),
	})
	if err != nil {
		w.t.Fatalf("bind %q (%s): %v", agentID, state, err)
	}
}

// publishesDeclarations records the protocol version an agent advertises, which is what tells
// "never had anything to say" from "had something to say and we do not have it".
func (w *world) publishesDeclarations(agentID string) {
	w.t.Helper()

	err := w.queries.SetAgentProtocolVersion(
		w.ctx, agentID, wire.ProtocolVersionComposeDeclarations)
	if err != nil {
		w.t.Fatalf("set protocol version for %q: %v", agentID, err)
	}
}

func (w *world) addLabeledNetwork(
	networkID, name, agentID, scope string,
	lbls map[string]string,
) {
	w.t.Helper()

	var labelsJSON sql.NullString

	if lbls != nil {
		raw, err := json.Marshal(lbls)
		if err != nil {
			w.t.Fatalf("marshal labels: %v", err)
		}

		labelsJSON = sql.NullString{String: string(raw), Valid: true}
	}

	err := w.queries.UpsertNetwork(w.ctx, &db.UpsertNetworkParams{
		NetworkID:   networkID,
		AgentID:     sql.NullString{String: agentID, Valid: agentID != ""},
		Name:        name,
		Driver:      "bridge",
		Scope:       scope,
		Labels:      labelsJSON,
		CollectedAt: w.now.Format(time.RFC3339),
	})
	if err != nil {
		w.t.Fatalf("upsert network %q: %v", networkID, err)
	}
}

//nolint:unparam // fixture kept general on purpose: a volume belongs to one agent
func (w *world) addLabeledVolume(name, agentID string, lbls map[string]string) {
	w.t.Helper()

	w.addVolume(name, agentID, w.now.Add(-testReclaimAfter*2), time.Time{}, lbls)
}

//nolint:unparam // fixture kept general on purpose: a generation counts within one session
func (w *world) declareCompose(
	agentID, sessionID string,
	generation int64,
	complete bool,
	projects ...db.ComposeProjectDeclaration,
) {
	w.t.Helper()

	w.declareComposeAt(agentID, sessionID, generation, complete, w.now, projects...)
}

func (w *world) declareComposeAt(
	agentID, sessionID string,
	generation int64,
	complete bool,
	collectedAt time.Time,
	projects ...db.ComposeProjectDeclaration,
) {
	w.t.Helper()

	reason := ""
	if !complete {
		reason = "one project could not be enumerated"
	}

	applied, err := w.queries.ApplyComposeDeclarations(w.ctx, &db.ComposeDeclarationSnapshot{
		AgentID:          agentID,
		SessionID:        sessionID,
		Generation:       generation,
		Complete:         complete,
		IncompleteReason: reason,
		CollectedAt:      collectedAt.Format(time.RFC3339),
		Projects:         projects,
	}, w.now.Format(time.RFC3339))
	if err != nil {
		w.t.Fatalf("apply declarations for %q: %v", agentID, err)
	}

	if !applied {
		w.t.Fatalf("declarations for %q were not applied", agentID)
	}
}
