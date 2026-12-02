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
import { flushPromises } from '@vue/test-utils'
import { useSession } from '@/composables/useSession'
import RuntimePanel from './RuntimePanel.vue'
import type { LogLine } from '@/api/logs'
import type { LogEndInfo } from '@/api/logEvents'
import { mountWithQuery, makeQueryClient } from '@/test/mountQuery'
import { useShortcutContext, __resetShortcutContext } from '@/composables/useShortcutContext'
import { QueryClient } from '@tanstack/vue-query'
import { makeContainer } from '@/test/fixtures'

import type { RuntimePanelRuntimeTarget, RuntimeTab, RuntimeTargetType } from '@/lib/runtimePanelTarget'

// What a test says about the target it opens the panel on. Spelled out flat so each case reads as
// the one fact it varies; mountRuntimePanel folds it into the store's target shape.
interface PanelCase {
  targetType?: RuntimeTargetType
  targetId?: string
  title?: string
  subtitle?: string | null
  initialTab?: RuntimeTab
  agentId?: string | null
  agentStatus?: string | null
}

const logMocks = vi.hoisted(() => ({
  onEnd: null as ((info: LogEndInfo) => void) | null,
  onLines: null as ((lines: LogLine[]) => void) | null,
  startContainerLogs: vi.fn().mockResolvedValue({ streamId: 'stream-1' }),
  startServiceLogs: vi.fn().mockResolvedValue({ streamId: 'stream-service' }),
  startAgentLogs: vi.fn().mockResolvedValue({ streamId: 'stream-agent' }),
  renewLogStream: vi.fn().mockResolvedValue(undefined),
  stopLogStream: vi.fn().mockResolvedValue(undefined),
  unsubscribe: vi.fn(),
}))

vi.mock('@/api/logs', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/logs')>()),
  startContainerLogs: logMocks.startContainerLogs,
  startServiceLogs: logMocks.startServiceLogs,
  startAgentLogs: logMocks.startAgentLogs,
  renewLogStream: logMocks.renewLogStream,
  stopLogStream: logMocks.stopLogStream,
}))

const inspectMocks = vi.hoisted(() => ({
  inspectNode: vi.fn(),
  inspectContainer: vi.fn(),
  inspectService: vi.fn(),
  getTask: vi.fn(),
}))

// importOriginal keeps each module's real query-key factory: the panel picks a key family per
// target type, and a stubbed factory would let it pick the wrong one without a test noticing.
vi.mock('@/api/nodes', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/nodes')>()),
  inspectNode: inspectMocks.inspectNode,
  listNodes: vi.fn().mockResolvedValue([{ nodeId: 'node-castor', hostname: 'castor' }]),
}))

vi.mock('@/api/logEvents', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/logEvents')>()),
  subscribeLogStream: vi.fn((_streamId: string, lines: (value: LogLine[]) => void, end: (info: LogEndInfo) => void) => {
    logMocks.onLines = lines
    logMocks.onEnd = end
    return logMocks.unsubscribe
  }),
}))

const containerMocks = vi.hoisted(() => ({
  listAllContainers: vi.fn(),
}))

vi.mock('@/api/containers', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/containers')>()),
  inspectContainer: inspectMocks.inspectContainer,
  listAllContainers: containerMocks.listAllContainers,
}))

vi.mock('@/api/services', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/services')>()),
  inspectService: inspectMocks.inspectService,
}))

const taskMocks = vi.hoisted(() => ({
  listTasks: vi.fn().mockResolvedValue({ items: [], total: 0 }),
}))

vi.mock('@/api/tasks', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api/tasks')>()),
  listTasks: taskMocks.listTasks,
  getTask: inspectMocks.getTask,
}))

function resetInspectMocks() {
  inspectMocks.inspectNode.mockReset().mockResolvedValue({ ID: 'node-1', Runhold: { agentStatus: 'online' } })
  inspectMocks.inspectContainer.mockReset().mockResolvedValue({ Id: 'ctr-1' })
  inspectMocks.inspectService.mockReset().mockResolvedValue({ ID: 'svc-1' })
  inspectMocks.getTask.mockReset().mockResolvedValue({ taskId: 'task-1' })
}

resetInspectMocks()

const globalStubs = {
  RangePicker: true,
  TerminalSession: { props: ['containerId'], template: '<div data-test="term" :data-container-id="containerId" />' },
}

function resetMocks() {
  containerMocks.listAllContainers.mockReset().mockResolvedValue({ items: [], total: 0 })
  logMocks.startContainerLogs.mockClear()
  logMocks.startServiceLogs.mockClear()
  logMocks.startAgentLogs.mockClear()
  logMocks.renewLogStream.mockClear()
  logMocks.stopLogStream.mockClear()
  logMocks.unsubscribe.mockClear()
  logMocks.onLines = null
  logMocks.onEnd = null
}

// attach: the panel's shortcut registrations are located by where its section sits in the
// document, so a panel never inserted into one answers no keys.
function mountRuntimePanel(props: PanelCase = {}, attach = false, queryClient?: QueryClient) {
  const target: RuntimePanelRuntimeTarget = {
    kind: 'runtime',
    targetType: props.targetType ?? 'container',
    targetId: props.targetId ?? 'ctr-1',
    title: props.title ?? 'api.1',
    subtitle: props.subtitle,
    tab: props.initialTab ?? 'logs',
    agentId: props.agentId,
    agentStatus: props.agentStatus,
  }

  return mountWithQuery(RuntimePanel, {
    attach,
    queryClient,
    props: { target, workspace: null },
    stubs: globalStubs,
  })
}

// The display options menu is portaled to <body>, outside the wrapper.
async function openDisplayMenu(wrapper: ReturnType<typeof mountRuntimePanel>) {
  await wrapper.get('button[aria-label="Log display options"]').trigger('keydown', { key: 'Enter' })
  await flushPromises()
}

function menuItem(name: string): HTMLElement | undefined {
  return [...document.body.querySelectorAll<HTMLElement>('[role="menuitem"], [role="menuitemcheckbox"]')]
    .find((el) => el.textContent?.includes(name))
}

async function showTab(wrapper: ReturnType<typeof mountRuntimePanel>, label: string) {
  await wrapper.findAll('[role="tab"]').find((tab) => tab.text() === label)!.trigger('click')
}

async function mountLogsDrawer(props: PanelCase = {}) {
  resetMocks()

  const wrapper = mountRuntimePanel(props)
  await flushPromises()

  return wrapper
}

// The defaults main.ts installs. The panel's inspect query has to override them: under a
// 30-second stale time, returning to the tab would re-show the previous reading without asking the
// agent, and with no second reading there is no diff to offer.
function makeAppDefaultsQueryClient(): QueryClient {
  return new QueryClient({
    defaultOptions: { queries: { staleTime: 30_000, refetchOnWindowFocus: false, retry: 2 } },
  })
}

const FIXED_NOW = new Date('2026-07-03T10:00:00Z')
const DEFAULT_SINCE = new Date(FIXED_NOW.getTime() - 15 * 60_000).toISOString()
const DEFAULT_UNTIL = FIXED_NOW.toISOString()

async function toggleLiveTail(wrapper: ReturnType<typeof mountRuntimePanel>) {
  await wrapper.findAll('button').find((b) => b.text().includes('Live tail'))!.trigger('click')
  await flushPromises()
}

describe('RuntimePanel logs', () => {
  beforeEach(() => {
    vi.useFakeTimers()
    vi.setSystemTime(FIXED_NOW)
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('starts, renders, and stops a container log stream', async () => {
    const wrapper = await mountLogsDrawer()
    // Live tail over a relative preset has no end: an until of "now" would close the followed
    // stream as soon as it caught up.
    expect(logMocks.startContainerLogs).toHaveBeenCalledWith('ctr-1', {
      follow: true,
      tail: '1000',
      since: DEFAULT_SINCE,
    })

    const linesHandler = logMocks.onLines as unknown as (lines: LogLine[]) => void
    const endHandler = logMocks.onEnd as unknown as (info: LogEndInfo) => void
    linesHandler([{ line: 'ready', stream: 'stdout', ts: '2026-01-01T00:00:00Z' }])
    endHandler({})
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('[stdout] ready')
    expect(wrapper.text()).toContain('# stream ended')

    // Closing the panel unmounts its body.
    wrapper.unmount()
    await flushPromises()

    expect(logMocks.unsubscribe).toHaveBeenCalled()
    expect(logMocks.stopLogStream).toHaveBeenCalledWith('stream-1', {})
  })

  it('uses startServiceLogs for service target type', async () => {
    await mountLogsDrawer({ targetId: 'svc-1', targetType: 'service', title: 'my-service' })
    expect(logMocks.startServiceLogs).toHaveBeenCalledWith('svc-1', {
      follow: true,
      tail: '1000',
      since: DEFAULT_SINCE,
    })
    expect(logMocks.startContainerLogs).not.toHaveBeenCalled()
  })

  it('follows a picked preset live, and re-resolves it on the next restart', async () => {
    const wrapper = await mountLogsDrawer()
    expect(logMocks.startContainerLogs).toHaveBeenCalledTimes(1)

    const rangePicker = wrapper.findComponent({ name: 'RangePicker' })
    const from = new Date('2026-01-01T00:00:00Z')
    const to = new Date('2026-01-01T01:00:00Z')
    rangePicker.vm.$emit('change', { from, to }, '1h')
    await flushPromises()

    expect(logMocks.stopLogStream).toHaveBeenCalledWith('stream-1', {})
    expect(logMocks.startContainerLogs).toHaveBeenCalledTimes(2)
    expect(logMocks.startContainerLogs).toHaveBeenLastCalledWith('ctr-1', {
      follow: true,
      tail: '1000',
      since: new Date(FIXED_NOW.getTime() - 60 * 60_000).toISOString(),
    })

    // A restart later asks for the hour ending then, not the one frozen when the preset was picked.
    vi.setSystemTime(new Date(FIXED_NOW.getTime() + 10 * 60_000))
    await toggleLiveTail(wrapper)
    await toggleLiveTail(wrapper)

    expect(logMocks.startContainerLogs).toHaveBeenLastCalledWith('ctr-1', {
      follow: true,
      tail: '1000',
      since: new Date(FIXED_NOW.getTime() - 50 * 60_000).toISOString(),
    })
  })

  it('keeps the fixed end of a custom window even while live', async () => {
    const wrapper = await mountLogsDrawer()

    const from = new Date('2026-01-01T00:00:00Z')
    const to = new Date('2026-01-01T01:00:00Z')
    wrapper.findComponent({ name: 'RangePicker' }).vm.$emit('change', { from, to }, null)
    await flushPromises()

    expect(logMocks.startContainerLogs).toHaveBeenLastCalledWith('ctr-1', {
      follow: true,
      tail: '1000',
      since: from.toISOString(),
      until: to.toISOString(),
    })
  })

  // The picker reads its range only when it mounts, and the Logs tab remounts it on every return:
  // it must come back showing the range the stream still uses, not its default.
  it('gives a remounted range picker the panel range, not its default', async () => {
    const wrapper = await mountLogsDrawer()
    const from = new Date('2026-01-01T00:00:00Z')
    const to = new Date('2026-01-01T01:00:00Z')
    wrapper.findComponent({ name: 'RangePicker' }).vm.$emit('change', { from, to }, '1h')
    await flushPromises()

    await showTab(wrapper, 'Inspect')
    await flushPromises()
    await showTab(wrapper, 'Logs')
    await flushPromises()

    const picker = wrapper.findComponent({ name: 'RangePicker' })
    expect(picker.props('defaultPreset')).toBe('1h')
    // The stream's restart re-resolved the preset to the hour ending then.
    const kept = picker.props('modelValue') as { from: Date; to: Date }
    expect(kept.to.getTime() - kept.from.getTime()).toBe(60 * 60_000)
  })

  // Only a stream that follows with no end can bring new lines, so only it may promise them.
  it('tells the logs view which streams follow with no end', async () => {
    const wrapper = await mountLogsDrawer()
    const followsOpen = () => wrapper.findComponent({ name: 'LogsTab' }).props('logsFollowsOpen')
    expect(followsOpen()).toBe(true)

    const from = new Date('2026-01-01T00:00:00Z')
    const to = new Date('2026-01-01T01:00:00Z')
    wrapper.findComponent({ name: 'RangePicker' }).vm.$emit('change', { from, to }, null)
    await flushPromises()
    expect(followsOpen()).toBe(false)

    wrapper.findComponent({ name: 'RangePicker' }).vm.$emit('change', null, null)
    await flushPromises()
    expect(followsOpen()).toBe(true)

    await toggleLiveTail(wrapper)
    expect(followsOpen()).toBe(false)
  })

  it('sends neither since nor until for all time', async () => {
    const wrapper = await mountLogsDrawer()

    wrapper.findComponent({ name: 'RangePicker' }).vm.$emit('change', null, null)
    await flushPromises()

    expect(logMocks.startContainerLogs).toHaveBeenLastCalledWith('ctr-1', {
      follow: true,
      tail: '1000',
    })
  })

  it('bounds the window with since and until when Live tail is off', async () => {
    const wrapper = await mountLogsDrawer()

    await toggleLiveTail(wrapper)

    expect(logMocks.startContainerLogs).toHaveBeenCalledTimes(2)
    expect(logMocks.startContainerLogs).toHaveBeenLastCalledWith('ctr-1', {
      follow: false,
      tail: '1000',
      since: DEFAULT_SINCE,
      until: DEFAULT_UNTIL,
    })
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

  it('finds a coloured line by the text it shows', async () => {
    const wrapper = await mountLogsDrawer()

    const linesHandler = logMocks.onLines as unknown as (lines: LogLine[]) => void
    linesHandler([
      { line: 'GET /health status=\u001b[32m200\u001b[0m', stream: 'stdout' },
      { line: 'GET /login status=\u001b[31m500\u001b[0m', stream: 'stdout' },
    ])
    await wrapper.vm.$nextTick()

    const search = wrapper.findComponent({ name: 'SearchInput' })
    await search.vm.$emit('update:modelValue', 'status=200')
    await wrapper.vm.$nextTick()

    const lines = wrapper.findAll('.logs-view .ln').filter((line) => line.find('.ansi').exists())
    expect(lines).toHaveLength(1)
    expect(lines[0].element.textContent).toBe('[stdout] GET /health status=200')
    expect(lines[0].get('.ansi-fg-green').text()).toBe('200')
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
  // Both unsupported codes go through the one failure the tab shows: the empty state when nothing
  // arrived, and a trailer under the lines when a service's node refused its driver mid-stream.
  const unsupportedEnds = [
    {
      code: 'log_driver_unsupported',
      message: 'configured logging driver does not support reading',
      shown: 'configured logging driver does not support reading',
    },
    {
      code: 'service_logs_unsupported',
      message: 'service has no container, so it has no logs to read',
      shown: 'This service has no container, so it has no logs to read.',
    },
  ]

  for (const end of unsupportedEnds) {
    it(`shows ${end.code} as the empty state when no lines arrived`, async () => {
      const wrapper = await mountLogsDrawer({ targetId: 'svc-1', targetType: 'service', title: 'web' })

      const endHandler = logMocks.onEnd as unknown as (info: LogEndInfo) => void
      endHandler({ reason: 'unsupported', code: end.code, message: end.message })
      await wrapper.vm.$nextTick()

      expect(wrapper.find('.logs-empty').text()).toContain(end.shown)
      expect(wrapper.text()).not.toContain('# stream ended')
    })

    it(`keeps the lines and adds ${end.code} below them when it ends a stream mid-way`, async () => {
      const wrapper = await mountLogsDrawer({ targetId: 'svc-1', targetType: 'service', title: 'web' })

      const linesHandler = logMocks.onLines as unknown as (lines: LogLine[]) => void
      linesHandler([{ line: 'before the refusal', stream: 'stdout', task: 'abcdefghijklmnopqrstuvwxy', slot: 1, node: 'n1' }])
      await wrapper.vm.$nextTick()

      const endHandler = logMocks.onEnd as unknown as (info: LogEndInfo) => void
      endHandler({ reason: 'unsupported', code: end.code, message: end.message })
      await wrapper.vm.$nextTick()

      const lines = wrapper.findAll('.ln').map((ln) => ln.text())
      const received = lines.findIndex((ln) => ln.includes('before the refusal'))
      expect(received).toBeGreaterThanOrEqual(0)
      expect(lines[received]).toContain('web.1@n1 | ')
      expect(lines.at(-1)).toContain(end.shown)
      expect(lines.length - 1).toBeGreaterThan(received)
      expect(wrapper.find('.logs-empty').exists()).toBe(false)
      expect(wrapper.text()).not.toContain('# stream ended')
    })
  }
})

// A service's Logs tab streams either the aggregate or one task's container, picked from the
// service's containers in inventory. Real timers: the list is a real query, and TanStack schedules
// its notifications on them.
describe('RuntimePanel log sources', () => {
  const serviceCase: PanelCase = { targetId: 'svc-1', targetType: 'service', title: 'web' }
  const replicas = {
    items: [
      makeContainer({ containerId: 'ctr-a', name: '/web.1.aaa', taskId: 'aaa', serviceId: 'svc-1' }),
      makeContainer({ containerId: 'ctr-b', name: '/web.2.bbb', taskId: 'bbb', serviceId: 'svc-1', status: 'exited' }),
    ],
    total: 2,
  }

  function sourceSelect(wrapper: ReturnType<typeof mountRuntimePanel>) {
    return wrapper.find('select[aria-label="Log source task"]')
  }

  async function mountService(listing: unknown = replicas) {
    resetMocks()
    containerMocks.listAllContainers.mockResolvedValue(listing)
    const wrapper = mountRuntimePanel(serviceCase)
    await flushPromises()

    return wrapper
  }

  it('streams the aggregate by default and lists the service\'s own containers', async () => {
    const wrapper = await mountService()

    expect(containerMocks.listAllContainers).toHaveBeenCalledWith({ serviceId: 'svc-1' }, expect.any(AbortSignal))
    expect(logMocks.startServiceLogs).toHaveBeenCalledTimes(1)
    expect(logMocks.startContainerLogs).not.toHaveBeenCalled()
    const options = sourceSelect(wrapper).findAll('option').map((option) => option.text())
    expect(options).toEqual(['All tasks', 'web.1.aaa', 'web.2.bbb · exited'])
    expect((sourceSelect(wrapper).element as HTMLSelectElement).value).toBe('all')
  })

  it('stops the service stream and streams the picked task\'s container', async () => {
    const wrapper = await mountService()

    await sourceSelect(wrapper).setValue('ctr-b')
    await flushPromises()

    expect(logMocks.stopLogStream).toHaveBeenCalledWith('stream-service', {})
    expect(logMocks.startContainerLogs).toHaveBeenCalledWith('ctr-b', expect.objectContaining({ follow: true, tail: '1000' }))
    expect(wrapper.text()).toContain('# streaming web.2.bbb · exited')

    await sourceSelect(wrapper).setValue('all')
    await flushPromises()

    expect(logMocks.stopLogStream).toHaveBeenCalledWith('stream-1', {})
    expect(logMocks.startServiceLogs).toHaveBeenCalledTimes(2)
  })

  it('names a download of one task after its container', async () => {
    const createObjectURL = vi.fn().mockReturnValue('blob:mock-url')
    vi.stubGlobal('URL', { ...URL, createObjectURL, revokeObjectURL: vi.fn() })
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    const wrapper = await mountService()
    await sourceSelect(wrapper).setValue('ctr-a')
    await flushPromises()
    ;(logMocks.onLines as unknown as (lines: LogLine[]) => void)([{ line: 'hello', stream: 'stdout' }])
    await flushPromises()

    await openDisplayMenu(wrapper)
    menuItem('Download logs')!.click()

    // QA-119: named after what the operator picked, not an ID.
    expect((clickSpy.mock.contexts[0] as HTMLAnchorElement).download).toBe('web.1.aaa-logs.txt')
    clickSpy.mockRestore()
    vi.unstubAllGlobals()
  })

  it('offers no selector for a single-task service', async () => {
    const wrapper = await mountService({ items: [replicas.items[0]], total: 1 })

    expect(sourceSelect(wrapper).exists()).toBe(false)
    expect(wrapper.text()).not.toContain('Task list unavailable')
  })

  it('offers no selector, and lists nothing, for a container target', async () => {
    resetMocks()
    const wrapper = mountRuntimePanel()
    await flushPromises()

    expect(containerMocks.listAllContainers).not.toHaveBeenCalled()
    expect(sourceSelect(wrapper).exists()).toBe(false)
  })

  it('says the task list is unavailable, keeps the aggregate running, and retries', async () => {
    resetMocks()
    containerMocks.listAllContainers.mockRejectedValueOnce(new Error('controller unreachable'))
    const wrapper = mountRuntimePanel(serviceCase)
    await flushPromises()

    expect(sourceSelect(wrapper).exists()).toBe(false)
    const notice = wrapper.find('.logs-source-error')
    expect(notice.text()).toContain('Task list unavailable')
    expect(notice.find('[title="controller unreachable"]').exists()).toBe(true)
    expect(logMocks.startServiceLogs).toHaveBeenCalledTimes(1)

    containerMocks.listAllContainers.mockResolvedValueOnce(replicas)
    await notice.findAll('button').find((b) => b.text() === 'Retry')!.trigger('click')
    await flushPromises()

    expect(containerMocks.listAllContainers).toHaveBeenCalledTimes(2)
    expect(wrapper.find('.logs-source-error').exists()).toBe(false)
    expect(sourceSelect(wrapper).exists()).toBe(true)
    expect(logMocks.startServiceLogs).toHaveBeenCalledTimes(1)
  })

  it('holds the selector disabled on "All tasks" while the list loads', async () => {
    resetMocks()
    containerMocks.listAllContainers.mockReturnValue(new Promise(() => {}))
    const wrapper = mountRuntimePanel(serviceCase)
    await flushPromises()

    const select = sourceSelect(wrapper)
    expect(select.attributes('disabled')).toBeDefined()
    expect(select.findAll('option').map((option) => option.text())).toEqual(['All tasks'])
  })
})

// Timestamps, wrap and download sit in the display options menu, as the UI kit has them. Real
// timers: the menu opens through Reka's own scheduling.
describe('RuntimePanel display options', () => {
  async function mountWithLines(lines: LogLine[]) {
    resetMocks()
    const wrapper = mountRuntimePanel({}, true)
    await flushPromises()
    ;(logMocks.onLines as unknown as (value: LogLine[]) => void)(lines)
    await flushPromises()

    return wrapper
  }

  // QA-119: the stream header names the container, not its 64-hex ID, and a capped retrieval says
  // how many lines it kept in words that read: "the last 1000 lines".
  it('names the container in the stream header and counts the lines in the truncation note', async () => {
    const wrapper = await mountWithLines(Array.from({ length: 1000 }, (_, i) => ({ line: `l${i}`, stream: 'stdout' as const })))

    expect(wrapper.text()).toContain('# streaming api.1 ·')
    expect(wrapper.text()).not.toContain('# streaming ctr-1')
    expect(wrapper.text()).toContain('Showing the last 1000 lines retrieved from the engine — choose “All available” or a wider time range')
  })

  it('lays the toolbar out in the kit\'s order', async () => {
    const wrapper = await mountWithLines([])
    const toolbar = wrapper.get('.logs-toolbar')
    const order = [
      toolbar.find('.search-input'),
      toolbar.find('.logs-live'),
      toolbar.find('.logs-range'),
      toolbar.find('.tz-badge'),
      toolbar.find('select[aria-label="Line limit"]'),
      toolbar.find('button[aria-label="Log display options"]'),
    ].map((found) => found.element)
    const all = [...toolbar.element.querySelectorAll('*')]

    expect(order.map((el) => all.indexOf(el))).toEqual([...order.map((el) => all.indexOf(el))].sort((a, b) => a - b))
    expect(order.every((el) => all.includes(el))).toBe(true)
    expect(toolbar.get('.search-input').classes()).toContain('search-input--fill')
    expect(toolbar.get('.tz-badge').text()).toBe('UTC')
    expect(toolbar.text()).not.toContain('Timestamps')
  })

  it('shows Live tail as on, pulsing, while it streams', async () => {
    const wrapper = await mountWithLines([])
    const live = wrapper.get('.logs-live')

    expect(live.classes()).toContain('on')
    expect(live.get('.logs-led').classes()).toContain('pulse')

    await live.trigger('click')
    expect(live.classes()).not.toContain('on')
    expect(live.get('.logs-led').classes()).not.toContain('pulse')
  })

  // QA-203: a stream that ended follows nothing, so Live tail reads off; pressing it follows again.
  it('reads Live tail as off once the stream ends, and follows again when pressed', async () => {
    const wrapper = await mountWithLines([])
    const endHandler = logMocks.onEnd as unknown as (info: LogEndInfo) => void
    endHandler({ reason: 'eof' })
    await flushPromises()

    const live = wrapper.get('.logs-live')
    expect(live.attributes('aria-pressed')).toBe('false')
    expect(live.get('.logs-led').classes()).not.toContain('pulse')

    await live.trigger('click')
    await flushPromises()
    expect(live.attributes('aria-pressed')).toBe('true')
  })

  it('toggles timestamps and keeps the menu open', async () => {
    const wrapper = await mountWithLines([{ line: 'ready', stream: 'stdout', ts: '2026-01-01T00:00:00Z' }])
    expect(wrapper.get('.logs-view').text()).toContain('2026-01-01T00:00:00Z [stdout] ready')

    await openDisplayMenu(wrapper)
    const item = menuItem('Show timestamps')!
    expect(item.getAttribute('aria-checked')).toBe('true')
    item.click()
    await flushPromises()

    expect(wrapper.get('.logs-view').text()).not.toContain('2026-01-01T00:00:00Z')
    expect(menuItem('Show timestamps')?.getAttribute('aria-checked')).toBe('false')
  })

  it('toggles line wrap', async () => {
    const wrapper = await mountWithLines([{ line: 'ready', stream: 'stdout' }])
    expect(wrapper.get('.logs-view').classes()).not.toContain('wrap')

    await openDisplayMenu(wrapper)
    menuItem('Wrap lines')!.click()
    await flushPromises()

    expect(wrapper.get('.logs-view').classes()).toContain('wrap')
  })

  it('downloads the currently visible lines as a text blob', async () => {
    const createObjectURL = vi.fn().mockReturnValue('blob:mock-url')
    const revokeObjectURL = vi.fn()
    vi.stubGlobal('URL', { ...URL, createObjectURL, revokeObjectURL })
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    const wrapper = await mountWithLines([{ line: 'hello world', stream: 'stdout' }])

    await openDisplayMenu(wrapper)
    menuItem('Download logs')!.click()
    await flushPromises()

    expect(createObjectURL).toHaveBeenCalledTimes(1)
    const blobArg = createObjectURL.mock.calls[0][0] as Blob
    expect(blobArg.type).toBe('text/plain')
    await expect(blobArg.text()).resolves.toContain('hello world')
    const downloads = clickSpy.mock.contexts.filter((ctx) => ctx instanceof HTMLAnchorElement && ctx.download)
    expect(downloads).toHaveLength(1)
    expect((downloads[0] as HTMLAnchorElement).download).toBe('api.1-logs.txt')
    expect(revokeObjectURL).toHaveBeenCalledWith('blob:mock-url')

    clickSpy.mockRestore()
    vi.unstubAllGlobals()
  })

  it('downloads a coloured line without its escapes', async () => {
    const createObjectURL = vi.fn().mockReturnValue('blob:mock-url')
    vi.stubGlobal('URL', { ...URL, createObjectURL, revokeObjectURL: vi.fn() })
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    const wrapper = await mountWithLines([
      { line: '\u001b[1;31mERROR\u001b[0m connection refused\u001b]0;title\u0007', stream: 'stderr', ts: '2026-01-01T00:00:00Z' },
    ])

    await openDisplayMenu(wrapper)
    menuItem('Download logs')!.click()
    await flushPromises()

    const blobArg = createObjectURL.mock.calls[0][0] as Blob
    await expect(blobArg.text()).resolves.toBe('2026-01-01T00:00:00Z [stderr] ERROR connection refused')

    clickSpy.mockRestore()
    vi.unstubAllGlobals()
  })

  it('offers no download while no line is shown', async () => {
    const wrapper = await mountWithLines([])

    await openDisplayMenu(wrapper)

    expect(menuItem('Download logs')?.getAttribute('aria-disabled')).toBe('true')
  })

  it('has no range and no UTC badge for a node\'s agent logs', async () => {
    resetMocks()
    const wrapper = mountRuntimePanel({ targetType: 'node', targetId: 'node-1', agentId: 'agent-1', agentStatus: 'online' })
    await flushPromises()

    expect(wrapper.find('.logs-range').exists()).toBe(false)
    expect(wrapper.find('.tz-badge').exists()).toBe(false)
  })
})

// Newest first is display-only and kept for the browser session (ui/panels-and-overlays.md § Logs Tab).
describe('RuntimePanel log order', () => {
  const ORDER_KEY = 'runhold.runtimePanel.logsOrder'
  const lines: LogLine[] = [{ line: 'first', stream: 'stdout' }, { line: 'second', stream: 'stdout' }]

  beforeEach(() => {
    window.sessionStorage.clear()
  })

  afterEach(() => {
    window.sessionStorage.clear()
  })

  async function mountWithLines() {
    resetMocks()
    const wrapper = mountRuntimePanel({}, true)
    await flushPromises()
    ;(logMocks.onLines as unknown as (value: LogLine[]) => void)(lines)
    await flushPromises()

    return wrapper
  }

  function shownLines(wrapper: ReturnType<typeof mountRuntimePanel>): string[] {
    return wrapper.findAll('.logs-view .ln').map((ln) => ln.text())
  }

  function orderToggle(wrapper: ReturnType<typeof mountRuntimePanel>) {
    return wrapper.get('button[aria-label^="Sorted "]')
  }

  it('sits right after Live tail, runs oldest first by default, and says so in the header', async () => {
    const wrapper = await mountWithLines()
    const live = wrapper.get('.logs-live').element

    expect(live.nextElementSibling).toBe(orderToggle(wrapper).element)
    expect(orderToggle(wrapper).attributes('aria-label')).toBe('Sorted oldest first — switch to newest first')
    expect(orderToggle(wrapper).attributes('title')).toBe('Oldest first — click for newest first')
    expect(shownLines(wrapper).slice(1)).toEqual(['[stdout] first', '[stdout] second'])
    expect(shownLines(wrapper)[0]).toMatch(/· oldest first$/)
  })

  it('reverses the loaded lines without restarting the stream', async () => {
    const wrapper = await mountWithLines()

    await orderToggle(wrapper).trigger('click')

    expect(orderToggle(wrapper).attributes('aria-label')).toBe('Sorted newest first — switch to oldest first')
    expect(shownLines(wrapper)[0]).toMatch(/· newest first$/)
    expect(shownLines(wrapper).slice(1)).toEqual(['[stdout] second', '[stdout] first'])
    expect(logMocks.startContainerLogs).toHaveBeenCalledTimes(1)
  })

  // The panel is mounted fresh on every open; the order is the session's, not the panel's.
  it('keeps newest first across closing and reopening the panel', async () => {
    const first = await mountWithLines()
    await orderToggle(first).trigger('click')
    first.unmount()

    const reopened = await mountWithLines()

    expect(orderToggle(reopened).attributes('aria-label')).toBe('Sorted newest first — switch to oldest first')
    expect(shownLines(reopened).slice(1)).toEqual(['[stdout] second', '[stdout] first'])
  })

  it('falls back to oldest first on a stored value it does not know', async () => {
    window.sessionStorage.setItem(ORDER_KEY, 'sideways')
    const wrapper = await mountWithLines()

    expect(shownLines(wrapper).slice(1)).toEqual(['[stdout] first', '[stdout] second'])
  })

  // The end sits at the live edge: above the lines when they run newest first.
  it('puts the end line above the lines when newest first', async () => {
    window.sessionStorage.setItem(ORDER_KEY, 'newest')
    const wrapper = await mountWithLines()
    ;(logMocks.onEnd as unknown as (info: LogEndInfo) => void)({})
    await flushPromises()

    expect(shownLines(wrapper).slice(1)).toEqual(['# stream ended', '[stdout] second', '[stdout] first'])
  })

  it('downloads the lines in the order they are shown', async () => {
    const createObjectURL = vi.fn().mockReturnValue('blob:mock-url')
    vi.stubGlobal('URL', { ...URL, createObjectURL, revokeObjectURL: vi.fn() })
    const clickSpy = vi.spyOn(HTMLAnchorElement.prototype, 'click').mockImplementation(() => {})
    window.sessionStorage.setItem(ORDER_KEY, 'newest')
    const wrapper = await mountWithLines()

    await openDisplayMenu(wrapper)
    menuItem('Download logs')!.click()
    await flushPromises()

    const blobArg = createObjectURL.mock.calls[0][0] as Blob
    await expect(blobArg.text()).resolves.toBe('[stdout] second\n[stdout] first')

    clickSpy.mockRestore()
    vi.unstubAllGlobals()
  })
})

describe('RuntimePanel terminal', () => {
  it('attaches directly to the container id for container targets', async () => {
    const wrapper = mountRuntimePanel({ initialTab: 'terminal', targetId: 'ctr-1', targetType: 'container', title: 'api.1' })

    await flushPromises()
    expect(taskMocks.listTasks).not.toHaveBeenCalled()
    expect(wrapper.get('[data-test="term"]').attributes('data-container-id')).toBe('ctr-1')
  })

  it('auto-selects the only running task for a service target', async () => {
    taskMocks.listTasks.mockResolvedValueOnce({
      items: [{ taskId: 'task-1', serviceId: 'svc-1', containerId: 'ctr-a', currentState: 'running', desiredState: 'running', image: 'img', slot: 1 }],
      total: 1,
    })

    const wrapper = mountRuntimePanel({ initialTab: 'terminal', targetId: 'svc-1', targetType: 'service', title: 'my-service' })

    await flushPromises()
    expect(taskMocks.listTasks).toHaveBeenCalledWith({ serviceId: 'svc-1', currentState: 'running' })
    expect(wrapper.find('select').exists()).toBe(false)
    expect(wrapper.get('[data-test="term"]').attributes('data-container-id')).toBe('ctr-a')
  })

  // A service's task list is its retained history too: a replaced task still names its container,
  // and must be neither offered nor counted against the single running one.
  it('offers and auto-attaches only the running task when the list holds history', async () => {
    taskMocks.listTasks.mockResolvedValueOnce({
      items: [
        { taskId: 'task-1', serviceId: 'svc-1', containerId: 'ctr-a', currentState: 'running', desiredState: 'running', image: 'img', slot: 1 },
        { taskId: 'task-0', serviceId: 'svc-1', containerId: 'ctr-old', currentState: 'shutdown', desiredState: 'shutdown', image: 'img', slot: 1 },
      ],
      total: 2,
    })

    const wrapper = mountRuntimePanel({ initialTab: 'terminal', targetId: 'svc-1', targetType: 'service', title: 'my-service' })

    await flushPromises()
    expect(wrapper.find('select').exists()).toBe(false)
    expect(wrapper.get('[data-test="term"]').attributes('data-container-id')).toBe('ctr-a')
  })

  it('shows a task picker when a service has multiple running replicas', async () => {
    taskMocks.listTasks.mockResolvedValueOnce({
      items: [
        { taskId: 'task-1', serviceId: 'svc-1', containerId: 'ctr-a', currentState: 'running', desiredState: 'running', image: 'img', slot: 1, nodeId: 'node-castor' },
        { taskId: 'task-2', serviceId: 'svc-1', containerId: 'ctr-b', currentState: 'running', desiredState: 'running', image: 'img', slot: 2 },
      ],
      total: 2,
    })

    const wrapper = mountRuntimePanel({ initialTab: 'terminal', targetId: 'svc-1', targetType: 'service', title: 'my-service' })

    await flushPromises()
    const select = wrapper.get('select')
    // "Choose a task…" placeholder + one option per running replica, named by the service and its
    // slot and the host it runs on — never by the service ID.
    expect(select.findAll('option').map((option) => option.text())).toEqual([
      'Choose a task…',
      'my-service.1 on castor',
      'my-service.2',
    ])
    expect(wrapper.text()).toContain('Choose a task above to attach a terminal session.')
    expect(wrapper.find('[data-test="term"]').exists()).toBe(false)

    await select.setValue('ctr-b')
    await flushPromises()
    expect(wrapper.get('[data-test="term"]').attributes('data-container-id')).toBe('ctr-b')
  })

  // QA-121: reopening a workload terminal returns to the task holding this operator's resumable
  // session, so Resume is offered without picking the task again.
  it('preselects the task with a remembered session among several', async () => {
    const { user } = useSession()
    user.value = { subject: 'alice', displayName: 'Alice', role: 'admin', source: 'basic' } as typeof user.value
    window.sessionStorage.setItem('runhold.terminal.session:basic:alice:ctr-b', JSON.stringify({ sessionId: 'sess-9', attachmentId: '' }))
    taskMocks.listTasks.mockResolvedValueOnce({
      items: [
        { taskId: 'task-1', serviceId: 'svc-1', containerId: 'ctr-a', currentState: 'running', desiredState: 'running', image: 'img', slot: 1 },
        { taskId: 'task-2', serviceId: 'svc-1', containerId: 'ctr-b', currentState: 'running', desiredState: 'running', image: 'img', slot: 2 },
      ],
      total: 2,
    })

    try {
      const wrapper = mountRuntimePanel({ initialTab: 'terminal', targetId: 'svc-1', targetType: 'service', title: 'my-service' })
      await flushPromises()

      expect(wrapper.get('[data-test="term"]').attributes('data-container-id')).toBe('ctr-b')
      expect((wrapper.get('select').element as HTMLSelectElement).value).toBe('ctr-b')
    } finally {
      window.sessionStorage.clear()
      user.value = null
    }
  })

  // A global service's tasks have no slot: the host is what tells them apart.
  it('names a global task by its service and host', async () => {
    taskMocks.listTasks.mockResolvedValueOnce({
      items: [
        { taskId: 'task-1', serviceId: 'svc-1', containerId: 'ctr-a', currentState: 'running', desiredState: 'running', image: 'img', nodeId: 'node-castor' },
        { taskId: 'task-2', serviceId: 'svc-1', containerId: 'ctr-b', currentState: 'running', desiredState: 'running', image: 'img', nodeId: 'k3x9q2m7v5n8b4c6z1w0p5r7t' },
      ],
      total: 2,
    })

    const wrapper = mountRuntimePanel({ initialTab: 'terminal', targetId: 'svc-1', targetType: 'service', title: 'agent' })

    await flushPromises()
    expect(wrapper.get('select').findAll('option').slice(1).map((option) => option.text())).toEqual([
      'agent on castor',
      'agent on k3x9q2m7v5n8',
    ])
  })

  it('shows an empty state when a service has no running task', async () => {
    taskMocks.listTasks.mockResolvedValueOnce({ items: [], total: 0 })

    const wrapper = mountRuntimePanel({ initialTab: 'terminal', targetId: 'svc-1', targetType: 'service', title: 'my-service' })

    await flushPromises()
    expect(wrapper.text()).toContain('No running task to attach to.')
    expect(wrapper.find('[data-test="term"]').exists()).toBe(false)
  })
})

describe('RuntimePanel tab switching', () => {
  it('stops the log stream when switching from logs to inspect tab', async () => {
    const wrapper = await mountLogsDrawer()
    expect(logMocks.startContainerLogs).toHaveBeenCalled()

    const inspectTab = wrapper.findAll('button[role="tab"]').find((b) => b.text().trim() === 'Inspect')
    await inspectTab!.trigger('click')
    await flushPromises()

    expect(logMocks.stopLogStream).toHaveBeenCalledWith('stream-1', {})
  })
})

// While the panel is open it is the surface the operator is working in, so it answers its own keys
// ahead of the page beside it (docs/features/ui/keyboard-shortcuts.md).
describe('RuntimePanel keyboard shortcuts', () => {
  beforeEach(() => {
    __resetShortcutContext()
    resetMocks()
  })

  it('answers F and its three tab letters while open', async () => {
    const wrapper = mountRuntimePanel({ initialTab: 'inspect' }, true)
    await flushPromises()

    const { toggleFullScreen, runAction, activeContext } = useShortcutContext()

    expect(activeContext().hasFullScreen).toBe(true)
    expect([...activeContext().actionKeys].sort()).toEqual(['I', 'L', 'T'])

    expect(toggleFullScreen()).toBe(true)
    await flushPromises()
    expect(wrapper.find('.rpanel.full').exists()).toBe(true)

    expect(runAction('L')).toBe(true)
    await flushPromises()
    expect(wrapper.findAll('.runtime-tab').find((tab) => tab.classes('active'))?.text())
      .toBe('Logs')

    wrapper.unmount()
  })

  it('gives the keys back when it closes', async () => {
    const wrapper = mountRuntimePanel({}, true)
    await flushPromises()

    expect(useShortcutContext().toggleFullScreen()).toBe(true)

    wrapper.unmount()
    await flushPromises()

    expect(useShortcutContext().toggleFullScreen()).toBe(false)
  })

  // A node with no agent to answer has no logs, and a node never has a terminal.
  it('offers only Inspect for a target with no logs', async () => {
    const wrapper = mountRuntimePanel({ targetType: 'node', targetId: 'node-1', initialTab: 'inspect' }, true)
    await flushPromises()

    expect([...useShortcutContext().activeContext().actionKeys]).toEqual(['I'])

    wrapper.unmount()
  })
})

// A node's logs are its agent's own output. They need only the agent's session, so a degraded
// agent (Docker unreachable) still serves them; an offline one cannot.
describe('RuntimePanel node agent logs', () => {
  function tabLabels(wrapper: ReturnType<typeof mountRuntimePanel>) {
    return wrapper.findAll('[role="tab"]').map((tab) => tab.text())
  }

  for (const agentStatus of ['online', 'degraded']) {
    it(`offers Agent logs and Inspect for a node whose agent is ${agentStatus}`, async () => {
      const wrapper = await mountLogsDrawer({
        targetType: 'node', targetId: 'node-1', title: 'castor', agentId: 'agent-1', agentStatus,
      })

      expect(tabLabels(wrapper)).toEqual(['Agent logs', 'Inspect'])
      expect(logMocks.startAgentLogs).toHaveBeenCalledWith('agent-1', { follow: true, tail: 1000 })
      expect(logMocks.startContainerLogs).not.toHaveBeenCalled()
    })
  }

  it('has no range picker and says only how many lines were asked for', async () => {
    const wrapper = await mountLogsDrawer({
      targetType: 'node', targetId: 'node-1', title: 'castor', agentId: 'agent-1', agentStatus: 'online',
    })

    expect(wrapper.find('range-picker-stub').exists()).toBe(false)
    expect(wrapper.text()).toContain("# streaming the agent's own log on castor · 1000 line cap")
    expect(wrapper.text()).not.toContain('15 minutes')
  })

  it('asks for every retained line when the cap is "all"', async () => {
    const wrapper = await mountLogsDrawer({
      targetType: 'node', targetId: 'node-1', title: 'castor', agentId: 'agent-1', agentStatus: 'online',
    })

    await wrapper.get('select').setValue('all')
    await flushPromises()

    expect(logMocks.startAgentLogs).toHaveBeenLastCalledWith('agent-1', { follow: true, tail: 0 })
  })

  it('offers only Inspect when the agent is offline, even when asked to open on logs', async () => {
    const wrapper = await mountLogsDrawer({
      targetType: 'node', targetId: 'node-1', title: 'castor', agentId: 'agent-1', agentStatus: 'offline',
    })

    expect(tabLabels(wrapper)).toEqual(['Inspect'])
    expect(logMocks.startAgentLogs).not.toHaveBeenCalled()
  })

  it('says why when the agent refuses another reader', async () => {
    const wrapper = await mountLogsDrawer({
      targetType: 'node', targetId: 'node-1', title: 'castor', agentId: 'agent-1', agentStatus: 'online',
    })

    logMocks.onEnd?.({ reason: 'refused', code: 'too_many_streams' })
    await flushPromises()

    expect(wrapper.text()).toContain('This agent already serves as many log readers as it allows.')
  })

  it('answers L and I, never T, for a node', async () => {
    __resetShortcutContext()
    const wrapper = mountRuntimePanel({
      targetType: 'node', targetId: 'node-1', title: 'castor', agentId: 'agent-1', agentStatus: 'online',
      initialTab: 'inspect',
    }, true)
    await flushPromises()

    expect([...useShortcutContext().activeContext().actionKeys].sort()).toEqual(['I', 'L'])

    wrapper.unmount()
  })
})

// A stream of an agent's own logs holds one of the agent's few slots. The panel keeps its lease
// while open and gives the slot back even when the page goes away without unmounting.
describe('RuntimePanel agent stream lease', () => {
  const nodeProps = {
    targetType: 'node' as const, targetId: 'node-1', title: 'castor', agentId: 'agent-1', agentStatus: 'online',
  }

  beforeEach(() => {
    vi.useFakeTimers()
  })

  afterEach(() => {
    vi.useRealTimers()
  })

  it('renews the lease while the stream is open, and stops renewing once it is closed', async () => {
    const wrapper = await mountLogsDrawer(nodeProps)

    await vi.advanceTimersByTimeAsync(30_000)
    expect(logMocks.renewLogStream).toHaveBeenCalledWith('stream-agent')

    await wrapper.findAll('[role="tab"]').find((tab) => tab.text() === 'Inspect')!.trigger('click')
    await flushPromises()
    logMocks.renewLogStream.mockClear()

    await vi.advanceTimersByTimeAsync(90_000)
    expect(logMocks.renewLogStream).not.toHaveBeenCalled()
  })

  it('does not lease container streams', async () => {
    await mountLogsDrawer()

    await vi.advanceTimersByTimeAsync(90_000)
    expect(logMocks.renewLogStream).not.toHaveBeenCalled()
  })

  it('says so when the controller has reclaimed the stream', async () => {
    const { ApiError } = await import('@/api/errors')
    logMocks.renewLogStream.mockRejectedValueOnce(new ApiError(404, 'not_found', 'gone'))

    const wrapper = await mountLogsDrawer(nodeProps)

    await vi.advanceTimersByTimeAsync(30_000)
    await flushPromises()

    expect(wrapper.text()).toContain('The controller reclaimed this stream')
  })

  it('stops the stream with a keepalive request when the page is hidden for good', async () => {
    await mountLogsDrawer(nodeProps)

    window.dispatchEvent(new Event('pagehide'))

    expect(logMocks.stopLogStream).toHaveBeenCalledWith('stream-agent', { keepalive: true })
  })

  // A stream that ended on its own was unregistered by the controller; the panel must not then
  // read the renewal's 404 as the stream having been reclaimed.
  it('stops renewing a stream that ended on its own, and keeps its own ending', async () => {
    const wrapper = await mountLogsDrawer(nodeProps)

    logMocks.onLines?.([{ line: 'snapshot line' }])
    logMocks.onEnd?.({ reason: 'eof' })
    await flushPromises()

    const { ApiError } = await import('@/api/errors')
    logMocks.renewLogStream.mockRejectedValue(new ApiError(404, 'not_found', 'gone'))

    await vi.advanceTimersByTimeAsync(30_000)
    await flushPromises()

    expect(logMocks.renewLogStream).not.toHaveBeenCalled()
    expect(wrapper.text()).toContain('# stream ended')
    expect(wrapper.text()).not.toContain('The controller reclaimed this stream')

    logMocks.renewLogStream.mockResolvedValue(undefined)
  })

  it('starts a fresh stream when the page comes back from the back/forward cache', async () => {
    await mountLogsDrawer(nodeProps)
    expect(logMocks.startAgentLogs).toHaveBeenCalledTimes(1)

    window.dispatchEvent(Object.assign(new Event('pagehide'), { persisted: true }))
    expect(logMocks.stopLogStream).toHaveBeenCalledWith('stream-agent', { keepalive: true })

    window.dispatchEvent(Object.assign(new Event('pageshow'), { persisted: true }))
    await flushPromises()

    expect(logMocks.startAgentLogs).toHaveBeenCalledTimes(2)
  })

  it('offers no agent logs while the agent\'s status is unknown', async () => {
    const wrapper = await mountLogsDrawer({ ...nodeProps, agentStatus: null })

    expect(wrapper.findAll('[role="tab"]').map((tab) => tab.text())).toEqual(['Inspect'])
  })
})

// The inspect tab's cache and diff contract, as behaviour rather than as an implementation:
// nothing is asked of an agent unless the tab that shows the answer is on screen, each target kind
// is cached under its own key family, and the diff compares two readings of one target — never two
// targets, and never a reading that arrived after the panel moved on.
describe('RuntimePanel inspect', () => {
  beforeEach(() => {
    resetInspectMocks()
  })

  it('loads and displays inspect JSON on inspect tab', async () => {
    inspectMocks.inspectContainer.mockResolvedValueOnce({ Id: 'ctr-1', Status: 'running' })

    const wrapper = mountRuntimePanel({ initialTab: 'inspect', targetId: 'ctr-1', targetType: 'container', title: 'api.1' })

    await flushPromises()
    expect(wrapper.text()).toContain('ctr-1')
  })

  it('shows error text when inspect fails', async () => {
    inspectMocks.inspectContainer.mockRejectedValueOnce(new Error('inspect failed'))

    const wrapper = mountRuntimePanel({ initialTab: 'inspect', targetId: 'ctr-bad', targetType: 'container', title: 'bad' })

    await flushPromises()
    expect(wrapper.text()).toContain('inspect failed')
  })

  // A read that rejects with something other than an Error still has to read as a failure: an
  // empty message would render as "no inspect data", which is a different statement.
  it('names a rejection that carries no message', async () => {
    inspectMocks.inspectContainer.mockRejectedValueOnce('nope')

    const wrapper = mountRuntimePanel({ initialTab: 'inspect', targetId: 'ctr-bad', targetType: 'container', title: 'bad' })

    await flushPromises()
    expect(wrapper.text()).toContain('Failed to load inspect data')
  })

  function inspectText(wrapper: ReturnType<typeof mountRuntimePanel>): string {
    return wrapper.find('.json-view').text()
  }

  function hasDiffToggle(wrapper: ReturnType<typeof mountRuntimePanel>): boolean {
    return wrapper.findAll('.seg-btn').some((button) => button.text() === 'Diff')
  }

  it('asks for nothing while a tab other than inspect is showing', async () => {
    mountRuntimePanel({ initialTab: 'logs' })
    await flushPromises()

    expect(inspectMocks.inspectContainer).not.toHaveBeenCalled()
  })

  it('caches a node inspect under the agent-read key family', async () => {
    const queryClient = makeQueryClient()
    mountRuntimePanel(
      { agentId: 'agent-1', agentStatus: 'online', initialTab: 'inspect', targetId: 'node-1', targetType: 'node', title: 'castor' },
      false,
      queryClient,
    )
    await flushPromises()

    expect(queryClient.getQueryData(['agent-read', 'inspect', 'node', 'node-1'])).toEqual({
      ID: 'node-1',
      Runhold: { agentStatus: 'online' },
    })
  })

  // A task is persisted inventory the controller already holds, not an agent round trip, so it
  // keeps the canonical task key rather than gaining a second family of its own.
  it('caches a task under the canonical task detail key', async () => {
    const queryClient = makeQueryClient()
    mountRuntimePanel(
      { initialTab: 'inspect', targetId: 'task-1', targetType: 'task', title: 'api.1' },
      false,
      queryClient,
    )
    await flushPromises()

    expect(queryClient.getQueryData(['tasks', 'detail', 'task-1'])).toEqual({ taskId: 'task-1' })
  })

  it('passes the abort signal on to the fetcher', async () => {
    mountRuntimePanel({ initialTab: 'inspect' })
    await flushPromises()

    expect(inspectMocks.inspectContainer).toHaveBeenCalledWith('ctr-1', expect.any(AbortSignal))
  })

  it('offers a diff when the same target answers differently than it did', async () => {
    inspectMocks.inspectContainer
      .mockResolvedValueOnce({ Id: 'ctr-1', State: { Status: 'running' } })
      .mockResolvedValue({ Id: 'ctr-1', State: { Status: 'exited' } })

    // Mounted against the client the product builds: this is the interaction a stale time would
    // silently disable.
    const wrapper = mountRuntimePanel({ initialTab: 'inspect' }, false, makeAppDefaultsQueryClient())
    await flushPromises()
    expect(hasDiffToggle(wrapper)).toBe(false)

    // Leaving the tab and coming back is a fresh reading of the same target.
    await showTab(wrapper, 'Logs')
    await flushPromises()
    await showTab(wrapper, 'Inspect')
    await flushPromises()

    expect(hasDiffToggle(wrapper)).toBe(true)
    expect(inspectText(wrapper)).toContain('exited')
  })

  // Opening the panel on another target is a fresh body against the same cache.
  it('offers no diff when the panel opens on another target', async () => {
    inspectMocks.inspectContainer
      .mockResolvedValueOnce({ Id: 'ctr-1', State: { Status: 'running' } })
      .mockResolvedValueOnce({ Id: 'ctr-1', State: { Status: 'exited' } })
      .mockResolvedValue({ Id: 'ctr-2', State: { Status: 'running' } })

    const queryClient = makeQueryClient()
    const first = mountRuntimePanel({ initialTab: 'inspect' }, false, queryClient)
    await flushPromises()
    await showTab(first, 'Logs')
    await flushPromises()
    await showTab(first, 'Inspect')
    await flushPromises()
    expect(hasDiffToggle(first)).toBe(true)
    first.unmount()

    const wrapper = mountRuntimePanel({ initialTab: 'inspect', targetId: 'ctr-2' }, false, queryClient)
    await flushPromises()

    expect(hasDiffToggle(wrapper)).toBe(false)
    expect(inspectText(wrapper)).toContain('ctr-2')
  })

  // The slow answer for the target the operator left must not land on the one they moved to.
  it('does not let a late answer for the previous target replace the current one', async () => {
    let releaseFirst: (value: Record<string, unknown>) => void = () => {}
    inspectMocks.inspectContainer
      .mockImplementationOnce(() => new Promise<Record<string, unknown>>((resolve) => {
        releaseFirst = resolve
      }))
      .mockResolvedValue({ Id: 'ctr-2' })

    const queryClient = makeQueryClient()
    mountRuntimePanel({ initialTab: 'inspect' }, false, queryClient).unmount()
    await flushPromises()

    const wrapper = mountRuntimePanel({ initialTab: 'inspect', targetId: 'ctr-2' }, false, queryClient)
    await flushPromises()
    expect(inspectText(wrapper)).toContain('ctr-2')

    releaseFirst({ Id: 'ctr-1' })
    await flushPromises()

    expect(inspectText(wrapper)).toContain('ctr-2')
    expect(inspectText(wrapper)).not.toContain('ctr-1')
  })
})
