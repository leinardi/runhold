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

package hub

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// streamsHub is a Hub with only what log-stream routing touches: sessions, the stream registry and
// a bus to observe what reaches the browser.
func streamsHub(sessions ...*session) (*Hub, *eventbus.Subscription) {
	agentHub := &Hub{
		sessions: make(map[string]*session),
		streams:  make(map[string]*streamEntry),
		bus:      eventbus.New(),
	}

	for _, sess := range sessions {
		agentHub.sessions[sess.agentID] = sess
	}

	return agentHub, agentHub.bus.Subscribe()
}

func liveSession(agentID string, protocol int) *session {
	sess := &session{
		agentID: agentID,
		sendCh:  make(chan wire.Envelope, 16),
		done:    make(chan struct{}),
	}

	if protocol >= 0 {
		sess.protocolVersion.Store(int64(protocol))
		sess.helloSeen.Store(true)
	}

	return sess
}

func rawJSON(t *testing.T, payload any) json.RawMessage {
	t.Helper()

	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	return raw
}

// published returns the next event on sub, or false when nothing arrives shortly.
func published(sub *eventbus.Subscription) (eventbus.Event, bool) {
	select {
	case evt := <-sub.C():
		return evt, true
	case <-time.After(100 * time.Millisecond):
		return eventbus.Event{}, false
	}
}

// publishedLine is the first line of the next published chunk.
func publishedLine(t *testing.T, sub *eventbus.Subscription) string {
	t.Helper()

	evt, ok := published(sub)
	if !ok {
		t.Fatal("no chunk was published")
	}

	payload, isChunk := evt.Payload.(wire.LogsChunkPayload)
	if !isChunk || len(payload.Lines) == 0 {
		t.Fatalf("published %v, want a chunk with a line", evt.Payload)
	}

	return payload.Lines[0].Line
}

func chunk(streamID, line string) wire.LogsChunkPayload {
	return wire.LogsChunkPayload{StreamID: streamID, Lines: []wire.LogLine{{Line: line}}}
}

func TestLogFrames_OnlyTheOwningSessionFeedsAStream(t *testing.T) {
	t.Parallel()

	owner := liveSession("agent-a", wire.ProtocolVersion)
	other := liveSession("agent-b", wire.ProtocolVersion)
	agentHub, sub := streamsHub(owner, other)

	agentHub.streams["s1"] = &streamEntry{
		agentID: "agent-a",
		owner:   owner,
		kind:    StreamKindContainer,
	}

	cases := []struct {
		name string
		from *session
		id   string
	}{
		{name: "unknown stream", from: owner, id: "nobody-started-this"},
		{name: "stream served by another agent", from: other, id: "s1"},
		// The same agent on a session that replaced the one the stream started on: frames from
		// the old socket's stream are not the new socket's to deliver, nor the reverse.
		{
			name: "stale session of the same agent",
			from: liveSession("agent-a", wire.ProtocolVersion),
			id:   "s1",
		},
	}

	for _, tc := range cases {
		agentHub.handleLogsChunk(tc.from, rawJSON(t, chunk(tc.id, "forged")))
		agentHub.handleLogsEnd(
			tc.from,
			rawJSON(t, wire.LogsEndPayload{StreamID: tc.id, Reason: "eof"}),
		)

		if evt, ok := published(sub); ok {
			t.Errorf("%s: published %v, want the frames dropped", tc.name, evt.Type)
		}
	}

	if _, ok := agentHub.StreamAgentID("s1"); !ok {
		t.Fatal("a forged logs.end removed the stream")
	}

	agentHub.handleLogsChunk(owner, rawJSON(t, chunk("s1", "real")))

	evt, ok := published(sub)
	if !ok || evt.Type != eventbus.EventLogsChunk {
		t.Fatalf("the owning session's chunk was not published (got %v)", evt.Type)
	}

	agentHub.handleLogsEnd(owner, rawJSON(t, wire.LogsEndPayload{StreamID: "s1", Reason: "eof"}))

	if evt, ok = published(sub); !ok || evt.Type != eventbus.EventLogsEnd {
		t.Fatalf("the owning session's end was not published (got %v)", evt.Type)
	}

	if _, ok := agentHub.StreamAgentID("s1"); ok {
		t.Error("the owning session's logs.end left the stream registered")
	}
}

// The agent redacts before it retains; the controller redacts again for an agent that did not, and
// only for the agent's own logs — a workload's output is passed through as it was written.
func TestLogChunks_AgentStreamsAreRedactedOnPublish(t *testing.T) {
	t.Parallel()

	sess := liveSession("agent-a", wire.ProtocolVersion)
	agentHub, sub := streamsHub(sess)

	agentHub.streams["agent"] = &streamEntry{agentID: "agent-a", owner: sess, kind: StreamKindAgent}
	agentHub.streams["ctr"] = &streamEntry{
		agentID: "agent-a",
		owner:   sess,
		kind:    StreamKindContainer,
	}

	const secret = "dial tcp://user:hunter2@host:2376 refused"

	agentHub.handleLogsChunk(sess, rawJSON(t, chunk("agent", secret)))

	if got := publishedLine(t, sub); strings.Contains(got, "hunter2") {
		t.Errorf("agent log line published unredacted: %q", got)
	}

	agentHub.handleLogsChunk(sess, rawJSON(t, chunk("ctr", secret)))

	if got := publishedLine(t, sub); got != secret {
		t.Errorf("container log line = %q, want it untouched", got)
	}
}

func TestSendAndRegisterStreamIf_GatesOnTheLiveSession(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		session *session
		want    error
	}{
		{name: "no hello yet", session: liveSession("agent-a", -1), want: ErrAgentUnsupported},
		{
			name:    "older protocol",
			session: liveSession("agent-a", wire.ProtocolVersionAgentLogs-1),
			want:    ErrAgentUnsupported,
		},
		{
			name:    "supported",
			session: liveSession("agent-a", wire.ProtocolVersionAgentLogs),
			want:    nil,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			agentHub, _ := streamsHub(tc.session)

			err := agentHub.SendAndRegisterStreamIf(
				"s1",
				"agent-a",
				StreamKindAgent,
				&wire.Envelope{
					ID: "start",
				},
				wire.ProtocolVersionAgentLogs,
				MaxAgentLogStreamsPerAgent,
			)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}

			_, registered := agentHub.StreamAgentID("s1")
			if registered != (tc.want == nil) {
				t.Errorf("registered = %v after err %v", registered, err)
			}

			if queued := len(
				tc.session.sendCh,
			); queued != map[bool]int{true: 1, false: 0}[tc.want == nil] {
				t.Errorf("queued %d start frames", queued)
			}
		})
	}
}

func TestSendAndRegisterStreamIf_CapsStreamsPerAgentAndOverall(t *testing.T) {
	t.Parallel()

	sess := liveSession("agent-a", wire.ProtocolVersion)
	agentHub, _ := streamsHub(sess)

	start := func(streamID string) error {
		return agentHub.SendAndRegisterStreamIf(streamID, "agent-a", StreamKindAgent,
			&wire.Envelope{ID: streamID}, wire.ProtocolVersionAgentLogs, MaxAgentLogStreamsPerAgent)
	}

	// Streams of another kind do not count against the agent-logs cap.
	agentHub.streams["ctr"] = &streamEntry{
		agentID: "agent-a",
		owner:   sess,
		kind:    StreamKindContainer,
	}

	for i := range MaxAgentLogStreamsPerAgent {
		err := start("s" + string(rune('0'+i)))
		if err != nil {
			t.Fatalf("stream %d within the cap: %v", i, err)
		}
	}

	err := start("one-too-many")
	if !errors.Is(err, ErrTooManyStreams) {
		t.Fatalf("stream past the per-agent cap: err = %v, want ErrTooManyStreams", err)
	}

	if _, ok := agentHub.StreamAgentID("one-too-many"); ok {
		t.Error("a refused stream was registered")
	}

	// The global cap holds even when every agent is under its own.
	for i := range maxStreamsPerKind {
		agentHub.streams["other-"+string(rune('A'+i))] = &streamEntry{
			agentID: "agent-z",
			kind:    StreamKindAgent,
		}
	}

	agentHub.UnregisterStream("s0")

	err = start("global")
	if !errors.Is(err, ErrTooManyStreams) {
		t.Errorf("stream past the global cap: err = %v, want ErrTooManyStreams", err)
	}
}

// A browser that goes away without stopping its stream must not hold one of the agent's slots for
// good: an unrenewed stream is reclaimed when a slot is next wanted, and its agent is told to stop.
func TestSendAndRegisterStreamIf_ReclaimsStreamsNobodyRenewed(t *testing.T) {
	t.Parallel()

	sess := liveSession("agent-a", wire.ProtocolVersion)
	agentHub, sub := streamsHub(sess)

	now := time.Date(2026, 6, 3, 14, 0, 0, 0, time.UTC)
	agentHub.streamClock = func() time.Time { return now }

	start := func(streamID string) error {
		return agentHub.SendAndRegisterStreamIf(streamID, "agent-a", StreamKindAgent,
			&wire.Envelope{ID: streamID}, wire.ProtocolVersionAgentLogs, MaxAgentLogStreamsPerAgent)
	}

	for _, streamID := range []string{"kept", "left-1", "left-2", "left-3"} {
		err := start(streamID)
		if err != nil {
			t.Fatalf("start %s: %v", streamID, err)
		}
	}

	for len(sess.sendCh) > 0 {
		<-sess.sendCh
	}

	// Before any lease runs out the cap holds.
	err := start("early")
	if !errors.Is(err, ErrTooManyStreams) {
		t.Fatalf("a fifth stream inside the lease: err = %v, want ErrTooManyStreams", err)
	}

	now = now.Add(AgentStreamLease / 2)

	if !agentHub.RenewStream("kept") {
		t.Fatal("renewing a registered stream reported it gone")
	}

	now = now.Add(AgentStreamLease/2 + time.Second)

	err = start("fresh")
	if err != nil {
		t.Fatalf("a stream once the others were abandoned: %v", err)
	}

	for streamID, want := range map[string]bool{"kept": true, "fresh": true, "left-1": false, "left-2": false, "left-3": false} {
		if _, ok := agentHub.StreamAgentID(streamID); ok != want {
			t.Errorf("%s registered = %v, want %v", streamID, ok, want)
		}
	}

	stops := 0

	for len(sess.sendCh) > 0 {
		env := <-sess.sendCh

		var action wire.ActionRequestPayload
		if json.Unmarshal(env.Payload, &action) == nil && action.Action == wire.ActionLogsStop {
			stops++
		}
	}

	if stops != 3 {
		t.Errorf("sent %d logs.stop to the agent, want one per reclaimed stream", stops)
	}

	ends := 0

	for {
		evt, ok := published(sub)
		if !ok {
			break
		}

		if payload, isEnd := evt.Payload.(wire.LogsEndPayload); isEnd &&
			payload.Reason == streamEndExpired {
			ends++
		}
	}

	if ends != 3 {
		t.Errorf("published %d expired logs.end, want 3", ends)
	}

	if agentHub.RenewStream("left-1") {
		t.Error("renewing a reclaimed stream reported it still registered")
	}
}

func TestSendAndRegisterStreamAtLeast_GatesOnTheLiveSession(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name    string
		session *session
		want    error
	}{
		{name: "no hello yet", session: liveSession("agent-a", -1), want: ErrAgentUnsupported},
		{name: "version 3", session: liveSession("agent-a", 3), want: ErrAgentUnsupported},
		{name: "version 4", session: liveSession("agent-a", 4), want: nil},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			agentHub, _ := streamsHub(tc.session)

			err := agentHub.SendAndRegisterStreamAtLeast(
				"s1",
				"agent-a",
				StreamKindService,
				&wire.Envelope{ID: "start"},
				wire.ProtocolVersionServiceLogs,
			)
			if !errors.Is(err, tc.want) {
				t.Fatalf("err = %v, want %v", err, tc.want)
			}

			kind, registered := agentHub.StreamKind("s1")
			if registered != (tc.want == nil) || (registered && kind != StreamKindService) {
				t.Errorf("registered = %v (kind %q) after err %v", registered, kind, err)
			}

			if queued := len(
				tc.session.sendCh,
			); queued != map[bool]int{true: 1, false: 0}[tc.want == nil] {
				t.Errorf("queued %d start frames", queued)
			}
		})
	}
}

// The service gate takes no lease and no cap: a stream is registered with no lease, however many
// are already open.
func TestSendAndRegisterStreamAtLeast_NoLeaseNoCap(t *testing.T) {
	t.Parallel()

	sess := liveSession("agent-a", wire.ProtocolVersionServiceLogs)
	sess.sendCh = make(chan wire.Envelope, maxStreamsPerKind+2)
	agentHub, _ := streamsHub(sess)

	for idx := range maxStreamsPerKind + 1 {
		err := agentHub.SendAndRegisterStreamAtLeast(
			"s"+strings.Repeat("x", idx), "agent-a", StreamKindService, &wire.Envelope{ID: "start"},
			wire.ProtocolVersionServiceLogs,
		)
		if err != nil {
			t.Fatalf("stream %d: %v", idx, err)
		}
	}

	for streamID, entry := range agentHub.streams {
		if !entry.leaseUntil.IsZero() {
			t.Errorf("stream %s has a lease", streamID)
		}
	}
}

func TestSendAndRegisterStreamAtLeast_NoAgent(t *testing.T) {
	t.Parallel()

	agentHub, _ := streamsHub()

	err := agentHub.SendAndRegisterStreamAtLeast(
		"s1",
		"agent-a",
		StreamKindService,
		&wire.Envelope{ID: "start"},
		wire.ProtocolVersionServiceLogs,
	)
	if !errors.Is(err, ErrAgentNotConnected) {
		t.Errorf("err = %v, want ErrAgentNotConnected", err)
	}
}

const (
	validTask = "aaaaaaaaaaaaaaaaaaaaaaaa1"
	validNode = "worker-1.example"
)

// publishedLines are the lines of the next published chunk.
func publishedLines(t *testing.T, sub *eventbus.Subscription) []wire.LogLine {
	t.Helper()

	evt, ok := published(sub)
	if !ok {
		t.Fatal("no chunk was published")
	}

	payload, isChunk := evt.Payload.(wire.LogsChunkPayload)
	if !isChunk {
		t.Fatalf("published %v, want a chunk", evt.Payload)
	}

	return payload.Lines
}

// The controller does not trust the agent to have shaped attribution: it is kept only on a service
// stream, and only in the shape a Swarm task ID, a slot and a hostname have.
func TestLogChunks_AttributionIsSanitized(t *testing.T) {
	t.Parallel()

	sess := liveSession("agent-a", wire.ProtocolVersion)
	agentHub, sub := streamsHub(sess)

	for streamID, kind := range map[string]StreamKind{"svc": StreamKindService, "ctr": StreamKindContainer, "agent": StreamKindAgent} {
		agentHub.streams[streamID] = &streamEntry{agentID: "agent-a", owner: sess, kind: kind}
	}

	attributed := wire.LogLine{Line: "x", Task: validTask, Slot: 2, Node: validNode}

	for _, streamID := range []string{"ctr", "agent"} {
		agentHub.handleLogsChunk(
			sess,
			rawJSON(
				t,
				wire.LogsChunkPayload{StreamID: streamID, Lines: []wire.LogLine{attributed}},
			),
		)

		got := publishedLines(t, sub)[0]
		if got.Task != "" || got.Slot != 0 || got.Node != "" {
			t.Errorf("%s stream kept attribution %+v", streamID, got)
		}
	}

	cases := []struct {
		name string
		in   wire.LogLine
		want wire.LogLine
	}{
		{name: "valid", in: attributed, want: attributed},
		{
			name: "invalid task clears task and slot",
			in:   wire.LogLine{Line: "x", Task: "<script>", Slot: 2, Node: validNode},
			want: wire.LogLine{Line: "x", Node: validNode},
		},
		{
			name: "negative slot with a valid task",
			in:   wire.LogLine{Line: "x", Task: validTask, Slot: -1, Node: validNode},
			want: wire.LogLine{Line: "x", Task: validTask, Node: validNode},
		},
		{
			name: "slot without a task",
			in:   wire.LogLine{Line: "x", Slot: 3, Node: validNode},
			want: wire.LogLine{Line: "x", Node: validNode},
		},
		{
			name: "node with a space",
			in:   wire.LogLine{Line: "x", Task: validTask, Slot: 1, Node: "bad node"},
			want: wire.LogLine{Line: "x", Task: validTask, Slot: 1},
		},
		{
			name: "node too long",
			in:   wire.LogLine{Line: "x", Task: validTask, Slot: 1, Node: strings.Repeat("n", 254)},
			want: wire.LogLine{Line: "x", Task: validTask, Slot: 1},
		},
		{
			name: "longest node kept",
			in:   wire.LogLine{Line: "x", Task: validTask, Slot: 1, Node: strings.Repeat("n", 253)},
			want: wire.LogLine{Line: "x", Task: validTask, Slot: 1, Node: strings.Repeat("n", 253)},
		},
	}

	for _, tc := range cases {
		agentHub.handleLogsChunk(
			sess,
			rawJSON(t, wire.LogsChunkPayload{StreamID: "svc", Lines: []wire.LogLine{tc.in}}),
		)

		if got := publishedLines(t, sub)[0]; got != tc.want {
			t.Errorf("%s: published %+v, want %+v", tc.name, got, tc.want)
		}
	}
}
