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
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"github.com/leinardi/runhold/internal/audit"
	"github.com/leinardi/runhold/internal/config"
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
	// controller only ever claims it asked.
	endingTimeout = 5 * time.Second

	// abortGrace is how long a superseded or slow attachment's writer is given to deliver its
	// final exit frame before its socket is torn out from under it.
	abortGrace = time.Second

	// forcedCloseWait bounds the wait for an aborted writer to return once the ending timeout has
	// expired. Together with endingTimeout it stays inside the manager's orderly close budget.
	forcedCloseWait = time.Second

	// notifyBufSize is 1: the notification is "something is available", not a queue.
	notifyBufSize = 1
)

// FrameKind identifies a browser-facing frame the handler must serialize.
type FrameKind string

// Frame kinds handed to the WebSocket handler.
const (
	FrameStarted  FrameKind = "started"
	FrameAttached FrameKind = "attached"
	FrameOutput   FrameKind = "stdout"
	FrameExit     FrameKind = "exit"
	FrameError    FrameKind = "error"
)

// Frame is one browser-facing message. The handler owns the JSON shape; this carries the facts.
type Frame struct {
	Kind FrameKind

	// Offset is the log offset the reader has consumed through after this frame, and the value
	// to pass to Ack once it has actually been written. Only meaningful for FrameOutput.
	Offset uint64

	Data            []byte
	SessionID       string
	AttachmentID    string
	Shell           string
	IdleTimeoutMs   int64
	ReplayTruncated bool
	Reason          string
	ExitCode        *int
	Code            string
	Message         string
}

// Attachment is one browser WebSocket's handle on a session. Exactly one attachment is live at a
// time; the session outlives all of them.
//
// The three signals are distinct on purpose. Notify says something is available and the handler
// should Poll until it comes up empty. Abort says stop writing now and close the socket — it is
// the only one that interrupts an in-flight write. WriterDone is the handler telling the actor
// that its write loop has returned, which the actor waits on as a select state during a forced
// close rather than blocking on it.
type Attachment struct {
	ID        string
	SessionID string
	AgentID   string

	// Shell is empty while the session is still starting; the started frame carries it once the
	// agent reports which interpreter it resolved.
	Shell string

	// ReplayTruncated reports that output older than the replay buffer was discarded, so the
	// browser can say so rather than showing a replay that silently begins mid-stream.
	ReplayTruncated bool

	// IdleTimeoutMs is 0 when no idle timeout is configured.
	IdleTimeoutMs int64

	Notify     <-chan struct{}
	Abort      <-chan struct{}
	Poll       func() (Frame, bool)
	Ack        func(offset uint64)
	WriterDone func()
}

// attachment is the actor-side half of an Attachment.
//
// Ownership is split, and the split is what keeps Poll off the actor's goroutine: the actor owns
// the log offsets and every control event's position; the reader owns cursor, which only Poll
// touches, and acked, which only Ack writes and only the actor reads. controls is the one shared
// structure, under its own mutex, because both sides touch it.
type attachment struct {
	id  string
	gen uint64

	mu       sync.Mutex
	first    *Frame
	controls []controlEvent

	// cursor is the reader's position in the output log. Only Poll touches it.
	cursor uint64

	// acked is the offset the reader has actually written to its socket. The actor compares it
	// with the log's oldest retained offset to detect a reader that has fallen out of the ring.
	acked atomic.Uint64

	notify chan struct{}
	abort  chan struct{}

	abortOnce sync.Once
}

// controlEvent is a non-output frame recorded at the log offset it happened at, so the reader can
// deliver everything that came before it first.
type controlEvent struct {
	offset uint64
	frame  Frame
}

// outboundEnvelope is one queued controller→agent message. gen ties it to the attachment that
// produced it, so a replacement can purge what the previous attachment had not sent yet; a stop
// envelope carries gen 0 and belongs to the session rather than to any attachment.
type outboundEnvelope struct {
	env wire.Envelope
	gen uint64
	ctx context.Context //nolint:containedctx // the entry is a deferred send; its context is what the sender rechecks before making it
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

// attachDecision is what reserveAttach worked out and commitAttach later acts on. It is also what
// the caller audits in between.
type attachDecision struct {
	attachmentID    string
	superseded      bool
	sameClient      bool
	takeover        bool
	replayTruncated bool
	agentID         string
	shell           string
	containerID     string
	nodeID          string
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

	state  string
	shell  string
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
	endReason            string
	endCode              string
	endMessage           string
	endOffset            uint64
	forcedClose          bool

	// released is guarded by the manager's mutex, not by the actor: it is the manager's record
	// of whether this session's reservation has been given back.
	released bool
}

func (sess *session) idleTimeoutMs() int64 {
	return sess.mgr.cfg.MaxIdle.Milliseconds()
}

// newAttachment creates the reader-side state for one browser connection. replayFrom is where its
// cursor starts: the oldest retained byte for a re-attach (it wants the replay), the current end
// for a fresh start (there is nothing to replay).
func newAttachment(attachmentID string, gen, replayFrom uint64) *attachment {
	att := &attachment{
		id:     attachmentID,
		gen:    gen,
		cursor: replayFrom,
		notify: make(chan struct{}, notifyBufSize),
		abort:  make(chan struct{}),
	}

	// acked starts at the replay cursor rather than at zero: the reader has not fallen behind
	// before it has written anything, and a zero here would read as "256 KiB behind" the moment
	// the log has wrapped.
	att.acked.Store(replayFrom)

	return att
}

// signal wakes the reader. It never blocks: the channel means "look again", so a pending
// notification already says everything a second one would.
func (att *attachment) signal() {
	select {
	case att.notify <- struct{}{}:
	default:
	}
}

// abortNow closes the abort channel. Idempotent — several paths can decide an attachment is over.
func (att *attachment) abortNow() {
	att.abortOnce.Do(func() { close(att.abort) })
}

// pushFirst records the frame that must precede everything else on this attachment.
func (att *attachment) pushFirst(frame *Frame) {
	att.mu.Lock()
	att.first = frame
	att.mu.Unlock()

	att.signal()
}

// pushControl records a control frame at the offset it happened at.
func (att *attachment) pushControl(offset uint64, frame *Frame) {
	att.mu.Lock()
	att.controls = append(att.controls, controlEvent{offset: offset, frame: *frame})
	att.mu.Unlock()

	att.signal()
}

// poll returns the next frame for this attachment, or false when there is nothing to send yet.
//
// Order is fixed: the first frame (started or attached) precedes everything, then output strictly
// below the next control event's offset, then that control event. An exit recorded before the
// session ever started has no first frame in front of it, which is how a start failure reaches the
// browser as the only frame it ever sees.
func (att *attachment) poll(log *outputLog) (Frame, bool) {
	att.mu.Lock()

	if att.first != nil {
		frame := *att.first
		att.first = nil

		att.mu.Unlock()

		return frame, true
	}

	var (
		hasControl bool
		control    controlEvent
	)

	if len(att.controls) > 0 {
		hasControl = true
		control = att.controls[0]
	}

	att.mu.Unlock()

	frame, ok := att.pollOutput(log, hasControl, control.offset)
	if ok {
		return frame, true
	}

	if !hasControl || att.cursor < control.offset {
		return Frame{}, false
	}

	att.mu.Lock()
	att.controls = att.controls[1:]
	att.mu.Unlock()

	return control.frame, true
}

// pollOutput reads whatever output is available below limit (when a control event is waiting).
func (att *attachment) pollOutput(log *outputLog, hasLimit bool, limit uint64) (Frame, bool) {
	data, next, err := log.ReadFrom(att.cursor)
	if err != nil {
		// The reader fell out of the ring. Advancing the cursor here would serve the wrong
		// bytes, so nothing is returned; the actor's own acked check is about to detach this
		// attachment with slow_client.
		return Frame{}, false
	}

	if hasLimit && next > limit {
		if limit <= att.cursor {
			return Frame{}, false
		}

		data = data[:limit-att.cursor]
		next = limit
	}

	if len(data) == 0 {
		return Frame{}, false
	}

	att.cursor = next

	return Frame{Kind: FrameOutput, Data: data, Offset: next}, true
}

// external builds the handle handed to the WebSocket handler.
func (att *attachment) external(sess *session, replayTruncated bool) *Attachment {
	return &Attachment{
		ID:              att.id,
		SessionID:       sess.id,
		AgentID:         sess.agentID,
		Shell:           sess.shell,
		ReplayTruncated: replayTruncated,
		IdleTimeoutMs:   sess.idleTimeoutMs(),
		Notify:          att.notify,
		Abort:           att.abort,
		Poll:            func() (Frame, bool) { return att.poll(sess.log) },
		Ack:             func(offset uint64) { att.acked.Store(offset) },
		WriterDone: func() {
			select {
			case sess.writerDone <- struct{}{}:
			default:
			}
		},
	}
}

// run is the session actor. It is the only goroutine that changes session state, so every rule
// about ordering — an attach replacing an attachment, input admitted before or after it, a control
// event's offset — is decided at one point rather than defended with locks.
//
//nolint:gocyclo,cyclop // inherent: this select is the session's whole state machine
func (sess *session) run(lifecycleCtx context.Context) {
	defer sess.mgr.actors.Done()
	defer close(sess.ended)

	timers := newSessionTimers(sess.mgr.cfg, sess.mgr.startupTimeout)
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
		// Nothing was dispatched, so nothing needs stopping: the session ends here.
		sess.endReason = outcome.reason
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

	// A classified failure keeps its code: shell_not_found is not an exit, and the browser has to
	// be able to tell the difference between a session that ran and one that never started.
	sess.endCode = string(end.Code)
	sess.endMessage = end.Message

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

// finalFrame is the last frame an attachment receives. A classified failure the agent reported is
// an error frame, not an exit: nothing ran, so there is no exit to report.
func (sess *session) finalFrame() *Frame {
	if sess.endCode != "" {
		return &Frame{
			Kind:      FrameError,
			Code:      sess.endCode,
			Message:   sess.endMessage,
			SessionID: sess.id,
		}
	}

	return &Frame{
		Kind:      FrameExit,
		Reason:    sess.endReason,
		SessionID: sess.id,
		ExitCode:  sess.exitCode,
	}
}

// enqueueStop puts a terminal.stop at the head of the outbound queue. It jumps the queue because
// what is ahead of it is typing for a session that is over, and it carries no generation because
// it belongs to the session rather than to whichever attachment happens to be current.
func (sess *session) enqueueStop() {
	env, err := buildTerminalStopEnvelope(sess.id)
	if err != nil {
		return
	}

	// Deliberately not opsCtx. Close cancels that before it ends the sessions, and a stop queued
	// under it would be discarded by the sender's recheck — so shutdown would forget every
	// session without ever asking an agent to detach, which is the whole reason StopTerminal runs
	// first. lifecycleCtx is canceled only as the final forced cleanup, after the orderly path
	// has had its budget.
	sess.outbound = append(
		[]outboundEnvelope{{env: env, gen: 0, ctx: sess.mgr.lifecycleCtx}},
		sess.outbound...,
	)
}

// enqueue adds an envelope for the current attachment's generation.
func (sess *session) enqueue(env *wire.Envelope) error {
	if len(sess.outbound) >= outboundQueueSize {
		return ErrOutboundFull
	}

	entry := outboundEnvelope{env: *env, gen: sess.attGen, ctx: sess.mgr.opsCtx}
	if sess.att != nil {
		entry.ctx = sess.attCtx
	}

	sess.outbound = append(sess.outbound, entry)

	return nil
}

// purgeGeneration drops everything the outgoing attachment had queued but not yet handed to the
// sender, and cancels its context so an in-flight send stops too.
//
// The linearization rule this implements: input admitted before a replacement may still reach the
// agent, input ordered after it cannot. Absolute prevention would need generation fencing on the
// agent side.
func (sess *session) purgeGeneration(gen uint64) {
	kept := sess.outbound[:0]

	for _, entry := range sess.outbound {
		if entry.gen != gen {
			kept = append(kept, entry)
		}
	}

	sess.outbound = kept
}

func (sess *session) cancelGeneration() {
	if sess.attCancel != nil {
		sess.attCancel()
		sess.attCancel = nil
	}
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

func (sess *session) onReserveAttach(cmd *command) {
	if sess.owner != cmd.owner {
		reply(cmd, &cmdResult{err: ErrNotOwner})

		return
	}

	if sess.mgr.isClosing() {
		reply(cmd, &cmdResult{err: ErrClosing})

		return
	}

	switch sess.state {
	case statePredispatch, stateStarting:
		reply(cmd, &cmdResult{err: ErrSessionStarting})

		return
	case stateEnding, stateEnded:
		reply(cmd, &cmdResult{err: ErrSessionEnding})

		return
	}

	if sess.attachPending {
		reply(cmd, &cmdResult{err: ErrAlreadyAttached})

		return
	}

	// A client retrying with the ID that was aborted gets told why it was aborted, rather than a
	// generic conflict it cannot act on.
	if cmd.params.PreviousAttachmentID != "" &&
		cmd.params.PreviousAttachmentID == sess.lastAttachmentID &&
		sess.lastAbortReason != "" {
		reply(cmd, &cmdResult{err: &PreviousAbortedError{Reason: sess.lastAbortReason}})

		return
	}

	decision := attachDecision{
		attachmentID:    uuid.New().String(),
		replayTruncated: sess.log.Truncated(),
		agentID:         sess.agentID,
		shell:           sess.shell,
		containerID:     sess.containerID,
		nodeID:          sess.nodeID,
	}

	if sess.att != nil {
		switch {
		case cmd.params.PreviousAttachmentID == sess.att.id:
			// The same client reconnecting. It already knows it lost the socket; replacing its
			// own attachment cannot surprise anyone.
			decision.sameClient = true
		case cmd.params.Takeover:
			decision.superseded = true
			decision.takeover = true
		default:
			reply(cmd, &cmdResult{err: ErrAlreadyAttached})

			return
		}
	}

	sess.attachPending = true

	reply(cmd, &cmdResult{decision: decision})
}

// onCommitAttach is phase two: the audit record is written, so the replacement can become real.
// The session may have ended in between, in which case the caller is told why and the audit trail
// reads attach then end, which is what happened.
func (sess *session) onCommitAttach(cmd *command, timers *sessionTimers) {
	sess.attachPending = false

	if sess.state == stateEnding || sess.state == stateEnded {
		reply(cmd, &cmdResult{err: ErrSessionEnding})

		return
	}

	// A replacement emits no terminal.detach record: it is one attach event, not an attach and a
	// detach.
	previous := sess.att
	if previous != nil {
		sess.retireAttachment(previous, reasonSuperseded, timers)
	}

	start, _ := sess.log.Bounds()

	sess.attGen++
	attCtx, attCancel := context.WithCancel(sess.mgr.opsCtx)
	sess.attCtx = attCtx
	sess.attCancel = attCancel

	att := newAttachment(cmd.decision.attachmentID, sess.attGen, start)
	sess.att = att
	sess.state = stateAttached
	sess.attachCount++

	now := time.Now().UTC()
	sess.attachedAt = &now
	sess.detachedAt = nil
	sess.lastInputAt = time.Now()

	timers.resetIdle()

	att.pushFirst(&Frame{
		Kind:            FrameAttached,
		SessionID:       sess.id,
		AttachmentID:    att.id,
		Shell:           sess.shell,
		IdleTimeoutMs:   sess.idleTimeoutMs(),
		ReplayTruncated: cmd.decision.replayTruncated,
	})

	sess.nudgeResize(cmd.params.Cols, cmd.params.Rows)

	reply(
		cmd,
		&cmdResult{attachment: att.external(sess, cmd.decision.replayTruncated)},
	)

	sess.mgr.publishSessionChanged(sess, stateAttached)
}

// retireAttachment takes an attachment out of service. Every path through here closes Abort, so a
// writer is never left blocked on a socket the session has stopped serving; what differs is when.
//
// A reader that is gone (its connection dropped, or its read deadline expired) is aborted at once:
// there is nobody to deliver the reason to. A reader that is being displaced or has fallen behind
// is told why first — best effort, because the fencing in Attach is what actually protects it, so
// a missed reason costs a nicer message and nothing more. It gets a grace period only if it is
// caught up; a reader already behind has proved it will not drain in time.
func (sess *session) retireAttachment(att *attachment, reason string, timers *sessionTimers) {
	sess.purgeGeneration(att.gen)
	sess.cancelGeneration()

	if reason == reasonClientDisconnected || reason == reasonReadDeadline {
		// Nothing is remembered for an ordinary drop. The abort memory exists to tell a client
		// its attachment was taken away — and a client that merely lost its socket did not lose
		// it to anyone. Remembering these would answer every reconnect with "your attachment was
		// aborted" instead of attaching it, which is the whole resume path.
		att.abortNow()

		return
	}

	sess.rememberAbort(att, reason)

	_, end := sess.log.Bounds()
	att.pushControl(end, &Frame{Kind: FrameExit, Reason: reason, SessionID: sess.id})

	if att.acked.Load() < end {
		att.abortNow()

		return
	}

	timers.startGrace(att)
}

func (sess *session) rememberAbort(att *attachment, reason string) {
	sess.lastAttachmentID = att.id
	sess.lastAbortReason = reason
}

// onDetachCommand handles a browser going away. A detach naming an attachment that is no longer
// current is a no-op: it is the deferred cleanup of a connection that was already replaced.
func (sess *session) onDetachCommand(cmd *command, timers *sessionTimers) {
	if sess.att == nil || sess.att.id != cmd.attachmentID {
		reply(cmd, &cmdResult{})

		return
	}

	if sess.state == statePredispatch || sess.state == stateStarting {
		// The browser left before the session ever started. There is nobody to resume it, so it
		// ends — but it ends through ending like everything else, so the agent is asked to
		// detach. Finishing here directly would unregister the sink and forget the session while
		// the exec kept running on the node, streaming into nothing.
		sess.beginEnd(reasonClientDisconnected, "", timers)

		reply(cmd, &cmdResult{})

		return
	}

	sess.detachCurrent(cmd.reason, timers)

	reply(cmd, &cmdResult{})
}

// detachCurrent retires the current attachment and leaves the session alive and detached.
func (sess *session) detachCurrent(reason string, timers *sessionTimers) {
	att := sess.att
	if att == nil {
		return
	}

	sess.att = nil
	if sess.state == stateAttached {
		sess.state = stateDetached
	}

	now := time.Now().UTC()
	sess.detachedAt = &now

	sess.retireAttachment(att, reason, timers)

	sess.mgr.queueDetachAudit(sess, reason)
	sess.mgr.publishSessionChanged(sess, stateDetached)
}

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
		LastInputAt:   sess.lastInputAt,
		AttachedAt:    sess.attachedAt,
		DetachedAt:    sess.detachedAt,
		AttachCount:   sess.attachCount,
	}
}

func reply(cmd *command, res *cmdResult) {
	select {
	case cmd.reply <- *res:
	default:
	}
}

// sessionTimers owns every timer the actor selects on. Keeping them together is what lets the
// actor's select read as a list of events rather than a list of nil checks.
type sessionTimers struct {
	maxIdle     time.Duration
	maxLifetime time.Duration
	startupFor  time.Duration

	startupT  *time.Timer
	lifetimeT *time.Timer
	idleT     *time.Timer
	endingT   *time.Timer
	forcedT   *time.Timer
	graceT    *time.Timer
	graceAtt  *attachment
}

//nolint:gocritic // hugeParam: by-value config is the wiring convention, see terminal.New
func newSessionTimers(cfg config.TerminalConfig, startupFor time.Duration) *sessionTimers {
	return &sessionTimers{
		maxIdle:     cfg.MaxIdle,
		maxLifetime: cfg.MaxSessionLifetime,
		startupFor:  startupFor,
	}
}

func (timers *sessionTimers) startStartup() {
	timers.startupT = time.NewTimer(timers.startupFor)
}

func (timers *sessionTimers) stopStartup() {
	if timers.startupT != nil {
		timers.startupT.Stop()
		timers.startupT = nil
	}
}

func (timers *sessionTimers) startLifetime() {
	if timers.maxLifetime > 0 {
		timers.lifetimeT = time.NewTimer(timers.maxLifetime)
	}
}

func (timers *sessionTimers) resetIdle() {
	timers.resetIdleTo(timers.maxIdle)
}

func (timers *sessionTimers) resetIdleTo(after time.Duration) {
	if timers.maxIdle <= 0 {
		return
	}

	if timers.idleT == nil {
		timers.idleT = time.NewTimer(after)

		return
	}

	timers.idleT.Stop()
	timers.idleT.Reset(after)
}

func (timers *sessionTimers) stopIdle() {
	if timers.idleT != nil {
		timers.idleT.Stop()
		timers.idleT = nil
	}
}

func (timers *sessionTimers) startEnding() {
	timers.endingT = time.NewTimer(endingTimeout)
}

func (timers *sessionTimers) stopEnding() {
	if timers.endingT != nil {
		timers.endingT.Stop()
		timers.endingT = nil
	}
}

// startForcedWait bounds how long the actor waits for an aborted writer to return before it
// records the end anyway.
func (timers *sessionTimers) startForcedWait() {
	timers.forcedT = time.NewTimer(forcedCloseWait)
}

// startGrace remembers which attachment the grace applies to. By the time it fires, the session's
// current attachment is usually the replacement — aborting that one would close the socket of the
// client that just successfully took over.
//
// Only one grace is tracked at a time. A second retirement inside the window closes the first
// attachment's Abort immediately rather than forgetting it: cutting a best-effort grace short
// costs a nicer farewell message, while dropping it would leave a writer without its backstop.
func (timers *sessionTimers) startGrace(att *attachment) {
	if timers.graceAtt != nil && timers.graceAtt != att {
		timers.graceAtt.abortNow()
	}

	timers.stopGrace()

	timers.graceAtt = att
	timers.graceT = time.NewTimer(abortGrace)
}

func (timers *sessionTimers) stopGrace() {
	if timers.graceT != nil {
		timers.graceT.Stop()
		timers.graceT = nil
	}

	timers.graceAtt = nil
}

func (timers *sessionTimers) startup() <-chan time.Time  { return timerChan(timers.startupT) }
func (timers *sessionTimers) lifetime() <-chan time.Time { return timerChan(timers.lifetimeT) }
func (timers *sessionTimers) idle() <-chan time.Time     { return timerChan(timers.idleT) }
func (timers *sessionTimers) ending() <-chan time.Time   { return timerChan(timers.endingT) }
func (timers *sessionTimers) forcedWait() <-chan time.Time {
	return timerChan(timers.forcedT)
}
func (timers *sessionTimers) grace() <-chan time.Time { return timerChan(timers.graceT) }

// timerChan returns nil for an unset timer, which a select case treats as never ready.
func timerChan(timer *time.Timer) <-chan time.Time {
	if timer == nil {
		return nil
	}

	return timer.C
}

func (timers *sessionTimers) stop() {
	timers.stopStartup()
	timers.stopIdle()
	timers.stopGrace()

	if timers.lifetimeT != nil {
		timers.lifetimeT.Stop()
	}

	timers.stopEnding()

	if timers.forcedT != nil {
		timers.forcedT.Stop()
	}
}

// runSender is the one goroutine allowed to hand envelopes to the hub for this session. It exists
// so that a blocked SendWait stalls this session's outbound queue and nothing else — not the
// actor, and not another session.
func (sess *session) runSender(lifecycleCtx context.Context) {
	for {
		select {
		case entry := <-sess.sendCh:
			// Rechecked here rather than only at enqueue: an attachment can be replaced while
			// its envelope sits in the queue, and that is exactly the input that must not land.
			if entry.ctx.Err() == nil {
				//nolint:contextcheck // the entry carries the context it was queued under; the
				// sender's own lifecycle context would not cancel with the attachment
				_ = sess.mgr.hub.SendWait(entry.ctx, sess.agentID, &entry.env)
			}

			select {
			case sess.senderDone <- struct{}{}:
			case <-sess.ended:
				return
			case <-lifecycleCtx.Done():
				return
			}
		case <-sess.ended:
			// Without this the sender would park on sendCh for the life of the process,
			// keeping the session — and its pre-allocated 256 KiB output ring — reachable
			// long after the session itself is over.
			return
		case <-lifecycleCtx.Done():
			return
		}
	}
}

func buildTerminalFrameEnvelope(msgType wire.MessageType, payload any) (wire.Envelope, error) {
	data, err := json.Marshal(payload)
	if err != nil {
		return wire.Envelope{}, fmt.Errorf("marshal terminal frame: %w", err)
	}

	return wire.Envelope{
		Type:    msgType,
		ID:      uuid.New().String(),
		TS:      time.Now().UTC(),
		Payload: data,
	}, nil
}
