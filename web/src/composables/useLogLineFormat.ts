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
import { stripAnsi } from '@/lib/ansi'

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

// Each line's text without its escapes. The search filter reads every buffered line on every
// keystroke, and a line never changes once it has arrived, so each is stripped once.
const plainText = new WeakMap<LogLine, string>()

// A log line's text as search and download see it: the line with every ANSI escape removed.
export function plainLogText(line: LogLine): string {
  let text = plainText.get(line)
  if (text === undefined) {
    text = stripAnsi(line.line)
    plainText.set(line, text)
  }
  return text
}

// Formats a log line the way the Logs tab shows it, searches it and downloads it. title is the
// panel target's own name — for a service, the service name its task prefixes start with.
export function useLogLineFormat(options: {
  title: MaybeRefOrGetter<string>
  showTimestamps: MaybeRefOrGetter<boolean>
}) {
  // What comes before the line's own text: task prefix, timestamp and stream.
  function formatLogLinePrefix(line: LogLine): string {
    const stamp = toValue(options.showTimestamps) && line.ts ? `${line.ts} ` : ''
    const stream = line.stream ? `[${line.stream}] ` : ''
    return `${taskPrefix(toValue(options.title), line)}${stamp}${stream}`
  }

  // The whole line as plain text. The Logs tab shows the prefix followed by the line in colour,
  // which reads as exactly this.
  function formatLogLine(line: LogLine): string {
    return `${formatLogLinePrefix(line)}${plainLogText(line)}`
  }

  return { formatLogLine, formatLogLinePrefix }
}
