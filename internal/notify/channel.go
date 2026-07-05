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

import "context"

// Channel delivers a Notification to one external system. Concrete channels (email, webhook,
// gotify, apprise) ship in v0.4c phase C3; this interface is the seam that lets the Notifier and
// each channel be tested independently of the other. A channel's Name must match the identifier
// operators use in `notifications.routes[].send_to`.
type Channel interface {
	Name() string
	Send(ctx context.Context, note *Notification) error
}

// channelUIOnly is the reserved send_to identifier meaning "no external delivery" — the browser
// event stream already reflects the underlying job/audit events, so this is a documented no-op
// rather than an unknown-channel warning (notifications.md routing example).
const channelUIOnly = "ui-only"
