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

// Package wire defines the JSON message types exchanged between controller and agent.
package wire

import (
	"encoding/json"
	"time"
)

const (
	// MaxMessageBytes is the largest JSON wire message accepted on agent websockets.
	MaxMessageBytes = 4 * 1024 * 1024
)

// MessageType identifies the kind of a wire message.
type MessageType string

const (
	TypeHello             MessageType = "hello"
	TypeHeartbeat         MessageType = "heartbeat"
	TypeInventorySnapshot MessageType = "inventory.snapshot"
	TypeInventoryDelta    MessageType = "inventory.delta"
	TypeDockerEvent       MessageType = "docker.event"
	TypeActionRequest     MessageType = "action.request"
	TypeActionResult      MessageType = "action.result"
	TypeLogsChunk         MessageType = "logs.chunk"
	TypeLogsEnd           MessageType = "logs.end"
	TypeTerminalOutput    MessageType = "terminal.output"
	TypeTerminalInput     MessageType = "terminal.input"
	TypeTerminalResize    MessageType = "terminal.resize"
	TypeTerminalStarted   MessageType = "terminal.started"
	TypeTerminalEnd       MessageType = "terminal.end"
	TypeError             MessageType = "error"
	// TypeComposeProjectsSnapshot carries the agent's entire configured Compose project set, with
	// what each project declares. One whole-set envelope rather than a message per project, because
	// a per-project message cannot express disappearance: a project removed from an agent's config
	// simply stops producing messages, and nothing would ever retract what it last said.
	TypeComposeProjectsSnapshot MessageType = "compose.projects_snapshot"
	// TypePing is the controller's liveness probe, sent per session on agents.ping_interval.
	// TypePong is the agent's answer, echoing the ping's envelope ID. The pair exists because the
	// agent's own heartbeat only proves the agent still believes it is connected: a half-open socket
	// (a NAT table entry dropped, a proxy that stopped forwarding) absorbs heartbeats silently, and
	// the controller would keep an agent listed online until something else tried to use it. A probe
	// the controller sends itself is the only signal whose absence it can act on.
	TypePing MessageType = "ping"
	TypePong MessageType = "pong"
)

// ActionType identifies the target operation in an action.request envelope.
type ActionType string

const (
	ActionContainerRestart ActionType = "container.restart"
	ActionContainerStop    ActionType = "container.stop"
	ActionContainerRemove  ActionType = "container.remove"
	ActionServiceRestart   ActionType = "service.restart"
	ActionServiceRemove    ActionType = "service.remove"
	ActionLogsStart        ActionType = "logs.start"
	ActionLogsStop         ActionType = "logs.stop"
	// ActionAgentLogsStart streams the agent's own log output (its in-memory ring), not a
	// container's. Its parameters are an AgentLogsStartPayload; it is stopped with ActionLogsStop
	// like any other log stream.
	ActionAgentLogsStart ActionType = "agentlogs.start"
	// ActionServiceLogsStart streams a Swarm service's logs, aggregated across its tasks, from a
	// manager's engine. It takes the same parameters as ActionLogsStart and is stopped with
	// ActionLogsStop, but it is its own action rather than logs.start with a kind param: a service
	// is read through a different Engine endpoint, only a manager can serve it, and an agent too old
	// to know that must refuse it by action name rather than mistake a service ID for a container's.
	ActionServiceLogsStart     ActionType = "servicelogs.start"
	ActionInventoryRefresh     ActionType = "inventory.refresh"
	ActionInspectContainer     ActionType = "inspect.container"
	ActionInspectService       ActionType = "inspect.service"
	ActionInspectNode          ActionType = "inspect.node"
	ActionInspectNetwork       ActionType = "inspect.network"
	ActionInspectVolume        ActionType = "inspect.volume"
	ActionInspectConfig        ActionType = "inspect.config"
	ActionInspectSecret        ActionType = "inspect.secret"
	ActionStatsContainers      ActionType = "stats.containers"
	ActionServiceDigestRefresh ActionType = "service.image_digest_refresh"
	ActionTerminalStart        ActionType = "terminal.start"
	ActionTerminalStop         ActionType = "terminal.stop"
	ActionNodePrune            ActionType = "node.prune"

	// ActionNetworkRemove and the three removals after it each name their object kind rather than
	// sharing one generic "resource.remove": the audit trail, the executor's switch and the agent's
	// routing all need to know which kind was removed, and a single action carrying the kind in a
	// param would hide that in a string nobody validates.
	ActionNetworkRemove ActionType = "network.remove"
	ActionVolumeRemove  ActionType = "volume.remove"
	ActionConfigRemove  ActionType = "config.remove"
	ActionSecretRemove  ActionType = "secret.remove"

	// ActionComposeDigestRefresh re-resolves one Compose service's tag against its registry by
	// running the pinned Compose plugin on the owning node. It is its own action rather than a
	// variant of service.image_digest_refresh: the Swarm one is a spec update the daemon
	// reconciles, this one is a bounded child process with a preflight, a postcondition and a
	// terminal state of its own -- and the two share neither their target vocabulary nor their
	// time budget.
	ActionComposeDigestRefresh ActionType = "compose.image_digest_refresh"
)

// ActionStatus is the outcome of an action reported in action.result.
type ActionStatus string

const (
	ActionStatusSuccess ActionStatus = "success"
	ActionStatusFailure ActionStatus = "failure"
	ActionStatusPartial ActionStatus = "partial"
)

// ErrorCode classifies wire-level errors.
type ErrorCode string

const (
	ErrorCodeDockerUnavailable    ErrorCode = "docker_unavailable"
	ErrorCodeNotFound             ErrorCode = "not_found"
	ErrorCodeConflict             ErrorCode = "conflict"
	ErrorCodeInternal             ErrorCode = "internal"
	ErrorCodeLogDriverUnsupported ErrorCode = "log_driver_unsupported"
	ErrorCodeTooLarge             ErrorCode = "too_large"
	ErrorCodeTimeout              ErrorCode = "timeout"
	// ErrorCodeTooManyStreams ends a log stream the agent refused to start because it already
	// serves as many readers of the same source as it allows.
	ErrorCodeTooManyStreams   ErrorCode = "too_many_streams"
	ErrorCodeShellNotFound    ErrorCode = "shell_not_found"
	ErrorCodeTerminalDisabled ErrorCode = "terminal_disabled"
	// ErrorCodeRemovalUnsupported reports a resource Runhold does not support removing -- a plugin
	// driver, an unrecognized scope, one of Docker's predefined networks. Distinct from
	// ErrorCodeInternal because nothing went wrong and nothing was attempted: the answer is a
	// policy decision the UI shows verbatim, and retrying it will never help.
	ErrorCodeRemovalUnsupported ErrorCode = "removal_unsupported"
	// ErrorCodeServiceUpdateUnsupported reports a service restart or digest refresh refused before
	// anything was sent, because the update would change what the service declares -- today, a
	// spec that still attaches networks through the deprecated top-level field. Its own code for
	// the same reason as ErrorCodeRemovalUnsupported: nothing was attempted, and retrying will
	// not help until the service is redeployed.
	ErrorCodeServiceUpdateUnsupported ErrorCode = "service_update_unsupported"
	// ErrorCodeServiceLogsUnsupported ends a service log stream for a service whose spec has no
	// container -- a plugin or network-attachment runtime -- so there is no log to read at all.
	ErrorCodeServiceLogsUnsupported ErrorCode = "service_logs_unsupported"
)

// Envelope is the top-level JSON wrapper for all controller↔agent messages.
type Envelope struct {
	Type    MessageType     `json:"type"`
	ID      string          `json:"id"`
	TS      time.Time       `json:"ts"`
	Payload json.RawMessage `json:"payload,omitempty"`
}

// HelloPayload carries agent identity at connect time.
type HelloPayload struct {
	Hostname        string `json:"hostname"`
	OS              string `json:"os"`
	Arch            string `json:"arch"`
	EngineVersion   string `json:"engineVersion"`
	SwarmRole       string `json:"swarmRole"`
	DockerAvailable bool   `json:"dockerAvailable"`
	DockerError     string `json:"dockerError,omitempty"`
	// SelfNodeID is this agent's own Swarm node ID (dockerclient.EngineInfo.SwarmNodeID), reported
	// so the controller can bind this agent to the node it runs on without trusting the reporting
	// agent's identity as itself an authority claim over that binding — see
	// internal/transport/hub/node_binding.go and docs/features/data-model.md "Inventory
	// completeness". "" on a non-Swarm host. Distinguishing "non-Swarm" from "Docker unavailable"
	// (and therefore node ID unknown) relies on DockerAvailable, never on SelfNodeID alone.
	SelfNodeID string `json:"selfNodeId,omitempty"`
	// ProtocolVersion is what this agent build says it speaks. It exists so "this agent will never
	// report Compose capability" is something an agent *says* rather than something the controller
	// infers from an omission: an absent capability object means one thing on a pre-v0.6 agent
	// (permanently unsupported, upgrade it) and something else entirely on a v0.6 one (not reported
	// yet, resolves on its own), and those two must never be shown as the same state. 0 — the value
	// a pre-v0.6 agent's Hello decodes to — means exactly "predates this field".
	ProtocolVersion int `json:"protocolVersion,omitempty"`
	// Version is the Runhold build this agent binary is (internal/buildinfo.Version). It names the
	// binary, where ProtocolVersion names the messages it speaks; the console compares it with the
	// controller's own build. "" from an agent that predates the field.
	Version string `json:"version,omitempty"`
}

// ProtocolVersion is the protocol version this build's agent advertises in Hello.
const ProtocolVersion = 4

// ProtocolVersionComposeCapability is the lowest protocol version whose agent reports Compose
// capability at all. Below it, an absent report is permanent and the answer is to upgrade the agent.
const ProtocolVersionComposeCapability = 1

// ProtocolVersionComposeDeclarations is the lowest protocol version whose agent publishes what its
// Compose projects declare. It is named separately from the capability version, though both are 1
// today, because the two are read for different decisions: capability decides whether refresh is
// offered, while this decides whether an agent that has said nothing is an agent with nothing to
// say -- and reading one as the other is how every network on a node ends up unknown over a report
// that build never sends.
const ProtocolVersionComposeDeclarations = 1

// ProtocolVersionPingPong is the lowest protocol version whose agent answers the controller's
// liveness ping with a pong.
//
// The controller must not read silence from a lower version as a liveness failure: this protocol
// requires a peer to ignore a message type it does not know (see docs/features/wire-protocol.md,
// "Message envelope"), so a pre-v0.7 agent conformantly discards `ping` — and closing its socket
// for it would put every not-yet-upgraded agent in a permanent disconnect loop for the whole of a
// controller-first upgrade. A Hello that predates the ProtocolVersion field decodes to 0, which is
// below this and therefore also not probed.
const ProtocolVersionPingPong = 2

// ProtocolVersionAgentLogs is the lowest protocol version whose agent can stream its own logs
// (ActionAgentLogsStart). The controller checks it against the live session's Hello before it
// dispatches, because a lower-version agent would conformantly ignore the unknown action and the
// browser would wait on a stream that never starts.
const ProtocolVersionAgentLogs = 3

// ProtocolVersionServiceLogs is the lowest protocol version whose agent can stream a Swarm
// service's logs (ActionServiceLogsStart). The controller checks it against the live session's
// Hello before it dispatches, because a lower-version agent would conformantly ignore the unknown
// action and the browser would wait on a stream that never starts.
const ProtocolVersionServiceLogs = 4

// ProtocolVersionNetworkLeaderClaim is the lowest protocol version whose agent sets IsLeader on a
// network-only inventory list, sampled before and after the list call as a service list is. The
// controller lets such a list take part in the cluster-authority decision, and prune swarm-scoped
// networks, only from an agent at this version or above: a lower-version agent sends every
// network-only list with IsLeader false, and reading that as a claim would demote the confirmed
// leader on every network event its node reports, for the whole of a controller-first upgrade. Its
// full snapshots are unaffected, since those have always sampled leadership around the network list.
const ProtocolVersionNetworkLeaderClaim = 5

// HeartbeatPayload carries the agent's current Docker engine health, plus a versioned Report of
// periodically-refreshed agent facts (see AgentReport). It is sent periodically and immediately on
// any health transition.
// NOTE: v0.3+ agents always populate DockerAvailable. Pre-v0.3 agents send
// {} which decodes as DockerAvailable=false and will be marked degraded. Pre-v0.6 agents omit
// Report entirely, which decodes as the zero AgentReport (Version 0, SelfNodeID "") — callers must
// not treat that as "confirmed non-Swarm"; it means "this agent predates node-binding reporting".
type HeartbeatPayload struct {
	DockerAvailable bool        `json:"dockerAvailable"`
	DockerError     string      `json:"dockerError,omitempty"`
	Report          AgentReport `json:"report"`
}

// AgentReport is a versioned envelope for agent facts refreshed on every heartbeat, extended over
// the milestone rather than each addition becoming its own top-level HeartbeatPayload field:
// Version 1 (v0.6 Phase 2) adds SelfNodeID; Phase 5 (5.4) adds Compose capability reporting to
// this same object. AgentReportVersion is the version this build populates.
type AgentReport struct {
	Version int `json:"version"`
	// SelfNodeID mirrors HelloPayload.SelfNodeID, refreshed every heartbeat so a mid-session
	// Swarm join/leave (or Docker recovering from unavailable) updates the binding without
	// waiting for a reconnect. See HelloPayload.SelfNodeID for the empty-string/DockerAvailable
	// interaction.
	SelfNodeID string `json:"selfNodeId,omitempty"`
	// Compose is this agent's Compose refresh capability, absent when the agent has not reported it
	// yet. Absence is never read as "not supported" — that is what HelloPayload.ProtocolVersion is
	// for. Carried on the heartbeat rather than on Hello alone because capability is steady-state
	// signaling: the CLI can disappear, a file can stop being readable, and a connect-time-only
	// report would keep claiming otherwise for the life of the session.
	Compose *ComposeCapability `json:"compose,omitempty"`
	// Disk is this host's most recent disk reading, absent when the agent has not sampled one yet
	// or was configured not to. Absence means "no reading", never "no disk pressure".
	//
	// It rides the agent's own heartbeat rather than a node record because a node record comes from
	// a Swarm manager listing the whole cluster: the manager can report that a node exists and what
	// Docker thinks of it, but it cannot see that node's filesystem. The agent on the machine is
	// the only party that can answer, and a host running no Swarm has no node record at all.
	Disk *DiskTelemetry `json:"disk,omitempty"`
}

// AgentReportVersion is the current AgentReport schema version populated by this build's agent.
// Version 1 (v0.6 Phase 2) added SelfNodeID and Compose capability; version 2 (v0.7 §7.4) adds
// Disk. The version is not a gate on Disk — an absent reading is absent whatever the version says —
// it records which build produced the report.
const AgentReportVersion = 2

// AgentReportVersionNodeBinding is the report version from which SelfNodeID means what it says.
//
// Below it — a pre-v0.6 agent, whose omitted Report decodes to the zero value — an empty SelfNodeID
// is "this agent does not report node bindings", not "this host is not in a Swarm", and binding on
// it would unbind a Swarm node during a rolling upgrade. Gated on its own constant rather than on
// AgentReportVersion, because every later version still reports the field: comparing against
// whatever this build happens to populate would silently stop honoring the reports of every agent
// one version behind the controller.
const AgentReportVersionNodeBinding = 1

// DiskTelemetry is one reading of a host's disk, taken by the agent running on it.
//
// Available is the honest "could this be measured" flag, and it is not decoration: the agent
// typically runs in a container, and Docker's data root is frequently not mounted into it. A
// reading that could not be taken is reported as unavailable rather than as zero bytes, which would
// render as a disk that is either entirely full or entirely empty depending on which field a reader
// picked up.
type DiskTelemetry struct {
	// Available is false when no reading could be taken. Every byte field is meaningless then.
	Available bool `json:"available"`
	// DockerRootDir is the path the reading was taken at, reported even when it could not be taken:
	// "cannot see /var/lib/docker" tells an operator what to mount, "cannot see" does not.
	DockerRootDir string `json:"dockerRootDir,omitempty"`
	// TotalBytes and UsedBytes describe the filesystem holding DockerRootDir, not Docker's own
	// accounting: what fills a disk is everything on it, and an operator about to be paged cares
	// about the filesystem rather than about Docker's share of it.
	TotalBytes int64 `json:"totalBytes,omitempty"`
	UsedBytes  int64 `json:"usedBytes,omitempty"`
	// Reclaimable is what a prune would actually free, split by category so a reader can say which
	// prune would free it. Absent when the engine did not answer, which is a different fact from
	// zero: zero means a prune would free nothing, absent means nobody knows.
	//
	// Independent of Available: the two halves come from different sources -- the filesystem and the
	// engine -- and either can answer when the other cannot.
	Reclaimable *ReclaimableBytes `json:"reclaimable,omitempty"`
	// CollectedAt is when the sample was taken, which is not when the heartbeat carrying it was
	// sent: sampling has its own cadence (telemetry.disk_interval), so the same reading rides
	// several heartbeats and a reader must be able to tell how old it is.
	CollectedAt time.Time `json:"collectedAt"`
}

// ReclaimableBytes is what each prune category would free on a host, as `docker system df` reports
// it. Zero within a present object is a real answer -- that category would free nothing -- which is
// why the categories are plain integers and it is the whole object that goes absent when the engine
// could not be asked.
//
// Volumes is a lower bound and may be older than the rest. It counts the unused volumes whose size
// the engine reported -- a volume it could not size, typically one of a non-local driver, is left
// out rather than counted as nothing -- and it is measured on its own slower cadence
// (telemetry.volume_interval), so it is at most that old when the sample is taken. A present object
// always carries a measured volume figure: when the agent has none, the whole object is absent.
type ReclaimableBytes struct {
	Images     int64 `json:"images"`
	Containers int64 `json:"containers"`
	Volumes    int64 `json:"volumes"`
	BuildCache int64 `json:"buildCache"`
}

// Total is the sum of every category — what a full prune would free.
func (r ReclaimableBytes) Total() int64 {
	return r.Images + r.Containers + r.Volumes + r.BuildCache
}

// ComposeCapability is what an agent can currently do about Compose refresh.
//
// Two different scopes live here on purpose, because collapsing them would force a lie. Capability
// is per project — it answers "can this agent run a refresh for this project at all", from the CLI,
// the configuration, and the path-identity proof. Credentials are per registry — one project
// routinely mixes public and private images, so a single per-project flag could not express which
// of its services the agent can actually pull without being wrong about the others.
type ComposeCapability struct {
	// Version is the schema version of this object; ComposeCapabilityVersion is what this build
	// populates.
	Version int `json:"version"`
	// CLIVersion is the Compose plugin version the agent can actually invoke, empty when it cannot
	// invoke one.
	CLIVersion string `json:"cliVersion,omitempty"`
	// CLIReason says why no CLI version could be obtained, empty when one was. It lives at the top
	// level rather than only in each project's Reason because it is a fact about the agent, and an
	// agent with no Compose projects configured has no project entry to carry it -- which is
	// exactly the default image, whose whole answer would otherwise be an empty CLIVersion.
	CLIReason string `json:"cliReason,omitempty"`
	// Projects is one entry per configured Compose project.
	Projects []ComposeProjectCapability `json:"projects,omitempty"`
	// CapabilityComplete is false when Projects is not the whole set. A truncated set that read as
	// authoritative would deny refresh for a project the agent can in fact refresh, so an
	// incomplete report is never treated as authoritative at all.
	CapabilityComplete bool `json:"capabilityComplete"`
	// CapabilityIncompleteReason says why, bounded like every other reason here.
	CapabilityIncompleteReason string `json:"capabilityIncompleteReason,omitempty"`
	// CredentialHosts are the normalized registry hosts the agent holds credentials for — host
	// names only. No secret material and no usernames cross this boundary, so the controller can
	// decide whether a pull is possible without ever learning what the credential is.
	CredentialHosts []string `json:"credentialHosts,omitempty"`
	// CredentialsComplete is false when CredentialHosts is not the whole set. Same reasoning as
	// CapabilityComplete, and worse in effect: a silently truncated host set would deny a registry
	// the agent has a credential for, which reads as a configuration error nobody made.
	CredentialsComplete bool `json:"credentialsComplete"`
	// CredentialsIncompleteReason says why.
	CredentialsIncompleteReason string `json:"credentialsIncompleteReason,omitempty"`
}

// ComposeProjectCapability is one project's answer.
//
// Reason carries only project-scoped causes — no CLI, unreadable file, unprovable path identity, a
// project shape the scanner refuses. A missing registry credential is never a reason here: it is a
// property of one workload's image, and reporting it per project would mark a whole project
// ineligible over one private image among many.
type ComposeProjectCapability struct {
	ProjectName     string `json:"projectName"`
	RefreshEligible bool   `json:"refreshEligible"`
	Reason          string `json:"reason,omitempty"`
	// Invocation is what this agent would run the project with, absent only the service and its
	// instance count — which belong to a workload rather than to a project.
	//
	// Reported rather than assumed because only the agent knows it: the plugin's pinned path, the
	// project's working directory, its config and env files, its profiles. A controller rendering
	// an approximation would show an operator a command that is not the one being authorized,
	// which is worse than showing none — a dangerous-action preflight is only worth anything if
	// the thing described is the thing that happens.
	Invocation *ComposeProjectInvocation `json:"invocation,omitempty"`
}

// ComposeProjectInvocation is the project half of a refresh command.
//
// Paths, not a rendered string: the controller renders the command through the same argv builder
// the child process is started with, so the two cannot drift. A rendered string would have to be
// re-parsed to be extended with the service and count, and re-parsing an argv is how a quoted path
// becomes two arguments.
type ComposeProjectInvocation struct {
	// Plugin is the absolute path of the pinned Compose plugin this agent would execute.
	Plugin string `json:"plugin"`
	// WorkingDir is the project directory; ConfigFiles and EnvFiles are relative to it, as the
	// agent's own configuration stores them.
	WorkingDir  string   `json:"workingDir"`
	ConfigFiles []string `json:"configFiles,omitempty"`
	EnvFiles    []string `json:"envFiles,omitempty"`
	Profiles    []string `json:"profiles,omitempty"`
}

// ComposeCapabilityVersion is the current ComposeCapability schema version populated by this build.
const ComposeCapabilityVersion = 1

// ComposeProjectsSnapshot is everything an agent's configured Compose projects declare.
//
// It carries no agent or session identity. The hub injects both from the authenticated connection,
// as it does everywhere else: an agent must not be able to assert which agent it is, or which
// session its statement belongs to, because either would let one connection overwrite another's.
//
// Declarations are project-level on purpose. `config --hash` cannot yield per-service membership,
// and the only way to get exact per-service edges is to render the full config — which resolves
// environment values and secrets Runhold has no business reading. So a declared network or volume
// is reported as used by *the project*, without claiming which service uses it. That over-reports
// in-use and can never report a false safe-to-remove, which is the direction that matters.
type ComposeProjectsSnapshot struct {
	// Version is the schema version of this object; ComposeProjectsSnapshotVersion is what this
	// build populates. A version this controller does not understand is refused rather than
	// reinterpreted.
	Version int `json:"version"`
	// Generation increases monotonically within one connection and never repeats, so a snapshot
	// that arrives out of order can be discarded rather than resurrecting a stale project set.
	// It is meaningful only within the session that produced it.
	Generation int64 `json:"generation"`
	// CollectedAt is when the agent gathered this set.
	CollectedAt time.Time `json:"collectedAt"`
	// Complete is whether Projects is the agent's whole project set. A complete snapshot replaces
	// what the agent said before, so a vanished project disappears by absence. An incomplete one
	// marks coverage unknown and deletes nothing: an acquisition that failed halfway must never be
	// read as "these projects no longer exist".
	Complete bool `json:"complete"`
	// IncompleteReason says why, bounded like every other reason on this wire.
	IncompleteReason string `json:"incompleteReason,omitempty"`
	// Projects is one entry per configured project the agent could enumerate.
	Projects []ComposeProjectDeclarations `json:"projects,omitempty"`
}

// ComposeProjectDeclarations is what one project declares, as the Compose CLI reports it.
//
// The network and volume entries are Compose's *logical model keys*, not Docker resource names.
// Compose maps a key to a real name by prefixing the project — except for a `name:` or `external:`
// resource, where it does not — so a consumer must match these through the Compose labels on the
// real resources and never by assuming a name.
type ComposeProjectDeclarations struct {
	Project     string   `json:"project"`
	Services    []string `json:"services,omitempty"`
	NetworkKeys []string `json:"networkKeys,omitempty"`
	VolumeKeys  []string `json:"volumeKeys,omitempty"`
}

// ComposeProjectsSnapshotVersion is the current ComposeProjectsSnapshot schema version populated by
// this build.
const ComposeProjectsSnapshotVersion = 1

// NodeRecord carries a single Swarm node's state in an inventory snapshot.
type NodeRecord struct {
	NodeID        string            `json:"nodeId"`
	Hostname      string            `json:"hostname"`
	Role          string            `json:"role"`
	Availability  string            `json:"availability"`
	Status        string            `json:"status"`
	ManagerStatus string            `json:"managerStatus"`
	EngineVersion string            `json:"engineVersion"`
	OS            string            `json:"os"`
	Arch          string            `json:"arch"`
	Addr          string            `json:"addr"`
	Labels        map[string]string `json:"labels"`
	CPUCount      int64             `json:"cpuCount"`
	MemBytes      int64             `json:"memBytes"`
	CollectedAt   string            `json:"collectedAt"` // RFC 3339 UTC
	Version       int64             `json:"version"`     // Swarm raft object version; see dockerclient.ServiceInfo.Version
}

// PingPayload carries the controller's send time on a liveness ping, and is echoed back verbatim in
// the matching pong.
//
// SentAt is informational — round-trip timing for logs and future diagnostics. Liveness itself is
// decided from the envelope ID and the arrival time of the pong on the controller side, never from
// a timestamp the peer could restate: a clock the controller does not own is not evidence about
// when anything happened.
type PingPayload struct {
	SentAt time.Time `json:"sentAt"`
}

// ErrorPayload carries a structured error description.
type ErrorPayload struct {
	Code    ErrorCode `json:"code"`
	Message string    `json:"message"`
}
