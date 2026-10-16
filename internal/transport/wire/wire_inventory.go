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

package wire

// InventoryKind identifies the resource kind in a delta payload.
type InventoryKind string

const (
	KindNode      InventoryKind = "node"
	KindService   InventoryKind = "service"
	KindTask      InventoryKind = "task"
	KindContainer InventoryKind = "container"
	KindNetwork   InventoryKind = "network"
	KindVolume    InventoryKind = "volume"
	KindConfig    InventoryKind = "config"
	KindSecret    InventoryKind = "secret"
)

// validInventoryKinds is every InventoryKind a real agent can ever declare — see Valid.
var validInventoryKinds = map[InventoryKind]bool{
	KindNode:      true,
	KindService:   true,
	KindTask:      true,
	KindContainer: true,
	KindNetwork:   true,
	KindVolume:    true,
	KindConfig:    true,
	KindSecret:    true,
}

// Valid reports whether k is one of the fixed set of known InventoryKind values. InventoryKind is
// string-backed with no database CHECK constraint on inventory_coverage.kind, so an authenticated
// but buggy or compromised agent could otherwise grow that table without bound simply by reporting
// a fresh, never-repeating kind string on every snapshot — callers persisting per-kind state (see
// internal/transport/hub.Hub.recordInventoryCoverage) must reject anything this returns false for.
func (k InventoryKind) Valid() bool {
	return validInventoryKinds[k]
}

// InventorySnapshotPayload carries an inventory snapshot from an agent.
// Manager-only fields (Services, Tasks, Configs, Secrets) are empty on worker nodes.
// Kinds lists the resource kinds this snapshot is authoritative for: the receiver
// must replace its view of those kinds with what is carried here and prune anything
// not present. Kinds not listed are untouched. Individual snapshots MUST NOT exceed
// MaxMessageBytes; use inventory.delta for larger loads.
type InventorySnapshotPayload struct {
	// CollectedAt is the agent's own collection-cycle timestamp (RFC 3339 UTC), stamped once per
	// snapshot regardless of whether any kind's list is empty.
	CollectedAt string `json:"collectedAt"`
	// IsLeader reports whether this manager currently observes itself as the Swarm cluster's raft
	// leader (docker's own swarm.ManagerStatus.Leader, via dockerclient.Client.NodeList — see
	// collector.go's isSwarmLeader), fetched fresh alongside CollectedAt on every snapshot that
	// carries a cluster-wide, manager-only kind (services/configs/secrets).
	//
	// This field replaced an earlier ClusterVersion cutoff that assumed info.Swarm.Cluster's own
	// Meta.Version.Index was a global counter every Swarm object mutation (including deletions)
	// advanced. It is not: that field is the Swarm *cluster spec object's* own version, which only
	// moves on cluster-level config changes (join-token rotation, autolock, ...), never on
	// service/config/secret CRUD — so a cluster that only ever mutates services would see that
	// field frozen forever, permanently blocking every future deletion of those kinds (see
	// docs/features/wire-protocol.md's superseded-approach note for the full failure mode).
	//
	// There is also no per-object substitute: SwarmKit's list handlers answer from a local
	// raft-replicated store.View(), not a linearizable/ReadIndex read, so even a *successful* list
	// from a non-leader (or a leader whose local apply is lagging) can be stale, and the item with
	// the highest version can vanish entirely once every object that ever exceeded it is deleted,
	// leaving nothing in a subsequent list to prove the deletion happened. No field the Engine API
	// exposes can stand in for a global applied-index watermark.
	//
	// The controller (internal/transport/hub) therefore treats IsLeader as the sole cluster-wide
	// authority signal: only a confirmed-stable leader's snapshot may upsert or prune
	// services/configs/secrets; a non-leader's report of these kinds is accepted for display of
	// its own agent/node facts but never applied to cluster-wide rows. Resurrection protection
	// against a delayed write from a since-demoted former leader still relies on
	// resource_tombstones — now a permanent block per resource ID, since Swarm never reuses IDs.
	IsLeader bool `json:"isLeader"`
	// Generation is this connection's own per-session monotonic counter, incremented once per
	// snapshot sent (starting at 1; reset to 0 on every reconnect). It is comparable only paired
	// with the controller-assigned WebSocket session identity that received it — never on its own,
	// since it is agent-reported and a random or reset epoch cannot otherwise be told apart from a
	// genuine rollback. See docs/features/data-model.md "Inventory completeness".
	Generation int64 `json:"generation"`
	// Completeness marks, per kind this snapshot includes, whether the agent's own collection of
	// that kind actually completed this cycle — distinct from Kinds, which marks authority to
	// prune, not collection success. A kind present in Kinds but absent (or false) here means the
	// agent attempted to report it but its own collection did not fully succeed; the receiver still
	// applies whatever records were included (as it always has), but must not credit this snapshot
	// with fresh coverage of that kind. Absent entirely for a kind not in Kinds.
	Completeness map[InventoryKind]bool `json:"completeness,omitempty"`
	Kinds        []InventoryKind        `json:"kinds"`
	Nodes        []NodeRecord           `json:"nodes"`
	Containers   []ContainerRecord      `json:"containers"`
	Networks     []NetworkRecord        `json:"networks"`
	Volumes      []VolumeRecord         `json:"volumes"`
	Services     []ServiceRecord        `json:"services"` // manager-only
	Tasks        []TaskRecord           `json:"tasks"`    // manager-only
	Configs      []ConfigRecord         `json:"configs"`  // manager-only
	Secrets      []SecretRecord         `json:"secrets"`  // manager-only
}

// DeltaItem wraps a single record with its kind for inventory.delta messages.
type DeltaItem struct {
	Kind InventoryKind `json:"kind"`
	ID   string        `json:"id"`
}

// InventoryDeltaPayload carries incremental inventory changes keyed by kind.
// Upsert contains new or updated records; Remove lists IDs to evict from cache.
type InventoryDeltaPayload struct {
	Upsert []any       `json:"upsert"`
	Remove []DeltaItem `json:"remove"`
}

// ObjectRef is a sanitized reference from one inventory record to another Docker object: identity
// only, never content. It mirrors dockerclient.ObjectRef.
//
// One of three shapes, and the third is what keeps the agent from guessing:
//
//   - ID (optionally with Name) — the referent's identity is definitely known.
//   - Name — the name is definitely known and the ID is not.
//   - Target — a single string that is an ID *or* a name, undecidable where it was collected. A
//     Swarm service declares its networks this way, and a `dnsrr` service has no resolved
//     endpoints to settle it against. The controller resolves a Target against the `networks`
//     table, matching either column; asserting an interpretation at collection time would produce
//     a reference matching the wrong object, or nothing — which reads as "unused".
type ObjectRef struct {
	ID     string `json:"id,omitempty"`
	Name   string `json:"name,omitempty"`
	Target string `json:"target,omitempty"`
}

// MountRef is one container mount reduced to what the volume-consumer projection needs. The
// host-side source path is deliberately absent — see dockerclient.MountRef.
type MountRef struct {
	Type        string `json:"type,omitempty"`
	Name        string `json:"name,omitempty"`
	Destination string `json:"destination,omitempty"`
	Driver      string `json:"driver,omitempty"`
}

// ServiceRecord carries Swarm service state for inventory messages.
type ServiceRecord struct {
	ServiceID        string            `json:"serviceId"`
	Name             string            `json:"name"`
	Mode             string            `json:"mode"`
	ReplicasDesired  int64             `json:"replicasDesired"`
	ReplicasRunning  int64             `json:"replicasRunning"`
	ImageRef         string            `json:"imageRef"`
	ImageDigest      string            `json:"imageDigest"`
	Stack            string            `json:"stack"`
	Ports            []string          `json:"ports"`
	Labels           map[string]string `json:"labels"`
	CollectedAt      string            `json:"collectedAt"`                // RFC 3339 UTC
	CreatedAt        string            `json:"createdAt,omitempty"`        // RFC 3339 UTC; "" = unknown, as from an older agent
	Version          int64             `json:"version"`                    // Swarm raft object version; see dockerclient.ServiceInfo.Version
	DeclaredImageRef string            `json:"declaredImageRef,omitempty"` // raw spec image, e.g. nginx:1.27@sha256:…

	// Update/rollback forensics (§7.3.1) — agent-populated from Docker's own
	// swarm.Service.UpdateStatus / PreviousSpec, distinct from the image-freshness
	// UpdateState computed by the controller from registry checks. UpdateState is one of
	// updating/paused/completed/rollback_started/rollback_paused/rollback_completed, or ""
	// when no update is in progress.
	UpdateState       string `json:"updateState"`
	UpdateMessage     string `json:"updateMessage,omitempty"`     // Docker's own update-status message
	UpdateStartedAt   string `json:"updateStartedAt,omitempty"`   // RFC 3339 UTC
	UpdateCompletedAt string `json:"updateCompletedAt,omitempty"` // RFC 3339 UTC
	PreviousImageRef  string `json:"previousImageRef,omitempty"`  // declared image of the previous service spec

	// Sanitized references to the cluster-wide objects this service consumes (v0.6 Phase 2.1).
	// Identity only — never values, never environment, and never the service spec itself, which
	// may reference secrets. For configs and secrets these are the only source there is: those
	// objects are Swarm-only, so a service's references are the complete answer to "what is using
	// this", including for a service scaled to zero.
	//
	// Absent (nil) means a pre-2.1 agent that does not report them, which is not the same as the
	// empty array "reported, references nothing". The receiver keeps that distinction: a nil list
	// leaves the stored column NULL rather than overwriting it with "[]".
	// No omitempty, for the reason given on ContainerRecord.Networks: `[]` and absent are
	// different claims and must stay distinguishable on the wire.
	NetworkRefs []ObjectRef `json:"networkRefs"`
	ConfigRefs  []ObjectRef `json:"configRefs"`
	SecretRefs  []ObjectRef `json:"secretRefs"`
}

// TaskRecord carries Swarm task state for inventory messages.
type TaskRecord struct {
	TaskID       string `json:"taskId"`
	ServiceID    string `json:"serviceId"`
	NodeID       string `json:"nodeId"`
	Slot         int64  `json:"slot"`
	ImageRef     string `json:"imageRef"`
	ImageDigest  string `json:"imageDigest"`
	CurrentState string `json:"currentState"`
	DesiredState string `json:"desiredState"`
	Error        string `json:"error"`
	ExitCode     *int64 `json:"exitCode"`
	ContainerID  string `json:"containerId"`
	CollectedAt  string `json:"collectedAt"` // RFC 3339 UTC
	CreatedAt    string `json:"createdAt"`   // RFC 3339 UTC; "" = unknown
	StartedAt    string `json:"startedAt"`   // RFC 3339 UTC; "" = unknown
	FinishedAt   string `json:"finishedAt"`  // RFC 3339 UTC; "" = unknown
	Version      int64  `json:"version"`     // Swarm raft object version; see dockerclient.ServiceInfo.Version
}

// ContainerRecord carries container state for inventory messages.
// Labels com.docker.compose.* and com.docker.swarm.* are extracted into dedicated fields.
type ContainerRecord struct {
	ContainerID    string            `json:"containerId"`
	Name           string            `json:"name"`
	ImageRef       string            `json:"imageRef"`
	ImageID        string            `json:"imageId"`
	ImageDigest    string            `json:"imageDigest"` // repo digest, e.g. nginx@sha256:...; "" if unknown
	RepoDigests    []string          `json:"repoDigests"` // all repo digests from image inspect
	Status         string            `json:"status"`
	HealthStatus   string            `json:"healthStatus"`
	RestartCount   int64             `json:"restartCount"`
	Ports          []string          `json:"ports"`
	Labels         map[string]string `json:"labels"`
	NodeID         string            `json:"nodeId"` // Swarm node ID; empty on non-Swarm hosts
	ComposeProject string            `json:"composeProject"`
	ComposeService string            `json:"composeService"`
	SwarmTaskID    string            `json:"swarmTaskId"`
	SwarmServiceID string            `json:"swarmServiceId"`
	CreatedAt      string            `json:"createdAt"`   // RFC 3339 UTC
	StartedAt      string            `json:"startedAt"`   // RFC 3339 UTC
	FinishedAt     string            `json:"finishedAt"`  // RFC 3339 UTC
	CollectedAt    string            `json:"collectedAt"` // RFC 3339 UTC

	// Live attachment evidence for the v0.6 consumer projection (Phase 2.1), taken from the
	// container list response the agent already makes — no extra inspect call. As with the service
	// reference lists, nil means a pre-2.1 agent that does not report the field, distinct from an
	// empty array meaning "reported, attached to nothing"; the receiver preserves that difference
	// rather than overwriting a stored value with "[]".
	// No omitempty: `[]` (reported, attached to nothing) and absent (not reported at all) are
	// different claims, and omitempty would encode the first as the second — silently turning a
	// real detachment into silence that the receiver then preserves the old value for.
	Networks []ObjectRef `json:"networks"`
	Mounts   []MountRef  `json:"mounts"`

	// This container's own platform, not its node's: a node can run containers of another platform
	// under emulation, and a Compose service's instances can straddle nodes. Empty means unknown
	// (older daemons, and image stores that report no manifest descriptor) — a first-class state
	// later phases treat as "cannot refresh", never as a default guess.
	PlatformOS   string `json:"platformOs,omitempty"`
	PlatformArch string `json:"platformArch,omitempty"`

	// StateKnown is whether HealthStatus and RestartCount were actually read this cycle. Both come
	// from a per-container inspect that can fail on its own — the container may have been removed
	// between the list and the inspect — and both have a zero value that is also a legitimate
	// reading: no healthcheck configured, and never restarted. Without this flag the receiver
	// cannot tell "measured, and the answer is zero" from "not measured", and would write the
	// second as the first: a stored restart count overwritten with 0 becomes an invented restart
	// the moment the real count is read again, and a stored `unhealthy` blanks and returns.
	//
	// False from a pre-2.2 agent, which never populated the two fields at all, so the receiver
	// treats its silence the same way — as no reading rather than as zero.
	StateKnown bool `json:"stateKnown,omitempty"`

	// ExitCode, OOMKilled and Error come from the same inspect as StateKnown and are only meaningful
	// when it is true. Pointers, because 0, false and "" are each a real reading — exited cleanly,
	// not OOM-killed, no start error — and an agent that predates them sends nil, which the
	// receiver keeps reading as "not reported" rather than as any of those.
	ExitCode  *int64  `json:"exitCode,omitempty"`
	OOMKilled *bool   `json:"oomKilled,omitempty"`
	Error     *string `json:"error,omitempty"`
}

// ReportsConsumerEvidence reports whether this record came from an agent that populates the v0.6
// Phase 2.1 container evidence block at all.
//
// Such an agent always sends both lists — empty rather than omitted — so their presence is the
// support signal for the whole block, including the two platform strings, which are plain strings
// with no nil form of their own to carry it. Without this, "supported, but the daemon reports no
// platform" would be indistinguishable from "this agent does not report platform", and the
// receiver's NULL-preserving update would keep a stale platform forever after the real one became
// unknown.
func (r *ContainerRecord) ReportsConsumerEvidence() bool {
	return r.Networks != nil && r.Mounts != nil
}

// NetworkRecord carries network state for inventory messages.
type NetworkRecord struct {
	NetworkID   string            `json:"networkId"`
	Name        string            `json:"name"`
	Driver      string            `json:"driver"`
	Scope       string            `json:"scope"`
	IPAM        map[string]any    `json:"ipam"`
	Labels      map[string]string `json:"labels"`
	Internal    bool              `json:"internal"`
	Attachable  bool              `json:"attachable"`
	Ingress     bool              `json:"ingress"`
	CollectedAt string            `json:"collectedAt"` // RFC 3339 UTC
}

// VolumeRecord carries volume state for inventory messages.
type VolumeRecord struct {
	VolumeName  string            `json:"volumeName"`
	Driver      string            `json:"driver"`
	Scope       string            `json:"scope"`
	Mountpoint  string            `json:"mountpoint"`
	Labels      map[string]string `json:"labels"`
	Options     map[string]string `json:"options"`
	CollectedAt string            `json:"collectedAt"` // RFC 3339 UTC
}

// ConfigRecord carries Swarm config metadata for inventory messages.
// Values are NEVER included — metadata only.
type ConfigRecord struct {
	ConfigID    string            `json:"configId"`
	Name        string            `json:"name"`
	Labels      map[string]string `json:"labels"`
	CreatedAt   string            `json:"createdAt"`   // RFC 3339 UTC
	UpdatedAt   string            `json:"updatedAt"`   // RFC 3339 UTC
	CollectedAt string            `json:"collectedAt"` // RFC 3339 UTC
	Version     int64             `json:"version"`     // Swarm raft object version; see dockerclient.ServiceInfo.Version
}

// SecretRecord carries Swarm secret metadata for inventory messages.
// Values are NEVER included — metadata only.
type SecretRecord struct {
	SecretID    string            `json:"secretId"`
	Name        string            `json:"name"`
	Labels      map[string]string `json:"labels"`
	CreatedAt   string            `json:"createdAt"`   // RFC 3339 UTC
	UpdatedAt   string            `json:"updatedAt"`   // RFC 3339 UTC
	CollectedAt string            `json:"collectedAt"` // RFC 3339 UTC
	Version     int64             `json:"version"`     // Swarm raft object version; see dockerclient.ServiceInfo.Version
}
