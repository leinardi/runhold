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

import { describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import WorkloadCard from './WorkloadCard.vue'
import type { Service } from '@/api/services'
import { makeTestI18n } from '@/test/i18n'

const mocks = vi.hoisted(() => ({
  push: vi.fn(),
  invalidateQueries: vi.fn(),
  isAdmin: { value: false },
}))

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: mocks.isAdmin }),
}))

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: mocks.push }),
}))

vi.mock('@tanstack/vue-query', () => ({
  useQueryClient: () => ({ invalidateQueries: mocks.invalidateQueries }),
}))

vi.mock('@/composables/useToast', () => ({
  useToast: () => ({ error: vi.fn(), success: vi.fn() }),
}))

vi.mock('@/api/client', () => ({
  errorMessage: (_err: unknown, fallback: string) => fallback,
}))

vi.mock('@/api/mutations', () => ({
  restartService: vi.fn(),
  deleteService: vi.fn(),
  refreshDigest: vi.fn(),
}))

vi.mock('@/api/services', () => ({
  serviceKeys: { detail: (id: string) => ['services', 'detail', id], all: ['services'] },
}))

vi.mock('@/api/containers', () => ({
  containerKeys: { all: ['containers'] },
}))

vi.mock('@/api/tasks', () => ({
  taskKeys: { all: ['tasks'] },
}))

vi.mock('@/api/audit', () => ({
  auditKeys: { all: ['audit'] },
}))

vi.mock('reka-ui', () => {
  const passThrough = { template: '<div><slot /></div>' }
  return {
    DropdownMenuRoot: passThrough,
    DropdownMenuTrigger: passThrough,
    DropdownMenuPortal: passThrough,
    DropdownMenuContent: passThrough,
    DropdownMenuItem: passThrough,
    DropdownMenuSeparator: passThrough,
  }
})

const service = {
  serviceId: 'svc-1',
  name: 'api',
  imageRef: 'registry.example/api:latest',
  mode: 'replicated',
  replicasRunning: 1,
  replicasDesired: 1,
} as unknown as Service

const stubs = {
  Button: { template: '<button><slot /></button>' },
  ConfirmDangerDialog: true,
  ConditionBadge: true,
  NodeChip: true,
  RuntimeDrawer: true,
  StatusBadge: true,
  TypeChip: true,
  UpdateBadge: true,
}

function terminalItem(wrapper: ReturnType<typeof mount>) {
  return wrapper.findAll('button.ovf-item').find((b) => b.text().includes('Terminal'))!
}

function restartButton(wrapper: ReturnType<typeof mount>) {
  return wrapper.findAll('button').find((b) => b.attributes('aria-label') === 'Restart')!
}

function removeItem(wrapper: ReturnType<typeof mount>) {
  return wrapper.findAll('button.ovf-item').find((b) => b.text().includes('Remove'))!
}

describe('WorkloadCard terminal action gating', () => {
  it('disables the Terminal menu item for a viewer', () => {
    mocks.isAdmin.value = false

    const wrapper = mount(WorkloadCard, {
      props: { service },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const item = terminalItem(wrapper)
    expect(item.attributes('disabled')).toBeDefined()
    expect(item.text()).toContain('Admin role required')
  })

  it('enables the Terminal menu item for an admin when the agent is online', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { service, stale: false },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const item = terminalItem(wrapper)
    expect(item.attributes('disabled')).toBeUndefined()
  })

  it('disables the Terminal menu item when the agent is offline, regardless of role', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { service, stale: true },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const item = terminalItem(wrapper)
    expect(item.attributes('disabled')).toBeDefined()
    expect(item.text()).toContain('Agent offline')
  })
})

// Restart/remove dispatch to admin-only endpoints (server.go's adminRouter group) — a viewer
// must never see an enabled button whose click would just 403.
describe('WorkloadCard restart/remove admin gating', () => {
  it('disables Restart for a viewer', () => {
    mocks.isAdmin.value = false

    const wrapper = mount(WorkloadCard, {
      props: { service, stale: false },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const btn = restartButton(wrapper)
    expect(btn.attributes('disabled')).toBeDefined()
    expect(btn.element.parentElement?.getAttribute('title')).toBe('Admin role required')
  })

  it('enables Restart for an admin when the agent is online', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { service, stale: false },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const btn = restartButton(wrapper)
    expect(btn.attributes('disabled')).toBeUndefined()
  })

  it('disables the Remove menu item for a viewer', () => {
    mocks.isAdmin.value = false

    const wrapper = mount(WorkloadCard, {
      props: { service, stale: false },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const item = removeItem(wrapper)
    expect(item.attributes('disabled')).toBeDefined()
    expect(item.text()).toContain('Admin role required')
  })

  it('enables the Remove menu item for an admin on an unprotected, online service', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { service, stale: false },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const item = removeItem(wrapper)
    expect(item.attributes('disabled')).toBeUndefined()
  })
})

function refreshDigestButton(wrapper: ReturnType<typeof mount>) {
  return wrapper.findAll('button').find((b) => b.text().includes('Refresh digest'))!
}

function forceRefreshItem(wrapper: ReturnType<typeof mount>) {
  return wrapper.findAll('button.ovf-item').find((b) => b.text().includes('Force refresh'))!
}

const inFlightService = {
  ...service,
  forensics: { updateState: 'updating' },
} as unknown as Service

// Restart, Refresh digest, and Force refresh must all block while an update/rollback is in
// flight, mirroring WorkloadDetailPage.vue's inFlight gate — without it the card lets an operator
// fire an overlapping mutation the detail page would have refused.
describe('WorkloadCard in-flight update gating', () => {
  it('disables Restart while an update is in flight', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { service: inFlightService, stale: false },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const btn = restartButton(wrapper)
    expect(btn.attributes('disabled')).toBeDefined()
    expect(btn.element.parentElement?.getAttribute('title')).toBe(
      'Update in progress — wait for completion',
    )
  })

  it('enables Restart when no update is in flight', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { service, stale: false },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const btn = restartButton(wrapper)
    expect(btn.attributes('disabled')).toBeUndefined()
  })
})

// Refresh digest and Force refresh both dispatch to admin-only endpoints (server.go's
// adminRouter group) — same class of bug as the restart/remove gating above, just missed on
// these two actions.
describe('WorkloadCard refresh-digest admin and in-flight gating', () => {
  it('disables Refresh digest for a viewer', () => {
    mocks.isAdmin.value = false

    const wrapper = mount(WorkloadCard, {
      props: { service: { ...service, updateState: 'update-available' } as unknown as Service, stale: false },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const btn = refreshDigestButton(wrapper)
    expect(btn.attributes('disabled')).toBeDefined()
    expect(btn.element.parentElement?.getAttribute('title')).toBe('Admin role required')
  })

  it('disables Refresh digest while an update is in flight', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: {
        service: { ...inFlightService, updateState: 'update-available' } as unknown as Service,
        stale: false,
      },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const btn = refreshDigestButton(wrapper)
    expect(btn.attributes('disabled')).toBeDefined()
    expect(btn.element.parentElement?.getAttribute('title')).toBe(
      'Update in progress — wait for completion',
    )
  })

  it('enables Refresh digest for an admin with no blockers', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { service: { ...service, updateState: 'update-available' } as unknown as Service, stale: false },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const btn = refreshDigestButton(wrapper)
    expect(btn.attributes('disabled')).toBeUndefined()
  })

  it('disables the Force refresh menu item for a viewer', () => {
    mocks.isAdmin.value = false

    const wrapper = mount(WorkloadCard, {
      props: { service: { ...service, updateState: 'semver-pinned' } as unknown as Service, stale: false },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const item = forceRefreshItem(wrapper)
    expect(item.attributes('disabled')).toBeDefined()
    expect(item.text()).toContain('Admin role required')
  })
})
