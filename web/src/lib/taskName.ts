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

// Docker names a Swarm task's container <service>.<slot>.<taskId>, and a task with no slot — a
// global service's — <service>.<nodeId>.<taskId>. A slot is a number; a node ID is Swarm's
// 25-character lowercase ID, which is what keeps an ordinary dotted name from reading as a task.
const TASK_NAME_RE = /^(.+)\.(\d+|[a-z0-9]{25})\.([a-z0-9]+)$/
const SLOT_RE = /^\d+$/

/** A task has a replica slot or, when it has none, the node it is pinned to — never both. */
export type TaskName = { service: string; taskId: string } & (
  | { slot: string; nodeId: null }
  | { slot: null; nodeId: string }
)

/** Splits a Swarm task's container name into its parts, or null for any other name. */
export function parseTaskName(name: string): TaskName | null {
  const match = TASK_NAME_RE.exec(name.replace(/^\//, ''))
  if (!match) return null

  const [, service = '', slotOrNode = '', taskId = ''] = match

  return SLOT_RE.test(slotOrNode)
    ? { service, taskId, slot: slotOrNode, nodeId: null }
    : { service, taskId, slot: null, nodeId: slotOrNode }
}

const TASK_LABEL_ID_LENGTH = 12

/**
 * The name a task row reads: <service>.<slot>, or — a global service's or a job's task, which has no
 * slot — <service>.<task ID prefix>, as the task's container name and `docker service ps` tell
 * such tasks apart, rather than a "?" that every one of them shares.
 */
export function taskLabel(service: string, task: { slot?: number | null; taskId: string }): string {
  return `${service}.${task.slot ?? task.taskId.slice(0, TASK_LABEL_ID_LENGTH)}`
}

/**
 * The name an operator reads for a container: a task's ID cut to taskIdLength, and a global task's
 * node ID replaced by what hostOf calls that node — the node ID is a string nobody recognises, the
 * host is the one thing that tells two global tasks apart. Any other name comes back unchanged,
 * without the leading slash the engine gives it.
 */
export function readableTaskName(
  name: string,
  hostOf: (nodeId: string) => string | null,
  taskIdLength: number,
): string {
  const task = parseTaskName(name)
  if (!task) return name.replace(/^\//, '')

  const where = task.nodeId === null ? task.slot : (hostOf(task.nodeId) ?? task.nodeId)

  return `${task.service}.${where}.${task.taskId.slice(0, taskIdLength)}`
}
