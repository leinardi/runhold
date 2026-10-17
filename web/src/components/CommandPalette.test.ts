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
})
