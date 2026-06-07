import { onMounted, onUnmounted } from 'vue'
import { useRouter } from 'vue-router'
import { useSidebar } from './useSidebar'
import { useCommandPalette } from './useCommandPalette'

const G_CHORD_TIMEOUT = 1500

const CHORD_ROUTES: Record<string, string> = {
  d: '/',
  w: '/workloads',
  c: '/containers',
  n: '/nodes',
  r: '/resources/networks',
  m: '/maintenance',
  a: '/activity',
  s: '/settings',
}

export function useKeyboardNav() {
  const router = useRouter()
  const { toggle } = useSidebar()
  const { open: openPalette } = useCommandPalette()

  let gPressed = false
  let gTimer: ReturnType<typeof setTimeout> | null = null

  function isInputFocused(): boolean {
    const el = document.activeElement
    if (!el) return false
    const tag = el.tagName.toLowerCase()
    return tag === 'input' || tag === 'textarea' || tag === 'select' || (el as HTMLElement).isContentEditable
  }

  function resolveChord(key: string, e: KeyboardEvent) {
    gPressed = false
    if (gTimer) clearTimeout(gTimer)
    const route = CHORD_ROUTES[key]
    if (route) {
      e.preventDefault()
      void router.push(route)
    }
  }

  function armChord() {
    gPressed = true
    gTimer = setTimeout(() => { gPressed = false }, G_CHORD_TIMEOUT)
  }

  // fallow-ignore-next-line complexity
  function onKeyDown(e: KeyboardEvent) {
    if ((e.metaKey || e.ctrlKey) && e.key === 'k') { e.preventDefault(); openPalette(); return }
    if (isInputFocused()) return
    if (e.metaKey || e.ctrlKey || e.altKey) return
    const key = e.key
    if (key === '\\') { toggle(); return }
    if (gPressed) { resolveChord(key, e); return }
    if (key === 'g') armChord()
  }

  onMounted(() => window.addEventListener('keydown', onKeyDown))
  onUnmounted(() => {
    window.removeEventListener('keydown', onKeyDown)
    if (gTimer) clearTimeout(gTimer)
  })
}
