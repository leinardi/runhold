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

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { defineComponent } from 'vue'
import { mount } from '@vue/test-utils'

const mockPush = vi.fn()
const mockToggle = vi.fn()
const mockOpenPalette = vi.fn()

vi.mock('vue-router', () => ({
  useRouter: () => ({ push: mockPush }),
}))
vi.mock('@/composables/useSidebar', () => ({
  useSidebar: () => ({ toggle: mockToggle }),
}))
vi.mock('@/composables/useCommandPalette', () => ({
  useCommandPalette: () => ({ open: mockOpenPalette }),
}))

function fireKey(opts: Partial<KeyboardEventInit>) {
  window.dispatchEvent(new KeyboardEvent('keydown', opts))
}

describe('useKeyboardNav / onKeyDown', () => {
  let wrapper: ReturnType<typeof mount>

  beforeEach(async () => {
    vi.clearAllMocks()
    const { useKeyboardNav } = await import('./useKeyboardNav')
    wrapper = mount(
      defineComponent({
        setup() { useKeyboardNav() },
        template: '<div/>',
      }),
      { attachTo: document.body },
    )
  })

  afterEach(() => {
    wrapper.unmount()
  })

  it('Cmd+K opens the command palette', () => {
    fireKey({ key: 'k', metaKey: true })
    expect(mockOpenPalette).toHaveBeenCalledOnce()
  })

  it('Ctrl+K opens the command palette', () => {
    fireKey({ key: 'k', ctrlKey: true })
    expect(mockOpenPalette).toHaveBeenCalledOnce()
  })

  it('\\ toggles the sidebar', () => {
    fireKey({ key: '\\' })
    expect(mockToggle).toHaveBeenCalledOnce()
  })

  it('g then d navigates to /', async () => {
    fireKey({ key: 'g' })
    fireKey({ key: 'd' })
    expect(mockPush).toHaveBeenCalledWith('/')
  })

  it('g then w navigates to /workloads', () => {
    fireKey({ key: 'g' })
    fireKey({ key: 'w' })
    expect(mockPush).toHaveBeenCalledWith('/workloads')
  })

  it('g then c navigates to /containers', () => {
    fireKey({ key: 'g' })
    fireKey({ key: 'c' })
    expect(mockPush).toHaveBeenCalledWith('/containers')
  })

  it('g then n navigates to /nodes', () => {
    fireKey({ key: 'g' })
    fireKey({ key: 'n' })
    expect(mockPush).toHaveBeenCalledWith('/nodes')
  })

  it('g then r navigates to /resources/networks', () => {
    fireKey({ key: 'g' })
    fireKey({ key: 'r' })
    expect(mockPush).toHaveBeenCalledWith('/resources/networks')
  })

  it('g then a navigates to /activity', () => {
    fireKey({ key: 'g' })
    fireKey({ key: 'a' })
    expect(mockPush).toHaveBeenCalledWith('/activity')
  })

  it('g then s navigates to /settings', () => {
    fireKey({ key: 'g' })
    fireKey({ key: 's' })
    expect(mockPush).toHaveBeenCalledWith('/settings')
  })

  it('g then unknown key does not navigate', () => {
    fireKey({ key: 'g' })
    fireKey({ key: 'z' })
    expect(mockPush).not.toHaveBeenCalled()
  })

  it('ignores keys when input is focused', () => {
    const input = document.createElement('input')
    document.body.appendChild(input)
    input.focus()
    fireKey({ key: '\\' })
    expect(mockToggle).not.toHaveBeenCalled()
    input.remove()
  })

  it('ignores keys with modifier (altKey)', () => {
    fireKey({ key: 'g', altKey: true })
    fireKey({ key: 'd' })
    expect(mockPush).not.toHaveBeenCalled()
  })

  it('ignores keys with modifier (ctrlKey) unless Ctrl+K', () => {
    fireKey({ key: 'g', ctrlKey: true })
    fireKey({ key: 'd' })
    expect(mockPush).not.toHaveBeenCalled()
  })
})
