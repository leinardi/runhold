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
import { mount } from '@vue/test-utils'
import TerminalSession from './TerminalSession.vue'
import { makeTestI18n } from '@/test/i18n'
import { COMPACT_QUERY } from '@/composables/useMediaQuery'
import type { TerminalStreamHandlers } from '@/composables/useTerminalStream'

const streamMocks = vi.hoisted(() => ({
  useTerminalStream: vi.fn(),
  close: vi.fn(),
  sendInput: vi.fn(),
  sendResize: vi.fn(),
}))

vi.mock('@/composables/useTerminalStream', () => ({
  useTerminalStream: streamMocks.useTerminalStream,
}))

const xtermMocks = vi.hoisted(() => ({
  write: vi.fn(),
  open: vi.fn(),
  dispose: vi.fn(),
  loadAddon: vi.fn(),
  onData: vi.fn(),
  reset: vi.fn(),
  focus: vi.fn(),
  fit: vi.fn(),
}))

vi.mock('@xterm/xterm', () => ({
  // Must be a real `function` (not an arrow function) so `new Terminal(...)` in the component
  // works — arrow functions can never be constructors.
  Terminal: vi.fn().mockImplementation(function TerminalMock() {
    return {
      cols: 80,
      rows: 24,
      open: xtermMocks.open,
      write: xtermMocks.write,
      dispose: xtermMocks.dispose,
      loadAddon: xtermMocks.loadAddon,
      onData: xtermMocks.onData,
      reset: xtermMocks.reset,
      focus: xtermMocks.focus,
    }
  }),
}))

vi.mock('@xterm/addon-fit', () => ({
  FitAddon: vi.fn().mockImplementation(function FitAddonMock() {
    return { fit: xtermMocks.fit }
  }),
}))

vi.mock('@xterm/xterm/css/xterm.css', () => ({}))

class MockResizeObserver {
  observe = vi.fn()
  disconnect = vi.fn()
}

let lastHandlers: TerminalStreamHandlers | null = null

function mountSession() {
  return mount(TerminalSession, {
    props: { containerId: 'ctr-1' },
    global: { plugins: [makeTestI18n()] },
    attachTo: document.body,
  })
}

describe('TerminalSession', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.stubGlobal('ResizeObserver', MockResizeObserver)
    lastHandlers = null
    streamMocks.useTerminalStream.mockImplementation((_params: unknown, handlers: TerminalStreamHandlers) => {
      lastHandlers = handlers
      return { sendInput: streamMocks.sendInput, sendResize: streamMocks.sendResize, close: streamMocks.close }
    })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('connects on mount with the container id', () => {
    mountSession()
    expect(streamMocks.useTerminalStream).toHaveBeenCalledTimes(1)
    const [params] = streamMocks.useTerminalStream.mock.calls[0] as [{ containerId: string; cmd?: string }]
    expect(params.containerId).toBe('ctr-1')
    expect(params.cmd).toBeUndefined()
  })

  it('shows the connecting state before the session starts', () => {
    const wrapper = mountSession()
    expect(wrapper.text()).toContain('Connecting')
  })

  it('writes stdout bytes to the terminal once running', async () => {
    const wrapper = mountSession()
    lastHandlers!.onStarted('/bin/bash')
    await wrapper.vm.$nextTick()
    expect(wrapper.text()).toContain('running as /bin/bash')

    const bytes = new TextEncoder().encode('hello')
    lastHandlers!.onStdout(bytes)
    expect(xtermMocks.write).toHaveBeenCalledWith(bytes)
  })

  it('forwards xterm keystrokes as stdin only while running', () => {
    mountSession()
    const onDataCb = xtermMocks.onData.mock.calls[0][0] as (data: string) => void

    onDataCb('a')
    expect(streamMocks.sendInput).not.toHaveBeenCalled()

    lastHandlers!.onStarted('/bin/sh')
    onDataCb('a')
    expect(streamMocks.sendInput).toHaveBeenCalledWith(new TextEncoder().encode('a'))
  })

  it('shows the exit state with a New session retry action', async () => {
    const wrapper = mountSession()
    lastHandlers!.onExit(1, 'eof')
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('exited (1)')
    const retryBtn = wrapper.findAll('button').find((b) => b.text().includes('New session'))
    expect(retryBtn).toBeTruthy()

    streamMocks.useTerminalStream.mockClear()
    await retryBtn!.trigger('click')
    expect(streamMocks.useTerminalStream).toHaveBeenCalledTimes(1)
  })

  it('shows the shell_not_found state with a custom-command retry', async () => {
    const wrapper = mountSession()
    lastHandlers!.onError('shell_not_found', 'tried /bin/bash, /bin/sh: no shell found')
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('No shell could be attached')
    expect(wrapper.text()).toContain('tried /bin/bash, /bin/sh: no shell found')

    const input = wrapper.find('input[type="text"]')
    await input.setValue('/busybox/sh')
    const runBtn = wrapper.findAll('button').find((b) => b.text().includes('Run command'))

    streamMocks.useTerminalStream.mockClear()
    await runBtn!.trigger('click')

    expect(streamMocks.useTerminalStream).toHaveBeenCalledTimes(1)
    const [params] = streamMocks.useTerminalStream.mock.calls[0] as [{ cmd?: string }]
    expect(params.cmd).toBe('/busybox/sh')
  })

  it('shows a generic error state for non-shell_not_found errors', async () => {
    const wrapper = mountSession()
    lastHandlers!.onError('internal', 'failed to start terminal session')
    await wrapper.vm.$nextTick()

    expect(wrapper.text()).toContain('failed to start terminal session')
    expect(wrapper.findAll('button').some((b) => b.text().includes('Retry'))).toBe(true)
  })

  it('closes the stream on unmount', () => {
    const wrapper = mountSession()
    wrapper.unmount()
    expect(streamMocks.close).toHaveBeenCalled()
  })
})

// viewports.md: "xterm.js terminal: full-screen sheet on mobile; on-screen toolbar exposes Esc, Tab,
// Ctrl, arrow keys". A soft keyboard has none of them, and a shell without Esc, Tab or Ctrl-C is not
// one anyone can work in.
describe('TerminalSession mobile key toolbar', () => {
  beforeEach(() => {
    vi.clearAllMocks()
    vi.stubGlobal('ResizeObserver', MockResizeObserver)
    vi.stubGlobal('matchMedia', (query: string) => ({
      matches: query === COMPACT_QUERY,
      addEventListener: vi.fn(),
      removeEventListener: vi.fn(),
    }))
    lastHandlers = null
    streamMocks.useTerminalStream.mockImplementation((_params: unknown, handlers: TerminalStreamHandlers) => {
      lastHandlers = handlers
      return { sendInput: streamMocks.sendInput, sendResize: streamMocks.sendResize, close: streamMocks.close }
    })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  async function runningSession() {
    const wrapper = mountSession()
    lastHandlers!.onStarted('/bin/sh')
    await wrapper.vm.$nextTick()

    return wrapper
  }

  function keyButton(wrapper: Awaited<ReturnType<typeof runningSession>>, label: string) {
    return wrapper.findAll('.term-key').find((button) =>
      button.text() === label || button.attributes('aria-label') === label)!
  }

  it('appears only once a session is running', async () => {
    const wrapper = mountSession()
    expect(wrapper.find('.term-keys').exists()).toBe(false)

    lastHandlers!.onStarted('/bin/sh')
    await wrapper.vm.$nextTick()

    expect(wrapper.find('.term-keys').exists()).toBe(true)
  })

  it('sends the escape sequence a real key would', async () => {
    const wrapper = await runningSession()

    await keyButton(wrapper, 'Esc').trigger('click')
    expect(streamMocks.sendInput).toHaveBeenCalledWith(new TextEncoder().encode('\u001b'))

    // Focus goes back to the terminal after every toolbar press: a soft keyboard closes the moment
    // its input loses focus, and an operator who tapped Esc wants to keep typing.
    expect(xtermMocks.focus).toHaveBeenCalled()

    await keyButton(wrapper, 'Tab').trigger('click')
    expect(streamMocks.sendInput).toHaveBeenLastCalledWith(new TextEncoder().encode('\t'))

    await keyButton(wrapper, 'Up arrow').trigger('click')
    expect(streamMocks.sendInput).toHaveBeenLastCalledWith(new TextEncoder().encode('\u001b[A'))
  })

  // There is no chord to press on a touch screen: Ctrl arms the next key and disarms itself, and
  // the key it applies to comes from the soft keyboard, which is why it is applied on the way in
  // rather than by the toolbar.
  it('arms Ctrl for the next key typed, then disarms', async () => {
    const wrapper = await runningSession()
    const onDataCb = xtermMocks.onData.mock.calls[0][0] as (data: string) => void

    await keyButton(wrapper, 'Ctrl').trigger('click')
    expect(keyButton(wrapper, 'Ctrl').attributes('aria-pressed')).toBe('true')

    onDataCb('c')
    // 0x03 — the control character for C, which is what Ctrl-C is.
    expect(streamMocks.sendInput).toHaveBeenLastCalledWith(new TextEncoder().encode('\u0003'))

    await wrapper.vm.$nextTick()
    expect(keyButton(wrapper, 'Ctrl').attributes('aria-pressed')).toBe('false')

    onDataCb('c')
    expect(streamMocks.sendInput).toHaveBeenLastCalledWith(new TextEncoder().encode('c'))
  })

  // Ctrl means nothing for an arrow key. Spending the modifier on it would leave the operator
  // typing the next key unmodified without knowing the armed Ctrl had gone.
  it('keeps Ctrl armed for a key it cannot modify', async () => {
    const wrapper = await runningSession()

    await keyButton(wrapper, 'Ctrl').trigger('click')
    await keyButton(wrapper, 'Up arrow').trigger('click')

    expect(streamMocks.sendInput).toHaveBeenLastCalledWith(new TextEncoder().encode('\u001b[A'))
    expect(keyButton(wrapper, 'Ctrl').attributes('aria-pressed')).toBe('true')
  })

  // A character that uppercases to two would otherwise be read as its first letter — 0x13 is XOFF,
  // which freezes the terminal's output and looks like a hang.
  it('sends a character Ctrl cannot modify as typed', async () => {
    const wrapper = await runningSession()
    const onDataCb = xtermMocks.onData.mock.calls[0][0] as (data: string) => void

    await keyButton(wrapper, 'Ctrl').trigger('click')
    onDataCb('ß')

    expect(streamMocks.sendInput).toHaveBeenLastCalledWith(new TextEncoder().encode('ß'))
  })
})
