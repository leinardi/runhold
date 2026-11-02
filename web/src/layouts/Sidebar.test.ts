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

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { flushPromises } from '@vue/test-utils'
import { computed, ref } from 'vue'
import Sidebar from './Sidebar.vue'
import sidebarSource from './Sidebar.vue?raw'
import { useSidebar } from '@/composables/useSidebar'
import { mountWithI18n } from '@/test/mount'
import { routerLinkStub } from '@/test/stubs'
import { clearAuthRequired, recordAuthRequired } from '@/composables/useConnectionState'

const state = vi.hoisted(() => ({
  problems: [] as { severity: 'danger' | 'warn' }[],
  maintenanceCount: 0,
  maintenanceHasError: false,
  needsAttention: 0,
  routeName: 'dashboard',
}))

vi.mock('vue-router', () => ({
  useRoute: () => ({ name: state.routeName }),
}))

// A viewer: the sidebar must not depend on the role, and a viewer is the reader it could fail.
vi.mock('@/composables/useSession', () => ({
  useSession: () => ({ isAdmin: ref(false), isSessionPending: ref(false) }),
}))

vi.mock('@/composables/useProblems', () => ({
  useProblems: () => ({
    problems: computed(() => state.problems),
    count: computed(() => state.problems.length),
  }),
}))

vi.mock('@/composables/useMaintenanceAttention', () => ({
  useMaintenanceAttention: () => ({
    count: computed(() => state.maintenanceCount),
    hasError: computed(() => state.maintenanceHasError),
  }),
}))

vi.mock('@tanstack/vue-query', () => ({
  useQuery: () => ({
    data: ref({
      items: [],
      total: 0,
      projects: [],
      counts: {
        all: 0,
        needsAttention: state.needsAttention,
        updatesAvailable: 0,
        releasesAvailable: 0,
      },
    }),
  }),
}))

vi.mock('@/api/workloads', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/workloads')>()),
  listWorkloads: vi.fn(),
}))

function mountSidebar() {
  // RouterLink is a global component registered by the router plugin, which this test does not
  // install; the stub is a plain anchor that keeps the attributes the sidebar puts on the link.
  return mountWithI18n(Sidebar, { stubs: { RouterLink: routerLinkStub } })
}

function link(wrapper: ReturnType<typeof mountSidebar>, name: string) {
  return wrapper.findAll('a').find((anchor) => anchor.text().startsWith(name))!
}

// docs/features/ui/navigation.md, Attention-count badges.
describe('Sidebar attention badges', () => {
  beforeEach(() => {
    state.problems = []
    state.maintenanceCount = 0
    state.maintenanceHasError = false
    state.needsAttention = 0
  })

  // The badge exists to say something is wrong; a 0 says nothing, and the accessible name must not
  // claim attention that nothing needs.
  it('renders no badge, and no attention name, when nothing needs attention', async () => {
    const wrapper = mountSidebar()
    await flushPromises()

    expect(wrapper.findAll('.sidebar__count')).toHaveLength(0)
    expect(link(wrapper, 'Dashboard').attributes('aria-label')).toBe('Dashboard')
  })

  it('badges the three exception surfaces and puts the count in the accessible name', async () => {
    state.problems = [{ severity: 'warn' }, { severity: 'warn' }]
    state.needsAttention = 3
    state.maintenanceCount = 1

    const wrapper = mountSidebar()
    await flushPromises()

    expect(link(wrapper, 'Dashboard').find('.sidebar__count').text()).toBe('2')
    expect(link(wrapper, 'Workloads').find('.sidebar__count').text()).toBe('3')
    expect(link(wrapper, 'Maintenance').find('.sidebar__count').text()).toBe('1')

    // A screen reader would otherwise read the badge as a bare number beside the destination — and
    // the badge is hidden from it, or the count would be announced twice.
    expect(link(wrapper, 'Workloads').attributes('aria-label'))
      .toBe('Workloads, 3 items need attention')
    expect(link(wrapper, 'Workloads').find('.sidebar__count').attributes('aria-hidden'))
      .toBe('true')

    // One item is one item.
    expect(link(wrapper, 'Maintenance').attributes('aria-label'))
      .toBe('Maintenance, 1 item needs attention')

    // Inventories and logs never carry one: the badge counts problems, not rows.
    for (const name of ['Containers', 'Resources', 'Nodes', 'Activity', 'Settings']) {
      expect(link(wrapper, name).findAll('.sidebar__count')).toHaveLength(0)
      expect(link(wrapper, name).attributes('aria-label')).toBe(name)
    }
  })

  // Counts read before the sign-in was lost describe a session that is gone.
  it('hides every badge while the console needs a sign-in', async () => {
    state.problems = [{ severity: 'warn' }]
    state.needsAttention = 3
    state.maintenanceCount = 1
    recordAuthRequired('basic')

    const wrapper = mountSidebar()
    await flushPromises()

    expect(wrapper.findAll('.sidebar__count')).toHaveLength(0)
    expect(link(wrapper, 'Workloads').attributes('aria-label')).toBe('Workloads')

    clearAuthRequired()
    await flushPromises()

    expect(link(wrapper, 'Workloads').find('.sidebar__count').text()).toBe('3')
  })

  // Warn by default, error when a counted item is itself at error severity.
  it('promotes the badge to error severity only where a counted item is one', async () => {
    state.problems = [{ severity: 'danger' }]
    state.maintenanceCount = 1
    state.maintenanceHasError = false

    const wrapper = mountSidebar()
    await flushPromises()

    expect(link(wrapper, 'Dashboard').find('.sidebar__count').classes())
      .toContain('sidebar__count--error')
    // A partial run is a warning about part of a run, not a failure.
    expect(link(wrapper, 'Maintenance').find('.sidebar__count').classes())
      .not.toContain('sidebar__count--error')
  })

  // Every workload the server's needsAttention chip counts is a failed status or an active
  // rollback, and both are danger everywhere else in the console. A warn badge here beside an error
  // badge on Dashboard for the same failure would be the console disagreeing with itself.
  it('treats any workload needing attention as an error', async () => {
    state.needsAttention = 1

    const wrapper = mountSidebar()
    await flushPromises()

    expect(link(wrapper, 'Workloads').find('.sidebar__count').classes())
      .toContain('sidebar__count--error')
  })

  it('promotes the maintenance badge when a counted run failed', async () => {
    state.maintenanceCount = 2
    state.maintenanceHasError = true

    const wrapper = mountSidebar()
    await flushPromises()

    expect(link(wrapper, 'Maintenance').find('.sidebar__count').classes())
      .toContain('sidebar__count--error')
  })
})

// The hint is the only on-screen pointer to the shortcuts, so assistive technology reads it too.
// Collapsing the sidebar must not hide what needs attention (QA-49). jsdom resolves no layout, so
// the badges are checked in the DOM and the rail's rules in the stylesheet: the tablet rail and the
// collapsed sidebar are both 60px wide, and the rules that keep a badge on the icon are keyed to
// that width rather than to the tablet's media query alone. Measured in Chromium when written.
describe('Sidebar collapsed', () => {
  beforeEach(() => {
    state.problems = [{ severity: 'warn' }]
    state.needsAttention = 2
    state.maintenanceCount = 0
    state.maintenanceHasError = false
  })

  afterEach(() => {
    useSidebar().collapsed.value = false
  })

  it('keeps its attention badges and their accessible names', async () => {
    useSidebar().collapsed.value = true
    const wrapper = mountSidebar()
    await flushPromises()

    expect(wrapper.get('aside').classes()).toContain('sidebar--collapsed')
    expect(link(wrapper, 'Workloads').find('.sidebar__count').text()).toBe('2')
    expect(link(wrapper, 'Workloads').attributes('aria-label')).toBe('Workloads, 2 items need attention')
  })

  // QA-111: the rail keeps the logomark; only the wordmark goes, through the container query.
  it('keeps the logo visible when collapsed', () => {
    expect(sidebarSource).not.toMatch(/\.sidebar--collapsed \.sidebar__logo\s*\{[^}]*opacity:\s*0/)
    const rail = sidebarSource.slice(sidebarSource.indexOf('@container sidebar (max-width: 80px)'))
    expect(rail).not.toMatch(/\.sidebar__logo\s*\{[^}]*(opacity:\s*0|display:\s*none)/)
  })

  it('lays the badge out as the rail does, from the sidebar\'s own width', () => {
    expect(sidebarSource).toContain('container: sidebar / inline-size;')
    const rail = sidebarSource.slice(sidebarSource.indexOf('@container sidebar (max-width: 80px)'))
    expect(rail).toMatch(/\.sidebar__count \{\s*position: absolute;/)
  })
})

// QA-112: a maintenance job page highlights Maintenance, its parent in the nav.
describe('Sidebar active parent', () => {
  afterEach(() => {
    state.routeName = 'dashboard'
  })

  it('marks Maintenance current on a job detail page', async () => {
    state.routeName = 'maintenance-detail'
    const wrapper = mountSidebar()
    await flushPromises()

    expect(link(wrapper, 'Maintenance').attributes('aria-current')).toBe('page')
    expect(link(wrapper, 'Dashboard').attributes('aria-current')).toBeUndefined()
  })
})

describe('Sidebar shortcut hint', () => {
  it('is exposed to assistive technology', async () => {
    const wrapper = mountSidebar()
    await flushPromises()

    const hint = wrapper.find('.sidebar__hint')
    expect(hint.attributes('aria-hidden')).toBeUndefined()
    expect(hint.text()).toContain('for shortcuts')
  })
})

// security.md: Settings is admin-only except Appearance, which is the reader's own preference. The
// entry stays for a viewer, because what it opens is that one section rather than a refusal.
describe('Sidebar Settings entry', () => {
  it('lists Settings for a viewer', async () => {
    const wrapper = mountSidebar()
    await flushPromises()

    expect(link(wrapper, 'Settings').attributes('href')).toBe('/settings')
  })
})
