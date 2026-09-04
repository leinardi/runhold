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
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/agent/dockerhealth"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/transport/wire"
)

// telemetryClient is a Client wired with just enough to run its heartbeat and sampling loops.
func telemetryClient(sample TelemetryFunc, interval time.Duration) *Client {
	stub := &stubEngineInfo{}
	stub.set(&dockerclient.EngineInfo{Hostname: "host", EngineVersion: "27.0.0"}, nil)

	cli := &Client{
		hello: &wire.HelloPayload{},
		probe: dockerhealth.NewWithGetter(stub),
	}

	return cli.WithDiskTelemetry(sample, interval)
}

// TestHeartbeat_CarriesNothingUntilSomethingIsSampled: an absent reading is "no reading", and the
// controller stores it as absent. Sending a zero-valued sample instead would report every host as
// having a disk of no size the moment it connected.
func TestHeartbeat_CarriesNothingUntilSomethingIsSampled(t *testing.T) {
	sent := &sentEnvelopes{}
	cli := telemetryClient(func(context.Context) *wire.DiskTelemetry {
		return &wire.DiskTelemetry{Available: true}
	}, time.Minute)

	err := cli.sendHeartbeat(context.Background(), sent.send)
	if err != nil {
		t.Fatalf("send heartbeat: %v", err)
	}

	beats := sent.all()
	if len(beats) != 1 {
		t.Fatalf("sent %d heartbeats, want 1", len(beats))
	}

	if beats[0].Report.Disk != nil {
		t.Error("a heartbeat sent before any sample was taken must carry no reading")
	}
}

// TestTelemetryLoop_SamplesImmediatelyAndTheHeartbeatCarriesIt: on the process's first connect there
// is no reading at all, so it samples rather than waiting a full interval and leaving the session's
// first heartbeats carrying nothing.
func TestTelemetryLoop_SamplesImmediatelyAndTheHeartbeatCarriesIt(t *testing.T) {
	sent := &sentEnvelopes{}
	reading := &wire.DiskTelemetry{
		Available:     true,
		DockerRootDir: "/var/lib/docker",
		TotalBytes:    500,
		UsedBytes:     420,
		CollectedAt:   time.Now().UTC(),
	}

	cli := telemetryClient(func(context.Context) *wire.DiskTelemetry {
		return reading
	}, time.Hour)

	// Canceled before the loop starts: whatever it samples, it sampled before waiting for a tick.
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	cli.telemetryLoop(ctx)

	err := cli.sendHeartbeat(context.Background(), sent.send)
	if err != nil {
		t.Fatalf("send heartbeat: %v", err)
	}

	disk := sent.all()[0].Report.Disk
	if disk == nil {
		t.Fatal("the heartbeat carried no reading after one was sampled")
	}

	if disk.UsedBytes != 420 || disk.DockerRootDir != "/var/lib/docker" {
		t.Errorf("disk = %+v, want the sampler's own reading", disk)
	}
}

// TestTelemetryLoop_AReconnectDoesNotResample: the held sample survives reconnects, so a session
// that always sampled at connect would pay a full `docker system df` per reconnect -- which on a
// flapping connection is exactly the cost telemetry.disk_interval's floor exists to forbid. The
// first heartbeat of the new session carries the reading it already had, whose CollectedAt says how
// old it is.
func TestTelemetryLoop_AReconnectDoesNotResample(t *testing.T) {
	samples := 0
	cli := telemetryClient(func(context.Context) *wire.DiskTelemetry {
		samples++

		return &wire.DiskTelemetry{Available: true, CollectedAt: time.Now().UTC()}
	}, time.Hour)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	cli.telemetryLoop(ctx)
	cli.telemetryLoop(ctx)

	if samples != 1 {
		t.Errorf("took %d samples across two sessions, want only the first connect's", samples)
	}
}

// TestTelemetryLoop_AStaleHeldSampleIsRefreshedOnConnect is the other half: a reading older than the
// interval is not worth carrying, so a reconnect after a long gap does sample.
func TestTelemetryLoop_AStaleHeldSampleIsRefreshedOnConnect(t *testing.T) {
	samples := 0
	cli := telemetryClient(func(context.Context) *wire.DiskTelemetry {
		samples++

		return &wire.DiskTelemetry{
			Available: true,
			// Already older than the interval when it is stored, so the next connect resamples.
			CollectedAt: time.Now().UTC().Add(-time.Hour),
		}
	}, time.Minute)

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	cli.telemetryLoop(ctx)
	cli.telemetryLoop(ctx)

	if samples != 2 {
		t.Errorf("took %d samples, want a stale reading refreshed on the second connect", samples)
	}
}

// TestSampleDisk_AFailedSampleKeepsThePreviousReading: "this sample failed" is not evidence that
// the disk stopped being measurable. Clearing would swing the controller between a reading and
// nothing on every transient failure; the stored sample carries its own CollectedAt, so a reader
// can see for itself how old it has become.
func TestSampleDisk_AFailedSampleKeepsThePreviousReading(t *testing.T) {
	answers := []*wire.DiskTelemetry{
		{Available: true, UsedBytes: 420},
		nil,
	}
	call := 0

	cli := telemetryClient(func(context.Context) *wire.DiskTelemetry {
		answer := answers[call]
		call++

		return answer
	}, time.Hour)

	cli.sampleDisk(context.Background())
	cli.sampleDisk(context.Background())

	kept := cli.diskSample.Load()
	if kept == nil || kept.UsedBytes != 420 {
		t.Errorf("stored sample = %+v, want the last reading that succeeded", kept)
	}
}

// TestTelemetryLoop_SamplesNothingWhenDisabled: telemetry.disk_interval = 0 is an operator saying
// "do not sample", which is a different statement from "sample as fast as possible". The loop must
// return rather than tick.
func TestTelemetryLoop_SamplesNothingWhenDisabled(t *testing.T) {
	called := false
	cli := telemetryClient(func(context.Context) *wire.DiskTelemetry {
		called = true

		return &wire.DiskTelemetry{Available: true}
	}, 0)

	// Not canceled: a loop that ignored the disabled setting would tick forever and hang the test
	// rather than fail it, which is the failure this asserts against.
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()

	cli.telemetryLoop(ctx)

	if called {
		t.Error("sampling is disabled, so nothing may be sampled")
	}

	if cli.diskSample.Load() != nil {
		t.Error("a disabled sampler must leave no reading behind")
	}
}
