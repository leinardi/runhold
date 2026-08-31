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
import UpdateBadge from './UpdateBadge.vue'
import type { Workload } from '@/api/workloads'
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

// A Swarm workload, whose id is the bare service id every action endpoint takes.
const workload: Workload = {
  id: 'svc-1',
  type: 'swarm',
  name: 'api',
  project: null,
  status: 'running',
  replicasRunning: 1,
  replicasDesired: 1,
  imageRef: 'registry.example/api:latest',
  imageDigest: null,
  imageState: 'uniform',
  updateState: null,
  refreshBlockedReason: null,
  flags: [],
  nodes: [],
  agentIds: [],
  stale: false,
  protected: false,
  createdAt: null,
}

function withWorkload(overrides: Partial<Workload> = {}): Workload {
  return { ...workload, ...overrides }
}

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

function inspectItem(wrapper: ReturnType<typeof mount>) {
  return wrapper.findAll('button.ovf-item').find((b) => b.text().includes('Inspect'))!
}

function copyIdItem(wrapper: ReturnType<typeof mount>) {
  return wrapper.findAll('button.ovf-item').find((b) => b.text().includes('Copy workload ID'))!
}

function logsButton(wrapper: ReturnType<typeof mount>) {
  return wrapper.findAll('button').find((b) => b.attributes('aria-label') === 'Logs')!
}

describe('WorkloadCard terminal action gating', () => {
  it('disables the Terminal menu item for a viewer', () => {
    mocks.isAdmin.value = false

    const wrapper = mount(WorkloadCard, {
      props: { workload },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const item = terminalItem(wrapper)
    expect(item.attributes('disabled')).toBeDefined()
    expect(item.text()).toContain('Admin role required')
  })

  it('enables the Terminal menu item for an admin when the agent is online', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { workload },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const item = terminalItem(wrapper)
    expect(item.attributes('disabled')).toBeUndefined()
  })

  it('disables the Terminal menu item when the agent is offline, regardless of role', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { workload: withWorkload({ stale: true, refreshBlockedReason: 'an agent backing this workload is offline' }) },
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
      props: { workload },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const btn = restartButton(wrapper)
    expect(btn.attributes('disabled')).toBeDefined()
    expect(btn.element.parentElement?.getAttribute('title')).toBe('Admin role required')
  })

  it('enables Restart for an admin when the agent is online', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { workload },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const btn = restartButton(wrapper)
    expect(btn.attributes('disabled')).toBeUndefined()
  })

  it('disables the Remove menu item for a viewer', () => {
    mocks.isAdmin.value = false

    const wrapper = mount(WorkloadCard, {
      props: { workload },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const item = removeItem(wrapper)
    expect(item.attributes('disabled')).toBeDefined()
    expect(item.text()).toContain('Admin role required')
  })

  it('enables the Remove menu item for an admin on an unprotected, online service', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { workload },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const item = removeItem(wrapper)
    expect(item.attributes('disabled')).toBeUndefined()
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
    refreshBlockedReason: 'digest refresh is not available for this workload type',
  })

  it('disables Restart on a Compose workload and says why', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { workload: composeWorkload },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const btn = restartButton(wrapper)
    expect(btn.attributes('disabled')).toBeDefined()
    expect(btn.element.parentElement?.getAttribute('title')).toBe(
      'Available for Swarm services only',
    )
  })

  it('disables Remove on a Compose workload and says why', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { workload: composeWorkload },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const item = removeItem(wrapper)
    expect(item.attributes('disabled')).toBeDefined()
    expect(item.text()).toContain('Available for Swarm services only')
  })

  it('offers no digest refresh on a Compose workload', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { workload: composeWorkload },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    expect(wrapper.findAll('button').some((b) => b.text().includes('Refresh digest'))).toBe(false)
  })

  // Logs, Inspect and Terminal open the runtime drawer against a *service* id, which a Compose or
  // standalone workload does not have. An empty one is not a narrower request but an unfiltered
  // one — the terminal would list every running task in the cluster and attach to a stranger.
  it.each([
    ['Logs', (w: ReturnType<typeof mount>) => logsButton(w)],
    ['Terminal', (w: ReturnType<typeof mount>) => terminalItem(w)],
    ['Inspect', (w: ReturnType<typeof mount>) => inspectItem(w)],
  ])('disables %s on a Compose workload', (_label, find) => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { workload: composeWorkload },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const el = find(wrapper)
    expect(el.attributes('disabled')).toBeDefined()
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

    const wrapper = mount(WorkloadCard, {
      props: { workload: withWorkload({ type: 'compose', updateState }) },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    expect(wrapper.findComponent(UpdateBadge).props('updateStatus')).toBe(expected)
  })

  // The prefixed id is what every link and every future endpoint takes; copying the empty service
  // id and reporting success would be a silent wrong answer.
  it('copies the workload id, not the empty service id', async () => {
    mocks.isAdmin.value = true

    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { clipboard: { writeText } })

    const wrapper = mount(WorkloadCard, {
      props: { workload: composeWorkload },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    await copyIdItem(wrapper).trigger('click')

    expect(writeText).toHaveBeenCalledWith('cmp_abc')

    vi.unstubAllGlobals()
  })

  // Stop dispatches nothing until the instance actions land (4.6). An enabled control that does
  // nothing is worse than an absent one.
  it('offers no Stop action yet', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { workload: composeWorkload },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    expect(wrapper.findAll('button.ovf-item').some((b) => b.text().includes('Stop'))).toBe(false)
  })
})

// Force refresh exists precisely to override a semver pin or a monitor-only policy, and the server
// always sends a refreshBlockedReason for both. Gating it on that reason disables the override with
// the very policy it overrides.
describe('WorkloadCard force refresh override', () => {
  const semverPinned = withWorkload({
    updateState: 'semver-pinned',
    refreshBlockedReason: 'the image is semver-pinned; a refresh needs an explicit override',
  })

  it('stays available for an admin on a semver-pinned workload', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { workload: semverPinned },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    expect(forceRefreshItem(wrapper).attributes('disabled')).toBeUndefined()
  })

  it('is blocked while the agent is offline', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { workload: { ...semverPinned, stale: true } },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    expect(forceRefreshItem(wrapper).attributes('disabled')).toBeDefined()
  })

  it('is blocked for a viewer', () => {
    mocks.isAdmin.value = false

    const wrapper = mount(WorkloadCard, {
      props: { workload: semverPinned },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    expect(forceRefreshItem(wrapper).attributes('disabled')).toBeDefined()
  })

  // A group running two images has no single current digest, so there is nothing an override could
  // target. The two facts are independent — imageState comes from the tasks, updateState from the
  // service row — so a semver-pinned service can be mixed at the same time.
  it('is blocked while the instances run different images', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: {
        workload: {
          ...semverPinned,
          imageState: 'mixed',
          imageRef: '',
          imageRefs: ['api:1.2', 'api:1.3'],
          refreshBlockedReason:
            'the backing instances run different images; there is no single current digest to refresh',
        },
      },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const item = forceRefreshItem(wrapper)
    expect(item.attributes('disabled')).toBeDefined()
    expect(item.text()).toContain('no single digest to refresh')
  })
})

// The projection resolves node names server-side. NodeChip looks a node *id* up and truncates
// what it cannot resolve, so handing it a hostname as an id would print "worker-alph".
describe('WorkloadCard node chips', () => {
  it('renders the resolved node names it was given', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { workload: withWorkload({ nodes: ['worker-alpha-01'] }) },
      global: {
        stubs: { ...stubs, NodeChip: false },
        plugins: [makeTestI18n()],
      },
    })

    expect(wrapper.find('.nodechips').text()).toContain('worker-alpha-01')
  })
})

// runhold.prune.protect refuses removal server-side unless an admin sends an explicit override, so
// the card must not present Remove as an ordinary action.
describe('WorkloadCard protected workloads', () => {
  it('blocks Remove on a protected workload and names the label', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: { workload: withWorkload({ protected: true }) },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const item = removeItem(wrapper)
    expect(item.attributes('disabled')).toBeDefined()
    expect(item.text()).toContain('runhold.prune.protect')
  })
})

// A group running two images has no single image to name. Showing one of them would be a confident
// answer to a question with no answer — and the one shown would be arbitrary.
describe('WorkloadCard mixed images', () => {
  it('says how many images are in play instead of picking one', () => {
    mocks.isAdmin.value = true

    const wrapper = mount(WorkloadCard, {
      props: {
        workload: withWorkload({
          imageRef: '',
          imageState: 'mixed',
          imageRefs: ['nginx:1.27', 'nginx:1.28'],
        }),
      },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    expect(wrapper.find('.img').text()).toBe('2 different images')
  })
})

function refreshDigestButton(wrapper: ReturnType<typeof mount>) {
  return wrapper.findAll('button').find((b) => b.text().includes('Refresh digest'))!
}

function forceRefreshItem(wrapper: ReturnType<typeof mount>) {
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

    const wrapper = mount(WorkloadCard, {
      props: { workload: inFlightWorkload },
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
      props: { workload },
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
      props: { workload: withWorkload({ updateState: 'update-available' }) },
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
        workload: withWorkload({ rolloutState: 'updating', updateState: 'update-available' }),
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
      props: { workload: withWorkload({ updateState: 'update-available' }) },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const btn = refreshDigestButton(wrapper)
    expect(btn.attributes('disabled')).toBeUndefined()
  })

  it('disables the Force refresh menu item for a viewer', () => {
    mocks.isAdmin.value = false

    const wrapper = mount(WorkloadCard, {
      props: { workload: withWorkload({ updateState: 'semver-pinned' }) },
      global: { stubs, plugins: [makeTestI18n()] },
    })

    const item = forceRefreshItem(wrapper)
    expect(item.attributes('disabled')).toBeDefined()
    expect(item.text()).toContain('Admin role required')
  })
})
