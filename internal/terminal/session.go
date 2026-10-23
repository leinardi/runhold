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

package terminal

import (
	"context"
	"encoding/json"
	"time"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// Session states. A session is welded to no browser connection: it starts, may be attached or
// detached any number of times, and ends exactly once.
//
//	predispatch ─▶ starting ─▶ attached ⇄ detached ─▶ ending ─▶ ended
//
// predispatch is the window between the actor starting and the terminal.start action reaching the
// hub — frames cannot arrive yet, but Close can, so the actor has to exist to be told about it.
// ending means a stop has been enqueued for the agent and the session is waiting, briefly, for the
// agent's own terminal.end so the audit record can say what actually happened.
const (
	statePredispatch = "predispatch"
	stateStarting    = "starting"
	stateAttached    = "attached"
	stateDetached    = "detached"
	stateEnding      = "ending"
	stateEnded       = "ended"
)

// End and detach reasons. These are protocol values: they reach the browser in exit and error
// frames and the audit trail in terminal.end records.
const (
	reasonClientDisconnected = "client_disconnected"
	reasonReadDeadline       = "read_deadline"
	reasonSlowClient         = "slow_client"
	reasonSuperseded         = "superseded"
	reasonIdleTimeout        = "idle_timeout"
	reasonLifetimeExceeded   = "lifetime_exceeded"
	reasonStartTimeout       = "start_timeout"
	reasonStartFailed        = "start_failed"
	reasonControllerShutdown = "controller_shutdown"
	reasonControllerOverrun  = "controller_overrun"
	reasonEndedByOperator    = "ended_by_operator"
	reasonAgentDisconnected  = "agent_disconnected"
	reasonAgentStopped       = "stopped"
)

const (
	// outboundQueueSize bounds the input and resize envelopes waiting for the agent. It is large
	// enough for a burst of typing while the agent socket is briefly busy and small enough that
	// a saturated socket is reported rather than absorbed silently.
	outboundQueueSize = 256

	// endingTimeout is how long a session in ending waits for the agent's terminal.end before
	// giving up and recording the end on its own. The agent is not required to answer — the
	// controller only ever claims it asked. Well above the agent's own budget for the answer, with
	// room for the stop and the end to cross a busy connection: a wait that expired first would
	// record unknown for a process the agent saw exit.
	endingTimeout = wire.TerminalEndBudget + endingTransit

	// endingTransit is the room endingTimeout leaves for the stop to reach the agent and its end
	// to come back.
	endingTransit = 5 * time.Second

	// abortGrace is how long a superseded or slow attachment's writer is given to deliver its
	// final exit frame before its socket is torn out from under it.
	abortGrace = time.Second

	// forcedCloseWait bounds the wait for an aborted writer to return once the ending timeout has
	// expired. Together with endingTimeout it stays inside the manager's orderly close budget.
	forcedCloseWait = time.Second

	// notifyBufSize is 1: the notification is "something is available", not a queue.
	notifyBufSize = 1
)

// controlEvent is a non-output frame recorded at the log offset it happened at, so the reader can
// deliver everything that came before it first.
type controlEvent struct {
	offset uint64
	frame  Frame
}

// dispatchOutcome tells a predispatch actor what happened when the manager tried to dispatch its
// terminal.start.
type dispatchOutcome struct {
	ok     bool
	reason string

	// The hub's channels arrive with the outcome rather than being set on the session by the
	// dispatching goroutine: everything the actor selects on must be written before the actor
	// exists, or handed to it, never assigned underneath it.
	disconnect <-chan struct{}
	overflow   <-chan struct{}
}

type commandKind int

const (
	cmdReserveAttach commandKind = iota
	cmdReleaseAttach
	cmdCommitAttach
	cmdDetach
	cmdInput
	cmdResize
	cmdEnd
	cmdInfo
)

// command is a request submitted to the actor. Every reply goes back on reply, which the
// submitter owns and the actor never blocks on (it is buffered).
type command struct {
	kind commandKind

	owner        Owner
	params       AttachParams
	attachmentID string
	data         []byte
	cols, rows   uint16
	reason       string
	decision     attachDecision

	reply chan cmdResult
}

type cmdResult struct {
	err        error
	attachment *Attachment
	decision   attachDecision
	info       SessionInfo
}

// session is one terminal session and the goroutine that owns it. Every field below the actor
// marker is touched only by run(); everything else is set once at construction.
type session struct {
	mgr *Manager

	id            string
	agentID       string
	nodeID        string
	containerID   string
	containerName string
	owner         Owner
	trigger       audit.Trigger
	startedAt     time.Time

	// custom is true when the browser asked for its own command instead of the default shells.
	// It travels on the started and attached frames so a resumed session still knows how its
	// shell was chosen.
	custom bool

	// ended is closed by the actor as it exits, so a caller waiting on a reply learns the
	// session is gone instead of blocking on an actor that will never answer.
	ended chan struct{}

	rawCh      chan wire.Envelope
	disconnect <-chan struct{}
	overflow   <-chan struct{}
	cmds       chan command
	dispatched chan dispatchOutcome
	writerDone chan struct{}

	sendCh     chan outboundEnvelope
	senderDone chan struct{}

	log *outputLog

	// ---- actor-owned below this line ----

	state string
	shell string
	// tried is the agent's shell probe trace, from terminal.started or a shell_not_found end.
	tried  []wire.TerminalShellProbe
	att    *attachment
	attGen uint64
	// attCtx is the current attachment's generation context, held so queued envelopes can be
	// tied to it and canceled together when that attachment is replaced.
	attCtx        context.Context //nolint:containedctx // see above
	attCancel     context.CancelFunc
	attachPending bool
	attachCount   int
	lastInputAt   time.Time
	attachedAt    *time.Time
	detachedAt    *time.Time

	lastAttachmentID string
	lastAbortReason  string

	outbound   []outboundEnvelope
	senderIdle bool

	// endCause is the reason a deliberate end was requested, remembered while the session is in
	// ending so the final audit record can name it even if the agent answers first.
	endCause             string
	agentReportedStopped bool
	agentDisconnected    bool
	endedBy              string
	exitCode             *int
	// processOutcome is what the agent's terminal.end said became of the process. Empty when no
	// end arrived, or when the agent predates the field: the audit reads both as unknown.
	processOutcome wire.ProcessOutcome
	endReason      string
	endCode        string
	endMessage     string
	endOffset      uint64
	forcedClose    bool

	// released is guarded by the manager's mutex, not by the actor: it is the manager's record
	// of whether this session's reservation has been given back.
	released bool
}

func (sess *session) idleTimeoutMs() int64 {
	return sess.mgr.cfg.MaxIdle.Milliseconds()
}

// run is the session actor. It is the only goroutine that changes session state, so every rule
// about ordering — an attach replacing an attachment, input admitted before or after it, a control
// event's offset — is decided at one point rather than defended with locks.
//
//nolint:gocyclo,cyclop // inherent: this select is the session's whole state machine
func (sess *session) run(lifecycleCtx context.Context) {
	defer sess.mgr.actors.Done()
	defer close(sess.ended)

	timers := newSessionTimers(sess.mgr.cfg, sess.mgr.startupTimeout, sess.mgr.endingTimeout)
	defer timers.stop()

	for sess.state != stateEnded {
		var (
			sendCh chan outboundEnvelope
			head   outboundEnvelope
		)

		if len(sess.outbound) > 0 && sess.senderIdle {
			sendCh = sess.sendCh
			head = sess.outbound[0]
		}

		// Agent frames are not read until the start has been dispatched. They cannot be
		// answered before the session knows it exists on the agent, and reading one early
		// would apply it to a state machine still sitting in predispatch. The channel is
		// buffered, so nothing is lost by leaving them there.
		rawCh := sess.rawCh
		if sess.state == statePredispatch {
			rawCh = nil
		}

		select {
		case outcome := <-sess.dispatched:
			sess.onDispatched(outcome, timers)

		case cmd := <-sess.cmds:
			sess.onCommand(&cmd, timers)

		case env := <-rawCh:
			sess.onAgentFrame(&env, timers)

		case <-sess.overflow:
			sess.overflow = nil

			sess.beginEnd(reasonControllerOverrun, "", timers)

		case <-sess.disconnect:
			sess.disconnect = nil

			sess.onAgentDisconnect()

		case sendCh <- head:
			sess.outbound = sess.outbound[1:]
			sess.senderIdle = false

		case <-sess.senderDone:
			sess.senderIdle = true

		case <-sess.writerDone:
			if sess.forcedClose {
				sess.finish()
			}

		case <-timers.forcedWait():
			sess.finish()

		case <-timers.startup():
			if sess.state == stateStarting {
				sess.beginEnd(reasonStartTimeout, "", timers)
			}

		case <-timers.lifetime():
			sess.beginEnd(reasonLifetimeExceeded, "", timers)

		case <-timers.idle():
			sess.onIdleTick(timers)

		case <-timers.ending():
			timers.stopEnding()
			sess.forceClose(timers)

		case <-timers.grace():
			if timers.graceAtt != nil {
				timers.graceAtt.abortNow()
			}

			timers.stopGrace()

		case <-lifecycleCtx.Done():
			// Final forced cleanup. Close has already tried the orderly path.
			sess.endReason = sess.causeOrDefault(reasonControllerShutdown)
			sess.finish()
		}
	}
}

// onDispatched moves a predispatch actor forward once the manager knows whether the agent got the
// start action.
func (sess *session) onDispatched(outcome dispatchOutcome, timers *sessionTimers) {
	sess.disconnect = outcome.disconnect
	sess.overflow = outcome.overflow

	if !outcome.ok {
		// Nothing was dispatched, so nothing needs stopping: the session ends here, and no
		// process was ever started.
		sess.endReason = outcome.reason
		sess.processOutcome = wire.ProcessNotStarted
		sess.finish()

		return
	}

	sess.state = stateStarting

	timers.startStartup()
	timers.startLifetime()
	timers.resetIdle()

	// An End or a Close serviced while the actor was still in predispatch only recorded a cause;
	// now that the session exists on the agent, it can be acted on. Without this the session
	// would run on in starting with nobody left to end it.
	if sess.endCause != "" {
		cause := sess.endCause
		sess.endCause = ""

		sess.beginEnd(cause, sess.endedBy, timers)
	}
}

// onAgentFrame handles one agent-origin envelope.
//
//nolint:exhaustive // only terminal.* envelopes are routed to a session's sink
func (sess *session) onAgentFrame(env *wire.Envelope, timers *sessionTimers) {
	switch env.Type {
	case wire.TypeTerminalStarted:
		sess.onStarted(env, timers)
	case wire.TypeTerminalOutput:
		sess.onOutput(env, timers)
	case wire.TypeTerminalEnd:
		sess.onAgentEnd(env)
	default:
	}
}

func (sess *session) onStarted(env *wire.Envelope, timers *sessionTimers) {
	var payload wire.TerminalStartedPayload

	err := json.Unmarshal(env.Payload, &payload)
	if err == nil {
		sess.shell = payload.Shell
		sess.tried = payload.Tried
	}

	timers.stopStartup()

	// A started that arrives while ending updates the record but is never forwarded: the browser
	// has already been told, or is about to be told, that the session is over.
	if sess.state == stateEnding {
		return
	}

	if sess.state == stateStarting {
		if sess.att == nil {
			sess.state = stateDetached
		} else {
			sess.state = stateAttached
		}
	}

	if sess.att != nil {
		_, end := sess.log.Bounds()
		sess.att.pushFirst(&Frame{
			Kind:          FrameStarted,
			SessionID:     sess.id,
			AttachmentID:  sess.att.id,
			Shell:         sess.shell,
			Tried:         sess.tried,
			Custom:        sess.custom,
			IdleTimeoutMs: sess.idleTimeoutMs(),
			Offset:        end,
		})
	}
}

func (sess *session) onOutput(env *wire.Envelope, timers *sessionTimers) {
	var payload wire.TerminalOutputPayload

	err := json.Unmarshal(env.Payload, &payload)
	if err != nil || len(payload.Data) == 0 {
		return
	}

	sess.log.Append(payload.Data)

	if sess.att == nil {
		return
	}

	start, _ := sess.log.Bounds()
	if sess.att.acked.Load() < start {
		// The reader has fallen out of the ring: what it has not written yet is already gone.
		sess.detachCurrent(reasonSlowClient, timers)

		return
	}

	sess.att.signal()
}

// onAgentEnd applies the agent's own terminal.end, which is the authoritative account of what
// happened to the exec — except when the controller asked for the stop, in which case the reason
// the controller asked for is what the audit records.
func (sess *session) onAgentEnd(env *wire.Envelope) {
	end := parseTerminalEnd(env.Payload)
	reason := end.Reason
	sess.exitCode = end.ExitCode
	sess.processOutcome = end.ProcessOutcome

	// A classified failure keeps its code: shell_not_found is not an exit, and the browser has to
	// be able to tell the difference between a session that ran and one that never started.
	sess.endCode = string(end.Code)
	sess.endMessage = end.Message

	if len(end.Tried) > 0 {
		sess.tried = end.Tried
	}

	if sess.state == stateEnding {
		if reason == reasonAgentStopped {
			sess.agentReportedStopped = true
			sess.endReason = sess.endCause
		} else {
			// The exec ended on its own before the stop landed: the agent's account wins and
			// the requested cause is recorded alongside it.
			sess.endReason = reason
		}

		sess.finish()

		return
	}

	sess.endReason = reason
	sess.finish()
}

func (sess *session) onAgentDisconnect() {
	sess.agentDisconnected = true

	if sess.state == stateEnding {
		sess.endReason = sess.causeOrDefault(reasonAgentDisconnected)
		sess.finish()

		return
	}

	sess.endReason = reasonAgentDisconnected
	sess.finish()
}

func (sess *session) onIdleTick(timers *sessionTimers) {
	if sess.mgr.cfg.MaxIdle <= 0 {
		return
	}

	idleFor := time.Since(sess.lastInputAt)
	if idleFor < sess.mgr.cfg.MaxIdle {
		timers.resetIdleTo(sess.mgr.cfg.MaxIdle - idleFor)

		return
	}

	sess.beginEnd(reasonIdleTimeout, "", timers)
}

// beginEnd moves the session into ending: a stop is enqueued for the agent at the head of the
// outbound queue, and a bounded wait starts for the agent's own terminal.end.
//
// Every deliberate end goes through here, controller_overrun and shutdown included, so the agent
// is always asked to detach before the controller forgets the session.
func (sess *session) beginEnd(cause, endedBy string, timers *sessionTimers) {
	if sess.state == stateEnding || sess.state == stateEnded {
		return
	}

	if sess.state == statePredispatch {
		// Nothing has been dispatched yet; the manager's dispatch step will be told to give up.
		sess.endCause = cause
		sess.endedBy = endedBy

		return
	}

	sess.state = stateEnding
	sess.endCause = cause
	sess.endedBy = endedBy

	timers.stopStartup()
	timers.stopIdle()
	timers.startEnding()

	sess.enqueueStop()

	if sess.att != nil {
		_, end := sess.log.Bounds()
		sess.endOffset = end
		sess.att.pushControl(end, &Frame{
			Kind:      FrameExit,
			Reason:    cause,
			SessionID: sess.id,
			ExitCode:  sess.exitCode,
		})
	}
}

// forceClose is the ending timeout expiring: the agent never answered, so the session is recorded
// on the controller's own account.
//
// A still-connected attachment is aborted, and then the actor waits for that writer — as a select
// state, so it keeps servicing everything else meanwhile. Finishing immediately would forget the
// session (map delete, sink unregistered, end record queued) while a browser writer was still
// mid-flush.
func (sess *session) forceClose(timers *sessionTimers) {
	sess.forcedClose = true
	sess.endReason = sess.causeOrDefault(reasonControllerShutdown)

	if sess.att == nil {
		sess.finish()

		return
	}

	sess.att.abortNow()

	// A token left by an earlier attachment's writer would answer for this one.
	select {
	case <-sess.writerDone:
	default:
	}

	timers.startForcedWait()
}

func (sess *session) causeOrDefault(fallback string) string {
	if sess.endCause != "" {
		return sess.endCause
	}

	return fallback
}

// finish is the single exit: it releases the reservation, unregisters the sink, drops the gauge,
// and queues the terminal.end record. It never blocks on the audit write.
func (sess *session) finish() {
	if sess.state == stateEnded {
		return
	}

	if sess.endReason == "" {
		sess.endReason = sess.causeOrDefault(reasonClientDisconnected)
	}

	sess.state = stateEnded

	if sess.att != nil {
		if _, end := sess.log.Bounds(); sess.endOffset == 0 {
			sess.endOffset = end
		}

		sess.att.pushControl(sess.endOffset, sess.finalFrame())

		if sess.forcedClose {
			sess.att.abortNow()
		}
	}

	sess.cancelGeneration()
	sess.mgr.forget(sess)
	sess.mgr.recordEndAudit(sess)
	sess.mgr.publishSessionChanged(sess, stateEnded)
}

// onCommand dispatches a manager-submitted command. Commands are how every public Manager method
// reaches session state: the method looks the session up under the manager's lock and submits, and
// the actor decides.
func (sess *session) onCommand(cmd *command, timers *sessionTimers) {
	switch cmd.kind {
	case cmdReserveAttach:
		sess.onReserveAttach(cmd)
	case cmdReleaseAttach:
		sess.attachPending = false

		reply(cmd, &cmdResult{})
	case cmdCommitAttach:
		sess.onCommitAttach(cmd, timers)
	case cmdDetach:
		sess.onDetachCommand(cmd, timers)
	case cmdInput:
		sess.onInput(cmd, timers)
	case cmdResize:
		sess.onResize(cmd)
	case cmdEnd:
		sess.onEndCommand(cmd, timers)
	case cmdInfo:
		reply(cmd, &cmdResult{info: sess.info()})
	}
}

// onReserveAttach is phase one of the two-phase attach: it decides, and marks the decision pending
// so no second attach can slip in while the caller writes the audit record.
//
// The order of the checks is the order of the answers a caller should get: what the session is
// before who is asking, then what the session is doing, then what this particular request conflicts
// with.
//

func (sess *session) onInput(cmd *command, timers *sessionTimers) {
	if sess.att == nil || sess.att.id != cmd.attachmentID {
		reply(cmd, &cmdResult{err: ErrStaleAttachment})

		return
	}

	if sess.state == stateEnding || sess.state == stateEnded {
		reply(cmd, &cmdResult{err: ErrSessionEnding})

		return
	}

	env, err := buildTerminalFrameEnvelope(wire.TypeTerminalInput, wire.TerminalInputPayload{
		SessionID: sess.id,
		Data:      cmd.data,
	})
	if err != nil {
		reply(cmd, &cmdResult{err: err})

		return
	}

	enqueueErr := sess.enqueue(&env)
	if enqueueErr != nil {
		reply(cmd, &cmdResult{err: enqueueErr})

		return
	}

	// Idle is measured from admitted stdin only. Output does not reset it — a session running
	// `top` unattended is idle in every sense that matters — and neither does a resize.
	sess.lastInputAt = time.Now()

	timers.resetIdle()

	reply(cmd, &cmdResult{})
}

func (sess *session) onResize(cmd *command) {
	if sess.att == nil || sess.att.id != cmd.attachmentID {
		reply(cmd, &cmdResult{err: ErrStaleAttachment})

		return
	}

	if sess.state == stateEnding || sess.state == stateEnded {
		reply(cmd, &cmdResult{err: ErrSessionEnding})

		return
	}

	env, err := buildTerminalFrameEnvelope(wire.TypeTerminalResize, wire.TerminalResizePayload{
		SessionID: sess.id,
		Cols:      cmd.cols,
		Rows:      cmd.rows,
	})
	if err != nil {
		reply(cmd, &cmdResult{err: err})

		return
	}

	reply(cmd, &cmdResult{err: sess.enqueue(&env)})
}

// nudgeResize sends the size twice, off by one row and then correct. A full-screen program only
// redraws when it is told the terminal changed, and after a re-attach the size it is told is the
// size it already had — so the nudge manufactures a change it will react to.
func (sess *session) nudgeResize(cols, rows uint16) {
	if cols == 0 || rows == 0 {
		return
	}

	nudged := rows + 1
	if rows == ^uint16(0) {
		nudged = rows - 1
	}

	for _, size := range [2]uint16{nudged, rows} {
		env, err := buildTerminalFrameEnvelope(wire.TypeTerminalResize, wire.TerminalResizePayload{
			SessionID: sess.id,
			Cols:      cols,
			Rows:      size,
		})
		if err != nil {
			return
		}

		enqueueErr := sess.enqueue(&env)
		if enqueueErr != nil {
			return
		}
	}
}

func (sess *session) onEndCommand(cmd *command, timers *sessionTimers) {
	if sess.state == stateEnding || sess.state == stateEnded {
		reply(cmd, &cmdResult{err: ErrSessionEnding})

		return
	}

	sess.beginEnd(cmd.reason, cmd.owner.Actor, timers)

	reply(cmd, &cmdResult{})
}

func (sess *session) info() SessionInfo {
	state := sess.state
	if state == statePredispatch {
		state = stateStarting
	}

	return SessionInfo{
		ID:            sess.id,
		ContainerID:   sess.containerID,
		ContainerName: sess.containerName,
		NodeID:        sess.nodeID,
		AgentID:       sess.agentID,
		Owner:         sess.owner,
		Shell:         sess.shell,
		State:         state,
		StartedAt:     sess.startedAt,
		// Stored with its monotonic reading, which the idle timer measures by; reported in UTC like
		// every other timestamp the API returns.
		LastInputAt: sess.lastInputAt.UTC(),
		AttachedAt:  sess.attachedAt,
		DetachedAt:  sess.detachedAt,
		AttachCount: sess.attachCount,
	}
}

func reply(cmd *command, res *cmdResult) {
	select {
	case cmd.reply <- *res:
	default:
	}
}
