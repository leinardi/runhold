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

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import RuntimeDrawer from './RuntimeDrawer.vue'
import type { LogLine } from '@/api/logs'
import type { LogEndInfo } from '@/api/logEvents'
import { makeTestI18n } from '@/test/i18n'
import { useShortcutContext, __resetShortcutContext } from '@/composables/useShortcutContext'

type RuntimeDrawerProps = InstanceType<typeof RuntimeDrawer>['$props']

const logMocks = vi.hoisted(() => ({
  onEnd: null as ((info: LogEndInfo) => void) | null,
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
  subscribeLogStream: vi.fn((_streamId: string, lines: (value: LogLine[]) => void, end: (info: LogEndInfo) => void) => {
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

const taskMocks = vi.hoisted(() => ({
  listTasks: vi.fn().mockResolvedValue({ items: [], total: 0 }),
}))

vi.mock('@/api/tasks', () => ({
  listTasks: taskMocks.listTasks,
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

const globalStubs = {
  RangePicker: true,
  TerminalSession: { props: ['containerId'], template: '<div data-test="term" :data-container-id="containerId" />' },
}

function resetMocks() {
  logMocks.startContainerLogs.mockClear()
  logMocks.startServiceLogs.mockClear()
  logMocks.stopLogStream.mockClear()
  logMocks.unsubscribe.mockClear()
  logMocks.onLines = null
  logMocks.onEnd = null
}

// attach: the drawer's shortcut registrations are located by where its content sits in the
// document, so a drawer never inserted into one answers no keys.
function mountRuntimeDrawer(props: Partial<RuntimeDrawerProps> = {}, attach = false) {
  return mount(RuntimeDrawer, {
    attachTo: attach ? document.body : undefined,
    props: {
      initialTab: 'logs',
      open: true,
      targetId: 'ctr-1',
      targetType: 'container',
      title: 'api.1',
      ...props,
    },
    global: { stubs: globalStubs, plugins: [makeTestI18n()] },
  })
}

async function mountLogsDrawer(props: Partial<RuntimeDrawerProps> = {}) {
  resetMocks()

  const wrapper = mountRuntimeDrawer(props)
  await flushPromises()

  return wrapper
}

const FIXED_NOW = new Date('2026-07-03T10:00:00Z')
const DEFAULT_SINCE = new Date(FIXED_NOW.getTime() - 15 * 60_000).toISOString()
const DEFAULT_UNTIL = FIXED_NOW.toISOString()

describe('RuntimeDrawer logs', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(FIXED_NOW)
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('starts, renders, and stops a container log stream', async () => {
    const wrapper = await mountLogsDrawer()
    expect(logMocks.startContainerLogs).toHaveBeenCalledWith('ctr-1', {
      follow: true,
      tail: '1000',
      since: DEFAULT_SINCE,
      until: DEFAULT_UNTIL,
    })

    const linesHandler = logMocks.onLines as unknown as (lines: LogLine[]) => void
    const endHandler = logMocks.onEnd as unknown as (info: LogEndInfo) => void
    linesHandler([{ line: 'ready', stream: 'stdout', ts: '2026-01-01T00:00:00Z' }])
    endHandler({})
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('[stdout] ready')
    expect(wrapper.text()).toContain('# stream ended')

    await wrapper.setProps({ open: false })
    await flushPromises()

    expect(logMocks.unsubscribe).toHaveBeenCalled()
    expect(logMocks.stopLogStream).toHaveBeenCalledWith('stream-1')
  })

  it('uses startServiceLogs for service target type', async () => {
    await mountLogsDrawer({ targetId: 'svc-1', targetType: 'service', title: 'my-service' })
    expect(logMocks.startServiceLogs).toHaveBeenCalledWith('svc-1', {
      follow: true,
      tail: '1000',
      since: DEFAULT_SINCE,
      until: DEFAULT_UNTIL,
    })
    expect(logMocks.startContainerLogs).not.toHaveBeenCalled()
  })

  it('restarts the stream with since/until when the range picker changes', async () => {
    const wrapper = await mountLogsDrawer()
    expect(logMocks.startContainerLogs).toHaveBeenCalledTimes(1)

    const rangePicker = wrapper.findComponent({ name: 'RangePicker' })
    const from = new Date('2026-01-01T00:00:00Z')
    const to = new Date('2026-01-01T01:00:00Z')
    rangePicker.vm.$emit('change', { from, to }, '1h')
    await flushPromises()

    expect(logMocks.stopLogStream).toHaveBeenCalledWith('stream-1')
    expect(logMocks.startContainerLogs).toHaveBeenCalledTimes(2)
    expect(logMocks.startContainerLogs).toHaveBeenLastCalledWith('ctr-1', {
      follow: true,
      tail: '1000',
      since: from.toISOString(),
      until: to.toISOString(),
    })
  })

  it('restarts the stream when the live-tail toggle is switched off', async () => {
    const wrapper = await mountLogsDrawer()

    const liveToggle = wrapper.findAll('button').find((b) => b.text().includes('Live tail'))
    await liveToggle!.trigger('click')
    await flushPromises()

    expect(logMocks.startContainerLogs).toHaveBeenCalledTimes(2)
    expect(logMocks.startContainerLogs).toHaveBeenLastCalledWith('ctr-1', {
      follow: false,
      tail: '1000',
      since: DEFAULT_SINCE,
      until: DEFAULT_UNTIL,
    })
  })

  it('downloads the currently visible lines as a text blob', async () => {
    const createObjectURL = vi.fn().mockReturnValue('blob:mock-url')
    const revokeObjectURL = vi.fn()
    vi.stubGlobal('URL', { ...URL, createObjectURL, revokeObjectURL })
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})

    const wrapper = await mountLogsDrawer()

    const linesHandler = logMocks.onLines as unknown as (lines: LogLine[]) => void
    linesHandler([{ line: 'hello world', stream: 'stdout' }])
    await wrapper.vm.$nextTick()

    const downloadBtn = wrapper.findAll('button').find((b) => b.text().includes('Download'))
    await downloadBtn!.trigger('click')

    expect(createObjectURL).toHaveBeenCalledTimes(1)
    const blobArg = createObjectURL.mock.calls[0][0] as Blob
    expect(blobArg.type).toBe('text/plain')
    await expect(blobArg.text()).resolves.toContain('hello world')
    expect(clickSpy).toHaveBeenCalledTimes(1)
    expect(revokeObjectURL).toHaveBeenCalledWith('blob:mock-url')

    clickSpy.mockRestore()
    vi.unstubAllGlobals()
  })

  it('filters rendered lines by the search query', async () => {
    const wrapper = await mountLogsDrawer()

    const linesHandler = logMocks.onLines as unknown as (lines: LogLine[]) => void
    linesHandler([
      { line: 'connection accepted', stream: 'stdout' },
      { line: 'health check ok', stream: 'stdout' },
    ])
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('connection accepted')
    expect(wrapper.text()).toContain('health check ok')

    const search = wrapper.findComponent({ name: 'SearchInput' })
    await search.vm.$emit('update:modelValue', 'health')
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).not.toContain('connection accepted')
    expect(wrapper.text()).toContain('health check ok')
  })

  it('shows a driver-unsupported panel when logs.end carries that code', async () => {
    const wrapper = await mountLogsDrawer()

    const endHandler = logMocks.onEnd as unknown as (info: LogEndInfo) => void
    endHandler({ reason: 'unsupported', code: 'log_driver_unsupported', message: 'driver "none" is unsupported' })
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('driver "none" is unsupported')
    expect(wrapper.text()).not.toContain('# stream ended')
  })

  // A genuine stream failure (reason: "error") must read differently from a normal "# stream
  // ended" — otherwise an operator watching a follow tail has no way to tell the difference
  // between the container simply going quiet and the stream actually breaking.
  it('shows a stream-error panel when logs.end carries reason "error" and no lines arrived', async () => {
    const wrapper = await mountLogsDrawer()

    const endHandler = logMocks.onEnd as unknown as (info: LogEndInfo) => void
    endHandler({ reason: 'error', code: 'internal', message: 'read tcp: connection reset by peer' })
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('read tcp: connection reset by peer')
    expect(wrapper.text()).not.toContain('# stream ended')
  })

  it('shows a stream-error footer (not "# stream ended") when logs.end carries reason "error" after lines arrived', async () => {
    const wrapper = await mountLogsDrawer()

    const linesHandler = logMocks.onLines as unknown as (lines: LogLine[]) => void
    linesHandler([{ line: 'hello world', stream: 'stdout' }])
    await wrapper.vm.$nextTick()

    const endHandler = logMocks.onEnd as unknown as (info: LogEndInfo) => void
    endHandler({ reason: 'error', code: 'internal', message: 'read tcp: connection reset by peer' })
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('hello world')
    expect(wrapper.text()).toContain('read tcp: connection reset by peer')
    expect(wrapper.text()).not.toContain('# stream ended')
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

describe('RuntimeDrawer terminal', () => {
  it('attaches directly to the container id for container targets', async () => {
    const wrapper = mount(RuntimeDrawer, {
      props: { initialTab: 'terminal', open: true, targetId: 'ctr-1', targetType: 'container', title: 'api.1' },
      global: { stubs: globalStubs, plugins: [makeTestI18n()] },
    })

    await flushPromises()
    expect(taskMocks.listTasks).not.toHaveBeenCalled()
    expect(wrapper.get('[data-test="term"]').attributes('data-container-id')).toBe('ctr-1')
  })

  it('auto-selects the only running task for a service target', async () => {
    taskMocks.listTasks.mockResolvedValueOnce({
      items: [{ taskId: 'task-1', serviceId: 'svc-1', containerId: 'ctr-a', currentState: 'running', desiredState: 'running', image: 'img', slot: 1 }],
      total: 1,
    })

    const wrapper = mount(RuntimeDrawer, {
      props: { initialTab: 'terminal', open: true, targetId: 'svc-1', targetType: 'service', title: 'my-service' },
      global: { stubs: globalStubs, plugins: [makeTestI18n()] },
    })

    await flushPromises()
    expect(taskMocks.listTasks).toHaveBeenCalledWith({ serviceId: 'svc-1', currentState: 'running' })
    expect(wrapper.find('select').exists()).toBe(false)
    expect(wrapper.get('[data-test="term"]').attributes('data-container-id')).toBe('ctr-a')
  })

  it('shows a task picker when a service has multiple running replicas', async () => {
    taskMocks.listTasks.mockResolvedValueOnce({
      items: [
        { taskId: 'task-1', serviceId: 'svc-1', containerId: 'ctr-a', currentState: 'running', desiredState: 'running', image: 'img', slot: 1 },
        { taskId: 'task-2', serviceId: 'svc-1', containerId: 'ctr-b', currentState: 'running', desiredState: 'running', image: 'img', slot: 2 },
      ],
      total: 2,
    })

    const wrapper = mount(RuntimeDrawer, {
      props: { initialTab: 'terminal', open: true, targetId: 'svc-1', targetType: 'service', title: 'my-service' },
      global: { stubs: globalStubs, plugins: [makeTestI18n()] },
    })

    await flushPromises()
    const select = wrapper.get('select')
    // "Choose a task…" placeholder + one option per running replica.
    expect(select.findAll('option')).toHaveLength(3)
    expect(wrapper.text()).toContain('Choose a task above to attach a terminal session.')
    expect(wrapper.find('[data-test="term"]').exists()).toBe(false)

    await select.setValue('ctr-b')
    await flushPromises()
    expect(wrapper.get('[data-test="term"]').attributes('data-container-id')).toBe('ctr-b')
  })

  it('shows an empty state when a service has no running task', async () => {
    taskMocks.listTasks.mockResolvedValueOnce({ items: [], total: 0 })

    const wrapper = mount(RuntimeDrawer, {
      props: { initialTab: 'terminal', open: true, targetId: 'svc-1', targetType: 'service', title: 'my-service' },
      global: { stubs: globalStubs, plugins: [makeTestI18n()] },
    })

    await flushPromises()
    expect(wrapper.text()).toContain('No running task to attach to.')
    expect(wrapper.find('[data-test="term"]').exists()).toBe(false)
  })
})

describe('RuntimeDrawer tab switching', () => {
  it('stops the log stream when switching from logs to inspect tab', async () => {
    const wrapper = await mountLogsDrawer()
    expect(logMocks.startContainerLogs).toHaveBeenCalled()

    const inspectTab = wrapper.findAll('button[role="tab"]').find((b) => b.text().trim() === 'Inspect')
    await inspectTab!.trigger('click')
    await flushPromises()

    expect(logMocks.stopLogStream).toHaveBeenCalledWith('stream-1')
  })
})

// While the drawer is open it is the surface the operator is looking at, and the page underneath is
// inert — so the drawer has to answer the keys itself (docs/features/ui/keyboard-shortcuts.md).
describe('RuntimeDrawer keyboard shortcuts', () => {
  beforeEach(() => {
    __resetShortcutContext()
    resetMocks()
  })

  it('answers F and its three tab letters while open', async () => {
    const wrapper = mountRuntimeDrawer({ initialTab: 'inspect' }, true)
    await flushPromises()

    const { toggleFullScreen, runAction, activeContext } = useShortcutContext()

    expect(activeContext().hasFullScreen).toBe(true)
    expect([...activeContext().actionKeys].sort()).toEqual(['I', 'L', 'T'])

    expect(toggleFullScreen()).toBe(true)
    await flushPromises()
    expect(wrapper.find('.runtime-drawer--full').exists()).toBe(true)

    expect(runAction('L')).toBe(true)
    await flushPromises()
    expect(wrapper.findAll('.runtime-tab').find((tab) => tab.classes('active'))?.text())
      .toBe('Logs')

    wrapper.unmount()
  })

  // This component is mounted on every card and both detail pages, closed nearly all of the time.
  // A closed drawer that still answered F would flip a panel nobody can see to full screen and
  // swallow the key on every list page in the console.
  it('answers nothing while closed', async () => {
    const wrapper = mountRuntimeDrawer({ open: false }, true)
    await flushPromises()

    const { toggleFullScreen, runAction, activeContext } = useShortcutContext()

    expect(activeContext().hasFullScreen).toBe(false)
    expect(toggleFullScreen()).toBe(false)
    expect(runAction('I')).toBe(false)

    wrapper.unmount()
  })

  it('gives the keys back when it closes', async () => {
    const wrapper = mountRuntimeDrawer({}, true)
    await flushPromises()

    expect(useShortcutContext().toggleFullScreen()).toBe(true)

    await wrapper.setProps({ open: false })
    await flushPromises()

    expect(useShortcutContext().toggleFullScreen()).toBe(false)

    wrapper.unmount()
  })

  // A node has no logs and no terminal, so those letters are not offered for one.
  it('offers only Inspect for a target with no logs', async () => {
    const wrapper = mountRuntimeDrawer({ targetType: 'node', targetId: 'node-1', initialTab: 'inspect' }, true)
    await flushPromises()

    expect([...useShortcutContext().activeContext().actionKeys]).toEqual(['I'])

    wrapper.unmount()
  })
})
