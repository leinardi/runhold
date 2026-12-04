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
 *
 * Adapted from bitgauge/web/parity/prototypeServer.test.ts at 47b03675679a, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

// @vitest-environment node

import { createHash } from 'node:crypto'
import { mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import type { AddressInfo } from 'node:net'
import { tmpdir } from 'node:os'
import path from 'node:path'

import { afterEach, beforeEach, describe, expect, it } from 'vitest'

import { checkRuntime, decodedPath, prototypeServer, resolveFile, rootsFromEnv, type Pins, type Roots } from './prototypeServer.ts'

const FIXTURE = 'c7d072e54b38a4d7f27bc48cf1a7ee1f'
const NEW_FIXTURE = 'd'.repeat(32)

const pins: Pins = {
  runtime: { path: 'artifact-type/dc-runtime.js', sha256: createHash('sha256').update('runtime').digest('hex') },
  designSystemCopy: 'ds/runholdds',
  assets: [{ id: FIXTURE, file: `${FIXTURE}.js` }],
}

describe('resolveFile, the snapshot', () => {
  const roots: Roots = { kind: 'snapshot', snapshot: '/snapshot', fonts: '/fonts', runtime: '/cache/dc-runtime.js' }

  it.each([
    ['/Main.dc.html', '/snapshot/prototype/Main.dc.html'],
    ['/support.js', '/cache/dc-runtime.js'],
    [`/_blob/${FIXTURE}`, `/snapshot/prototype/assets/${FIXTURE}.js`],
    ['/ds/runholdds/components/bundle.js', '/snapshot/components/bundle.js'],
    ['/ds/runholdds/tokens.css', '/snapshot/tokens.css'],
    ['/ds/runholdds/fonts/ibm-plex-sans-400.woff2', '/fonts/ibm-plex-sans-400.woff2'],
  ])('serves %s from %s', (request, file) => {
    expect(resolveFile(request, roots, pins)).toBe(file)
  })

  it.each([
    `/_blob/${NEW_FIXTURE}`,
    '/_blob/other/../../../etc/passwd',
    '/../SOURCE.json',
    '/ds/runholdds/README.md',
    '/ds/another/tokens.css',
    '/ds/runholdds/components/../../../secret',
    '/ds/runholdds/fonts/../../secret',
  ])('serves nothing for %s', (request) => {
    expect(resolveFile(request, roots, pins)).toBeNull()
  })
})

describe('resolveFile, a candidate', () => {
  let dir = ''
  let roots: Roots
  beforeEach(() => {
    dir = mkdtempSync(path.join(tmpdir(), 'prototype-candidate-'))
    mkdirSync(path.join(dir, 'prototype/_blob'), { recursive: true })
    writeFileSync(path.join(dir, 'prototype/_blob', `${NEW_FIXTURE}.js`), 'fixture')
    roots = { kind: 'candidate', prototype: path.join(dir, 'prototype'), designSystem: path.join(dir, 'design-system'), runtime: '/cache/dc-runtime.js' }
  })
  afterEach(() => {
    rmSync(dir, { recursive: true, force: true })
  })

  it('serves boards, a new blob id and every ds/ file from the candidate', () => {
    expect(resolveFile('/Main.dc.html', roots, pins)).toBe(path.join(dir, 'prototype/project/Main.dc.html'))
    expect(resolveFile(`/_blob/${NEW_FIXTURE}`, roots, pins)).toBe(path.join(dir, 'prototype/_blob', `${NEW_FIXTURE}.js`))
    expect(resolveFile('/ds/runholdds/tokens.css', roots, pins)).toBe(path.join(dir, 'design-system/project/tokens.css'))
    expect(resolveFile('/ds/runholdds/fonts/ibm-plex-sans-400.woff2', roots, pins)).toBe(path.join(dir, 'design-system/project/fonts/ibm-plex-sans-400.woff2'))
    expect(resolveFile('/support.js', roots, pins)).toBe('/cache/dc-runtime.js')
  })

  it('serves no pinned asset the candidate lacks, and nothing outside it', () => {
    expect(resolveFile(`/_blob/${FIXTURE}`, roots, pins)).toBeNull()
    expect(resolveFile('/ds/runholdds/../../../secret', roots, pins)).toBeNull()
    expect(resolveFile('/../../secret', roots, pins)).toBeNull()
  })
})

describe('the server', () => {
  let dir = ''
  beforeEach(() => {
    dir = mkdtempSync(path.join(tmpdir(), 'prototype-server-'))
  })
  afterEach(() => {
    rmSync(dir, { recursive: true, force: true })
  })

  function write(relative: string, body: string): void {
    mkdirSync(path.dirname(path.join(dir, relative)), { recursive: true })
    writeFileSync(path.join(dir, relative), body)
  }

  async function fetchFrom(roots: Roots, request: string): Promise<{ status: number; body: string }> {
    const server = prototypeServer(roots, pins)
    await new Promise<void>((resolve) => server.listen(0, '127.0.0.1', resolve))
    try {
      const { port } = server.address() as AddressInfo
      const response = await fetch(`http://127.0.0.1:${port}${request}`)
      return { status: response.status, body: await response.text() }
    } finally {
      await new Promise((resolve) => server.close(resolve))
    }
  }

  it('renders a changed scratch token, a new fixture, and nothing the candidate lacks', async () => {
    write('snapshot/tokens.css', ':root { --primary: var(--teal-5); }')
    write('snapshot/components/bundle.js', 'bundle')
    write('candidate/prototype/project/Main.dc.html', '<link href="ds/runholdds/tokens.css">')
    write('candidate/prototype/_blob/' + NEW_FIXTURE + '.js', 'new fixture')
    write('candidate/design-system/project/tokens.css', ':root { --primary: red; }')
    const snapshot: Roots = { kind: 'snapshot', snapshot: path.join(dir, 'snapshot'), fonts: path.join(dir, 'fonts'), runtime: path.join(dir, 'runtime.js') }
    const candidate = rootsFromEnv({ PARITY_PROTOTYPE_CANDIDATE: path.join(dir, 'candidate') }, pins)

    expect(await fetchFrom(snapshot, '/ds/runholdds/tokens.css')).toEqual({ status: 200, body: ':root { --primary: var(--teal-5); }' })
    expect(await fetchFrom(candidate, '/ds/runholdds/tokens.css')).toEqual({ status: 200, body: ':root { --primary: red; }' })
    expect(await fetchFrom(candidate, `/_blob/${NEW_FIXTURE}`)).toEqual({ status: 200, body: 'new fixture' })
    expect((await fetchFrom(snapshot, '/ds/runholdds/components/bundle.js')).status).toBe(200)
    expect((await fetchFrom(candidate, '/ds/runholdds/components/bundle.js')).status).toBe(404)
  })

  it('refuses a candidate that is not laid out like the downloads, or not absolute', () => {
    write('candidate/prototype/project/Main.dc.html', '')
    expect(() => rootsFromEnv({ PARITY_PROTOTYPE_CANDIDATE: path.join(dir, 'candidate') }, pins)).toThrow(/no design-system\/project\/ there/)
    expect(() => rootsFromEnv({ PARITY_PROTOTYPE_CANDIDATE: 'candidate' }, pins)).toThrow(/expected an absolute path/)
    expect(rootsFromEnv({}, pins).kind).toBe('snapshot')
  })
})

describe('decodedPath', () => {
  it('decodes a path, and refuses one that is not a path', () => {
    expect(decodedPath('/a%20b?x=1')).toBe('/a b')
    expect(decodedPath('/%')).toBeNull()
    expect(decodedPath('/%00')).toBeNull()
  })
})

describe('checkRuntime', () => {
  let dir = ''
  beforeEach(() => {
    dir = mkdtempSync(path.join(tmpdir(), 'parity-runtime-'))
  })
  afterEach(() => {
    rmSync(dir, { recursive: true, force: true })
  })

  it('accepts the pinned runtime', () => {
    const file = path.join(dir, 'dc-runtime.js')
    writeFileSync(file, 'runtime')
    expect(() => checkRuntime(file, pins)).not.toThrow()
  })

  it('refuses a runtime that is missing, naming the skill that fetches it', () => {
    expect(() => checkRuntime(path.join(dir, 'dc-runtime.js'), pins)).toThrow(/is missing; the design-sync skill/)
  })

  it('refuses a runtime of another hash', () => {
    const file = path.join(dir, 'dc-runtime.js')
    writeFileSync(file, 'another runtime')
    expect(() => checkRuntime(file, pins)).toThrow(/not the .* of SOURCE.json; sync it again with the design-sync skill/)
  })
})
