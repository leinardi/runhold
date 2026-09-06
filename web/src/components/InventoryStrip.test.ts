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

import { describe, it, expect } from 'vitest'
import { defineComponent, h } from 'vue'
import { mount } from '@vue/test-utils'
import InventoryStrip from './InventoryStrip.vue'
import { makeTestI18n } from '@/test/i18n'

const RouterLinkStub = defineComponent({
  props: { to: { type: [String, Object], required: true } },
  setup(props, { slots }) {
    return () => h('a', { href: props.to as string }, slots.default?.())
  },
})

function mountStrip() {
  return mount(InventoryStrip, {
    props: {
      nodeCount: 4,
      workloadCount: 12,
      runningContainers: 18,
      totalContainers: 20,
      onlineAgents: 3,
      totalAgents: 4,
    },
    global: {
      stubs: { RouterLink: RouterLinkStub },
      plugins: [makeTestI18n()],
    },
  })
}

// Each tile counts a list, so each tile opens it. Agents is the one that does not go where its
// label suggests — agent health is a column on Nodes — so its label has to say so.
describe('InventoryStrip', () => {
  it('links every tile to the list it counts', () => {
    const tiles = mountStrip().findAll('.inv-item')

    expect(tiles.map((tile) => tile.attributes('href'))).toEqual([
      '/nodes',
      '/workloads',
      '/containers',
      '/nodes',
    ])
  })

  it('names the count and the destination in one accessible label', () => {
    const tiles = mountStrip().findAll('.inv-item')

    expect(tiles[0]!.attributes('aria-label')).toBe('Nodes: 4 · View all nodes')
    expect(tiles[2]!.attributes('aria-label')).toBe('Containers: 18 / 20 · View all containers')
    expect(tiles[3]!.attributes('aria-label')).toBe('Agents: 3 / 4 · View agent status on Nodes')
  })
})
