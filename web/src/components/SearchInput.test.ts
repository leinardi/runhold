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
import SearchInput from './SearchInput.vue'
import searchInputSource from './SearchInput.vue?raw'
import { mountWithI18n } from '@/test/mount'

function mountSearch(props: Record<string, unknown> = {}) {
  return mountWithI18n(SearchInput, {
    props: { modelValue: '', placeholder: 'Filter by name, image, node…', ...props },
  })
}

describe('SearchInput', () => {
  // What the box filters is what a screen reader should hear; the prototype labels it the same way.
  it('announces itself by what it filters', () => {
    const input = mountSearch().get('input')

    expect(input.attributes('aria-label')).toBe('Filter by name, image, node…')
    expect(input.attributes('placeholder')).toBe('Filter by name, image, node…')
  })

  // A server-side search has a longest query; the box cuts a paste there rather than sending one the
  // server refuses. Unbounded unless the caller says so.
  it('caps the input at the caller\'s maxlength', () => {
    expect(mountSearch({ maxlength: 200 }).get('input').attributes('maxlength')).toBe('200')
    expect(mountSearch().get('input').attributes('maxlength')).toBeUndefined()
  })

  it('takes its clear label from the message catalogue', () => {
    const wrapper = mountSearch({ modelValue: 'api' })

    expect(wrapper.get('.search-input__clear').attributes('aria-label')).toBe('Clear search')
  })

  // type="search" stays for its semantics, but Chromium and Safari draw their own cancel cross in
  // it, beside the clear button above: two controls for one action (QA-49). The pseudo-element is
  // hidden by the stylesheet, which jsdom does not apply, so the rule itself is what is pinned;
  // checked in Chromium when written.
  it('offers one clear control, its own, not the browser\'s as well', () => {
    const wrapper = mountSearch({ modelValue: 'api' })

    expect(wrapper.get('input').attributes('type')).toBe('search')
    expect(wrapper.findAll('button')).toHaveLength(1)
    expect(searchInputSource).toMatch(/\.search-input__field::-webkit-search-cancel-button \{\s*appearance: none;/)
  })

  it('offers nothing to clear while the box is empty', () => {
    expect(mountSearch().find('.search-input__clear').exists()).toBe(false)
  })

  it('empties the box when the clear button is pressed', async () => {
    const wrapper = mountSearch({ modelValue: 'api' })

    await wrapper.get('.search-input__clear').trigger('click')

    expect(wrapper.emitted('update:modelValue')).toEqual([['']])
  })

  // Width is a named size the component owns, not a pixel count a caller passes: no call site
  // carries a number, and the same name means the same box everywhere it is used.
  it.each([
    ['default', 'search-input--default'],
    ['fill', 'search-input--fill'],
    ['wide', 'search-input--wide'],
  ])('renders the %s size as its own class', (size, expected) => {
    const wrapper = size === 'default' ? mountSearch() : mountSearch({ size })

    expect(wrapper.get('.search-input').classes()).toContain(expected)
    expect(wrapper.get('.search-input').attributes('style')).toBeUndefined()
  })
})
