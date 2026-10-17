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
import { matchCommands, type Matchable } from './commandMatch'

// Shaped as the registry builds them: a translated label, an optional hint, and keywords carrying
// the verb and the target for an action, or the words a view is asked for by.
const candidates: (Matchable & { id: string })[] = [
  { id: 'goto-workloads', label: 'Go to Workloads' },
  { id: 'workload-traefik', label: 'traefik', hint: 'traefik:v3.1 · running' },
  { id: 'logs-traefik', label: 'Logs — traefik', keywords: ['logs', 'traefik'] },
  { id: 'restart-traefik', label: 'Restart traefik', keywords: ['restart', 'traefik'] },
  { id: 'logs-bash', label: 'Logs — rhlab_bash', keywords: ['logs', 'rhlab_bash'] },
  { id: 'terminal-bash', label: 'Terminal — rhlab_bash', keywords: ['terminal', 'rhlab_bash'] },
  {
    id: 'view-attention',
    label: 'Show workloads that need attention',
    keywords: ['failed failing services workloads unhealthy rolling back'],
  },
]

function ids(query: string, limit = 9): string[] {
  return matchCommands(candidates, query, limit).map((candidate) => candidate.id)
}

describe('matchCommands', () => {
  // The spec's own examples, and the orders an operator types them in (QA-17).
  it.each([
    ['traefik logs', ['logs-traefik']],
    ['logs traefik', ['logs-traefik']],
    ['logs rhlab_bash', ['logs-bash']],
    ['rhlab_bash logs', ['logs-bash']],
    ['terminal rhlab_bash', ['terminal-bash']],
    ['show failed services', ['view-attention']],
  ])('finds %s', (query, want) => {
    expect(ids(query)).toEqual(want)
  })

  it('matches every word or nothing', () => {
    expect(ids('traefik terminal')).toEqual([])
  })

  it('reads the hint too', () => {
    expect(ids('v3.1')).toEqual(['workload-traefik'])
  })

  it('ignores case and extra whitespace', () => {
    expect(ids('  TRAEFIK   Logs ')).toEqual(['logs-traefik'])
  })

  // The label an operator typed outright comes first, then a label that begins with what they
  // typed, then the rest in the order the registry listed them.
  it('ranks an exact label, then a label prefix, ahead of the rest', () => {
    expect(ids('traefik')).toEqual(['workload-traefik', 'logs-traefik', 'restart-traefik'])
    expect(ids('restart')).toEqual(['restart-traefik'])
    expect(ids('logs')).toEqual(['logs-traefik', 'logs-bash'])
    expect(ids('rhlab')).toEqual(['logs-bash', 'terminal-bash'])
  })

  it('returns everything, in order, for an empty query, up to the limit', () => {
    expect(ids('', 3)).toEqual(['goto-workloads', 'workload-traefik', 'logs-traefik'])
  })

  it('keeps the best matches when there are more than the limit', () => {
    // "Go to Workloads" is listed first and contains a t, but traefik's label starts with one.
    expect(ids('t', 1)).toEqual(['workload-traefik'])
  })
})
