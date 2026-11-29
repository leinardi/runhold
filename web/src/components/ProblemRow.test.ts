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
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { CircleX } from '@lucide/vue'
import ProblemRow from './ProblemRow.vue'
import { mountWithI18n } from '@/test/mount'
import type { DisplayProblem } from '@/composables/useProblems'

const NOW = Date.parse('2026-06-03T14:05:00Z')

function problem(overrides: Partial<DisplayProblem> = {}): DisplayProblem {
  return {
    id: 'p1',
    icon: CircleX,
    severity: 'danger',
    title: 'helios',
    detail: 'agent offline',
    kind: 'Agent offline',
    since: null,
    lastContact: false,
    navigate: vi.fn(),
    ...overrides,
  }
}

describe('ProblemRow', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(NOW)
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  // ui/dashboard.md: the API keeps timestamps out of detail, so the row appends when the problem
  // started; an offline agent's is its last contact.
  it('names an offline agent\'s since as its last contact', () => {
    const wrapper = mountWithI18n(ProblemRow, {
      props: { problem: problem({ since: '2026-06-03T13:59:00Z', lastContact: true }) },
    })

    expect(wrapper.find('.prob-main__dt').text()).toBe('agent offline · last contact 6m ago')
    expect(wrapper.find('.prob-main__dt').attributes('title')).toContain('2026')
  })

  it('appends any other problem\'s since as its age', () => {
    const wrapper = mountWithI18n(ProblemRow, {
      props: { problem: problem({ detail: '1 target failed', since: '2026-06-03T04:05:00Z' }) },
    })

    expect(wrapper.find('.prob-main__dt').text()).toBe('1 target failed · 10h ago')
  })

  // QA-151: a registry's refusal names the access it wanted in the token grammar, and the row
  // shows the server's sentence as it came.
  it('shows a registry-auth detail with its token scope as written', () => {
    const detail = 'GET https://reg.example/v2/library/herdquay/manifests/1: UNAUTHORIZED: '
      + 'authentication required; repository:library/herdquay:pull'
    const wrapper = mountWithI18n(ProblemRow, { props: { problem: problem({ kind: 'Registry auth failed', detail }) } })

    expect(wrapper.find('.prob-main__dt').text()).toBe(detail)
    expect(wrapper.text()).not.toContain('map[')
  })

  it('shows the detail alone when the problem carries no since', () => {
    const wrapper = mountWithI18n(ProblemRow, { props: { problem: problem() } })

    expect(wrapper.find('.prob-main__dt').text()).toBe('agent offline')
    expect(wrapper.find('.prob-main__dt').attributes('title')).toBeUndefined()
  })

  it('goes where the problem points when clicked', async () => {
    const row = problem()
    const wrapper = mountWithI18n(ProblemRow, { props: { problem: row } })

    await wrapper.get('button').trigger('click')

    expect(row.navigate).toHaveBeenCalledOnce()
  })

  // A row with nowhere this reader may go (a viewer's nodeless agent) is text, not a dead button.
  it('renders a row with no destination as plain text', () => {
    const wrapper = mountWithI18n(ProblemRow, { props: { problem: problem({ navigate: null }) } })

    expect(wrapper.find('button').exists()).toBe(false)
    expect(wrapper.get('.prob-row').classes()).toContain('prob-row--static')
    expect(wrapper.find('.prob-row__chevron').exists()).toBe(false)
  })
})

// jsdom applies no stylesheet, so these rules are pinned by their source.
describe('ProblemRow styles', () => {
  const source = readFileSync(resolve(process.cwd(), 'src/components/ProblemRow.vue'), 'utf8')

  // QA-116: an ellipsised title on a phone hid which object a problem is about.
  it('wraps the title instead of ellipsising it', () => {
    const name = /\.prob-main__nm \{([^}]*)\}/.exec(source)?.[1] ?? ''
    expect(name).toContain('overflow-wrap: anywhere')
    expect(name).not.toContain('ellipsis')
    expect(name).not.toContain('nowrap')
  })

  // QA-148: an unbreakable URL in the detail ran under the kind tag on a phone.
  it('wraps the detail anywhere', () => {
    const detail = /\.prob-main__dt \{([^}]*)\}/.exec(source)?.[1] ?? ''
    expect(detail).toContain('overflow-wrap: anywhere')
  })

  // QA-110: a problem row's height follows the density setting.
  it('pads the row by the density token', () => {
    expect(source).toMatch(/\.prob-row \{[^}]*padding: calc\(var\(--density-cell-padding-y\)/)
  })
})
