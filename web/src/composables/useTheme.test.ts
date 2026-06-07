import { beforeEach, describe, expect, it, vi } from 'vitest'

describe('useTheme', () => {
  beforeEach(() => {
    vi.resetModules()
    const storage = new Map<string, string>()
    vi.stubGlobal('localStorage', {
      clear: vi.fn(() => storage.clear()),
      getItem: vi.fn((key: string) => storage.get(key) ?? null),
      removeItem: vi.fn((key: string) => storage.delete(key)),
      setItem: vi.fn((key: string, value: string) => storage.set(key, value)),
    })
    localStorage.clear()
    document.documentElement.removeAttribute('data-theme')
    vi.stubGlobal('matchMedia', vi.fn(() => ({
      addEventListener: vi.fn(),
      matches: false,
      removeEventListener: vi.fn(),
    })))
  })

  it('falls back to system for invalid persisted theme values', async () => {
    localStorage.setItem('driftlock.theme', 'sepia')
    const { useTheme } = await import('./useTheme')

    const { initTheme, theme } = useTheme()
    initTheme()

    expect(theme.value).toBe('system')
    expect(document.documentElement.dataset.theme).toBe('light')
  })
})
