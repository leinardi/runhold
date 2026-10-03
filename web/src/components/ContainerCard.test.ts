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
import ContainerCard from './ContainerCard.vue'
import type { VueWrapper } from '@vue/test-utils'
import { makeContainer } from '@/test/fixtures'
import { mountWithI18n } from '@/test/mount'

const mocks = await vi.hoisted(async () => {
  const { toastSpies } = await import('@/test/mocks')
  return {
    push: vi.fn(),
    ...toastSpies(),
    invalidateQueries: vi.fn(),
    restartContainer: vi.fn().mockResolvedValue(undefined),
    isAdmin: { value: false },
    openRuntimePanel: vi.fn(),
  }
})

vi.mock('@/composables/useRuntimePanel', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/composables/useRuntimePanel')>()),
  openRuntimePanel: mocks.openRuntimePanel,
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
  useToast: () => ({ error: mocks.error, success: mocks.success }),
}))

vi.mock('@/api/mutations', () => ({
  restartContainer: mocks.restartContainer,
}))

vi.mock('@/api/client', () => ({
  errorMessage: (_err: unknown, fallback: string) => fallback,
}))

const container = makeContainer({
  containerId: 'ctr-1',
  name: 'api.1.abcdef123456',
  imageRef: 'registry.example/api:latest',
  nodeId: 'node-1',
  status: 'running',
  startedAt: '2026-01-01T00:00:00Z',
})

const stubs = {
  Button: { template: '<button><slot /></button>' },
  ConfirmDangerDialog: true,
  ConditionBadge: true,
  NodeChip: true,
  StatusBadge: true,
  TypeChip: true,
  UpdateBadge: true,
}

describe('ContainerCard', () => {
  it('routes swarm containers to workload detail by service id, not display name', async () => {
    mocks.push.mockClear()

    const wrapper = mountWithI18n(ContainerCard, {
      props: {
        container,
        workload: { id: 'api-display-name', routeId: 'service-123', type: 'swarm' },
      },
      stubs,
    })

    await wrapper.get('[role="button"]').trigger('click')
    expect(mocks.push).toHaveBeenCalledWith('/workloads/service-123')
  })

  it('routes standalone containers to container detail page', async () => {
    mocks.push.mockClear()

    const wrapper = mountWithI18n(ContainerCard, {
      props: { container },
      stubs,
    })

    await wrapper.get('[role="button"]').trigger('click')
    expect(mocks.push).toHaveBeenCalledWith('/containers/ctr-1')
  })

  it('calls toast.error when restart mutation fails', async () => {
    const { flushPromises } = await import('@vue/test-utils')
    mocks.isAdmin.value = true
    mocks.restartContainer.mockRejectedValueOnce(new Error('network error'))
    mocks.error.mockClear()

    // Stub ConfirmDangerDialog to auto-confirm when opened
    const autoConfirmStub = {
      props: ['open'],
      emits: ['confirm', 'cancel'],
      watch: { open(val: boolean) { if (val) (this as unknown as { $emit: (...a: unknown[]) => void }).$emit('confirm') } },
      template: '<div />',
    }

    const wrapper = mountWithI18n(ContainerCard, {
      props: { container },
      stubs: { ...stubs, ConfirmDangerDialog: autoConfirmStub },
    })

    const restartBtn = wrapper.findAll('button').find(
      (b) => b.attributes('aria-label') === 'Restart' && !b.attributes('disabled'),
    )
    await restartBtn!.trigger('click')
    await flushPromises()

    expect(mocks.error).toHaveBeenCalled()
  })
})

// Logs, Terminal and Inspect all open the one runtime panel on this container, on their own tab.
describe('ContainerCard runtime panel', () => {
  it.each([
    ['Logs', 'logs'],
    ['Inspect', 'inspect'],
  ])('opens the panel from %s on its own tab', async (label, tab) => {
    mocks.openRuntimePanel.mockClear()
    mocks.push.mockClear()
    const wrapper = mountWithI18n(ContainerCard, { props: { container }, stubs })

    const button = wrapper.findAll('button').find((b) => b.attributes('aria-label') === label)!
    await button.trigger('click')

    expect(mocks.openRuntimePanel).toHaveBeenCalledOnce()
    expect(mocks.openRuntimePanel).toHaveBeenCalledWith({
      kind: 'runtime',
      targetType: 'container',
      targetId: 'ctr-1',
      title: 'api.1.abcdef123456',
      subtitle: 'registry.example/api:latest',
      tab,
    }, button.element)
    // Opening the panel is not a click on the card: it must not also navigate away.
    expect(mocks.push).not.toHaveBeenCalled()
  })
})

describe('ContainerCard terminal action gating', () => {
  function terminalButton(wrapper: VueWrapper) {
    return wrapper.findAll('button').find((b) => b.attributes('aria-label') === 'Terminal')!
  }

  it('disables Terminal for a viewer even on a running container', () => {
    mocks.isAdmin.value = false

    const wrapper = mountWithI18n(ContainerCard, {
      props: { container },
      stubs,
    })

    const btn = terminalButton(wrapper)
    expect(btn.attributes('disabled')).toBeDefined()
    expect(btn.element.parentElement?.getAttribute('title')).toBe('Admin role required for terminal access')
  })

  it('enables Terminal for an admin on a running container', () => {
    mocks.isAdmin.value = true

    const wrapper = mountWithI18n(ContainerCard, {
      props: { container },
      stubs,
    })

    const btn = terminalButton(wrapper)
    expect(btn.attributes('disabled')).toBeUndefined()
  })

  it('disables Terminal for an admin when the container is not running', () => {
    mocks.isAdmin.value = true

    const wrapper = mountWithI18n(ContainerCard, {
      props: { container: { ...container, status: 'exited' } },
      stubs,
    })

    const btn = terminalButton(wrapper)
    expect(btn.attributes('disabled')).toBeDefined()
    expect(btn.element.parentElement?.getAttribute('title')).toBe('Container is not running')
  })
})

// The card's restart confirmation once listed a stop's consequence ("Container stopped"), so an
// operator confirming a restart was told the container would stay down.
describe('ContainerCard restart confirmation copy', () => {
  it('describes a restart, not a stop', async () => {
    mocks.isAdmin.value = true
    const dialogStub = {
      name: 'ConfirmDangerDialog',
      props: ['open', 'whatWillHappen'],
      template: '<div />',
    }
    const wrapper = mountWithI18n(ContainerCard, {
      props: { container },
      stubs: { ...stubs, ConfirmDangerDialog: dialogStub },
    })

    const restartBtn = wrapper.findAll('button').find((b) => b.attributes('aria-label') === 'Restart')
    await restartBtn!.trigger('click')

    const dialog = wrapper.findComponent(dialogStub)
    expect(dialog.props('open')).toBe(true)
    const texts = (dialog.props('whatWillHappen') as Array<{ text: string }>).map((w) => w.text)
    expect(texts).toContain('Container process is stopped and started again')
    expect(texts).not.toContain('Container stopped (process receives SIGTERM/SIGKILL)')
  })
})

// Restart dispatches to an admin-only endpoint (server.go's adminRouter group) — a viewer must
// never see an enabled button whose click would just 403.
describe('ContainerCard restart admin gating', () => {
  function restartButton(wrapper: VueWrapper) {
    return wrapper.findAll('button').find((b) => b.attributes('aria-label') === 'Restart')!
  }

  it('disables Restart for a viewer on a running container', () => {
    mocks.isAdmin.value = false

    const wrapper = mountWithI18n(ContainerCard, {
      props: { container },
      stubs,
    })

    const btn = restartButton(wrapper)
    expect(btn.attributes('disabled')).toBeDefined()
    expect(btn.element.parentElement?.getAttribute('title')).toBe('Admin role required')
  })

  it('enables Restart for an admin on a running container', () => {
    mocks.isAdmin.value = true

    const wrapper = mountWithI18n(ContainerCard, {
      props: { container },
      stubs,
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
    const wrapper = mountWithI18n(ContainerCard, {
      props: { container },
      attrs: { 'data-shortcut-row': 'ctr-1', tabindex: '-1' },
      stubs,
    })

    const card = wrapper.get('article.ccard')
    expect(card.attributes('data-shortcut-row')).toBe('ctr-1')
    expect(card.attributes('tabindex')).toBe('-1')
  })
})
