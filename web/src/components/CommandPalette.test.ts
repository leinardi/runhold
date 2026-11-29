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

import { readFileSync } from 'node:fs'
import { resolve } from 'node:path'
import { afterEach, describe, expect, it, vi } from 'vitest'
import { computed } from 'vue'
import { flushPromises } from '@vue/test-utils'
import { Box } from '@lucide/vue'
import CommandPalette from './CommandPalette.vue'
import { useCommandPalette } from '@/composables/useCommandPalette'
import type { CommandCandidate } from '@/composables/useCommandRegistry'
import { mountWithI18n } from '@/test/mount'

const mocks = vi.hoisted(() => ({ push: vi.fn(), candidates: [] as CommandCandidate[] }))

vi.mock('vue-router', () => ({ useRouter: () => ({ push: mocks.push }) }))

vi.mock('@/composables/useCommandRegistry', () => ({
  useCommandRegistry: () => ({ candidates: computed(() => mocks.candidates) }),
}))

function candidate(id: string, group: CommandCandidate['group'], label: string): CommandCandidate {
  return { id, group, label, icon: Box, route: `/${id}` }
}

async function openWith(query: string) {
  const wrapper = mountWithI18n(CommandPalette, { attach: true })
  useCommandPalette().open()
  await flushPromises()
  const input = document.querySelector<HTMLInputElement>('#pal-input')!
  input.value = query
  input.dispatchEvent(new Event('input'))
  await flushPromises()

  return { wrapper, input }
}

function shownLabels(): string[] {
  return Array.from(document.querySelectorAll('.pal-item .pl')).map((el) => el.textContent ?? '')
}

describe('CommandPalette', () => {
  afterEach(() => {
    useCommandPalette().close()
    mocks.push.mockClear()
  })

  // Words in any order (QA-17): the label reads "Logs — rhlab_bash", the operator types it the other
  // way round.
  it('matches a query by its words, in any order', async () => {
    mocks.candidates = [
      candidate('logs', 'actions', 'Logs — rhlab_bash'),
      candidate('restart', 'actions', 'Restart rhlab_bash'),
    ]
    await openWith('rhlab_bash logs')

    expect(shownLabels()).toEqual(['Logs — rhlab_bash'])
  })

  // The ranking picks which matches are kept; the list on screen stays in group order, and Enter runs
  // the row that is highlighted there, not the best-ranked one hidden further down.
  it('shows matches in group order and runs the highlighted one on Enter', async () => {
    mocks.candidates = [
      candidate('goto-api-docs', 'goto', 'Go to the api docs'),
      candidate('workload-api', 'workloads', 'api'),
    ]
    const { input } = await openWith('api')

    expect(shownLabels()).toEqual(['Go to the api docs', 'api'])

    input.dispatchEvent(new KeyboardEvent('keydown', { key: 'Enter', bubbles: true }))
    await flushPromises()

    expect(mocks.push).toHaveBeenCalledExactlyOnceWith('/goto-api-docs')
  })

  it('keeps no more than nine results', async () => {
    mocks.candidates = Array.from({ length: 12 }, (_, i) => candidate(`w${i}`, 'workloads', `web-${i}`))
    await openWith('web')

    expect(shownLabels()).toHaveLength(9)
  })

  // QA-107: on a phone the palette is a full-screen sheet over the backdrop, so a touch user needs
  // a way out that is not Esc — above all when the query matches nothing and there is no row to
  // pick. Close dismisses it and hands focus back to whatever opened it, as Esc does.
  it('closes from its Close button with nothing matched, and returns focus to the opener', async () => {
    mocks.candidates = [candidate('workload-api', 'workloads', 'api')]
    const opener = document.createElement('button')
    document.body.appendChild(opener)
    opener.focus()
    await openWith('zzz-matches-nothing')
    expect(shownLabels()).toEqual([])

    const close = document.querySelector<HTMLButtonElement>('button.pal-close')!
    expect(close.getAttribute('aria-label')).toBe('Close command palette')
    close.click()
    await flushPromises()

    expect(useCommandPalette().isOpen.value).toBe(false)
    expect(document.querySelector('.palette')).toBeNull()
    expect(document.activeElement).toBe(opener)
    opener.remove()
  })

  // Enter on a focused Close closes the palette; it never runs the highlighted command instead.
  it('closes on Enter from Close without running the highlighted command', async () => {
    mocks.candidates = [candidate('workload-api', 'workloads', 'api')]
    await openWith('api')
    expect(shownLabels()).toEqual(['api'])

    const close = document.querySelector<HTMLButtonElement>('button.pal-close')!
    close.focus()
    const enter = new KeyboardEvent('keydown', { key: 'Enter', bubbles: true, cancelable: true })
    close.dispatchEvent(enter)
    // jsdom does not turn Enter on a button into a click; a browser does, unless it was prevented.
    if (!enter.defaultPrevented) close.click()
    await flushPromises()

    expect(mocks.push).not.toHaveBeenCalled()
    expect(useCommandPalette().isOpen.value).toBe(false)
  })
})

// QA-107: jsdom applies no stylesheet, so the phone sheet is pinned by its rules (measured in
// Chromium at 390 px when written).
describe('CommandPalette phone sheet', () => {
  const css = readFileSync(resolve(process.cwd(), 'src/styles/palette.css'), 'utf8')
  const phone = css.slice(css.indexOf('@media (max-width: 768px)'))

  it('fills the screen with no radius and no top offset', () => {
    expect(phone).toMatch(/\.palette \{[^}]*top: 0;[^}]*width: 100%;[^}]*max-width: 100%;[^}]*height: 100%;[^}]*border-radius: 0;/)
  })

  it('hides the key hints but keeps the Close button and its 44px target', () => {
    expect(phone).toMatch(/\.pal-input > kbd,\s*\.pal-foot \.pal-kbd-hint \{\s*display: none;/)
    expect(phone).toMatch(/\.pal-close \{\s*display: inline-flex;/)
    expect(css).toMatch(/\.pal-close \{[^}]*min-width: 44px;[^}]*min-height: 44px;/)
  })
})

// QA-153: a palette closed without running anything gives focus back to where it was.
describe('CommandPalette focus return', () => {
  let fixture: HTMLElement | null = null
  let mounted: { unmount: () => void } | null = null
  afterEach(() => {
    useCommandPalette().close()
    mounted?.unmount()
    fixture?.remove()
    mounted = null
    fixture = null
  })

  function page(markup: string) {
    fixture = document.createElement('div')
    fixture.innerHTML = markup
    document.body.appendChild(fixture)
  }

  async function closeWithEscape() {
    document.querySelector<HTMLInputElement>('#pal-input')!
      .dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape', bubbles: true }))
    await flushPromises()
    await new Promise((resolve) => setTimeout(resolve, 0))
    await flushPromises()
  }

  it('goes back to the control focused before Ctrl+K', async () => {
    page('<main><h1>Workloads</h1><button id="filter">Filter</button></main>')
    document.getElementById('filter')!.focus()
    mocks.candidates = []
    mounted = (await openWith('')).wrapper

    await closeWithEscape()

    expect(document.activeElement).toBe(document.getElementById('filter'))
  })

  it("goes to the page's heading when nothing was focused before Ctrl+K", async () => {
    page('<main><h1 id="heading">Workloads</h1></main>')
    ;(document.activeElement as HTMLElement | null)?.blur()
    mocks.candidates = []
    mounted = (await openWith('')).wrapper

    await closeWithEscape()

    expect(document.activeElement).toBe(document.getElementById('heading'))
  })

  it("goes to the page's heading when that control has gone", async () => {
    page('<main><h1 id="heading">Workloads</h1><button id="filter">Filter</button></main>')
    document.getElementById('filter')!.focus()
    mocks.candidates = []
    mounted = (await openWith('')).wrapper
    document.getElementById('filter')!.remove()

    await closeWithEscape()

    expect(document.activeElement).toBe(document.getElementById('heading'))
  })
})
