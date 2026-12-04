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
 * Adapted from bitgauge/web/parity/prototypeServer.ts at 47b03675679a, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

// Serves the design prototype (npm run parity:serve:prototype): the boards of
// docs/design_system/prototype/, with the paths they load mapped to where the snapshot keeps each
// file. With PARITY_PROTOTYPE_CANDIDATE set to a folder laid out like the two downloads of the
// design-sync skill (prototype/project/ and prototype/_blob/, design-system/project/), it serves
// that candidate instead, every board, asset and ds/ file from it and none from the snapshot, so an
// edit is rendered before it is published.
//
// The canvas runtime is not committed; it is served from the local cache the design-sync skill
// fills, and the server refuses to start when it is missing or is not the one SOURCE.json pins, so a
// page never renders on another runtime.

import { createHash } from 'node:crypto'
import { readdirSync, readFileSync, statSync } from 'node:fs'
import { createServer, type Server } from 'node:http'
import path from 'node:path'
import { fileURLToPath, pathToFileURL } from 'node:url'

import { portFromEnv } from './selection.ts'

const ROOT = fileURLToPath(new URL('../../', import.meta.url))
const SNAPSHOT = path.join(ROOT, 'docs/design_system')

const TYPES: Record<string, string> = {
  '.css': 'text/css',
  '.html': 'text/html',
  '.js': 'text/javascript',
  '.json': 'application/json',
  '.png': 'image/png',
  '.svg': 'image/svg+xml',
  '.woff2': 'font/woff2',
}

/** What the server reads from docs/design_system/SOURCE.json. */
export interface Pins {
  runtime: { path: string; sha256: string }
  // ds/<folder>, the prototype's copy of the design system.
  designSystemCopy: string
  assets: { id: string; file: string }[]
}

export type Roots =
  // docs/design_system, and the fonts the app ships, which the snapshot keeps at their app path.
  | { kind: 'snapshot'; snapshot: string; fonts: string; runtime: string }
  // A scratch candidate laid out like the design-sync downloads.
  | { kind: 'candidate'; prototype: string; designSystem: string; runtime: string }

/** The local copy of the canvas runtime (gitignored). */
export function runtimeFile(pins: Pins): string {
  return path.join(ROOT, 'web/parity/.cache/canvas', path.basename(pins.runtime.path))
}

/** Throws when the cached runtime is missing or is not the pinned one. */
export function checkRuntime(file: string, pins: Pins): void {
  let body: Buffer
  try {
    body = readFileSync(file)
  } catch {
    throw new Error(`prototype server: ${file} is missing; the design-sync skill downloads it`)
  }
  const sha256 = createHash('sha256').update(body).digest('hex')
  if (sha256 !== pins.runtime.sha256) {
    throw new Error(`prototype server: ${file} is sha256 ${sha256}, not the ${pins.runtime.sha256} of SOURCE.json; sync it again with the design-sync skill`)
  }
}

/** The file a request path is served from, or null when nothing is there. */
export function resolveFile(pathname: string, roots: Roots, pins: Pins): string | null {
  if (pathname === '/support.js') return roots.runtime
  const blob = /^\/_blob\/([0-9a-f]{32})$/.exec(pathname)?.[1]
  if (pathname.startsWith('/_blob/')) return blob === undefined ? null : blobFile(blob, roots, pins)
  const ds = /^\/ds\/([^/]+)\/(.+)$/.exec(pathname)
  if (pathname.startsWith('/ds/')) return ds === null ? null : dsFile(ds[1] ?? '', ds[2] ?? '', roots, pins)
  const boards = roots.kind === 'snapshot' ? path.join(roots.snapshot, 'prototype') : path.join(roots.prototype, 'project')
  return within(boards, pathname.slice(1))
}

// An asset the boards load: the snapshot keeps the pinned ones under prototype/assets/, a candidate
// has each as _blob/<id>.<ext>, a new id included.
function blobFile(id: string, roots: Roots, pins: Pins): string | null {
  if (roots.kind === 'snapshot') {
    const asset = pins.assets.find((candidate) => candidate.id === id)
    return asset === undefined ? null : within(path.join(roots.snapshot, 'prototype/assets'), asset.file)
  }
  const folder = path.join(roots.prototype, '_blob')
  const names = (statSync(folder, { throwIfNoEntry: false })?.isDirectory() ? readdirSync(folder) : []).filter((name) => name.startsWith(`${id}.`))
  return names.length === 1 ? within(folder, names[0] ?? '') : null
}

// A file of the prototype's ds/<folder>/ copy of the design system. The snapshot does not keep that
// copy (the import refuses one that is not the design system's own), so it is served from the
// design system: its components and tokens from the snapshot, its fonts from where the app ships
// them. A candidate serves the whole folder from its design system, with no fallback.
function dsFile(folder: string, relative: string, roots: Roots, pins: Pins): string | null {
  if (roots.kind === 'candidate') return within(path.join(roots.designSystem, 'project'), relative)
  if (`ds/${folder}` !== pins.designSystemCopy) return null
  if (relative === 'tokens.css' || relative === 'tokens.json' || relative.startsWith('components/')) return within(roots.snapshot, relative)
  if (relative.startsWith('fonts/')) return within(roots.fonts, relative.slice('fonts/'.length))
  return null
}

// The path under `root`, or null for one that leaves it.
function within(root: string, relative: string): string | null {
  const file = path.join(root, relative)
  return file.startsWith(root + path.sep) ? file : null
}

/** The decoded path of a request, or null for one that is not a path (a bad escape, a NUL byte). */
export function decodedPath(url: string): string | null {
  try {
    const pathname = decodeURIComponent(new URL(url, 'http://localhost').pathname)
    return pathname.includes(String.fromCharCode(0)) ? null : pathname
  } catch {
    return null
  }
}

/** The roots to serve: the snapshot, or the candidate PARITY_PROTOTYPE_CANDIDATE names. */
export function rootsFromEnv(env: NodeJS.ProcessEnv, pins: Pins): Roots {
  const runtime = runtimeFile(pins)
  const candidate = env['PARITY_PROTOTYPE_CANDIDATE']
  if (candidate === undefined || candidate === '') return { kind: 'snapshot', snapshot: SNAPSHOT, fonts: path.join(ROOT, 'web/src/assets/fonts'), runtime }
  if (!path.isAbsolute(candidate)) throw new Error(`PARITY_PROTOTYPE_CANDIDATE=${candidate}: expected an absolute path`)
  for (const folder of ['prototype/project', 'design-system/project']) {
    if (!statSync(path.join(candidate, folder), { throwIfNoEntry: false })?.isDirectory()) {
      throw new Error(`PARITY_PROTOTYPE_CANDIDATE=${candidate}: no ${folder}/ there; lay it out like the design-sync downloads`)
    }
  }
  return { kind: 'candidate', prototype: path.join(candidate, 'prototype'), designSystem: path.join(candidate, 'design-system'), runtime }
}

/** A server for the roots, not yet listening. */
export function prototypeServer(roots: Roots, pins: Pins): Server {
  return createServer((request, response) => {
    const pathname = decodedPath(request.url ?? '/')
    const file = pathname === null ? null : resolveFile(pathname, roots, pins)
    if (file === null || !statSync(file, { throwIfNoEntry: false })?.isFile()) {
      response.writeHead(404).end()
      return
    }
    response.writeHead(200, { 'content-type': TYPES[path.extname(file)] ?? 'application/octet-stream' }).end(readFileSync(file))
  })
}

function serve(): void {
  const pins = JSON.parse(readFileSync(path.join(SNAPSHOT, 'SOURCE.json'), 'utf8')) as Pins
  const roots = rootsFromEnv(process.env, pins)
  checkRuntime(roots.runtime, pins)
  prototypeServer(roots, pins).listen(portFromEnv(process.env, 'PARITY_PROTO_PORT', 5181), '127.0.0.1')
}

if (import.meta.url === pathToFileURL(process.argv[1] ?? '').href) {
  try {
    serve()
  } catch (error) {
    console.error(error instanceof Error ? error.message : error)
    process.exit(1)
  }
}
