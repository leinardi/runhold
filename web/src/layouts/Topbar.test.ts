import { ref } from 'vue'
import { describe, expect, it, vi, beforeEach } from 'vitest'
import { flushPromises, mount } from '@vue/test-utils'
import Topbar from './Topbar.vue'
import { makeTestI18n } from '@/test/i18n'

const invalidateQueries = vi.fn().mockResolvedValue(undefined)
const isConnected = ref(true)

vi.mock('vue-router', () => ({
  useRoute: () => ({ path: '/workloads', name: 'workloads', params: {} }),
}))

vi.mock('@tanstack/vue-query', () => ({
  useQueryClient: () => ({ invalidateQueries }),
}))

vi.mock('@/composables/useConnectionState', () => ({
  useConnectionState: () => ({ isConnected }),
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
    isConnected.value = true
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
    isConnected.value = false
    const wrapper = mount(Topbar, { global: { stubs, plugins: [makeTestI18n()] } })

    const refreshBtn = wrapper.find('button[aria-label*="Refresh backend data"]')
    await refreshBtn.trigger('click')
    await flushPromises()

    expect(invalidateQueries).not.toHaveBeenCalled()
  })
})
