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

import type { Image } from '@/api/images'
import { imageCandidate } from './commandResources'

const t = (key: string) => `[${key}]`
const image = (updateState: string) => ({ imageRef: 'ghcr.io/acme/api:2', registry: 'ghcr.io', repository: 'acme/api', updateState }) as unknown as Image

describe('an image in the command palette', () => {
  it('shows its state in the language, and stays findable by the raw one', () => {
    const candidate = imageCandidate(image('auth-failed'), t)
    expect(candidate.hint).toBe('[shell.commandPalette.hint.imageState.auth-failed]')
    expect(candidate.keywords).toContain('auth-failed')
  })
})
