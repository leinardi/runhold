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
	"sync"
	"sync/atomic"
	"time"

	"github.com/google/uuid"
)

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
	containerName   string
	nodeID          string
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
		containerName:   sess.containerName,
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
		Tried:           sess.tried,
		Custom:          sess.custom,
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
