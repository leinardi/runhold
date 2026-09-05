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
// active-session gauge (roadmap §16.3, v0.3).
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
	"github.com/leinardi/runhold/internal/logger"
	"github.com/leinardi/runhold/internal/metrics"
	"github.com/leinardi/runhold/internal/transport/hub"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// sessionFrameBufSize buffers a few envelopes between the session pump and the browser WS
// handler, so a brief handler stall does not stall the pump. The agent-origin side of the pump is
// buffered with hub.TerminalSinkBufSize instead — that cap is the hub's, because the hub is what
// drops a frame and signals overflow when it is exceeded.
const sessionFrameBufSize = 16

// startupTimeout bounds how long a session waits for the agent's first response
// (terminal.started or terminal.end) after dispatching terminal.start. Without this, an agent
// that accepts the action but never replies (e.g. it dies mid-dispatch) would strand the
// browser until MaxSessionLifetime, which defaults to hours.
const startupTimeout = 15 * time.Second

// ErrDisabled is returned by Start when terminal sessions are disabled by config.
var ErrDisabled = errors.New("terminal disabled")

// ErrContainerNotFound is returned by Start when the target container is unknown.
var ErrContainerNotFound = errors.New("container not found")

// ErrNoAgent is returned by Start when the target container has no owning agent.
var ErrNoAgent = errors.New("no agent is managing this container")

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

// StartParams describes a browser-requested terminal session.
type StartParams struct {
	ContainerID string
	Cmd         string // custom command; empty = probe cfg.DefaultShells in order
	Cols        uint16
	Rows        uint16
}

// Session is a live browser-facing terminal session returned by Start.
type Session struct {
	ID      string
	AgentID string
	// Frames receives raw agent-origin terminal.output/started/end envelopes for this
	// session. It is closed once the session has ended; the caller does not need to drain it
	// after receiving a terminal.end envelope.
	Frames <-chan wire.Envelope
}

type trackedSession struct {
	agentID     string
	nodeID      string
	containerID string
	actor       string
	trigger     audit.Trigger
	startedAt   time.Time
	cancel      context.CancelFunc
}

// Manager starts, tracks, and ends controller-side terminal sessions.
type Manager struct {
	queries *db.Queries
	hub     agentHub
	auditor audit.Auditor
	cfg     config.TerminalConfig

	// startupTimeout defaults to the package constant; overridden directly (same-package
	// field access) by white-box tests that need a short deadline.
	startupTimeout time.Duration

	mu       sync.Mutex
	sessions map[string]*trackedSession
}

// New creates a Manager. agentHub is typically *hub.Hub, which satisfies the interface
// structurally.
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
	cfg config.TerminalConfig,
) *Manager {
	return &Manager{
		queries:        queries,
		hub:            terminalHub,
		auditor:        auditor,
		cfg:            cfg,
		startupTimeout: startupTimeout,
		sessions:       make(map[string]*trackedSession),
	}
}

// Start resolves params.ContainerID to its owning agent, dispatches a terminal.start action,
// and returns a Session whose Frames channel streams the agent's response. It does not wait
// for the agent to acknowledge the exec attempt — the first frame on Session.Frames is either
// terminal.started (a shell was resolved) or terminal.end (e.g. shell_not_found).
func (mgr *Manager) Start(
	ctx context.Context,
	ident identity.Identity,
	params StartParams,
) (*Session, error) {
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

	agentID := cont.AgentID.String
	sessionID := uuid.New().String()

	startParams := wire.TerminalStartParams{Cols: params.Cols, Rows: params.Rows}
	if params.Cmd != "" {
		startParams.Cmd = params.Cmd
	} else {
		startParams.Candidates = mgr.cfg.DefaultShells
	}

	env, buildErr := buildTerminalStartEnvelope(sessionID, params.ContainerID, startParams)
	if buildErr != nil {
		return nil, fmt.Errorf("build terminal start envelope: %w", buildErr)
	}

	rawCh := make(chan wire.Envelope, hub.TerminalSinkBufSize)

	// The overflow signal is discarded here: acting on it means ending the session with a
	// controller_overrun reason, which needs the session actor that replaces this pump.
	disconnectCh, _, sendErr := mgr.hub.SendAndRegisterTerminalSink(sessionID, agentID, rawCh, &env)
	if sendErr != nil {
		mgr.recordStartFailureAudit(
			ctx,
			ident,
			agentID,
			cont.NodeID.String,
			params.ContainerID,
			sendErr,
		)

		return nil, fmt.Errorf("send terminal start to agent %q: %w", agentID, sendErr)
	}

	// Derived from ctx (the caller's WebSocket request context, which lives for the
	// connection's duration) rather than context.Background(): the pump goroutine should stop
	// automatically if that connection ever ends without an explicit Stop().
	sessCtx, cancel := context.WithCancel(ctx)

	tracked := &trackedSession{
		agentID:     agentID,
		nodeID:      cont.NodeID.String,
		containerID: params.ContainerID,
		actor:       ident.Actor,
		trigger:     triggerFromSource(ident.Source),
		startedAt:   time.Now().UTC(),
		cancel:      cancel,
	}

	mgr.mu.Lock()
	mgr.sessions[sessionID] = tracked
	mgr.mu.Unlock()

	metrics.IncTerminalSessions()
	mgr.recordStartAudit(ctx, tracked, sessionID, params)

	outCh := make(chan wire.Envelope, sessionFrameBufSize)

	go mgr.pump(sessCtx, sessionID, rawCh, outCh, disconnectCh)

	return &Session{ID: sessionID, AgentID: agentID, Frames: outCh}, nil
}

// Stop ends an active session: it notifies the agent (best-effort terminal.stop action),
// stops the session's pump goroutine, and runs end-of-session bookkeeping (audit, gauge, sink
// cleanup). It is a no-op when the session has already ended.
func (mgr *Manager) Stop(sessionID, reason string) {
	mgr.mu.Lock()
	tracked, found := mgr.sessions[sessionID]
	mgr.mu.Unlock()

	if !found {
		return
	}

	stopEnv, buildErr := buildTerminalStopEnvelope(sessionID)
	if buildErr == nil {
		_ = mgr.hub.Send(tracked.agentID, &stopEnv)
	}

	tracked.cancel()
	mgr.finish(sessionID, reason, nil)
}

// Input forwards raw stdin bytes to the agent for sessionID, blocking until the hub accepts
// it or ctx is canceled (D2 — losing keystrokes is worse than the caller waiting briefly). It
// is a no-op when the session is unknown (already ended).
func (mgr *Manager) Input(ctx context.Context, sessionID string, data []byte) {
	mgr.sendFrame(ctx, sessionID, wire.TypeTerminalInput, wire.TerminalInputPayload{
		SessionID: sessionID,
		Data:      data,
	})
}

// Resize requests a TTY size change for sessionID. Same blocking/no-op semantics as Input.
func (mgr *Manager) Resize(ctx context.Context, sessionID string, cols, rows uint16) {
	mgr.sendFrame(ctx, sessionID, wire.TypeTerminalResize, wire.TerminalResizePayload{
		SessionID: sessionID,
		Cols:      cols,
		Rows:      rows,
	})
}

func (mgr *Manager) sendFrame(
	ctx context.Context,
	sessionID string,
	msgType wire.MessageType,
	payload any,
) {
	mgr.mu.Lock()
	tracked, found := mgr.sessions[sessionID]
	mgr.mu.Unlock()

	if !found {
		return
	}

	data, err := json.Marshal(payload)
	if err != nil {
		logger.L().Warn("terminal: marshal frame",
			slog.String("session_id", sessionID),
			slog.String("type", string(msgType)),
			slog.String("err", err.Error()),
		)

		return
	}

	env := wire.Envelope{
		Type:    msgType,
		ID:      uuid.New().String(),
		TS:      time.Now().UTC(),
		Payload: data,
	}

	sendErr := mgr.hub.SendWait(ctx, tracked.agentID, &env)
	if sendErr != nil {
		logger.L().Warn("terminal: send frame",
			slog.String("session_id", sessionID),
			slog.String("type", string(msgType)),
			slog.String("err", sendErr.Error()),
		)
	}
}

// finish atomically takes ownership of ending sessionID (the map delete is the guard against
// running end-of-session bookkeeping twice, e.g. a race between the agent's terminal.end and a
// concurrent Stop). It is a no-op when the session has already been taken by another caller.
func (mgr *Manager) finish(sessionID, reason string, exitCode *int) {
	mgr.mu.Lock()
	tracked, found := mgr.sessions[sessionID]

	if found {
		delete(mgr.sessions, sessionID)
	}

	mgr.mu.Unlock()

	if !found {
		return
	}

	mgr.hub.UnregisterTerminalSink(sessionID)
	metrics.DecTerminalSessions()
	mgr.recordEndAudit(tracked, reason, exitCode)
}

// pump forwards agent-origin envelopes from rawCh (hub-routed) to outCh (read by the browser
// WS handler), enforces MaxSessionLifetime, and runs end-of-session bookkeeping when the
// session ends for any reason.
// (natural end, startup timeout, lifetime deadline, agent disconnect) plus browser disconnect
//
//nolint:gocyclo,cyclop // inherent: multiplexes four independent session-end triggers
func (mgr *Manager) pump(
	ctx context.Context,
	sessionID string,
	rawCh <-chan wire.Envelope,
	outCh chan<- wire.Envelope,
	disconnectCh <-chan struct{},
) {
	defer close(outCh)

	var deadline <-chan time.Time

	if mgr.cfg.MaxSessionLifetime > 0 {
		timer := time.NewTimer(mgr.cfg.MaxSessionLifetime)
		defer timer.Stop()

		deadline = timer.C
	}

	startupTimer := time.NewTimer(mgr.startupTimeout)
	defer startupTimer.Stop()

	started := false

	for {
		select {
		case env := <-rawCh:
			if !started {
				started = true

				startupTimer.Stop()
			}

			select {
			case outCh <- env:
			case <-ctx.Done():
				return
			}

			if env.Type == wire.TypeTerminalEnd {
				reason, exitCode := parseTerminalEnd(env.Payload)
				//nolint:contextcheck // end-of-session audit intentionally uses
				// context.Background() so it survives an already-canceled session context
				mgr.finish(sessionID, reason, exitCode)

				return
			}
		case <-startupTimer.C:
			// The timer can still fire once after being Stop()-ed by the branch above (the
			// tick was already in flight); ignore it once a real frame has arrived.
			if started {
				continue
			}

			select {
			case outCh <- buildSyntheticEnd(sessionID, "start_timeout"):
			case <-ctx.Done():
			}

			//nolint:contextcheck // end-of-session audit intentionally uses
			// context.Background() so it survives an already-canceled session context
			mgr.Stop(sessionID, "start_timeout")

			return
		case <-deadline:
			select {
			case outCh <- buildSyntheticEnd(sessionID, "lifetime_exceeded"):
			case <-ctx.Done():
			}

			//nolint:contextcheck // end-of-session audit intentionally uses
			// context.Background() so it survives an already-canceled session context
			mgr.Stop(sessionID, "lifetime_exceeded")

			return
		case <-disconnectCh:
			select {
			case outCh <- buildSyntheticEnd(sessionID, "agent_disconnected"):
			case <-ctx.Done():
			}

			//nolint:contextcheck // end-of-session audit intentionally uses
			// context.Background() so it survives an already-canceled session context
			mgr.finish(sessionID, "agent_disconnected", nil)

			return
		case <-ctx.Done():
			// A concurrent Stop() already ran end-of-session bookkeeping and unregistered
			// the hub sink. Drain one in-flight frame, if any, so a hub goroutine already
			// blocked mid-send on rawCh (accepted before the sink was unregistered) does not
			// hang waiting for a reader that will never come back.
			select {
			case <-rawCh:
			default:
			}

			return
		}
	}
}

func (mgr *Manager) recordStartAudit(
	ctx context.Context,
	tracked *trackedSession,
	sessionID string,
	params StartParams,
) {
	type startDetails struct {
		SessionID string `json:"sessionId"`
		AgentID   string `json:"agentId"`
		Shell     string `json:"shell,omitempty"`
		Cmd       string `json:"cmd,omitempty"`
	}

	details := startDetails{SessionID: sessionID, AgentID: tracked.agentID}
	if params.Cmd != "" {
		details.Cmd = params.Cmd
	} else {
		details.Shell = strings.Join(mgr.cfg.DefaultShells, ",")
	}

	prevState := ""

	data, err := json.Marshal(details)
	if err == nil {
		prevState = string(data)
	}

	evt := &audit.Event{
		Trigger:    tracked.trigger,
		Actor:      tracked.actor,
		TargetType: audit.TargetContainer,
		TargetID:   tracked.containerID,
		NodeID:     tracked.nodeID,
		Action:     "terminal.start",
		PrevState:  prevState,
		Result:     audit.ResultSuccess,
		StartedAt:  tracked.startedAt,
		EndedAt:    tracked.startedAt,
	}

	recErr := mgr.auditor.Record(ctx, evt)
	if recErr != nil {
		logger.L().Warn("terminal: record start audit",
			slog.String("session_id", sessionID),
			slog.String("err", recErr.Error()),
		)
	}
}

// recordStartFailureAudit records a failed terminal.start attempt — mirrors dispatcher.Run's
// convention of auditing both outcomes of an actual dispatch attempt (as opposed to
// pre-dispatch validation failures like ErrContainerNotFound/ErrNoAgent/ErrDisabled, which
// match the existing no-audit convention for equivalent 404/403-style checks in
// internal/api/containers and internal/api/services).
func (mgr *Manager) recordStartFailureAudit(
	ctx context.Context,
	ident identity.Identity,
	agentID, nodeID, containerID string,
	sendErr error,
) {
	now := time.Now().UTC()
	evt := &audit.Event{
		Trigger:      triggerFromSource(ident.Source),
		Actor:        ident.Actor,
		TargetType:   audit.TargetContainer,
		TargetID:     containerID,
		NodeID:       nodeID,
		Action:       "terminal.start",
		Result:       audit.ResultFailure,
		ErrorDetails: "send to agent " + agentID + ": " + sendErr.Error(),
		StartedAt:    now,
		EndedAt:      now,
	}

	recErr := mgr.auditor.Record(ctx, evt)
	if recErr != nil {
		logger.L().Warn("terminal: record start failure audit",
			slog.String("agent_id", agentID),
			slog.String("err", recErr.Error()),
		)
	}
}

func (mgr *Manager) recordEndAudit(tracked *trackedSession, reason string, exitCode *int) {
	type endDetails struct {
		DurationMs int64  `json:"durationMs"`
		ExitCode   *int   `json:"exitCode,omitempty"`
		Reason     string `json:"reason"`
	}

	endedAt := time.Now().UTC()
	details := endDetails{
		DurationMs: endedAt.Sub(tracked.startedAt).Milliseconds(),
		ExitCode:   exitCode,
		Reason:     reason,
	}

	prevState := ""

	data, err := json.Marshal(details)
	if err == nil {
		prevState = string(data)
	}

	evt := &audit.Event{
		Trigger:    tracked.trigger,
		Actor:      tracked.actor,
		TargetType: audit.TargetContainer,
		TargetID:   tracked.containerID,
		NodeID:     tracked.nodeID,
		Action:     "terminal.end",
		PrevState:  prevState,
		Result:     audit.ResultSuccess,
		StartedAt:  endedAt,
		EndedAt:    endedAt,
	}

	// A background context: the session that triggered this end (client disconnect, lifetime
	// deadline, agent disconnect) has usually already had its request context canceled, but
	// the audit write must still happen.
	recErr := mgr.auditor.Record(context.Background(), evt)
	if recErr != nil {
		logger.L().Warn("terminal: record end audit", slog.String("err", recErr.Error()))
	}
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

func buildSyntheticEnd(sessionID, reason string) wire.Envelope {
	payload, err := json.Marshal(wire.TerminalEndPayload{SessionID: sessionID, Reason: reason})
	if err != nil {
		return wire.Envelope{
			Type: wire.TypeTerminalEnd,
			ID:   uuid.New().String(),
			TS:   time.Now().UTC(),
		}
	}

	return wire.Envelope{
		Type:    wire.TypeTerminalEnd,
		ID:      uuid.New().String(),
		TS:      time.Now().UTC(),
		Payload: payload,
	}
}

func parseTerminalEnd(payload json.RawMessage) (reason string, exitCode *int) {
	var end wire.TerminalEndPayload

	err := json.Unmarshal(payload, &end)
	if err != nil {
		return "error", nil
	}

	return end.Reason, end.ExitCode
}
