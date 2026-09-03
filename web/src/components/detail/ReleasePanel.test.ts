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

import { describe, expect, it } from 'vitest'
import { mount } from '@vue/test-utils'
import ReleasePanel from './ReleasePanel.vue'
import { makeTestI18n } from '@/test/i18n'

function mountPanel(release?: unknown) {
  return mount(ReleasePanel, {
    props: { release } as never,
    global: { plugins: [makeTestI18n()] },
  })
}

describe('ReleasePanel', () => {
  it('lists candidates newest-first as the API sent them', () => {
    const wrapper = mountPanel({
      status: 'minor-available',
      runningTag: '1.2.3',
      candidates: [
        { tag: '1.3.0', kind: 'minor' },
        { tag: '1.2.4', kind: 'patch' },
      ],
    })

    expect(wrapper.findAll('.pill.release').map(chip => chip.text())).toEqual([
      '1.3.0 available',
      '1.2.4 available',
    ])
    expect(wrapper.text()).toContain('Newer release visible')
  })

  // The API keys a release row by image reference and overrides only the status for a target whose
  // policy turned detection off, so the row it shares with a checked target still carries versions.
  // Rendering them would answer a question this workload asked not to be asked.
  it('shows no versions to a target that turned detection off', () => {
    const wrapper = mountPanel({
      status: 'disabled',
      runningTag: '1.2.3',
      candidates: [{ tag: '2.0.0', kind: 'major' }],
    })

    expect(wrapper.findAll('.pill.release')).toHaveLength(0)
    expect(wrapper.text()).toContain('Release detection is turned off for this workload by policy.')
    expect(wrapper.text()).not.toContain('2.0.0')
  })

  // The heading asserts a newer release is visible. A state with nothing newer says so instead —
  // a heading followed by its own contradiction is worse than no heading.
  it.each([
    ['none', 'The repository publishes nothing newer than the running tag.'],
    ['digest-pinned', 'The reference names a digest and no tag, so there is no version to compare.'],
  ])('states %s without claiming a release is visible', (status, note) => {
    const wrapper = mountPanel({ status, runningTag: '1.2.3', candidates: [] })

    expect(wrapper.text()).toContain(note)
    expect(wrapper.text()).not.toContain('Newer release visible')
  })

  // A status this build has no message for is reachable: the browser can outlive a controller
  // upgrade. An empty heading over empty space is not an answer, so nothing renders at all.
  it.each([
    ['no release at all', undefined],
    ['a status this build does not know', { status: 'quantum-available', runningTag: '1.2.3', candidates: [] }],
  ])('renders nothing for %s', (_name, release) => {
    const wrapper = mountPanel(release)

    expect(wrapper.find('.release-panel').exists()).toBe(false)
  })
})
