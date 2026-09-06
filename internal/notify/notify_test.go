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

package notify_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/notify"
)

const testWaitTimeout = 2 * time.Second

// errChannelBoom is a fakeChannel's Send error for tests asserting on failed-dispatch recording.
var errChannelBoom = errors.New("boom")

// fakeChannel records every Notification it receives, safe for concurrent use by the Notifier's
// background consume goroutine. Every test in this file registers it under the name "webhook".
type fakeChannel struct {
	mu    sync.Mutex
	calls []notify.Notification
	err   error
}

func newFakeChannel() *fakeChannel {
	return &fakeChannel{}
}

func (*fakeChannel) Name() string { return "webhook" }

func (fc *fakeChannel) Send(_ context.Context, note *notify.Notification) error {
	fc.mu.Lock()
	defer fc.mu.Unlock()

	fc.calls = append(fc.calls, *note)

	return fc.err
}

func (fc *fakeChannel) received() []notify.Notification {
	fc.mu.Lock()
	defer fc.mu.Unlock()

	out := make([]notify.Notification, len(fc.calls))
	copy(out, fc.calls)

	return out
}

// waitForOneCall polls until channel has recorded exactly one call and returns it, or fails the
// test once the timeout elapses.
func waitForOneCall(t *testing.T, channel *fakeChannel) notify.Notification {
	t.Helper()

	deadline := time.Now().Add(testWaitTimeout)

	for time.Now().Before(deadline) {
		calls := channel.received()
		if len(calls) >= 1 {
			return calls[0]
		}

		time.Sleep(time.Millisecond)
	}

	t.Fatalf("timed out waiting for a call to the webhook channel, got %d", len(channel.received()))

	return notify.Notification{}
}

func routeAllTo(names ...string) []config.NotificationRouteConfig {
	return []config.NotificationRouteConfig{{SendTo: names}}
}

// fakeRecorder records every DispatchRecord it receives, safe for concurrent use by the
// Notifier's background consume goroutine.
type fakeRecorder struct {
	mu    sync.Mutex
	calls []notify.DispatchRecord
}

func (fr *fakeRecorder) RecordDispatch(_ context.Context, rec *notify.DispatchRecord) error {
	fr.mu.Lock()
	defer fr.mu.Unlock()

	fr.calls = append(fr.calls, *rec)

	return nil
}

func (fr *fakeRecorder) received() []notify.DispatchRecord {
	fr.mu.Lock()
	defer fr.mu.Unlock()

	out := make([]notify.DispatchRecord, len(fr.calls))
	copy(out, fr.calls)

	return out
}

// waitForOneRecord polls until recorder has recorded exactly one call and returns it, or fails
// the test once the timeout elapses.
func waitForOneRecord(t *testing.T, recorder *fakeRecorder) notify.DispatchRecord {
	t.Helper()

	deadline := time.Now().Add(testWaitTimeout)

	for time.Now().Before(deadline) {
		calls := recorder.received()
		if len(calls) >= 1 {
			return calls[0]
		}

		time.Sleep(time.Millisecond)
	}

	t.Fatalf("timed out waiting for a dispatch record, got %d", len(recorder.received()))

	return notify.DispatchRecord{}
}

// startNotifier builds and starts a Notifier wired to bus/cfg/channels, stopping it automatically
// at test cleanup.
func startNotifier(
	t *testing.T,
	bus *eventbus.Bus,
	cfg *config.NotificationsConfig,
	channels map[string]notify.Channel,
) {
	t.Helper()
	startNotifierWithRecorder(t, bus, cfg, channels, nil)
}

// startNotifierWithRecorder is startNotifier plus an explicit DispatchRecorder, for tests that
// assert on the persisted dispatch history.
func startNotifierWithRecorder(
	t *testing.T,
	bus *eventbus.Bus,
	cfg *config.NotificationsConfig,
	channels map[string]notify.Channel,
	recorder notify.DispatchRecorder,
) {
	t.Helper()

	notifier := notify.NewNotifier(bus, cfg, channels, recorder)

	ctx, cancel := context.WithCancel(context.Background())
	notifier.Start(ctx)

	t.Cleanup(func() {
		cancel()

		stopCtx, stopCancel := context.WithTimeout(context.Background(), testWaitTimeout)
		defer stopCancel()

		notifier.Stop(stopCtx)
	})
}

func TestNotifier_DigestRefreshAppliedRoutesToWebhook(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	report := &maintenance.RunReport{
		JobName: "digest-refresh",
		JobType: maintenance.JobTypeDigestRefresh,
		Summary: maintenance.RunSummary{Scanned: 3, Updated: 2},
		Notify:  maintenance.NotifyPolicy{OnChange: true},
		Ended:   time.Now(),
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})

	note := waitForOneCall(t, webhook)
	if note.Event != notify.EventDigestRefreshApplied {
		t.Errorf("Event = %q, want %q", note.Event, notify.EventDigestRefreshApplied)
	}

	if note.ResourceID != "digest-refresh" {
		t.Errorf("ResourceID = %q, want %q", note.ResourceID, "digest-refresh")
	}
}

func TestNotifier_DigestRefreshSkippedSuppressedByDefault(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	report := &maintenance.RunReport{
		JobName: "digest-refresh",
		JobType: maintenance.JobTypeDigestRefresh,
		Summary: maintenance.RunSummary{Scanned: 3},
		Notify:  maintenance.NotifyPolicy{OnSuccess: false},
		Ended:   time.Now(),
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})

	// No positive wait is possible for "nothing happened"; give the consume goroutine a moment
	// then assert no delivery occurred.
	time.Sleep(20 * time.Millisecond)

	if calls := webhook.received(); len(calls) != 0 {
		t.Errorf("expected no notification when on_success is false, got %+v", calls)
	}
}

func TestNotifier_PruneThresholdExceeded(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	report := &maintenance.RunReport{
		JobName: "prune",
		JobType: maintenance.JobTypePrune,
		Summary: maintenance.RunSummary{Scanned: 1, Updated: 1},
		Notify:  maintenance.NotifyPolicy{OnReclaimedSpaceOver: "1GB"},
		Targets: []maintenance.TargetResult{{
			Prune: &dockerclient.PruneResult{
				Images: &dockerclient.PruneCategoryResult{SpaceReclaimed: 2_000_000_000},
			},
		}},
		Ended: time.Now(),
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})

	note := waitForOneCall(t, webhook)
	if note.Event != notify.EventPruneThresholdExceeded {
		t.Errorf("Event = %q, want %q", note.Event, notify.EventPruneThresholdExceeded)
	}
}

func TestNotifier_PruneFailedTakesPriorityOverThreshold(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	report := &maintenance.RunReport{
		JobName: "prune",
		JobType: maintenance.JobTypePrune,
		Summary: maintenance.RunSummary{Scanned: 2, Failed: 1},
		Notify:  maintenance.NotifyPolicy{OnFailure: true, OnReclaimedSpaceOver: "1GB"},
		Targets: []maintenance.TargetResult{{
			Prune: &dockerclient.PruneResult{
				Images: &dockerclient.PruneCategoryResult{SpaceReclaimed: 2_000_000_000},
			},
		}},
		Ended: time.Now(),
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})

	note := waitForOneCall(t, webhook)
	if note.Event != notify.EventPruneFailed {
		t.Errorf("Event = %q, want %q", note.Event, notify.EventPruneFailed)
	}
}

func TestNotifier_ImageScanCompletes_WhenOnSuccess(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	report := &maintenance.RunReport{
		JobName: "image-scan",
		JobType: maintenance.JobTypeScan,
		Summary: maintenance.RunSummary{Scanned: 5},
		Ended:   time.Now(),
		Notify:  maintenance.NotifyPolicy{OnSuccess: true},
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})

	note := waitForOneCall(t, webhook)
	if note.Event != notify.EventImageScanCompleted {
		t.Errorf("Event = %q, want %q", note.Event, notify.EventImageScanCompleted)
	}
}

func TestNotifier_ImageScanCompleted_SuppressedWithoutOnSuccess(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	report := &maintenance.RunReport{
		JobName: "image-scan",
		JobType: maintenance.JobTypeScan,
		Summary: maintenance.RunSummary{Scanned: 5},
		Ended:   time.Now(),
		// Notify.OnSuccess left false: a clean scan with notify.on_success: false must be silent.
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})

	time.Sleep(20 * time.Millisecond)

	if calls := webhook.received(); len(calls) != 0 {
		t.Errorf("expected a clean scan without on_success to never notify, got %+v", calls)
	}
}

func TestNotifier_ImageScanFailed_WhenOnFailure(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	report := &maintenance.RunReport{
		JobName: "image-scan",
		JobType: maintenance.JobTypeScan,
		Summary: maintenance.RunSummary{Scanned: 5, Failed: 2},
		Ended:   time.Now(),
		Notify:  maintenance.NotifyPolicy{OnFailure: true},
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})

	note := waitForOneCall(t, webhook)
	if note.Event != notify.EventImageScanFailed {
		t.Errorf("Event = %q, want %q", note.Event, notify.EventImageScanFailed)
	}
}

// TestNotifier_ImageScanFailed_NotSuppressedByOnSuccess locks in notifications.md's rule:
// image_scan.failed is never suppressible by notify.on_success — only notify.on_failure gates it.
// A failing scan run with on_success: true but on_failure: false must stay silent, and one with
// on_failure: true but on_success: false must still notify.
func TestNotifier_ImageScanFailed_NotSuppressedByOnSuccess(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	report := &maintenance.RunReport{
		JobName: "image-scan",
		JobType: maintenance.JobTypeScan,
		Summary: maintenance.RunSummary{Scanned: 5, Failed: 2},
		Ended:   time.Now(),
		Notify:  maintenance.NotifyPolicy{OnSuccess: true, OnFailure: false},
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})

	time.Sleep(20 * time.Millisecond)

	if calls := webhook.received(); len(calls) != 0 {
		t.Errorf(
			"expected a failing scan with on_success but not on_failure to stay silent, got %+v",
			calls,
		)
	}
}

func TestNotifier_JobRunSkippedNeverNotifies(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	report := &maintenance.RunReport{
		JobName:    "prune",
		JobType:    maintenance.JobTypePrune,
		SkipReason: "skipped: a digest_refresh job run is already active",
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunSkipped, Payload: report})

	time.Sleep(20 * time.Millisecond)

	if calls := webhook.received(); len(calls) != 0 {
		t.Errorf("expected job.run_skipped to never notify, got %+v", calls)
	}
}

func TestNotifier_NoMatchingRouteSuppressesDelivery(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	routes := []config.NotificationRouteConfig{
		{Match: config.NotificationRouteMatch{Event: "prune.failed"}, SendTo: []string{"webhook"}},
	}
	startNotifier(t, bus, &config.NotificationsConfig{Routes: routes},
		map[string]notify.Channel{"webhook": webhook})

	report := &maintenance.RunReport{
		JobName: "digest-refresh",
		JobType: maintenance.JobTypeDigestRefresh,
		Summary: maintenance.RunSummary{Scanned: 1, Updated: 1},
		Notify:  maintenance.NotifyPolicy{OnChange: true},
		Ended:   time.Now(),
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})

	time.Sleep(20 * time.Millisecond)

	if calls := webhook.received(); len(calls) != 0 {
		t.Errorf("expected no delivery when no route matches, got %+v", calls)
	}
}

func TestNotifier_ExplicitSuppressionRouteSendsNowhere(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	routes := []config.NotificationRouteConfig{
		{Match: config.NotificationRouteMatch{Event: "digest_refresh.applied"}, SendTo: nil},
	}
	startNotifier(t, bus, &config.NotificationsConfig{Routes: routes},
		map[string]notify.Channel{"webhook": webhook})

	report := &maintenance.RunReport{
		JobName: "digest-refresh",
		JobType: maintenance.JobTypeDigestRefresh,
		Summary: maintenance.RunSummary{Scanned: 1, Updated: 1},
		Notify:  maintenance.NotifyPolicy{OnChange: true},
		Ended:   time.Now(),
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})

	time.Sleep(20 * time.Millisecond)

	if calls := webhook.received(); len(calls) != 0 {
		t.Errorf("expected explicit send_to:[] to suppress delivery, got %+v", calls)
	}
}

func TestNotifier_DedupSuppressesRepeatWithinWindow(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	cfg := &config.NotificationsConfig{Routes: routeAllTo("webhook"), DedupWindow: time.Hour}
	startNotifier(t, bus, cfg, map[string]notify.Channel{"webhook": webhook})

	report := &maintenance.RunReport{
		JobName: "digest-refresh",
		JobType: maintenance.JobTypeDigestRefresh,
		Summary: maintenance.RunSummary{Scanned: 1, Updated: 1},
		Notify:  maintenance.NotifyPolicy{OnChange: true},
		Ended:   time.Now(),
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})
	waitForOneCall(t, webhook)

	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})
	time.Sleep(20 * time.Millisecond)

	if calls := webhook.received(); len(calls) != 1 {
		t.Errorf(
			"expected dedup to suppress the second identical notification, got %d calls",
			len(calls),
		)
	}
}

func TestNotifier_UnknownChannelNameIsSkippedNotFatal(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	routes := []config.NotificationRouteConfig{
		{SendTo: []string{"gotify", "webhook"}},
	}
	startNotifier(t, bus, &config.NotificationsConfig{Routes: routes},
		map[string]notify.Channel{"webhook": webhook})

	report := &maintenance.RunReport{
		JobName: "digest-refresh",
		JobType: maintenance.JobTypeDigestRefresh,
		Summary: maintenance.RunSummary{Scanned: 1, Updated: 1},
		Notify:  maintenance.NotifyPolicy{OnChange: true},
		Ended:   time.Now(),
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})

	waitForOneCall(t, webhook)
}

func TestNotifier_AgentOfflineFlapSuppression(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	// The window is what separates a suppressed flap from a real outage, so it has to be wide
	// enough that a loaded machine cannot drift across it between the two publishes below. At 20ms
	// it could: a scheduling stall between arming the timer and processing the reconnect fired the
	// notification and failed the test for the machine's timing rather than the notifier's.
	cfg := &config.NotificationsConfig{
		Routes:                routeAllTo("webhook"),
		FlapSuppressionWindow: 500 * time.Millisecond,
	}
	startNotifier(t, bus, cfg, map[string]notify.Channel{"webhook": webhook})

	bus.Publish(eventbus.Event{
		Type:    eventbus.EventAgentStatusChanged,
		Payload: map[string]string{"agentId": "agent-1", "status": "offline"},
	})

	// Reconnect immediately, well inside the flap window — must cancel the pending timer. No sleep
	// between the two: the bus delivers to a subscriber in order, so the notifier sees the offline
	// before the online whether or not this goroutine pauses in between.
	bus.Publish(eventbus.Event{
		Type:    eventbus.EventAgentStatusChanged,
		Payload: map[string]string{"agentId": "agent-1", "status": "online"},
	})

	// Past the window: had the reconnect not canceled the timer, the notification has now fired.
	time.Sleep(700 * time.Millisecond)

	if calls := webhook.received(); len(calls) != 0 {
		t.Errorf("expected a brief reconnect to suppress agent.offline, got %+v", calls)
	}
}

func TestNotifier_AgentOfflineFiresAfterWindow(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	cfg := &config.NotificationsConfig{
		Routes:                routeAllTo("webhook"),
		FlapSuppressionWindow: 10 * time.Millisecond,
	}
	startNotifier(t, bus, cfg, map[string]notify.Channel{"webhook": webhook})

	bus.Publish(eventbus.Event{
		Type:    eventbus.EventAgentStatusChanged,
		Payload: map[string]string{"agentId": "agent-1", "status": "offline"},
	})

	note := waitForOneCall(t, webhook)
	if note.Event != notify.EventAgentOffline {
		t.Errorf("Event = %q, want %q", note.Event, notify.EventAgentOffline)
	}

	if note.ResourceID != "agent-1" {
		t.Errorf("ResourceID = %q, want %q", note.ResourceID, "agent-1")
	}
}

func TestNotifier_NodeUnhealthyFiresImmediately(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	bus.Publish(eventbus.Event{
		Type:    eventbus.EventNodeStatusChanged,
		Payload: map[string]string{"nodeId": "node-2", "status": "down", "previousStatus": "ready"},
	})

	note := waitForOneCall(t, webhook)
	if note.Event != notify.EventNodeUnhealthy {
		t.Errorf("Event = %q, want %q", note.Event, notify.EventNodeUnhealthy)
	}

	if note.ResourceID != "node-2" {
		t.Errorf("ResourceID = %q, want %q", note.ResourceID, "node-2")
	}
}

func TestNotifier_NodeStatusBackToReadyNeverNotifies(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	bus.Publish(eventbus.Event{
		Type:    eventbus.EventNodeStatusChanged,
		Payload: map[string]string{"nodeId": "node-3", "status": "ready", "previousStatus": "down"},
	})

	time.Sleep(20 * time.Millisecond)

	if calls := webhook.received(); len(calls) != 0 {
		t.Errorf("expected a transition back to ready to never notify, got %+v", calls)
	}
}

// TestNotifier_AgentDegradedNeverNotifiesNodeUnhealthy guards the fix for conflating agent Docker
// -health with Swarm node health: agent.status_changed status=degraded reports the agent's local
// Docker daemon, not Swarm's view of the node, so it must not raise node.unhealthy (that comes
// only from node.status_changed — see TestNotifier_NodeUnhealthyFiresImmediately).
func TestNotifier_AgentDegradedNeverNotifiesNodeUnhealthy(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	bus.Publish(eventbus.Event{
		Type:    eventbus.EventAgentStatusChanged,
		Payload: map[string]string{"agentId": "agent-2", "status": "degraded"},
	})

	time.Sleep(20 * time.Millisecond)

	if calls := webhook.received(); len(calls) != 0 {
		t.Errorf("expected agent status=degraded to never raise node.unhealthy, got %+v", calls)
	}
}

func TestNotifier_ServiceUpdateFailedFiresOnPause(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	bus.Publish(eventbus.Event{
		Type: eventbus.EventServiceUpdateStatusChanged,
		Payload: map[string]string{
			"serviceId": "svc-1", "name": "web", "state": "paused", "previousState": "updating",
			"message": "update paused due to failure",
		},
	})

	note := waitForOneCall(t, webhook)
	if note.Event != notify.EventServiceUpdateFailed {
		t.Errorf("Event = %q, want %q", note.Event, notify.EventServiceUpdateFailed)
	}

	if note.ResourceID != "svc-1" {
		t.Errorf("ResourceID = %q, want %q", note.ResourceID, "svc-1")
	}
}

// TestNotifier_ServiceRolledBackFiresOnRollbackCompleted covers the canonical meaning of
// service.rolled_back (notifications.md: "Swarm service rolled back automatically") — it must
// fire only once the rollback has actually finished, not merely started (a rollback can itself
// pause or fail after starting).
func TestNotifier_ServiceRolledBackFiresOnRollbackCompleted(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	bus.Publish(eventbus.Event{
		Type: eventbus.EventServiceUpdateStatusChanged,
		Payload: map[string]string{
			"serviceId":     "svc-2",
			"name":          "api",
			"state":         "rollback_completed",
			"previousState": "rollback_started",
		},
	})

	note := waitForOneCall(t, webhook)
	if note.Event != notify.EventServiceRolledBack {
		t.Errorf("Event = %q, want %q", note.Event, notify.EventServiceRolledBack)
	}

	if note.ResourceID != "svc-2" {
		t.Errorf("ResourceID = %q, want %q", note.ResourceID, "svc-2")
	}
}

// TestNotifier_ServiceRolledBackFiresOnFirstObservedCompleted covers a service whose rollback
// is only ever observed already completed — a freshly enrolled agent or a rebuilt DB never sees
// the rollback_started/paused phases, so previousState arrives empty rather than a rollback_*
// value. The metric-increment and notification-dispatch conditions must both still fire from
// this single transition rather than one starving the other.
func TestNotifier_ServiceRolledBackFiresOnFirstObservedCompleted(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	bus.Publish(eventbus.Event{
		Type: eventbus.EventServiceUpdateStatusChanged,
		Payload: map[string]string{
			"serviceId":     "svc-2b",
			"name":          "api",
			"state":         "rollback_completed",
			"previousState": "",
		},
	})

	note := waitForOneCall(t, webhook)
	if note.Event != notify.EventServiceRolledBack {
		t.Errorf("Event = %q, want %q", note.Event, notify.EventServiceRolledBack)
	}

	if note.ResourceID != "svc-2b" {
		t.Errorf("ResourceID = %q, want %q", note.ResourceID, "svc-2b")
	}
}

// TestNotifier_ServiceRollbackEntryDoesNotFireYet guards against firing service.rolled_back
// prematurely on entry into the rollback_* family (rollback_started/rollback_paused) — the
// rollback might still pause or fail, so success must wait for rollback_completed.
func TestNotifier_ServiceRollbackEntryDoesNotFireYet(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	bus.Publish(eventbus.Event{
		Type: eventbus.EventServiceUpdateStatusChanged,
		Payload: map[string]string{
			"serviceId": "svc-3", "name": "api", "state": "rollback_started",
			"previousState": "paused",
		},
	})

	time.Sleep(20 * time.Millisecond)

	if calls := webhook.received(); len(calls) != 0 {
		t.Errorf("expected entering rollback_started to never notify yet, got %+v", calls)
	}
}

// TestNotifier_ServiceRollbackPhaseAdvanceNeverRefires guards against re-firing
// service.rolled_back on every rollback phase transition once it has already fired for
// rollback_completed — advancing further (there is none past completed) or re-observing the
// same terminal state must not re-notify.
func TestNotifier_ServiceRollbackPhaseAdvanceNeverRefires(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	bus.Publish(eventbus.Event{
		Type: eventbus.EventServiceUpdateStatusChanged,
		Payload: map[string]string{
			"serviceId": "svc-3b", "name": "api", "state": "rollback_completed",
			"previousState": "rollback_completed",
		},
	})

	time.Sleep(20 * time.Millisecond)

	if calls := webhook.received(); len(calls) != 0 {
		t.Errorf("expected re-observing rollback_completed to never re-notify, got %+v", calls)
	}
}

func TestNotifier_ServiceUpdateCompletedNeverNotifies(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	bus.Publish(eventbus.Event{
		Type: eventbus.EventServiceUpdateStatusChanged,
		Payload: map[string]string{
			"serviceId": "svc-4", "name": "web", "state": "completed", "previousState": "updating",
		},
	})

	time.Sleep(20 * time.Millisecond)

	if calls := webhook.received(); len(calls) != 0 {
		t.Errorf("expected a successful update completion to never notify, got %+v", calls)
	}
}

// TestEventName_Emitted: every canonical event now has a runtime emitter. The release pair were
// the last two without one — they were registered so operators could pre-configure routing, and
// release detection gave them their emitter.
func TestEventName_Emitted(t *testing.T) {
	t.Parallel()

	emitted := []notify.EventName{
		notify.EventReleaseMajorAvailable,
		notify.EventReleaseMinorPatchAvailable,
		notify.EventDigestRefreshApplied,
		notify.EventDigestRefreshSkipped,
		notify.EventDigestRefreshFailed,
		notify.EventImageScanCompleted,
		notify.EventImageScanFailed,
		notify.EventImageCheckStale,
		notify.EventPruneCompleted,
		notify.EventPruneThresholdExceeded,
		notify.EventPruneFailed,
		notify.EventServiceUpdateFailed,
		notify.EventServiceRolledBack,
		notify.EventAgentOffline,
		notify.EventNodeUnhealthy,
	}

	for _, event := range emitted {
		if !event.Emitted() {
			t.Errorf("%q.Emitted() = false, want true", event)
		}
	}

	if len(notify.EventNames) != len(emitted) {
		t.Errorf(
			"EventNames has %d entries, want %d",
			len(notify.EventNames),
			len(emitted),
		)
	}
}

// TestEventName_RequiresExplicitRoute: the release pair are the only events a wildcard route does
// not catch. They are informational and they repeat, so an operator who routed "everything info"
// asked about their deployment, not about every upstream release of every image they run.
func TestEventName_RequiresExplicitRoute(t *testing.T) {
	t.Parallel()

	explicit := map[notify.EventName]bool{
		notify.EventReleaseMajorAvailable:      true,
		notify.EventReleaseMinorPatchAvailable: true,
	}

	for _, event := range notify.EventNames {
		if got := event.RequiresExplicitRoute(); got != explicit[event] {
			t.Errorf("%q.RequiresExplicitRoute() = %v, want %v", event, got, explicit[event])
		}
	}
}

// TestEventName_DefaultSeverity_ImageScanFailedAndImageCheckStale locks in the severities assigned
// in 1.4: image_scan.failed matches digest_refresh.failed/prune.failed as critical, and
// image_check.stale matches the other staleness/degradation-style warnings.
func TestEventName_DefaultSeverity_ImageScanFailedAndImageCheckStale(t *testing.T) {
	t.Parallel()

	if got := notify.EventImageScanFailed.DefaultSeverity(); got != notify.SeverityCritical {
		t.Errorf(
			"EventImageScanFailed.DefaultSeverity() = %q, want %q",
			got,
			notify.SeverityCritical,
		)
	}

	if got := notify.EventImageCheckStale.DefaultSeverity(); got != notify.SeverityWarning {
		t.Errorf(
			"EventImageCheckStale.DefaultSeverity() = %q, want %q",
			got,
			notify.SeverityWarning,
		)
	}
}

// TestNotifier_ImageScanFailed_RoutesBySeverity locks in that image_scan.failed's critical
// severity actually drives routing end to end: a route matching only `severity: critical` (no
// event filter) catches a failing scan run, and a route matching only `severity: warning` does
// not.
func TestNotifier_ImageScanFailed_RoutesBySeverity(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	critical := newFakeChannel()
	warning := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{
		Routes: []config.NotificationRouteConfig{
			{
				Match:  config.NotificationRouteMatch{Severity: "critical"},
				SendTo: []string{"critical"},
			},
			{
				Match:  config.NotificationRouteMatch{Severity: "warning"},
				SendTo: []string{"warning"},
			},
		},
	}, map[string]notify.Channel{"critical": critical, "warning": warning})

	report := &maintenance.RunReport{
		JobName: "image-scan",
		JobType: maintenance.JobTypeScan,
		Summary: maintenance.RunSummary{Scanned: 5, Failed: 2},
		Ended:   time.Now(),
		Notify:  maintenance.NotifyPolicy{OnFailure: true},
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})

	note := waitForOneCall(t, critical)
	if note.Event != notify.EventImageScanFailed {
		t.Errorf("Event = %q, want %q", note.Event, notify.EventImageScanFailed)
	}

	if note.Severity != notify.SeverityCritical {
		t.Errorf("Severity = %q, want %q", note.Severity, notify.SeverityCritical)
	}

	time.Sleep(20 * time.Millisecond)

	if calls := warning.received(); len(calls) != 0 {
		t.Errorf(
			"expected the severity:warning route to never match a critical event, got %+v",
			calls,
		)
	}
}

// TestNotifier_ImageCheckStaleFires locks in that image_check.stale (published by
// imagecheck.PublishStaleImageChecks) turns into a warning-severity notification identified by
// (imageRef, platform).
func TestNotifier_ImageCheckStaleFires(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	bus.Publish(eventbus.Event{
		Type: eventbus.EventImageCheckStale,
		Payload: []imagecheck.StaleImage{
			{
				ImageRef:      "ghcr.io/acme/app:latest",
				Platform:      "linux/amd64",
				LastSuccessAt: "2026-08-01T00:00:00Z",
			},
		},
	})

	note := waitForOneCall(t, webhook)
	if note.Event != notify.EventImageCheckStale {
		t.Errorf("Event = %q, want %q", note.Event, notify.EventImageCheckStale)
	}

	if note.Severity != notify.SeverityWarning {
		t.Errorf("Severity = %q, want %q", note.Severity, notify.SeverityWarning)
	}

	const wantResourceID = "ghcr.io/acme/app:latest@linux/amd64"
	if note.ResourceID != wantResourceID {
		t.Errorf("ResourceID = %q, want %q", note.ResourceID, wantResourceID)
	}
}

// TestNotifier_ImageCheckStale_DedupsByImageRefAndPlatform locks in that two platforms of the same
// image ref dedup independently — a repeat for one platform is suppressed within the dedup window,
// but the other platform's first occurrence still fires.
func TestNotifier_ImageCheckStale_DedupsByImageRefAndPlatform(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	publish := func(platform string) {
		bus.Publish(eventbus.Event{
			Type: eventbus.EventImageCheckStale,
			Payload: []imagecheck.StaleImage{
				{ImageRef: "ghcr.io/acme/app:latest", Platform: platform},
			},
		})
	}

	// Each publish simulates a separate scan run's batched event.
	publish("linux/amd64")
	publish("linux/amd64") // repeat for the same (imageRef, platform): deduped
	publish("linux/arm64") // different platform: independent identity, still fires

	deadline := time.Now().Add(testWaitTimeout)

	for time.Now().Before(deadline) && len(webhook.received()) < 2 {
		time.Sleep(time.Millisecond)
	}

	calls := webhook.received()
	if len(calls) != 2 {
		t.Fatalf(
			"received %d calls, want 2 (one per platform, second amd64 deduped): %+v",
			len(calls),
			calls,
		)
	}
}

// TestNotifier_ImageCheckStale_OneBatchedEventProducesOneNotificationPerRow locks in that a
// single batched image_check.stale bus event carrying several stale rows (the shape
// imagecheck.PublishStaleImageChecks actually publishes) fans out into one notification per row.
func TestNotifier_ImageCheckStale_OneBatchedEventProducesOneNotificationPerRow(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	bus.Publish(eventbus.Event{
		Type: eventbus.EventImageCheckStale,
		Payload: []imagecheck.StaleImage{
			{ImageRef: "ghcr.io/acme/app-a:latest", Platform: "linux/amd64"},
			{ImageRef: "ghcr.io/acme/app-b:latest", Platform: "linux/amd64"},
			{ImageRef: "ghcr.io/acme/app-c:latest", Platform: "linux/arm64"},
		},
	})

	deadline := time.Now().Add(testWaitTimeout)

	for time.Now().Before(deadline) && len(webhook.received()) < 3 {
		time.Sleep(time.Millisecond)
	}

	calls := webhook.received()
	if len(calls) != 3 {
		t.Fatalf("received %d calls, want 3 (one per row in the batch): %+v", len(calls), calls)
	}

	seen := map[string]bool{}
	for _, call := range calls {
		seen[call.ResourceID] = true
	}

	for _, want := range []string{
		"ghcr.io/acme/app-a:latest@linux/amd64",
		"ghcr.io/acme/app-b:latest@linux/amd64",
		"ghcr.io/acme/app-c:latest@linux/arm64",
	} {
		if !seen[want] {
			t.Errorf("expected a notification for %q, got calls: %+v", want, calls)
		}
	}
}

func TestNotifier_RecordsSuccessfulDispatch(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()
	recorder := &fakeRecorder{}

	startNotifierWithRecorder(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook}, recorder)

	report := &maintenance.RunReport{
		JobName: "digest-refresh",
		JobType: maintenance.JobTypeDigestRefresh,
		Summary: maintenance.RunSummary{Scanned: 3, Updated: 2},
		Notify:  maintenance.NotifyPolicy{OnChange: true},
		Ended:   time.Now(),
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})

	rec := waitForOneRecord(t, recorder)
	if rec.Event != notify.EventDigestRefreshApplied {
		t.Errorf("Event = %q, want %q", rec.Event, notify.EventDigestRefreshApplied)
	}

	if rec.Channel != "webhook" {
		t.Errorf("Channel = %q, want %q", rec.Channel, "webhook")
	}

	if rec.Outcome != "success" {
		t.Errorf("Outcome = %q, want %q", rec.Outcome, "success")
	}

	if rec.ErrorClass != "" {
		t.Errorf("ErrorClass = %q, want empty", rec.ErrorClass)
	}
}

func TestNotifier_RecordsFailedDispatch(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()
	webhook.err = errChannelBoom
	recorder := &fakeRecorder{}

	startNotifierWithRecorder(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook}, recorder)

	report := &maintenance.RunReport{
		JobName: "digest-refresh",
		JobType: maintenance.JobTypeDigestRefresh,
		Summary: maintenance.RunSummary{Scanned: 3, Updated: 2},
		Notify:  maintenance.NotifyPolicy{OnChange: true},
		Ended:   time.Now(),
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})

	rec := waitForOneRecord(t, recorder)
	if rec.Outcome != "failure" {
		t.Errorf("Outcome = %q, want %q", rec.Outcome, "failure")
	}

	if rec.ErrorClass == "" {
		t.Error("ErrorClass = empty, want a delivery-failure class")
	}
}

// TestNotifier_StopDrainsPendingRecords guards against Stop losing a dispatch record that was
// enqueued but not yet persisted when shutdown begins: the consume loop's context is canceled
// before Stop drains the record queue, so persistence must use its own context rather than the
// (by-then-canceled) one the notification was delivered under.
func TestNotifier_StopDrainsPendingRecords(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()
	recorder := &fakeRecorder{}

	notifier := notify.NewNotifier(bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook}, recorder)

	ctx, cancel := context.WithCancel(context.Background())
	notifier.Start(ctx)

	report := &maintenance.RunReport{
		JobName: "digest-refresh",
		JobType: maintenance.JobTypeDigestRefresh,
		Summary: maintenance.RunSummary{Scanned: 3, Updated: 2},
		Notify:  maintenance.NotifyPolicy{OnChange: true},
		Ended:   time.Now(),
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})

	// Give the consume loop a moment to reach dispatch and enqueue the record, then cancel and
	// stop right away — before Stop's own cancellation could otherwise race the persistence.
	time.Sleep(5 * time.Millisecond)
	cancel()

	stopCtx, stopCancel := context.WithTimeout(context.Background(), testWaitTimeout)
	defer stopCancel()

	notifier.Stop(stopCtx)

	calls := recorder.received()
	if len(calls) != 1 {
		t.Fatalf("dispatch records after Stop: got %d want 1 (record must not be lost on shutdown)",
			len(calls))
	}
}

// TestNotifier_StopDoesNotPanicOnPendingFlapCallback guards against a flap-suppression timer
// (agent.offline, run on its own time.AfterFunc goroutine, outside the consume loop's WaitGroup)
// firing concurrently with Stop: its callback calls dispatch → enqueueDispatchRecord, which sends
// on recordCh — a channel Stop closes. Without ordering the flap-timer shutdown before that
// close, this send can race the close and panic. A near-zero flap window maximizes the chance the
// timer is either already firing or about to fire when Stop is called; run with -race.
func TestNotifier_StopDoesNotPanicOnPendingFlapCallback(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()
	recorder := &fakeRecorder{}

	cfg := &config.NotificationsConfig{
		Routes:                routeAllTo("webhook"),
		FlapSuppressionWindow: time.Nanosecond,
	}

	for range 20 {
		notifier := notify.NewNotifier(
			bus,
			cfg,
			map[string]notify.Channel{"webhook": webhook},
			recorder,
		)

		ctx, cancel := context.WithCancel(context.Background())
		notifier.Start(ctx)

		bus.Publish(eventbus.Event{
			Type:    eventbus.EventAgentStatusChanged,
			Payload: map[string]string{"agentId": "agent-1", "status": "offline"},
		})

		cancel()

		stopCtx, stopCancel := context.WithTimeout(context.Background(), testWaitTimeout)
		notifier.Stop(stopCtx) // must not panic even if the flap timer fires concurrently
		stopCancel()
	}
}

// blockingChannel never returns from Send until released, ignoring ctx entirely — a Channel is a
// plain interface, so nothing in Notifier can force an implementation to honor cancellation.
type blockingChannel struct {
	release chan struct{}
}

func (*blockingChannel) Name() string { return "webhook" }

func (bc *blockingChannel) Send(_ context.Context, _ *notify.Notification) error {
	<-bc.release

	return nil
}

// TestNotifier_StopReturnsWithinDeadlineWhenChannelIgnoresContext guards against Stop's own wait
// for the consume loop to exit (notifier.wg.Wait) being unbounded: if a Channel.Send call ignores
// ctx cancellation and blocks, the consume goroutine never reaches the point where it would check
// ctx.Done() again, so an unbounded wg.Wait() would hang Stop past its caller's shutdown deadline
// regardless of anything Stop does afterward.
func TestNotifier_StopReturnsWithinDeadlineWhenChannelIgnoresContext(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	blocker := &blockingChannel{release: make(chan struct{})}
	recorder := &fakeRecorder{}

	notifier := notify.NewNotifier(bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": blocker}, recorder)

	ctx, cancel := context.WithCancel(context.Background())
	notifier.Start(ctx)

	defer close(blocker.release) // let the blocked Send return so its goroutine doesn't leak

	report := &maintenance.RunReport{
		JobName: "digest-refresh",
		JobType: maintenance.JobTypeDigestRefresh,
		Summary: maintenance.RunSummary{Scanned: 1, Updated: 1},
		Notify:  maintenance.NotifyPolicy{OnChange: true},
		Ended:   time.Now(),
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})

	// Give the consume loop a moment to enter the blocking Send before stopping.
	time.Sleep(5 * time.Millisecond)
	cancel()

	const shutdownDeadline = 20 * time.Millisecond

	stopCtx, stopCancel := context.WithTimeout(context.Background(), shutdownDeadline)
	defer stopCancel()

	start := time.Now()

	notifier.Stop(stopCtx)

	elapsed := time.Since(start)

	if elapsed > time.Second {
		t.Fatalf(
			"Stop took %s, want bounded by the %s shutdown deadline",
			elapsed,
			shutdownDeadline,
		)
	}
}

// TestNotifier_StopIsIdempotent guards against a second or concurrent Stop call re-running the
// teardown (in particular, closing recordCh a second time, which panics): only the first call
// should perform it, and later ones must simply return.
func TestNotifier_StopIsIdempotent(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()
	recorder := &fakeRecorder{}

	notifier := notify.NewNotifier(bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook}, recorder)

	ctx, cancel := context.WithCancel(context.Background())
	notifier.Start(ctx)
	cancel()

	stopCtx, stopCancel := context.WithTimeout(context.Background(), testWaitTimeout)
	defer stopCancel()

	var wg sync.WaitGroup

	const concurrentStops = 5

	wg.Add(concurrentStops)

	for range concurrentStops {
		go func() {
			defer wg.Done()

			notifier.Stop(stopCtx) // concurrent + repeated calls must not panic
		}()
	}

	wg.Wait()
}

// TestNotifier_StopTeardownSurvivesCallerDeadline guards against a Stop call that hits its own
// deadline permanently marking teardown as done: a later, independently-deadlined Stop call must
// still genuinely wait for teardown to finish rather than return immediately because some earlier
// caller already gave up on it.
func TestNotifier_StopTeardownSurvivesCallerDeadline(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	blocker := &blockingChannel{release: make(chan struct{})}
	recorder := &fakeRecorder{}

	notifier := notify.NewNotifier(bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": blocker}, recorder)

	ctx, cancel := context.WithCancel(context.Background())
	notifier.Start(ctx)

	report := &maintenance.RunReport{
		JobName: "digest-refresh",
		JobType: maintenance.JobTypeDigestRefresh,
		Summary: maintenance.RunSummary{Scanned: 1, Updated: 1},
		Notify:  maintenance.NotifyPolicy{OnChange: true},
		Ended:   time.Now(),
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})

	// Give the consume loop a moment to enter the blocking Send before stopping.
	time.Sleep(5 * time.Millisecond)
	cancel()

	// First caller gives up almost immediately — the blocked Send has not returned yet. This
	// must not mark teardown "done" for good.
	shortCtx, shortCancel := context.WithTimeout(context.Background(), time.Millisecond)
	notifier.Stop(shortCtx)
	shortCancel()

	const releaseDelay = 30 * time.Millisecond

	go func() {
		time.Sleep(releaseDelay)
		close(blocker.release)
	}()

	longCtx, longCancel := context.WithTimeout(context.Background(), testWaitTimeout)
	defer longCancel()

	start := time.Now()

	notifier.Stop(longCtx)

	elapsed := time.Since(start)

	if elapsed < releaseDelay/2 {
		t.Fatalf("second Stop call returned after %s, want it to have waited (at least roughly) "+
			"the %s until the blocked Send was released — an early return means it treated "+
			"teardown as already done instead of actually waiting for it", elapsed, releaseDelay)
	}
}
