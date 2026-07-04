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
  useConnectionState: () => ({ isConnected: ref(true) }),
}))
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
    mockOfflineAgents.value = [makeAgent('offline', { hostname: 'node-offline', displayName: 'node-offline' })]
    const wrapper = mountShell()
    const banner = wrapper.find('.agent-banner')
    expect(banner.exists()).toBe(true)
    expect(banner.classes()).toContain('agent-banner--offline')
    expect(banner.text()).toContain('node-offline')
  })

  it('renders degraded-single banner with node name', () => {
    mockDegradedAgents.value = [makeAgent('degraded', { hostname: 'node-deg', displayName: 'node-deg' })]
    const wrapper = mountShell()
    const banner = wrapper.find('.agent-banner')
    expect(banner.exists()).toBe(true)
    expect(banner.classes()).toContain('agent-banner--degraded')
    expect(banner.text()).toContain('node-deg')
  })

  it('renders degraded-single banner without lastError when lastError is null', () => {
    mockDegradedAgents.value = [makeAgent('degraded', { lastError: null })]
    const wrapper = mountShell()
    expect(wrapper.find('.agent-banner__last-error').exists()).toBe(false)
  })

  it('renders degraded-single banner with lastError when present', () => {
    mockDegradedAgents.value = [makeAgent('degraded', { lastError: 'connection refused' })]
    const wrapper = mountShell()
    const lastErr = wrapper.find('.agent-banner__last-error')
    expect(lastErr.exists()).toBe(true)
    expect(lastErr.text()).toContain('connection refused')
  })

  it('renders multi-degraded banner when more than one degraded agent', () => {
    mockDegradedAgents.value = [
      makeAgent('degraded', { agentId: 'a1' }),
      makeAgent('degraded', { agentId: 'a2' }),
    ]
    const wrapper = mountShell()
    const banner = wrapper.find('.agent-banner')
    expect(banner.classes()).toContain('agent-banner--degraded')
    // Multi banner shows count, not lastError
    expect(wrapper.find('.agent-banner__last-error').exists()).toBe(false)
  })

  it('degraded banner takes priority over offline when both present', () => {
    mockOfflineAgents.value = [makeAgent('offline', { agentId: 'off-1', hostname: 'offline-node', displayName: 'offline-node' })]
    mockDegradedAgents.value = [makeAgent('degraded', { agentId: 'deg-1', hostname: 'degraded-node', displayName: 'degraded-node' })]
    const wrapper = mountShell()
    const banner = wrapper.find('.agent-banner')
    expect(banner.classes()).toContain('agent-banner--degraded')
    expect(banner.text()).not.toContain('offline-node')
  })
})
