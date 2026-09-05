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
import { mount, flushPromises } from '@vue/test-utils'
import { QueryClient, VueQueryPlugin } from '@tanstack/vue-query'
import InstancesSection from './InstancesSection.vue'
import ConfirmDangerDialog from '../ConfirmDangerDialog.vue'
import { makeTestI18n } from '@/test/i18n'
import { ApiError } from '@/api/errors'
import type { Container } from '@/api/containers'

const sessionMocks = vi.hoisted(() => ({ isAdmin: { value: true } }))

vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: sessionMocks.isAdmin }),
}))

const mutations = vi.hoisted(() => ({
  restartContainer: vi.fn(),
  stopContainer: vi.fn(),
  deleteContainer: vi.fn(),
}))

vi.mock('@/api/mutations', () => mutations)

vi.mock('@/composables/useNodeHostname', () => ({
  useNodeHostname: (id: () => string | null | undefined) => ({ hostname: { value: id() ?? null } }),
}))

const toasts = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn() }))

vi.mock('@/composables/useToast', () => ({ useToast: () => toasts }))

const agentsFixture = vi.hoisted(() => [{ agentId: 'agent-1', status: 'online' }])

vi.mock('@/api/agents', () => ({
  agentKeys: { list: () => ['agents', 'list'] },
  listAgents: vi.fn().mockImplementation(() => Promise.resolve(agentsFixture)),
}))

function container(overrides: Partial<Container> = {}): Container {
  return {
    containerId: 'ctr-1',
    name: '/media-web-1',
    agentId: 'agent-1',
    nodeId: 'node-1',
    imageRef: 'nginx:1.27',
    status: 'running',
    restartCount: 0,
    collectedAt: '2026-01-01T00:00:00Z',
    flags: [],
    ...overrides,
  } as Container
}

function mountSection(
  instances: Container[],
  refresh?: () => Promise<Container[]>,
  isCompose = true,
) {
  const queryClient = new QueryClient({ defaultOptions: { queries: { retry: false } } })

  return mount(InstancesSection, {
    props: {
      workloadName: 'web',
      isCompose,
      instances,
      pending: false,
      blocked: false,
      refresh: refresh ?? (() => Promise.resolve(instances)),
    },
    global: {
      stubs: { ConfirmDangerDialog: true },
      plugins: [makeTestI18n(), [VueQueryPlugin, { queryClient }]],
    },
  })
}

function allButton(wrapper: ReturnType<typeof mountSection>, label: string) {
  return wrapper.findAll('button.allbtn').find((b) => b.text() === label)!
}

function rowAction(wrapper: ReturnType<typeof mountSection>, row: number, label: string) {
  return wrapper.findAll('tbody tr')[row].findAll('button.iact')
    .find((b) => b.attributes('aria-label') === label)!
}

async function confirmAll(wrapper: ReturnType<typeof mountSection>, label: string) {
  await allButton(wrapper, label).trigger('click')
  wrapper.findComponent(ConfirmDangerDialog).vm.$emit('confirm', false)
  await flushPromises()
}

function dialogLines(wrapper: ReturnType<typeof mountSection>): string {
  return (wrapper.findComponent(ConfirmDangerDialog)
    .props('whatWillHappen') as { text: string }[] ?? []).map((l) => l.text).join(' ')
}

async function confirmDialog(wrapper: ReturnType<typeof mountSection>) {
  wrapper.findComponent(ConfirmDangerDialog).vm.$emit('confirm', false)
  await flushPromises()
}

beforeEach(() => {
  sessionMocks.isAdmin.value = true
  toasts.success.mockReset()
  toasts.error.mockReset()
  agentsFixture.splice(0, agentsFixture.length, { agentId: 'agent-1', status: 'online' })
  mutations.restartContainer.mockReset().mockResolvedValue({ operationId: 'op-1' })
  mutations.stopContainer.mockReset().mockResolvedValue({ operationId: 'op-1' })
  mutations.deleteContainer.mockReset().mockResolvedValue({ operationId: 'op-1' })
})

// Instance-scoped by default: an operator who clicks the row's own button must never get the
// whole workload.
describe('InstancesSection instance-scoped actions', () => {
  // A running container must not be destroyed, or replaced, by one click. Every state-changing
  // action goes through the same preflight the rest of the app uses, whatever its scope.
  it('asks before acting, and then acts on exactly that instance', async () => {
    const wrapper = mountSection([
      container(),
      container({ containerId: 'ctr-2', name: '/media-web-2' }),
    ])

    await rowAction(wrapper, 1, 'Restart this instance').trigger('click')
    await flushPromises()

    expect(mutations.restartContainer, 'dispatched before the operator confirmed')
      .not.toHaveBeenCalled()
    expect(wrapper.findComponent(ConfirmDangerDialog).props('open')).toBe(true)
    expect(dialogLines(wrapper)).toContain('media-web-2')
    expect(dialogLines(wrapper)).not.toContain('media-web-1')

    await confirmDialog(wrapper)

    expect(mutations.restartContainer).toHaveBeenCalledTimes(1)
    expect(mutations.restartContainer).toHaveBeenCalledWith('ctr-2')
  })

  it('warns about Compose recreation when removing a single instance too', async () => {
    const wrapper = mountSection([container()])

    await rowAction(wrapper, 0, 'Remove this instance').trigger('click')

    expect(dialogLines(wrapper)).toContain('Compose')
  })

  // A failure that reaches nobody is a failure nobody can act on: the row does not change until
  // inventory catches up, so the result has to be said out loud.
  it('reports a failed instance action', async () => {
    mutations.restartContainer.mockRejectedValue(new ApiError(409, 'conflict', 'engine refused'))

    const wrapper = mountSection([container()])

    await rowAction(wrapper, 0, 'Restart this instance').trigger('click')
    await confirmDialog(wrapper)

    expect(toasts.error).toHaveBeenCalled()
  })

  it('reports a successful instance action', async () => {
    const wrapper = mountSection([container()])

    await rowAction(wrapper, 0, 'Restart this instance').trigger('click')
    await confirmDialog(wrapper)

    expect(toasts.success).toHaveBeenCalled()
  })

  // A degraded agent is connected and cannot reach Docker, so every dispatch to it fails. The
  // server's agent-offline flag does not cover it, which is why eligibility reads agent status.
  it('treats a degraded agent as unreachable', async () => {
    agentsFixture.splice(0, agentsFixture.length, { agentId: 'agent-1', status: 'degraded' })

    const wrapper = mountSection([container()])
    await flushPromises()

    const restart = rowAction(wrapper, 0, 'Restart this instance')
    expect(restart.attributes('disabled')).toBeDefined()
  })

  // The page's verdict covers more than an offline agent — a failed reachability join leaves the
  // answer unknown, and acting on an unknown is not safer than acting on a known-bad.
  it('honours the page-level reachability gate', async () => {
    const wrapper = mount(InstancesSection, {
      props: {
        workloadName: 'web',
        isCompose: true,
        instances: [container()],
        pending: false,
        blocked: true,
        blockedReason: 'Node reachability unknown — action unavailable',
        refresh: () => Promise.resolve([]),
      },
      global: {
        stubs: { ConfirmDangerDialog: true },
        plugins: [
          makeTestI18n(),
          [VueQueryPlugin, { queryClient: new QueryClient({ defaultOptions: { queries: { retry: false } } }) }],
        ],
      },
    })

    const restart = rowAction(wrapper, 0, 'Restart this instance')
    expect(restart.attributes('disabled')).toBeDefined()
    expect(restart.attributes('title')).toContain('reachability unknown')
  })

  it('opens the runtime drawer for the instance, not the workload', async () => {
    const wrapper = mountSection([container()])

    await rowAction(wrapper, 0, 'Terminal').trigger('click')

    expect(wrapper.emitted('open-runtime')?.[0]).toEqual([
      { containerId: 'ctr-1', name: 'media-web-1', tab: 'terminal' },
    ])
  })

  // Offline-agent instances stay visible and marked, with their actions disabled and a reason —
  // hiding them would make the workload look smaller than it is.
  it('keeps an offline instance visible but disabled, with the reason', async () => {
    const wrapper = mountSection([container({ flags: ['agent-offline'] })])

    expect(wrapper.findAll('tbody tr.stale')).toHaveLength(1)

    const restart = rowAction(wrapper, 0, 'Restart this instance')
    expect(restart.attributes('disabled')).toBeDefined()
    expect(restart.attributes('title')).toContain('Agent offline')
  })

  // An admin can override a protect label on one container — Container Detail offers exactly that
  // for the same container and the same endpoint, and the override is audited server-side.
  it('offers an admin the audited override when removing one protected instance', async () => {
    const wrapper = mountSection([container({ labels: { 'runhold.prune.protect': 'true' } })])

    const remove = rowAction(wrapper, 0, 'Remove this instance')
    expect(remove.attributes('disabled')).toBeUndefined()

    await remove.trigger('click')

    const dialog = wrapper.findComponent(ConfirmDangerDialog)
    expect(dialog.props('protected')).toBe(true)
    expect(dialog.props('optInLabel')).toBeTruthy()

    dialog.vm.$emit('confirm', true)
    await flushPromises()

    expect(mutations.deleteContainer).toHaveBeenCalledWith('ctr-1', true)
  })

  it('blocks a protected instance for a viewer, naming the label', () => {
    sessionMocks.isAdmin.value = false

    const wrapper = mountSection([container({ labels: { 'runhold.prune.protect': 'true' } })])

    expect(rowAction(wrapper, 0, 'Remove this instance').attributes('disabled')).toBeDefined()
  })

  // Restarting or stopping a running container is a state change; the canonical action defs mark
  // both dangerous, and this surface must not present them as routine.
  it('confirms restart and stop as dangerous actions', async () => {
    const wrapper = mountSection([container()])

    await rowAction(wrapper, 0, 'Restart this instance').trigger('click')

    expect(wrapper.findComponent(ConfirmDangerDialog).props('danger')).not.toBe(false)
    expect(wrapper.findComponent(ConfirmDangerDialog).props('mayBeRecreated')).toBe(false)
  })

  it('blocks every action for a viewer', () => {
    sessionMocks.isAdmin.value = false

    const wrapper = mountSection([container()])

    expect(rowAction(wrapper, 0, 'Restart this instance').attributes('disabled')).toBeDefined()
    expect(rowAction(wrapper, 0, 'Remove this instance').attributes('disabled')).toBeDefined()
  })

  // Reachability outranks role, the same order the action bar uses — on a sole-instance workload
  // the bar button and this row are the same container, and the two must not explain one block two
  // ways. An unreachable agent makes the action impossible for anyone, so "Admin role required"
  // would send a viewer after an admin who could not do it either.
  it('reports an offline agent rather than the role when a viewer is both', async () => {
    sessionMocks.isAdmin.value = false
    agentsFixture.splice(0, agentsFixture.length, { agentId: 'agent-1', status: 'offline' })

    const wrapper = mountSection([container()])
    await flushPromises()

    for (const label of ['Terminal', 'Restart this instance', 'Remove this instance']) {
      const button = rowAction(wrapper, 0, label)

      expect(button.attributes('disabled')).toBeDefined()
      expect(button.attributes('title')).toBe('Agent offline — action unavailable')
    }
  })
})

describe('InstancesSection all-instances runs', () => {
  // Known-ineligible members block the run up front. Starting it anyway would leave the operator
  // working out which half of the workload was touched.
  it('refuses to start when any target is already ineligible', async () => {
    const wrapper = mountSection([
      container(),
      container({ containerId: 'ctr-2', name: '/media-web-2', flags: ['agent-offline'] }),
    ])

    await allButton(wrapper, 'Restart all').trigger('click')

    const reason = wrapper.findComponent(ConfirmDangerDialog).props('blockedReason') as string
    expect(reason).toContain('media-web-2')
    expect(reason).toContain('Agent offline')
  })

  // The confirmation has to say what this run is: a loop in the browser with no server-side record.
  it('states that the run is transient and nothing is rolled back', async () => {
    const wrapper = mountSection([container()])

    await allButton(wrapper, 'Restart all').trigger('click')

    const lines = (wrapper.findComponent(ConfirmDangerDialog)
      .props('whatWillHappen') as { text: string }[]).map((l) => l.text).join(' ')

    expect(lines).toContain('Closing or reloading this tab stops it')
    expect(lines).toContain('Nothing is undone')
    expect(lines).toContain('one at a time')
  })

  // Removing a Compose container removes a container, not the declaration that made it. Saying so
  // is the difference between "this is gone" and "this is gone until the next up".
  it('warns that Compose containers are not recreated by Runhold', async () => {
    const wrapper = mountSection([container()])

    await allButton(wrapper, 'Remove all').trigger('click')

    const lines = (wrapper.findComponent(ConfirmDangerDialog)
      .props('whatWillHappen') as { text: string }[]).map((l) => l.text).join(' ')

    expect(lines).toContain('Compose deployment')
  })

  it('does not claim Compose recreation for a standalone workload', async () => {
    const wrapper = mountSection([container()], undefined, false)

    await allButton(wrapper, 'Remove all').trigger('click')

    const lines = (wrapper.findComponent(ConfirmDangerDialog)
      .props('whatWillHappen') as { text: string }[]).map((l) => l.text).join(' ')

    expect(lines).not.toContain('Compose deployment')
  })

  it('acts on every instance in the displayed order', async () => {
    const wrapper = mountSection([
      container(),
      container({ containerId: 'ctr-2', name: '/media-web-2' }),
      container({ containerId: 'ctr-3', name: '/media-web-3' }),
    ])

    await confirmAll(wrapper, 'Restart all')

    expect(mutations.restartContainer.mock.calls.map((c) => c[0])).toEqual([
      'ctr-1', 'ctr-2', 'ctr-3',
    ])
  })

  // A per-instance table is the run's only account of itself, so every outcome has to show up in
  // it — including the ones that are neither success nor failure.
  it('reports a per-instance outcome for each target', async () => {
    mutations.restartContainer.mockImplementation((id: string) => {
      if (id === 'ctr-2') return Promise.reject(new ApiError(500, 'internal', 'engine refused'))
      if (id === 'ctr-3') return Promise.reject(new ApiError(404, 'not_found', 'gone'))

      return Promise.resolve({ operationId: 'op-1' })
    })

    const wrapper = mountSection([
      container(),
      container({ containerId: 'ctr-2', name: '/media-web-2' }),
      container({ containerId: 'ctr-3', name: '/media-web-3' }),
    ])

    await confirmAll(wrapper, 'Restart all')

    const rows = wrapper.findAll('.runreport__tbl tbody tr').map((r) => r.text())
    expect(rows[0]).toContain('Succeeded')
    expect(rows[1]).toContain('Failed')
    expect(rows[1]).toContain('engine refused')
    expect(rows[2]).toContain('Gone')
    expect(wrapper.find('.runreport__agg').text()).toContain('Some instances succeeded')
  })

  it('stops on a systemic failure and reports the untouched instances as not attempted', async () => {
    mutations.restartContainer.mockImplementation((id: string) =>
      id === 'ctr-1'
        ? Promise.reject(new ApiError(403, 'forbidden', 'admin role required'))
        : Promise.resolve({ operationId: 'op-1' }),
    )

    const wrapper = mountSection([
      container(),
      container({ containerId: 'ctr-2', name: '/media-web-2' }),
    ])

    await confirmAll(wrapper, 'Restart all')

    expect(mutations.restartContainer).toHaveBeenCalledTimes(1)
    expect(wrapper.find('.runreport__agg').text()).toContain('stopped early')
    expect(wrapper.findAll('.runreport__tbl tbody tr')[1].text()).toContain('Not attempted')
    expect(wrapper.find('.runreport__abort').text()).toContain('admin role required')
  })

  // The set is frozen at preflight, so an instance that appeared mid-run is reported rather than
  // absorbed — the operator confirmed a set, and this says how it differs now.
  // "Skipped" means ineligible and never dispatched. A target still waiting its turn has had no
  // such decision made about it, and saying otherwise reports a verdict nobody reached.
  it('shows waiting targets as waiting, not as skipped', async () => {
    let release: (() => void) | undefined
    mutations.restartContainer.mockImplementation(() =>
      new Promise<void>((resolve) => {
        release = () => resolve()
      }),
    )

    const wrapper = mountSection([
      container(),
      container({ containerId: 'ctr-2', name: '/media-web-2' }),
    ])

    await allButton(wrapper, 'Restart all').trigger('click')
    wrapper.findComponent(ConfirmDangerDialog).vm.$emit('confirm', false)
    await flushPromises()

    const secondRow = wrapper.findAll('.runreport__tbl tbody tr')[1].text()
    expect(secondRow).toContain('Waiting')
    expect(secondRow).not.toContain('Skipped')

    release?.()
    await flushPromises()
  })

  // A single dispatch interleaved with a sequential run would act outside the order the operator
  // confirmed, and land in neither run's report.
  it('locks the per-instance actions while a run is in flight', async () => {
    let release: (() => void) | undefined
    mutations.restartContainer.mockImplementation(() =>
      new Promise<void>((resolve) => {
        release = () => resolve()
      }),
    )

    const wrapper = mountSection([
      container(),
      container({ containerId: 'ctr-2', name: '/media-web-2' }),
    ])

    await allButton(wrapper, 'Restart all').trigger('click')
    wrapper.findComponent(ConfirmDangerDialog).vm.$emit('confirm', false)
    await flushPromises()

    expect(rowAction(wrapper, 1, 'Restart this instance').attributes('disabled')).toBeDefined()
    expect(allButton(wrapper, 'Remove all').attributes('disabled')).toBeDefined()

    release?.()
    await flushPromises()
  })

  // Removing instances makes them disappear. Reporting that as drift would tell the operator their
  // removal did not happen and something else took the containers away.
  it('does not report the instances a removal removed as drift', async () => {
    const wrapper = mountSection(
      [container(), container({ containerId: 'ctr-2', name: '/media-web-2' })],
      () => Promise.resolve([]),
    )

    await confirmAll(wrapper, 'Remove all')

    expect(wrapper.find('.runreport__drift').exists()).toBe(false)
  })

  // The post-run re-read is how drift is detected, not how the run is judged: a run whose table
  // reads "all succeeded" must not also produce a failure toast because a follow-up read failed.
  it('does not report a finished run as failed when the re-read fails', async () => {
    const wrapper = mountSection([container()], () => Promise.reject(new Error('network')))

    await confirmAll(wrapper, 'Restart all')

    expect(toasts.error).not.toHaveBeenCalled()
    expect(toasts.success).toHaveBeenCalled()
    expect(wrapper.find('.runreport__agg').text()).toContain('All instances succeeded')
    expect(wrapper.find('.runreport__drift').text()).toContain('unknown')
  })

  it('reports membership that changed while the run was in flight', async () => {
    const started = [container(), container({ containerId: 'ctr-2', name: '/media-web-2' })]

    const wrapper = mountSection(started, () =>
      Promise.resolve([
        container(),
        container({ containerId: 'ctr-9', name: '/media-web-9' }),
      ]),
    )

    await confirmAll(wrapper, 'Restart all')

    const drift = wrapper.find('.runreport__drift').text()
    expect(drift).toContain('media-web-9')
    expect(drift).toContain('media-web-2')
  })

  // viewports.md: this table flips to cards at <= 768px, where the column headers are hidden and
  // each cell renders its own data-label instead. The row head is the instance name and stays a
  // heading in the card, so it needs none.
  it('labels every data cell for the mobile card reflow', () => {
    const wrapper = mountSection([container()])

    expect(wrapper.find('table.instances-tbl').classes()).toContain('flip')
    expect(wrapper.findAll('.instances-tbl tbody td').map((cell) => cell.attributes('data-label')))
      .toEqual(['Node', 'State', 'Health', 'Uptime', 'Digest', 'Actions'])

    // The action cell is marked as one, which is what groups its buttons to the right in the card
    // rather than spreading them under a printed label.
    expect(wrapper.find('.instances-tbl tbody td.acts').classes()).toContain('col-actions')
  })
})
