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

import { beforeEach, describe, it, expect, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { toValue } from 'vue'
import NodeCard from './NodeCard.vue'
import { makeNode } from '@/test/fixtures'
import { i18n } from '@/i18n'
import { makeTestI18n } from '@/test/i18n'
import { inLocale } from '@/test/inLocale'
import type { Node } from '@/api/nodes'

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: vi.fn() }),
}))

const panelMocks = vi.hoisted(() => ({ openRuntimePanel: vi.fn() }))

vi.mock('@/composables/useRuntimePanel', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/composables/useRuntimePanel')>()),
  openRuntimePanel: panelMocks.openRuntimePanel,
}))

const node = makeNode({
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
})

// The nodes list addresses each card by attribute — the id the keyboard focuses by and the roving
// tabindex — and j/k work on the nodes list only if they land on the card element itself.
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

function mountCard(overrides: Partial<Node>, diskPressure?: 'danger' | 'warn') {
  return mount(NodeCard, {
    props: { node: makeNode({ ...node, ...overrides }), diskPressure },
    global: { stubs: { StatusBadge: true, AgentPill: true }, plugins: [makeTestI18n()] },
  })
}

describe('NodeCard disk row', () => {
  const telemetry = {
    diskUsedPercent: 73.4,
    diskTotalBytes: 120_000_000_000,
    reclaimableBytes: 8_200_000_000,
    collectedAt: '2026-06-03T14:30:00Z',
  }

  it('shows the reading the node reported', () => {
    const wrapper = mountCard({ telemetry })

    expect(wrapper.text()).toContain('73% used')
    expect(wrapper.text()).toContain('8.2 GB')
    expect(wrapper.get('.gauge i').attributes('style')).toContain('width: 73.4%')
  })

  // A node whose agent has never reported one has no reading, which is not a reading of zero.
  it('shows nothing rather than zero when no reading has arrived', () => {
    const wrapper = mountCard({})

    expect(wrapper.find('.gauge i').exists()).toBe(false)
    expect(wrapper.text()).not.toContain('% used')
  })

  // An offline agent's last reading stopped being true when its heartbeat did.
  it('marks an offline agent\'s reading unknown rather than showing it', () => {
    const wrapper = mountCard({ telemetry, agentStatus: 'offline' })

    expect(wrapper.text()).toContain('unknown')
    expect(wrapper.text()).toContain('agent offline · stale')
    expect(wrapper.text()).not.toContain('73% used')
  })

  // Colour never carries the verdict on its own — the tag spells it out.
  it.each([
    ['warn' as const, 'pressure'],
    ['danger' as const, 'critical'],
  ])('names the %s verdict the projection reported', (severity, label) => {
    const wrapper = mountCard({ telemetry }, severity)

    const tag = wrapper.get('.pressure-tag')
    expect(tag.text()).toBe(label)
    expect(tag.classes()).toContain(severity)
  })

  it('drops the verdict when the agent that measured it is gone', () => {
    const wrapper = mountCard({ telemetry, agentStatus: 'offline' }, 'danger')

    expect(wrapper.find('.pressure-tag').exists()).toBe(false)
  })
})

// The counts come from the controller's inventory and are null when it could not read them —
// which the card shows as '—', never as a zero that would claim an empty node.
describe('NodeCard stats', () => {
  function stats(wrapper: ReturnType<typeof mountCard>) {
    return wrapper.findAll('.nstat').map((stat) => stat.text().replace(/\s+/g, ' ').trim())
  }

  it('shows counts and capacity in a 2x2 grid', () => {
    const wrapper = mountCard({ serviceCount: 3, containerCount: 12, cpuCount: 8, memBytes: 32 * 1024 ** 3 })

    expect(stats(wrapper)).toEqual(['3 services', '12 containers', '8 vCPU', '32 GiB RAM'])
  })

  it('shows zero counts as zero', () => {
    const wrapper = mountCard({ serviceCount: 0, containerCount: 0 })

    expect(stats(wrapper).slice(0, 2)).toEqual(['0 services', '0 containers'])
  })

  it('names a single service and container in the singular', () => {
    const wrapper = mountCard({ serviceCount: 1, containerCount: 1 })

    expect(stats(wrapper).slice(0, 2)).toEqual(['1 service', '1 container'])
  })

  it('shows a dash for anything unknown', () => {
    const wrapper = mountCard({ serviceCount: null, containerCount: null, cpuCount: null, memBytes: null })

    expect(stats(wrapper)).toEqual(['— services', '— containers', '— vCPU', '— RAM'])
  })

  // French takes the singular for 0, which must not stand for "unknown".
  it('names an unknown count in the plural in French too', () => {
    const text = inLocale('fr', () => stats(mount(NodeCard, {
      props: { node: makeNode({ ...node, serviceCount: null, containerCount: null }) },
      global: { stubs: { StatusBadge: true, AgentPill: true }, plugins: [i18n] },
    })))

    expect(text.slice(0, 2)).toEqual(['— services', '— conteneurs'])
  })
})

describe('NodeCard runtime panel', () => {
  beforeEach(() => {
    panelMocks.openRuntimePanel.mockClear()
  })

  // The panel offers the agent's own logs only when it knows which agent, and whether it answers —
  // and it asks the latter live, so an agent that goes offline while the panel is open takes the tab.
  it('opens the panel on the node, handing it the agent and a live status', async () => {
    const wrapper = mountCard({ agentId: 'agent-1', agentStatus: 'degraded' })

    await wrapper.get('button[aria-label="Inspect castor"]').trigger('click')

    expect(panelMocks.openRuntimePanel).toHaveBeenCalledOnce()
    const [target, opener] = panelMocks.openRuntimePanel.mock.calls[0]
    expect(target).toMatchObject({
      kind: 'runtime', targetType: 'node', targetId: 'node-1', title: 'castor', tab: 'inspect', agentId: 'agent-1',
    })
    expect(toValue(target.agentStatus)).toBe('degraded')
    expect(opener).toBe(wrapper.get('button[aria-label="Inspect castor"]').element)
  })
})
