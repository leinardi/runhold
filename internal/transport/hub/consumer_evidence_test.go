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
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// TestConsumerEvidence_ContainerAttachmentsPersisted walks the v0.6 Phase 2.1 container evidence
// end to end — wire record, hub upsert, stored column — since every later consumer-projection
// phase reads it back out of exactly these columns.
func TestConsumerEvidence_ContainerAttachmentsPersisted(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	sendContainerEvidenceSnapshot(t, ctx, conn, "2026-03-03T00:00:00Z", &wire.ContainerRecord{
		ContainerID: "ctr-evidence",
		Name:        "evidence",
		ImageRef:    "nginx:1.27",
		Status:      "running",
		CollectedAt: "2026-03-03T00:00:00Z",
		Networks: []wire.ObjectRef{
			{ID: "net-a", Name: "frontend"},
			{ID: "net-b", Name: "backend"},
		},
		Mounts: []wire.MountRef{
			{Type: "volume", Name: "pgdata", Destination: "/data", Driver: "local"},
			{Type: "bind", Destination: "/etc/localtime"},
		},
		PlatformOS:   "linux",
		PlatformArch: "arm64",
	})

	cont := waitForContainer(t, ctx, queries, "ctr-evidence", func(c *db.Container) bool {
		return c.NetworksJSON.Valid
	}, "container evidence to land")

	var networks []wire.ObjectRef

	err := json.Unmarshal([]byte(cont.NetworksJSON.String), &networks)
	if err != nil {
		t.Fatalf("unmarshal networks_json %q: %v", cont.NetworksJSON.String, err)
	}

	if len(networks) != 2 || networks[0].ID != "net-a" || networks[1].Name != "backend" {
		t.Errorf("networks: got %+v", networks)
	}

	var mounts []wire.MountRef

	err = json.Unmarshal([]byte(cont.MountsJSON.String), &mounts)
	if err != nil {
		t.Fatalf("unmarshal mounts_json %q: %v", cont.MountsJSON.String, err)
	}

	if len(mounts) != 2 || mounts[0].Name != "pgdata" || mounts[1].Type != "bind" {
		t.Errorf("mounts: got %+v", mounts)
	}

	if cont.PlatformOS.String != "linux" || cont.PlatformArch.String != "arm64" {
		t.Errorf("platform: got %q/%q, want linux/arm64",
			cont.PlatformOS.String, cont.PlatformArch.String)
	}

	// An agent that DOES report the fields and now attaches to nothing sends empty arrays, which
	// must overwrite — this is a real change, not silence.
	sendContainerEvidenceSnapshot(t, ctx, conn, "2026-03-03T00:00:01Z", &wire.ContainerRecord{
		ContainerID:  "ctr-evidence",
		Name:         "evidence",
		ImageRef:     "nginx:1.27",
		Status:       "running",
		CollectedAt:  "2026-03-03T00:00:01Z",
		Networks:     []wire.ObjectRef{},
		Mounts:       []wire.MountRef{},
		PlatformOS:   "linux",
		PlatformArch: "arm64",
	})

	cont = waitForContainer(t, ctx, queries, "ctr-evidence", func(c *db.Container) bool {
		return c.NetworksJSON.String == "[]"
	}, "detached container evidence to overwrite")

	if cont.MountsJSON.String != "[]" {
		t.Errorf("mounts_json after detach: got %q, want %q", cont.MountsJSON.String, "[]")
	}
}

// TestConsumerEvidence_PreV061AgentDoesNotEraseAttachments is the rolling-upgrade guard. A
// pre-2.1 agent omits these fields entirely; its snapshot must leave what a 2.1 agent already
// reported for the same container intact, rather than nulling out the evidence the consumer
// projection depends on. Absence is not a claim.
func TestConsumerEvidence_PreV061AgentDoesNotEraseAttachments(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	sendContainerEvidenceSnapshot(t, ctx, conn, "2026-03-04T00:00:00Z", &wire.ContainerRecord{
		ContainerID:  "ctr-upgrade",
		Name:         "upgrade",
		ImageRef:     "nginx:1.27",
		Status:       "running",
		CollectedAt:  "2026-03-04T00:00:00Z",
		Networks:     []wire.ObjectRef{{ID: "net-keep", Name: "keepme"}},
		Mounts:       []wire.MountRef{{Type: "volume", Name: "keepvol"}},
		PlatformOS:   "linux",
		PlatformArch: "amd64",
	})
	waitForContainer(t, ctx, queries, "ctr-upgrade", func(c *db.Container) bool {
		return c.NetworksJSON.Valid
	}, "2.1 agent evidence to land")

	// Same container, reported by an agent that does not know about these fields at all.
	sendContainerEvidenceSnapshot(t, ctx, conn, "2026-03-04T00:00:01Z", &wire.ContainerRecord{
		ContainerID: "ctr-upgrade",
		Name:        "upgrade-renamed",
		ImageRef:    "nginx:1.27",
		Status:      "running",
		CollectedAt: "2026-03-04T00:00:01Z",
	})

	cont := waitForContainer(t, ctx, queries, "ctr-upgrade", func(c *db.Container) bool {
		return c.Name == "upgrade-renamed"
	}, "pre-2.1 agent snapshot to land")

	if !cont.NetworksJSON.Valid || cont.NetworksJSON.String == "[]" {
		t.Errorf("networks_json must survive a pre-2.1 snapshot, got %+v", cont.NetworksJSON)
	}

	if !cont.MountsJSON.Valid || cont.MountsJSON.String == "[]" {
		t.Errorf("mounts_json must survive a pre-2.1 snapshot, got %+v", cont.MountsJSON)
	}

	if cont.PlatformOS.String != "linux" || cont.PlatformArch.String != "amd64" {
		t.Errorf("platform must survive a pre-2.1 snapshot, got %q/%q",
			cont.PlatformOS.String, cont.PlatformArch.String)
	}
}

// TestConsumerEvidence_ReportedUnknownPlatformClearsStaleValue is the other half of the
// NULL-preserving update. A reporting agent that supports the evidence block but finds no platform
// — a recreated container on a daemon whose image store leaves the manifest descriptor unset —
// must clear the stored platform, not inherit the previous container's. Only a genuinely
// non-reporting (pre-2.1) agent preserves it.
func TestConsumerEvidence_ReportedUnknownPlatformClearsStaleValue(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	sendContainerEvidenceSnapshot(t, ctx, conn, "2026-03-07T00:00:00Z", &wire.ContainerRecord{
		ContainerID:  "ctr-platform",
		Name:         "platform",
		ImageRef:     "nginx:1.27",
		Status:       "running",
		CollectedAt:  "2026-03-07T00:00:00Z",
		Networks:     []wire.ObjectRef{},
		Mounts:       []wire.MountRef{},
		PlatformOS:   "linux",
		PlatformArch: "arm64",
	})
	waitForContainer(t, ctx, queries, "ctr-platform", func(c *db.Container) bool {
		return c.PlatformArch.String == "arm64"
	}, "platform to land")

	// Same agent, same evidence block, but the daemon now reports no platform at all.
	sendContainerEvidenceSnapshot(t, ctx, conn, "2026-03-07T00:00:01Z", &wire.ContainerRecord{
		ContainerID: "ctr-platform",
		Name:        "platform-recreated",
		ImageRef:    "nginx:1.27",
		Status:      "running",
		CollectedAt: "2026-03-07T00:00:01Z",
		Networks:    []wire.ObjectRef{},
		Mounts:      []wire.MountRef{},
	})

	cont := waitForContainer(t, ctx, queries, "ctr-platform", func(c *db.Container) bool {
		return c.Name == "platform-recreated"
	}, "reported-unknown platform snapshot to land")

	if cont.PlatformOS.String != "" || cont.PlatformArch.String != "" {
		t.Errorf("a reported-unknown platform must clear the stored value, got %q/%q",
			cont.PlatformOS.String, cont.PlatformArch.String)
	}
}

// TestConsumerEvidence_ServiceRefsPersisted covers the declared half: sanitized network, config and
// secret references reaching the stored columns. For configs and secrets this is the only source
// there is, since those objects are Swarm-only.
func TestConsumerEvidence_ServiceRefsPersisted(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries := fixture.srv, fixture.agentID, fixture.queries

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	sendServiceRefsSnapshot(t, ctx, conn, "2026-03-05T00:00:00Z", &wire.ServiceRecord{
		ServiceID:   "svc-refs",
		Name:        "refs",
		Mode:        "replicated",
		ImageRef:    "nginx:1.27",
		CollectedAt: "2026-03-05T00:00:00Z",
		NetworkRefs: []wire.ObjectRef{{ID: "net-1"}, {Target: "undecidable-target"}},
		ConfigRefs:  []wire.ObjectRef{{ID: "cfg-1", Name: "nginx-conf"}},
		SecretRefs:  []wire.ObjectRef{{ID: "sec-1", Name: "db-password"}},
	})

	svc := waitForService(t, ctx, queries, "svc-refs", func(s *db.Service) bool {
		return s.ConfigRefsJSON.Valid
	}, "service refs to land")

	var networks []wire.ObjectRef

	err := json.Unmarshal([]byte(svc.NetworkRefsJSON.String), &networks)
	if err != nil {
		t.Fatalf("unmarshal network_refs_json: %v", err)
	}

	if len(networks) != 2 || networks[0].ID != "net-1" ||
		networks[1].Target != "undecidable-target" || networks[1].Name != "" {
		t.Errorf("network refs: got %+v", networks)
	}

	var configs []wire.ObjectRef

	err = json.Unmarshal([]byte(svc.ConfigRefsJSON.String), &configs)
	if err != nil {
		t.Fatalf("unmarshal config_refs_json: %v", err)
	}

	if len(configs) != 1 || configs[0].Name != "nginx-conf" {
		t.Errorf("config refs: got %+v", configs)
	}

	var secrets []wire.ObjectRef

	err = json.Unmarshal([]byte(svc.SecretRefsJSON.String), &secrets)
	if err != nil {
		t.Fatalf("unmarshal secret_refs_json: %v", err)
	}

	if len(secrets) != 1 || secrets[0].ID != "sec-1" || secrets[0].Name != "db-password" {
		t.Errorf("secret refs: got %+v", secrets)
	}

	// The reference carries identity only — a secret's value is not in swarm.SecretReference at
	// all, and nothing along this path reads one. Assert the stored column holds nothing but the
	// two identity fields.
	if svc.SecretRefsJSON.String != `[{"id":"sec-1","name":"db-password"}]` {
		t.Errorf("secret_refs_json must carry identity only, got %q", svc.SecretRefsJSON.String)
	}

	// services.spec_json stays unpopulated: a spec may reference secrets, which is exactly why
	// these dedicated reference columns exist instead.
	if svc.SpecJSON.Valid {
		t.Errorf("spec_json must stay unpopulated, got %q", svc.SpecJSON.String)
	}
}

// TestConsumerEvidence_VolumeFirstSeenAtStampedOnce covers the reclaim-candidacy clock:
// first_seen_at records when the *controller* first observed the volume, must not move on later
// reports, and must not come from the agent's own clock. Trusting the agent's collectedAt would let
// a skewed or long-delayed agent backdate a volume the controller is seeing for the very first time
// past the reclaim threshold, defeating the observation-age gate entirely.
func TestConsumerEvidence_VolumeFirstSeenAtStampedOnce(t *testing.T) {
	t.Parallel()

	fixture := setupHubServer(t, hubServerOptions{})
	srv, agentID, queries, sqlDB := fixture.srv, fixture.agentID, fixture.queries, fixture.sqlDB

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	conn := dialHubAgent(t, srv, agentID)
	defer conn.CloseNow()

	before := time.Now().UTC().Add(-time.Second)

	// Both snapshots are stamped by the agent as being from 2026-03-06 — years in the past
	// relative to a controller running today, which is exactly the backdating this guards against.
	sendVolumeSnapshot(t, ctx, conn, "2026-03-06T00:00:00Z", "vol-first-seen")

	first := waitForVolume(t, ctx, queries, "vol-first-seen", agentID, func(v *db.Volume) bool {
		return v.FirstSeenAt.Valid
	}, "volume first_seen_at to be stamped")

	firstSeen, err := time.Parse(time.RFC3339, first.FirstSeenAt.String)
	if err != nil {
		t.Fatalf("parse first_seen_at %q: %v", first.FirstSeenAt.String, err)
	}

	if firstSeen.Before(before) {
		t.Errorf("first_seen_at must be controller observation time, not the agent's "+
			"collected_at; got %q", first.FirstSeenAt.String)
	}

	if first.FirstSeenAt.String == first.CollectedAt {
		t.Errorf("first_seen_at must not be taken from the agent's collected_at, got %q",
			first.FirstSeenAt.String)
	}

	// Pin the stored value to a sentinel no upsert could write. A second upsert that re-stamped the
	// column would replace it with the current time; comparing against the sentinel detects that
	// without waiting out RFC 3339's one-second resolution for a visibly different timestamp.
	const pinnedFirstSeen = "2000-01-01T00:00:00Z"

	_, err = sqlDB.ExecContext(ctx,
		`UPDATE volumes SET first_seen_at = ? WHERE volume_name = ? AND agent_id = ?`,
		pinnedFirstSeen, "vol-first-seen", agentID)
	if err != nil {
		t.Fatalf("pin first_seen_at: %v", err)
	}

	sendVolumeSnapshot(t, ctx, conn, "2026-03-06T01:00:00Z", "vol-first-seen")

	second := waitForVolume(t, ctx, queries, "vol-first-seen", agentID, func(v *db.Volume) bool {
		return v.CollectedAt == "2026-03-06T01:00:00Z"
	}, "second volume snapshot to land")

	if second.FirstSeenAt.String != pinnedFirstSeen {
		t.Errorf("first_seen_at must not move on a later report, got %q, want it left at %q",
			second.FirstSeenAt.String, pinnedFirstSeen)
	}

	// Populated by the consumer projection in Phase 2.2, not by ingest.
	if second.LastSeenUsedAt.Valid {
		t.Errorf("last_seen_used_at is not written by ingest, got %q",
			second.LastSeenUsedAt.String)
	}
}

func sendContainerEvidenceSnapshot(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	collectedAt string,
	rec *wire.ContainerRecord,
) {
	t.Helper()

	snapshot := wire.InventorySnapshotPayload{
		Kinds:        []wire.InventoryKind{wire.KindContainer},
		CollectedAt:  collectedAt,
		Completeness: map[wire.InventoryKind]bool{wire.KindContainer: true},
		Containers:   []wire.ContainerRecord{*rec},
	}

	writeSnapshot(t, ctx, conn, &snapshot, "ctr-evidence-"+collectedAt)
}

func sendServiceRefsSnapshot(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	collectedAt string,
	rec *wire.ServiceRecord,
) {
	t.Helper()

	snapshot := wire.InventorySnapshotPayload{
		Kinds:        []wire.InventoryKind{wire.KindService},
		CollectedAt:  collectedAt,
		IsLeader:     true,
		Completeness: map[wire.InventoryKind]bool{wire.KindService: true},
		Services:     []wire.ServiceRecord{*rec},
	}

	writeSnapshot(t, ctx, conn, &snapshot, "svc-refs-"+collectedAt)
}

func sendVolumeSnapshot(
	t *testing.T,
	ctx context.Context,
	conn *websocket.Conn,
	collectedAt, volumeName string,
) {
	t.Helper()

	snapshot := wire.InventorySnapshotPayload{
		Kinds:        []wire.InventoryKind{wire.KindVolume},
		CollectedAt:  collectedAt,
		Completeness: map[wire.InventoryKind]bool{wire.KindVolume: true},
		Volumes: []wire.VolumeRecord{{
			VolumeName:  volumeName,
			Driver:      "local",
			Scope:       "local",
			CollectedAt: collectedAt,
		}},
	}

	writeSnapshot(t, ctx, conn, &snapshot, "vol-"+collectedAt)
}

func waitForContainer(
	t *testing.T,
	ctx context.Context,
	queries *db.Queries,
	containerID string,
	ready func(*db.Container) bool,
	what string,
) *db.Container {
	t.Helper()

	deadline := time.After(3 * time.Second)

	for {
		cont, err := queries.GetContainerByID(ctx, containerID)
		if err == nil && ready(cont) {
			return cont
		}

		select {
		case <-deadline:
			t.Fatalf("timed out waiting for %s", what)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func waitForService(
	t *testing.T,
	ctx context.Context,
	queries *db.Queries,
	serviceID string,
	ready func(*db.Service) bool,
	what string,
) *db.Service {
	t.Helper()

	deadline := time.After(3 * time.Second)

	for {
		svc, err := queries.GetServiceByID(ctx, serviceID)
		if err == nil && ready(svc) {
			return svc
		}

		select {
		case <-deadline:
			t.Fatalf("timed out waiting for %s", what)
		case <-time.After(20 * time.Millisecond):
		}
	}
}

func waitForVolume(
	t *testing.T,
	ctx context.Context,
	queries *db.Queries,
	volumeName, agentID string,
	ready func(*db.Volume) bool,
	what string,
) *db.Volume {
	t.Helper()

	deadline := time.After(3 * time.Second)

	for {
		vol, err := queries.GetVolumeByNameAndAgent(ctx, volumeName, agentID)
		if err == nil && ready(vol) {
			return vol
		}

		select {
		case <-deadline:
			t.Fatalf("timed out waiting for %s", what)
		case <-time.After(20 * time.Millisecond):
		}
	}
}
