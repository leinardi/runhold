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

import { paginate, type Task } from './mappers'
import { ALL_TASKS, TASK_BY_ID } from './indexes'

// The server's filters: camelCase first, snake_case second, and exclusive — the first one present
// (service, then node, then state) is the one applied.
export function listTasksData(params: URLSearchParams): { items: Task[]; total: number } {
  const svcId = params.get('serviceId') ?? params.get('service_id')
  const nId = params.get('nodeId') ?? params.get('node_id')
  const state = params.get('currentState') ?? params.get('current_state')
  let base = ALL_TASKS
  if (svcId) base = serviceHistory(base.filter(t => t.serviceId === svcId))
  else if (nId) base = base.filter(t => t.nodeId === nId)
  else if (state) base = base.filter(t => t.currentState === state)
  return paginate(base, params)
}

// The server's ListServiceTaskHistory order: the tasks Swarm still wants first, then by slot, then
// the newest attempt first.
function serviceHistory(tasks: Task[]): Task[] {
  const latest = (t: Task) => t.finishedAt ?? t.startedAt ?? t.createdAt ?? ''

  return [...tasks].sort((a, b) =>
    Number(a.desiredState === 'shutdown') - Number(b.desiredState === 'shutdown')
    || (a.slot ?? Number.MAX_SAFE_INTEGER) - (b.slot ?? Number.MAX_SAFE_INTEGER)
    || latest(b).localeCompare(latest(a))
    || a.taskId.localeCompare(b.taskId))
}

export function getTaskData(id: string): Task | undefined {
  return TASK_BY_ID.get(id)
}
