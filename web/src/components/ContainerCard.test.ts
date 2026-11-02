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
import { flushPromises, type VueWrapper } from '@vue/test-utils'
import { makeContainer } from '@/test/fixtures'
import { mountWithI18n } from '@/test/mount'
import { reasonOf } from '@/test/actions'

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

// The one node this card's tests know by name, as the node inventory would answer.
vi.mock('@/composables/useNodeNames', async () => {
  const { computed } = await import('vue')
  return { useNodeNames: () => ({ nameOf: computed(() => (id: string) => (id === 'k3x9q2m7v5n8b4c6z1w0p5r7t' ? 'ch7' : null)) }) }
})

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
  ContainerActionDialog: true,
  ConditionBadge: true,
  NodeChip: true,
  StatusBadge: true,
  TypeChip: true,
  UpdateBadge: true,
}

describe('ContainerCard', () => {
  // docs/features/ui/containers.md: the card opens Container Detail, whatever owns the container.
  // A Swarm task used to open its service instead, which left a task's own detail unreachable from
  // the list.
  it.each([
    ['swarm', { id: 'api', type: 'swarm' as const }],
    ['compose', { id: 'media/web', type: 'compose' as const }],
    ['standalone', undefined],
  ])('opens container detail for a %s container', async (_owner, workload) => {
    mocks.push.mockClear()

    const wrapper = mountWithI18n(ContainerCard, {
      props: { container, workload },
      stubs,
    })

    const card = wrapper.get('[role="button"]')
    expect(card.attributes('aria-label')).toBe('Open container detail for api.1.abcdef')
    await card.trigger('click')
    expect(mocks.push).toHaveBeenCalledWith('/containers/ctr-1')
  })

  // D-6: the card's badge is the shared reading, so a deliberate stop and a replaced task read
  // neutral rather than failed.
  it.each([
    ['a deliberate stop', { status: 'exited', exitCode: 143, oomKilled: false }, 'stopped'],
    ['a replaced task', { status: 'exited', exitCode: 137, taskState: 'shutdown', taskDesiredState: 'shutdown' }, 'replaced'],
    ['an OOM kill', { status: 'exited', exitCode: 137, oomKilled: true }, 'failed'],
  ])('badges %s', (_label, overrides, want) => {
    const wrapper = mountWithI18n(ContainerCard, {
      props: { container: { ...container, ...overrides } },
      stubs,
    })

    expect(wrapper.findComponent({ name: 'StatusBadge' }).props('status')).toBe(want)
  })

  // A global task's container carries its node ID where a replica carries its slot; the card names
  // the host instead, the one thing that tells two global tasks apart at a glance.
  it('names the host of a global task instead of its node ID', () => {
    const globalTask = makeContainer({ ...container, name: 'agent.k3x9q2m7v5n8b4c6z1w0p5r7t.abcdefghijklmnopqrstuvwxy' })
    const wrapper = mountWithI18n(ContainerCard, { props: { container: globalTask }, stubs })

    expect(wrapper.get('[role="button"]').attributes('aria-label')).toBe('Open container detail for agent.ch7.abcdef')
  })

  // The middle dot is plain text, as every other separator in the console is: hiding this one from
  // assistive technology ran the workload into "Uptime" for a screen reader.
  it('reads the subline separator out', () => {
    const wrapper = mountWithI18n(ContainerCard, {
      props: { container, workload: { id: 'api', type: 'swarm' } },
      stubs,
    })

    const sub = wrapper.get('.ccard-id .sub')
    expect(sub.text()).toMatch(/^api · Uptime/)
    expect(sub.find('[aria-hidden="true"]').exists()).toBe(false)
  })

  // containers.md, Uptime: a container started under a minute ago counts its seconds ("38s").
  it('counts a fresh container\'s uptime in seconds', () => {
    const wrapper = mountWithI18n(ContainerCard, {
      props: { container: { ...container, startedAt: new Date(Date.now() - 38_000).toISOString() }, workload: { id: 'api', type: 'swarm' } },
      stubs,
    })

    expect(wrapper.get('.ccard-id .sub').text()).toMatch(/Uptime 3[89]s$/)
  })

  // QA-118: a stopped container keeps its last StartedAt, which read as a running uptime. Only a live
  // container has one; every other state shows a dash.
  it.each([
    ['failed', { status: 'exited', exitCode: 1 }],
    ['stopped', { status: 'exited', exitCode: 137 }],
    ['complete', { status: 'exited', exitCode: 0 }],
    ['pending', { status: 'created', exitCode: null }],
  ])('shows no uptime for a %s container', (_, facts) => {
    const wrapper = mountWithI18n(ContainerCard, {
      props: { container: { ...container, ...facts, startedAt: new Date(Date.now() - 38_000).toISOString() }, workload: { id: 'api', type: 'swarm' } },
      stubs,
    })

    expect(wrapper.get('.ccard-id .sub').text()).toMatch(/Uptime —$/)
  })

  it.each(['paused', 'restarting'])('shows the uptime of a %s container', (status) => {
    const wrapper = mountWithI18n(ContainerCard, {
      props: { container: { ...container, status, startedAt: new Date(Date.now() - 38_000).toISOString() }, workload: { id: 'api', type: 'swarm' } },
      stubs,
    })

    expect(wrapper.get('.ccard-id .sub').text()).toMatch(/Uptime 3[89]s$/)
  })

  it('opens container detail on Enter', async () => {
    mocks.push.mockClear()

    const wrapper = mountWithI18n(ContainerCard, {
      props: { container, workload: { id: 'api', type: 'swarm' } },
      stubs,
    })

    await wrapper.get('[role="button"]').trigger('keydown', { key: 'Enter' })
    expect(mocks.push).toHaveBeenCalledWith('/containers/ctr-1')
  })

  it('calls toast.error when restart mutation fails', async () => {
    const { flushPromises } = await import('@vue/test-utils')
    mocks.isAdmin.value = true
    mocks.restartContainer.mockRejectedValueOnce(new Error('network error'))
    mocks.error.mockClear()

    // Stub the dialog to auto-confirm when opened
    const autoConfirmStub = {
      props: ['open'],
      emits: ['confirm', 'cancel'],
      watch: { open(val: boolean) { if (val) (this as unknown as { $emit: (...a: unknown[]) => void }).$emit('confirm') } },
      template: '<div />',
    }

    const wrapper = mountWithI18n(ContainerCard, {
      props: { container },
      stubs: { ...stubs, ContainerActionDialog: autoConfirmStub },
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
    expect(btn.attributes('aria-disabled')).toBeDefined()
    expect(reasonOf(wrapper, btn)).toBe('Admin role required for terminal access')
  })

  it('enables Terminal for an admin on a running container', () => {
    mocks.isAdmin.value = true

    const wrapper = mountWithI18n(ContainerCard, {
      props: { container },
      stubs,
    })

    const btn = terminalButton(wrapper)
    expect(btn.attributes('aria-disabled')).toBeUndefined()
  })

  it('disables Terminal for an admin when the container is not running', () => {
    mocks.isAdmin.value = true

    const wrapper = mountWithI18n(ContainerCard, {
      props: { container: { ...container, status: 'exited' } },
      stubs,
    })

    const btn = terminalButton(wrapper)
    expect(btn.attributes('aria-disabled')).toBeDefined()
    expect(reasonOf(wrapper, btn)).toBe('Container is not running')
  })
})

// The card's restart confirmation once listed a stop's consequence ("Container stopped"), so an
// operator confirming a restart was told the container would stay down.
describe('ContainerCard restart confirmation copy', () => {
  it('describes a restart, not a stop', async () => {
    mocks.isAdmin.value = true
    const wrapper = mountWithI18n(ContainerCard, {
      props: { container },
      stubs: { ...stubs, ContainerActionDialog: false },
      attach: true,
    })

    const restartBtn = wrapper.findAll('button').find((b) => b.attributes('aria-label') === 'Restart')
    await restartBtn!.trigger('click')
    await flushPromises()

    const text = document.querySelector('.modal')?.textContent ?? ''
    expect(text).toContain('Restart api.1.abcdef123456?')
    expect(text).toContain('This restarts the container directly.')
    expect(text).not.toContain('Stop')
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
    expect(btn.attributes('aria-disabled')).toBeDefined()
    expect(reasonOf(wrapper, btn)).toBe('Admin role required')
  })

  it('enables Restart for an admin on a running container', () => {
    mocks.isAdmin.value = true

    const wrapper = mountWithI18n(ContainerCard, {
      props: { container },
      stubs,
    })

    const btn = restartButton(wrapper)
    expect(btn.attributes('aria-disabled')).toBeUndefined()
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
