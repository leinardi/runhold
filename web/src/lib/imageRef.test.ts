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
import { baseRef, sameImage } from './imageRef'

const digest = 'sha256:bbbb000000000000000000000000000000000000000000000000000000000000'

describe('baseRef', () => {
  it.each([
    ['nginx', 'docker.io/library/nginx:latest'],
    ['nginx:1.27', 'docker.io/library/nginx:1.27'],
    [`nginx:1.27@${digest}`, 'docker.io/library/nginx:1.27'],
    ['docker.io/library/nginx:1.27', 'docker.io/library/nginx:1.27'],
    ['acme/app:2', 'docker.io/acme/app:2'],
    ['index.docker.io/library/nginx:1', 'docker.io/library/nginx:1'],
    ['index.docker.io/acme/app:2', 'docker.io/acme/app:2'],
    ['ghcr.io/acme/app:stable', 'ghcr.io/acme/app:stable'],
    ['localhost:5055/rhlab/app:stable', 'localhost:5055/rhlab/app:stable'],
    ['localhost:5055/rhlab/app', 'localhost:5055/rhlab/app:latest'],
    [`ghcr.io/acme/app@${digest}`, 'ghcr.io/acme/app'],
  ])('names %s as %s', (ref, want) => {
    expect(baseRef(ref)).toBe(want)
  })

  it('matches every spelling of one image and no other', () => {
    expect(sameImage(`nginx:1.27@${digest}`, 'docker.io/library/nginx:1.27')).toBe(true)
    expect(sameImage('nginx:1.27', 'nginx:1.28')).toBe(false)
  })
})
