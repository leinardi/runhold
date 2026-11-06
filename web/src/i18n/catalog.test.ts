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

// @vitest-environment node
// Node, not jsdom, so import.meta.url is a file URL the catalogs can be read from.
import { readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it } from 'vitest'

type Catalog = Record<string, unknown>

// Read as JSON rather than imported: the i18n plugin compiles imported catalogs into message ASTs.
function load(locale: string): Catalog {
  const dir = join(fileURLToPath(new URL('.', import.meta.url)), 'locales', locale)
  return Object.assign({}, ...readdirSync(dir)
    .filter(file => file.endsWith('.json'))
    .map(file => JSON.parse(readFileSync(join(dir, file), 'utf8')) as Catalog)) as Catalog
}

function flatten(catalog: Catalog, prefix = '', out: Record<string, string> = {}): Record<string, string> {
  for (const [key, value] of Object.entries(catalog)) {
    const path = prefix ? `${prefix}.${key}` : key
    if (typeof value === 'string') out[path] = value
    else flatten(value as Catalog, path, out)
  }
  return out
}

// The named placeholders a message interpolates, each once: a translation may reorder them, but a
// missing one drops a value from the sentence and an extra one renders literally.
function placeholders(message: string): string[] {
  return [...new Set(message.match(/\{\w+\}/g) ?? [])].sort()
}

const en = flatten(load('en'))

describe.each([['it', flatten(load('it'))]])('the %s catalog', (_locale, translated) => {
  it('has exactly the English keys', () => {
    expect(Object.keys(translated).sort()).toEqual(Object.keys(en).sort())
  })

  // Plural forms may differ in number between languages (English "{n} removed" is invariable where
  // Italian agrees), so only the placeholders are compared.
  it('interpolates the same placeholders as English', () => {
    const mismatched = Object.keys(en).filter(key =>
      key in translated && placeholders(en[key]!).join() !== placeholders(translated[key]!).join())
    expect(mismatched).toEqual([])
  })
})
