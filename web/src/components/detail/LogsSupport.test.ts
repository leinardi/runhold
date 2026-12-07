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
import { mount } from '@vue/test-utils'
import LogsSupport from './LogsSupport.vue'
import { makeTestI18n } from '@/test/i18n'

function mountLogs(props: Record<string, unknown>) {
  return mount(LogsSupport, { props, global: { plugins: [makeTestI18n()] } })
}

describe('LogsSupport availability', () => {
  // Vue casts an absent Boolean-typed prop to false, so `available` defaulting to false made every
  // caller — none of them passes it — report "Unsupported" for a driver nobody had looked up yet,
  // and hid the logs button behind a claim the page had no evidence for.
  it('reports unknown, not unsupported, when nothing says whether logs work', () => {
    const wrapper = mountLogs({ driver: null })

    expect(wrapper.find('.ls-no').exists()).toBe(false)
    expect(wrapper.find('.ls-yes').exists()).toBe(false)
    expect(wrapper.find('.ls-open').exists()).toBe(true)
  })

  it('names its rows as the spec does', () => {
    expect(mountLogs({ driver: 'json-file' }).findAll('.ls-k').map((k) => k.text()))
      .toEqual(['Logging driver', 'Docker API log reads'])
  })

  it('reports a supported driver as available', () => {
    expect(mountLogs({ driver: 'json-file', available: true }).find('.ls-yes').exists()).toBe(true)
  })

  it('reports a driver that cannot stream as unsupported, with no logs button', () => {
    const wrapper = mountLogs({ driver: 'none', available: false })

    expect(wrapper.find('.ls-no').exists()).toBe(true)
    expect(wrapper.find('.ls-open').exists()).toBe(false)
  })

  // error-empty-loading-states.md, logs: the driver is a configuration of the container, not a
  // Runhold failure, and the fix is in IaC.
  // A plugin with its cache disabled may read its own logs back: only the read can tell, so the
  // caller's null must not fall back to a guess from the driver's name.
  it('keeps the caller\'s unknown unknown, with the logs button offered', () => {
    const wrapper = mountLogs({ driver: 'loki', available: null })

    expect(wrapper.find('.ls-yes').exists()).toBe(false)
    expect(wrapper.find('.ls-no').exists()).toBe(false)
    expect(wrapper.find('.ls-open').exists()).toBe(true)
  })

  it('explains an unsupported driver as configuration, not a Runhold failure', () => {
    const wrapper = mountLogs({ driver: 'syslog', available: false })

    expect(wrapper.get('.ls-no').text()).toBe('Not supported by this driver')
    expect(wrapper.get('.ls-note .mono').text()).toBe('syslog')
    expect(wrapper.get('.ls-note').text()).toBe(
      'The syslog driver doesn\'t expose container logs to the Docker API. Historical lines may be rotated or '
      + 'shipped elsewhere — switch the driver in your IaC to read logs here. This is not a Runhold failure.',
    )
  })

  // The console draws Open logs as a secondary action button, as the other detail actions are,
  // not as a link across the column.
  it('offers Open logs as a secondary action button', async () => {
    const wrapper = mountLogs({ driver: 'json-file', available: true })
    const button = wrapper.get('button.ls-open')

    expect(button.text()).toBe('Open logs')
    expect(button.classes()).toContain('act-btn')
    expect(button.find('svg').exists()).toBe(true)

    await button.trigger('click')
    expect(wrapper.emitted('open-logs')).toHaveLength(1)
  })

  it('offers no logs button while blocked', () => {
    expect(mountLogs({ driver: 'json-file', blocked: true }).find('.ls-open').exists()).toBe(false)
  })
})
