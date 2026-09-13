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

export function listTasksData(params: URLSearchParams): { items: Task[]; total: number } {
  const svcId = params.get('service_id') ?? params.get('serviceId')
  const nId = params.get('node_id') ?? params.get('nodeId')
  let base = ALL_TASKS
  if (svcId) base = base.filter(t => t.serviceId === svcId)
  if (nId) base = base.filter(t => t.nodeId === nId)
  return paginate(base, params)
}

export function getTaskData(id: string): Task | undefined {
  return TASK_BY_ID.get(id)
}
