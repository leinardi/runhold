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
import { flushPromises, mount } from '@vue/test-utils'
import RuntimeDrawer from './RuntimeDrawer.vue'
import type { LogLine } from '@/api/logs'
import { makeTestI18n } from '@/test/i18n'

const logMocks = vi.hoisted(() => ({
  onEnd: null as (() => void) | null,
  onLines: null as ((lines: LogLine[]) => void) | null,
  startContainerLogs: vi.fn().mockResolvedValue({ streamId: 'stream-1' }),
  startServiceLogs: vi.fn().mockResolvedValue({ streamId: 'stream-service' }),
  stopLogStream: vi.fn().mockResolvedValue(undefined),
  unsubscribe: vi.fn(),
}))

vi.mock('@/api/logs', () => ({
  startContainerLogs: logMocks.startContainerLogs,
  startServiceLogs: logMocks.startServiceLogs,
  stopLogStream: logMocks.stopLogStream,
}))

vi.mock('@/api/logEvents', () => ({
  subscribeLogStream: vi.fn((_streamId: string, lines: (value: LogLine[]) => void, end: () => void) => {
    logMocks.onLines = lines
    logMocks.onEnd = end
    return logMocks.unsubscribe
  }),
}))

vi.mock('@/api/containers', () => ({
  inspectContainer: vi.fn().mockResolvedValue({ Id: 'ctr-1' }),
}))

vi.mock('@/api/services', () => ({
  inspectService: vi.fn().mockResolvedValue({ ID: 'svc-1' }),
}))

vi.mock('reka-ui', () => {
  const passThrough = { template: '<div><slot /></div>' }
  return {
    DialogContent: passThrough,
    DialogOverlay: passThrough,
    DialogPortal: passThrough,
    DialogRoot: passThrough,
    DialogTitle: passThrough,
  }
})

const globalStubs = { RangePicker: true }

function resetMocks() {
  logMocks.startContainerLogs.mockClear()
  logMocks.startServiceLogs.mockClear()
  logMocks.stopLogStream.mockClear()
  logMocks.unsubscribe.mockClear()
  logMocks.onLines = null
  logMocks.onEnd = null
}

describe('RuntimeDrawer logs', () => {
  it('starts, renders, and stops a container log stream', async () => {
    resetMocks()

    const wrapper = mount(RuntimeDrawer, {
      props: { initialTab: 'logs', open: true, targetId: 'ctr-1', targetType: 'container', title: 'api.1' },
      global: { stubs: globalStubs, plugins: [makeTestI18n()] },
    })

    await flushPromises()
    expect(logMocks.startContainerLogs).toHaveBeenCalledWith('ctr-1')

    const linesHandler = logMocks.onLines as unknown as (lines: LogLine[]) => void
    const endHandler = logMocks.onEnd as unknown as () => void
    linesHandler([{ line: 'ready', stream: 'stdout', ts: '2026-01-01T00:00:00Z' }])
    endHandler()
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('[stdout] ready')
    expect(wrapper.text()).toContain('# stream ended')

    await wrapper.setProps({ open: false })
    await flushPromises()

    expect(logMocks.unsubscribe).toHaveBeenCalled()
    expect(logMocks.stopLogStream).toHaveBeenCalledWith('stream-1')
  })

  it('uses startServiceLogs for service target type', async () => {
    resetMocks()

    mount(RuntimeDrawer, {
      props: { initialTab: 'logs', open: true, targetId: 'svc-1', targetType: 'service', title: 'my-service' },
      global: { stubs: globalStubs, plugins: [makeTestI18n()] },
    })

    await flushPromises()
    expect(logMocks.startServiceLogs).toHaveBeenCalledWith('svc-1')
    expect(logMocks.startContainerLogs).not.toHaveBeenCalled()
  })
})

describe('RuntimeDrawer inspect', () => {
  it('loads and displays inspect JSON on inspect tab', async () => {
    const { inspectContainer } = await import('@/api/containers')
    vi.mocked(inspectContainer).mockResolvedValueOnce({ Id: 'ctr-1', Status: 'running' })

    const wrapper = mount(RuntimeDrawer, {
      props: { initialTab: 'inspect', open: true, targetId: 'ctr-1', targetType: 'container', title: 'api.1' },
      global: { stubs: globalStubs, plugins: [makeTestI18n()] },
    })

    await flushPromises()
    expect(wrapper.text()).toContain('ctr-1')
  })

  it('shows error text when inspect fails', async () => {
    const { inspectContainer } = await import('@/api/containers')
    vi.mocked(inspectContainer).mockRejectedValueOnce(new Error('inspect failed'))

    const wrapper = mount(RuntimeDrawer, {
      props: { initialTab: 'inspect', open: true, targetId: 'ctr-bad', targetType: 'container', title: 'bad' },
      global: { stubs: globalStubs, plugins: [makeTestI18n()] },
    })

    await flushPromises()
    expect(wrapper.text()).toContain('inspect failed')
  })
})

describe('RuntimeDrawer tab switching', () => {
  it('stops the log stream when switching from logs to inspect tab', async () => {
    resetMocks()

    const wrapper = mount(RuntimeDrawer, {
      props: { initialTab: 'logs', open: true, targetId: 'ctr-1', targetType: 'container', title: 'api.1' },
      global: { stubs: globalStubs, plugins: [makeTestI18n()] },
    })

    await flushPromises()
    expect(logMocks.startContainerLogs).toHaveBeenCalled()

    const inspectTab = wrapper.findAll('button[role="tab"]').find((b) => b.text().trim() === 'Inspect')
    await inspectTab!.trigger('click')
    await flushPromises()

    expect(logMocks.stopLogStream).toHaveBeenCalledWith('stream-1')
  })
})
