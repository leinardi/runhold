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

import { describe, it, expect, vi, beforeEach } from 'vitest'
import { ref } from 'vue'
import { mount } from '@vue/test-utils'
import AppShell from './AppShell.vue'
import { makeTestI18n } from '@/test/i18n'
import type { Agent } from '@/api/agents'

// Mutable refs controlled per test
const mockOfflineAgents = ref<Agent[]>([])
const mockDegradedAgents = ref<Agent[]>([])

vi.mock('@/composables/useOfflineAgents', () => ({
  useOfflineAgents: () => ({
    offlineAgents: mockOfflineAgents,
    offlineAgentCount: { value: mockOfflineAgents.value.length },
    degradedAgents: mockDegradedAgents,
    degradedAgentCount: { value: mockDegradedAgents.value.length },
    unhealthyAgents: { value: [...mockOfflineAgents.value, ...mockDegradedAgents.value] },
    unhealthyAgentCount: { value: mockOfflineAgents.value.length + mockDegradedAgents.value.length },
  }),
}))
vi.mock('@/composables/useSidebar', () => ({
  useSidebar: () => ({ collapsed: ref(false), mobileOpen: ref(false), closeMobile: vi.fn() }),
}))
vi.mock('@/composables/useKeyboardNav', () => ({ useKeyboardNav: vi.fn() }))
vi.mock('@/composables/useEventStream', () => ({ useEventStream: vi.fn() }))
vi.mock('@/composables/useConnectionState', () => ({
  useConnectionState: () => ({ isUnreachable: ref(false), streamDegraded: ref(false) }),
}))
vi.mock('@/composables/useControllerProbe', () => ({ useControllerProbe: () => undefined }))
vi.mock('@/composables/useTimeFormat', () => ({
  formatRelative: (ts: string) => `${ts}-rel`,
}))
vi.mock('vue-router', () => ({
  RouterLink: { template: '<a><slot/></a>', props: ['to'] },
}))
vi.mock('@lucide/vue', async (importOriginal) => {
  const actual = await importOriginal<typeof import('@lucide/vue')>()
  return {
    ...actual,
    ArrowRight: { template: '<span/>' },
    TriangleAlert: { template: '<span/>' },
  }
})

const stubs = {
  Sidebar: true,
  Topbar: true,
  CommandPalette: true,
  ShortcutOverlay: true,
  ErrorBanner: true,
  ConnectionLostBanner: true,
}

function makeAgent(status: Agent['status'], overrides: Partial<Agent> = {}): Agent {
  return {
    agentId: 'a1',
    hostname: 'node-1',
    displayName: 'node-1',
    status,
    nodeId: 'nid-1',
    lastSeenAt: '2026-01-01T00:00:00Z',
    lastError: null,
    ...overrides,
  } as Agent
}

function mountShell() {
  return mount(AppShell, {
    global: {
      stubs,
      plugins: [makeTestI18n()],
    },
    slots: { default: '<div class="content"/>' },
  })
}

describe('AppShell / agent banner', () => {
  beforeEach(() => {
    mockOfflineAgents.value = []
    mockDegradedAgents.value = []
  })

  it('renders no banner when all agents healthy', () => {
    const wrapper = mountShell()
    expect(wrapper.find('.agent-banner').exists()).toBe(false)
  })

  it('renders offline-single banner with node name', () => {
    mockOfflineAgents.value = [makeAgent('offline', {
      hostname: 'helios',
      displayName: 'helios',
      lastSeenAt: '6m',
    })]
    const wrapper = mountShell()
    const banner = wrapper.find('.agent-banner')
    expect(banner.exists()).toBe(true)
    expect(banner.classes()).toContain('agent-banner--offline')
    expect(banner.text()).toContain('Agent on helios is offline. Some actions are unavailable. Last contact: 6m-rel.')
    expect(banner.find('.agent-banner__faint').attributes('class')).toContain('agent-banner__faint')
  })

  it('does not render a cluster banner for a degraded agent', () => {
    mockDegradedAgents.value = [makeAgent('degraded', { hostname: 'rhea', displayName: 'rhea' })]
    const wrapper = mountShell()
    expect(wrapper.find('.agent-banner').exists()).toBe(false)
  })

  it('renders the offline banner when degraded and offline agents coexist', () => {
    mockOfflineAgents.value = [makeAgent('offline', { agentId: 'off-1', hostname: 'helios', displayName: 'helios' })]
    mockDegradedAgents.value = [makeAgent('degraded', { agentId: 'deg-1', hostname: 'rhea', displayName: 'rhea' })]
    const wrapper = mountShell()
    const banner = wrapper.find('.agent-banner')
    expect(banner.classes()).toContain('agent-banner--offline')
    expect(banner.text()).toContain('helios')
    expect(banner.text()).not.toContain('rhea')
  })
})
