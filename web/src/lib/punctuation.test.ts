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
import { afterEach, describe, expect, it } from 'vitest'
import { i18n } from '@/i18n'
import { midSentence } from './midSentence'
import { joinClauses, joinNames, joinSentences, withAside } from './punctuation'
import { unitLabels } from './units'

// A language is set by name: the marks are the same table whether or not its catalog ships yet.
function speak(locale: string) {
  (i18n.global.locale as { value: string }).value = locale
}

afterEach(() => speak('en'))

describe('joined texts', () => {
  it('joins with western marks', () => {
    expect(joinNames(['castor', 'pollux'])).toBe('castor, pollux')
    expect(joinClauses(['a, b', 'c'])).toBe('a, b; c')
    expect(joinSentences(['One.', null, 'Two.', undefined, ''])).toBe('One. Two.')
    expect(withAside('semver pinned', 12)).toBe('semver pinned (12)')
  })

  it('joins Chinese with full-width marks and no spaces', () => {
    speak('zh-CN')
    expect(joinNames(['castor', 'pollux'])).toBe('castor、pollux')
    expect(joinSentences(['一。', '二。'])).toBe('一。二。')
    expect(withAside('sh', '自定义')).toBe('sh（自定义）')
  })
})

describe('midSentence', () => {
  it('lowercases a name, but a German noun', () => {
    expect(midSentence('Volume')).toBe('volume')
    speak('de')
    expect(midSentence('Netzwerk')).toBe('Netzwerk')
  })
})

describe('unitLabels', () => {
  it('has as many units in every language', () => {
    for (const locale of ['fr', 'ru', 'uk']) {
      expect(unitLabels(locale).decimal).toHaveLength(unitLabels('en').decimal.length)
      expect(unitLabels(locale).binary).toHaveLength(unitLabels('en').binary.length)
    }
  })
})
