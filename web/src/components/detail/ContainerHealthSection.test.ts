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
import { flushPromises } from '@vue/test-utils'
import ContainerHealthSection from './ContainerHealthSection.vue'
import { mountWithQuery } from '@/test/mountQuery'

const mocks = vi.hoisted(() => ({ getContainerHealth: vi.fn() }))

vi.mock('@/api/containers', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/containers')>()),
  getContainerHealth: mocks.getContainerHealth,
}))

const probe = (exitCode: number, output: string, truncated = false) => ({
  start: '2026-11-29T10:00:00Z', end: '2026-11-29T10:00:01Z', exitCode, output, truncated,
})

describe('ContainerHealthSection', () => {
  beforeEach(() => mocks.getContainerHealth.mockReset())

  // QA-133: each read is an agent round trip, so nothing is fetched until the operator asks.
  it('reads nothing from the node until it is opened', async () => {
    mocks.getContainerHealth.mockResolvedValue({ status: 'unhealthy', failingStreak: 1, probes: [] })
    const wrapper = mountWithQuery(ContainerHealthSection, { props: { containerId: 'c1' } })
    await flushPromises()

    expect(mocks.getContainerHealth).not.toHaveBeenCalled()
    expect(wrapper.find('button').attributes('aria-expanded')).toBe('false')
    expect(wrapper.find('#container-health-probes').exists()).toBe(false)
  })

  it('shows the last probes, newest first, with their exit code and output once opened', async () => {
    mocks.getContainerHealth.mockResolvedValue({
      status: 'unhealthy',
      failingStreak: 2,
      probes: [probe(0, 'ok'), probe(1, 'connection refused', true)],
    })
    const wrapper = mountWithQuery(ContainerHealthSection, { props: { containerId: 'c1' } })
    await wrapper.find('button').trigger('click')
    await flushPromises()

    expect(mocks.getContainerHealth).toHaveBeenCalledWith('c1', expect.anything())
    expect(wrapper.find('button').attributes('aria-expanded')).toBe('true')
    const items = wrapper.findAll('.hc-probe')
    expect(items).toHaveLength(2)
    expect(items[0]!.find('.hc-exit').text()).toBe('exit 1')
    expect(items[0]!.find('pre').text()).toBe('connection refused')
    expect(items[0]!.find('.hc-cut').exists()).toBe(true)
    expect(items[1]!.find('.hc-exit').text()).toBe('exit 0')
    expect(items[1]!.find('.hc-cut').exists()).toBe(false)
  })

  it('says no probe has run when the log is empty', async () => {
    mocks.getContainerHealth.mockResolvedValue({ status: 'starting', failingStreak: 0, probes: [] })
    const wrapper = mountWithQuery(ContainerHealthSection, { props: { containerId: 'c1' } })
    await wrapper.find('button').trigger('click')
    await flushPromises()

    expect(wrapper.find('.hc-note').text()).toBe('No probe has run yet.')
  })

  it('says the probes could not be read when the node does not answer', async () => {
    mocks.getContainerHealth.mockRejectedValueOnce(new Error('no agent'))
    const wrapper = mountWithQuery(ContainerHealthSection, { props: { containerId: 'c1' } })
    await wrapper.find('button').trigger('click')
    await flushPromises()

    expect(wrapper.find('[role="alert"]').text()).toBe('The probes could not be read from the node.')
  })
})
