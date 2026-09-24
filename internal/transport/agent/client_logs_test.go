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

package agent

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/agent/logstream"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/testsync"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// serviceStreamer records the service stream it was asked for and ends it at once.
type serviceStreamer struct {
	mu        sync.Mutex
	serviceID string
	opts      *dockerclient.ServiceLogOptions
}

func (*serviceStreamer) StreamContainerLogs(
	context.Context, string, dockerclient.LogStreamOptions, dockerclient.LogChunkFn,
) error {
	return nil
}

func (*serviceStreamer) ContainerLogDriver(
	context.Context,
	string,
) (driver string, readable bool, err error) {
	return "json-file", true, nil
}

func (*serviceStreamer) ServiceLogTarget(
	context.Context,
	string,
) (dockerclient.ServiceLogInfo, error) {
	return dockerclient.ServiceLogInfo{Readable: true}, nil
}

func (str *serviceStreamer) StreamServiceLogs(
	_ context.Context,
	serviceID string,
	opts dockerclient.ServiceLogOptions,
	_ dockerclient.ServiceLogInfo,
	_ dockerclient.LogChunkFn,
) error {
	str.mu.Lock()
	defer str.mu.Unlock()

	str.serviceID = serviceID
	str.opts = &opts

	return nil
}

func (str *serviceStreamer) requested() *dockerclient.ServiceLogOptions {
	str.mu.Lock()
	defer str.mu.Unlock()

	return str.opts
}

// syncReplies records every frame a handler sends, from any goroutine.
type syncReplies struct {
	mu     sync.Mutex
	frames []wire.MessageType
	result *wire.ActionResultPayload
}

func (rec *syncReplies) send(kind wire.MessageType, payload any) error {
	rec.mu.Lock()
	defer rec.mu.Unlock()

	rec.frames = append(rec.frames, kind)

	if result, ok := payload.(wire.ActionResultPayload); ok {
		rec.result = &result
	}

	return nil
}

func (rec *syncReplies) actionResult() *wire.ActionResultPayload {
	rec.mu.Lock()
	defer rec.mu.Unlock()

	return rec.result
}

func serviceLogsRequest(until string) *wire.ActionRequestPayload {
	return &wire.ActionRequestPayload{
		OperationID: "op-1",
		Action:      wire.ActionServiceLogsStart,
		TargetID:    "service-1",
		Params: map[string]string{
			"stream_id": "stream-1", "tail": "20", "follow": "true", "timestamps": "true",
			"since": "2026-03-01T09:00:00Z", "until": until,
		},
	}
}

func TestHandleServiceLogsStart_StartsTheServiceStream(t *testing.T) {
	streamer := &serviceStreamer{}
	cli := &Client{logMgr: logstream.New(streamer)}
	rec := &syncReplies{}

	cli.handleServiceLogsStart(
		context.Background(),
		serviceLogsRequest("2026-03-01T10:00:00.5Z"),
		rec.send,
	)

	result := rec.actionResult()
	if result == nil || result.Status != wire.ActionStatusSuccess || result.OperationID != "op-1" {
		t.Fatalf("result = %+v, want success for op-1", result)
	}

	testsync.WaitFor(t, time.Second, "the service stream to start", func() bool {
		return streamer.requested() != nil
	})

	want := dockerclient.ServiceLogOptions{
		Tail: "20", Follow: true, Timestamps: true, Since: "2026-03-01T09:00:00Z",
		Until: time.Date(2026, 3, 1, 10, 0, 0, 500_000_000, time.UTC),
	}

	got := streamer.requested()
	if got.Tail != want.Tail || got.Follow != want.Follow || got.Timestamps != want.Timestamps ||
		got.Since != want.Since || !got.Until.Equal(want.Until) {
		t.Errorf("service opts = %+v, want %+v", got, want)
	}

	streamer.mu.Lock()
	defer streamer.mu.Unlock()

	if streamer.serviceID != "service-1" {
		t.Errorf("service = %q, want service-1", streamer.serviceID)
	}
}

func TestHandleServiceLogsStart_NoUntilIsUnbounded(t *testing.T) {
	streamer := &serviceStreamer{}
	cli := &Client{logMgr: logstream.New(streamer)}

	cli.handleServiceLogsStart(context.Background(), serviceLogsRequest(""), (&syncReplies{}).send)

	testsync.WaitFor(t, time.Second, "the service stream to start", func() bool {
		return streamer.requested() != nil
	})

	if !streamer.requested().Until.IsZero() {
		t.Errorf("until = %v, want zero for no bound", streamer.requested().Until)
	}
}

func TestHandleServiceLogsStart_RefusesAnUnreadableUntil(t *testing.T) {
	streamer := &serviceStreamer{}
	cli := &Client{logMgr: logstream.New(streamer)}
	rec := &syncReplies{}

	cli.handleServiceLogsStart(context.Background(), serviceLogsRequest("yesterday"), rec.send)

	result := rec.actionResult()
	if result == nil || result.Status != wire.ActionStatusFailure || result.Error == nil {
		t.Fatalf("result = %+v, want a failure", result)
	}

	rec.mu.Lock()
	defer rec.mu.Unlock()

	if len(rec.frames) != 1 {
		t.Errorf("frames = %v, want only the refusal and no stream", rec.frames)
	}

	if streamer.requested() != nil {
		t.Error("an unreadable until must not start a stream read as unbounded")
	}
}
