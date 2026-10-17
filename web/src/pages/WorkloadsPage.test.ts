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
import { nextTick } from 'vue'
import WorkloadsPage from './WorkloadsPage.vue'
import WorkloadCard from '@/components/WorkloadCard.vue'
import FacetChip from '@/components/FacetChip.vue'
import SortChip from '@/components/SortChip.vue'
import { makeWorkload } from '@/test/fixtures'
import { mountWithQuery } from '@/test/mountQuery'
import { routerAt, urlOf } from '@/test/router'
import { useShortcutContext, __resetShortcutContext } from '@/composables/useShortcutContext'
import { stubViewport } from '@/test/viewport'
import type { ListWorkloadsParams, Workload } from '@/api/workloads'

const response = vi.hoisted(() => ({
  items: [] as Workload[],
  total: 0,
  projects: [] as string[],
  groups: [] as string[],
  counts: { all: 0, needsAttention: 0, updatesAvailable: 0, releasesAvailable: 0 },
  facets: {
    types: [] as { value: string; count: number }[],
    projects: [] as { value: string; count: number }[],
    groups: [] as { value: string; count: number }[],
  },
}))

const listWorkloads = vi.hoisted(() => vi.fn())
const toastError = vi.hoisted(() => vi.fn())

vi.mock('@/composables/useToast', () => ({ useToast: () => ({ error: toastError, success: vi.fn() }) }))

vi.mock('@/api/workloads', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/workloads')>()),
  listWorkloads,
}))

// attach: the shortcut registrations are located by where they sit in the document, so a page that
// is never inserted into one answers no keys. Only the keyboard tests need it; the rest mount
// detached as they always have.
async function mountPage(attach = false, url = '/workloads') {
  return mountWithQuery(WorkloadsPage, {
    attach,
    plugins: [await routerAt(url)],
    // QuickFilters and FacetChip stay real: the filter bar is the page's whole filtering surface,
    // and a stub would let a control that never re-queries pass.
    stubs: {
      WorkloadCard: true,
      SkeletonCard: true,
      EmptyState: true,
      SearchInput: true,
    },
  })
}

function lastParams(): ListWorkloadsParams {
  return listWorkloads.mock.calls.at(-1)![0] as ListWorkloadsParams
}

// The quick-filter axis is plain DOM: one radio per value.
function chipByText(wrapper: Awaited<ReturnType<typeof mountPage>>, text: string) {
  return wrapper.findAll('[role="radio"]').find((b) => b.text().startsWith(text))!
}

// A facet's menu is rendered into a portal by the shared FacetChip, which has its own test for
// opening, keyboard handling and dismissal. What matters here is the page's half of the contract:
// choosing a value re-queries the server with it. So the choice is made through the component's
// model rather than by driving a menu this suite is not about.
function selectFacet(wrapper: Awaited<ReturnType<typeof mountPage>>, label: string, value: string) {
  const chip = wrapper.findAllComponents(FacetChip)
    .find((c) => (c.props() as { label: string }).label === label)

  return chip!.vm.$emit('update:modelValue', value)
}

// The facets are addressed by their label, which FacetChip reads out as "<label>: <value>".
const TYPE_FACET = 'Type'
const PROJECT_FACET = 'Project'
const GROUP_FACET = 'Group'

function facetShown(wrapper: Awaited<ReturnType<typeof mountPage>>, label: string): boolean {
  return wrapper.findAllComponents(FacetChip)
    .some((c) => (c.props() as { label: string }).label === label)
}

function facetOptionCounts(wrapper: Awaited<ReturnType<typeof mountPage>>, label: string) {
  const chip = wrapper.findAllComponents(FacetChip)
    .find((c) => (c.props() as { label: string }).label === label)
  const { options } = chip!.props() as { options: readonly { value: string; count?: number }[] }

  return options.map((option) => [option.value, option.count])
}

beforeEach(() => {
  __resetShortcutContext()
  response.items = []
  response.total = 0
  response.projects = []
  response.groups = []
  response.counts = { all: 0, needsAttention: 0, updatesAvailable: 0, releasesAvailable: 0 }
  response.facets = { types: [], projects: [], groups: [] }
  listWorkloads.mockReset()
  listWorkloads.mockImplementation(() => Promise.resolve({ ...response }))
})

// Filtering, counting and sorting all moved to the server when the page stopped fetching the first
// 200 services and calling that the cluster. These assert the page actually asks for what it shows,
// rather than narrowing a page it already holds.
describe('WorkloadsPage server-side filtering', () => {
  it('asks the server for the chip the URL names, including the pre-v0.6 spelling', async () => {
    await mountPage(false, '/workloads?filter=attention')
    await flushPromises()

    expect(lastParams().chip).toBe('needsAttention')
  })

  it('re-queries with the project when a project chip is selected', async () => {
    response.projects = ['media']
    response.items = [makeWorkload()]
    response.total = 1

    const wrapper = await mountPage()
    await flushPromises()

    expect(lastParams().project).toBeUndefined()

    selectFacet(wrapper, PROJECT_FACET, 'media')
    await flushPromises()

    expect(lastParams().project).toBe('media')
  })

  // The group row exists for the same reason the project row does: the list is paginated, so the
  // client cannot narrow by a label it was never sent, and the row is built from the server's whole
  // inventory rather than the loaded page.
  it('re-queries with the group when one is selected, and clears it when set back to all', async () => {
    response.groups = ['edge']
    response.items = [makeWorkload({ group: 'edge' })]
    response.total = 1

    const wrapper = await mountPage()
    await flushPromises()

    expect(lastParams().group).toBeUndefined()

    selectFacet(wrapper, GROUP_FACET, 'edge')
    await flushPromises()

    expect(lastParams().group).toBe('edge')

    // '' is the menu's own "All groups" entry — the facet undoes itself from inside rather than by
    // re-clicking the value, which is what a radio group offers.
    selectFacet(wrapper, GROUP_FACET, '')
    await flushPromises()

    expect(lastParams().group).toBeUndefined()
  })

  // No groups in the inventory means no menu: an empty picker is chrome that filters nothing.
  it('hides the group facet when nothing declares a group', async () => {
    response.items = [makeWorkload()]
    response.total = 1

    const wrapper = await mountPage()
    await flushPromises()

    expect(facetShown(wrapper, GROUP_FACET)).toBe(false)
  })

  it('re-queries with the type when a type chip is selected', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    selectFacet(wrapper, TYPE_FACET, 'compose')
    await flushPromises()

    expect(lastParams().type).toBe('compose')
  })

  // The counts describe the whole matching set. Deriving them from the page would understate every
  // tally the moment the set is larger than one page — the exact defect this endpoint replaced.
  it('shows the server chip counts and total, not the loaded page length', async () => {
    response.items = [makeWorkload()]
    response.total = 57
    response.counts = { all: 57, needsAttention: 4, updatesAvailable: 9, releasesAvailable: 6 }

    const wrapper = await mountPage()
    await flushPromises()

    expect(chipByText(wrapper, 'Needs attention').text()).toContain('4')
    expect(wrapper.find('.fb-count').text()).toContain('57')
  })

  // The facet menus count the whole matching set, which only the server can: the page holds one page.
  it('offers the facet values the server counted, types in their fixed order', async () => {
    response.groups = ['core', 'edge']
    response.facets = {
      types: [
        { value: 'compose', count: 2 },
        { value: 'swarm', count: 5 },
      ],
      projects: [],
      groups: [{ value: 'edge', count: 1 }],
    }

    const wrapper = await mountPage()
    await flushPromises()

    expect(facetOptionCounts(wrapper, TYPE_FACET)).toEqual([
      ['swarm', 5],
      ['compose', 2],
    ])
    expect(facetOptionCounts(wrapper, GROUP_FACET)).toEqual([['edge', 1]])
  })

  // Two chips, two questions: a same-reference digest Runhold can apply, and a newer version only
  // an IaC change can adopt. Reading one count into the other chip would offer an action for
  // workloads that have none.
  it('counts new releases apart from available updates', async () => {
    response.items = [makeWorkload()]
    response.total = 57
    response.counts = { all: 57, needsAttention: 4, updatesAvailable: 9, releasesAvailable: 6 }

    const wrapper = await mountPage()
    await flushPromises()

    expect(chipByText(wrapper, 'New releases').text()).toContain('6')
    expect(chipByText(wrapper, 'Updates available').text()).toContain('9')
  })

  // Each control is its own filter-bar item, as in the UI kit: a wrapper around the facets would
  // make them wrap to the next row as one block instead of one at a time.
  it('lays the filter controls flat in the bar, with a separator between axis and facets', async () => {
    response.items = [makeWorkload()]
    response.total = 1
    response.projects = ['shop']

    const wrapper = await mountPage()
    await flushPromises()

    const bar = wrapper.get('.filterbar').element
    const children = Array.from(bar.children)
    const axis = bar.querySelector('[role="radiogroup"]')!
    const sep = bar.querySelector('.fb-sep')!
    const facets = Array.from(bar.querySelectorAll('.facet-chip'))

    expect(facets.length).toBeGreaterThan(1)
    for (const el of [axis, sep, ...facets]) expect(el.parentElement).toBe(bar)
    expect(children.indexOf(axis)).toBeLessThan(children.indexOf(sep))
    expect(children.indexOf(sep)).toBeLessThan(children.indexOf(facets[0]!))
  })

  // The count is the server's over the whole matching set, so the filtered page has to be the
  // server's too — a client-side narrowing of the loaded page would show fewer cards than the chip
  // it was reached from claims.
  it('re-queries the server when the New releases chip is selected', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    expect(lastParams().chip).toBe('all')

    await chipByText(wrapper, 'New releases').trigger('click')
    await flushPromises()

    expect(lastParams().chip).toBe('newRelease')
  })

  it('asks the server for the New releases chip a URL names', async () => {
    await mountPage(false, '/workloads?filter=newRelease')
    await flushPromises()

    expect(lastParams().chip).toBe('newRelease')
  })

  // Load more must fetch the *next* page. Growing the limit instead would stop working at the
  // server's 500 clamp, leaving the button visible and re-rendering the same cards forever — the
  // truncation this page exists to remove, moved to a larger number.
  it('requests the next offset when loading more, at a fixed page size', async () => {
    response.items = [makeWorkload()]
    response.total = 200

    const wrapper = await mountPage()
    await flushPromises()

    const first = lastParams()
    expect(first.offset ?? 0).toBe(0)

    await wrapper.find('.loadmore__btn').trigger('click')
    await flushPromises()

    expect(lastParams().offset).toBe(response.items.length)
    expect(lastParams().limit).toBe(first.limit)
  })

  it('accumulates the pages it has loaded rather than replacing them', async () => {
    listWorkloads.mockImplementation((params: ListWorkloadsParams) =>
      Promise.resolve({
        items: [makeWorkload({ id: `svc-${params.offset ?? 0}`, name: `svc-${params.offset ?? 0}` })],
        total: 3,
        projects: [],
        counts: { all: 3, needsAttention: 0, updatesAvailable: 0, releasesAvailable: 0 },
      }),
    )

    const wrapper = await mountPage()
    await flushPromises()

    await wrapper.find('.loadmore__btn').trigger('click')
    await flushPromises()

    expect(wrapper.findAllComponents(WorkloadCard)).toHaveLength(2)
  })

  // A page that comes back empty ends the list whatever total says: the projection is recomputed
  // per request, so a shrinking inventory must not leave the button asking forever.
  it('stops offering more when a page comes back empty', async () => {
    let call = 0
    listWorkloads.mockImplementation(() => {
      call += 1

      return Promise.resolve({
        items: call === 1 ? [makeWorkload()] : [],
        total: 999,
        projects: [],
        counts: { all: 999, needsAttention: 0, updatesAvailable: 0, releasesAvailable: 0 },
      })
    })

    const wrapper = await mountPage()
    await flushPromises()

    await wrapper.find('.loadmore__btn').trigger('click')
    await flushPromises()

    expect(wrapper.find('.loadmore__btn').exists()).toBe(false)
  })

  it('offers no load-more once the page holds every match', async () => {
    response.items = [makeWorkload()]
    response.total = 1

    const wrapper = await mountPage()
    await flushPromises()

    expect(wrapper.find('.loadmore__btn').exists()).toBe(false)
  })
})

// Sort is server-side, like every other ordering of a paginated list, and it is order rather than
// narrowing: it never makes the bar dirty and Clear filters leaves it where the operator put it.
describe('WorkloadsPage sort', () => {
  it('asks for attention first by default', async () => {
    await mountPage()
    await flushPromises()

    expect(lastParams().sort).toBe('attention')
  })

  it('offers the four server orders', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    const { options } = wrapper.getComponent(SortChip).props() as { options: readonly { value: string }[] }
    expect(options.map((o) => o.value)).toEqual(['attention', 'name', 'project', 'lastAction'])
  })

  it('re-queries with the chosen order', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    wrapper.getComponent(SortChip).vm.$emit('update:modelValue', 'lastAction')
    await flushPromises()

    expect(lastParams().sort).toBe('lastAction')
    expect(wrapper.find('.fb-clear').exists()).toBe(false)
  })

  it('keeps the chosen order through Clear filters', async () => {
    response.projects = ['media']
    response.items = [makeWorkload()]
    response.total = 1

    const wrapper = await mountPage()
    await flushPromises()

    wrapper.getComponent(SortChip).vm.$emit('update:modelValue', 'project')
    selectFacet(wrapper, PROJECT_FACET, 'media')
    await flushPromises()

    await wrapper.get('.fb-clear').trigger('click')
    await flushPromises()

    expect(lastParams().project).toBeUndefined()
    expect(lastParams().sort).toBe('project')
  })
})

describe('WorkloadsPage card grid', () => {
  // One flat grid in the server's order, as in the UI kit: no per-project sections.
  it('renders every workload in one grid with no section headings', async () => {
    response.items = [
      makeWorkload({ id: 'svc-1', name: 'api', type: 'swarm' }),
      makeWorkload({ id: 'cmp_a', name: 'web', type: 'compose', project: 'media' }),
      makeWorkload({ id: 'cmp_b', name: 'db', type: 'compose', project: 'media' }),
    ]
    response.total = 3
    response.projects = ['media']

    const wrapper = await mountPage()
    await flushPromises()

    expect(wrapper.findAll('.cardgrid')).toHaveLength(1)
    expect(wrapper.find('h2').exists()).toBe(false)
    expect(wrapper.findAllComponents(WorkloadCard).map((c) => (c.props('workload') as Workload).id))
      .toEqual(['svc-1', 'cmp_a', 'cmp_b'])
  })
})

// The page is a list, so it answers j/k/Enter (docs/features/ui/keyboard-shortcuts.md). The rows it
// registers are the ones on screen, in reading order.
describe('WorkloadsPage keyboard list navigation', () => {
  it('walks the rendered cards in reading order', async () => {
    response.items = [
      makeWorkload({ id: 'svc-b', name: 'beta', project: 'media' }),
      makeWorkload({ id: 'svc-a', name: 'alpha', project: null }),
    ]
    response.total = 2

    await mountPage(true)
    await flushPromises()

    const { moveFocus } = useShortcutContext()

    expect(moveFocus(1)).toBe(true)
    await nextTick()
    await nextTick()
    expect(document.activeElement?.getAttribute('data-shortcut-row')).toBe('svc-b')

    moveFocus(1)
    await nextTick()
    await nextTick()
    expect(document.activeElement?.getAttribute('data-shortcut-row')).toBe('svc-a')
  })

  // The card is a role="button" and owns Enter: it navigates itself. The page registers no opener,
  // so nothing here can send the operator somewhere the card would not have.
  it('leaves Enter to the focused card', async () => {
    response.items = [makeWorkload()]
    response.total = 1

    const wrapper = await mountPage(true)
    await flushPromises()

    const { moveFocus, openFocused } = useShortcutContext()
    moveFocus(1)

    expect(openFocused()).toBe(false)
    await flushPromises()
    expect(wrapper.vm.$router.currentRoute.value.fullPath).toBe('/workloads')
  })

  // QA-50: a card focused with j/k answers the letters its detail page does, and each goes where the
  // palette's command for it goes.
  it('opens the focused card\'s logs on its detail page with L', async () => {
    response.items = [makeWorkload({ id: 'svc-a', name: 'alpha' })]
    response.total = 1

    const wrapper = await mountPage(true)
    await flushPromises()

    const shortcuts = useShortcutContext()
    shortcuts.moveFocus(1)
    await nextTick()

    expect(shortcuts.activeContext()).toMatchObject({ entityType: 'workload', actionKeys: ['L', 'T', 'I', 'R', 'X'] })
    expect(shortcuts.runAction('L')).toBe(true)
    await flushPromises()
    expect(wrapper.vm.$router.currentRoute.value.fullPath).toBe('/workloads/svc-a?runtime=logs')
  })

  // The signed-out test session is no admin: Restart is the card's blocked action, and R says so.
  it('answers R on a card the viewer may not restart with the reason', async () => {
    toastError.mockClear()
    response.items = [makeWorkload({ id: 'svc-a', name: 'alpha' })]
    response.total = 1

    const wrapper = await mountPage(true)
    await flushPromises()

    const shortcuts = useShortcutContext()
    shortcuts.moveFocus(1)
    await nextTick()
    shortcuts.runAction('R')
    await flushPromises()

    expect(toastError).toHaveBeenCalledExactlyOnceWith('Admin role required')
    expect(wrapper.vm.$router.currentRoute.value.fullPath).toBe('/workloads')
  })

  // The detail page refuses an instance-scoped action on a workload with several containers, and
  // drops a deep link it refuses without a word: the letter has to say so before going anywhere.
  it('answers L on a multi-container Compose card with the instance rows\' reason', async () => {
    toastError.mockClear()
    response.items = [makeWorkload({ id: 'cmp_web', name: 'web', type: 'compose', replicasDesired: 2, replicasRunning: 2 })]
    response.total = 1

    const wrapper = await mountPage(true)
    await flushPromises()

    const shortcuts = useShortcutContext()
    shortcuts.moveFocus(1)
    await nextTick()
    shortcuts.runAction('L')
    shortcuts.runAction('I')
    await flushPromises()

    expect(toastError.mock.calls).toEqual([
      ['Open this from an instance in the Instances section'],
      ['Open an instance from the Instances section, then Inspect there'],
    ])
    expect(wrapper.vm.$router.currentRoute.value.fullPath).toBe('/workloads')
  })

  it('opens a single-container Compose card\'s logs on its detail page', async () => {
    response.items = [makeWorkload({ id: 'cmp_web', name: 'web', type: 'compose', replicasDesired: 1, replicasRunning: 1 })]
    response.total = 1

    const wrapper = await mountPage(true)
    await flushPromises()

    const shortcuts = useShortcutContext()
    shortcuts.moveFocus(1)
    await nextTick()
    shortcuts.runAction('L')
    await flushPromises()

    expect(wrapper.vm.$router.currentRoute.value.fullPath).toBe('/workloads/cmp_web?runtime=logs')
  })

  it('stops answering once the page is gone', async () => {
    response.items = [makeWorkload()]
    response.total = 1

    const wrapper = await mountPage(true)
    await flushPromises()

    wrapper.unmount()

    expect(useShortcutContext().moveFocus(1)).toBe(false)
  })
})

// viewports.md: on a phone the filters collapse into a bottom sheet behind a "Filters (n)" button.
// The count is what tells an operator why the list is short.
describe('WorkloadsPage filter sheet', () => {
  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('leaves the chips in the filter bar on a wide viewport', async () => {
    stubViewport(false)

    const wrapper = await mountPage()
    await flushPromises()

    expect(wrapper.findAll('[role="radio"]').length).toBeGreaterThan(0)
    expect(wrapper.findAllComponents(FacetChip).length).toBeGreaterThan(0)
    expect(wrapper.text()).not.toContain('Filters')
  })

  it('counts every filter it holds, and only those', async () => {
    stubViewport(true)
    const wrapper = await mountPage(false, '/workloads?filter=needsAttention')
    await flushPromises()

    // The status chip the URL named. Search is not counted: it stays visible beside the button.
    expect(wrapper.get('.filtersheet__trigger').text()).toContain('Filters (1)')

    await wrapper.get('.filtersheet__trigger').trigger('click')
    await flushPromises()

    // Type is the second filter the sheet holds.
    selectFacet(wrapper, TYPE_FACET, 'compose')
    await flushPromises()

    expect(wrapper.get('.filtersheet__trigger').text()).toContain('Filters (2)')
  })
})

// Search, chip, facets and sort live in the URL (navigation.md), so Back, reload and a shared link
// restore the view.
describe('WorkloadsPage URL state', () => {
  it('restores every control from the URL, searching from the very first request', async () => {
    response.projects = ['media']
    response.groups = ['edge']

    const wrapper = await mountPage(
      false,
      '/workloads?q=api&filter=updatesAvailable&type=compose&project=media&group=edge&sort=name',
    )
    await flushPromises()

    // No unfiltered request first: the debounced search starts at what the URL restored.
    expect(listWorkloads.mock.calls[0]![0]).toMatchObject({
      search: 'api',
      chip: 'updatesAvailable',
      type: 'compose',
      project: 'media',
      group: 'edge',
      sort: 'name',
    })
    expect(wrapper.find('.fb-clear').exists()).toBe(true)
  })

  it('writes the chip, a facet and the sort back to the URL, omitting defaults', async () => {
    const wrapper = await mountPage()
    await flushPromises()

    await chipByText(wrapper, 'Needs attention').trigger('click')
    selectFacet(wrapper, TYPE_FACET, 'swarm')
    wrapper.getComponent(SortChip).vm.$emit('update:modelValue', 'name')
    await flushPromises()

    expect(urlOf(wrapper.vm.$router)).toBe('/workloads?filter=needsAttention&type=swarm&sort=name')

    await wrapper.get('.fb-clear').trigger('click')
    await flushPromises()

    expect(urlOf(wrapper.vm.$router)).toBe('/workloads?sort=name')
  })

  // A project that is gone, or a URL naming one this inventory never had: the chip keeps naming it,
  // even with no project left to offer, so the list is never narrowed for a reason it does not show.
  it('shows a project the menu no longer offers as itself', async () => {
    const wrapper = await mountPage(false, '/workloads?project=gone')
    await flushPromises()

    expect(lastParams().project).toBe('gone')
    const chip = wrapper.findAllComponents(FacetChip)
      .find((c) => (c.props() as { label: string }).label === PROJECT_FACET)
    expect(chip?.get('.facet-chip').text()).toContain('gone')
  })
})
