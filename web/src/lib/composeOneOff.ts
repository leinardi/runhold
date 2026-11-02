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

// A `docker compose run` container carries its service's project and service labels, but it is a
// command invocation, not an instance of that deployment, and the workloads projection leaves it
// out (internal/api/workloads/derive.go). One reading of the label for every surface that has to
// tell the two apart.
export function isComposeOneOff(container: { labels?: Record<string, string> | null } | null | undefined): boolean {
  return container?.labels?.['com.docker.compose.oneoff']?.toLowerCase() === 'true'
}
