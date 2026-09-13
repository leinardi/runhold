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

import { ref, watch } from 'vue'

export interface ParsedInputOptions<T, P> {
  /** The committed value the field displays. */
  source: () => T | null
  format: (value: T | null) => string
  /** Reads typed text; null means it could not be understood. */
  parse: (text: string) => P | null
  /** An emptied field clears the value. */
  onEmpty: () => void
  onParsed: (parsed: P) => void
}

/**
 * The typed-text half of a picker field: the text shown, whether the last typed value failed to
 * parse, and the commit on blur or Enter. An unparseable entry is kept on screen and flagged rather
 * than silently reverted, so the operator can see what they typed and fix it.
 */
export function useParsedInput<T, P>(options: ParsedInputOptions<T, P>) {
  const text = ref('')
  const parseError = ref(false)

  watch(options.source, (value) => {
    text.value = options.format(value)
  }, { immediate: true })

  /** Shows a committed value and clears any earlier parse error. */
  function show(value: T | null) {
    parseError.value = false
    text.value = options.format(value)
  }

  function parseTyped() {
    if (!text.value.trim()) {
      options.onEmpty()
      return
    }
    const parsed = options.parse(text.value)
    if (!parsed) {
      parseError.value = true
      return
    }
    options.onParsed(parsed)
  }

  return { text, parseError, show, parseTyped }
}
