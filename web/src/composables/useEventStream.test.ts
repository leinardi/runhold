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

/* eslint-disable vue/one-component-per-file */
import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { defineComponent, ref } from 'vue'
import { mount } from '@vue/test-utils'

const mockInvalidateQueries = vi.fn().mockResolvedValue(undefined)
const mockDispatchLogChunk = vi.fn()
const mockDispatchLogEnd = vi.fn()
const mockIsConnected = ref(false)
const mockIsReconnecting = ref(false)
const mockHeartbeatOverdue = ref(false)
const mockRecordHeartbeat = vi.fn()
const mockShowReleaseToast = vi.hoisted(() => vi.fn())

// Each ticket request answers with a new ticket, so a test can tell which connection used which.
const mockTickets = vi.hoisted(() => ({ issued: 0, fail: false }))
const mockCreateStreamTicket = vi.hoisted(() =>
  vi.fn(() => {
    if (mockTickets.fail) return Promise.reject(new Error('ticket refused'))
    mockTickets.issued++
    return Promise.resolve({ ticket: `tk-${mockTickets.issued}`, route: 'events', expiresAt: '' })
  }),
)

// The real module otherwise: the invalidation queue needs its hashKey and partialMatchKey.
vi.mock('@tanstack/vue-query', async (importOriginal) => ({
  ...await importOriginal<typeof import('@tanstack/vue-query')>(),
  useQueryClient: () => ({ invalidateQueries: mockInvalidateQueries }),
}))
vi.mock('@/api/streamTickets', async (importOriginal) => ({
  ...await importOriginal<typeof import('@/api/streamTickets')>(),
  createStreamTicket: mockCreateStreamTicket,
}))
vi.mock('@/api/logEvents', () => ({
  dispatchLogChunk: mockDispatchLogChunk,
  dispatchLogEnd: mockDispatchLogEnd,
}))
const mockBeginStreamGrace = vi.hoisted(() => vi.fn())
vi.mock('@/composables/useConnectionState', () => ({
  streamConnected: mockIsConnected,
  isReconnecting: mockIsReconnecting,
  heartbeatOverdue: mockHeartbeatOverdue,
  heartbeatDeadlineMs: () => 35_000,
  recordHeartbeat: mockRecordHeartbeat,
  scheduleRetry: vi.fn().mockReturnValue(1000),
  resetRetry: vi.fn(),
  beginStreamGrace: mockBeginStreamGrace,
}))
const mockRefreshControllerStatus = vi.hoisted(() => vi.fn())
vi.mock('@/composables/useControllerProbe', () => ({ refreshControllerStatus: mockRefreshControllerStatus }))
vi.mock('@/lib/releaseToast', () => ({ showReleaseToast: mockShowReleaseToast }))

type WsHandler<E = Event> = ((e: E) => void) | null

interface MockWs {
  url: string
  readyState: number
  onopen: WsHandler
  onclose: WsHandler<CloseEvent>
  onerror: WsHandler
  onmessage: WsHandler<MessageEvent>
  close: () => void
}

let lastWs: MockWs | null = null

class MockWebSocket {
  static CONNECTING = 0
  static OPEN = 1
  static CLOSING = 2
  static CLOSED = 3
  readyState = MockWebSocket.OPEN
  onopen: WsHandler = null
  onclose: WsHandler<CloseEvent> = null
  onerror: WsHandler = null
  onmessage: WsHandler<MessageEvent> = null
  close = vi.fn(() => {
    this.readyState = MockWebSocket.CLOSED
    this.onclose?.(new CloseEvent('close'))
  })
  constructor(public url: string) {
    lastWs = this as unknown as MockWs
  }
}

// Delivers one message and lets the invalidation window close, so a test sees the pass that message
// produced. Needs fake timers, which both describes install.
async function fireMessage(data: unknown) {
  deliver(data)
  await vi.advanceTimersByTimeAsync(INVALIDATION_WINDOW_MS)
}

// Delivers one message without advancing time: whatever it invalidates is still queued.
function deliver(data: unknown) {
  lastWs!.onmessage!(new MessageEvent('message', { data: JSON.stringify(data) }))
}

const INVALIDATION_WINDOW_MS = 250
const RESOURCE_INVALIDATION_WINDOW_MS = 5000

function networkInvalidations(): number {
  return mockInvalidateQueries.mock.calls.filter(([filters]) =>
    JSON.stringify((filters as { queryKey: unknown[] }).queryKey) === '["networks"]').length
}

describe('useEventStream / onmessage dispatch', () => {
  let wrapper: ReturnType<typeof mount>

  beforeEach(async () => {
    vi.useFakeTimers()
    vi.clearAllMocks()
    vi.resetModules()
    lastWs = null
    mockTickets.issued = 0
    mockTickets.fail = false
    mockIsConnected.value = false
    mockIsReconnecting.value = false
    vi.stubGlobal('WebSocket', MockWebSocket)

    const { useEventStream } = await import('./useEventStream')
    wrapper = mount(
      defineComponent({
        setup() { useEventStream() },
        template: '<div/>',
      }),
      { attachTo: document.body },
    )
    // The socket opens once its ticket request has resolved.
    await vi.advanceTimersByTimeAsync(0)
  })

  afterEach(() => {
    wrapper?.unmount()
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('creates WebSocket on mount', () => {
    expect(lastWs).not.toBeNull()
    expect(lastWs!.url).toContain('/api/stream/events')
  })

  // QA-104: the first consumer starts the load's grace, so a not-yet-open stream reads as pending.
  it('begins the connection grace as it first mounts', () => {
    expect(mockBeginStreamGrace).toHaveBeenCalled()
  })

  // QA-104: begun on mount, the first painted frame had already drawn "Live updates paused"; the
  // grace has to hold by the time the consumer first renders.
  it('begins the connection grace before the first render', async () => {
    mockBeginStreamGrace.mockClear()
    const { useEventStream } = await import('./useEventStream')
    let graceAtRender: number | null = null
    const second = mount(defineComponent({
      setup() {
        useEventStream()
        return () => {
          graceAtRender ??= mockBeginStreamGrace.mock.calls.length
          return null
        }
      },
    }))

    expect(graceAtRender).toBe(1)
    second.unmount()
  })

  it('sets streamConnected=true on open', () => {
    lastWs!.onopen!(new Event('open'))
    expect(mockIsConnected.value).toBe(true)
    expect(mockIsReconnecting.value).toBe(false)
  })

  it('sets streamConnected=false on close', () => {
    mockIsConnected.value = true
    lastWs!.onclose!(new CloseEvent('close'))
    expect(mockIsConnected.value).toBe(false)
  })

  it('inventory.updated invalidates services, nodes, containers', async () => {
    await fireMessage({ type: 'inventory.updated' })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['services'] })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['nodes'] })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['containers'] })
  })

  // QA-146: the Resources tabs read the inventory too, and nothing else refreshed them.
  it.each([['networks'], ['volumes'], ['configs'], ['secrets']])(
    'inventory.updated invalidates the %s list',
    async (root) => {
      deliver({ type: 'inventory.updated' })
      await vi.advanceTimersByTimeAsync(RESOURCE_INVALIDATION_WINDOW_MS)
      expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: [root] })
    },
  )

  // A rollout sends inventory.updated every few hundred milliseconds, and every Resources tab keeps
  // all four lists active: one refetch per resource window, not one per message.
  it('coalesces a burst of inventory.updated into one resource refetch', async () => {
    for (let i = 0; i < 10; i++) await fireMessage({ type: 'inventory.updated' })
    expect(networkInvalidations()).toBe(0)

    await vi.advanceTimersByTimeAsync(RESOURCE_INVALIDATION_WINDOW_MS)
    expect(networkInvalidations()).toBe(1)
  })

  it('flushes the queued resource refetch when the stream closes', async () => {
    deliver({ type: 'inventory.updated' })
    lastWs!.onclose!(new CloseEvent('close'))
    expect(networkInvalidations()).toBe(1)
  })

  // QA-71: every event that can replace or move a service's tasks refreshes the task lists, which
  // the Instances table reads and nothing else refreshes.
  it.each([
    ['inventory.updated', {}],
    ['service.status_changed', { serviceId: 'svc-1' }],
    ['service.update_status_changed', { serviceId: 'svc-1' }],
    ['digest_refresh.applied', { serviceId: 'svc-1' }],
    ['digest_refresh.skipped', { serviceId: 'svc-1' }],
  ])('%s invalidates the task lists', async (type, payload) => {
    // Imported here, after the module mocks are in place: @/api/tasks reaches the API client.
    const { taskKeys } = await import('@/api/tasks')
    await fireMessage({ type, payload })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: [...taskKeys.all] })
  })

  // An inspect or stats query costs a node round trip. It sits under ['agent-read'], outside every
  // list root, and an inventory change is exactly the event that must not reach it: a rollout
  // emits one after another, and each would re-ask the agent.
  it('inventory.updated invalidates no agent round-trip query', async () => {
    await fireMessage({ type: 'inventory.updated' })
    const keys = mockInvalidateQueries.mock.calls.map(([filters]) => (filters as { queryKey: unknown[] }).queryKey)
    expect(keys.filter((key) => key[0] === 'agent-read')).toEqual([])
  })

  // An inspect document changes when the spec changes, not when a task moves.
  it.each([
    'service.status_changed',
    'service.update_status_changed',
    'container.status_changed',
    'docker.event',
    'audit.event',
    'agent.status_changed',
  ])('%s invalidates no agent round-trip query', async (type) => {
    await fireMessage({ type, payload: { serviceId: 'svc-1', containerId: 'ctr-1' } })
    const keys = mockInvalidateQueries.mock.calls.map(([filters]) => (filters as { queryKey: unknown[] }).queryKey)
    expect(keys.filter((key) => key[0] === 'agent-read')).toEqual([])
  })

  // The one spec change the stream reports: an applied digest refresh rewrote the service's image.
  it('digest_refresh.applied refetches that service inspect', async () => {
    await fireMessage({ type: 'digest_refresh.applied', payload: { serviceId: 'svc-1' } })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['agent-read', 'inspect', 'service', 'svc-1'] })
  })

  // The popover's agent counts are the probe's answer, not a query: without a re-probe they would
  // trail the Dashboard's agent tile by up to a poll interval.
  it('agent.status_changed re-probes the controller status', async () => {
    mockRefreshControllerStatus.mockClear()
    await fireMessage({ type: 'agent.status_changed' })
    expect(mockRefreshControllerStatus).toHaveBeenCalledOnce()
  })

  // The detail is queued too, but ['services'] covers it by prefix, so the pass invalidates the root
  // alone — a separate detail invalidation would only be cancelled and restarted by the root's.
  it('service.status_changed with serviceId invalidates the service root, which covers its detail', async () => {
    await fireMessage({ type: 'service.status_changed', payload: { serviceId: 'svc-1' } })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['services'] })
    expect(mockInvalidateQueries).not.toHaveBeenCalledWith({ queryKey: ['services', 'detail', 'svc-1'] })
  })

  it('service.status_changed without serviceId only invalidates list', async () => {
    await fireMessage({ type: 'service.status_changed', payload: {} })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['services'] })
    const calls = mockInvalidateQueries.mock.calls as Array<[{ queryKey: unknown[] }]>
    expect(calls.every((c) => c[0].queryKey[1] !== 'detail')).toBe(true)
  })

  it('service.update_status_changed invalidates the service root, which covers its detail and timeline', async () => {
    await fireMessage({ type: 'service.update_status_changed', payload: { serviceId: 'svc-1' } })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['services'] })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['workloads'] })
    expect(mockInvalidateQueries).not.toHaveBeenCalledWith({ queryKey: ['services', 'detail', 'svc-1'] })
    expect(mockInvalidateQueries).not.toHaveBeenCalledWith({ queryKey: ['services', 'timeline', 'svc-1'] })
  })

  it('container.status_changed with containerId invalidates the container root, which covers its detail', async () => {
    await fireMessage({ type: 'container.status_changed', payload: { containerId: 'ctr-1' } })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['containers'] })
    expect(mockInvalidateQueries).not.toHaveBeenCalledWith({ queryKey: ['containers', 'detail', 'ctr-1'] })
  })

  it('container.status_changed without containerId only invalidates list', async () => {
    await fireMessage({ type: 'container.status_changed', payload: {} })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['containers'] })
    const calls = mockInvalidateQueries.mock.calls as Array<[{ queryKey: unknown[] }]>
    expect(calls.every((c) => c[0].queryKey[1] !== 'detail')).toBe(true)
  })

  // A revocation ends a session without an agent.status_changed, so the popover counts — which
  // gain a revoked number the moment it lands — would otherwise trail by a poll interval.
  it('agent.revoked re-probes the controller status and invalidates the agent views', async () => {
    mockRefreshControllerStatus.mockClear()
    await fireMessage({ type: 'agent.revoked', payload: { agentId: 'agent-1' } })
    expect(mockRefreshControllerStatus).toHaveBeenCalledOnce()
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['agents'] })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['nodes'] })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['services'] })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['containers'] })
  })

  it('agent.status_changed invalidates agents, nodes, services, and containers (agent-offline badge)', async () => {
    await fireMessage({ type: 'agent.status_changed' })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['agents'] })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['nodes'] })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['services'] })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['containers'] })
  })

  // The Problems feed and the sidebar badge are one server-side projection over services,
  // containers, agents, telemetry, image checks and maintenance runs. The sidebar is mounted for
  // the whole session, so an event that changed any of those and did not invalidate the projection
  // would freeze the badge until the operator navigated away — visible only as a count that stops
  // moving, which is the kind of bug nobody reports.
  it.each([
    'inventory.updated',
    'service.status_changed',
    'service.update_status_changed',
    'container.status_changed',
    'agent.status_changed',
    'agent.revoked',
    'image.check_completed',
    'registry.auth_failed',
    'digest_refresh.applied',
    'digest_refresh.failed',
    'digest_refresh.skipped',
    'job.run_started',
    'job.run_completed',
    'job.run_skipped',
  ])('%s invalidates the problems projection', async (type) => {
    await fireMessage({ type, payload: {} })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['problems'] })
  })

  it('leaves the problems projection alone for an event that cannot change it', async () => {
    await fireMessage({ type: 'stream.heartbeat' })
    expect(mockInvalidateQueries).not.toHaveBeenCalledWith({ queryKey: ['problems'] })
  })

  it('image.check_completed invalidates images, services, and containers (digest-drift badge)', async () => {
    await fireMessage({ type: 'image.check_completed' })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['images'] })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['services'] })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['containers'] })
  })

  it.each([
    'inventory.updated',
    'service.status_changed',
    'service.update_status_changed',
    'container.status_changed',
    'agent.status_changed',
    'image.check_completed',
    'digest_refresh.applied',
    'digest_refresh.skipped',
  ])('%s invalidates the workloads projection', async (type) => {
    await fireMessage({ type, payload: { serviceId: 'svc-1', containerId: 'ctr-1' } })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['workloads'] })
  })

  // Three surfaces read the release answer and no other event refreshes them: the Images tab, a
  // service's Image panel, and the workload projection the lists and the dashboard row derive from.
  it('release.detected invalidates images, services, and the workloads projection', async () => {
    await fireMessage({ type: 'release.detected', payload: [{ imageRef: 'nginx:1.2.3' }] })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['images'] })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['services'] })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['workloads'] })
  })

  // A ui-only notification is a real delivery: nothing else on the stream says a newer version
  // exists, and the controller has already worded the summary for an operator.
  it('notification.ui shows the release toast with the summary the controller sent', async () => {
    await fireMessage({
      type: 'notification.ui',
      payload: {
        event: 'release.major_available',
        summary: 'nginx:1.2.3: 2.0.0 available (major)',
        imageRef: 'nginx:1.2.3',
      },
    })

    expect(mockShowReleaseToast).toHaveBeenCalledWith({
      summary: 'nginx:1.2.3: 2.0.0 available (major)',
      imageRef: 'nginx:1.2.3',
    })
  })

  // The ui-only channel carries release notifications today and could carry others tomorrow. One
  // titled "New release available" would be worse than one the browser drops.
  it('notification.ui ignores a notification that is not about a release', async () => {
    await fireMessage({
      type: 'notification.ui',
      payload: { event: 'agent.offline', summary: 'agent-1 has been offline for 5m' },
    })

    expect(mockShowReleaseToast).not.toHaveBeenCalled()
  })

  // The beat is the only thing that separates a quiet stream from a dead one, so receiving it has
  // to register as liveness rather than being handled as an unknown event and dropped.
  it('stream.heartbeat records liveness', async () => {
    mockRecordHeartbeat.mockClear()

    await fireMessage({ type: 'stream.heartbeat', ts: '2026-09-03T10:00:00Z' })

    expect(mockRecordHeartbeat).toHaveBeenCalled()
  })

  it('records liveness when the socket opens, so a fresh connection is not born overdue', () => {
    mockRecordHeartbeat.mockClear()

    lastWs!.onopen!(new Event('open'))

    expect(mockRecordHeartbeat).toHaveBeenCalled()
  })

  it('audit.event invalidates audit and every open service timeline', async () => {
    await fireMessage({ type: 'audit.event' })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['audit'] })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['services', 'timeline'] })
  })

  it('docker.event with serviceId invalidates that service detail and its timeline', async () => {
    await fireMessage({ type: 'docker.event', payload: { serviceId: 'svc-1' } })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['services', 'detail', 'svc-1'] })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['services', 'timeline', 'svc-1'] })
  })

  it('docker.event with only a containerId leaves service timelines alone', async () => {
    await fireMessage({ type: 'docker.event', payload: { containerId: 'cnt-1' } })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['containers', 'detail', 'cnt-1'] })
    expect(mockInvalidateQueries).not.toHaveBeenCalledWith({ queryKey: ['services', 'timeline'] })
  })

  it('job.run_started invalidates maintenance', async () => {
    await fireMessage({ type: 'job.run_started' })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['maintenance'] })
  })

  it('job.run_completed with runId invalidates maintenance, which covers the run, and audit', async () => {
    await fireMessage({ type: 'job.run_completed', payload: { runId: 'run-1' } })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['maintenance'] })
    expect(mockInvalidateQueries).not.toHaveBeenCalledWith({ queryKey: ['maintenance', 'run', 'run-1'] })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['audit'] })
  })

  it('job.run_completed without runId only invalidates maintenance + audit', async () => {
    await fireMessage({ type: 'job.run_completed', payload: {} })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['maintenance'] })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['audit'] })
    const calls = mockInvalidateQueries.mock.calls as Array<[{ queryKey: unknown[] }]>
    expect(calls.every((c) => c[0].queryKey[1] !== 'run')).toBe(true)
  })

  it('job.run_skipped with runId invalidates maintenance, which covers the run, and audit', async () => {
    await fireMessage({ type: 'job.run_skipped', payload: { runId: 'run-2' } })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['maintenance'] })
    expect(mockInvalidateQueries).not.toHaveBeenCalledWith({ queryKey: ['maintenance', 'run', 'run-2'] })
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['audit'] })
  })

  it('logs.chunk with streamId calls dispatchLogChunk', async () => {
    const lines = [{ line: 'hello' }, { line: 'world' }]
    await fireMessage({ type: 'logs.chunk', payload: { streamId: 'stream-1', lines } })
    expect(mockDispatchLogChunk).toHaveBeenCalledWith('stream-1', lines)
  })

  it('logs.chunk without streamId does not call dispatchLogChunk', async () => {
    await fireMessage({ type: 'logs.chunk', payload: {} })
    expect(mockDispatchLogChunk).not.toHaveBeenCalled()
  })

  it('logs.end with streamId calls dispatchLogEnd', async () => {
    await fireMessage({ type: 'logs.end', payload: { streamId: 'stream-1' } })
    expect(mockDispatchLogEnd).toHaveBeenCalledWith('stream-1', { reason: undefined, code: undefined, message: undefined })
  })

  it('logs.end with reason/code/message forwards them to dispatchLogEnd', async () => {
    await fireMessage({
      type: 'logs.end',
      payload: { streamId: 'stream-1', reason: 'unsupported', code: 'log_driver_unsupported', message: 'driver "none" unsupported' },
    })
    expect(mockDispatchLogEnd).toHaveBeenCalledWith('stream-1', {
      reason: 'unsupported',
      code: 'log_driver_unsupported',
      message: 'driver "none" unsupported',
    })
  })

  it('logs.end without streamId does not call dispatchLogEnd', async () => {
    await fireMessage({ type: 'logs.end', payload: {} })
    expect(mockDispatchLogEnd).not.toHaveBeenCalled()
  })

  it('unknown event type does not throw or invalidate', async () => {
    await fireMessage({ type: 'unknown.event' })
    expect(mockInvalidateQueries).not.toHaveBeenCalled()
  })

  it('malformed JSON does not throw or invalidate', () => {
    expect(() => {
      lastWs!.onmessage!(new MessageEvent('message', { data: '{not-json}' }))
    }).not.toThrow()
    expect(mockInvalidateQueries).not.toHaveBeenCalled()
  })

  it('onerror closes the WebSocket', () => {
    lastWs!.onerror!(new Event('error'))
    expect(lastWs!.close).toHaveBeenCalled()
  })

  it('closes WebSocket on unmount', () => {
    const ws = lastWs!
    wrapper.unmount()
    expect(ws.close).toHaveBeenCalled()
  })

  // A rollout arrives as a burst. Inside one window, every distinct key is invalidated once —
  // not once per message — and the problems projection once, not once per problem event.
  it('coalesces a burst inside one window into one invalidation per distinct key', async () => {
    const burst = [
      { type: 'inventory.updated' },
      { type: 'service.status_changed', payload: { serviceId: 'svc-1' } },
      { type: 'container.status_changed', payload: { containerId: 'ctr-1' } },
      { type: 'docker.event', payload: { serviceId: 'svc-1' } },
      { type: 'audit.event' },
      { type: 'service.update_status_changed', payload: { serviceId: 'svc-1' } },
      { type: 'agent.status_changed' },
    ]
    for (let idx = 0; idx < 21; idx++) deliver(burst[idx % burst.length])

    expect(mockInvalidateQueries).not.toHaveBeenCalled()

    await vi.advanceTimersByTimeAsync(INVALIDATION_WINDOW_MS)

    const keys = mockInvalidateQueries.mock.calls.map(([filters]) => JSON.stringify((filters as { queryKey: unknown[] }).queryKey))
    expect(keys.length).toBe(new Set(keys).size)
    expect(keys.filter((key) => key === JSON.stringify(['problems']))).toHaveLength(1)
    expect(keys).toContain(JSON.stringify(['services']))
    expect(keys).toContain(JSON.stringify(['containers']))
    expect(keys).toContain(JSON.stringify(['audit']))
  })

  // The window is fixed: later messages do not push the flush back, so a long burst still updates
  // the page every window instead of only at its end.
  it('flushes on the first message\'s window, not the last', async () => {
    deliver({ type: 'audit.event' })
    await vi.advanceTimersByTimeAsync(INVALIDATION_WINDOW_MS - 50)
    deliver({ type: 'audit.event' })
    await vi.advanceTimersByTimeAsync(50)

    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['audit'] })
  })

  // Log lines are not invalidations: they must reach the stream the moment they arrive, in order.
  it('delivers logs.chunk immediately, without waiting for the window', () => {
    const lines = [{ ts: '2026-01-01T00:00:00Z', stream: 'stdout', line: 'hello' }]
    deliver({ type: 'logs.chunk', payload: { streamId: 'stream-1', lines } })
    expect(mockDispatchLogChunk).toHaveBeenCalledWith('stream-1', lines)
  })

  // A queued invalidation lost at teardown is a page that lies.
  it('flushes what is queued when the last consumer unmounts', () => {
    deliver({ type: 'audit.event' })
    expect(mockInvalidateQueries).not.toHaveBeenCalled()

    wrapper.unmount()

    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['audit'] })
  })

  it('flushes what is queued when the socket closes', () => {
    deliver({ type: 'audit.event' })
    lastWs!.onclose!(new CloseEvent('close'))
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['audit'] })
  })
})

describe('useEventStream reconnect behavior', () => {
  let wrapper: ReturnType<typeof mount>
  const wsInstances: MockWs[] = []

  beforeEach(async () => {
    vi.useFakeTimers()
    vi.spyOn(Math, 'random').mockReturnValue(0.5)
    vi.clearAllMocks()
    vi.resetModules()
    wsInstances.length = 0
    lastWs = null
    mockTickets.issued = 0
    mockTickets.fail = false
    mockIsConnected.value = false
    mockIsReconnecting.value = false

    class TrackingWebSocket extends MockWebSocket {
      constructor(url: string) {
        super(url)
        wsInstances.push(lastWs!)
      }
    }
    vi.stubGlobal('WebSocket', TrackingWebSocket)

    const { useEventStream } = await import('./useEventStream')
    wrapper = mount(
      defineComponent({
        setup() { useEventStream() },
        template: '<div/>',
      }),
      { attachTo: document.body },
    )
    // The socket opens once its ticket request has resolved.
    await vi.advanceTimersByTimeAsync(0)
  })

  afterEach(() => {
    wrapper?.unmount()
    vi.useRealTimers()
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  // A ticket works once: a reconnect that reused the last one would be refused every time.
  it('fetches a fresh ticket for every connection, including each reconnect', async () => {
    expect(wsInstances).toHaveLength(1)
    expect(wsInstances[0].url).toContain('ticket=tk-1')
    expect(wsInstances[0].url).not.toContain('token=')
    expect(mockCreateStreamTicket).toHaveBeenCalledWith({ route: 'events' })

    // close() sets readyState=CLOSED then fires onclose → schedule → reconnect
    lastWs!.close()
    await vi.advanceTimersByTimeAsync(60_000)

    expect(wsInstances).toHaveLength(2)
    expect(mockCreateStreamTicket).toHaveBeenCalledTimes(2)
    expect(wsInstances[1].url).toContain('ticket=tk-2')
  })

  it('a failed ticket request is retried like a failed connection', async () => {
    mockTickets.fail = true
    lastWs!.close()
    await vi.advanceTimersByTimeAsync(60_000)

    expect(wsInstances).toHaveLength(1)
    expect(mockIsReconnecting.value).toBe(true)

    mockTickets.fail = false
    await vi.advanceTimersByTimeAsync(60_000)

    expect(wsInstances).toHaveLength(2)
  })

  it('opens nothing when the last consumer leaves while the ticket is in flight', async () => {
    let release: (ticket: { ticket: string; route: 'events'; expiresAt: string }) => void = () => {}
    mockCreateStreamTicket.mockImplementationOnce(
      () => new Promise((resolve) => { release = resolve }),
    )

    lastWs!.close()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(mockCreateStreamTicket).toHaveBeenCalledTimes(2)

    wrapper.unmount()
    release({ ticket: 'tk-late', route: 'events', expiresAt: '' })
    await vi.advanceTimersByTimeAsync(0)

    expect(wsInstances).toHaveLength(1)
  })

  // Each socket owns its queue. A late onclose from a superseded socket flushes only what that
  // socket queued, never the batch the replacement is still collecting.
  it('a superseded socket\'s late close does not flush its replacement\'s queue', async () => {
    const first = lastWs!
    first.close()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(wsInstances).toHaveLength(2)

    mockInvalidateQueries.mockClear()
    deliver({ type: 'audit.event' })

    first.onclose!(new CloseEvent('close'))
    expect(mockInvalidateQueries).not.toHaveBeenCalled()

    await vi.advanceTimersByTimeAsync(INVALIDATION_WINDOW_MS)
    expect(mockInvalidateQueries).toHaveBeenCalledWith({ queryKey: ['audit'] })
  })

  it('keeps retrying indefinitely at the capped delay after BACKOFF_MAX_ATTEMPT', async () => {
    const BACKOFF_MAX_ATTEMPT = 8

    for (let i = 0; i < BACKOFF_MAX_ATTEMPT; i++) {
      lastWs!.close()
      await vi.advanceTimersByTimeAsync(60_000)
    }

    // 1 initial + 8 reconnects
    expect(wsInstances).toHaveLength(BACKOFF_MAX_ATTEMPT + 1)

    // Past the cap — should still reconnect after another full backoff window
    lastWs!.close()
    await vi.advanceTimersByTimeAsync(60_000)

    expect(wsInstances).toHaveLength(BACKOFF_MAX_ATTEMPT + 2)
    expect(mockIsReconnecting.value).toBe(true)
  })
})

describe('useEventStream sign-in suspension', () => {
  let wrapper: ReturnType<typeof mount>
  let stream: typeof import('./useEventStream')
  const wsInstances: MockWs[] = []

  beforeEach(async () => {
    vi.useFakeTimers()
    vi.clearAllMocks()
    vi.resetModules()
    wsInstances.length = 0
    lastWs = null
    mockTickets.issued = 0
    mockTickets.fail = false
    mockIsConnected.value = false
    mockIsReconnecting.value = false

    class TrackingWebSocket extends MockWebSocket {
      constructor(url: string) {
        super(url)
        wsInstances.push(lastWs!)
      }
    }
    vi.stubGlobal('WebSocket', TrackingWebSocket)

    stream = await import('./useEventStream')
    wrapper = mount(
      defineComponent({
        setup() { stream.useEventStream() },
        template: '<div/>',
      }),
      { attachTo: document.body },
    )
    await vi.advanceTimersByTimeAsync(0)
    lastWs!.onopen!(new Event('open'))
  })

  afterEach(() => {
    wrapper?.unmount()
    vi.useRealTimers()
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  })

  async function refuseNextTicket(): Promise<void> {
    const { ApiError } = await import('@/api/errors')
    mockCreateStreamTicket.mockImplementationOnce(() => Promise.reject(new ApiError(401, 'unauthorized', 'sign in')))
  }

  // A refused ticket is a sign-in, not a flaky stream: retrying would only ask again as nobody.
  it('stops on a ticket 401 and reconnects exactly once on recovery', async () => {
    await refuseNextTicket()
    lastWs!.close()
    await vi.advanceTimersByTimeAsync(60_000)

    expect(mockCreateStreamTicket).toHaveBeenCalledTimes(2)
    expect(vi.getTimerCount()).toBe(0)
    expect(mockIsReconnecting.value).toBe(false)

    await vi.advanceTimersByTimeAsync(600_000)
    expect(mockCreateStreamTicket).toHaveBeenCalledTimes(2)

    stream.resumeEventStream()
    await vi.advanceTimersByTimeAsync(0)
    lastWs!.onopen!(new Event('open'))

    expect(mockCreateStreamTicket).toHaveBeenCalledTimes(3)
    expect(wsInstances).toHaveLength(2)
    expect(mockIsConnected.value).toBe(true)
  })

  // An ordinary request's 401 suspends a healthy stream: its socket goes, and neither its close nor
  // a ticket already on its way brings it back.
  it('closes a connected stream and lets nothing reconnect it', async () => {
    const socket = lastWs!

    stream.suspendEventStream()

    expect(socket.close).toHaveBeenCalled()
    expect(mockIsConnected.value).toBe(false)
    expect(vi.getTimerCount()).toBe(0)

    await vi.advanceTimersByTimeAsync(600_000)

    expect(mockCreateStreamTicket).toHaveBeenCalledTimes(1)
    expect(wsInstances).toHaveLength(1)
  })

  it('opens nothing for a ticket that was already in flight when the stream was suspended', async () => {
    let release: (ticket: { ticket: string; route: 'events'; expiresAt: string }) => void = () => {}
    mockCreateStreamTicket.mockImplementationOnce(() => new Promise((resolve) => { release = resolve }))

    lastWs!.close()
    await vi.advanceTimersByTimeAsync(60_000)
    expect(mockCreateStreamTicket).toHaveBeenCalledTimes(2)

    stream.suspendEventStream()
    release({ ticket: 'tk-late', route: 'events', expiresAt: '' })
    await vi.advanceTimersByTimeAsync(600_000)

    expect(wsInstances).toHaveLength(1)
    expect(mockCreateStreamTicket).toHaveBeenCalledTimes(2)
  })

  it('opens one socket for two concurrent resumes', async () => {
    stream.suspendEventStream()

    stream.resumeEventStream()
    stream.resumeEventStream()
    await vi.advanceTimersByTimeAsync(0)

    expect(mockCreateStreamTicket).toHaveBeenCalledTimes(2)
    expect(wsInstances).toHaveLength(2)
  })

  it('opens nothing for a resume after the last consumer left', async () => {
    stream.suspendEventStream()
    wrapper.unmount()

    stream.resumeEventStream()
    await vi.advanceTimersByTimeAsync(600_000)

    expect(mockCreateStreamTicket).toHaveBeenCalledTimes(1)
    expect(wsInstances).toHaveLength(1)
  })
})
