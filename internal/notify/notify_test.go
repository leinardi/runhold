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
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/dockerclient"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/maintenance"
	"github.com/leinardi/runhold/internal/notify"
)

const testWaitTimeout = 2 * time.Second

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

// startNotifier builds and starts a Notifier wired to bus/cfg/channels, stopping it automatically
// at test cleanup.
func startNotifier(
	t *testing.T,
	bus *eventbus.Bus,
	cfg *config.NotificationsConfig,
	channels map[string]notify.Channel,
) {
	t.Helper()

	notifier := notify.NewNotifier(bus, cfg, channels)

	ctx, cancel := context.WithCancel(context.Background())
	notifier.Start(ctx)

	t.Cleanup(func() {
		cancel()
		notifier.Stop()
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

func TestNotifier_ImageScanAlwaysCompletes(t *testing.T) {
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
	}
	bus.Publish(eventbus.Event{Type: eventbus.EventJobRunCompleted, Payload: report})

	note := waitForOneCall(t, webhook)
	if note.Event != notify.EventImageScanCompleted {
		t.Errorf("Event = %q, want %q", note.Event, notify.EventImageScanCompleted)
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

	cfg := &config.NotificationsConfig{
		Routes:                routeAllTo("webhook"),
		FlapSuppressionWindow: 20 * time.Millisecond,
	}
	startNotifier(t, bus, cfg, map[string]notify.Channel{"webhook": webhook})

	bus.Publish(eventbus.Event{
		Type:    eventbus.EventAgentStatusChanged,
		Payload: map[string]string{"agentId": "agent-1", "status": "offline"},
	})

	// Reconnect well before the (short) flap window elapses — must cancel the pending timer.
	time.Sleep(5 * time.Millisecond)
	bus.Publish(eventbus.Event{
		Type:    eventbus.EventAgentStatusChanged,
		Payload: map[string]string{"agentId": "agent-1", "status": "online"},
	})

	time.Sleep(40 * time.Millisecond)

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

func TestNotifier_ServiceRolledBackFiresOnRollbackEntry(t *testing.T) {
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
			"state":         "rollback_started",
			"previousState": "paused",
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

// TestNotifier_ServiceRollbackPhaseAdvanceNeverRefires guards against re-firing
// service.rolled_back on every rollback phase transition (rollback_started -> rollback_paused ->
// rollback_completed) — it must fire once, on entry into the rollback_* family.
func TestNotifier_ServiceRollbackPhaseAdvanceNeverRefires(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	webhook := newFakeChannel()

	startNotifier(t, bus, &config.NotificationsConfig{Routes: routeAllTo("webhook")},
		map[string]notify.Channel{"webhook": webhook})

	bus.Publish(eventbus.Event{
		Type: eventbus.EventServiceUpdateStatusChanged,
		Payload: map[string]string{
			"serviceId": "svc-3", "name": "api", "state": "rollback_completed",
			"previousState": "rollback_started",
		},
	})

	time.Sleep(20 * time.Millisecond)

	if calls := webhook.received(); len(calls) != 0 {
		t.Errorf("expected an in-family rollback phase advance to never re-notify, got %+v", calls)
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

func TestEventName_Emitted(t *testing.T) {
	t.Parallel()

	deferred := []notify.EventName{
		notify.EventReleaseMajorAvailable,
		notify.EventReleaseMinorPatchAvailable,
	}

	for _, event := range deferred {
		if event.Emitted() {
			t.Errorf("%q.Emitted() = true, want false (deferred)", event)
		}
	}

	emitted := []notify.EventName{
		notify.EventDigestRefreshApplied,
		notify.EventDigestRefreshSkipped,
		notify.EventDigestRefreshFailed,
		notify.EventImageScanCompleted,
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

	if len(notify.EventNames) != len(deferred)+len(emitted) {
		t.Errorf(
			"EventNames has %d entries, want %d",
			len(notify.EventNames),
			len(deferred)+len(emitted),
		)
	}
}
