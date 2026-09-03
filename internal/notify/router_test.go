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

package notify

import (
	"testing"

	"github.com/leinardi/runhold/internal/config"
)

func route(event, severity, resourceType string, sendTo ...string) config.NotificationRouteConfig {
	return config.NotificationRouteConfig{
		Match: config.NotificationRouteMatch{
			Event:        event,
			Severity:     severity,
			ResourceType: resourceType,
		},
		SendTo: sendTo,
	}
}

// TestResolveChannels_ExplicitRouteGate is the rule that keeps the noisiest event Runhold has from
// arriving by accident.
//
// A route that names no event is asking about what happens to this deployment. An upstream project
// cutting a release is not that: it is informational, it repeats, and it is about someone else's
// software. So a wildcard route catches everything except the release pair, and routing those takes
// one line of config that says so.
func TestResolveChannels_ExplicitRouteGate(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name        string
		event       EventName
		severity    Severity
		routes      []config.NotificationRouteConfig
		wantMatched bool
	}{
		{
			name:        "a severity-only route does not catch a release",
			event:       EventReleaseMajorAvailable,
			severity:    SeverityInfo,
			routes:      []config.NotificationRouteConfig{route("", "info", "", "webhook")},
			wantMatched: false,
		},
		{
			name:        "a resource-type-only route does not catch a release either",
			event:       EventReleaseMinorPatchAvailable,
			severity:    SeverityInfo,
			routes:      []config.NotificationRouteConfig{route("", "", "image", "webhook")},
			wantMatched: false,
		},
		{
			name:        "a catch-all route does not catch a release",
			event:       EventReleaseMajorAvailable,
			severity:    SeverityInfo,
			routes:      []config.NotificationRouteConfig{route("", "", "", "webhook")},
			wantMatched: false,
		},
		{
			name:     "a route that names the event does",
			event:    EventReleaseMajorAvailable,
			severity: SeverityInfo,
			routes: []config.NotificationRouteConfig{
				route("release.major_available", "", "", "webhook"),
			},
			wantMatched: true,
		},
		{
			name:     "naming the other release event is not naming this one",
			event:    EventReleaseMajorAvailable,
			severity: SeverityInfo,
			routes: []config.NotificationRouteConfig{
				route("release.minor_patch_available", "", "", "webhook"),
			},
			wantMatched: false,
		},
		{
			// The gate is for the release pair alone: every other event still routes by severity,
			// resource type or a wildcard, exactly as it did before.
			name:        "a wildcard route still catches everything else",
			event:       EventImageCheckStale,
			severity:    SeverityWarning,
			routes:      []config.NotificationRouteConfig{route("", "", "", "webhook")},
			wantMatched: true,
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()

			note := &Notification{
				Event:        tc.event,
				Severity:     tc.severity,
				ResourceType: "image",
				ResourceID:   "nginx:1.2.3",
			}

			sendTo, matched := resolveChannels(tc.routes, note)

			if matched != tc.wantMatched {
				t.Fatalf("matched = %v, want %v", matched, tc.wantMatched)
			}

			if matched && len(sendTo) == 0 {
				t.Error("a matching route reported no channels")
			}

			if !matched && sendTo != nil {
				t.Errorf("sendTo = %v, want none when nothing matched", sendTo)
			}
		})
	}
}

// TestResolveChannels_FirstMatchWins: routes are evaluated like firewall rules, not unioned — the
// first one that applies decides, and an explicit empty send_to on it is a decision to send
// nothing rather than a reason to keep looking.
func TestResolveChannels_FirstMatchWins(t *testing.T) {
	t.Parallel()

	note := &Notification{
		Event:        EventDigestRefreshApplied,
		Severity:     SeverityInfo,
		ResourceType: "service",
	}

	routes := []config.NotificationRouteConfig{
		route("digest_refresh.applied", "", ""),
		route("", "", "", "webhook"),
	}

	sendTo, matched := resolveChannels(routes, note)

	if !matched {
		t.Fatal("matched = false, want the first route to apply")
	}

	if len(sendTo) != 0 {
		t.Errorf("sendTo = %v, want none — the matching route names no channel", sendTo)
	}
}

// TestResolveChannels_ExplicitRouteGateDoesNotDependOnSeverity: the gate is about which event it
// is, not how severe it is. A release notification given a warning severity is still one only a
// named route delivers.
func TestResolveChannels_ExplicitRouteGateDoesNotDependOnSeverity(t *testing.T) {
	t.Parallel()

	note := &Notification{
		Event:        EventReleaseMajorAvailable,
		Severity:     SeverityWarning,
		ResourceType: "image",
	}

	_, matched := resolveChannels(
		[]config.NotificationRouteConfig{route("", "warning", "", "webhook")},
		note,
	)

	if matched {
		t.Error("a severity-only route caught a release notification")
	}
}
