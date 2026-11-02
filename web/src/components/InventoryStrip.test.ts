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

import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { afterEach, describe, it, expect, vi } from 'vitest'
import InventoryStrip from './InventoryStrip.vue'
import { mountWithI18n } from '@/test/mount'
import { routerLinkStub } from '@/test/stubs'

const session = vi.hoisted(() => ({ isAdmin: true }))

vi.mock('@/composables/useSession', async () => {
  const { computed } = await import('vue')
  return { useSession: () => ({ isAdmin: computed(() => session.isAdmin) }) }
})

function mountStrip() {
  return mountWithI18n(InventoryStrip, {
    props: {
      nodeCount: 4,
      workloadCount: 12,
      runningContainers: 18,
      totalContainers: 20,
      onlineAgents: 3,
      totalAgents: 4,
    },
    stubs: { RouterLink: routerLinkStub },
  })
}

// Each tile counts a list, so each tile opens it. Agents have no page of their own, so that tile opens
// Settings > Agents, the one list with a row for every agent it counts.
describe('InventoryStrip', () => {
  afterEach(() => {
    session.isAdmin = true
  })

  it('links every tile to the list it counts', () => {
    const tiles = mountStrip().findAll('.inv-item')

    expect(tiles.map((tile) => tile.attributes('href'))).toEqual([
      '/nodes',
      '/workloads',
      '/containers',
      '/settings?section=agents',
    ])
  })

  it('names the count and the destination in one accessible label', () => {
    const tiles = mountStrip().findAll('.inv-item')

    expect(tiles[0]!.attributes('aria-label')).toBe('Nodes: 4 · View all nodes')
    expect(tiles[2]!.attributes('aria-label')).toBe('Containers: 18 / 20 · View all containers')
    expect(tiles[3]!.attributes('aria-label')).toBe('Agents: 3 / 4 · View all agents')
  })

  // QA-116: an aria-label on a role-less div names nothing a screen reader announces; as a group
  // the strip's label is read when focus enters it.
  it('is a labelled group', () => {
    const strip = mountStrip().get('.inv-strip')

    expect(strip.attributes('role')).toBe('group')
    expect(strip.attributes('aria-label')).toBeTruthy()
  })

  // QA-110: the tiles follow the density setting, as theming-and-i18n.md asks of every card grid.
  it('pads its tiles and spaces itself by the density tokens', () => {
    const source = readFileSync(resolve(process.cwd(), 'src/components/InventoryStrip.vue'), 'utf8')

    expect(source).toMatch(/\.inv-strip \{[^}]*margin-bottom: var\(--density-section-gap\);/)
    expect(source).toMatch(/\.inv-item \{[^}]*padding: var\(--density-cell-padding-y\) /)
  })

  // Settings > Agents is admin-only (security.md): a viewer's Agents tile opens Nodes instead, where
  // each bound agent's state is shown on its node.
  it('sends a viewer to Nodes from the Agents tile', () => {
    session.isAdmin = false

    const tiles = mountStrip().findAll('.inv-item')

    expect(tiles[3]!.attributes('href')).toBe('/nodes')
    expect(tiles[3]!.attributes('aria-label')).toBe('Agents: 3 / 4 · View agents by node')
  })
})
