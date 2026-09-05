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

// Package terminal manages controller-side browser terminal sessions: container→agent
// resolution, hub dispatch and routing, session lifetime, audit records, and the
// active-session gauge (roadmap §16.3 for the session, §16.8 for detach and resume).
//
// A session is not welded to a browser connection. It starts, is attached and detached any number
// of times, and ends exactly once. One actor goroutine per session owns every state transition;
// the Manager owns only the session map, the limits, and the three contexts that bound the whole
// thing at shutdown.
package terminal

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/auth/identity"
	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/db"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/metrics"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// startupTimeout bounds how long a session waits for the agent's first response
// (terminal.started or terminal.end) after dispatching terminal.start. Without this, an agent
// that accepts the action but never replies (e.g. it dies mid-dispatch) would strand the
// browser until MaxSessionLifetime, which defaults to hours.
const startupTimeout = 15 * time.Second

const (
	// commandBufSize buffers submitted commands so a caller does not wait on the actor merely
	// to hand it work; the caller still waits for the reply.
	commandBufSize = 8

	// syncAuditTimeout bounds a user-driven audit write, which the caller waits for and fails
	// on. It is the same budget the queue gives each of its own attempts.
	syncAuditTimeout = 5 * time.Second

	// closeBudget is the manager's own share of the controller's shutdown grace period. It is
	// split between ending the sessions and draining their audit records; both must fit well
	// inside the server's overall budget, because everything else still has to shut down after.
	closeBudget = 10 * time.Second

	// The orderly share ends the sessions; the rest drains their audit records.
	closeOrderlyShare = 7
	closeTotalShare   = 10

	// pendingStartPoll is how often Close rechecks that accepted-but-undispatched starts have
	// settled. They fail fast on the closing recheck, so this is a short wait in practice.
	pendingStartPoll = 5 * time.Millisecond
)

// ErrDisabled is returned by Start when terminal sessions are disabled by config.
var ErrDisabled = errors.New("terminal disabled")

// ErrContainerNotFound is returned by Start when the target container is unknown.
var ErrContainerNotFound = errors.New("container not found")

// ErrNoAgent is returned by Start when the target container has no owning agent.
var ErrNoAgent = errors.New("no agent is managing this container")

// ErrSessionLimit is returned by Start when a configured session limit is reached.
var ErrSessionLimit = errors.New("terminal session limit reached")

// ErrClosing is returned when the manager is shutting down and will accept nothing new.
var ErrClosing = errors.New("terminal manager is closing")

// ErrSessionNotFound is returned when no live session has the given ID.
var ErrSessionNotFound = errors.New("terminal session not found")

// ErrNotOwner is returned when the caller is not the identity that started the session.
var ErrNotOwner = errors.New("terminal session belongs to another identity")

// ErrSessionStarting is returned by Attach before the agent has reported the session started.
var ErrSessionStarting = errors.New("terminal session is still starting")

// ErrSessionEnding is returned once a session has begun ending; nothing more can be done with it.
var ErrSessionEnding = errors.New("terminal session is ending")

// ErrAlreadyAttached is returned when a live attachment exists and the request did not claim it.
var ErrAlreadyAttached = errors.New("terminal session is attached elsewhere")

// ErrStaleAttachment is returned when input or resize names an attachment that is no longer
// current — the connection was replaced or detached while the frame was in flight.
var ErrStaleAttachment = errors.New("terminal attachment is no longer current")

// ErrOutboundFull is returned when a session's outbound queue is saturated. The chunk is dropped
// and the browser is told; blocking its read loop instead would hide the condition.
var ErrOutboundFull = errors.New("terminal outbound queue is full")

// PreviousAbortedError is returned to a client that retries with the attachment ID that was
// aborted: it carries why, so the browser can say "resumed in another tab" rather than showing a
// generic conflict it cannot act on.
type PreviousAbortedError struct {
	Reason string
}

func (e *PreviousAbortedError) Error() string {
	return "previous terminal attachment aborted: " + e.Reason
}

// Owner identifies who a session belongs to. Ownership is the identity pair, not the connection:
// only the owner may attach, while any admin may end a session.
//
// Local-admin logins all share (local_admin, admin), so they are one owner however many people
// use them — a documented caveat of the local admin account, not of this comparison.
type Owner struct {
	Source string
	Actor  string
}

// AttachParams describes a re-attach request.
type AttachParams struct {
	SessionID string

	// PreviousAttachmentID is the attachment the client believes it holds. When it names the
	// live attachment, the client is reconnecting to itself and the replacement is automatic.
	PreviousAttachmentID string

	// Takeover claims a live attachment that belongs to a different connection of the same
	// owner. Without it, a live attachment is never displaced by a stranger — which is what
	// makes takeover loops impossible.
	Takeover bool

	Cols, Rows uint16
}

// SessionInfo is a point-in-time description of a live session.
type SessionInfo struct {
	ID            string
	ContainerID   string
	ContainerName string
	NodeID        string
	AgentID       string
	Owner         Owner
	Shell         string

	// State is one of starting, attached, detached, ending.
	State string

	StartedAt   time.Time
	LastInputAt time.Time

	// AttachedAt and DetachedAt are nil until the session has been attached, and DetachedAt is
	// cleared again on each attach — together they say when the current state began.
	AttachedAt *time.Time
	DetachedAt *time.Time

	AttachCount int
}

// StartParams describes a browser-requested terminal session.
type StartParams struct {
	ContainerID string
	Cmd         string // custom command; empty = probe cfg.DefaultShells in order
	Cols        uint16
	Rows        uint16
}

// agentHub is the hub.Hub subset used by Manager. Defined here (rather than depending on
// *hub.Hub directly) so unit tests can exercise Manager against a fake.
type agentHub interface {
	SendAndRegisterTerminalSink(
		sessionID, agentID string,
		ch chan wire.Envelope,
		env *wire.Envelope,
	) (disconnect, overflow <-chan struct{}, err error)
	UnregisterTerminalSink(sessionID string)
	Send(agentID string, env *wire.Envelope) error
	SendWait(ctx context.Context, agentID string, env *wire.Envelope) error
}

// Manager starts, tracks, and ends controller-side terminal sessions.
//
// Its lock covers the map, the limit counters, the pending-start count and the closing flag —
// nothing else. Session state lives behind each session's actor, so no caller ever holds this lock
// while waiting on a session, an agent, or a database.
type Manager struct {
	queries *db.Queries
	hub     agentHub
	auditor audit.Auditor
	bus     *eventbus.Bus
	cfg     config.TerminalConfig

	// startupTimeout defaults to the package constant; overridden directly (same-package
	// field access) by white-box tests that need a short deadline.
	startupTimeout time.Duration

	// Three contexts, canceled in a deliberate order at shutdown.
	//
	// opsCtx goes first, the moment closing begins: it aborts start operations and the sender
	// goroutines' waits on the hub. lifecycleCtx goes last, as forced cleanup for anything still
	// running after the orderly path had its budget — actors select on it. auditCtx goes in
	// between, once the audit queue has drained, so end records survive the sessions that
	// produced them.
	//
	//nolint:containedctx // these bound the manager's own lifetime, not any one call
	lifecycleCtx    context.Context
	lifecycleCancel context.CancelFunc
	//nolint:containedctx // see lifecycleCtx
	opsCtx    context.Context
	opsCancel context.CancelFunc
	//nolint:containedctx // see lifecycleCtx
	auditCtx    context.Context
	auditCancel context.CancelFunc

	auditQueue *auditQueue
	actors     sync.WaitGroup

	mu            sync.Mutex
	sessions      map[string]*session
	ownerCount    map[Owner]int
	agentCount    map[string]int
	pendingStarts int
	closing       bool
}

// New creates a Manager. agentHub is typically *hub.Hub, which satisfies the interface
// structurally. bus may be nil, in which case no session-change events are published.
//
// cfg is passed by value like every other config struct in the wiring (see server.New). The
// session limits pushed TerminalConfig past gocritic's hugeParam threshold, and the Manager keeps
// its own copy for the life of the process rather than following a caller's pointer.
//
//nolint:gocritic // hugeParam: by-value config is the wiring convention, see above
func New(
	queries *db.Queries,
	terminalHub agentHub,
	auditor audit.Auditor,
	bus *eventbus.Bus,
	cfg config.TerminalConfig,
) *Manager {
	lifecycleCtx, lifecycleCancel := context.WithCancel(context.Background())
	opsCtx, opsCancel := context.WithCancel(context.Background())
	auditCtx, auditCancel := context.WithCancel(context.Background())

	mgr := &Manager{
		queries:         queries,
		hub:             terminalHub,
		auditor:         auditor,
		bus:             bus,
		cfg:             cfg,
		startupTimeout:  startupTimeout,
		lifecycleCtx:    lifecycleCtx,
		lifecycleCancel: lifecycleCancel,
		opsCtx:          opsCtx,
		opsCancel:       opsCancel,
		auditCtx:        auditCtx,
		auditCancel:     auditCancel,
		sessions:        make(map[string]*session),
		ownerCount:      make(map[Owner]int),
		agentCount:      make(map[string]int),
	}

	mgr.auditQueue = newAuditQueue(auditCtx, auditor)

	return mgr
}

// Start resolves params.ContainerID to its owning agent, records the acceptance, dispatches a
// terminal.start action, and returns the first attachment.
//
// The order matters and is linearized against Close. The reservation is taken before the audit
// write so two concurrent starts cannot both pass a limit; the audit write happens before the
// dispatch so an accepted session is never invisible; and the closing flag is rechecked inside the
// same critical section as the dispatch, so a start can never slip past a Close that has already
// snapshotted the session map.
func (mgr *Manager) Start(
	ctx context.Context,
	ident identity.Identity,
	params StartParams,
) (*Attachment, error) {
	if !mgr.cfg.Enabled {
		return nil, ErrDisabled
	}

	cont, err := mgr.queries.GetContainerByID(ctx, params.ContainerID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, ErrContainerNotFound
		}

		return nil, fmt.Errorf("get container %q: %w", params.ContainerID, err)
	}

	if !cont.AgentID.Valid || cont.AgentID.String == "" {
		return nil, ErrNoAgent
	}

	owner := Owner{Source: ident.Source, Actor: ident.Actor}
	agentID := cont.AgentID.String

	reserveErr := mgr.reserve(owner, agentID)
	if reserveErr != nil {
		return nil, reserveErr
	}

	defer mgr.startSettled()

	sessionID := uuid.New().String()

	auditErr := mgr.recordStartAuditSync(ctx, owner, params, sessionID, agentID, cont.NodeID.String)
	if auditErr != nil {
		mgr.release(owner, agentID)

		return nil, auditErr
	}

	sess, att := mgr.newSession(sessionID, agentID, owner, ident, cont)

	dispatchErr := mgr.dispatchStart(sess, params)
	if dispatchErr != nil {
		return nil, dispatchErr
	}

	return att, nil
}

// Attach re-attaches an owner to a live session in two phases, so the audit record is written and
// fail-closed before the replacement becomes final, without the actor ever waiting on a database.
func (mgr *Manager) Attach(
	ctx context.Context,
	ident identity.Identity,
	params AttachParams,
) (*Attachment, error) {
	owner := Owner{Source: ident.Source, Actor: ident.Actor}

	sess, err := mgr.lookup(params.SessionID)
	if err != nil {
		return nil, err
	}

	reserved, err := mgr.submit(ctx, sess, &command{
		kind:   cmdReserveAttach,
		owner:  owner,
		params: params,
	})
	if err != nil {
		return nil, err
	}

	auditErr := mgr.recordAttachAuditSync(ctx, sess, owner, &reserved.decision)
	if auditErr != nil {
		_, _ = mgr.submit(context.WithoutCancel(ctx), sess, &command{kind: cmdReleaseAttach})

		return nil, auditErr
	}

	committed, err := mgr.submit(ctx, sess, &command{
		kind:     cmdCommitAttach,
		params:   params,
		decision: reserved.decision,
	})
	if err != nil {
		return nil, err
	}

	return committed.attachment, nil
}

// Detach retires an attachment. It is a no-op unless attachmentID names the current one, so the
// deferred cleanup of a connection that was already replaced cannot end a session someone else is
// now using.
func (mgr *Manager) Detach(sessionID, attachmentID, reason string) {
	sess, err := mgr.lookup(sessionID)
	if err != nil {
		return
	}

	_, _ = mgr.submit(context.Background(), sess, &command{
		kind:         cmdDetach,
		attachmentID: attachmentID,
		reason:       reason,
	})
}

// Input forwards stdin for the named attachment.
func (mgr *Manager) Input(
	ctx context.Context,
	sessionID, attachmentID string,
	data []byte,
) error {
	sess, err := mgr.lookup(sessionID)
	if err != nil {
		return err
	}

	_, err = mgr.submit(ctx, sess, &command{
		kind:         cmdInput,
		attachmentID: attachmentID,
		data:         data,
	})

	return err
}

// Resize requests a TTY size change for the named attachment.
func (mgr *Manager) Resize(
	ctx context.Context,
	sessionID, attachmentID string,
	cols, rows uint16,
) error {
	sess, err := mgr.lookup(sessionID)
	if err != nil {
		return err
	}

	_, err = mgr.submit(ctx, sess, &command{
		kind:         cmdResize,
		attachmentID: attachmentID,
		cols:         cols,
		rows:         rows,
	})

	return err
}

// End asks the controller to stop managing a session and asks its agent to detach.
//
// It does not claim the container process exits. Docker does not terminate an exec on detach: a
// shell exits on end-of-input, a foreground program keeps running until it exits on its own.
// Callers that audit this must say "requested", not "terminated".
func (mgr *Manager) End(
	ctx context.Context,
	ident identity.Identity,
	sessionID string,
) error {
	sess, err := mgr.lookup(sessionID)
	if err != nil {
		return err
	}

	_, err = mgr.submit(ctx, sess, &command{
		kind:   cmdEnd,
		owner:  Owner{Source: ident.Source, Actor: ident.Actor},
		reason: reasonEndedByOperator,
	})

	return err
}

// Sessions lists every live session. Terminal access is admin-only, so visibility is not scoped by
// ownership — ownership limits who may attach, not who may see that a session exists.
//
// Each session is asked for its own facts, so ctx bounds how long the caller waits on actors that
// may be busy; a session that cannot answer before ctx expires is left out rather than holding up
// the list. Callers are expected to pass a context with a deadline — a request context alone has
// none, and one wedged actor would then hold the whole list.
func (mgr *Manager) Sessions(ctx context.Context) []SessionInfo {
	mgr.mu.Lock()
	snapshot := make([]*session, 0, len(mgr.sessions))

	for _, sess := range mgr.sessions {
		snapshot = append(snapshot, sess)
	}

	mgr.mu.Unlock()

	infos := make([]SessionInfo, 0, len(snapshot))

	for _, sess := range snapshot {
		res, err := mgr.submit(ctx, sess, &command{kind: cmdInfo})
		if err != nil {
			// A session left out of a list whose purpose is revealing unwatched sessions is
			// worth saying out loud, even though the list itself still answers.
			if ctx.Err() != nil {
				logger.L().Warn("terminal session omitted from the list",
					slog.String("session_id", sess.id),
					slog.String("err", err.Error()),
				)
			}

			continue
		}

		infos = append(infos, res.info)
	}

	return infos
}

// Close ends every session and drains their audit records, in that order, within a bounded budget.
//
// The sequence is the point. opsCtx is canceled first so nothing new is accepted and no sender is
// left waiting on an agent socket. Accepted-but-undispatched starts are given a moment to settle,
// since each will fail its own closing recheck. Every session is then ended concurrently, so ten
// sessions waiting on their agents take one agent timeout rather than ten. Only once the actors
// are done is the audit queue drained, and only then is auditCtx canceled — a terminal.end record
// that outlives its session is the whole reason the queue exists. lifecycleCtx is canceled last,
// as forced cleanup for anything the orderly path could not finish.
func (mgr *Manager) Close(ctx context.Context) error {
	orderly, auditBudget := closeBudgets(ctx)

	mgr.mu.Lock()

	if mgr.closing {
		mgr.mu.Unlock()

		return nil
	}

	mgr.closing = true

	mgr.mu.Unlock()

	mgr.opsCancel()

	deadline := time.Now().Add(orderly)

	mgr.awaitPendingStarts(deadline)

	//nolint:contextcheck // deliberately the manager's lifecycle context, not the caller's: the
	// orderly phase must outlive a caller context that may already be spent, and its own budget
	// is enforced by awaitActors
	mgr.endAllSessions(mgr.lifecycleCtx)
	mgr.awaitActors(deadline)

	drained := mgr.auditQueue.Drain(auditBudget)

	mgr.auditCancel()
	mgr.lifecycleCancel()

	if !drained {
		return errAuditDrainIncomplete
	}

	return nil
}

// errAuditDrainIncomplete reports that shutdown finished before every audit record was written.
// The records that did not land are logged individually by the queue; this is the summary the
// caller can act on.
var errAuditDrainIncomplete = errors.New("terminal audit records did not drain before shutdown")

// closeBudgets splits the manager's share of the shutdown grace period, never exceeding what the
// caller's context actually allows.
func closeBudgets(ctx context.Context) (orderly, auditBudget time.Duration) {
	budget := closeBudget

	deadline, ok := ctx.Deadline()
	if ok {
		remaining := time.Until(deadline)
		if remaining < budget {
			budget = remaining
		}
	}

	if budget <= 0 {
		return 0, 0
	}

	// Multiplying two durations overflows int64 long before ten seconds squared, so the split
	// is done with plain integer shares.
	orderly = budget * closeOrderlyShare / closeTotalShare
	auditBudget = budget - orderly

	return orderly, auditBudget
}

// RecordEndRequest writes terminal.end_requested on the caller's goroutine and fails closed.
//
// The REST end path calls it twice: once with a success outcome before submitting End, so a
// session is never stopped without the request being recorded against the caller who asked for it
// — a different actor from the owner the terminal.end record names — and once with a failure
// outcome if the end is then refused, so the trail does not show a request that appears to have
// been granted.
//
// The failure call needs the session to still exist, since that is where the record's target comes
// from. When the session vanished entirely, there is nothing left to record against and the
// session's own terminal.end is the account of what happened to it.
func (mgr *Manager) RecordEndRequest(
	ctx context.Context,
	ident identity.Identity,
	sessionID string,
	outcome audit.Result,
	cause error,
) error {
	sess, err := mgr.lookup(sessionID)
	if err != nil {
		return err
	}

	type endRequestedDetails struct {
		SessionID string `json:"sessionId"`
		AgentID   string `json:"agentId"`
		Owner     string `json:"owner"`
	}

	now := time.Now().UTC()
	evt := &audit.Event{
		Trigger:    triggerFromSource(ident.Source),
		Actor:      ident.Actor,
		TargetType: audit.TargetContainer,
		TargetID:   sess.containerID,
		NodeID:     sess.nodeID,
		Action:     "terminal.end_requested",
		PrevState: marshalDetails(endRequestedDetails{
			SessionID: sess.id,
			AgentID:   sess.agentID,
			Owner:     sess.owner.Actor,
		}),
		Result:    outcome,
		StartedAt: now,
		EndedAt:   now,
	}

	if cause != nil {
		evt.ErrorDetails = cause.Error()
	}

	return mgr.recordSync(ctx, evt)
}

// recordSync writes an event the caller is waiting on, bounded by the audit context so it cannot
// outlive shutdown.
func (mgr *Manager) recordSync(ctx context.Context, evt *audit.Event) error {
	writeCtx, cancel := context.WithTimeout(mgr.auditCtx, syncAuditTimeout)
	defer cancel()

	// The caller's context is honored too: a browser that gave up should not hold a write.
	if ctx.Err() != nil {
		return fmt.Errorf("record %s audit: %w", evt.Action, ctx.Err())
	}

	//nolint:contextcheck // deliberate: the write is bounded by the manager's audit context so a
	// record survives the request that produced it, and the caller's context is checked above
	err := mgr.auditor.Record(writeCtx, evt)
	if err != nil {
		return fmt.Errorf("record %s audit: %w", evt.Action, err)
	}

	return nil
}

// queueDetachAudit records an attachment going away. It goes through the queue: no user is waiting
// on it and the actor must not block, but it must not be lost either.
func (mgr *Manager) queueDetachAudit(sess *session, reason string) {
	type detachDetails struct {
		SessionID string `json:"sessionId"`
		AgentID   string `json:"agentId"`
		Reason    string `json:"reason"`
	}

	now := time.Now().UTC()

	mgr.auditQueue.Submit(&audit.Event{
		Trigger:    sess.trigger,
		Actor:      sess.owner.Actor,
		TargetType: audit.TargetContainer,
		TargetID:   sess.containerID,
		NodeID:     sess.nodeID,
		Action:     "terminal.detach",
		PrevState: marshalDetails(detachDetails{
			SessionID: sess.id,
			AgentID:   sess.agentID,
			Reason:    reason,
		}),
		Result:    audit.ResultSuccess,
		StartedAt: now,
		EndedAt:   now,
	})
}

// recordEndAudit records the end of a session. Its details say exactly what the controller knows:
// the reason it ended, whether the agent confirmed it stopped, and whether the agent was still
// connected — never that the container process exited, which the controller cannot observe.
func (mgr *Manager) recordEndAudit(sess *session) {
	type endDetails struct {
		DurationMs           int64  `json:"durationMs"`
		ExitCode             *int   `json:"exitCode,omitempty"`
		Reason               string `json:"reason"`
		EndRequested         string `json:"endRequested,omitempty"`
		EndedBy              string `json:"endedBy,omitempty"`
		AgentReportedStopped bool   `json:"agentReportedStopped,omitempty"`
		AgentDisconnected    bool   `json:"agentDisconnected,omitempty"`
		AttachCount          int    `json:"attachCount"`
	}

	endedAt := time.Now().UTC()

	details := endDetails{
		DurationMs:           endedAt.Sub(sess.startedAt).Milliseconds(),
		ExitCode:             sess.exitCode,
		Reason:               sess.endReason,
		EndedBy:              sess.endedBy,
		AgentReportedStopped: sess.agentReportedStopped,
		AgentDisconnected:    sess.agentDisconnected,
		AttachCount:          sess.attachCount,
	}

	// When the agent's own account won over the reason the controller asked for, the request is
	// still recorded — otherwise the trail would show a session that ended for its own reasons
	// with no sign anyone asked.
	if sess.endCause != "" && sess.endCause != sess.endReason {
		details.EndRequested = sess.endCause
	}

	mgr.auditQueue.Submit(&audit.Event{
		Trigger:    sess.trigger,
		Actor:      sess.owner.Actor,
		TargetType: audit.TargetContainer,
		TargetID:   sess.containerID,
		NodeID:     sess.nodeID,
		Action:     "terminal.end",
		PrevState:  marshalDetails(details),
		Result:     audit.ResultSuccess,
		StartedAt:  endedAt,
		EndedAt:    endedAt,
	})
}

func marshalDetails(details any) string {
	data, err := json.Marshal(details)
	if err != nil {
		logger.L().Warn("terminal: marshal audit details", slog.String("err", err.Error()))

		return ""
	}

	return string(data)
}

func triggerFromSource(source string) audit.Trigger {
	switch source {
	case "api_token":
		return audit.TriggerAPIToken
	default:
		return audit.TriggerManual
	}
}

func buildTerminalStartEnvelope(
	sessionID, containerID string,
	params wire.TerminalStartParams,
) (wire.Envelope, error) {
	startJSON, err := json.Marshal(params)
	if err != nil {
		return wire.Envelope{}, fmt.Errorf("marshal terminal start params: %w", err)
	}

	reqPayload := wire.ActionRequestPayload{
		Action:   wire.ActionTerminalStart,
		TargetID: containerID,
		Params: map[string]string{
			"session_id": sessionID,
			"start":      string(startJSON),
		},
	}

	payloadBytes, err := json.Marshal(reqPayload)
	if err != nil {
		return wire.Envelope{}, fmt.Errorf("marshal terminal start action: %w", err)
	}

	return wire.Envelope{
		Type:    wire.TypeActionRequest,
		ID:      uuid.New().String(),
		TS:      time.Now().UTC(),
		Payload: payloadBytes,
	}, nil
}

func buildTerminalStopEnvelope(sessionID string) (wire.Envelope, error) {
	reqPayload := wire.ActionRequestPayload{
		Action: wire.ActionTerminalStop,
		Params: map[string]string{
			"session_id": sessionID,
		},
	}

	payloadBytes, err := json.Marshal(reqPayload)
	if err != nil {
		return wire.Envelope{}, fmt.Errorf("marshal terminal stop action: %w", err)
	}

	return wire.Envelope{
		Type:    wire.TypeActionRequest,
		ID:      uuid.New().String(),
		TS:      time.Now().UTC(),
		Payload: payloadBytes,
	}, nil
}

// parseTerminalEnd decodes the agent's terminal.end payload. An undecodable payload still ends the
// session; "error" is the most the controller can honestly say about it.
func parseTerminalEnd(payload json.RawMessage) wire.TerminalEndPayload {
	var end wire.TerminalEndPayload

	err := json.Unmarshal(payload, &end)
	if err != nil {
		return wire.TerminalEndPayload{Reason: "error"}
	}

	return end
}

// newSession builds the session and starts its actor in predispatch, where it can already be told
// about a Close and can already buffer agent frames.
func (mgr *Manager) newSession(
	sessionID, agentID string,
	owner Owner,
	ident identity.Identity,
	cont *db.Container,
) (*session, *Attachment) {
	sess := &session{
		mgr:           mgr,
		id:            sessionID,
		agentID:       agentID,
		nodeID:        cont.NodeID.String,
		containerID:   cont.ContainerID,
		containerName: cont.Name,
		owner:         owner,
		trigger:       triggerFromSource(ident.Source),
		startedAt:     time.Now().UTC(),
		rawCh:         make(chan wire.Envelope, hub.TerminalSinkBufSize),
		cmds:          make(chan command, commandBufSize),
		dispatched:    make(chan dispatchOutcome, 1),
		writerDone:    make(chan struct{}, 1),
		ended:         make(chan struct{}),
		sendCh:        make(chan outboundEnvelope),
		senderDone:    make(chan struct{}),
		log:           newOutputLog(),
		state:         statePredispatch,
		senderIdle:    true,
		lastInputAt:   time.Now(),
	}

	// The starting browser's attachment is installed here, before the actor exists, so no field
	// the actor owns is ever written by another goroutine. It skips the two-phase attach because
	// there is nothing to displace and nothing to replay — nothing to arbitrate.
	attCtx, attCancel := context.WithCancel(mgr.opsCtx)
	sess.attGen = 1
	sess.attCtx = attCtx
	sess.attCancel = attCancel
	sess.att = newAttachment(uuid.New().String(), sess.attGen, 0)
	sess.attachCount = 1

	// The starting browser is attached from this moment, so the session says when — otherwise a
	// session that is never resumed would report state "attached" with no attachedAt, while its
	// attachCount already counted this one.
	attachedAt := sess.startedAt
	sess.attachedAt = &attachedAt

	att := sess.att.external(sess, false)

	metrics.IncTerminalSessions()

	mgr.actors.Add(1)

	go sess.run(mgr.lifecycleCtx)
	go sess.runSender(mgr.lifecycleCtx)

	return sess, att
}

// dispatchStart is the critical section that publishes the session and hands its start action to
// the hub. Holding mgr.mu across SendAndRegisterTerminalSink is safe because the hub never calls
// back into the manager — see the lock-order comment on that method.
func (mgr *Manager) dispatchStart(sess *session, params StartParams) error {
	startParams := wire.TerminalStartParams{Cols: params.Cols, Rows: params.Rows}
	if params.Cmd != "" {
		startParams.Cmd = params.Cmd
	} else {
		startParams.Candidates = mgr.cfg.DefaultShells
	}

	env, buildErr := buildTerminalStartEnvelope(sess.id, sess.containerID, startParams)
	if buildErr != nil {
		sess.dispatched <- dispatchOutcome{reason: reasonStartFailed}

		return fmt.Errorf("build terminal start envelope: %w", buildErr)
	}

	mgr.mu.Lock()

	if mgr.closing {
		mgr.mu.Unlock()

		sess.dispatched <- dispatchOutcome{reason: reasonControllerShutdown}

		return ErrClosing
	}

	mgr.sessions[sess.id] = sess

	disconnect, overflow, sendErr := mgr.hub.SendAndRegisterTerminalSink(
		sess.id, sess.agentID, sess.rawCh, &env,
	)

	mgr.mu.Unlock()

	if sendErr != nil {
		sess.dispatched <- dispatchOutcome{reason: reasonStartFailed}

		return fmt.Errorf("send terminal start to agent %q: %w", sess.agentID, sendErr)
	}

	sess.dispatched <- dispatchOutcome{ok: true, disconnect: disconnect, overflow: overflow}

	mgr.publishSessionChanged(sess, stateStarting)

	return nil
}

// reserve takes a slot against all three limits at once, so a start that will be refused is
// refused before anything is written or dispatched.
func (mgr *Manager) reserve(owner Owner, agentID string) error {
	mgr.mu.Lock()
	defer mgr.mu.Unlock()

	if mgr.closing {
		return ErrClosing
	}

	// Pending starts count: they have been accepted and will become sessions.
	if len(mgr.sessions)+mgr.pendingStarts >= mgr.cfg.MaxSessions {
		return ErrSessionLimit
	}

	if mgr.ownerCount[owner] >= mgr.cfg.MaxSessionsPerOwner {
		return ErrSessionLimit
	}

	if mgr.agentCount[agentID] >= mgr.cfg.MaxSessionsPerAgent {
		return ErrSessionLimit
	}

	mgr.ownerCount[owner]++
	mgr.agentCount[agentID]++
	mgr.pendingStarts++

	return nil
}

// release gives back a reservation for a start that never produced a session.
func (mgr *Manager) release(owner Owner, agentID string) {
	mgr.mu.Lock()
	defer mgr.mu.Unlock()

	mgr.decCountsLocked(owner, agentID)
}

// startSettled records that a start has finished deciding, one way or the other. Close waits for
// this to reach zero before it snapshots the sessions.
func (mgr *Manager) startSettled() {
	mgr.mu.Lock()
	defer mgr.mu.Unlock()

	mgr.pendingStarts--
}

func (mgr *Manager) decCountsLocked(owner Owner, agentID string) {
	mgr.ownerCount[owner]--
	if mgr.ownerCount[owner] <= 0 {
		delete(mgr.ownerCount, owner)
	}

	mgr.agentCount[agentID]--
	if mgr.agentCount[agentID] <= 0 {
		delete(mgr.agentCount, agentID)
	}
}

// forget removes a session and its reservation. It is idempotent: a start that failed after its
// actor was running releases here, and the actor's own finish arrives afterwards.
func (mgr *Manager) forget(sess *session) {
	mgr.mu.Lock()

	if sess.released {
		mgr.mu.Unlock()

		return
	}

	sess.released = true

	delete(mgr.sessions, sess.id)
	mgr.decCountsLocked(sess.owner, sess.agentID)

	mgr.mu.Unlock()

	mgr.hub.UnregisterTerminalSink(sess.id)
	metrics.DecTerminalSessions()
}

// isClosing reports whether Close has begun. The actor consults it so an attach landing during
// the orderly-end window is refused rather than admitted, audited, and immediately shut down.
func (mgr *Manager) isClosing() bool {
	mgr.mu.Lock()
	defer mgr.mu.Unlock()

	return mgr.closing
}

// lookup finds a live session by ID.
func (mgr *Manager) lookup(sessionID string) (*session, error) {
	mgr.mu.Lock()
	defer mgr.mu.Unlock()

	sess, ok := mgr.sessions[sessionID]
	if !ok {
		return nil, ErrSessionNotFound
	}

	return sess, nil
}

// submit hands a command to a session's actor and waits for its reply. An actor that has ended
// answers ErrSessionNotFound rather than leaving the caller hanging: the reply channel is watched
// alongside the actor's own exit.
func (mgr *Manager) submit(ctx context.Context, sess *session, cmd *command) (cmdResult, error) {
	cmd.reply = make(chan cmdResult, 1)

	select {
	case sess.cmds <- *cmd:
	case <-ctx.Done():
		return cmdResult{}, fmt.Errorf("submit terminal command: %w", ctx.Err())
	case <-sess.ended:
		return cmdResult{}, ErrSessionNotFound
	case <-mgr.lifecycleCtx.Done():
		return cmdResult{}, ErrClosing
	}

	select {
	case res := <-cmd.reply:
		return res, res.err
	case <-ctx.Done():
		return cmdResult{}, fmt.Errorf("await terminal command reply: %w", ctx.Err())
	case <-sess.ended:
		return cmdResult{}, ErrSessionNotFound
	case <-mgr.lifecycleCtx.Done():
		return cmdResult{}, ErrClosing
	}
}

func (mgr *Manager) awaitPendingStarts(deadline time.Time) {
	for time.Now().Before(deadline) {
		mgr.mu.Lock()
		pending := mgr.pendingStarts
		mgr.mu.Unlock()

		if pending == 0 {
			return
		}

		time.Sleep(pendingStartPoll)
	}
}

func (mgr *Manager) endAllSessions(ctx context.Context) {
	mgr.mu.Lock()
	snapshot := make([]*session, 0, len(mgr.sessions))

	for _, sess := range mgr.sessions {
		snapshot = append(snapshot, sess)
	}

	mgr.mu.Unlock()

	var pending sync.WaitGroup

	for _, sess := range snapshot {
		pending.Add(1)

		go func(target *session) {
			defer pending.Done()

			// ctx is the manager's lifecycle context, which stays alive for the whole orderly
			// phase; the budget is enforced by awaitActors rather than by cancellation.
			_, _ = mgr.submit(
				ctx,
				target,
				&command{kind: cmdEnd, reason: reasonControllerShutdown},
			)
		}(sess)
	}

	pending.Wait()
}

func (mgr *Manager) awaitActors(deadline time.Time) {
	done := make(chan struct{})

	go func() {
		mgr.actors.Wait()
		close(done)
	}()

	select {
	case <-done:
	case <-time.After(time.Until(deadline)):
		logger.L().Warn("terminal sessions did not end within the shutdown budget")
	}
}

// publishSessionChanged tells the UI a session's state moved. It never carries output.
func (mgr *Manager) publishSessionChanged(sess *session, state string) {
	if mgr.bus == nil {
		return
	}

	mgr.bus.Publish(eventbus.Event{
		Type: eventbus.EventTerminalSessionChanged,
		Payload: map[string]string{
			"sessionId":   sess.id,
			"containerId": sess.containerID,
			"owner":       sess.owner.Actor,
			"state":       state,
		},
	})
}

// recordStartAuditSync writes terminal.start on the caller's goroutine and fails the start when it
// cannot be written. The record means the controller accepted the session, not that a shell was
// resolved: it is written before anything is dispatched, so an accepted session is never invisible.
func (mgr *Manager) recordStartAuditSync(
	ctx context.Context,
	owner Owner,
	params StartParams,
	sessionID, agentID, nodeID string,
) error {
	type startDetails struct {
		SessionID string `json:"sessionId"`
		AgentID   string `json:"agentId"`
		Shell     string `json:"shell,omitempty"`
		Cmd       string `json:"cmd,omitempty"`
	}

	details := startDetails{SessionID: sessionID, AgentID: agentID}
	if params.Cmd != "" {
		details.Cmd = params.Cmd
	} else {
		details.Shell = strings.Join(mgr.cfg.DefaultShells, ",")
	}

	now := time.Now().UTC()
	evt := &audit.Event{
		Trigger:    triggerFromSource(owner.Source),
		Actor:      owner.Actor,
		TargetType: audit.TargetContainer,
		TargetID:   params.ContainerID,
		NodeID:     nodeID,
		Action:     "terminal.start",
		PrevState:  marshalDetails(details),
		Result:     audit.ResultSuccess,
		StartedAt:  now,
		EndedAt:    now,
	}

	return mgr.recordSync(ctx, evt)
}

// recordAttachAuditSync writes terminal.attach before the replacement becomes final.
func (mgr *Manager) recordAttachAuditSync(
	ctx context.Context,
	sess *session,
	owner Owner,
	decision *attachDecision,
) error {
	type attachDetails struct {
		SessionID       string `json:"sessionId"`
		AgentID         string `json:"agentId"`
		Superseded      bool   `json:"superseded"`
		SameClient      bool   `json:"sameClient"`
		Takeover        bool   `json:"takeover"`
		ReplayTruncated bool   `json:"replayTruncated"`
	}

	now := time.Now().UTC()
	evt := &audit.Event{
		Trigger:    triggerFromSource(owner.Source),
		Actor:      owner.Actor,
		TargetType: audit.TargetContainer,
		TargetID:   decision.containerID,
		NodeID:     decision.nodeID,
		Action:     "terminal.attach",
		PrevState: marshalDetails(attachDetails{
			SessionID:       sess.id,
			AgentID:         decision.agentID,
			Superseded:      decision.superseded,
			SameClient:      decision.sameClient,
			Takeover:        decision.takeover,
			ReplayTruncated: decision.replayTruncated,
		}),
		Result:    audit.ResultSuccess,
		StartedAt: now,
		EndedAt:   now,
	}

	return mgr.recordSync(ctx, evt)
}
