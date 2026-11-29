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

import { afterEach, describe, it, expect, vi, beforeEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import InstancesSection from './InstancesSection.vue'
import InstanceActionDialog from './InstanceActionDialog.vue'
import { makeContainer } from '@/test/fixtures'
import { mountWithQuery } from '@/test/mountQuery'
import { ApiError } from '@/api/errors'
import type { Container } from '@/api/containers'
import { defineComponent, h } from 'vue'
import { useWorkloadInstances } from '@/composables/useWorkloadInstances'

// A real ref, as useSession returns: the template unwraps it, where a plain { value } object would
// reach a boolean prop as an object.
const sessionMocks = await vi.hoisted(async () => ({ isAdmin: (await import('vue')).ref(true) }))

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

const toasts = await vi.hoisted(async () => {
  const { toastSpies } = await import('@/test/mocks')
  return toastSpies()
})

vi.mock('@/composables/useToast', () => ({ useToast: () => toasts }))

const agentsFixture = vi.hoisted(() => [{ agentId: 'agent-1', status: 'online' }])

vi.mock('@/api/agents', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/agents')>()),
  listAgents: vi.fn().mockImplementation(() => Promise.resolve(agentsFixture)),
}))

const listContainers = vi.hoisted(() => vi.fn())

vi.mock('@/api/containers', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/containers')>()),
  listContainers,
}))

function container(overrides: Partial<Container> = {}): Container {
  return makeContainer({ name: '/media-web-1', nodeId: 'node-1', imageRef: 'nginx:1.27', flags: [], ...overrides })
}

function mountSection(
  instances: Container[],
  refresh?: () => Promise<Container[]>,
  isCompose = true,
) {
  return mountWithQuery(InstancesSection, {
    props: {
      workloadName: 'web',
      isCompose,
      instances,
      pending: false,
      blocked: false,
      refresh: refresh ?? (() => Promise.resolve(instances)),
    },
    attach: true,
  })
}

// QA-189: a Compose instance's age counts in seconds, as a Swarm task's does, and moves while the
// page is open.
describe('InstancesSection age', () => {
  afterEach(() => {
    vi.useRealTimers()
  })

  it('counts in seconds and keeps counting', async () => {
    vi.useFakeTimers({ toFake: ['Date', 'setInterval', 'clearInterval'] })
    vi.setSystemTime(new Date('2026-11-29T10:00:05Z'))
    const wrapper = mountSection([container({ startedAt: '2026-11-29T10:00:00Z' })])
    const age = () => wrapper.find('tbody tr td.num').text()
    expect(age()).toBe('5s')

    await vi.advanceTimersByTimeAsync(10_000)

    expect(age()).toBe('15s')
    wrapper.unmount()
  })
})

function allButton(wrapper: ReturnType<typeof mountSection>, label: string) {
  return wrapper.findAll('button.allbtn').find((b) => b.text() === label)!
}

function rowAction(wrapper: ReturnType<typeof mountSection>, row: number, label: string) {
  return wrapper.findAll('tbody tr')[row].findAll('button.iact')
    .find((b) => b.attributes('aria-label') === label)!
}

function dialog(wrapper: ReturnType<typeof mountSection>) {
  return wrapper.findComponent(InstanceActionDialog)
}

async function confirmAll(wrapper: ReturnType<typeof mountSection>, label: string) {
  await allButton(wrapper, label).trigger('click')
  dialog(wrapper).vm.$emit('confirm', false)
  await flushPromises()
}

// The dialog portals into the body, so what it says is read from the document.
function dialogText(): string {
  return document.querySelector('.modal')?.textContent ?? ''
}

async function confirmDialog(wrapper: ReturnType<typeof mountSection>) {
  dialog(wrapper).vm.$emit('confirm', false)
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
    expect(dialog(wrapper).props('request')).not.toBeNull()
    expect(dialogText()).toContain('media-web-2')
    expect(dialogText()).not.toContain('media-web-1')

    await confirmDialog(wrapper)

    expect(mutations.restartContainer).toHaveBeenCalledTimes(1)
    expect(mutations.restartContainer).toHaveBeenCalledWith('ctr-2')
  })

  it('warns about Compose recreation when removing a single instance too', async () => {
    const wrapper = mountSection([container()])

    await rowAction(wrapper, 0, 'Remove this instance').trigger('click')
    await flushPromises()

    expect(dialogText()).toContain('Compose or your IaC may recreate it')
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
    const wrapper = mountWithQuery(InstancesSection, {
      props: {
        workloadName: 'web',
        isCompose: true,
        instances: [container()],
        pending: false,
        blocked: true,
        blockedReason: 'Node reachability unknown — action unavailable',
        refresh: () => Promise.resolve([]),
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

    expect(wrapper.findAll('tbody tr.row-stale')).toHaveLength(1)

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

    await flushPromises()

    // Driven through the rendered dialog: the protect block, the switch and the gate on the
    // confirm are what this mapping adds, so emitting confirm directly would skip all three.
    const buttons = document.querySelectorAll<HTMLButtonElement>('.modal .mf button')
    const confirm = buttons[buttons.length - 1]!
    expect(document.querySelector('.pf-v.bad')?.textContent).toContain('runhold.prune.protect')
    expect(confirm.getAttribute('aria-disabled')).toBe('true')
    confirm.click()
    await flushPromises()
    expect(mutations.deleteContainer).not.toHaveBeenCalled()

    document.querySelector<HTMLInputElement>('.pf-override input')!.click()
    await flushPromises()
    expect(confirm.getAttribute('aria-disabled')).toBeNull()
    confirm.click()
    await flushPromises()

    expect(mutations.deleteContainer).toHaveBeenCalledWith('ctr-1', true)
  })

  it('blocks a protected instance for a viewer, naming the label', () => {
    sessionMocks.isAdmin.value = false

    const wrapper = mountSection([container({ labels: { 'runhold.prune.protect': 'true' } })])

    expect(rowAction(wrapper, 0, 'Remove this instance').attributes('disabled')).toBeDefined()
  })

  // Worded as the same action on a container is: a restart recreates nothing an operator loses and
  // is a primary confirm; a stop halts a running container and is a destructive preflight.
  it('confirms a restart as a primary confirm and a stop as a destructive preflight', async () => {
    const wrapper = mountSection([container({ status: 'running' })])

    await rowAction(wrapper, 0, 'Restart this instance').trigger('click')
    await flushPromises()
    expect(document.querySelector('.modal')?.getAttribute('data-variant')).toBe('confirm')
    dialog(wrapper).vm.$emit('cancel')
    await flushPromises()

    await rowAction(wrapper, 0, 'Stop this instance').trigger('click')
    await flushPromises()
    expect(document.querySelector('.modal')?.getAttribute('data-variant')).toBe('preflight')
    expect(document.querySelector('.modal')?.getAttribute('role')).toBe('alertdialog')
  })

  it('blocks every action for a viewer', () => {
    sessionMocks.isAdmin.value = false

    const wrapper = mountSection([container()])

    expect(rowAction(wrapper, 0, 'Restart this instance').attributes('disabled')).toBeDefined()
    expect(rowAction(wrapper, 0, 'Remove this instance').attributes('disabled')).toBeDefined()
  })

  // The bulk actions dispatch to the same admin-only endpoints, so a viewer is told so up front
  // rather than by a dialog whose copy is about partly eligible instances.
  it('blocks the all-instance actions for a viewer, with the reason', () => {
    sessionMocks.isAdmin.value = false

    const wrapper = mountSection([container()])

    for (const label of ['Restart all', 'Stop all', 'Remove all']) {
      expect(allButton(wrapper, label).attributes('disabled')).toBeDefined()
      expect(allButton(wrapper, label).attributes('title')).toBe('Admin role required')
    }
  })

  it('offers the all-instance actions to an admin', () => {
    const wrapper = mountSection([container()])

    expect(allButton(wrapper, 'Restart all').attributes('disabled')).toBeUndefined()
    expect(allButton(wrapper, 'Restart all').attributes('title')).toBeUndefined()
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

// QA-100: a standalone container is its own workload, so its restart names no other instances and
// no Compose files, as the container's own confirmation reads.
describe('InstancesSection standalone restart confirmation', () => {
  it('speaks of the container alone, with no other instances or Compose files', async () => {
    const wrapper = mountSection([container({ name: '/solo' })], undefined, false)
    await flushPromises()

    await rowAction(wrapper, 0, 'Restart this instance').trigger('click')
    await flushPromises()

    const text = dialogText()
    expect(text).toContain('Nothing reconciles it back — it is standalone.')
    expect(text).not.toContain('Other instances')
    expect(text).not.toContain('Compose files')
    wrapper.unmount()
  })

  it('keeps the Compose wording for a Compose instance', async () => {
    const wrapper = mountSection([container()])
    await flushPromises()

    await rowAction(wrapper, 0, 'Restart this instance').trigger('click')
    await flushPromises()

    expect(dialogText()).toContain('Other instances of the workload are untouched.')
    expect(dialogText()).toContain('Compose files')
    wrapper.unmount()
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
    await flushPromises()

    const reason = document.querySelector('.pf-v.bad')?.textContent ?? ''
    expect(reason).toContain('media-web-2')
    expect(reason).toContain('Agent offline')
    // The shell already leads with "Yes —"; the reasons follow it directly.
    expect(reason).toMatch(/^\s*Yes — media-web-2/)
    expect(document.querySelector('.pf-remedy')?.textContent).toContain('one at a time')
    expect(document.querySelector('.pf-override')).toBeNull()
  })

  // For a whole-workload run a protected member is a hard block: no override is offered, because
  // ticking one switch must never remove a set the operator did not review member by member.
  it('blocks a whole-workload removal with a protected member, offering no override', async () => {
    const wrapper = mountSection([
      container(),
      container({ containerId: 'ctr-2', name: '/media-web-2', labels: { 'runhold.prune.protect': 'true' } }),
    ])

    await allButton(wrapper, 'Remove all').trigger('click')
    await flushPromises()

    expect(document.querySelector('.pf-v.bad')?.textContent).toContain('runhold.prune.protect')
    expect(document.querySelector('.pf-override')).toBeNull()
    const buttons = document.querySelectorAll<HTMLButtonElement>('.modal .mf button')
    expect(buttons[buttons.length - 1]!.getAttribute('aria-disabled')).toBe('true')
  })

  // The confirmation has to say what this run is: a loop in the browser with no server-side record.
  it('states that the run is transient and nothing is rolled back', async () => {
    const wrapper = mountSection([container()])

    await allButton(wrapper, 'Restart all').trigger('click')
    await flushPromises()

    expect(dialogText()).toContain('Targets, in order: media-web-1')
    expect(dialogText()).toContain('Closing or reloading this tab stops it')
    expect(dialogText()).toContain('Nothing is undone')
    expect(dialogText()).toContain('one at a time')
  })

  // Removing a Compose container removes a container, not the declaration that made it. Saying so
  // is the difference between "this is gone" and "this is gone until the next up".
  it('says Compose may recreate removed Compose containers', async () => {
    const wrapper = mountSection([container()])

    await allButton(wrapper, 'Remove all').trigger('click')
    await flushPromises()

    expect(dialogText()).toContain('Compose or your IaC may recreate it')
  })

  it('does not claim Compose recreation for a standalone workload', async () => {
    const wrapper = mountSection([container()], undefined, false)

    await allButton(wrapper, 'Remove all').trigger('click')
    await flushPromises()

    expect(dialogText()).not.toContain('Compose or your IaC may recreate')
    expect(dialogText()).toContain('Nothing reconciles a standalone container back.')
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
    dialog(wrapper).vm.$emit('confirm', false)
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
    dialog(wrapper).vm.$emit('confirm', false)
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

  // QA-105: a `docker compose run` one-off is not an instance. With the section fed by the real
  // instance list, as the page feeds it, a restart's re-read finds the same one-off it always had and
  // must not report it as an instance that appeared mid-run.
  it('reports no drift for a one-off beside a Compose workload\'s instances', async () => {
    listContainers.mockResolvedValue({
      items: [
        container(),
        container({ containerId: 'ctr-run', name: '/media-web-run-1a2b', labels: { 'com.docker.compose.oneoff': 'True' } }),
      ],
      total: 2,
    })
    const Page = defineComponent({
      setup() {
        const { instances, refresh } = useWorkloadInstances({ kind: 'compose', agentId: 'agent-1', project: 'media', service: 'web' })

        return () => h(InstancesSection, { workloadName: 'web', isCompose: true, instances: instances.value, pending: false, blocked: false, refresh })
      },
    })
    const wrapper = mountWithQuery(Page, { attach: true })
    await flushPromises()

    expect(wrapper.findAll('tbody tr')).toHaveLength(1)
    await allButton(wrapper as never, 'Restart all').trigger('click')
    wrapper.findComponent(InstanceActionDialog).vm.$emit('confirm', false)
    await flushPromises()

    expect(wrapper.find('.runreport__agg').text()).toContain('All instances succeeded')
    expect(wrapper.find('.runreport__drift').exists()).toBe(false)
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
      .toEqual(['Node', 'State', 'Health / error', 'Age', 'Digest', 'Actions'])

    // The action cell is marked as one, which is what groups its buttons to the right in the card
    // rather than spreading them under a printed label.
    expect(wrapper.find('.instances-tbl tbody td.acts').classes()).toContain('col-actions')
  })
})

// QA-63: the Health / error cell names the most telling fact first — the Engine's error, an OOM
// kill, a live health verdict, the exit code once the container has ended, then restarts.
describe('InstancesSection health / error summary', () => {
  it.each([
    ['the Engine error', { status: 'created', error: 'exec: not found', exitCode: 127 }, 'exec: not found'],
    ['an OOM kill', { status: 'exited', exitCode: 137, oomKilled: true }, 'OOM-killed'],
    ['a live health verdict', { status: 'running', healthStatus: 'unhealthy', restartCount: 2 }, 'unhealthy'],
    ['the exit code of an ended container', { status: 'exited', exitCode: 3, healthStatus: 'unhealthy' }, 'exit 3'],
    ['no exit code while running', { status: 'running', exitCode: 0, restartCount: 2 }, '2 restarts'],
    ['nothing to say', { status: 'running', exitCode: null }, '—'],
  ] as const)('shows %s', async (_label, overrides, want) => {
    const wrapper = mountSection([container({ containerId: 'ctr-1', ...overrides })])
    await flushPromises()

    expect(wrapper.find('tbody tr td[data-label="Health / error"]').text()).toBe(want)
  })
})
