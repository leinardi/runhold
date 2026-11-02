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

import { useI18n } from 'vue-i18n'
import type { Task } from '@/api/tasks'
import { useNodeNames } from './useNodeNames'
import { hasRememberedSession } from './useRememberedSession'
import { useSession } from './useSession'

/** One running task the Terminal tab can attach to. */
export interface TerminalTaskOption {
  containerId: string
  label: string
}

// The same short task ID the log line prefix names a slotless task by.
const TASK_ID_SHORT = 12

/**
 * The running tasks of a service the terminal picker offers, labelled the way Docker names the task
 * — the service's name and its slot — and the host it runs on. A service ID or a node ID is a string
 * nobody recognises; the host is what tells two replicas apart for the operator choosing one. A
 * global task has no slot: its host alone names it.
 */
export function useTerminalTaskOptions() {
  const { t } = useI18n()
  const { nameOf } = useNodeNames()

  function label(task: Task, service: string): string {
    if (!task.nodeId) return `${service}.${task.slot ?? task.taskId.slice(0, TASK_ID_SHORT)}`

    return t('drawer.terminal.taskOnNode', {
      task: task.slot == null ? service : `${service}.${task.slot}`,
      node: nameOf.value(task.nodeId) ?? task.nodeId.slice(0, TASK_ID_SHORT),
    })
  }

  // A service's task list is its retained history too, so only a running task is attachable.
  return (tasks: readonly Task[], service: string): TerminalTaskOption[] => tasks
    .filter((task): task is Task & { containerId: string } => !!task.containerId && task.currentState === 'running')
    .map((task) => ({ containerId: task.containerId, label: label(task, service) }))
}

/**
 * Which task the picker starts on. One running task is attached to at once. With several, the
 * operator chooses, unless one of them holds a session this operator can resume: reopening the
 * panel then returns to it, so Resume is offered without picking the task again (QA-121).
 */
export function useTerminalTaskPreselection() {
  const { user } = useSession()

  return (options: readonly TerminalTaskOption[]): string | null => {
    if (options.length === 1) return options[0].containerId

    return options.find((option) => hasRememberedSession(user.value, option.containerId))?.containerId ?? null
  }
}
