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
 *
 */

//! Route matching (`router.go`, notifications.md "Notification Routing").

use super::Notification;
use crate::config::Route;

/// Whether `route` applies to `note` (`routeMatches`). An empty match field is a wildcard, but
/// an event that needs an explicit route is never caught by a route that names no event.
fn route_matches(route: &Route, note: &Notification) -> bool {
    let matcher = &route.matcher;
    if !matcher.event.is_empty() && matcher.event != note.event.as_str() {
        return false;
    }
    if matcher.event.is_empty() && note.event.requires_explicit_route() {
        return false;
    }
    if !matcher.severity.is_empty() && matcher.severity != note.severity.as_str() {
        return false;
    }
    if !matcher.resource_type.is_empty() && matcher.resource_type != note.resource_type {
        return false;
    }
    true
}

/// The channels `note` goes to: the first matching route's, in config order, like firewall rules
/// (`resolveChannels`). `None` when no route matches, which means no delivery: routing is opt-in.
/// A matching route with `send_to: []` answers an empty list.
pub(super) fn resolve_channels<'routes>(
    routes: &'routes [Route],
    note: &Notification,
) -> Option<&'routes [String]> {
    routes
        .iter()
        .find(|route| route_matches(route, note))
        .map(|route| route.send_to.as_slice())
}

#[cfg(test)]
mod tests;
