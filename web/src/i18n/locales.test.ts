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
import { basename, join } from 'node:path'
import { fileURLToPath } from 'node:url'
import { describe, expect, it, vi } from 'vitest'
import { appT } from '@/test/i18n'
import { inLocale } from '@/test/inLocale'
import { SUPPORTED_LOCALES } from './index'
import { pluralForms, pluralRules } from './plurals'

type Catalog = Record<string, unknown>

const HERE = fileURLToPath(new URL('.', import.meta.url))
const SRC = join(HERE, '..')

// Read as JSON rather than imported: the i18n plugin compiles imported catalogs into message ASTs.
function files(locale: string): [string, Catalog][] {
  const dir = join(HERE, 'locales', locale)
  return readdirSync(dir).filter(file => file.endsWith('.json'))
    .map(file => [file, JSON.parse(readFileSync(join(dir, file), 'utf8')) as Catalog])
}

function flatten(catalog: Catalog, prefix = '', out: Record<string, string> = {}): Record<string, string> {
  for (const [key, value] of Object.entries(catalog)) {
    const path = prefix ? `${prefix}.${key}` : key
    if (typeof value === 'string') out[path] = value
    else flatten(value as Catalog, path, out)
  }
  return out
}

const messagesOf = (locale: string) => flatten(Object.assign({}, ...files(locale).map(([, file]) => file)) as Catalog)

const forms = (message: string) => message.split('|').map(form => form.trim())

// The named placeholders a message interpolates, each once: a translation may reorder them, but a
// missing one drops a value from the sentence and an extra one renders literally.
const placeholders = (message: string) => [...new Set(message.match(/\{\w+\}/g) ?? [])].sort()

const en = messagesOf('en')

// Plural forms that leave their count out on purpose ("every minute"). Only a form that takes a
// single number may: never the first one of Russian or Ukrainian, which takes 21 as well as 1. The
// French and the Portuguese one take 0 as well, which no schedule has.
const COUNT_OMITTED: readonly { locales: readonly string[], key: string, form: number, placeholder: string }[] = [
  { locales: ['cs', 'de', 'es', 'fr', 'it', 'nl', 'pl', 'pt-BR', 'sv'], key: 'maintenance.schedule.everyMinutes', form: 0, placeholder: '{n}' },
  { locales: ['cs', 'de', 'es', 'fr', 'it', 'nl', 'pl', 'pt-BR', 'sv'], key: 'maintenance.schedule.everyHours', form: 0, placeholder: '{n}' },
]

const COUNTS = [0, 1, 2, 5, 11, 12, 21, 22, 25, 1_000_000]

describe.each(SUPPORTED_LOCALES)('the %s catalog', (locale) => {
  const messages = messagesOf(locale)
  const omitted = COUNT_OMITTED.filter(entry => entry.locales.includes(locale))

  it('has exactly the English files and keys', () => {
    expect(files(locale).map(([file]) => file)).toEqual(files('en').map(([file]) => file))
    expect(Object.keys(messages).sort()).toEqual(Object.keys(en).sort())
  })

  // A message is plural when its English is, so a key means the same thing in every catalog.
  it('gives a plural message as many forms as the language has, and any other one', () => {
    const wrong = Object.keys(en).filter((key) => {
      const own = forms(messages[key]!)
      return own.includes('') || own.length !== (forms(en[key]!).length > 1 ? pluralForms(locale) : 1)
    })
    expect(wrong).toEqual([])
  })

  it('interpolates the same values as English, in every form', () => {
    const wrong = Object.keys(en).flatMap(key => forms(messages[key]!).map((form, index) => ({ key, index, form })))
      .filter(({ key, index, form }) => {
        const left = omitted.filter(entry => entry.key === key && entry.form === index).map(entry => entry.placeholder)
        return [...placeholders(form), ...left].sort().join() !== placeholders(en[key]!).join()
      })
    expect(wrong).toEqual([])
  })

  it('leaves a count out only of a form that takes one number', () => {
    const rule = pluralRules([locale])[locale]!
    for (const { key, form } of omitted) {
      const taken = Array.from({ length: 200 }, (_, n) => n).filter(n => n > 0 && rule(n, pluralForms(locale)) === form)
      expect(taken, key).toHaveLength(1)
    }
  })

  it('renders every message at every kind of count', () => {
    const warning = vi.spyOn(console, 'warn').mockImplementation(() => {})
    const rendered = inLocale(locale, () => Object.keys(messages).flatMap(key => COUNTS.map((count) => {
      const named = Object.fromEntries(placeholders(messages[key]!).map(name => [name.slice(1, -1), 'x']))
      return { key, text: appT(key, named, count) }
    })))
    expect(rendered.filter(({ key, text }) => text === key || /[{}|]/.test(text))).toEqual([])
    expect(warning).not.toHaveBeenCalled()
    warning.mockRestore()
  })
})

// The arguments of the call whose "(" is at start, as source text.
function argumentsAt(source: string, start: number): string[] {
  const args = ['']
  let depth = 0
  for (const char of source.slice(start + 1)) {
    if ('([{'.includes(char)) depth++
    if (')]}'.includes(char) && depth-- === 0) break
    if (char === ',' && depth === 0) args.push('')
    else args[args.length - 1] += char
  }
  return args.filter(arg => arg.trim() !== '')
}

// A plural message shown without its count always takes one form, which English hides better than
// most languages do.
it('passes the count to every plural message', () => {
  const plural = new Set(Object.keys(en).filter(key => forms(en[key]!).length > 1))
  const sources = readdirSync(SRC, { recursive: true, encoding: 'utf8' })
    .filter(file => /\.(vue|ts)$/.test(file) && !file.endsWith('.test.ts') && !file.startsWith('test/'))
  const calls = sources.flatMap((file) => {
    const source = readFileSync(join(SRC, file), 'utf8')
    return [...source.matchAll(/\bt\(\s*'([\w.-]+)'/g)]
      .filter(([, key]) => plural.has(key!))
      .map(match => ({ where: `${basename(file)}: ${match[1]}`, args: argumentsAt(source, match.index + 1) }))
  })
  expect(calls.length).toBeGreaterThan(40)
  // t(key, count) or t(key, named, count).
  expect(calls.filter(({ args }) => args.length < 2 || (args.length === 2 && args[1]!.trim().startsWith('{')))
    .map(({ where }) => where)).toEqual([])
})
