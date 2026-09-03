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

import { ref } from 'vue'
import { describe, expect, it, vi, beforeEach } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import Topbar from './Topbar.vue'
import { makeTestI18n } from '@/test/i18n'

const invalidateQueries = vi.fn().mockResolvedValue(undefined)
const isUnreachable = ref(false)

vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/workloads', name: 'workloads', params: {} }),
}))

vi.mock('@tanstack/vue-query', () => ({
  useQueryClient: () => ({ invalidateQueries }),
}))

vi.mock('@/composables/useConnectionState', () => ({
  useConnectionState: () => ({ isUnreachable }),
}))

vi.mock('@/composables/useSidebar', () => ({
  useSidebar: () => ({ toggleMobile: vi.fn() }),
}))

vi.mock('@/composables/useCommandPalette', () => ({
  useCommandPalette: () => ({ open: vi.fn() }),
}))

vi.mock('@/composables/useTheme', () => ({
  useTheme: () => ({ theme: ref('system'), setTheme: vi.fn() }),
}))

// fallow-ignore-next-line code-duplication
vi.mock('@/composables/useToast', () => ({
  useToast: () => ({ error: vi.fn(), success: vi.fn() }),
}))


vi.mock('@/lib/shortcuts', () => ({
  commandPaletteShortcutLabel: () => '⌘K',
}))

vi.mock('@vueuse/core', () => ({
  useIntervalFn: () => ({ pause: vi.fn(), resume: vi.fn() }),
  useEventListener: vi.fn(),
}))

const stubs = {
  ChevronDown: true,
  Menu: true,
  Monitor: true,
  Moon: true,
  RefreshCw: true,
  Search: true,
  Sun: true,
}

describe('Topbar refresh button', () => {
  beforeEach(() => {
    invalidateQueries.mockClear()
    isUnreachable.value = false
  })

  it('invalidates all queries on refresh', async () => {
    const wrapper = mount(Topbar, { global: { stubs, plugins: [makeTestI18n()] } })

    const refreshBtn = wrapper.find('button[aria-label*="Refresh backend data"]')
    await refreshBtn.trigger('click')
    await flushPromises()

    expect(invalidateQueries).toHaveBeenCalledOnce()
    expect(invalidateQueries).toHaveBeenCalledWith()
  })

  it('does not call invalidateQueries when disconnected', async () => {
    isUnreachable.value = true
    const wrapper = mount(Topbar, { global: { stubs, plugins: [makeTestI18n()] } })

    const refreshBtn = wrapper.find('button[aria-label*="Refresh backend data"]')
    await refreshBtn.trigger('click')
    await flushPromises()

    expect(invalidateQueries).not.toHaveBeenCalled()
  })
})

describe('Topbar controller health', () => {
  beforeEach(() => {
    isUnreachable.value = false
  })

  it('pulses the health dot while connected', () => {
    const wrapper = mount(Topbar, { global: { stubs, plugins: [makeTestI18n()] } })

    expect(wrapper.find('.topbar__health-dot').classes()).toContain('pulse')
  })

  it('keeps the health dot static while disconnected', () => {
    isUnreachable.value = true
    const wrapper = mount(Topbar, { global: { stubs, plugins: [makeTestI18n()] } })

    expect(wrapper.find('.topbar__health-dot').classes()).not.toContain('pulse')
  })
})
