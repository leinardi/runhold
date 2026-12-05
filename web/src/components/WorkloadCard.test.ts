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

import { beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, type VueWrapper } from '@vue/test-utils'
import { MENU_COLLISION_PADDING } from '@/lib/menu'
import WorkloadCard from './WorkloadCard.vue'
import UpdateBadge from './UpdateBadge.vue'
import type { ReleaseInfo } from '@/lib/releaseStatus'
import ServiceRemoveDialog from './confirm/ServiceRemoveDialog.vue'
import ConfirmDialog from './confirm/ConfirmDialog.vue'
import DigestRefreshDialog from './DigestRefreshDialog.vue'
import type { Workload } from '@/api/workloads'
import { makeWorkload } from '@/test/fixtures'
import { mountWithI18n } from '@/test/mount'
import { reasonOf } from '@/test/actions'

// isAdmin is a real ref, as useSession returns: the template unwraps it, where a plain { value }
// object would reach a boolean prop as an object.
const mocks = await vi.hoisted(async () => ({
  restartService: vi.fn(),
  push: vi.fn(),
  invalidateQueries: vi.fn(),
  isAdmin: (await import('vue')).ref(false),
  refreshDigest: vi.fn(),
  refreshWorkloadDigest: vi.fn(),
  openRuntimePanel: vi.fn(),
}))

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
  // NodeChip resolves hostnames through a query; the card renders it with no provider installed.
  useQuery: () => ({ data: { value: [] } }),
}))

vi.mock('@/composables/useToast', () => ({
  useToast: () => ({ error: vi.fn(), success: vi.fn() }),
}))

vi.mock('@/api/client', () => ({
  errorMessage: (_err: unknown, fallback: string) => fallback,
}))

vi.mock('@/api/mutations', () => ({
  restartService: mocks.restartService,
  deleteService: vi.fn(),
  refreshDigest: mocks.refreshDigest,
  refreshWorkloadDigest: mocks.refreshWorkloadDigest,
}))

// Partially mocked: the card's own dropdown is replaced with pass-through elements so the overflow
// menu's items are assertable without a portal, while everything else — the Dialog primitives
// the card's confirmations are built from — stays real. Replacing the whole module made the
// card unmountable the moment it gained a dialog.
vi.mock('reka-ui', async (importOriginal) => {
  const actual = await importOriginal<typeof import('reka-ui')>()
  const { passThrough } = await import('@/test/stubs')
  return {
    ...actual,
    DropdownMenuRoot: passThrough,
    DropdownMenuTrigger: passThrough,
    DropdownMenuPortal: passThrough,
    DropdownMenuContent: passThrough,
    DropdownMenuItem: passThrough,
    DropdownMenuSeparator: passThrough,
  }
})

// A Swarm workload, whose id is the bare service id every action endpoint takes.
const workload = makeWorkload({
  name: 'api',
  project: null,
  replicasRunning: 1,
  replicasDesired: 1,
  imageRef: 'registry.example/api:latest',
  imageDigest: null,
  updateState: null,
  refreshBlockedReason: null,
  createdAt: null,
})

function withWorkload(overrides: Partial<Workload> = {}): Workload {
  return { ...workload, ...overrides }
}

const stubs = {
  Button: { template: '<button><slot /></button>' },
  ServiceRemoveDialog: true,
  ConditionBadge: true,
  NodeChip: true,
  StatusBadge: true,
  TypeChip: true,
  UpdateBadge: true,
}

// One mount, so every case differs only in the workload it is given — thirty copies of the same
// options object made the interesting line hard to find and drifted whenever the stubs changed.
function mountCard(target: Workload = workload) {
  return mountWithI18n(WorkloadCard, { props: { workload: target }, stubs })
}

function terminalItem(wrapper: VueWrapper) {
  return wrapper.findAll('button.ovf-item').find((b) => b.text().includes('Terminal'))!
}

function restartButton(wrapper: VueWrapper) {
  return wrapper.findAll('button').find((b) => b.attributes('aria-label')?.startsWith('Restart '))!
}

function removeItem(wrapper: VueWrapper) {
  return wrapper.findAll('button.ovf-item').find((b) => b.text().includes('Remove'))!
}

function inspectItem(wrapper: VueWrapper) {
  return wrapper.findAll('button.ovf-item').find((b) => b.text().includes('Inspect'))!
}

function copyIdItem(wrapper: VueWrapper) {
  return wrapper.findAll('button.ovf-item').find((b) => b.text().includes('Copy workload ID'))!
}

function logsButton(wrapper: VueWrapper) {
  return wrapper.findAll('button').find((b) => b.attributes('aria-label')?.startsWith('Logs for '))!
}

// QA-194: sixty-one cards each offered a "Logs" and a "Restart", where the overflow beside them is
// named after its workload; a screen reader's list of buttons could not tell them apart.
describe('WorkloadCard icon actions', () => {
  it('names each after its workload', () => {
    mocks.isAdmin.value = true
    const wrapper = mountCard(withWorkload({ name: 'billing' }))

    expect(logsButton(wrapper).attributes('aria-label')).toBe('Logs for billing')
    expect(restartButton(wrapper).attributes('aria-label')).toBe('Restart billing')
  })
})

// Logs, Inspect and Terminal all open the one runtime panel on this service, on their own tab.
describe('WorkloadCard runtime panel', () => {
  it.each([
    ['Logs', 'logs', (w: VueWrapper) => logsButton(w)],
    ['Inspect', 'inspect', (w: VueWrapper) => inspectItem(w)],
    ['Terminal', 'terminal', (w: VueWrapper) => terminalItem(w)],
  ])('opens the panel from %s on its own tab', async (_label, tab, find) => {
    mocks.isAdmin.value = true
    mocks.openRuntimePanel.mockClear()
    mocks.push.mockClear()

    const wrapper = mountCard()
    const trigger = find(wrapper)
    await trigger.trigger('click')

    expect(mocks.openRuntimePanel).toHaveBeenCalledOnce()
    expect(mocks.openRuntimePanel).toHaveBeenCalledWith({
      kind: 'runtime',
      targetType: 'service',
      targetId: workload.id,
      title: 'api',
      subtitle: 'registry.example/api:latest',
      tab,
    }, trigger.element)
    // Opening the panel is not a click on the card: it must not also navigate away.
    expect(mocks.push).not.toHaveBeenCalled()
  })
})

describe('WorkloadCard keyboard', () => {
  // A refused action stays focusable so its reason is reachable; Enter on it is not Enter on the card.
  it('does not open the workload on Enter from a refused footer action', async () => {
    mocks.isAdmin.value = false
    mocks.push.mockClear()

    const wrapper = mountCard()
    await restartButton(wrapper).trigger('keydown', { key: 'Enter' })

    expect(mocks.push).not.toHaveBeenCalled()
  })

  it('opens the workload on Enter from the card itself', async () => {
    mocks.push.mockClear()

    const wrapper = mountCard()
    await wrapper.find('article').trigger('keydown', { key: 'Enter' })

    expect(mocks.push).toHaveBeenCalledOnce()
  })
})

describe('WorkloadCard terminal action gating', () => {
  it('disables the Terminal menu item for a viewer', () => {
    mocks.isAdmin.value = false

    const wrapper = mountCard()

    const item = terminalItem(wrapper)
    expect(item.attributes('disabled')).toBeDefined()
    expect(item.text()).toContain('Admin role required')
  })

  it('enables the Terminal menu item for an admin when the agent is online', () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard()

    const item = terminalItem(wrapper)
    expect(item.attributes('disabled')).toBeUndefined()
  })

  it('disables the Terminal menu item when the agent is offline, regardless of role', () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard(withWorkload({ stale: true, refreshBlockedReason: 'An agent backing this workload is offline' }))

    const item = terminalItem(wrapper)
    expect(item.attributes('disabled')).toBeDefined()
    expect(item.text()).toContain('Agent offline')
  })

  // A failed, pending or scaled-to-zero service runs nothing a shell could attach to.
  it('disables the Terminal menu item when no task is running', () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard(withWorkload({ replicasRunning: 0 }))

    const item = terminalItem(wrapper)
    expect(item.attributes('disabled')).toBeDefined()
    expect(item.text()).toContain('No running task to attach to')
  })
})

// Restart/remove dispatch to admin-only endpoints (server.go's adminRouter group) — a viewer
// must never see an enabled button whose click would just 403.
describe('WorkloadCard restart/remove admin gating', () => {
  it('disables Restart for a viewer', () => {
    mocks.isAdmin.value = false

    const wrapper = mountCard()

    const btn = restartButton(wrapper)
    expect(btn.attributes('aria-disabled')).toBeDefined()
    expect(reasonOf(wrapper, btn)).toBe('Admin role required')
  })

  it('enables Restart for an admin when the agent is online', () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard()

    const btn = restartButton(wrapper)
    expect(btn.attributes('aria-disabled')).toBeUndefined()
  })

  it('disables the Remove menu item for a viewer', () => {
    mocks.isAdmin.value = false

    const wrapper = mountCard()

    const item = removeItem(wrapper)
    expect(item.attributes('disabled')).toBeDefined()
    expect(item.text()).toContain('Admin role required')
  })

  it('enables the Remove menu item for an admin on an unprotected, online service', () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard()

    const item = removeItem(wrapper)
    expect(item.attributes('disabled')).toBeUndefined()
  })

  // The shell does not close itself on confirm, so the card must: a confirmed removal that left the
  // dialog open would invite a second click on a service already being removed.
  it('removes through the service dialog and closes it on confirm', async () => {
    mocks.isAdmin.value = true
    const { deleteService } = await import('@/api/mutations')
    vi.mocked(deleteService).mockClear()
    vi.mocked(deleteService).mockResolvedValueOnce({ operationId: 'op-1', status: 'accepted' })

    const wrapper = mountCard()
    await removeItem(wrapper).trigger('click')
    const dialog = wrapper.findComponent(ServiceRemoveDialog)
    expect(dialog.props('open')).toBe(true)
    expect(dialog.props('name')).toBe(workload.name)

    dialog.vm.$emit('confirm', false)
    await flushPromises()

    expect(vi.mocked(deleteService)).toHaveBeenCalledWith(workload.id, false)
    expect(wrapper.findComponent(ServiceRemoveDialog).props('open')).toBe(false)
  })
})

// Restart, Remove and the two refresh actions all call /api/services/{id} endpoints, and only a
// Swarm workload's id is a service id. Offering them on a Compose or standalone workload would send
// an encoded identity to an endpoint that cannot resolve it — a 404 dressed up as an action.
describe('WorkloadCard Swarm-only action gating', () => {
  const composeWorkload = withWorkload({
    id: 'cmp_abc',
    type: 'compose',
    name: 'web',
    project: 'media',
    updateState: 'update-available',
    refreshBlockedReason: 'This node cannot refresh this Compose project',
  })

  // A single-container workload's Logs and Restart are that container's, and the detail page is
  // what resolves it: the card hands the action over as the same deep link the palette uses.
  it.each([
    ['Restart', (w: VueWrapper) => restartButton(w), '/workloads/cmp_abc?confirm=restart'],
    ['Logs', (w: VueWrapper) => logsButton(w), '/workloads/cmp_abc?runtime=logs'],
  ])('hands %s on a single-container Compose workload to the detail page', async (_label, find, route) => {
    mocks.isAdmin.value = true
    mocks.push.mockClear()

    const wrapper = mountCard(composeWorkload)

    const btn = find(wrapper)
    expect(btn.attributes('aria-disabled')).toBeUndefined()
    await btn.trigger('click')
    expect(mocks.push).toHaveBeenCalledExactlyOnceWith(route)
    expect(mocks.restartService).not.toHaveBeenCalled()
  })

  // With several containers there is no single target; each is acted on from its instance row.
  it.each([
    ['Restart', (w: VueWrapper) => restartButton(w)],
    ['Logs', (w: VueWrapper) => logsButton(w)],
  ])('sends %s on a multi-container workload to the instance rows', (_label, find) => {
    mocks.isAdmin.value = true

    const wrapper = mountCard(withWorkload({ ...composeWorkload, replicasDesired: 2, replicasRunning: 2 }))

    const btn = find(wrapper)
    expect(btn.attributes('aria-disabled')).toBeDefined()
    expect(reasonOf(wrapper, btn)).toBe('Open this from an instance in the Instances section')
  })

  it('keeps a single-container Restart from a viewer, as the detail page does', () => {
    mocks.isAdmin.value = false

    const wrapper = mountCard(composeWorkload)

    const btn = restartButton(wrapper)
    expect(btn.attributes('aria-disabled')).toBeDefined()
    expect(reasonOf(wrapper, btn)).toBe('Admin role required')
  })

  // Remove is that container's too: the detail page's instance confirmation carries the Compose
  // recreation warning and the protect-label override, so the card hands it over rather than
  // opening the service dialog.
  it('hands Remove on a single-container Compose workload to the detail page', async () => {
    mocks.isAdmin.value = true
    mocks.push.mockClear()

    const wrapper = mountCard(composeWorkload)

    const item = removeItem(wrapper)
    expect(item.attributes('disabled')).toBeUndefined()
    await item.trigger('click')
    expect(mocks.push).toHaveBeenCalledExactlyOnceWith('/workloads/cmp_abc?confirm=remove')
  })

  // A Compose workload's refresh is disabled by whatever the server said about it, verbatim — not
  // by "Swarm services only", which stopped being true in v0.6 Phase 6.
  it('shows the server\u2019s own reason when a Compose refresh is unavailable', () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard(composeWorkload)

    const btn = refreshDigestButton(wrapper)
    expect(btn.attributes('aria-disabled')).toBeDefined()
    expect(reasonOf(wrapper, btn)).toBe(
      'This node cannot refresh this Compose project',
    )
  })

  // Logs, Inspect and Terminal open the runtime panel against a *service* id, which a Compose or
  // standalone workload does not have, and an empty one is an unfiltered request. So the card hands
  // them to the detail page, which names the sole container.
  it.each([
    ['Terminal', (w: VueWrapper) => terminalItem(w), '/workloads/cmp_abc?runtime=terminal'],
    ['Inspect', (w: VueWrapper) => inspectItem(w), '/workloads/cmp_abc?runtime=inspect'],
  ])('hands %s on a single-container Compose workload to the detail page', async (_label, find, route) => {
    mocks.isAdmin.value = true
    mocks.push.mockClear()

    const wrapper = mountCard(composeWorkload)

    const el = find(wrapper)
    expect(el.attributes('disabled')).toBeUndefined()
    await el.trigger('click')
    expect(mocks.push).toHaveBeenCalledExactlyOnceWith(route)
  })

  it.each([
    ['Terminal', (w: VueWrapper) => terminalItem(w)],
    ['Inspect', (w: VueWrapper) => inspectItem(w)],
    ['Remove', (w: VueWrapper) => removeItem(w)],
  ])('sends %s on a multi-container workload to the instance rows', (_label, find) => {
    mocks.isAdmin.value = true

    const wrapper = mountCard(withWorkload({ ...composeWorkload, replicasDesired: 2, replicasRunning: 2 }))

    const el = find(wrapper)
    expect(el.attributes('disabled')).toBeDefined()
    expect(el.text()).toContain('Open this from an instance in the Instances section')
  })

  // No image check runs against these kinds until Phase 6, and the server says so by sending null.
  // Defaulting that to "current" would paint the whole Compose inventory green on no evidence:
  // UpdateBadge renders nothing for a status it does not recognise, and something for every status
  // it does. The positive case is here so the assertion is proven to distinguish the two.
  it.each([
    ['passes a computed update state through', 'update-available' as const, 'update-available'],
    ['passes nothing when the server reported no update state', null, undefined],
  ])('%s', (_label, updateState, expected) => {
    mocks.isAdmin.value = true

    const wrapper = mountCard(withWorkload({ type: 'compose', updateState }))

    expect(wrapper.findComponent(UpdateBadge).props('updateStatus')).toBe(expected)
  })

  // The Major available badge names the range it found, which only the release carries.
  it('hands the update badge the release it names the range from', () => {
    const release: ReleaseInfo = { status: 'major-available', runningTag: '7.2', latestMajor: '7.4', candidates: [], policySource: 'default' }
    const wrapper = mountCard(withWorkload({ updateState: 'major-available', release }))

    expect(wrapper.findComponent(UpdateBadge).props('release')).toEqual(release)
  })

  // The prefixed id is what every link and every future endpoint takes; copying the empty service
  // id and reporting success would be a silent wrong answer.
  it('copies the workload id, not the empty service id', async () => {
    mocks.isAdmin.value = true

    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { clipboard: { writeText } })

    const wrapper = mountCard(composeWorkload)

    await copyIdItem(wrapper).trigger('click')

    expect(writeText).toHaveBeenCalledWith('cmp_abc')

    vi.unstubAllGlobals()
  })

  // Stop dispatches nothing until the instance actions land (4.6). An enabled control that does
  // nothing is worse than an absent one.
  it('offers no Stop action yet', () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard(composeWorkload)

    expect(wrapper.findAll('button.ovf-item').some((b) => b.text().includes('Stop'))).toBe(false)
  })
})

// Force refresh exists precisely to override a semver pin or a monitor-only policy, and the server
// always sends a refreshBlockedReason for both. Gating it on that reason disables the override with
// the very policy it overrides.
describe('WorkloadCard force refresh override', () => {
  const semverPinned = withWorkload({
    updateState: 'semver-pinned',
    refreshBlockedReason: 'The image is semver-pinned; a refresh needs an explicit override',
  })

  it('stays available for an admin on a semver-pinned workload', () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard(semverPinned)

    expect(forceRefreshItem(wrapper).attributes('disabled')).toBeUndefined()
  })

  it('is blocked while the agent is offline', () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard({ ...semverPinned, stale: true })

    expect(forceRefreshItem(wrapper).attributes('disabled')).toBeDefined()
  })

  it('is blocked for a viewer', () => {
    mocks.isAdmin.value = false

    const wrapper = mountCard(semverPinned)

    expect(forceRefreshItem(wrapper).attributes('disabled')).toBeDefined()
  })

  // A group running two images has no single current digest, so there is nothing an override could
  // target. The two facts are independent — imageState comes from the tasks, updateState from the
  // service row — so a semver-pinned service can be mixed at the same time. Forcing provably does
  // nothing there, so the override is hidden rather than offered disabled (lib/forceRefresh.ts).
  it('is hidden while the instances run different images', () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard({
          ...semverPinned,
          imageState: 'mixed',
          imageRef: '',
          imageRefs: ['api:1.2', 'api:1.3'],
          refreshBlockedReason:
            'The backing instances run different images; there is no single current digest to refresh',
        })

    expect(forceRefreshItem(wrapper)).toBeUndefined()
  })

  it('is hidden on a digest-pinned workload', () => {
    mocks.isAdmin.value = true

    expect(forceRefreshItem(mountCard(withWorkload({ updateState: 'pinned' })))).toBeUndefined()
  })

  it('names the offline agent as the reason while stale', () => {
    mocks.isAdmin.value = true

    const item = forceRefreshItem(mountCard({ ...semverPinned, stale: true }))
    expect(item.text()).toContain('Agent offline — action unavailable')
  })

  // QA-128: a paused rollout never completes, so the override asks for a resume or a rollback.
  it.each([
    ['updating', 'Update in progress — wait for completion'],
    ['paused', 'Update paused — resume or roll back the service before refreshing'],
  ])('names a %s rollout as Refresh digest does', (rolloutState, reason) => {
    mocks.isAdmin.value = true

    const item = forceRefreshItem(mountCard({ ...semverPinned, rolloutState }))

    expect(item.attributes('disabled')).toBeDefined()
    expect(item.text()).toContain(reason)
  })
})

// The projection resolves node names server-side. NodeChip looks a node *id* up and truncates
// what it cannot resolve, so handing it a hostname as an id would print "worker-alph".
describe('WorkloadCard node chips', () => {
  it('renders the resolved node names it was given', () => {
    mocks.isAdmin.value = true

    const wrapper = mountWithI18n(WorkloadCard, {
      props: { workload: withWorkload({ nodes: ['worker-alpha-01'] }) },
      stubs: { ...stubs, NodeChip: false },
    })

    expect(wrapper.find('.nodechips').text()).toContain('worker-alpha-01')
  })
})

// runhold.prune.protect refuses removal server-side unless an admin sends an explicit override. The
// card names the label, and Remove opens the blocked preflight where an admin can override it —
// disabling the item left a protected service removable from nowhere but its detail page.
describe('WorkloadCard protected workloads', () => {
  it('opens the blocked preflight on a protected workload and names the label', async () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard(withWorkload({ protected: true }))

    const item = removeItem(wrapper)
    expect(item.attributes('disabled')).toBeUndefined()
    expect(item.text()).toContain('runhold.prune.protect')

    await item.trigger('click')
    const dialog = wrapper.findComponent(ServiceRemoveDialog)
    expect(dialog.props('open')).toBe(true)
    expect(dialog.props('protected')).toBe(true)
    expect(dialog.props('canOverride')).toBe(true)
  })

  it('removes with the override the admin ticked', async () => {
    mocks.isAdmin.value = true
    const { deleteService } = await import('@/api/mutations')
    vi.mocked(deleteService).mockClear()
    vi.mocked(deleteService).mockResolvedValueOnce({ operationId: 'op-1', status: 'accepted' })

    const wrapper = mountCard(withWorkload({ protected: true }))
    await removeItem(wrapper).trigger('click')
    wrapper.findComponent(ServiceRemoveDialog).vm.$emit('confirm', true)
    await flushPromises()

    expect(vi.mocked(deleteService)).toHaveBeenCalledWith(workload.id, true)
  })

  it('still disables Remove on a protected workload for a viewer', () => {
    mocks.isAdmin.value = false

    const item = removeItem(mountCard(withWorkload({ protected: true })))

    expect(item.attributes('disabled')).toBeDefined()
  })
})

// runhold.group is surfaced read-only: the card shows the grouping the declaration states, and
// offers nothing that would change it.
// The sub-line carries replicas only; the card has no CPU reading to show.
describe('WorkloadCard identity line', () => {
  it('shows replicas without a trailing placeholder', () => {
    const wrapper = mountCard(withWorkload({ replicasRunning: 2, replicasDesired: 3 }))

    expect(wrapper.find('.sub').text()).toBe('2/3 replicas')
  })

  // QA-160: a finished job read COMPLETE · 0/1, or 0/0 for a global one, with no completions.
  it.each([
    ['replicated', 1, { completed: 1, total: 1 }, '0/1 (1/1 completed)'],
    ['global', 0, { completed: 2, total: 2 }, '0/0 (2/2 completed)'],
  ])('reads a finished %s job\'s completions as docker does', (_, desired, jobProgress, want) => {
    const wrapper = mountCard(withWorkload({ status: 'complete', replicasRunning: 0, replicasDesired: desired, jobProgress }))

    expect(wrapper.find('.sub').text()).toBe(want)
  })

  it('breadcrumbs the project before the name', () => {
    const wrapper = mountCard(withWorkload({ project: 'edge' }))

    expect(wrapper.find('.proj').text()).toBe('edge/')
    expect(wrapper.find('.proj').attributes('title')).toBe('edge')
    expect(wrapper.find('.nmt').text()).toBe('api')
  })

  it('shows the bare name when there is no project', () => {
    const wrapper = mountCard(withWorkload())

    expect(wrapper.find('.proj').exists()).toBe(false)
    expect(wrapper.find('.nm').text()).toBe('api')
  })

  // A grid of cards puts one overflow trigger per card in a screen reader's button list, so each
  // has to say whose actions it holds.
  it('names the overflow trigger after the workload', () => {
    const wrapper = mountCard()

    expect(wrapper.find('button[aria-label="More actions for api"]').exists()).toBe(true)
  })
})

describe('WorkloadCard group label', () => {
  it('shows the declared group', () => {
    const wrapper = mountCard(withWorkload({ group: 'edge' }))

    expect(wrapper.find('.wcard-group').text()).toBe('edge')
  })

  it('shows no group tag when the workload declares none', () => {
    const wrapper = mountCard(withWorkload())

    expect(wrapper.find('.wcard-group').exists()).toBe(false)
  })
})

// A group running two images has no single image to name. Showing one of them would be a confident
// answer to a question with no answer — and the one shown would be arbitrary.
describe('WorkloadCard mixed images', () => {
  it('says how many images are in play instead of picking one', () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard(withWorkload({
          imageRef: '',
          imageState: 'mixed',
          imageRefs: ['nginx:1.27', 'nginx:1.28'],
        }))

    expect(wrapper.find('.img').text()).toBe('2 different images')
  })

  // QA-190: mid-refresh a Compose service ran one reference at two digests, and read "1 different
  // images"; the count is of the images, by digest.
  it('counts one reference at two digests as two images', () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard(withWorkload({
      imageRef: '',
      imageState: 'mixed',
      imageRefs: ['nginx:1.27'],
      imageDigests: ['sha256:aaaa', 'sha256:bbbb'],
    }))

    expect(wrapper.find('.img').text()).toBe('2 different images')
  })
})

function refreshDigestButton(wrapper: VueWrapper) {
  return wrapper.findAll('button').find((b) => b.text().includes('Refresh digest'))!
}

function forceRefreshItem(wrapper: VueWrapper) {
  return wrapper.findAll('button.ovf-item').find((b) => b.text().includes('Force refresh'))!
}

// The aggregate status carries the rollout now, so "in flight" is a status rather than a nested
// forensics field the card had to reach into.
const inFlightWorkload = withWorkload({ rolloutState: 'updating' })

// Restart, Refresh digest, and Force refresh must all block while an update/rollback is in
// flight, mirroring WorkloadDetailPage.vue's inFlight gate — without it the card lets an operator
// fire an overlapping mutation the detail page would have refused.
describe('WorkloadCard in-flight update gating', () => {
  it('disables Restart while an update is in flight', () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard(inFlightWorkload)

    const btn = restartButton(wrapper)
    expect(btn.attributes('aria-disabled')).toBeDefined()
    expect(reasonOf(wrapper, btn)).toBe(
      'Update in progress — wait for completion',
    )
  })

  // A paused rollout never completes on its own, so "wait for completion" would be a promise
  // nothing keeps. The two pauses are resolved differently, and the reason says which.
  it.each([
    ['paused', 'Update paused — resume or roll back the service before restarting'],
    ['rollback_paused', 'Rollback paused — resolve it before restarting'],
  ])('names a %s rollout as paused, not in progress', (rolloutState, reason) => {
    mocks.isAdmin.value = true

    const wrapper = mountCard(withWorkload({ rolloutState }))

    const btn = restartButton(wrapper)
    expect(btn.attributes('aria-disabled')).toBeDefined()
    expect(reasonOf(wrapper, btn)).toBe(reason)
  })

  it('enables Restart when no update is in flight', () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard()

    const btn = restartButton(wrapper)
    expect(btn.attributes('aria-disabled')).toBeUndefined()
  })
})

// Refresh digest and Force refresh both dispatch to admin-only endpoints (server.go's
// adminRouter group) — same class of bug as the restart/remove gating above, just missed on
// these two actions.
describe('WorkloadCard refresh-digest admin and in-flight gating', () => {
  it('disables Refresh digest for a viewer', () => {
    mocks.isAdmin.value = false

    const wrapper = mountCard(withWorkload({ updateState: 'update-available' }))

    const btn = refreshDigestButton(wrapper)
    expect(btn.attributes('aria-disabled')).toBeDefined()
    expect(reasonOf(wrapper, btn)).toBe('Admin role required')
  })

  it('disables Refresh digest while an update is in flight', () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard(withWorkload({ rolloutState: 'updating', updateState: 'update-available' }))

    const btn = refreshDigestButton(wrapper)
    expect(btn.attributes('aria-disabled')).toBeDefined()
    expect(reasonOf(wrapper, btn)).toBe(
      'Update in progress — wait for completion',
    )
  })

  it('enables Refresh digest for an admin with no blockers', () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard(withWorkload({ updateState: 'update-available' }))

    const btn = refreshDigestButton(wrapper)
    expect(btn.attributes('aria-disabled')).toBeUndefined()
  })

  it('disables the Force refresh menu item for a viewer', () => {
    mocks.isAdmin.value = false

    const wrapper = mountCard(withWorkload({ updateState: 'semver-pinned' }))

    const item = forceRefreshItem(wrapper)
    expect(item.attributes('disabled')).toBeDefined()
    expect(item.text()).toContain('Admin role required')
  })
})

// A Compose workload's refresh is a different operation behind the same label: it runs the pinned
// plugin on the node that owns the project, through an endpoint keyed on the workload id. Sending
// it to /api/services/{id} would address a service that does not exist.
// A Swarm card is one click from a rolling restart or a digest rollout across every task, so each
// of its mutations confirms first — with the dialogs the detail page uses, not a lighter copy.
describe('WorkloadCard Swarm confirmations', () => {
  beforeEach(() => {
    mocks.isAdmin.value = true
    mocks.restartService.mockReset().mockResolvedValue({})
    mocks.refreshDigest.mockReset().mockResolvedValue({})
  })

  function openDigestDialog(wrapper: VueWrapper, force: boolean) {
    return wrapper.findAllComponents(DigestRefreshDialog)
      .find((d) => d.props('force') === force && d.props('open'))
  }

  it('confirms Restart before restarting the service', async () => {
    const wrapper = mountCard()

    await restartButton(wrapper).trigger('click')

    expect(mocks.restartService).not.toHaveBeenCalled()
    const dialog = wrapper.findAllComponents(ConfirmDialog).find((d) => d.props('open'))!
    expect(dialog.props('kind')).toBe('primary')
    expect(dialog.props('title')).toBe('Restart api?')

    dialog.vm.$emit('confirm')
    await flushPromises()

    expect(mocks.restartService).toHaveBeenCalledWith(workload.id)
    expect(wrapper.findAllComponents(ConfirmDialog).some((d) => d.props('open'))).toBe(false)
  })

  it('confirms Refresh digest before refreshing, without force', async () => {
    const wrapper = mountCard(withWorkload({ updateState: 'update-available' }))

    await refreshDigestButton(wrapper).trigger('click')

    expect(mocks.refreshDigest).not.toHaveBeenCalled()
    const dialog = openDigestDialog(wrapper, false)!
    expect(dialog.props('service')).toMatchObject({ name: 'api', imageRef: workload.imageRef })

    dialog.vm.$emit('confirm')
    await flushPromises()

    expect(mocks.refreshDigest).toHaveBeenCalledWith(workload.id, false)
  })

  it('confirms Force refresh before refreshing against policy', async () => {
    const wrapper = mountCard(withWorkload({
      updateState: 'semver-pinned',
      refreshBlockedReason: 'The image is semver-pinned; a refresh needs an explicit override',
    }))

    await forceRefreshItem(wrapper).trigger('click')

    expect(mocks.refreshDigest).not.toHaveBeenCalled()
    const dialog = openDigestDialog(wrapper, true)!

    dialog.vm.$emit('confirm')
    await flushPromises()

    expect(mocks.refreshDigest).toHaveBeenCalledWith(workload.id, true)
  })

  it('dispatches nothing when a confirmation is cancelled', async () => {
    const wrapper = mountCard(withWorkload({ updateState: 'update-available' }))

    await refreshDigestButton(wrapper).trigger('click')
    openDigestDialog(wrapper, false)!.vm.$emit('cancel')
    await flushPromises()

    expect(openDigestDialog(wrapper, false)).toBeUndefined()
    expect(mocks.refreshDigest).not.toHaveBeenCalled()
  })
})

describe('WorkloadCard Compose digest refresh', () => {
  const refreshable = withWorkload({
    id: 'cmp_media_web',
    type: 'compose',
    name: 'web',
    project: 'media',
    updateState: 'update-available',
    refreshBlockedReason: null,
    refreshCommand: ['/usr/local/lib/docker/cli-plugins/docker-compose', 'up', '--detach'],
  })

  beforeEach(() => {
    mocks.refreshDigest.mockReset().mockResolvedValue({})
    mocks.refreshWorkloadDigest.mockReset().mockResolvedValue({})
  })

  it('offers the refresh when the node reported a command', () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard(refreshable)

    expect(refreshDigestButton(wrapper).attributes('aria-disabled')).toBeUndefined()
  })

  // Without a command there is nothing for the confirmation to show, and a preflight that cannot
  // say what will run is worse than an absent action.
  it('refuses the refresh when the node reported no command', () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard({ ...refreshable, refreshCommand: undefined })

    const btn = refreshDigestButton(wrapper)
    expect(btn.attributes('aria-disabled')).toBeDefined()
    expect(reasonOf(wrapper, btn)).toBe(
      'This node has not reported the command a refresh would run',
    )
  })

  // The click opens the confirmation; it does not dispatch. A `compose up` on someone's node is
  // exactly the class of action the dangerous-action preflight exists for.
  it('confirms before dispatching, then calls the workload endpoint', async () => {
    mocks.isAdmin.value = true

    const wrapper = mountCard(refreshable)

    await refreshDigestButton(wrapper).trigger('click')

    expect(mocks.refreshWorkloadDigest).not.toHaveBeenCalled()

    wrapper.findComponent({ name: 'ComposeRefreshDialog' }).vm.$emit('confirm')
    await flushPromises()

    expect(mocks.refreshWorkloadDigest).toHaveBeenCalledWith('cmp_media_web')
    expect(mocks.refreshDigest).not.toHaveBeenCalled()
  })
})

// The card renders its dialogs as siblings of the card element, so Vue has no single root to hand a
// parent's attributes to and drops them silently. The list page addresses each card by attribute —
// the id the keyboard focuses by and the roving tabindex — so losing them means j/k lands nowhere
// and nothing in the page or its tests says so.
describe('WorkloadCard attribute pass-through', () => {
  it('puts the attributes the list page gives it on the card itself', () => {
    const wrapper = mountWithI18n(WorkloadCard, {
      props: { workload },
      attrs: { 'data-shortcut-row': 'svc-1', tabindex: '-1' },
      stubs,
    })

    const card = wrapper.get('article.wcard')
    expect(card.attributes('data-shortcut-row')).toBe('svc-1')
    // The page's roving tabindex overrides the card's own default of 0.
    expect(card.attributes('tabindex')).toBe('-1')
  })
})

// The release badge reports what upstream published; the update badge reports what Runhold may do
// to the reference the IaC declares. They are different facts, so the card shows both — except
// where the update badge already names the newer version.
describe('WorkloadCard release badge', () => {
  const release = {
    status: 'minor-available' as const,
    runningTag: '2.4.1',
    latestMinor: '2.6.0',
    candidates: [],
    policySource: 'default' as const,
  }

  it('shows the release badge beside the update badge', () => {
    const wrapper = mountCard(withWorkload({ updateState: 'up-to-date', release }))

    const badge = wrapper.get('.release-badge')
    expect(badge.text()).toContain('Minor')
    expect(badge.text()).toContain('2.6.0')
  })

  it('says nothing when there is no newer release', () => {
    const wrapper = mountCard(withWorkload({ release: { ...release, status: 'none' } }))

    expect(wrapper.find('.release-badge').exists()).toBe(false)
  })

  it('drops the release badge when the update badge already names a major', () => {
    const wrapper = mountCard(
      withWorkload({ updateState: 'major-available', release: { ...release, status: 'major-available', latestMajor: '3.0.0' } }),
    )

    expect(wrapper.find('.release-badge').exists()).toBe(false)
  })
})

describe('WorkloadCard status badge', () => {
  // Mid-rollout a service has fewer replicas on the new spec than it wants, which its status reads
  // as Pending; the badge says what is happening instead, as the card's tier does.
  it('badges a rollout in flight over the replica-derived status', () => {
    const wrapper = mountCard(withWorkload({ status: 'pending', rolloutState: 'rollback_paused' }))

    expect(wrapper.findComponent({ name: 'StatusBadge' }).props('status')).toBe('update-paused')
  })

  // QA-132: a replicated service scaled to zero reads "Scaled to 0", in the neutral tone, not Exited.
  it('badges a service scaled to zero as Scaled to 0', () => {
    const wrapper = mountWithI18n(WorkloadCard, {
      props: { workload: withWorkload({ status: 'scaled-down', replicasDesired: 0, replicasRunning: 0 }) },
      stubs: { ...stubs, StatusBadge: false },
    })

    const badge = wrapper.find('.status-badge')
    expect(badge.text()).toBe('Scaled to 0')
    expect(badge.classes()).toContain('status--muted')
  })
})

// QA-63: the card shows its workload's health beside the status, as a container's header does, and
// shows nothing when no live instance has a health check.
describe('WorkloadCard health', () => {
  it.each([
    ['unhealthy', 'warn'],
    ['starting', 'info'],
    ['healthy', 'ok'],
  ] as const)('shows a %s pill', (health, tone) => {
    const pill = mountCard({ ...workload, health }).find('.wcard-status .health-pill')

    expect(pill.text()).toBe(health)
    expect(pill.classes()).toContain(tone)
  })

  it('shows no pill without a health check', () => {
    expect(mountCard({ ...workload, health: null }).find('.health-pill').exists()).toBe(false)
  })
})

// QA-127: reka keeps the overflow menu off the viewport edge only when given a collision padding;
// without one it clamped the menu flush against the left edge of a phone and a tablet.
describe('WorkloadCard overflow menu placement', () => {
  it('keeps the menu a margin away from the viewport edge', () => {
    const wrapper = mountCard()

    const menu = wrapper.get('.ovf-menu')
    expect(menu.attributes('collision-padding')).toBe(String(MENU_COLLISION_PADDING))
    expect(MENU_COLLISION_PADDING).toBeGreaterThan(0)
  })
})
