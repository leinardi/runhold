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
import { fileNameSafe } from './fileName'

describe('fileNameSafe', () => {
  it.each([
    ['media-web-1', 'media-web-1'],
    ['/media-web-1', 'media-web-1'],
    ['api.1.abcdef123456', 'api.1.abcdef123456'],
    ['registry.example/app:1.2 (old)', 'registry.example-app-1.2-old'],
    ['...', 'runhold'],
    ['', 'runhold'],
  ])('makes %j safe as %j', (name, safe) => {
    expect(fileNameSafe(name)).toBe(safe)
  })
})
