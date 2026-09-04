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
import ContainerCard from './ContainerCard.vue'
import type { Container } from '@/api/containers'
import { makeTestI18n } from '@/test/i18n'

const mocks = vi.hoisted(() => ({
  push: vi.fn(),
  toastError: vi.fn(),
  toastSuccess: vi.fn(),
  invalidateQueries: vi.fn(),
  restartContainer: vi.fn().mockResolvedValue(undefined),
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
  useQuery: () => ({ data: { value: undefined } }),
}))

vi.mock('@/composables/useToast', () => ({
  useToast: () => ({ error: mocks.toastError, success: mocks.toastSuccess }),
}))

vi.mock('@/api/mutations', () => ({
  restartContainer: mocks.restartContainer,
}))

vi.mock('@/api/containers', () => ({
  containerKeys: { detail: (id: string) => ['containers', 'detail', id] },
}))

vi.mock('@/api/audit', () => ({
  auditKeys: { all: ['audit'] },
}))

vi.mock('@/api/client', () => ({
  errorMessage: (_err: unknown, fallback: string) => fallback,
}))

const container = {
  containerId: 'ctr-1',
  name: 'api.1.abcdef123456',
  imageRef: 'registry.example/api:latest',
  nodeId: 'node-1',
  status: 'running',
  startedAt: '2026-01-01T00:00:00Z',
} as Container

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

describe('ContainerCard', () => {
  it('routes swarm containers to workload detail by service id, not display name', async () => {
    mocks.push.mockClear()

    const wrapper = mount(ContainerCard, {
      props: {
        container,
        workload: { id: 'api-display-name', routeId: 'service-123', type: 'swarm' },
      },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    await wrapper.get('[role="button"]').trigger('click')
    expect(mocks.push).toHaveBeenCalledWith('/workloads/service-123')
  })

  it('routes standalone containers to container detail page', async () => {
    mocks.push.mockClear()

    const wrapper = mount(ContainerCard, {
      props: { container },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    await wrapper.get('[role="button"]').trigger('click')
    expect(mocks.push).toHaveBeenCalledWith('/containers/ctr-1')
  })

  it('calls toast.error when restart mutation fails', async () => {
    const { flushPromises } = await import('@vue/test-utils')
    mocks.isAdmin.value = true
    mocks.restartContainer.mockRejectedValueOnce(new Error('network error'))
    mocks.toastError.mockClear()

    // Stub ConfirmDangerDialog to auto-confirm when opened
    const autoConfirmStub = {
      props: ['open'],
      emits: ['confirm', 'cancel'],
      watch: { open(val: boolean) { if (val) (this as unknown as { $emit: (...a: unknown[]) => void }).$emit('confirm') } },
      template: '<div />',
    }

    const wrapper = mount(ContainerCard, {
      props: { container },
      global: {
        stubs: { ...stubs, ConfirmDangerDialog: autoConfirmStub },
        plugins: [makeTestI18n()],
      },
    })

    const restartBtn = wrapper.findAll('button').find(
      (b) => b.attributes('aria-label') === 'Restart' && !b.attributes('disabled'),
    )
    await restartBtn!.trigger('click')
    await flushPromises()

    expect(mocks.toastError).toHaveBeenCalled()
  })
})

describe('ContainerCard terminal action gating', () => {
  function terminalButton(wrapper: ReturnType<typeof mount>) {
    return wrapper.findAll('button').find((b) => b.attributes('aria-label') === 'Terminal')!
  }

  it('disables Terminal for a viewer even on a running container', () => {
    mocks.isAdmin.value = false

    const wrapper = mount(ContainerCard, {
      props: { container },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const btn = terminalButton(wrapper)
    expect(btn.attributes('disabled')).toBeDefined()
    expect(btn.element.parentElement?.getAttribute('title')).toBe('Admin role required for terminal access')
  })

  it('enables Terminal for an admin on a running container', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(ContainerCard, {
      props: { container },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const btn = terminalButton(wrapper)
    expect(btn.attributes('disabled')).toBeUndefined()
  })

  it('disables Terminal for an admin when the container is not running', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(ContainerCard, {
      props: { container: { ...container, status: 'exited' } },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const btn = terminalButton(wrapper)
    expect(btn.attributes('disabled')).toBeDefined()
    expect(btn.element.parentElement?.getAttribute('title')).toBe('Container is not running')
  })
})

// Restart dispatches to an admin-only endpoint (server.go's adminRouter group) — a viewer must
// never see an enabled button whose click would just 403.
describe('ContainerCard restart admin gating', () => {
  function restartButton(wrapper: ReturnType<typeof mount>) {
    return wrapper.findAll('button').find((b) => b.attributes('aria-label') === 'Restart')!
  }

  it('disables Restart for a viewer on a running container', () => {
    mocks.isAdmin.value = false

    const wrapper = mount(ContainerCard, {
      props: { container },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const btn = restartButton(wrapper)
    expect(btn.attributes('disabled')).toBeDefined()
    expect(btn.element.parentElement?.getAttribute('title')).toBe('Admin role required')
  })

  it('enables Restart for an admin on a running container', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(ContainerCard, {
      props: { container },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const btn = restartButton(wrapper)
    expect(btn.attributes('disabled')).toBeUndefined()
  })
})

// Like WorkloadCard, this renders its dialogs as siblings of the card element, so Vue has no single
// root to hand a parent's attributes to. The containers list addresses each card by attribute — the
// id the keyboard focuses by and the roving tabindex — and losing them fails silently.
describe('ContainerCard attribute pass-through', () => {
  it('puts the attributes the list page gives it on the card itself', () => {
    const wrapper = mount(ContainerCard, {
      props: { container },
      attrs: { 'data-shortcut-row': 'ctr-1', tabindex: '-1' },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const card = wrapper.get('article.ccard')
    expect(card.attributes('data-shortcut-row')).toBe('ctr-1')
    expect(card.attributes('tabindex')).toBe('-1')
  })
})
