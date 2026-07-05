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

import "time"

// Notification is the sanitized, channel-agnostic message delivered by a Channel. Fields are
// deliberately limited to identifiers, event, summary, and a UI link (notifications.md
// "Security": never secret values, registry credentials, terminal content, or raw log data).
type Notification struct {
	Event        EventName
	Severity     Severity
	ResourceType string
	ResourceID   string
	Summary      string
	Link         string
	OccurredAt   time.Time
}
