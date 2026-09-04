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

import { describe, it, expect, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import NodeCard from './NodeCard.vue'
import { makeTestI18n } from '@/test/i18n'
import type { Node } from '@/api/nodes'

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: vi.fn() }),
}))

const node = {
  nodeId: 'node-1',
  hostname: 'castor',
  role: 'manager',
  availability: 'active',
  status: 'ready',
  agentStatus: 'online',
  engineVersion: '27.0.0',
  os: 'linux',
  arch: 'amd64',
  addr: '10.0.0.1',
  cpuCount: 8,
  memBytes: 16_000_000_000,
} as unknown as Node

// The nodes list addresses each card by attribute — the id the keyboard focuses by and the roving
// tabindex. This card renders its runtime drawer as a sibling of the card element, so Vue has no
// single root to hand those to and drops them: the explicit binding is what makes j/k work on the
// nodes list at all.
describe('NodeCard attribute pass-through', () => {
  it('puts the attributes the list page gives it on the card itself', () => {
    const wrapper = mount(NodeCard, {
      props: { node },
      attrs: { 'data-shortcut-row': 'node-1', tabindex: '-1' },
      global: { stubs: { StatusBadge: true, AgentPill: true }, plugins: [makeTestI18n()] },
    })

    const card = wrapper.get('article.ncard')
    expect(card.attributes('data-shortcut-row')).toBe('node-1')
    expect(card.attributes('tabindex')).toBe('-1')
  })
})
