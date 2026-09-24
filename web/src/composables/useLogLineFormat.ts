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

import { toValue, type MaybeRefOrGetter } from 'vue'
import type { LogLine } from '@/api/logEvents'

// How much of a task ID stands in for a slot the line does not have, as docker service logs does.
const TASK_ID_SHORT = 12

// The docker service logs prefix of a line a Swarm task wrote: "<service>.<slot>@<node> | ". A
// global service's task, or one whose slot could not be resolved, is named by its short task ID
// instead. Everything comes from the line itself, so no query is involved: a line from a task that
// has since been replaced, or that no loaded page of tasks holds, is named just the same.
function taskPrefix(title: string, line: LogLine): string {
  if (!line.task) return ''
  const replica = line.slot ? String(line.slot) : line.task.slice(0, TASK_ID_SHORT)
  const node = line.node ? `@${line.node}` : ''
  return `${title}.${replica}${node} | `
}

// Formats a log line the way the Logs tab shows it, searches it and downloads it. title is the
// panel target's own name — for a service, the service name its task prefixes start with.
export function useLogLineFormat(options: {
  title: MaybeRefOrGetter<string>
  showTimestamps: MaybeRefOrGetter<boolean>
}) {
  function formatLogLine(line: LogLine): string {
    const stamp = toValue(options.showTimestamps) && line.ts ? `${line.ts} ` : ''
    const stream = line.stream ? `[${line.stream}] ` : ''
    return `${taskPrefix(toValue(options.title), line)}${stamp}${stream}${line.line}`
  }

  return { formatLogLine }
}
