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
import { composeWorkloadId, standaloneWorkloadId, swarmWorkloadId } from './workloadId'

describe('workload ids', () => {
  // The same literal internal/workloadid asserts on. These are two implementations of one wire
  // format, and a drift means a link the UI mints stops resolving on the server — with nothing else
  // to catch it, since neither side ever sees the other's output in a unit test.
  it('produces the exact encoding the server decodes', () => {
    expect(composeWorkloadId('agent-1', 'media', 'web'))
      .toBe('cmp_eyJ2IjoxLCJhZ2VudElkIjoiYWdlbnQtMSIsInByb2plY3QiOiJtZWRpYSIsInNlcnZpY2UiOiJ3ZWIifQ')
  })

  // The characters the two implementations disagree about unless the server is told not to escape
  // them: Go's json.Marshal writes &, < and > as \u0026 and friends. Project names are arbitrary
  // strings, so this is a name someone will have — and the mismatch would silently 404 the link.
  it('does not escape &, < or >, matching the server', () => {
    expect(composeWorkloadId('agent-1', 'black&white', 'web<1>'))
      .toBe('cmp_eyJ2IjoxLCJhZ2VudElkIjoiYWdlbnQtMSIsInByb2plY3QiOiJibGFjayZ3aGl0ZSIsInNlcnZpY2UiOiJ3ZWI8MT4ifQ')
  })

  it('encodes a standalone container with its node', () => {
    const id = standaloneWorkloadId('agent-1', 'ctr-abc')

    expect(id.startsWith('ctr_')).toBe(true)
    expect(JSON.parse(atob(id.slice(4).replace(/-/g, '+').replace(/_/g, '/')))).toEqual({
      v: 1,
      agentId: 'agent-1',
      containerId: 'ctr-abc',
    })
  })

  // Every deep link shipped before v0.6 points at a bare service ID; re-encoding those would break
  // all of them, which is why only the two derived kinds carry a prefix.
  it('leaves a Swarm service id alone', () => {
    expect(swarmWorkloadId('abc123def456')).toBe('abc123def456')
  })

  // An id containing a path separator is an id no route can address — the defect the encoding
  // exists to prevent, and project and service names can legitimately contain awkward characters.
  it('survives a URL path segment', () => {
    const ids = [
      composeWorkloadId('agent-1', 'media/with-slash', 'web?weird'),
      standaloneWorkloadId('agent-1', 'ctr/with-slash'),
    ]

    for (const id of ids) {
      expect(id).not.toMatch(/[/?#%]/)
    }
  })

  // btoa throws on non-Latin-1 input, so the encoder goes through UTF-8 first: a project named in
  // any language has to produce an id, not an exception in the middle of rendering a list.
  it('encodes non-ASCII names', () => {
    const id = composeWorkloadId('agent-1', 'médiathèque', 'wéb')

    expect(id.startsWith('cmp_')).toBe(true)

    const decoded = new TextDecoder().decode(
      Uint8Array.from(atob(id.slice(4).replace(/-/g, '+').replace(/_/g, '/')), (c) => c.charCodeAt(0)),
    )

    expect(JSON.parse(decoded)).toMatchObject({ project: 'médiathèque', service: 'wéb' })
  })
})
