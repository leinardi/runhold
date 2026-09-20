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
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/leinardi/runhold/internal/config"
	"github.com/leinardi/runhold/internal/eventbus"
	"github.com/leinardi/runhold/internal/imagecheck"
	"github.com/leinardi/runhold/internal/notify"
	"github.com/leinardi/runhold/internal/testsync"
)

const releaseRef = "docker.io/library/nginx:1.2.3"

// busBufferSize is eventbus's per-subscriber buffer. Filling it is how a test makes a blocking
// publish fail without waiting on real backpressure.
const busBufferSize = 64

var errChannelDown = errors.New("channel unavailable")

// markCall is one advance of a delivery watermark.
type markCall struct {
	imageRef string
	kind     string
	version  string
}

// fakeWatermarks records watermark advances, and can fail like a database can.
type fakeWatermarks struct {
	mu    sync.Mutex
	calls []markCall
	err   error
}

func (fwm *fakeWatermarks) MarkReleaseNotified(
	_ context.Context,
	imageRef, kind, version string,
) error {
	fwm.mu.Lock()
	defer fwm.mu.Unlock()

	fwm.calls = append(fwm.calls, markCall{imageRef: imageRef, kind: kind, version: version})

	return fwm.err
}

func (fwm *fakeWatermarks) received() []markCall {
	fwm.mu.Lock()
	defer fwm.mu.Unlock()

	return append([]markCall(nil), fwm.calls...)
}

// namedChannel is a channel that reports its own identifier, so a route naming two channels can be
// told apart in assertions.
type namedChannel struct {
	name string

	mu    sync.Mutex
	calls int
	err   error
}

func (nch *namedChannel) Name() string { return nch.name }

func (nch *namedChannel) Send(_ context.Context, _ *notify.Notification) error {
	nch.mu.Lock()
	defer nch.mu.Unlock()

	nch.calls++

	return nch.err
}

func (nch *namedChannel) sent() int {
	nch.mu.Lock()
	defer nch.mu.Unlock()

	return nch.calls
}

func (nch *namedChannel) setErr(err error) {
	nch.mu.Lock()
	defer nch.mu.Unlock()

	nch.err = err
}

// releaseRoute is a route that names the release event explicitly, which is the only kind that
// delivers one.
func releaseRoute(sendTo ...string) []config.NotificationRouteConfig {
	return []config.NotificationRouteConfig{{
		Match:  config.NotificationRouteMatch{Event: "release.major_available"},
		SendTo: sendTo,
	}}
}

// releaseFixture is a started notifier with its watermark seam under test control.
type releaseFixture struct {
	bus        *eventbus.Bus
	watermarks *fakeWatermarks
	recorder   *fakeRecorder
	notifier   *notify.Notifier
	cancel     context.CancelFunc
	stopOnce   sync.Once
}

// stop shuts this notifier down, for a case that replaces it with another one.
func (rfx *releaseFixture) stop(t *testing.T) {
	t.Helper()

	rfx.stopOnce.Do(func() {
		rfx.cancel()

		stopCtx, stopCancel := context.WithTimeout(context.Background(), testWaitTimeout)
		defer stopCancel()

		rfx.notifier.Stop(stopCtx)
	})
}

func startReleaseNotifier(
	t *testing.T,
	routes []config.NotificationRouteConfig,
	channels map[string]notify.Channel,
) *releaseFixture {
	t.Helper()

	return startReleaseNotifierWith(
		t,
		routes,
		channels,
		eventbus.New(),
		&fakeWatermarks{},
		&fakeRecorder{},
	)
}

// startReleaseNotifierWith is startReleaseNotifier over state a test already holds, so a case can
// restart the notifier — the way a config reload does — and still observe one watermark history
// across both incarnations.
func startReleaseNotifierWith(
	t *testing.T,
	routes []config.NotificationRouteConfig,
	channels map[string]notify.Channel,
	bus *eventbus.Bus,
	watermarks *fakeWatermarks,
	recorder *fakeRecorder,
) *releaseFixture {
	t.Helper()

	// A near-zero dedup window on purpose: dedup is a separate mechanism from the delivery
	// watermark, and leaving it at its default would suppress the second notification about the
	// same release — which is exactly what these cases have to observe.
	notifier := notify.NewNotifier(
		bus,
		&config.NotificationsConfig{Routes: routes, DedupWindow: testDedupWindow},
		channels,
		recorder,
	)
	notifier.SetReleaseWatermarkRecorder(watermarks)

	ctx, cancel := context.WithCancel(context.Background())
	notifier.Start(ctx)

	fix := &releaseFixture{
		bus:        bus,
		watermarks: watermarks,
		recorder:   recorder,
		notifier:   notifier,
		cancel:     cancel,
	}

	t.Cleanup(func() { fix.stop(t) })

	return fix
}

// publishRelease publishes one detected release, the way the engine's emitter does.
func (rfx *releaseFixture) publishRelease(kind, latest string) {
	rfx.bus.Publish(eventbus.Event{
		Type: eventbus.EventReleaseDetected,
		Payload: []imagecheck.ReleaseEvent{{
			ImageRef:   releaseRef,
			Repository: "index.docker.io/library/nginx",
			Kind:       kind,
			RunningTag: "1.2.3",
			LatestTag:  latest,
		}},
	})
}

// settle gives the notifier's consume loop time to finish handling what was published. Used only
// where the expected outcome is that *nothing* happened, which no amount of polling can confirm.
func settle() {
	time.Sleep(50 * time.Millisecond)
}

// waitForRecordSlowly polls for one dispatch record past the ordinary test budget, for the case
// whose outcome is only decided once a blocking publish times out.
func waitForRecordSlowly(t *testing.T, recorder *fakeRecorder) notify.DispatchRecord {
	t.Helper()

	testsync.WaitFor(t, slowRecordTimeout, "a dispatch record", func() bool {
		return len(recorder.received()) > 0
	})

	return recorder.received()[0]
}

// slowRecordTimeout is well past the ordinary test budget because the outcome it waits for is only
// decided when a blocking publish gives up.
const slowRecordTimeout = 10 * time.Second

// testDedupWindow is the near-zero dedup window every release fixture runs with. A case that
// publishes twice about the same image must leave a gap wider than this, or dedup — a different
// mechanism from the delivery watermark — silently swallows the second notification.
const testDedupWindow = time.Millisecond

func waitForMarks(t *testing.T, watermarks *fakeWatermarks, want int) []markCall {
	t.Helper()

	testsync.WaitFor(t, testWaitTimeout, fmt.Sprintf("%d watermark advances", want), func() bool {
		return len(watermarks.received()) >= want
	})

	return watermarks.received()
}

// TestReleaseNotification_ExplicitRouteDeliversAndMarks is the happy path of D6: routed, delivered,
// remembered — and remembered only because it was delivered.
func TestReleaseNotification_ExplicitRouteDeliversAndMarks(t *testing.T) {
	t.Parallel()

	webhook := newFakeChannel()
	fix := startReleaseNotifier(t,
		releaseRoute("webhook"),
		map[string]notify.Channel{"webhook": webhook})

	fix.publishRelease(imagecheck.ReleaseKindMajor, "2.0.0")

	note := waitForOneCall(t, webhook)

	if note.Event != notify.EventReleaseMajorAvailable {
		t.Errorf("event = %q, want release.major_available", note.Event)
	}

	if note.Severity != notify.SeverityInfo {
		t.Errorf("severity = %q, want info — a newer release is not a problem", note.Severity)
	}

	if note.ResourceType != "image" || note.ResourceID != releaseRef {
		t.Errorf("resource = %s/%s, want image/%s", note.ResourceType, note.ResourceID, releaseRef)
	}

	if !strings.Contains(note.Summary, "2.0.0 available (major)") ||
		!strings.Contains(note.Summary, "adopt via IaC") {
		t.Errorf("summary = %q, want the release and the IaC caveat", note.Summary)
	}

	marks := waitForMarks(t, fix.watermarks, 1)
	if marks[0] != (markCall{imageRef: releaseRef, kind: "major", version: "2.0.0"}) {
		t.Errorf("watermark = %+v, want the delivered major", marks[0])
	}

	rec := waitForOneRecord(t, fix.recorder)
	if rec.Channel != "webhook" || rec.Outcome != "success" {
		t.Errorf("dispatch record = %+v, want a webhook success", rec)
	}
}

// TestReleaseNotification_SeverityOnlyRouteNeitherDeliversNorMarks: the explicit-route gate and the
// watermark agree. Nothing was routed, so nothing was delivered, so nothing is remembered — the
// release is still outstanding for the day the operator adds a route.
func TestReleaseNotification_SeverityOnlyRouteNeitherDeliversNorMarks(t *testing.T) {
	t.Parallel()

	webhook := newFakeChannel()
	fix := startReleaseNotifier(t,
		[]config.NotificationRouteConfig{{
			Match:  config.NotificationRouteMatch{Severity: "info"},
			SendTo: []string{"webhook"},
		}},
		map[string]notify.Channel{"webhook": webhook})

	fix.publishRelease(imagecheck.ReleaseKindMajor, "2.0.0")
	settle()

	if calls := webhook.received(); len(calls) != 0 {
		t.Errorf(
			"deliveries = %d, want 0 — a severity-only route does not catch a release",
			len(calls),
		)
	}

	if marks := fix.watermarks.received(); len(marks) != 0 {
		t.Errorf("watermark advances = %+v, want none", marks)
	}
}

// TestReleaseNotification_FailedChannelDoesNotMark: a delivery that failed is not a delivery. The
// watermark stays put so the next pass offers the release again.
func TestReleaseNotification_FailedChannelDoesNotMark(t *testing.T) {
	t.Parallel()

	webhook := newFakeChannel()
	webhook.err = errChannelDown

	fix := startReleaseNotifier(t,
		releaseRoute("webhook"),
		map[string]notify.Channel{"webhook": webhook})

	fix.publishRelease(imagecheck.ReleaseKindMajor, "2.0.0")

	_ = waitForOneCall(t, webhook)

	settle()

	if marks := fix.watermarks.received(); len(marks) != 0 {
		t.Errorf("watermark advances = %+v, want none after a failed send", marks)
	}

	rec := waitForOneRecord(t, fix.recorder)
	if rec.Outcome != "failure" {
		t.Errorf("dispatch outcome = %q, want failure", rec.Outcome)
	}
}

// TestReleaseNotification_PartialSuccessDoesNotMark: a route naming two channels where one fails
// has not delivered the notification — half the operators who asked were not told. The next pass
// re-delivers to both, and the one that already succeeded sees a duplicate. That is the lesser of
// the two available mistakes: the alternative is a release nobody hears about again.
func TestReleaseNotification_PartialSuccessDoesNotMark(t *testing.T) {
	t.Parallel()

	email := &namedChannel{name: "email"}
	gotify := &namedChannel{name: "gotify", err: errChannelDown}

	fix := startReleaseNotifier(t,
		releaseRoute("email", "gotify"),
		map[string]notify.Channel{"email": email, "gotify": gotify})

	fix.publishRelease(imagecheck.ReleaseKindMajor, "2.0.0")
	settle()

	if email.sent() != 1 || gotify.sent() != 1 {
		t.Fatalf("sends = email %d / gotify %d, want 1 each", email.sent(), gotify.sent())
	}

	if marks := fix.watermarks.received(); len(marks) != 0 {
		t.Errorf("watermark advances = %+v, want none on a partial delivery", marks)
	}

	// The next pass offers the same release again, because nothing recorded it as sent.
	gotify.setErr(nil)
	fix.publishRelease(imagecheck.ReleaseKindMajor, "2.0.0")

	marks := waitForMarks(t, fix.watermarks, 1)
	if marks[0] != (markCall{imageRef: releaseRef, kind: "major", version: "2.0.0"}) {
		t.Errorf("watermark = %+v, want the release both channels finally accepted", marks[0])
	}

	if email.sent() != 2 || gotify.sent() != 2 {
		t.Errorf("sends after the retry = email %d / gotify %d, want 2 each",
			email.sent(), gotify.sent())
	}
}

// TestReleaseNotification_DisabledChannelDoesNotMark: a route naming a channel that was never
// built — configured off, or misspelled — is an operator asking to be told somewhere that does not
// exist. Reporting success would record a delivery to nobody; instead the release stays
// outstanding and arrives when the channel is enabled.
func TestReleaseNotification_DisabledChannelDoesNotMark(t *testing.T) {
	t.Parallel()

	fix := startReleaseNotifier(t,
		releaseRoute("gotify"),
		map[string]notify.Channel{})

	fix.publishRelease(imagecheck.ReleaseKindMajor, "2.0.0")
	settle()

	if marks := fix.watermarks.received(); len(marks) != 0 {
		t.Errorf("watermark advances = %+v, want none for a channel that was never built", marks)
	}
}

// TestReleaseNotification_DisabledChannelDeliversOnceEnabled is the other half of the same rule:
// because nothing was marked, the release is still outstanding, and it is delivered once the
// channel exists.
//
// Enabling a channel is a restart here, which is what it is in production too — the channel map is
// built at construction from config, and a notifier already running is not asked to mutate it. The
// watermark history spans both incarnations, which is the point: the first one recorded nothing.
func TestReleaseNotification_DisabledChannelDeliversOnceEnabled(t *testing.T) {
	t.Parallel()

	bus := eventbus.New()
	watermarks := &fakeWatermarks{}
	routes := releaseRoute("gotify")

	disabled := startReleaseNotifierWith(
		t, routes, map[string]notify.Channel{}, bus, watermarks, &fakeRecorder{},
	)

	disabled.publishRelease(imagecheck.ReleaseKindMajor, "2.0.0")
	settle()

	if marks := watermarks.received(); len(marks) != 0 {
		t.Fatalf("watermark advances = %+v, want none while the channel is disabled", marks)
	}

	disabled.stop(t)

	gotify := &namedChannel{name: "gotify"}
	enabled := startReleaseNotifierWith(
		t, routes, map[string]notify.Channel{"gotify": gotify}, bus, watermarks, &fakeRecorder{},
	)

	enabled.publishRelease(imagecheck.ReleaseKindMajor, "2.0.0")

	marks := waitForMarks(t, watermarks, 1)
	if marks[0].version != "2.0.0" {
		t.Errorf("watermark = %+v, want 2.0.0 once the channel exists", marks[0])
	}

	if gotify.sent() != 1 {
		t.Errorf("sends = %d, want 1 — the outstanding release, delivered once", gotify.sent())
	}
}

// TestReleaseNotification_UIOnlyMarksAndPublishesAToast: ui-only is a real channel for a release.
// Nothing else on the browser stream says a newer version exists, so the toast is the delivery —
// and the publish succeeding is what makes it one.
func TestReleaseNotification_UIOnlyMarksAndPublishesAToast(t *testing.T) {
	t.Parallel()

	fix := startReleaseNotifier(t, releaseRoute("ui-only"), map[string]notify.Channel{})

	sub := fix.bus.Subscribe()
	t.Cleanup(sub.Unsubscribe)

	fix.publishRelease(imagecheck.ReleaseKindMajor, "2.0.0")

	deadline := time.After(testWaitTimeout)

	for {
		select {
		case evt := <-sub.C():
			if evt.Type != eventbus.EventNotificationUI {
				continue
			}

			payload, ok := evt.Payload.(map[string]string)
			if !ok {
				t.Fatalf("toast payload = %T, want map[string]string", evt.Payload)
			}

			if payload["imageRef"] != releaseRef {
				t.Errorf("toast imageRef = %q, want %q", payload["imageRef"], releaseRef)
			}

			if payload["event"] != "release.major_available" {
				t.Errorf("toast event = %q, want release.major_available", payload["event"])
			}

			if payload["summary"] == "" || payload["link"] == "" {
				t.Errorf("toast payload = %+v, want a summary and a link", payload)
			}

			marks := waitForMarks(t, fix.watermarks, 1)
			if marks[0].version != "2.0.0" {
				t.Errorf("watermark = %+v, want 2.0.0", marks[0])
			}

			return
		case <-deadline:
			t.Fatal("no notification.ui event arrived")
		}
	}
}

// TestReleaseNotification_UIOnlySaturatedSubscriberDoesNotMark: a toast the bus would not accept
// is a failed channel.
//
// The subscriber here never reads, so its buffer fills and the publish gives up. That is the case
// worth being strict about: recording a delivery for a toast nobody was shown would retire the
// release permanently on the strength of an event that went nowhere.
func TestReleaseNotification_UIOnlySaturatedSubscriberDoesNotMark(t *testing.T) {
	t.Parallel()

	fix := startReleaseNotifier(t, releaseRoute("ui-only"), map[string]notify.Channel{})

	// A subscriber that never drains, filled past its buffer so the next publish has nowhere to go.
	stuck := fix.bus.Subscribe()
	t.Cleanup(stuck.Unsubscribe)

	for range busBufferSize + 1 {
		fix.bus.Publish(eventbus.Event{Type: eventbus.EventInventoryUpdated})
	}

	// The filler also landed in the notifier's own inbox; let its loop drain that before the
	// release is published, or the release itself would be the event that gets dropped.
	settle()

	fix.publishRelease(imagecheck.ReleaseKindMajor, "2.0.0")

	// The publish gives up only after the per-subscriber budget expires, so this waits longer than
	// the ordinary helpers do.
	rec := waitForRecordSlowly(t, fix.recorder)
	if rec.Channel != "ui-only" || rec.Outcome != "failure" {
		t.Errorf("dispatch record = %+v, want a ui-only failure", rec)
	}

	if marks := fix.watermarks.received(); len(marks) != 0 {
		t.Errorf("watermark advances = %+v, want none for a toast that was not accepted", marks)
	}
}

// TestReleaseNotification_UIOnlyWithAFailingExternalChannelDoesNotMark: every channel on the route
// has to accept it. A toast shown to whoever happens to have the tab open does not make up for the
// webhook that failed.
func TestReleaseNotification_UIOnlyWithAFailingExternalChannelDoesNotMark(t *testing.T) {
	t.Parallel()

	webhook := newFakeChannel()
	webhook.err = errChannelDown

	fix := startReleaseNotifier(t,
		releaseRoute("ui-only", "webhook"),
		map[string]notify.Channel{"webhook": webhook})

	fix.publishRelease(imagecheck.ReleaseKindMajor, "2.0.0")

	_ = waitForOneCall(t, webhook)

	settle()

	if marks := fix.watermarks.received(); len(marks) != 0 {
		t.Errorf("watermark advances = %+v, want none while one channel failed", marks)
	}
}

// TestReleaseNotification_HigherMajorNotifiesAgain: the watermark records a version, not a fact
// about the image. A newer major is a new thing to say, and the emitter offers it again.
func TestReleaseNotification_HigherMajorNotifiesAgain(t *testing.T) {
	t.Parallel()

	webhook := newFakeChannel()
	fix := startReleaseNotifier(t,
		releaseRoute("webhook"),
		map[string]notify.Channel{"webhook": webhook})

	fix.publishRelease(imagecheck.ReleaseKindMajor, "2.0.0")
	waitForMarks(t, fix.watermarks, 1)

	// Clear of the dedup window first: dedup keys on (event, resource), so a second notification
	// about this image inside the window is suppressed by a mechanism this case is not about. The
	// gap the polling above happens to leave is not one — on a loaded machine both publishes can
	// land inside the same millisecond, and the case then fails for dedup rather than for the
	// watermark behavior it pins.
	time.Sleep(50 * testDedupWindow)

	// The same image, a higher major. The emitter decides what is past the watermark; what this
	// asserts is that the notifier delivers and records the newer one rather than treating the
	// image as already handled.
	fix.publishRelease(imagecheck.ReleaseKindMajor, "3.0.0")

	marks := waitForMarks(t, fix.watermarks, 2)
	if marks[1] != (markCall{imageRef: releaseRef, kind: "major", version: "3.0.0"}) {
		t.Errorf("second watermark = %+v, want 3.0.0 on the same reference", marks[1])
	}

	if webhook.received()[1].Summary == webhook.received()[0].Summary {
		t.Error("the second notification repeated the first release rather than the newer one")
	}
}

// TestReleaseNotification_MinorPatchKindMapsToItsOwnEvent: the two kinds are separate events and
// separate watermarks, because a delivered major says nothing about whether the minor/patch
// notification was ever sent.
func TestReleaseNotification_MinorPatchKindMapsToItsOwnEvent(t *testing.T) {
	t.Parallel()

	webhook := newFakeChannel()
	fix := startReleaseNotifier(t,
		[]config.NotificationRouteConfig{{
			Match:  config.NotificationRouteMatch{Event: "release.minor_patch_available"},
			SendTo: []string{"webhook"},
		}},
		map[string]notify.Channel{"webhook": webhook})

	fix.publishRelease(imagecheck.ReleaseKindMinorPatch, "1.3.0")

	note := waitForOneCall(t, webhook)
	if note.Event != notify.EventReleaseMinorPatchAvailable {
		t.Errorf("event = %q, want release.minor_patch_available", note.Event)
	}

	marks := waitForMarks(t, fix.watermarks, 1)
	if marks[0].kind != "minor_patch" || marks[0].version != "1.3.0" {
		t.Errorf("watermark = %+v, want the minor_patch kind at 1.3.0", marks[0])
	}
}

// TestReleaseNotification_WatermarkFailureStillDelivered: failing to remember a delivery costs a
// duplicate next pass, which is the safe direction. It must not turn into a failed notification.
func TestReleaseNotification_WatermarkFailureStillDelivered(t *testing.T) {
	t.Parallel()

	webhook := newFakeChannel()
	fix := startReleaseNotifier(t,
		releaseRoute("webhook"),
		map[string]notify.Channel{"webhook": webhook})

	fix.watermarks.mu.Lock()
	fix.watermarks.err = errChannelDown
	fix.watermarks.mu.Unlock()

	fix.publishRelease(imagecheck.ReleaseKindMajor, "2.0.0")

	_ = waitForOneCall(t, webhook)
	waitForMarks(t, fix.watermarks, 1)
}
