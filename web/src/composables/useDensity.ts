import { ref } from 'vue'

type Density = 'comfortable' | 'compact'

const STORAGE_KEY = 'driftlock.density'
const density = ref<Density>('comfortable')

export function useDensity() {
  function setDensity(d: Density) {
    density.value = d
    localStorage.setItem(STORAGE_KEY, d)
    document.documentElement.dataset.density = d
  }

  function initDensity() {
    const stored = localStorage.getItem(STORAGE_KEY)
    density.value = stored === 'comfortable' || stored === 'compact' ? stored : 'comfortable'
    document.documentElement.dataset.density = density.value
  }

  return { density, setDensity, initDensity }
}
