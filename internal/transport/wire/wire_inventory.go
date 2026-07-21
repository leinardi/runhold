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

// InventorySnapshotPayload carries an inventory snapshot from an agent.
// Manager-only fields (Services, Tasks, Configs, Secrets) are empty on worker nodes.
// Kinds lists the resource kinds this snapshot is authoritative for: the receiver
// must replace its view of those kinds with what is carried here and prune anything
// not present. Kinds not listed are untouched. Individual snapshots MUST NOT exceed
// MaxMessageBytes; use inventory.delta for larger loads.
type InventorySnapshotPayload struct {
	Kinds      []InventoryKind   `json:"kinds"`
	Nodes      []NodeRecord      `json:"nodes"`
	Containers []ContainerRecord `json:"containers"`
	Networks   []NetworkRecord   `json:"networks"`
	Volumes    []VolumeRecord    `json:"volumes"`
	Services   []ServiceRecord   `json:"services"` // manager-only
	Tasks      []TaskRecord      `json:"tasks"`    // manager-only
	Configs    []ConfigRecord    `json:"configs"`  // manager-only
	Secrets    []SecretRecord    `json:"secrets"`  // manager-only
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

// ServiceRecord carries Swarm service state for inventory messages.
type ServiceRecord struct {
	ServiceID           string            `json:"serviceId"`
	Name                string            `json:"name"`
	Mode                string            `json:"mode"`
	ReplicasDesired     int64             `json:"replicasDesired"`
	ReplicasRunning     int64             `json:"replicasRunning"`
	ImageRef            string            `json:"imageRef"`
	ImageDigest         string            `json:"imageDigest"`
	Stack               string            `json:"stack"`
	Ports               []string          `json:"ports"`
	Labels              map[string]string `json:"labels"`
	CollectedAt         string            `json:"collectedAt"`                // RFC 3339 UTC
	ImagePlatformDigest string            `json:"imagePlatformDigest"`        // agent-populated platform-specific digest
	DeclaredImageRef    string            `json:"declaredImageRef,omitempty"` // raw spec image, e.g. nginx:1.27@sha256:…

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
}
