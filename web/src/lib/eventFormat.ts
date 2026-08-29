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

export function fmtEventTime(dateStr: string): string {
  return new Date(dateStr).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
}

export function eventKind(result: string): 'ok' | 'danger' | 'warn' | 'unknown' {
  if (result === 'success') return 'ok'
  if (result === 'failure') return 'danger'
  // `indeterminate` is not a milder failure: it means the mutation may or may not have taken
  // effect, and the target is blocked until an operator says otherwise. Rendering it as `warn`
  // alongside `partial` would read as "mostly fine", which is the one thing it is not.
  if (result === 'indeterminate') return 'unknown'
  return 'warn'
}
