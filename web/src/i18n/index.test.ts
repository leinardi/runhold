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
import { describe, expect, it } from 'vitest'
import { CATALOGS, detectLocale, resolveLocale, SUPPORTED_LOCALES } from './index'

// Listed here rather than read from the app: the rules hold for languages before they ship.
const LIST = ['en', 'it', 'de', 'pt-BR', 'zh-CN']

describe('resolveLocale', () => {
  it.each([
    ['it', 'it'], ['IT', 'it'], ['pt', 'pt-BR'], ['pt-PT', 'pt-BR'], ['PT-br', 'pt-BR'],
    ['zh', 'zh-CN'], ['zh-CN', 'zh-CN'], ['zh-SG', 'zh-CN'], ['zh-Hans', 'zh-CN'], ['zh-Hans-HK', 'zh-CN'],
  ])('reads %s as %s', (tag, locale) => expect(resolveLocale(tag, LIST)).toBe(locale))

  it.each(['zh-TW', 'zh-HK', 'zh-MO', 'zh-Hant', 'zh-Hant-TW', 'ja', 'de-AT', ''])('has no language for %s', (tag) => {
    expect(resolveLocale(tag, LIST)).toBeNull()
  })
})

describe('detectLocale', () => {
  it.each<[string[], string]>([
    [['de-AT', 'it'], 'de'],
    [['ja', 'it-CH'], 'it'],
    [['zh-TW', 'de'], 'de'],
    [['zh-TW'], 'en'],
    [['zh-SG'], 'zh-CN'],
    [['pt-PT'], 'pt-BR'],
    [['en-GB', 'de'], 'en'],
    [['ja'], 'en'],
    [[], 'en'],
  ])('opens %j in %s', (languages, locale) => expect(detectLocale(languages, LIST)).toBe(locale))

  it('offers only a language that ships', () => expect(detectLocale(['ja', 'fi'])).toBe('en'))
})

describe('the registry', () => {
  it('loads a catalog for every language but English', () => {
    expect(Object.keys(CATALOGS).sort()).toEqual(SUPPORTED_LOCALES.filter(locale => locale !== 'en').sort())
  })
})
