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

import "github.com/leinardi/runhold/internal/config"

// routeMatches reports whether route applies to note. Empty match fields are wildcards
// (notifications.md "Notification Routing": "Match by event name", "Match by severity", "Match by
// resource type where practical").
func routeMatches(route config.NotificationRouteConfig, note *Notification) bool {
	if route.Match.Event != "" && route.Match.Event != string(note.Event) {
		return false
	}

	// An event that requires an explicit route is not caught by a wildcard one. A route that names
	// no event is asking for "whatever happens to my deployment", and an upstream project cutting
	// a release is not that — see explicitRouteEvents.
	if route.Match.Event == "" && note.Event.RequiresExplicitRoute() {
		return false
	}

	if route.Match.Severity != "" && route.Match.Severity != string(note.Severity) {
		return false
	}

	if route.Match.ResourceType != "" && route.Match.ResourceType != note.ResourceType {
		return false
	}

	return true
}

// resolveChannels returns the channel identifiers note should be sent to, applying the first
// matching route in config order — routes are evaluated like firewall rules, not unioned. matched
// is false when no route matches at all, which means no delivery: routing is opt-in, matching
// notifications.md's "Notification Philosophy" ("Do not spam"). An explicit `send_to: []` on a
// matching route also means no delivery, but matched is true (the route did apply).
//
// Some events go further and require a route that names them; see EventName.RequiresExplicitRoute.
func resolveChannels(
	routes []config.NotificationRouteConfig,
	note *Notification,
) (sendTo []string, matched bool) {
	for _, route := range routes {
		if routeMatches(route, note) {
			return route.SendTo, true
		}
	}

	return nil, false
}
