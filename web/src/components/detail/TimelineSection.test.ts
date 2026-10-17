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

import { describe, it, expect } from 'vitest'

import TimelineSection from './TimelineSection.vue'
import type { components } from '@/api/types.gen'
import { mountWithI18n } from '@/test/mount'

type TimelineEntry = components['schemas']['ServiceTimelineList']['items'][number]

function entry(overrides: Partial<TimelineEntry> = {}): TimelineEntry {
  return {
    id: 'audit:op-1',
    at: '2026-01-02T15:04:50Z',
    source: 'audit',
    kind: 'ok',
    action: 'service.restart',
    summary: 'roberto',
    ...overrides,
  } as TimelineEntry
}

function mountTimeline(entries: TimelineEntry[]) {
  return mountWithI18n(TimelineSection, {
    props: { timelineEntries: entries, timelinePending: false, timelineErrored: false },
  })
}

describe('TimelineSection', () => {
  // The same phrase the Activity list renders, from the same field and the same formatter. A
  // second English sentence built server-side could not be translated and would drift from this
  // one.
  it('renders the outcome phrase for an audit entry', () => {
    const wrapper = mountTimeline([
      entry({
        outcome: {
          kind: 'lifecycle',
          lifecycle: { op: 'restart', objectKind: 'service', mode: 'rolling' },
        } as TimelineEntry['outcome'],
      }),
    ])

    expect(wrapper.text()).toContain('rolling restart')
  })

  // The same code means two different things, and only the entry's result says which. An operator
  // reading the timeline of an incident must see the same wording Activity gave them: "it failed"
  // and "nobody knows whether it happened" are not interchangeable.
  it.each([
    ['failure', 'danger', 'timed out', 'timed out — outcome unknown'],
    ['indeterminate', 'info', 'timed out — outcome unknown', ''],
  ])('renders a %s timeout as its own wording', (result, kind, expected, notExpected) => {
    const wrapper = mountTimeline([
      entry({
        kind: kind as TimelineEntry['kind'],
        result: result as TimelineEntry['result'],
        outcome: { kind: 'error', error: { code: 'timeout' } } as TimelineEntry['outcome'],
      }),
    ])

    const text = wrapper.text()
    expect(text).toContain(expected)

    if (notExpected) expect(text).not.toContain(notExpected)
  })

  // Every other lane — task transitions, Docker events, rollout milestones — carries no outcome,
  // and its summary is still the only detail it has.
  it('leaves an entry with no outcome showing its summary', () => {
    const wrapper = mountTimeline([
      entry({ source: 'task', action: 'failed', summary: 'task exited with code 1', outcome: undefined }),
    ])

    expect(wrapper.text()).toContain('task exited with code 1')
  })

  // The server drops a rollout message that only restates the state (QA-49), so a completed rollout
  // reads as its label alone rather than "Update completed · update completed".
  it('reads a rollout milestone with no summary as its label alone', () => {
    const wrapper = mountTimeline([
      entry({ source: 'swarm', kind: 'ok', action: 'completed', summary: '', outcome: undefined }),
    ])

    const row = wrapper.get('.tx').text()
    expect(row).toContain('Update completed')
    expect(row).not.toContain('·')
  })

  // A token is humanized; a sentence is left as written, so a task name keeps its dot.
  it.each([
    ['service.image_digest_refresh', 'service image digest refresh'],
    ['Task traefik.2 rejected on pollux', 'Task traefik.2 rejected on pollux'],
  ])('labels the action %s as "%s"', (action, label) => {
    const wrapper = mountTimeline([entry({ source: 'task', action, summary: undefined, outcome: undefined })])

    expect(wrapper.find('.tx').text()).toContain(label)
  })
})
