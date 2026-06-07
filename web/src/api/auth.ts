import { ref } from 'vue'

const STORAGE_KEY = 'driftlock.token'

let _initialized = false
const _token = ref<string | null>(null)

function ensureInit() {
  if (_initialized) return
  _initialized = true
  _token.value = localStorage.getItem(STORAGE_KEY)
}

export function useAuthToken() {
  function getToken(): string | null {
    ensureInit()
    return _token.value
  }

  function setToken(token: string) {
    _token.value = token
    localStorage.setItem(STORAGE_KEY, token)
  }

  function clearToken() {
    _token.value = null
    localStorage.removeItem(STORAGE_KEY)
  }

  return { getToken, setToken, clearToken, token: _token }
}
