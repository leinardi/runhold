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

package db

import (
	"database/sql"
	"time"
)

// Agent mirrors a row in the agents table.
type Agent struct {
	AgentID   string
	TokenHash string
	Hostname  string
	// DisplayName is what an operator calls this host, kept apart from Hostname because the two
	// answer different questions: Hostname is what the machine calls itself and is rewritten from
	// every hello, while this survives a rename of the host. Empty means nobody has named this one
	// — readers fall back to Hostname. See migration 037.
	DisplayName   string
	OS            string
	Arch          string
	EngineVersion string
	SwarmRole     string
	Status        string
	EnrolledAt    time.Time
	LastSeenAt    sql.NullTime
	LastError     sql.NullString
	NodeID        sql.NullString // Swarm node ID; NULL on non-Swarm hosts
	// OfflineSince is set the instant this agent's WebSocket session disconnects and cleared the
	// instant it reconnects; NULL whenever Status is not "offline". See migration 029.
	OfflineSince sql.NullTime
	// RevokedAt is when an admin revoked this agent's credential; NULL while it is not revoked.
	// A revoked agent cannot authenticate, and its row is kept so history stays attached — see
	// migration 041.
	RevokedAt sql.NullTime
	// ProtocolVersion is what the agent advertises about itself in Hello. 0 means the agent
	// predates the field, which is how "will never report Compose capability" is distinguished
	// from "has not reported it yet". See migration 031.
	ProtocolVersion int
	// ComposeCLIVersion is the Compose plugin version the agent reported; NULL when no capability
	// has been reported for the current session.
	ComposeCLIVersion sql.NullString
	// ComposeCapability is the sanitized capability report as JSON (composecap.Capability). NULL
	// means not reported for the current session -- never "ineligible".
	ComposeCapability sql.NullString
	// ComposeCapabilitySession is the hub session that reported it, so a reader can prove the
	// report belongs to the session it is acting on.
	ComposeCapabilitySession sql.NullString
	// ComposeCapabilityAt is when the report was accepted.
	ComposeCapabilityAt sql.NullTime
	// AgentVersion is the Runhold build the agent reported in its last hello. Empty means it did not
	// say. See migration 039.
	AgentVersion string
}

// Node mirrors a row in the nodes table.
type Node struct {
	ID              int64
	NodeID          string
	AgentID         sql.NullString
	Hostname        string
	Role            string
	Availability    string
	Status          string
	ManagerStatus   sql.NullString
	EngineVersion   string
	OS              string
	Arch            string
	Addr            sql.NullString
	Labels          sql.NullString
	CPUCount        sql.NullInt64
	MemBytes        sql.NullInt64
	LastSeenAt      sql.NullString
	LastPruneAt     sql.NullString
	LastPruneResult sql.NullString
	CollectedAt     string
	Version         int64
	// RemovedAt is NULL while the node has not been found absent by a confirmed Swarm leader's
	// authoritative snapshot; set to the time it was first found absent. See migration 029 and
	// docs/features/data-model.md "Inventory completeness" -- membership is a state, never a
	// deletion.
	RemovedAt sql.NullString
	// MembershipConfirmedAt is stamped only by ApplyNodeMembership, i.e. only by a confirmed,
	// complete Swarm leader snapshot that listed this node. NULL means unconfirmed: some agent
	// reported the node's facts (any manager lists the whole cluster, leader or not) but no leader
	// has vouched for its membership, so it is NOT a current member. Current member is
	// MembershipConfirmedAt non-NULL AND RemovedAt NULL -- see IsCurrentMember.
	MembershipConfirmedAt sql.NullString
}

// IsCurrentMember reports whether a confirmed Swarm leader snapshot has vouched for this node's
// membership and has not since found it absent. Presence is never inferred from the mere existence
// of the row, nor from RemovedAt alone -- see MembershipConfirmedAt.
func (n *Node) IsCurrentMember() bool {
	return n.MembershipConfirmedAt.Valid && !n.RemovedAt.Valid
}

// AgentNodeBinding mirrors a row in the agent_node_bindings table -- see migration 029 and
// docs/features/data-model.md "Inventory completeness".
type AgentNodeBinding struct {
	AgentID    string
	State      string // "unknown", "non_swarm", or "swarm_node"
	NodeID     sql.NullString
	SessionID  string
	ObservedAt string // RFC 3339 UTC
}

// InventoryCoverage mirrors a row in the inventory_coverage table -- see migration 029 and
// docs/features/data-model.md "Inventory completeness".
type InventoryCoverage struct {
	AgentID     string
	Kind        string
	SessionID   string
	Generation  int64
	Complete    bool
	CollectedAt string // RFC 3339 UTC
}

// AuditEvent mirrors a row in the audit_events table.
type AuditEvent struct {
	ID           int64
	OperationID  string
	RunID        sql.NullString
	Trigger      string
	Actor        string
	TargetType   string
	TargetID     string
	TargetName   sql.NullString
	NodeID       sql.NullString
	Action       string
	PrevState    sql.NullString
	Result       string
	ErrorDetails sql.NullString
	StartedAt    time.Time
	EndedAt      sql.NullTime
	// Outcome is the structured JSON the console renders the event's Detail column from. NULL for
	// rows written before migration 040 and for actions whose name is the whole phrase. It is read
	// back only through audit.ParseOutcome, which validates it totally.
	Outcome sql.NullString
}

// Service mirrors a row in the services table.
type Service struct {
	ID               int64
	ServiceID        string
	AgentID          sql.NullString
	Name             string
	Mode             string
	ReplicasDesired  sql.NullInt64
	ReplicasRunning  sql.NullInt64
	ImageRef         string
	ImageDigest      sql.NullString
	DeclaredImageRef sql.NullString // raw spec image, e.g. nginx:1.27@sha256:…
	Stack            sql.NullString
	Ports            sql.NullString // JSON array
	Labels           sql.NullString // JSON object
	SpecJSON         sql.NullString // JSON object
	CollectedAt      string         // RFC 3339 UTC
	Version          int64          // Swarm raft object version; see dockerclient.ServiceInfo.Version

	// CreatedAt is Swarm's own Meta.CreatedAt, RFC 3339 UTC. NULL means the reporting agent predates
	// reporting it -- never the collection time. Kept on update when a later write carries NULL
	// (COALESCE in queries/services.sql): a creation time never changes, and a not-yet-upgraded
	// manager would otherwise erase it during a rolling upgrade.
	CreatedAt sql.NullString

	// Update/rollback forensics (§7.3.1) — Docker's own swarm.Service.UpdateStatus /
	// PreviousSpec, agent-collected. See wire.ServiceRecord for field semantics.
	UpdateState       sql.NullString
	UpdateMsg         sql.NullString
	UpdateStartedAt   sql.NullString
	UpdateCompletedAt sql.NullString
	PreviousImage     sql.NullString

	// Sanitized references to the cluster-wide objects this service consumes (migration 029):
	// JSON arrays of identity-only wire.ObjectRef -- network/config/secret IDs and names, never
	// values, never environment, and never the service spec, which may itself reference secrets.
	// For configs and secrets these are the only source there is, since those objects are
	// Swarm-only. NULL means the reporting agent predates v0.6 Phase 2.1, distinct from "[]".
	NetworkRefsJSON sql.NullString
	ConfigRefsJSON  sql.NullString
	SecretRefsJSON  sql.NullString
}

// Task mirrors a row in the tasks table.
type Task struct {
	ID           int64
	TaskID       string
	ServiceID    sql.NullString
	NodeID       sql.NullString
	AgentID      sql.NullString
	Slot         sql.NullInt64
	ImageRef     string
	ImageDigest  sql.NullString
	CurrentState string
	DesiredState string
	Error        sql.NullString
	ExitCode     sql.NullInt64
	ContainerID  sql.NullString
	CollectedAt  string         // RFC 3339 UTC
	CreatedAt    sql.NullString // RFC 3339 UTC
	StartedAt    sql.NullString // RFC 3339 UTC
	FinishedAt   sql.NullString // RFC 3339 UTC
	Version      int64          // Swarm raft object version; see dockerclient.ServiceInfo.Version
}

// Container mirrors a row in the containers table.
type Container struct {
	ID             int64
	ContainerID    string
	AgentID        sql.NullString
	NodeID         sql.NullString
	Name           string
	ImageRef       string
	ImageID        sql.NullString
	ImageDigest    sql.NullString // repo digest reported by the agent, e.g. nginx@sha256:...
	Status         string
	HealthStatus   sql.NullString
	RestartCount   int64
	Ports          sql.NullString // JSON array
	Labels         sql.NullString // JSON object
	ComposeProject sql.NullString
	ComposeService sql.NullString
	SwarmTaskID    sql.NullString
	SwarmServiceID sql.NullString
	CreatedAt      sql.NullString // RFC 3339 UTC
	StartedAt      sql.NullString // RFC 3339 UTC
	FinishedAt     sql.NullString // RFC 3339 UTC
	CollectedAt    string         // RFC 3339 UTC

	// Live attachment evidence for the v0.6 consumer projection (migration 029). JSON arrays of
	// identity-only references -- see wire.ObjectRef and wire.MountRef for what is deliberately
	// not carried (a mount's host-side source path, above all). NULL means the reporting agent
	// predates v0.6 Phase 2.1 and does not report the field at all, which is NOT the same as the
	// empty array "[]" meaning "reported, attached to nothing" -- coverage must not read silence
	// as a positive claim.
	NetworksJSON sql.NullString
	MountsJSON   sql.NullString
	// This container's own platform, not its node's: a node can run containers of another
	// platform under emulation. NULL or empty means unknown, which later phases treat as
	// "cannot refresh" rather than guessing.
	PlatformOS   sql.NullString
	PlatformArch sql.NullString
	// RestartCountChangedAt is when RestartCount was last observed to increase, NULL until one is.
	// RestartCount alone is a running total and says nothing about when, so a container that
	// crash-looped last month reads identically to one crash-looping now; this is what separates
	// them. See migration 038.
	RestartCountChangedAt sql.NullString // RFC 3339 UTC
	// RepoDigestsJSON is every repo digest the agent's image inspect reported, as a JSON array of
	// strings (migration 042). NULL means the agent reported none -- a locally built image has
	// none -- or its image inspect failed; either way there is no list to show.
	RepoDigestsJSON sql.NullString
	// ExitCode, OOMKilled (0/1) and Error are how the container last stopped, or why it never
	// started, from the agent's per-container inspect (migration 044). NULL is unknown -- never
	// exit 0, not OOM-killed, or no error.
	ExitCode  sql.NullInt64
	OOMKilled sql.NullInt64
	Error     sql.NullString
}

// AgentTelemetry mirrors a row in the agent_telemetry table: one agent's most recent host reading.
//
// Nullable byte fields mean "not measured", never zero. DiskAvailable false says the reading could
// not be taken at all -- typically because Docker's data root is not mounted into the agent's own
// container -- and every byte field is meaningless in that case.
type AgentTelemetry struct {
	AgentID       string
	DiskAvailable bool
	// DockerRootDir is where the reading was taken, kept even when it could not be taken so an
	// operator is told which path could not be read.
	DockerRootDir  string
	DiskTotalBytes sql.NullInt64
	DiskUsedBytes  sql.NullInt64
	// ReclaimableBytes is the sum of the per-category figures below -- what `docker system df`
	// would report as reclaimable on this host.
	ReclaimableBytes           sql.NullInt64
	ImagesReclaimableBytes     sql.NullInt64
	ContainersReclaimableBytes sql.NullInt64
	VolumesReclaimableBytes    sql.NullInt64
	BuildCacheReclaimableBytes sql.NullInt64
	CollectedAt                string // RFC 3339 UTC
}

// FreshAt reports whether the reading still counts as current at now: taken no more than
// staleAfter ago (telemetry.disk.stale_after). It is the one freshness rule every reader of stored
// disk telemetry applies, so a reading hidden from one surface cannot still drive another.
//
// A collected_at in the future counts as fresh: the controller already replaces one more than five
// minutes ahead with the arrival time when it stores it, so what remains is ordinary clock skew. A
// timestamp that cannot be parsed, or a window that is not positive, counts as stale -- a reading
// nobody can date is not known to be current.
func (row *AgentTelemetry) FreshAt(now time.Time, staleAfter time.Duration) bool {
	if staleAfter <= 0 {
		return false
	}

	collectedAt, err := time.Parse(time.RFC3339, row.CollectedAt)
	if err != nil {
		return false
	}

	return now.Sub(collectedAt) <= staleAfter
}

// Network mirrors a row in the networks table.
type Network struct {
	ID          int64
	NetworkID   string
	AgentID     sql.NullString
	Name        string
	Driver      string
	Scope       string
	IPAMJson    sql.NullString // JSON object
	Labels      sql.NullString // JSON object
	Internal    bool
	Attachable  bool
	Ingress     bool
	CollectedAt string // RFC 3339 UTC
}

// Volume mirrors a row in the volumes table.
type Volume struct {
	ID          int64
	VolumeName  string
	AgentID     sql.NullString
	Driver      string
	Scope       string
	Mountpoint  sql.NullString
	Labels      sql.NullString // JSON object
	Options     sql.NullString // JSON object
	CollectedAt string         // RFC 3339 UTC
	// FirstSeenAt is stamped once, when Runhold first observes the volume, and never moved
	// afterwards. LastSeenUsedAt is the most recent time a container was observed mounting it
	// (populated by the consumer projection in v0.6 Phase 2.2). Both feed reclaim-candidacy: an
	// unused volume is only a candidate once Runhold has observed it long enough for "never seen
	// in use" to mean something. See migration 029.
	FirstSeenAt    sql.NullString // RFC 3339 UTC
	LastSeenUsedAt sql.NullString // RFC 3339 UTC
}

// Config mirrors a row in the configs table.
// Secret values are never stored — metadata only.
type Config struct {
	ID          int64
	ConfigID    string
	AgentID     sql.NullString
	Name        string
	Labels      sql.NullString // JSON object
	CreatedAt   sql.NullString // RFC 3339 UTC
	UpdatedAt   sql.NullString // RFC 3339 UTC
	CollectedAt string         // RFC 3339 UTC
	Version     int64          // Swarm raft object version; see dockerclient.ServiceInfo.Version
}

// Secret mirrors a row in the secrets table.
// Secret values are never stored — metadata only.
type Secret struct {
	ID          int64
	SecretID    string
	AgentID     sql.NullString
	Name        string
	Labels      sql.NullString // JSON object
	CreatedAt   sql.NullString // RFC 3339 UTC
	UpdatedAt   sql.NullString // RFC 3339 UTC
	CollectedAt string         // RFC 3339 UTC
	Version     int64          // Swarm raft object version; see dockerclient.ServiceInfo.Version
}

// ImageCheck mirrors a row in the image_checks table.
type ImageCheck struct {
	ImageRef      string
	Platform      string         // e.g. linux/amd64
	RemoteDigest  sql.NullString // platform-specific manifest digest
	IndexDigest   sql.NullString // top-level manifest list digest; empty for single-arch
	FailureClass  sql.NullString // auth/forbidden/not_found/rate_limited/tls/manifest_mismatch/transport
	FailureDetail sql.NullString
	LastCheckAt   int64         // Unix seconds
	LastSuccessAt sql.NullInt64 // Unix seconds; invalid if never succeeded
	// Anonymous is true when the last successful check matched no registry credential
	// (images.md §9.10.2). Meaningless — and left at its prior value — when the last
	// check failed; see UpsertImageCheck.
	Anonymous bool
	// SizeBytes is the download size the registry declares for this platform: the config blob plus
	// every layer. Invalid means no check has established one — a different fact from zero, which
	// a scratch-based image genuinely reports.
	SizeBytes sql.NullInt64
}

// ImageTagList mirrors a row in the image_tag_lists table: one repository's tag list, cached for
// release detection. TagsJson is invalid until a fetch succeeds, which is a different fact from an
// empty list — one means Runhold has never seen the tags, the other that there are none.
type ImageTagList struct {
	Repository    string
	TagsJson      sql.NullString // JSON array of tag names
	FetchedAt     int64          // Unix seconds; when the last attempt ran
	LastSuccessAt sql.NullInt64  // Unix seconds; invalid if never succeeded
	FailureClass  sql.NullString
	FailureDetail sql.NullString
	NextAttemptAt sql.NullInt64 // Unix seconds; invalid when nothing is deferred
}

// ImageReleaseCheck mirrors a row in the image_release_checks table: what release detection found
// for one running reference.
//
// The row has two owners. Everything up to FailureDetail is detection state, rewritten by the
// engine on every pass. NotifiedMajor and NotifiedMinorPatch are the delivery watermark, written
// only by the notifier and only after a notification was actually delivered (D6). Neither writer
// touches the other's columns.
//
// The row carries no policy: whether a target sees this as disabled, and which source its policy
// came from, is derived per target when the row is projected — one reference can be used by
// targets whose policies disagree.
type ImageReleaseCheck struct {
	ImageRef           string
	Repository         string
	RunningTag         string
	Status             string // none/patch-available/minor-available/major-available/…
	LatestPatch        sql.NullString
	LatestMinor        sql.NullString
	LatestMajor        sql.NullString
	CandidatesJSON     string // [{"tag":…,"kind":…}], newest first
	CheckedAt          int64  // Unix seconds
	LastSuccessAt      sql.NullInt64
	FailureClass       sql.NullString
	FailureDetail      sql.NullString
	NotifiedMajor      sql.NullString // delivery watermark; notifier-owned
	NotifiedMinorPatch sql.NullString
}

// RegistryHostBackoff mirrors a row in the registry_host_backoff table: what one registry said
// about being asked too often, for one class of operation. Its timestamps are Unix nanoseconds,
// unlike the second-resolution timestamps elsewhere — the ordering rule they exist for is decided
// precisely when two requests overlap inside the same second.
type RegistryHostBackoff struct {
	Host          string
	Class         string // manifests | tags
	Attempt       int64  // consecutive 429s
	NextAttemptAt int64  // Unix nanoseconds
	SetAt         int64  // Unix nanoseconds
	LastError     sql.NullString
	UpdatedAt     int64 // Unix nanoseconds
}

// OpsHistory mirrors a row in the ops_history table — a durable maintenance-job run report
// (roadmap §16.4a, maintenance.md §10.7). Separate from AuditEvent: one row per job run, holding
// a multi-resource summary/detail, not a single-target audit trail entry.
type OpsHistory struct {
	ID          int64
	RunID       string
	JobName     string
	JobType     string
	Trigger     string
	Actor       string
	Status      string
	DryRun      bool
	StartedAt   time.Time
	EndedAt     sql.NullTime
	SummaryJSON sql.NullString
	DetailJSON  sql.NullString
}

// DockerEvent mirrors a row in the docker_events table — a single raw Docker daemon event
// forwarded by an agent (roadmap §16.5). Append-only history feeding the combined service
// event timeline, pruned after the configured retention window. Attributes hold only the
// allow-listed actor keys the agent forwards; operator labels are never stored.
type DockerEvent struct {
	ID          int64
	AgentID     string
	Type        string // container / service / network / volume
	Action      string // start, die, update, ...
	ActorID     string
	ActorName   string
	ServiceID   sql.NullString // correlation only; the service row may already be gone
	ContainerID sql.NullString // correlation only; the container row may already be gone
	Scope       string
	Attributes  map[string]string
	OccurredAt  time.Time // daemon-reported event time
	ReceivedAt  time.Time // controller ingest time
}

// NotificationDispatch is one persisted external notification delivery attempt (roadmap §16.5).
// It records what was sent, where, over which channel and whether delivery succeeded, so
// dispatched notifications are observable after the fact. Only the already-sanitized summary is
// stored — a Notification never carries secret values, credentials, terminal or raw log content.
type NotificationDispatch struct {
	ID           int64
	Event        string
	Severity     string
	TargetType   string
	TargetID     string
	Channel      string
	Outcome      string // success / failure
	ErrorClass   string // bounded delivery-failure class; empty on success
	Summary      string
	DispatchedAt time.Time
}

// ServiceUpdateTransition is one persisted swarm.UpdateStatus.State transition for a service
// (roadmap §16.5). The services table only ever holds the current state; this table keeps every
// intermediate state a rollout passed through, so the forensics panel and the service timeline's
// swarm lane can show the full sequence (e.g. updating -> paused -> rollback_started ->
// rollback_completed) instead of only start+current.
type ServiceUpdateTransition struct {
	ID            int64
	ServiceID     string
	State         string
	PreviousState string
	Message       string
	OccurredAt    time.Time
}

type ImageUpdateHistory struct {
	ID string
	// TargetType, TargetID and TargetName identify what was refreshed, the same way the audit log
	// names its subject. TargetName is invalid for rows written before generic targets existed.
	TargetType    string
	TargetID      string
	TargetName    sql.NullString
	ImageRef      string
	OldDigest     sql.NullString // digest before the refresh
	NewDigest     sql.NullString // digest after the refresh; invalid unless the refresh landed one
	Outcome       string         // applied / skipped / failed / partial / timeout
	FailureClass  sql.NullString
	FailureDetail sql.NullString
	Actor         string
	StartedAt     int64         // Unix seconds
	FinishedAt    sql.NullInt64 // Unix seconds
}

// ComposeProjectDeclaration mirrors a row in compose_project_declarations -- see migration 033.
// The network and volume entries are Compose *model keys*, not Docker resource names: Compose maps
// a key to a real name by prefixing the project, except where a `name:` or `external:` resource
// says otherwise, so nothing may match these to a real object by name.
type ComposeProjectDeclaration struct {
	AgentID     string
	Project     string
	Services    []string
	NetworkKeys []string
	VolumeKeys  []string
	CollectedAt string // RFC 3339 UTC
}

// ComposeDeclarationCoverage mirrors a row in compose_declaration_coverage -- see migration 033.
// Complete false means the agent could not enumerate everything, so an absent project is not
// evidence that the project is gone.
type ComposeDeclarationCoverage struct {
	AgentID          string
	SessionID        string
	Generation       int64
	Complete         bool
	IncompleteReason string
	CollectedAt      string // RFC 3339 UTC
	UpdatedAt        string // RFC 3339 UTC
}
