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
  format: (value: T | null, locale: string) => string
  /** Whether two values are the same, which a new object from the parent may still be. */
  same: (a: T | null, b: T | null) => boolean
  /** Reads typed text as the given locale writes it; null means it could not be understood. */
  parse: (text: string, locale: string) => P | null
  /** The UI's language, which the text is written in and read by. */
  locale: () => string
  /** An emptied field clears the value. */
  onEmpty: () => void
  onParsed: (parsed: P) => void
}

/**
 * The typed-text half of a picker field: the text shown, whether the last typed value failed to
 * parse, and the commit on blur or Enter. An unparseable entry is kept on screen and flagged rather
 * than silently reverted, so the operator can see what they typed and fix it.
 *
 * A language change rewrites the text only while it is what the field itself displayed. A typed entry
 * not yet committed stays, with its error, and is still read by the language it was typed in: the
 * same numbers are another date in another language.
 */
export function useParsedInput<T, P>(options: ParsedInputOptions<T, P>) {
  const text = ref('')
  const parseError = ref(false)
  // What the field last displayed, so an entry the operator typed can be told from it.
  let shownValue: T | null = null
  let shownText = ''
  let shownIn = options.locale()
  let typedIn = shownIn

  function display(value: T | null) {
    shownIn = options.locale()
    typedIn = shownIn
    shownValue = value
    shownText = options.format(value, shownIn)
    text.value = shownText
  }

  // A new value from outside replaces the text, so an error about the text it replaced goes too. A
  // parent may hand over the same value as a new object on each render: that replaces nothing, and
  // a refused entry stays on screen with its error.
  let started = false
  watch(options.source, (value) => {
    if (started && options.same(value, shownValue)) {
      shownValue = value
      return
    }
    started = true
    parseError.value = false
    display(value)
  }, { immediate: true })

  // Synchronous, so a language change right after a keystroke still finds which one it was typed in.
  watch(text, (value) => {
    typedIn = value === shownText ? shownIn : options.locale()
  }, { flush: 'sync' })

  watch(options.locale, () => {
    if (text.value === shownText) display(shownValue)
  })

  /** Shows a committed value and clears any earlier parse error. */
  function show(value: T | null) {
    parseError.value = false
    display(value)
  }

  function parseTyped() {
    if (!text.value.trim()) {
      options.onEmpty()
      return
    }
    const parsed = options.parse(text.value, typedIn)
    if (!parsed) {
      parseError.value = true
      return
    }
    options.onParsed(parsed)
  }

  return { text, parseError, show, parseTyped }
}
