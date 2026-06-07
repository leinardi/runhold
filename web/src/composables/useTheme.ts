import { onScopeDispose, ref } from 'vue'

export type Theme = 'system' | 'light' | 'dark'

const STORAGE_KEY = 'driftlock.theme'
const theme = ref<Theme>('system')

function isTheme(value: string | null): value is Theme {
  return value === 'system' || value === 'light' || value === 'dark'
}

function resolveEffective(t: Theme): 'light' | 'dark' {
  if (t !== 'system') return t
  return window.matchMedia('(prefers-color-scheme: dark)').matches ? 'dark' : 'light'
}

function apply(t: Theme) {
  document.documentElement.dataset.theme = resolveEffective(t)
}

export function useTheme() {
  function setTheme(t: Theme) {
    theme.value = t
    localStorage.setItem(STORAGE_KEY, t)
    apply(t)
  }

  function initTheme() {
    const stored = localStorage.getItem(STORAGE_KEY)
    theme.value = isTheme(stored) ? stored : 'system'
    apply(theme.value)

    const mq = window.matchMedia('(prefers-color-scheme: dark)')
    const handler = () => { if (theme.value === 'system') apply('system') }
    mq.addEventListener('change', handler)
    onScopeDispose(() => mq.removeEventListener('change', handler))
  }

  return { theme, setTheme, initTheme }
}
