import { describe, expect, it, vi } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import RuntimeDrawer from './RuntimeDrawer.vue'
import type { LogLine } from '@/api/logs'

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

describe('RuntimeDrawer logs', () => {
  it('starts, renders, and stops a container log stream', async () => {
    logMocks.startContainerLogs.mockClear()
    logMocks.stopLogStream.mockClear()
    logMocks.unsubscribe.mockClear()
    logMocks.onLines = null
    logMocks.onEnd = null

    const wrapper = mount(RuntimeDrawer, {
      props: {
        initialTab: 'logs',
        open: true,
        targetId: 'ctr-1',
        targetType: 'container',
        title: 'api.1',
      },
      global: {
        stubs: {
          RangePicker: true,
        },
      },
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
})
