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

package audit

import (
	"bytes"
	"encoding/json"
	"regexp"

	"github.com/leinardi/runhold/internal/image"
)

// An Outcome says what an audited operation actually did, in a form the console can render as a
// phrase ("reclaimed 1.84 GB", "no change · digest current", "401 Unauthorized · token expired").
//
// It is structured, never prose. Two reasons, and both are load-bearing:
//
//   - The console is localized and @intlify/vue-i18n/no-dynamic-keys is an error, so every phrase
//     is assembled by an explicit switch in the frontend. English stored here could not be
//     translated.
//   - With only enums, counts, bytes, digests and hostnames stored, there is nothing in the column
//     to redact. Free text from an agent or a registry is exactly what leaks credentials, and the
//     way to keep it out is to have nowhere to put it.
//
// Two fields are therefore forbidden by construction, and neither may ever be copied into an arm:
//
//   - wire.ComposeRefreshResult.Detail — prose the agent built. Store the determination, not its
//     English.
//   - the return of maintenance's registryFailureDetail — for checkmodel.StateNoCredential it
//     returns the engine's FailureReason verbatim, which is arbitrary text that can name a registry
//     URL. Store the checkmodel.State* slug instead, which is already a closed vocabulary, and
//     derive RegistryHost from the parsed image reference, never from failure text.
type Outcome struct {
	Kind      OutcomeKind       `json:"kind"`
	Lifecycle *LifecycleOutcome `json:"lifecycle,omitempty"`
	Digest    *DigestOutcome    `json:"digest,omitempty"`
	Prune     *PruneOutcome     `json:"prune,omitempty"`
	Run       *RunOutcome       `json:"run,omitempty"`
	Reason    *ReasonOutcome    `json:"reason,omitempty"`
	Terminal  *TerminalOutcome  `json:"terminal,omitempty"`
	Error     *ErrorOutcome     `json:"error,omitempty"`
}

// OutcomeKind discriminates the arms. The kind describes *what happened*, never which action was
// dispatched: a container.remove that times out is an error outcome, not a lifecycle one.
type OutcomeKind string

const (
	KindLifecycle OutcomeKind = "lifecycle"
	KindDigest    OutcomeKind = "digest"
	KindPrune     OutcomeKind = "prune"
	KindRun       OutcomeKind = "run"
	KindReason    OutcomeKind = "reason"
	KindTerminal  OutcomeKind = "terminal"
	KindError     OutcomeKind = "error"
)

// LifecycleOutcome describes a restart, stop or removal that took effect —
// "removed stopped container", "rolling restart", "removed network".
type LifecycleOutcome struct {
	Op         LifecycleOp   `json:"op"`
	ObjectKind TargetType    `json:"objectKind"`
	PriorState PriorState    `json:"priorState,omitempty"`
	Mode       LifecycleMode `json:"mode,omitempty"`
}

// LifecycleOp is what was done to the object.
type LifecycleOp string

const (
	LifecycleRestart LifecycleOp = "restart"
	LifecycleStop    LifecycleOp = "stop"
	LifecycleRemove  LifecycleOp = "remove"
)

// LifecycleMode distinguishes a Swarm rolling restart from a forced one. Empty where the
// distinction does not apply.
type LifecycleMode string

const (
	ModeRolling LifecycleMode = "rolling"
	ModeForced  LifecycleMode = "forced"
)

// PriorState is the state the object was in before the operation, so the record can say what was
// removed rather than only that something was. Docker's own container states plus "stopped" (the
// inventory's own word for a container that is not running) and "unknown".
type PriorState string

const (
	PriorCreated    PriorState = "created"
	PriorRunning    PriorState = "running"
	PriorPaused     PriorState = "paused"
	PriorRestarting PriorState = "restarting"
	PriorRemoving   PriorState = "removing"
	PriorExited     PriorState = "exited"
	PriorDead       PriorState = "dead"
	PriorStopped    PriorState = "stopped"
	PriorUnknown    PriorState = "unknown"
)

// Lifecycle builds the outcome for a restart, stop or removal that took effect.
//
// Called before dispatch, from the inventory row the handler already read: it is what the caller
// knows to be true if the agent reports plain success. It describes an intention until then, which
// is why the dispatcher discards it on a timeout and on a failure — those are error outcomes, and
// the object's prior state is no longer something this record can claim.
//
// prior and mode are each optional; pass the empty value where the distinction does not apply. A
// network has no runtime state, and only a Swarm service restarts in a mode.
func Lifecycle(op LifecycleOp, kind TargetType, prior PriorState, mode LifecycleMode) *Outcome {
	return &Outcome{
		Kind: KindLifecycle,
		Lifecycle: &LifecycleOutcome{
			Op:         op,
			ObjectKind: kind,
			PriorState: prior,
			Mode:       mode,
		},
	}
}

// PriorStateOf maps a container inventory row's status onto the closed PriorState vocabulary.
//
// The inventory stores Docker's own state word (dockerclient.ContainerInfo.Status is the list
// response's State), so the mapping is one to one. Anything else — an empty status, a word a newer
// daemon introduced — is PriorUnknown rather than passed through: an outcome that fails validation
// is stored as NULL, which would lose the whole record of what was removed over one unfamiliar
// word.
func PriorStateOf(status string) PriorState {
	state := PriorState(status)
	if _, ok := priorStates[state]; ok {
		return state
	}

	return PriorUnknown
}

// DigestOutcome describes a same-reference digest refresh —
// "updated sha256:8be4… → sha256:e210…", "no change · digest current".
type DigestOutcome struct {
	Change    DigestChange     `json:"change"`
	From      string           `json:"from,omitempty"`
	To        string           `json:"to,omitempty"`
	Instances *DigestInstances `json:"instances,omitempty"`
}

// DigestRefresh builds the outcome for a same-reference digest refresh, keeping only digests of
// the shape a stored outcome may carry.
//
// A digest that is not sha256 followed by 64 lowercase hex characters is dropped rather than
// stored: the arm is optional, so a refresh with no readable digest still renders its verdict,
// while one malformed value would fail validation and take the whole phrase down to NULL with it.
func DigestRefresh(
	change DigestChange,
	before, after string,
	instances *DigestInstances,
) *Outcome {
	return &Outcome{
		Kind: KindDigest,
		Digest: &DigestOutcome{
			Change:    change,
			From:      storableDigest(before),
			To:        storableDigest(after),
			Instances: instances,
		},
	}
}

// storableDigest returns the bare form of val when that is a digest this package may store, and
// empty otherwise. A repo digest (repo@sha256:...) is the same image as its bare digest — it is how
// a Compose agent reports what its containers run — so it is stored bare rather than dropped as
// unreadable.
func storableDigest(val string) string {
	bare := image.DigestOf(val)
	if digestPattern.MatchString(bare) {
		return bare
	}

	return ""
}

// DigestChange is the verdict a refresh reached.
type DigestChange string

const (
	// DigestRefreshed means the running digest moved.
	DigestRefreshed DigestChange = "refreshed"
	// DigestUnchanged means the reference already resolved to what was running.
	DigestUnchanged DigestChange = "unchanged"
	// DigestMixed means the instances did not end on one digest.
	DigestMixed DigestChange = "mixed"
	// DigestUnknown means the digest after the refresh could not be read.
	DigestUnknown DigestChange = "unknown"
)

// DigestInstances counts the Compose instances a refresh covered.
type DigestInstances struct {
	Total     int64 `json:"total"`
	Refreshed int64 `json:"refreshed"`
	Settled   int64 `json:"settled"`
}

// PruneOutcome describes what a prune reclaimed — "reclaimed 1.84 GB · 12 containers",
// "nothing to prune". Per-category counts are the five categories a prune policy can enable.
type PruneOutcome struct {
	DryRun           bool  `json:"dryRun,omitempty"`
	ReclaimedBytes   int64 `json:"reclaimedBytes"`
	Removed          int64 `json:"removed"`
	Containers       int64 `json:"containers,omitempty"`
	Networks         int64 `json:"networks,omitempty"`
	Images           int64 `json:"images,omitempty"`
	BuildCache       int64 `json:"buildCache,omitempty"`
	Volumes          int64 `json:"volumes,omitempty"`
	ProtectedSkipped int64 `json:"protectedSkipped,omitempty"`
}

// RunOutcome describes a maintenance job run — "4 scanned · 1 updated · 3 skipped".
type RunOutcome struct {
	DryRun  bool  `json:"dryRun,omitempty"`
	Scanned int64 `json:"scanned"`
	Updated int64 `json:"updated"`
	Skipped int64 `json:"skipped"`
	Failed  int64 `json:"failed"`
}

// ReasonOutcome describes something Runhold decided not to do, or a decision about a target that
// changed — "skipped: registry auth failed", "protect labels overridden".
type ReasonOutcome struct {
	Phase        ReasonPhase `json:"phase"`
	Reason       ReasonSlug  `json:"reason"`
	RegistryHost string      `json:"registryHost,omitempty"`
}

// ReasonPhase supplies the sentence's prefix: where in the operation the decision was reached.
type ReasonPhase string

const (
	// PhasePreflight is a refusal the agent reached before changing anything.
	PhasePreflight ReasonPhase = "preflight"
	// PhasePolicy is a decision Runhold's own policy reached before dispatching.
	PhasePolicy ReasonPhase = "policy"
	// PhaseBlocked is a target a guard declined to act on.
	PhaseBlocked ReasonPhase = "blocked"
	// PhaseCleared is a previously blocking condition an operator lifted.
	PhaseCleared ReasonPhase = "cleared"
)

// TerminalOutcome describes a step in a terminal session's life — "session accepted on pollux",
// "ended after 4m · exit 0".
//
// Custom says only *that* a command other than the configured default shells was asked for. The
// command text and the shell name are never carried here: the command stays in PrevState, which
// never reaches the API, and the controller does not know the resolved shell in any case — it
// stores the candidate list.
type TerminalOutcome struct {
	Event      TerminalEvent `json:"event"`
	Node       string        `json:"node,omitempty"`
	Custom     bool          `json:"custom,omitempty"`
	Takeover   bool          `json:"takeover,omitempty"`
	DurationMs int64         `json:"durationMs,omitempty"`
	ExitCode   *int64        `json:"exitCode,omitempty"`
	EndReason  EndReason     `json:"endReason,omitempty"`
	// ProcessOutcome is what became of the exec process, on an end record. Unlike ExitCode, it says
	// so even when the answer is that nobody knows.
	ProcessOutcome ProcessOutcome `json:"processOutcome,omitempty"`
}

// TerminalEvent is which step of the session this record is.
//
// TerminalStart means the controller accepted the session — it is written before anything is
// dispatched, so it never means a shell was resolved or opened.
type TerminalEvent string

const (
	TerminalStart        TerminalEvent = "start"
	TerminalAttach       TerminalEvent = "attach"
	TerminalDetach       TerminalEvent = "detach"
	TerminalEndRequested TerminalEvent = "end_requested"
	TerminalEnd          TerminalEvent = "end"
)

// HostOrEmpty returns name when it is a host this package may store, and empty otherwise.
//
// A caller reads a hostname out of the inventory, where nothing guarantees its shape, and one that
// does not look like a host would fail validation and take the whole outcome to NULL. Dropping the
// name costs a word in the phrase; storing it costs the record.
func HostOrEmpty(name string) string {
	if validHost(name) {
		return name
	}

	return ""
}

// EndReasonOf maps a session's end reason onto the closed vocabulary, and returns empty for
// anything this package cannot name.
//
// The terminal package's reasons are protocol values with the same spellings, but one of them is
// whatever cause the caller that ended the session supplied. Empty is a field the phrase can do
// without; an unknown value would fail validation and take the duration and the exit code with it.
func EndReasonOf(reason string) EndReason {
	end := EndReason(reason)
	if _, ok := endReasons[end]; ok {
		return end
	}

	return ""
}

// EndReason mirrors internal/terminal's own session end reasons.
type EndReason string

const (
	EndClientDisconnected EndReason = "client_disconnected"
	EndReadDeadline       EndReason = "read_deadline"
	EndSlowClient         EndReason = "slow_client"
	EndSuperseded         EndReason = "superseded"
	EndIdleTimeout        EndReason = "idle_timeout"
	EndLifetimeExceeded   EndReason = "lifetime_exceeded"
	EndStartTimeout       EndReason = "start_timeout"
	EndStartFailed        EndReason = "start_failed"
	EndControllerShutdown EndReason = "controller_shutdown"
	EndControllerOverrun  EndReason = "controller_overrun"
	EndEndedByOperator    EndReason = "ended_by_operator"
	EndAgentDisconnected  EndReason = "agent_disconnected"
	EndAgentStopped       EndReason = "stopped"
)

// ProcessOutcome mirrors wire.ProcessOutcome: what the agent established about a terminal
// session's process when the session ended.
type ProcessOutcome string

const (
	ProcessExited     ProcessOutcome = "exited"
	ProcessRunning    ProcessOutcome = "running"
	ProcessUnknown    ProcessOutcome = "unknown"
	ProcessNotStarted ProcessOutcome = "not_started"
)

// ProcessOutcomeOf maps an agent's reported outcome onto the closed vocabulary. Anything it cannot
// name is unknown — the empty value an older agent sends included: that agent said nothing about
// the process, and reading its silence as exited or running would claim what it never did.
func ProcessOutcomeOf(outcome string) ProcessOutcome {
	process := ProcessOutcome(outcome)
	if _, ok := processOutcomes[process]; ok {
		return process
	}

	return ProcessUnknown
}

// ErrorOutcome describes an operation that did not reach its intent — "timed out — outcome
// unknown", "401 Unauthorized · registry auth failed".
//
// Code is allowlisted rather than taken as given: wire.ErrorCode is a bare string type, so a code
// decoded from an agent's answer can hold arbitrary prose or a credential regardless of the
// constant set declared beside it.
type ErrorOutcome struct {
	Code   ErrorCode  `json:"code"`
	Status int64      `json:"status,omitempty"`
	Reason ReasonSlug `json:"reason,omitempty"`
}

// ErrorCode is the closed error vocabulary an outcome may carry: every wire.ErrorCode an agent can
// report, plus the codes the controller decides on its own when no agent answer settles the
// operation.
type ErrorCode string

const (
	// ErrDockerUnavailable and the eleven codes after it are what an agent can report: they mirror
	// the wire.ErrorCode constants one for one.
	ErrDockerUnavailable        ErrorCode = "docker_unavailable"
	ErrNotFound                 ErrorCode = "not_found"
	ErrConflict                 ErrorCode = "conflict"
	ErrInternal                 ErrorCode = "internal"
	ErrLogDriverUnsupported     ErrorCode = "log_driver_unsupported"
	ErrTooLarge                 ErrorCode = "too_large"
	ErrTimeoutReported          ErrorCode = "timeout"
	ErrTooManyStreams           ErrorCode = "too_many_streams"
	ErrShellNotFound            ErrorCode = "shell_not_found"
	ErrTerminalDisabled         ErrorCode = "terminal_disabled"
	ErrRemovalUnsupported       ErrorCode = "removal_unsupported"
	ErrServiceUpdateUnsupported ErrorCode = "service_update_unsupported"

	// ErrCanceled and the six codes after it are decided by the controller, when no agent answer
	// settles the operation.
	//
	// ErrCanceled means the dispatch context ended; ErrAgentDisconnected that the agent's session
	// ended after the action was sent and before it answered; ErrSendFailed that the message never
	// left;
	// ErrOrphaned that the sweep settled an intent nobody ever answered; ErrRunFailed that a
	// maintenance run itself failed; ErrUnrecognizedStatus that the agent answered with a status
	// this controller cannot read; ErrMalformedPayload that the answer's payload could not be
	// decoded — which is an outcome Runhold does not have rather than one it can describe.
	ErrCanceled           ErrorCode = "canceled"
	ErrAgentDisconnected  ErrorCode = "agent_disconnected"
	ErrSendFailed         ErrorCode = "send_failed"
	ErrOrphaned           ErrorCode = "orphaned"
	ErrRunFailed          ErrorCode = "run_failed"
	ErrUnrecognizedStatus ErrorCode = "unrecognized_status"
	ErrMalformedPayload   ErrorCode = "malformed_payload"
)

// ReasonSlug is the closed vocabulary a reason or an error may name. It is the union of three
// sources, each already a closed set where it lives:
//
//   - the Compose refusal reasons (internal/composecli's Reason constants), which is what a
//     preflight can refuse with;
//   - the image-check states (internal/imagecheck/checkmodel's State constants), which is what a
//     registry answer amounts to — stored instead of the free-text failure detail beside it;
//   - the controller's own pre-dispatch decisions, which no other package names.
//
// They share one type because the console renders them all the same way: a key where one exists,
// and a generic "reason: <slug>" line where one does not. A slug this package does not name makes
// the outcome invalid, which is what keeps agent-supplied text out.
type ReasonSlug string

const (
	// ReasonBindingMismatch and the slugs up to ReasonDaemonEndpointUnsupported are the Compose
	// preflight refusals — internal/composecli's Reason constants.
	ReasonBindingMismatch            ReasonSlug = "binding-mismatch"
	ReasonCLIUnavailable             ReasonSlug = "compose-cli-unavailable"
	ReasonNoCredential               ReasonSlug = "no-registry-credential"
	ReasonProjectUnsupported         ReasonSlug = "project-shape-unsupported"
	ReasonFilesUnreadable            ReasonSlug = "project-files-unreadable"
	ReasonPathIdentityUnproven       ReasonSlug = "path-identity-unproven"
	ReasonNoInstances                ReasonSlug = "no-instances"
	ReasonProjectNotConfigured       ReasonSlug = "project-not-configured"
	ReasonNoTargetService            ReasonSlug = "no-target-service"
	ReasonOneOff                     ReasonSlug = "one-off-container"
	ReasonAmbiguousInstances         ReasonSlug = "ambiguous-container-numbering"
	ReasonNotAllRunning              ReasonSlug = "instances-not-all-running"
	ReasonDigestUnreadable           ReasonSlug = "image-digest-unreadable"
	ReasonResourceIdentityUnprovable ReasonSlug = "resource-identity-unprovable"
	ReasonInstancesChanged           ReasonSlug = "instances-changed"
	ReasonMixedImages                ReasonSlug = "instances-run-different-images"
	ReasonImageMismatch              ReasonSlug = "image-reference-mismatch"
	ReasonServiceNotDeclared         ReasonSlug = "service-not-declared"
	ReasonConfigHashDrift            ReasonSlug = "config-hash-drift"
	ReasonDeclaredResourceMissing    ReasonSlug = "declared-resource-missing"
	ReasonCLIFailed                  ReasonSlug = "compose-cli-failed"
	ReasonRefreshInFlight            ReasonSlug = "refresh-in-flight"
	ReasonDaemonEndpointUnsupported  ReasonSlug = "daemon-endpoint-unsupported"

	// ReasonCurrent and the slugs up to ReasonNoCredentialSet are the image-check states —
	// internal/imagecheck/checkmodel's State constants.
	ReasonCurrent          ReasonSlug = "current"
	ReasonUpdateAvailable  ReasonSlug = "update-available"
	ReasonPinned           ReasonSlug = "pinned"
	ReasonSemverPinned     ReasonSlug = "semver-pinned"
	ReasonMonitor          ReasonSlug = "monitor"
	ReasonAuthFailed       ReasonSlug = "auth-failed"
	ReasonForbidden        ReasonSlug = "forbidden"
	ReasonRegistryError    ReasonSlug = "registry-error"
	ReasonManifestMismatch ReasonSlug = "manifest-mismatch"
	ReasonMajorAvailable   ReasonSlug = "major-available"
	ReasonNoCredentialSet  ReasonSlug = "no-credential" //nolint:gosec // state name, not a credential value

	// ReasonAgentOffline and the slugs after it are the controller's own pre-dispatch decisions,
	// which no other package names.
	ReasonAgentOffline      ReasonSlug = "agent-offline"
	ReasonQuarantined       ReasonSlug = "quarantined"
	ReasonPolicyBlocked     ReasonSlug = "policy-blocked"
	ReasonTargetBusy        ReasonSlug = "target-busy"
	ReasonDryRun            ReasonSlug = "dry-run"
	ReasonProtectOverridden ReasonSlug = "protect-labels-overridden"
	ReasonProtected         ReasonSlug = "protected"
	ReasonInstanceStopped   ReasonSlug = "instance-stopped"
	ReasonNoSinglePlatform  ReasonSlug = "no-single-platform"
	ReasonAgentIneligible   ReasonSlug = "agent-capability-ineligible"
	ReasonJobLocked         ReasonSlug = "job-locked"
	// ReasonNoImageCheck means no image check has resolved this workload's image yet, so there is
	// no state to decide from. Distinct from every checkmodel state: those are answers, this is
	// the absence of one.
	ReasonNoImageCheck ReasonSlug = "no-image-check"
	// ReasonUnknownImageState means a check resolved the image to a state this build has no name
	// for. Separate from ReasonNoImageCheck: one is an answer nobody here understands, the other is
	// the absence of an answer, and reporting the first as the second would be a lie about what the
	// registry said.
	ReasonUnknownImageState   ReasonSlug = "unknown-image-state"
	ReasonRegistryAuthFailure ReasonSlug = "registry-auth-failed"
)

// digestPattern is the only digest shape a stored outcome may carry.
//
//nolint:gochecknoglobals // compiled once, never mutated
var digestPattern = regexp.MustCompile(`^sha256:[0-9a-f]{64}$`)

// hostPattern accepts a bare hostname or a bracketed IPv6 literal, each with an optional port, and
// nothing else — no scheme, no userinfo, no path, no whitespace. A registry host is derived from a
// parsed image reference, and anything that does not look like one is a sign it came from failure
// text instead. The bracketed form is accepted because a parsed distribution reference can name one
// ("[::1]:5000").
//
//nolint:gochecknoglobals // compiled once, never mutated
var hostPattern = regexp.MustCompile(
	`^([A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]*[A-Za-z0-9])?)*` +
		`|\[[0-9A-Fa-f:.]+\])(:[0-9]{1,5})?$`,
)

//nolint:gochecknoglobals // lookup tables, compiled once, never mutated
var (
	lifecycleOps = map[LifecycleOp]struct{}{
		LifecycleRestart: {}, LifecycleStop: {}, LifecycleRemove: {},
	}
	lifecycleModes = map[LifecycleMode]struct{}{
		ModeRolling: {}, ModeForced: {},
	}
	priorStates = map[PriorState]struct{}{
		PriorCreated: {}, PriorRunning: {}, PriorPaused: {}, PriorRestarting: {},
		PriorRemoving: {}, PriorExited: {}, PriorDead: {}, PriorStopped: {}, PriorUnknown: {},
	}
	objectKinds = map[TargetType]struct{}{
		TargetService: {}, TargetContainer: {}, TargetNode: {}, TargetAgent: {},
		TargetJob: {}, TargetAgentToken: {}, TargetNetwork: {}, TargetVolume: {},
		TargetConfig: {}, TargetSecret: {}, TargetComposeService: {},
	}
	digestChanges = map[DigestChange]struct{}{
		DigestRefreshed: {}, DigestUnchanged: {}, DigestMixed: {}, DigestUnknown: {},
	}
	reasonPhases = map[ReasonPhase]struct{}{
		PhasePreflight: {}, PhasePolicy: {}, PhaseBlocked: {}, PhaseCleared: {},
	}
	terminalEvents = map[TerminalEvent]struct{}{
		TerminalStart: {}, TerminalAttach: {}, TerminalDetach: {},
		TerminalEndRequested: {}, TerminalEnd: {},
	}
	endReasons = map[EndReason]struct{}{
		EndClientDisconnected: {}, EndReadDeadline: {}, EndSlowClient: {}, EndSuperseded: {},
		EndIdleTimeout: {}, EndLifetimeExceeded: {}, EndStartTimeout: {}, EndStartFailed: {},
		EndControllerShutdown: {}, EndControllerOverrun: {}, EndEndedByOperator: {},
		EndAgentDisconnected: {}, EndAgentStopped: {},
	}
	processOutcomes = map[ProcessOutcome]struct{}{
		ProcessExited: {}, ProcessRunning: {}, ProcessUnknown: {}, ProcessNotStarted: {},
	}
	errorCodes = map[ErrorCode]struct{}{
		ErrDockerUnavailable:        {},
		ErrNotFound:                 {},
		ErrConflict:                 {},
		ErrInternal:                 {},
		ErrLogDriverUnsupported:     {},
		ErrTooLarge:                 {},
		ErrTimeoutReported:          {},
		ErrTooManyStreams:           {},
		ErrShellNotFound:            {},
		ErrTerminalDisabled:         {},
		ErrRemovalUnsupported:       {},
		ErrServiceUpdateUnsupported: {},
		ErrCanceled:                 {},
		ErrAgentDisconnected:        {},
		ErrSendFailed:               {},
		ErrOrphaned:                 {},
		ErrRunFailed:                {},
		ErrUnrecognizedStatus:       {},
		ErrMalformedPayload:         {},
	}
	reasonSlugs = map[ReasonSlug]struct{}{
		ReasonBindingMismatch:            {},
		ReasonCLIUnavailable:             {},
		ReasonNoCredential:               {},
		ReasonProjectUnsupported:         {},
		ReasonFilesUnreadable:            {},
		ReasonPathIdentityUnproven:       {},
		ReasonNoInstances:                {},
		ReasonProjectNotConfigured:       {},
		ReasonNoTargetService:            {},
		ReasonOneOff:                     {},
		ReasonAmbiguousInstances:         {},
		ReasonNotAllRunning:              {},
		ReasonDigestUnreadable:           {},
		ReasonResourceIdentityUnprovable: {},
		ReasonInstancesChanged:           {},
		ReasonMixedImages:                {},
		ReasonImageMismatch:              {},
		ReasonServiceNotDeclared:         {},
		ReasonConfigHashDrift:            {},
		ReasonDeclaredResourceMissing:    {},
		ReasonCLIFailed:                  {},
		ReasonRefreshInFlight:            {},
		ReasonDaemonEndpointUnsupported:  {},
		ReasonCurrent:                    {},
		ReasonUpdateAvailable:            {},
		ReasonPinned:                     {},
		ReasonSemverPinned:               {},
		ReasonMonitor:                    {},
		ReasonAuthFailed:                 {},
		ReasonForbidden:                  {},
		ReasonRegistryError:              {},
		ReasonManifestMismatch:           {},
		ReasonMajorAvailable:             {},
		ReasonNoCredentialSet:            {},
		ReasonAgentOffline:               {},
		ReasonQuarantined:                {},
		ReasonPolicyBlocked:              {},
		ReasonTargetBusy:                 {},
		ReasonDryRun:                     {},
		ReasonProtectOverridden:          {},
		ReasonProtected:                  {},
		ReasonInstanceStopped:            {},
		ReasonNoSinglePlatform:           {},
		ReasonAgentIneligible:            {},
		ReasonJobLocked:                  {},
		ReasonNoImageCheck:               {},
		ReasonUnknownImageState:          {},
		ReasonRegistryAuthFailure:        {},
	}
)

// ParseOutcome decodes and fully validates a stored outcome.
//
// It is the only way an outcome is ever read back, and both readers — the audit handler and the
// service timeline — go through it. Validation is semantic and total rather than a JSON well-formed
// check: json.Valid([]byte(`"secret"`)) is true, an arm that disagrees with its kind is valid JSON,
// and part of what is stored originated in an agent's answer. Anything this package cannot name
// makes the outcome invalid.
//
// An invalid outcome is omitted: ok is false, and the caller renders the row without one. It never
// fails a response — a record that cannot be read back is a missing phrase, not a broken endpoint.
func ParseOutcome(data []byte) (*Outcome, bool) {
	if len(data) == 0 {
		return nil, false
	}

	var outcome Outcome

	dec := json.NewDecoder(bytes.NewReader(data))
	dec.DisallowUnknownFields()

	err := dec.Decode(&outcome)
	if err != nil {
		return nil, false
	}

	// Trailing content would mean the column holds more than one value.
	if dec.More() {
		return nil, false
	}

	if !validOutcome(&outcome) {
		return nil, false
	}

	return &outcome, true
}

// Valid reports whether an in-memory outcome holds only values this package names — the same total
// check ParseOutcome applies to a stored one.
//
// Every write and export path gates on it, and for the same reason the read paths gate on
// ParseOutcome: part of what an outcome carries originates in an agent's answer, and wire.ErrorCode
// is a bare string type, so a code taken from one can hold arbitrary prose or a credential. An
// outcome that does not pass is dropped rather than stored, published or exported — a missing
// phrase, never a leak.
//
// A nil outcome is not valid; callers treat both the same way, by carrying nothing.
func (out *Outcome) Valid() bool {
	return out != nil && validOutcome(out)
}

// validOutcomeOrNil returns out where it validates, and nil where it does not. Every projection
// that carries an outcome off the controller goes through it.
func validOutcomeOrNil(out *Outcome) *Outcome {
	if !out.Valid() {
		return nil
	}

	return out
}

// armValidators maps each kind to the check for its own arm. A kind absent from this map is a kind
// this package does not know, which makes the outcome invalid.
//
//nolint:gochecknoglobals // lookup table, built once, never mutated
var armValidators = map[OutcomeKind]func(*Outcome) bool{
	KindLifecycle: func(out *Outcome) bool { return out.Lifecycle != nil && validLifecycle(out.Lifecycle) },
	KindDigest:    func(out *Outcome) bool { return out.Digest != nil && validDigest(out.Digest) },
	KindPrune:     func(out *Outcome) bool { return out.Prune != nil && validPrune(out.Prune) },
	KindRun:       func(out *Outcome) bool { return out.Run != nil && validRun(out.Run) },
	KindReason:    func(out *Outcome) bool { return out.Reason != nil && validReason(out.Reason) },
	KindTerminal:  func(out *Outcome) bool { return out.Terminal != nil && validTerminal(out.Terminal) },
	KindError:     func(out *Outcome) bool { return out.Error != nil && validError(out.Error) },
}

// validOutcome checks that exactly the arm named by kind is present, and that the arm itself holds
// only values this package names.
func validOutcome(outcome *Outcome) bool {
	if armsPresent(outcome) != 1 {
		return false
	}

	validate, known := armValidators[outcome.Kind]

	return known && validate(outcome)
}

// armsPresent counts the non-nil arms. Exactly one may be set: the OpenAPI schema is required-kind
// plus optional siblings and so cannot say that, which is why it is said here.
func armsPresent(outcome *Outcome) int {
	present := 0

	for _, set := range []bool{
		outcome.Lifecycle != nil, outcome.Digest != nil, outcome.Prune != nil,
		outcome.Run != nil, outcome.Reason != nil, outcome.Terminal != nil,
		outcome.Error != nil,
	} {
		if set {
			present++
		}
	}

	return present
}

func validLifecycle(arm *LifecycleOutcome) bool {
	_, opOK := lifecycleOps[arm.Op]
	_, kindOK := objectKinds[arm.ObjectKind]

	return opOK && kindOK &&
		optionalIn(priorStates, arm.PriorState, "") &&
		optionalIn(lifecycleModes, arm.Mode, "")
}

func validDigest(arm *DigestOutcome) bool {
	_, changeOK := digestChanges[arm.Change]
	if !changeOK {
		return false
	}

	if !optionalDigest(arm.From) || !optionalDigest(arm.To) {
		return false
	}

	if arm.Instances == nil {
		return true
	}

	return arm.Instances.Total >= 0 &&
		arm.Instances.Refreshed >= 0 &&
		arm.Instances.Settled >= 0
}

func validPrune(arm *PruneOutcome) bool {
	return nonNegative(
		arm.ReclaimedBytes, arm.Removed, arm.Containers, arm.Networks,
		arm.Images, arm.BuildCache, arm.Volumes, arm.ProtectedSkipped,
	)
}

func validRun(arm *RunOutcome) bool {
	return nonNegative(arm.Scanned, arm.Updated, arm.Skipped, arm.Failed)
}

func validReason(arm *ReasonOutcome) bool {
	_, phaseOK := reasonPhases[arm.Phase]
	_, reasonOK := reasonSlugs[arm.Reason]

	return phaseOK && reasonOK && validHost(arm.RegistryHost)
}

func validTerminal(arm *TerminalOutcome) bool {
	_, eventOK := terminalEvents[arm.Event]
	if !eventOK {
		return false
	}

	if arm.DurationMs < 0 {
		return false
	}

	// ExitCode is deliberately unbounded, unlike every count here. It is not a count: wire's own
	// TerminalEndPayload carries -1 for a process that never ran, and rejecting that would take the
	// duration, the node and the end reason down with it — losing the whole phrase over the one
	// field that is a plain integer with no vocabulary to leak through.

	// Node is a hostname, held to the same shape as a registry host: never free text.
	return validHost(arm.Node) && optionalIn(endReasons, arm.EndReason, "") &&
		optionalIn(processOutcomes, arm.ProcessOutcome, "")
}

func validError(arm *ErrorOutcome) bool {
	_, codeOK := errorCodes[arm.Code]

	return codeOK &&
		arm.Status >= 0 &&
		optionalIn(reasonSlugs, arm.Reason, "")
}

// optionalIn reports whether val is either the zero value (the field was omitted) or a member of
// the named set.
func optionalIn[T comparable](set map[T]struct{}, val, zero T) bool {
	if val == zero {
		return true
	}

	_, ok := set[val]

	return ok
}

func optionalDigest(val string) bool {
	return val == "" || digestPattern.MatchString(val)
}

func validHost(val string) bool {
	return val == "" || hostPattern.MatchString(val)
}

func nonNegative(vals ...int64) bool {
	for _, val := range vals {
		if val < 0 {
			return false
		}
	}

	return true
}
