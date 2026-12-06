/*
 * This file is part of Runhold.
 *
 * Copyright (c) 2026 Roberto Leinardi
 *
 * Runhold is free software: you can redistribute it and/or modify
 * it under the terms of the GNU General Public License as published by
 * the Free Software Foundation, either version 3 of the License, or
 * (at your option) any later version.
 */

import { describe, expect, it } from 'vitest'
import { compactDigest, formatDigest, runningIsCurrent } from './digest'

describe('formatDigest', () => {
  it('keeps missing and short digests readable', () => {
    expect(formatDigest(null)).toBe('—')
    expect(formatDigest('abc')).toBe('sha256:abc')
    expect(formatDigest('sha256:abc')).toBe('sha256:abc')
  })

  it('preserves distinguishing head and tail characters', () => {
    expect(formatDigest(`sha256:${'a'.repeat(60)}beef`)).toBe('sha256:aaaaaaaaa…beef')
    expect(formatDigest(`sha256:${'a'.repeat(60)}cafe`)).toBe('sha256:aaaaaaaaa…cafe')
  })

  it('shortens a repo digest to its digest, registry port included', () => {
    expect(formatDigest(`localhost:5000/team/app@sha256:${'a'.repeat(60)}beef`)).toBe('sha256:aaaaaaaaa…beef')
    expect(formatDigest('nginx@sha256:abc')).toBe('sha256:abc')
  })
})

describe('compactDigest', () => {
  it('drops the algorithm prefix from the head…tail form', () => {
    expect(compactDigest(`repo@sha256:${'a'.repeat(60)}beef`)).toBe('aaaaaaaaa…beef')
    expect(compactDigest('sha256:abc')).toBe('abc')
  })

  it('keeps an absent digest absent', () => {
    expect(compactDigest(undefined)).toBe('—')
  })
})

describe('runningIsCurrent', () => {
  it.each([
    ['the platform digest', 'sha256:aaa', 'sha256:aaa', 'sha256:bbb', true],
    ['the index digest', 'sha256:bbb', 'sha256:aaa', 'sha256:bbb', true],
    ['a repo digest of the platform', 'repo@sha256:aaa', 'sha256:aaa', null, true],
    ['neither', 'sha256:ccc', 'sha256:aaa', 'sha256:bbb', false],
    ['no running digest', null, 'sha256:aaa', 'sha256:aaa', false],
    ['nothing resolved', 'sha256:aaa', null, null, false],
  ])('reads %s', (_, running, remote, index, want) => {
    expect(runningIsCurrent(running, remote, index)).toBe(want)
  })
})
