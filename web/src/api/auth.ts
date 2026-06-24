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

const STORAGE_KEY = 'runhold.token'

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
