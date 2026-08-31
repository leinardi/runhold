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
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/consumers"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/labels"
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

// fakeSessions stands in for the hub's live state — the two facts the coverage algorithm cannot
// read from the database (see consumers.SessionSource).
type fakeSessions struct {
	current   map[string]string
	authority string
}

func (f *fakeSessions) CurrentSessionID(agentID string) (string, bool) {
	sessionID, ok := f.current[agentID]

	return sessionID, ok
}

func (f *fakeSessions) ClusterAuthorityAgentID() (string, bool) {
	return f.authority, f.authority != ""
}

// world builds a small deployment fixture and hands back the pieces a test needs to vary.
type world struct {
	t        *testing.T
	ctx      context.Context //nolint:containedctx // fixture convenience; scoped to one test
	queries  *db.Queries
	sessions *fakeSessions
	now      time.Time
}

func newWorld(t *testing.T) *world {
	t.Helper()

	sqlDB, err := db.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open db: %v", err)
	}

	t.Cleanup(func() { sqlDB.Close() })

	ctx := context.Background()

	err = db.Migrate(ctx, sqlDB)
	if err != nil {
		t.Fatalf("migrate: %v", err)
	}

	return &world{
		t:        t,
		ctx:      ctx,
		queries:  db.New(sqlDB),
		sessions: &fakeSessions{current: map[string]string{}},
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
		w.sessions.current[agentID] = sessionID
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

func TestProject_UnusedResourceIsSafeWhenCovered(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-idle", "idle", agentA)

	got := w.project().Networks["net-idle"]

	if got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("safeToRemove: got %q (%s), want %q",
			got.SafeToRemove, got.UnknownReason, consumers.SafetySafe)
	}

	if len(got.UsedBy) != 0 {
		t.Errorf("usedBy: got %+v, want empty", got.UsedBy)
	}
}

func TestProject_ContainerAttachmentMakesNetworkInUse(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-used", "frontend", agentA)
	w.addContainer("ctr-1", "web", agentA,
		[]wire.ObjectRef{{ID: "net-used", Name: "frontend"}}, nil)

	got := w.project().Networks["net-used"]

	if got.SafeToRemove != consumers.SafetyInUse {
		t.Fatalf("safeToRemove: got %q, want %q", got.SafeToRemove, consumers.SafetyInUse)
	}

	if len(got.UsedBy) != 1 ||
		got.UsedBy[0].Type != consumers.ConsumerContainer ||
		got.UsedBy[0].ID != "ctr-1" {
		t.Errorf("usedBy: got %+v", got.UsedBy)
	}
}

// TestProject_StoppedContainerStillConsumes: a container's mere existence is the evidence, not its
// status. A stopped container still holds its attachment and would break if the network vanished.
func TestProject_StoppedContainerStillConsumes(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-stopped", "frontend", agentA)
	w.addContainer("ctr-stopped", "web", agentA,
		[]wire.ObjectRef{{ID: "net-stopped"}}, nil)

	err := w.queries.UpsertContainer(w.ctx, &db.UpsertContainerParams{
		ContainerID:  "ctr-stopped",
		AgentID:      sql.NullString{String: agentA, Valid: true},
		Name:         "web",
		ImageRef:     "nginx:1.27",
		Status:       "exited",
		CollectedAt:  w.now.Format(time.RFC3339),
		NetworksJSON: mustJSON(t, []wire.ObjectRef{{ID: "net-stopped"}}),
		MountsJSON:   mustJSON(t, []wire.MountRef{}),
	})
	if err != nil {
		t.Fatalf("upsert stopped container: %v", err)
	}

	if got := w.project().Networks["net-stopped"]; got.SafeToRemove != consumers.SafetyInUse {
		t.Errorf("a stopped container still consumes: got %q", got.SafeToRemove)
	}
}

// TestProject_ScaledToZeroServiceStillHoldsConfigAndSecret is the case the whole declared-evidence
// half exists for: a service with no running task still owns its configs and secrets, and removing
// them would break it the moment it scales up.
func TestProject_ScaledToZeroServiceStillHoldsConfigAndSecret(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.sessions.authority = agentA
	w.addConfig("cfg-1", "nginx-conf")
	w.addSecret("sec-1", "db-password")
	w.addService("svc-zero", "zero", nil,
		[]wire.ObjectRef{{ID: "cfg-1", Name: "nginx-conf"}},
		[]wire.ObjectRef{{ID: "sec-1", Name: "db-password"}})
	w.scaleToZero("svc-zero")

	projection := w.project()

	if got := projection.Configs["cfg-1"]; got.SafeToRemove != consumers.SafetyInUse {
		t.Errorf("config: got %q (%s), want in-use", got.SafeToRemove, got.UnknownReason)
	}

	if got := projection.Secrets["sec-1"]; got.SafeToRemove != consumers.SafetyInUse {
		t.Errorf("secret: got %q (%s), want in-use", got.SafeToRemove, got.UnknownReason)
	}
}

// TestProject_TombstonedServiceDoesNotSustainInUse: a resource is not in use by a service the
// controller has authoritatively concluded no longer exists.
func TestProject_TombstonedServiceDoesNotSustainInUse(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.sessions.authority = agentA
	w.addConfig("cfg-ghost", "ghost-conf")
	w.addService("svc-ghost", "ghost", nil,
		[]wire.ObjectRef{{ID: "cfg-ghost"}}, nil)

	err := w.queries.UpsertResourceTombstone(w.ctx, &db.UpsertResourceTombstoneParams{
		Kind:        "service",
		ResourceID:  "svc-ghost",
		Version:     1,
		CollectedAt: w.now.Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("tombstone service: %v", err)
	}

	got := w.project().Configs["cfg-ghost"]

	if got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("a tombstoned service must not sustain in-use: got %q (%+v)",
			got.SafeToRemove, got.UsedBy)
	}
}

func TestProject_OfflineAgentYieldsUnknown(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-offline", "idle", agentA)

	err := w.queries.UpdateAgentStatus(w.ctx, db.UpdateAgentStatusParams{
		AgentID: agentA, Status: "offline",
	})
	if err != nil {
		t.Fatalf("set offline: %v", err)
	}

	if got := w.project().Networks["net-offline"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("offline agent: got %q, want unknown", got.SafeToRemove)
	}
}

// TestProject_DegradedAgentYieldsUnknown: degraded is reachable over the transport but cannot reach
// Docker, so its inventory is stale by definition and cannot satisfy coverage.
func TestProject_DegradedAgentYieldsUnknown(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-degraded", "idle", agentA)

	err := w.queries.UpdateAgentStatus(w.ctx, db.UpdateAgentStatusParams{
		AgentID: agentA, Status: "degraded",
	})
	if err != nil {
		t.Fatalf("set degraded: %v", err)
	}

	if got := w.project().Networks["net-degraded"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("degraded agent: got %q, want unknown", got.SafeToRemove)
	}
}

// TestProject_ReconnectInvalidatesCoverage: a coverage row from a superseded connection is never
// current, however recent its collected_at.
func TestProject_ReconnectInvalidatesCoverage(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-reconnect", "idle", agentA)

	// The agent reconnected: the hub minted a new session, and the stored rows name the old one.
	w.sessions.current[agentA] = sessB

	if got := w.project().Networks["net-reconnect"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("after reconnect: got %q, want unknown", got.SafeToRemove)
	}
}

// TestProject_NoLiveSessionYieldsUnknown: no session at all fails the same clause a superseded one
// does, which is the fail-closed direction.
func TestProject_NoLiveSessionYieldsUnknown(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-nosession", "idle", agentA)
	delete(w.sessions.current, agentA)

	if got := w.project().Networks["net-nosession"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("no live session: got %q, want unknown", got.SafeToRemove)
	}
}

func TestProject_StaleCoverageYieldsUnknown(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.cover(agentA, sessA, wire.KindNetwork, wire.KindVolume)
	w.coverStale(agentA, sessA, wire.KindContainer)
	w.addNetwork("net-stale", "idle", agentA)

	if got := w.project().Networks["net-stale"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("stale container coverage: got %q, want unknown", got.SafeToRemove)
	}
}

func TestProject_IncompleteCoverageYieldsUnknown(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.cover(agentA, sessA, wire.KindNetwork, wire.KindVolume)
	w.coverIncomplete(agentA, sessA, wire.KindContainer)
	w.addNetwork("net-incomplete", "idle", agentA)

	if got := w.project().Networks["net-incomplete"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("incomplete container coverage: got %q, want unknown", got.SafeToRemove)
	}
}

// TestProject_FailedCoverageFlipsInUseToUnknown is the milestone's own acceptance case: a container
// attached to a network makes it in-use, and stopping that container's agent flips it to unknown.
// Coverage gates the verdict outright — a retained attachment row under failed coverage is "this
// was attached when we last heard", not "this is attached".
func TestProject_FailedCoverageFlipsInUseToUnknown(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-flip", "frontend", agentA)
	w.addVolume("vol-flip", agentA, w.now.Add(-time.Hour), time.Time{}, nil)
	w.addContainer("ctr-flip", "web", agentA,
		[]wire.ObjectRef{{ID: "net-flip"}},
		[]wire.MountRef{{Type: "volume", Name: "vol-flip"}})

	volKey := consumers.VolumeKey{VolumeName: "vol-flip", AgentID: agentA}
	before := w.project()

	if got := before.Networks["net-flip"]; got.SafeToRemove != consumers.SafetyInUse {
		t.Fatalf("network before stop: got %q, want in-use", got.SafeToRemove)
	}

	if got := before.Volumes[volKey]; got.SafeToRemove != consumers.SafetyInUse {
		t.Fatalf("volume before stop: got %q, want in-use", got.SafeToRemove)
	}

	// The agent stops: its session is gone and the hub marked it offline.
	delete(w.sessions.current, agentA)

	err := w.queries.UpdateAgentStatus(w.ctx, db.UpdateAgentStatusParams{
		AgentID: agentA, Status: "offline",
	})
	if err != nil {
		t.Fatalf("set offline: %v", err)
	}

	after := w.project()

	gotNet := after.Networks["net-flip"]
	if gotNet.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("network after stop: got %q, want unknown", gotNet.SafeToRemove)
	}

	// The stale list is still shown alongside the explicit unknown — it is the operator's best
	// available context; it just does not decide the verdict.
	if len(gotNet.UsedBy) != 1 {
		t.Errorf("usedBy should still be reported for context, got %+v", gotNet.UsedBy)
	}

	if gotNet.UnknownReason == "" {
		t.Error("unknown must carry a reason")
	}

	if got := after.Volumes[volKey]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("volume after stop: got %q, want unknown", got.SafeToRemove)
	}
}

// TestProject_LocalNetworkUsesOwningAgentEvidence: a local network exists on one engine, so only
// that engine's containers can attach to it and no Swarm service declares it. An unrelated node
// going offline is not evidence about it.
func TestProject_LocalNetworkUsesOwningAgentEvidence(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.addAgent(agentB, "offline", "")
	w.cover(agentA, sessA, wire.KindContainer, wire.KindNetwork, wire.KindVolume)
	w.addScopedNetwork("net-local-a", "bridge", agentA, "local")
	w.addScopedNetwork("net-local-b", "bridge", agentB, "local")

	projection := w.project()

	gotA := projection.Networks["net-local-a"]
	if gotA.SafeToRemove != consumers.SafetySafe {
		t.Errorf("covered owner's local network: got %q (%s), want safe",
			gotA.SafeToRemove, gotA.UnknownReason)
	}

	// And a local network whose own owner is offline is unknown, not safe — the retained row
	// proves nothing about what is attached to it now.
	gotB := projection.Networks["net-local-b"]
	if gotB.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("offline owner's local network: got %q, want unknown", gotB.SafeToRemove)
	}
}

// TestProject_MissingSecretInventoryDoesNotAffectNetworks: leader evidence is tracked per kind, so
// one missing inventory must not turn unrelated answers unknown.
func TestProject_MissingSecretInventoryDoesNotAffectNetworks(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.sessions.authority = agentA
	// Everything except the secret kind.
	w.cover(agentA, sessA,
		wire.KindContainer, wire.KindNetwork, wire.KindVolume,
		wire.KindService, wire.KindConfig)
	w.addNetwork("net-independent", "frontend", agentA)
	w.addConfig("cfg-independent", "conf")
	w.addSecret("sec-uncovered", "pass")

	projection := w.project()

	if got := projection.Networks["net-independent"]; got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("network: got %q (%s), want safe", got.SafeToRemove, got.UnknownReason)
	}

	if got := projection.Configs["cfg-independent"]; got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("config: got %q (%s), want safe", got.SafeToRemove, got.UnknownReason)
	}

	if got := projection.Secrets["sec-uncovered"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("secret: got %q, want unknown", got.SafeToRemove)
	}
}

// TestProject_MemberNodeWithNoBoundAgentIsUncovered: a Swarm member node no agent claims is a hole
// in the evidence, not a node with no containers.
func TestProject_MemberNodeWithNoBoundAgentIsUncovered(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.sessions.authority = agentA
	w.cover(agentA, sessA,
		wire.KindContainer, wire.KindNetwork, wire.KindVolume,
		wire.KindService, wire.KindConfig, wire.KindSecret)
	w.addNetwork("net-orphan-node", "idle", agentA)

	err := w.queries.UpsertNode(w.ctx, &db.UpsertNodeParams{
		NodeID:        "node-unclaimed",
		Hostname:      "node-unclaimed.local",
		Role:          "worker",
		Availability:  "active",
		Status:        "ready",
		EngineVersion: "27.0.0",
		OS:            "linux",
		Arch:          "amd64",
		CollectedAt:   w.now.Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert node: %v", err)
	}

	err = w.queries.ApplyNodeMembership(w.ctx, []string{"node-unclaimed"}, w.now)
	if err != nil {
		t.Fatalf("apply membership: %v", err)
	}

	got := w.project().Networks["net-orphan-node"]

	if got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("member node with no bound agent: got %q, want unknown", got.SafeToRemove)
	}
}

// TestProject_DepartedNodeDoesNotBlockCoverage: once the leader marks a node departed, requiring
// evidence from it would pin coverage to incomplete forever after any node removal.
func TestProject_DepartedNodeDoesNotBlockCoverage(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.addAgent(agentB, "offline", "")
	w.sessions.authority = agentA
	w.cover(agentA, sessA,
		wire.KindContainer, wire.KindNetwork, wire.KindVolume,
		wire.KindService, wire.KindConfig, wire.KindSecret)
	w.addNetwork("net-after-removal", "idle", agentA)

	for _, nodeID := range []string{"node-a", "node-gone"} {
		err := w.queries.UpsertNode(w.ctx, &db.UpsertNodeParams{
			NodeID:        nodeID,
			Hostname:      nodeID + ".local",
			Role:          "worker",
			Availability:  "active",
			Status:        "ready",
			EngineVersion: "27.0.0",
			OS:            "linux",
			Arch:          "amd64",
			CollectedAt:   w.now.Format(time.RFC3339),
		})
		if err != nil {
			t.Fatalf("upsert node %q: %v", nodeID, err)
		}
	}

	w.bind(agentA, "node-a")
	w.bind(agentB, "node-gone")

	// The leader's authoritative list now omits node-gone.
	err := w.queries.ApplyNodeMembership(w.ctx, []string{"node-a"}, w.now)
	if err != nil {
		t.Fatalf("apply membership: %v", err)
	}

	got := w.project().Networks["net-after-removal"]

	if got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("departed node must not block coverage: got %q (%s)",
			got.SafeToRemove, got.UnknownReason)
	}
}

func (w *world) bind(agentID, nodeID string) {
	w.t.Helper()

	w.applyBinding(agentID, db.AgentNodeBindingStateSwarmNode, nodeID, w.sessions.current[agentID])
}

// bindNonSwarm records the definitive "this host is not in a Swarm" report a v0.6 agent sends once
// it has reached Docker. Nothing else can establish Swarm absence — silence never does.
//
//nolint:unparam // fixture kept general on purpose: a binding is per agent
func (w *world) bindNonSwarm(agentID string) {
	w.t.Helper()

	w.applyBinding(agentID, db.AgentNodeBindingStateNonSwarm, "", w.sessions.current[agentID])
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

// TestProject_SwarmAbsentCoversLeaderEvidenceVacuously: a plain Compose host has no leader and no
// Swarm services, so requiring leader evidence would pin every one of its networks to unknown.
func TestProject_SwarmAbsentCoversLeaderEvidenceVacuously(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-compose", "idle", agentA)

	// No authority holder, and no nodes or Swarm bindings anywhere.
	w.sessions.authority = ""

	if got := w.project().Networks["net-compose"]; got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("non-Swarm host: got %q (%s), want safe", got.SafeToRemove, got.UnknownReason)
	}
}

// TestProject_SwarmPresentWithNoAuthorityYieldsUnknown is the same check's other side: once Swarm
// is positively established, missing leader evidence is a real gap.
func TestProject_SwarmPresentWithNoAuthorityYieldsUnknown(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addNetwork("net-no-leader", "idle", agentA)

	err := w.queries.UpsertNode(w.ctx, &db.UpsertNodeParams{
		NodeID:        "node-a",
		Hostname:      "node-a.local",
		Role:          "manager",
		Availability:  "active",
		Status:        "ready",
		EngineVersion: "27.0.0",
		OS:            "linux",
		Arch:          "amd64",
		CollectedAt:   w.now.Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert node: %v", err)
	}

	w.bind(agentA, "node-a")

	err = w.queries.ApplyNodeMembership(w.ctx, []string{"node-a"}, w.now)
	if err != nil {
		t.Fatalf("apply membership: %v", err)
	}

	w.sessions.authority = ""

	if got := w.project().Networks["net-no-leader"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("Swarm with no authority holder: got %q, want unknown", got.SafeToRemove)
	}
}

// TestProject_DepartedSwarmDoesNotRequireLeaderForever: node rows are retained after a node departs,
// so their existence alone must not keep demanding a cluster authority. A deployment that has left
// Swarm has no leader and can never have one again — reading history as current would pin its
// networks to unknown permanently.
func TestProject_DepartedSwarmDoesNotRequireLeaderForever(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addScopedNetwork("net-post-swarm", "bridge", agentA, "local")
	w.addNetwork("net-post-swarm-overlay", "overlay", agentA)

	err := w.queries.UpsertNode(w.ctx, &db.UpsertNodeParams{
		NodeID:        "node-departed",
		Hostname:      "node-departed.local",
		Role:          "manager",
		Availability:  "active",
		Status:        "down",
		EngineVersion: "27.0.0",
		OS:            "linux",
		Arch:          "amd64",
		CollectedAt:   w.now.Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert node: %v", err)
	}

	// The leader's last authoritative word: this node is gone, and nothing is a member now.
	err = w.queries.ApplyNodeMembership(w.ctx, nil, w.now)
	if err != nil {
		t.Fatalf("apply membership: %v", err)
	}

	// No authority holder — there is no Swarm any more.
	w.sessions.authority = ""

	projection := w.project()

	if got := projection.Networks["net-post-swarm"]; got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("local network after leaving Swarm: got %q (%s), want safe",
			got.SafeToRemove, got.UnknownReason)
	}

	got := projection.Networks["net-post-swarm-overlay"]
	if got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("retained overlay network after leaving Swarm: got %q (%s), want safe",
			got.SafeToRemove, got.UnknownReason)
	}
}

// TestProject_ConfigRowAloneEstablishesSwarm is the other side of the same check: a config object
// can only exist in a Swarm, so one existing is current evidence and leader coverage is required.
func TestProject_ConfigRowAloneEstablishesSwarm(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.cover(agentA, sessA, wire.KindContainer, wire.KindNetwork, wire.KindVolume)
	w.addConfig("cfg-swarm-proof", "conf")
	w.addNetwork("net-swarm-proof", "overlay", agentA)
	w.sessions.authority = ""

	projection := w.project()

	if got := projection.Configs["cfg-swarm-proof"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("config with no leader: got %q, want unknown", got.SafeToRemove)
	}

	if got := projection.Networks["net-swarm-proof"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("overlay network with no leader: got %q, want unknown", got.SafeToRemove)
	}
}

// TestMarkVolumeUsed_NeverMovesBackwards: a delayed or re-delivered snapshot must not age a
// recently-mounted volume past the idle threshold by rewinding its last-used stamp.
func TestMarkVolumeUsed_NeverMovesBackwards(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.addVolume("vol-monotonic", agentA, w.now.Add(-testReclaimAfter-time.Hour), w.now, nil)

	err := w.queries.MarkVolumeUsed(w.ctx, "vol-monotonic", agentA,
		w.now.Add(-2*testReclaimAfter).Format(time.RFC3339))
	if err != nil {
		t.Fatalf("mark volume used: %v", err)
	}

	vol, err := w.queries.GetVolumeByNameAndAgent(w.ctx, "vol-monotonic", agentA)
	if err != nil {
		t.Fatalf("get volume: %v", err)
	}

	if vol.LastSeenUsedAt.String != w.now.Format(time.RFC3339) {
		t.Errorf("last_seen_used_at must not move backwards, got %q want %q",
			vol.LastSeenUsedAt.String, w.now.Format(time.RFC3339))
	}

	// Forward still works.
	forward := w.now.Add(time.Hour).Format(time.RFC3339)

	err = w.queries.MarkVolumeUsed(w.ctx, "vol-monotonic", agentA, forward)
	if err != nil {
		t.Fatalf("mark volume used forward: %v", err)
	}

	vol, err = w.queries.GetVolumeByNameAndAgent(w.ctx, "vol-monotonic", agentA)
	if err != nil {
		t.Fatalf("get volume after forward: %v", err)
	}

	if vol.LastSeenUsedAt.String != forward {
		t.Errorf("last_seen_used_at should advance, got %q want %q",
			vol.LastSeenUsedAt.String, forward)
	}
}

// TestProject_UnreportedSwarmStateIsUnknownNotAbsent: silence is not a report. An agent that has
// not said whether it is in a Swarm leaves the question open, and the projection must refuse
// vacuous leader coverage rather than reading "no binding" as "no Swarm" — the binding model's own
// rule is that unknown is never conflated with non_swarm, and startup and rolling upgrade are
// exactly when a fail-open answer would be wrong.
func TestProject_UnreportedSwarmStateIsUnknownNotAbsent(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.cover(agentA, sessA,
		wire.KindContainer, wire.KindNetwork, wire.KindVolume,
		wire.KindService, wire.KindConfig, wire.KindSecret)
	w.addNetwork("net-unreported", "overlay", agentA)
	w.sessions.authority = ""
	// Deliberately no binding report at all.

	got := w.project().Networks["net-unreported"]

	if got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("unreported Swarm state: got %q, want unknown", got.SafeToRemove)
	}

	if got.UnknownReason == "" {
		t.Error("unknown must carry a reason")
	}
}

// TestProject_StaleBindingIsNotCurrentSwarmEvidence: a binding outlives the connection that
// reported it, so an unfenced swarm_node binding would keep asserting a Swarm — and demanding a
// leader that no longer exists — long after the agent that claimed it disconnected. Only a binding
// on the agent's current session is current evidence.
func TestProject_StaleBindingIsNotCurrentSwarmEvidence(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.cover(agentA, sessA,
		wire.KindContainer, wire.KindNetwork, wire.KindVolume,
		wire.KindService, wire.KindConfig, wire.KindSecret)
	w.addScopedNetwork("net-stale-binding", "bridge", agentA, "local")

	// A swarm_node binding from a session that has since been superseded.
	w.applyBinding(agentA, db.AgentNodeBindingStateSwarmNode, "node-old", "sess-superseded")
	w.sessions.authority = ""

	// The local network is owner-scoped, so it is answerable regardless — the point is that the
	// stale binding neither establishes a Swarm nor is trusted as the agent's current state.
	if got := w.project().Networks["net-stale-binding"]; got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("local network: got %q (%s), want safe", got.SafeToRemove, got.UnknownReason)
	}

	// Now the agent reports, on its current session, that it is not in a Swarm at all.
	w.bindNonSwarm(agentA)
	w.addNetwork("net-after-report", "overlay", agentA)

	if got := w.project().Networks["net-after-report"]; got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("after a definitive non-Swarm report: got %q (%s), want safe",
			got.SafeToRemove, got.UnknownReason)
	}
}

// TestProject_FutureCollectedAtIsNotFresh: collected_at is the agent's own clock, and an agent
// running fast would otherwise keep its coverage "fresh" indefinitely no matter how long ago it
// actually reported — turning stale evidence into safe answers.
func TestProject_FutureCollectedAtIsNotFresh(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.addScopedNetwork("net-future", "bridge", agentA, "local")

	err := w.queries.UpsertInventoryCoverage(w.ctx, &db.UpsertInventoryCoverageParams{
		AgentID:     agentA,
		Kind:        string(wire.KindContainer),
		SessionID:   sessA,
		Generation:  2,
		Complete:    true,
		CollectedAt: w.now.Add(48 * time.Hour).Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert future coverage: %v", err)
	}

	got := w.project().Networks["net-future"]

	if got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("future collected_at must not count as fresh: got %q", got.SafeToRemove)
	}
}

// TestProject_UndecidableNetworkTargetResolvesBothWays covers the third ObjectRef shape: only here,
// with the network inventory in hand, can an ID-or-name target be settled.
func TestProject_UndecidableNetworkTargetResolvesBothWays(t *testing.T) {
	w := fullyCoveredSingleHost(t)
	w.sessions.authority = agentA
	w.addNetwork("net-by-id", "alpha", agentA)
	w.addNetwork("net-by-name-id", "beta", agentA)
	w.addService("svc-targets", "targets",
		[]wire.ObjectRef{{Target: "net-by-id"}, {Target: "beta"}}, nil, nil)

	projection := w.project()

	if got := projection.Networks["net-by-id"]; got.SafeToRemove != consumers.SafetyInUse {
		t.Errorf("target resolved as ID: got %q", got.SafeToRemove)
	}

	if got := projection.Networks["net-by-name-id"]; got.SafeToRemove != consumers.SafetyInUse {
		t.Errorf("target resolved as name: got %q", got.SafeToRemove)
	}
}

// TestProject_VolumeCoverageIsOwnerScoped: only containers on a volume's own node can mount it, so
// another node being offline says nothing about it.
func TestProject_VolumeCoverageIsOwnerScoped(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.addAgent(agentB, "offline", "")
	w.cover(agentA, sessA, wire.KindContainer, wire.KindVolume)
	w.addVolume("vol-a", agentA, w.now.Add(-testReclaimAfter-time.Hour), time.Time{}, nil)
	w.addVolume("vol-b", agentB, w.now.Add(-testReclaimAfter-time.Hour), time.Time{}, nil)

	projection := w.project()

	gotA := projection.Volumes[consumers.VolumeKey{VolumeName: "vol-a", AgentID: agentA}]
	if gotA.SafeToRemove != consumers.SafetySafe {
		t.Errorf("covered agent's volume: got %q (%s), want safe",
			gotA.SafeToRemove, gotA.UnknownReason)
	}

	gotB := projection.Volumes[consumers.VolumeKey{VolumeName: "vol-b", AgentID: agentB}]
	if gotB.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("offline agent's volume: got %q, want unknown", gotB.SafeToRemove)
	}

	if gotB.ReclaimCandidate {
		t.Error("unknown is never a reclaim candidate")
	}
}

func TestProject_VolumeMountMakesItInUse(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.cover(agentA, sessA, wire.KindContainer, wire.KindVolume)
	w.addVolume("vol-mounted", agentA, w.now.Add(-testReclaimAfter-time.Hour), w.now, nil)
	w.addContainer("ctr-db", "db", agentA, nil,
		[]wire.MountRef{{Type: "volume", Name: "vol-mounted", Destination: "/data"}})

	got := w.project().Volumes[consumers.VolumeKey{VolumeName: "vol-mounted", AgentID: agentA}]

	if got.SafeToRemove != consumers.SafetyInUse {
		t.Fatalf("mounted volume: got %q, want in-use", got.SafeToRemove)
	}

	if got.ReclaimCandidate {
		t.Error("an in-use volume is never a reclaim candidate")
	}
}

// TestProject_BindMountsDoNotConsumeVolumes: only `volume` mounts name a volume; a bind mount has
// no name and no volume to consume.
func TestProject_BindMountsDoNotConsumeVolumes(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.cover(agentA, sessA, wire.KindContainer, wire.KindVolume)
	w.addVolume("vol-untouched", agentA, w.now.Add(-testReclaimAfter-time.Hour), time.Time{}, nil)
	w.addContainer("ctr-bind", "bind", agentA, nil,
		[]wire.MountRef{{Type: "bind", Destination: "/etc/localtime"}})

	got := w.project().Volumes[consumers.VolumeKey{VolumeName: "vol-untouched", AgentID: agentA}]

	if got.SafeToRemove != consumers.SafetySafe {
		t.Errorf("bind mount must not consume a volume: got %q", got.SafeToRemove)
	}
}

func TestProject_ReclaimCandidateBoundaries(t *testing.T) {
	justOver := testReclaimAfter + time.Hour
	justUnder := testReclaimAfter - time.Hour

	tests := []struct {
		name        string
		observedAgo time.Duration
		lastUsedAgo time.Duration // 0 means never observed in use
		protected   bool
		want        bool
	}{
		{name: "observed long enough, never used", observedAgo: justOver, want: true},
		{
			name:        "observed long enough, unused long enough",
			observedAgo: justOver,
			lastUsedAgo: justOver,
			want:        true,
		},
		{
			name:        "only just discovered, never seen in use",
			observedAgo: justUnder,
			want:        false,
		},
		{
			name:        "observed long enough but used recently",
			observedAgo: justOver,
			lastUsedAgo: justUnder,
			want:        false,
		},
		{
			name:        "protected",
			observedAgo: justOver,
			protected:   true,
			want:        false,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			w := newWorld(t)
			w.addAgent(agentA, "online", sessA)
			w.cover(agentA, sessA, wire.KindContainer, wire.KindVolume)

			var lbls map[string]string
			if tc.protected {
				lbls = map[string]string{labels.KeyPruneProtect: "true"}
			}

			lastUsed := time.Time{}
			if tc.lastUsedAgo != 0 {
				lastUsed = w.now.Add(-tc.lastUsedAgo)
			}

			w.addVolume("vol-x", agentA, w.now.Add(-tc.observedAgo), lastUsed, lbls)

			got := w.project().Volumes[consumers.VolumeKey{VolumeName: "vol-x", AgentID: agentA}]

			if got.ReclaimCandidate != tc.want {
				t.Errorf("reclaimCandidate: got %v, want %v (safety %q, protected %v)",
					got.ReclaimCandidate, tc.want, got.SafeToRemove, got.Protected)
			}
		})
	}
}

// TestProject_VolumeWithNoFirstSeenAtIsNotReclaimable: a row predating migration 029 has no
// observation age at all, and guessing one would be the unsafe direction.
func TestProject_VolumeWithNoFirstSeenAtIsNotReclaimable(t *testing.T) {
	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.cover(agentA, sessA, wire.KindContainer, wire.KindVolume)
	w.addVolume("vol-legacy", agentA, time.Time{}, time.Time{}, nil)

	got := w.project().Volumes[consumers.VolumeKey{VolumeName: "vol-legacy", AgentID: agentA}]

	if got.SafeToRemove != consumers.SafetySafe {
		t.Fatalf("precondition: expected safe, got %q", got.SafeToRemove)
	}

	if got.ReclaimCandidate {
		t.Error("a volume with no observation age must not be a reclaim candidate")
	}
}

// --- Compose project declarations ---------------------------------------------------------------
//
// The gap these close: a Compose project whose containers are all stopped has no live attachment
// and declares nothing Swarm knows about, so before this its network and volume read as unused —
// and removing either would break the project the moment it came back up.

const (
	composeProjectLabel = "com.docker.compose.project"
	composeNetworkLabel = "com.docker.compose.network"
	composeVolumeLabel  = "com.docker.compose.volume"
)

func TestProject_ComposeDeclarationKeepsAStoppedProjectsResourcesInUse(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.publishesDeclarations(agentA)
	w.cover(agentA, sessA, wire.KindNetwork, wire.KindContainer, wire.KindVolume)
	w.bindNonSwarm(agentA)

	// The real objects Compose created, identified the only way that proves identity: its labels.
	w.addLabeledNetwork("net-backend", "media_backend", agentA, "local", map[string]string{
		composeProjectLabel: "media",
		composeNetworkLabel: "backend",
	})
	w.addLabeledVolume("media_data", agentA, map[string]string{
		composeProjectLabel: "media",
		composeVolumeLabel:  "data",
	})

	// No containers at all: the project is stopped, which is exactly the case that used to read
	// as unused.
	w.declareCompose(agentA, sessA, 1, true, db.ComposeProjectDeclaration{
		AgentID:     agentA,
		Project:     "media",
		NetworkKeys: []string{"backend"},
		VolumeKeys:  []string{"data"},
	})

	projection := w.project()

	network := projection.Networks["net-backend"]
	if network.SafeToRemove != consumers.SafetyInUse {
		t.Errorf("network = %+v, want in-use from the project's declaration", network)
	}

	if len(network.UsedBy) != 1 || network.UsedBy[0].Type != consumers.ConsumerComposeProject {
		t.Errorf("network consumers = %+v, want the project itself named", network.UsedBy)
	}

	if network.UsedBy[0].Name != "media" {
		t.Errorf("consumer name = %q, want the project name", network.UsedBy[0].Name)
	}

	volume := projection.Volumes[consumers.VolumeKey{VolumeName: "media_data", AgentID: agentA}]
	if volume.SafeToRemove != consumers.SafetyInUse {
		t.Errorf("volume = %+v, want in-use from the project's declaration", volume)
	}
}

func TestProject_ComposeDeclarationsMatchLabelsAndNeverNames(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.publishesDeclarations(agentA)
	w.cover(agentA, sessA, wire.KindNetwork, wire.KindContainer, wire.KindVolume)
	w.bindNonSwarm(agentA)

	// Named exactly as Compose would have named it, and carrying none of Compose's labels: an
	// unrelated network someone created by hand, or the `external:` one a project adopts. Guessing
	// "<project>_<key>" would mark it in use and pin it as unremovable forever, on the strength of
	// a naming convention.
	w.addScopedNetwork("net-lookalike", "media_backend", agentA, "local")
	w.addLabeledVolume("media_data", agentA, nil)

	w.declareCompose(agentA, sessA, 1, true, db.ComposeProjectDeclaration{
		AgentID:     agentA,
		Project:     "media",
		NetworkKeys: []string{"backend"},
		VolumeKeys:  []string{"data"},
	})

	projection := w.project()

	network := projection.Networks["net-lookalike"]

	// Not in use: nothing proves this object is the one the project declared.
	for _, consumer := range network.UsedBy {
		if consumer.Type == consumers.ConsumerComposeProject {
			t.Errorf("the project was attributed by name: %+v", network.UsedBy)
		}
	}

	// And not safe either. A declared key that matches no labeled object is the `external:` case,
	// where Compose never labels what it did not create — so what the project uses cannot be
	// established, and answering "nothing uses this" would be answering a failure as a fact.
	if network.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("network = %+v, want unknown", network)
	}

	if !strings.Contains(network.UnknownReason, "media") {
		t.Errorf("reason %q does not name the project whose declaration went unresolved",
			network.UnknownReason)
	}

	key := consumers.VolumeKey{VolumeName: "media_data", AgentID: agentA}
	if got := projection.Volumes[key].SafeToRemove; got != consumers.SafetyUnknown {
		t.Errorf("volume = %q, want unknown", got)
	}
}

func TestProject_ComposeDeclarationsMatchASwarmScopedNetworkClusterWide(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.addAgent(agentB, "online", sessB)
	w.publishesDeclarations(agentA)
	w.publishesDeclarations(agentB)
	w.cover(agentA, sessA, wire.KindNetwork, wire.KindContainer, wire.KindVolume, wire.KindService,
		wire.KindConfig, wire.KindSecret, wire.KindNode, wire.KindTask)
	w.cover(agentB, sessB, wire.KindNetwork, wire.KindContainer, wire.KindVolume)

	err := w.queries.UpsertNode(w.ctx, &db.UpsertNodeParams{
		NodeID:        "node-a",
		Hostname:      "node-a.local",
		Role:          "manager",
		Availability:  "active",
		Status:        "ready",
		EngineVersion: "27.0.0",
		OS:            "linux",
		Arch:          "amd64",
		CollectedAt:   w.now.Format(time.RFC3339),
	})
	if err != nil {
		t.Fatalf("upsert node: %v", err)
	}

	w.bind(agentA, "node-a")

	err = w.queries.ApplyNodeMembership(w.ctx, []string{"node-a"}, w.now)
	if err != nil {
		t.Fatalf("apply membership: %v", err)
	}

	w.sessions.authority = agentA

	// An `overlay` network a Compose project created on a Swarm host: swarm-scoped, so its agent
	// column names only the last agent to report it — here the worker, which has nothing to do with
	// the project. Scoping the match by agent would silently fail exactly then.
	w.addLabeledNetwork("net-overlay", "media_backend", agentB, "swarm", map[string]string{
		composeProjectLabel: "media",
		composeNetworkLabel: "backend",
	})

	w.declareCompose(agentA, sessA, 1, true, db.ComposeProjectDeclaration{
		AgentID:     agentA,
		Project:     "media",
		NetworkKeys: []string{"backend"},
	})
	w.declareCompose(agentB, sessB, 1, true)

	network := w.project().Networks["net-overlay"]
	if network.SafeToRemove != consumers.SafetyInUse {
		t.Fatalf("network = %+v, want in-use from the project on the other agent", network)
	}

	if len(network.UsedBy) != 1 || network.UsedBy[0].Name != "media" {
		t.Errorf("consumers = %+v, want the declaring project", network.UsedBy)
	}
}

func TestProject_AnUnresolvedDeclarationOnlyCloudsWhatItCouldBe(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.publishesDeclarations(agentA)
	w.cover(agentA, sessA, wire.KindNetwork, wire.KindContainer, wire.KindVolume)
	w.bindNonSwarm(agentA)

	// The unresolvable declaration: an `external:` network Compose lists but never labels, because
	// it did not create it. It is the ordinary case, not an exotic one — which is why the penalty
	// it carries has to be narrow, or a whole node reads unknown forever with nothing an operator
	// can do about it.
	w.declareCompose(agentA, sessA, 1, true,
		db.ComposeProjectDeclaration{
			AgentID:     agentA,
			Project:     "media",
			NetworkKeys: []string{"shared-proxy"},
		},
		db.ComposeProjectDeclaration{
			AgentID:     agentA,
			Project:     "blog",
			NetworkKeys: []string{"backend"},
		},
	)

	// Could be the one: unlabeled and used by nothing.
	w.addScopedNetwork("net-candidate", "proxy", agentA, "local")

	// Could be the one, despite its labels: they name a project that declares nothing here, which
	// is exactly the shape an `external:` key adopting another project's network has. Matching is
	// keyed on the declaring project's name, so a label naming some other project proves nothing.
	w.addLabeledNetwork("net-adopted", "infra_proxy", agentA, "local", map[string]string{
		composeProjectLabel: "infra",
		composeNetworkLabel: "proxy",
	})

	// Accounted for by being used: `blog` declares this key, so its own declaration matched it.
	w.addLabeledNetwork("net-other-project", "blog_backend", agentA, "local", map[string]string{
		composeProjectLabel: "blog",
		composeNetworkLabel: "backend",
	})

	// A leftover of a declaring project: `blog` no longer declares `oldnet`, so nothing matches it,
	// and its labels prove nothing about whether another project's `external:` key adopted it. This
	// is the case that must not be excluded on the strength of carrying Compose labels.
	w.addLabeledNetwork("net-leftover", "blog_oldnet", agentA, "local", map[string]string{
		composeProjectLabel: "blog",
		composeNetworkLabel: "oldnet",
	})

	// Cannot be unused whatever the declaration says: something is attached to it.
	w.addScopedNetwork("net-in-use", "attached", agentA, "local")
	w.addContainer("ctr-1", "app", agentA,
		[]wire.ObjectRef{{ID: "net-in-use"}}, nil)

	// A volume is a different question entirely: an unresolved *network* key says nothing about it.
	w.addLabeledVolume("data", agentA, nil)

	projection := w.project()

	if got := projection.Networks["net-candidate"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("candidate network = %+v, want unknown", got)
	}

	if got := projection.Networks["net-adopted"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("adopted network = %+v, want unknown: nothing here declares the project it names",
			got)
	}

	// In use by the project that declares it, and therefore accounted for — not clouded by another
	// project's unresolved key.
	if got := projection.Networks["net-other-project"]; got.SafeToRemove != consumers.SafetyInUse {
		t.Errorf("the declaring project's own network = %q, want in-use", got.SafeToRemove)
	}

	if got := projection.Networks["net-leftover"]; got.SafeToRemove != consumers.SafetyUnknown {
		t.Errorf("a declaring project's unmatched leftover = %+v, want unknown: its labels do not "+
			"say whether an external: key adopted it", got)
	}

	if got := projection.Networks["net-in-use"]; got.SafeToRemove != consumers.SafetyInUse {
		t.Errorf("attached network = %q, want in-use", got.SafeToRemove)
	}

	key := consumers.VolumeKey{VolumeName: "data", AgentID: agentA}
	if got := projection.Volumes[key].SafeToRemove; got != consumers.SafetySafe {
		t.Errorf("volume = %q, want safe: an unresolved network key is not about volumes", got)
	}
}

func TestProject_ComposeDeclarationsAreScopedToTheDeclaringAgent(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.addAgent(agentB, "online", sessB)
	w.publishesDeclarations(agentA)
	w.publishesDeclarations(agentB)
	w.cover(agentA, sessA, wire.KindNetwork, wire.KindContainer, wire.KindVolume)
	w.cover(agentB, sessB, wire.KindNetwork, wire.KindContainer, wire.KindVolume)
	w.bindNonSwarm(agentA)

	// Another node's project of the same name is a different project: its network is unreachable
	// from this one, and attributing it would report a resource as held by something that cannot
	// use it.
	w.addLabeledNetwork("net-b", "media_backend", agentB, "local", map[string]string{
		composeProjectLabel: "media",
		composeNetworkLabel: "backend",
	})

	w.declareCompose(agentA, sessA, 1, true, db.ComposeProjectDeclaration{
		AgentID:     agentA,
		Project:     "media",
		NetworkKeys: []string{"backend"},
	})
	w.declareCompose(agentB, sessB, 1, true)

	if got := w.project().Networks["net-b"].SafeToRemove; got != consumers.SafetySafe {
		t.Errorf("network = %q, want safe: agent A's project cannot hold agent B's network", got)
	}
}

func TestProject_UnusableComposeDeclarationsYieldUnknownRatherThanSafe(t *testing.T) {
	t.Parallel()

	cases := map[string]func(w *world){
		"the agent could not enumerate everything": func(w *world) {
			w.declareCompose(agentA, sessA, 1, false)
		},
		"the set is older than the freshness window": func(w *world) {
			w.declareComposeAt(agentA, sessA, 1, true, w.now.Add(-2*testStaleAfter))
		},
		"the set belongs to a session that has been replaced": func(w *world) {
			w.declareCompose(agentA, "sess-old", 1, true)
		},
		"the agent publishes declarations but has sent none": func(*world) {},
	}

	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			w := newWorld(t)
			w.addAgent(agentA, "online", sessA)
			w.publishesDeclarations(agentA)
			w.cover(agentA, sessA, wire.KindNetwork, wire.KindContainer, wire.KindVolume)
			w.bindNonSwarm(agentA)

			w.addScopedNetwork("net-local", "backend", agentA, "local")
			w.addLabeledVolume("data", agentA, nil)

			setup(w)

			projection := w.project()

			// Nothing here can tell "this project declares nothing" from "we could not ask", and
			// answering safe would be answering the second as if it were the first.
			network := projection.Networks["net-local"]
			if network.SafeToRemove != consumers.SafetyUnknown {
				t.Errorf("network = %+v, want unknown", network)
			}

			if !strings.Contains(network.UnknownReason, "Compose") {
				t.Errorf("reason %q does not say what is missing", network.UnknownReason)
			}

			volume := projection.Volumes[consumers.VolumeKey{VolumeName: "data", AgentID: agentA}]
			if volume.SafeToRemove != consumers.SafetyUnknown {
				t.Errorf("volume = %+v, want unknown", volume)
			}
		})
	}
}

func TestProject_ADepartedNodesAgentDoesNotPinSwarmNetworksToUnknown(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	w.addAgent(agentA, "online", sessA)
	w.addAgent(agentB, "offline", "")
	w.publishesDeclarations(agentA)
	w.publishesDeclarations(agentB)
	w.cover(agentA, sessA, wire.KindNetwork, wire.KindContainer, wire.KindVolume, wire.KindService,
		wire.KindConfig, wire.KindSecret, wire.KindNode, wire.KindTask)

	for _, nodeID := range []string{"node-a", "node-gone"} {
		err := w.queries.UpsertNode(w.ctx, &db.UpsertNodeParams{
			NodeID:        nodeID,
			Hostname:      nodeID + ".local",
			Role:          "manager",
			Availability:  "active",
			Status:        "ready",
			EngineVersion: "27.0.0",
			OS:            "linux",
			Arch:          "amd64",
			CollectedAt:   w.now.Format(time.RFC3339),
		})
		if err != nil {
			t.Fatalf("upsert node %q: %v", nodeID, err)
		}
	}

	w.bind(agentA, "node-a")
	w.bind(agentB, "node-gone")

	// The leader's authoritative membership list no longer includes node-gone. Its agent row stays,
	// and stays offline — requiring a current declaration set from it would pin every swarm-scoped
	// network to unknown forever after any node removal, with nothing an operator could do short of
	// deleting the agent row.
	err := w.queries.ApplyNodeMembership(w.ctx, []string{"node-a"}, w.now)
	if err != nil {
		t.Fatalf("apply membership: %v", err)
	}

	w.sessions.authority = agentA
	w.addNetwork("net-overlay", "idle", agentA)
	w.declareCompose(agentA, sessA, 1, true)

	if got := w.project().Networks["net-overlay"]; got.SafeToRemove != consumers.SafetySafe {
		t.Errorf(
			"network = %+v, want safe: the departed node's agent is not required evidence",
			got,
		)
	}
}

func TestProject_AnAgentThatNeverPublishesDeclarationsIsUnaffected(t *testing.T) {
	t.Parallel()

	w := newWorld(t)
	// Protocol version left at 0: an agent that predates declaration publishing never had anything
	// to say, so requiring a statement from it would turn every resource on every older agent
	// unknown with no new evidence behind it.
	w.addAgent(agentA, "online", sessA)
	w.cover(agentA, sessA, wire.KindNetwork, wire.KindContainer, wire.KindVolume)
	w.bindNonSwarm(agentA)

	w.addScopedNetwork("net-local", "backend", agentA, "local")
	w.addLabeledVolume("data", agentA, nil)

	projection := w.project()

	if got := projection.Networks["net-local"].SafeToRemove; got != consumers.SafetySafe {
		t.Errorf("network = %q, want the pre-v0.6 answer unchanged", got)
	}

	key := consumers.VolumeKey{VolumeName: "data", AgentID: agentA}
	if got := projection.Volumes[key].SafeToRemove; got != consumers.SafetySafe {
		t.Errorf("volume = %q, want the pre-v0.6 answer unchanged", got)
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
