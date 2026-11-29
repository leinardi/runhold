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

import { describe, expect, it } from 'vitest'
import { parseTaskName, readableTaskName, taskLabel } from './taskName'

const NODE_ID = 'k3x9q2m7v5n8b4c6z1w0p5r7t'
const TASK_ID = 'abcdefghijklmnopqrstuvwxy'
const hosts = (id: string) => (id === NODE_ID ? 'ch7' : null)

describe('parseTaskName', () => {
  it('reads a replicated task: service, slot and task ID', () => {
    expect(parseTaskName(`/web.2.${TASK_ID}`)).toEqual({ service: 'web', slot: '2', nodeId: null, taskId: TASK_ID })
  })

  it('reads a global task: service, node ID and task ID', () => {
    expect(parseTaskName(`agent.${NODE_ID}.${TASK_ID}`)).toEqual({ service: 'agent', slot: null, nodeId: NODE_ID, taskId: TASK_ID })
  })

  it('keeps a dotted service name whole', () => {
    expect(parseTaskName(`rhlab.shell.1.${TASK_ID}`)?.service).toBe('rhlab.shell')
  })

  it.each(['media-jellyfin-1', 'api', 'a.b.c', 'web.tooshort.abc'])('is not fooled by %s', (name) => {
    expect(parseTaskName(name)).toBeNull()
  })
})

describe('readableTaskName', () => {
  it('shortens a replicated task ID and keeps its slot', () => {
    expect(readableTaskName(`web.2.${TASK_ID}`, hosts, 6)).toBe('web.2.abcdef')
  })

  it('names the host a global task runs on instead of its node ID', () => {
    expect(readableTaskName(`agent.${NODE_ID}.${TASK_ID}`, hosts, 12)).toBe('agent.ch7.abcdefghijkl')
  })

  it('keeps the node ID when the node is unknown', () => {
    expect(readableTaskName(`agent.${NODE_ID}.${TASK_ID}`, () => null, 6)).toBe(`agent.${NODE_ID}.abcdef`)
  })

  it('leaves any other name as it is, without the leading slash', () => {
    expect(readableTaskName('/media-jellyfin-1', hosts, 6)).toBe('media-jellyfin-1')
  })
})

describe('taskLabel', () => {
  it('names a replicated task by its slot', () => {
    expect(taskLabel('web', { slot: 2, taskId: TASK_ID })).toBe('web.2')
  })

  // QA-157: a global or job task has no slot; its ID prefix tells it apart, where "?" did not.
  it('names a task without a slot by its task ID prefix', () => {
    expect(taskLabel('agent', { slot: null, taskId: TASK_ID })).toBe('agent.abcdefghijkl')
  })
})
