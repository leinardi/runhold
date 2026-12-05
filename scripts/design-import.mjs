#!/usr/bin/env node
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
 * Adapted from bitgauge/scripts/design-import.mjs at 432637fe0d60, originally GPL-3.0-or-later, Copyright (c) 2026 Roberto Leinardi.
 */

// Imports the design from its two claude.ai artifacts into the repository
// (docs/internal/design-export.md, Design export), and checks that nobody has changed it since.
//
//   node scripts/design-import.mjs <prototype-dir> <design-system-dir>
//   node scripts/design-import.mjs --check
//
// Each folder holds what the claude-artifacts tools returned, which only an agent session can fetch
// (the design-sync skill): listing.json (the list_files answer, with the artifact's url from
// get_artifact) and the project/ files at their own paths; the prototype's also assets.json (the
// list_assets answer) and each asset its boards load as _blob/<id>.<ext>. A file that is missing,
// not listed or different from its listed hash stops the import before anything is written, and so
// does a prototype whose copy of the design system is not the design system's own, or a design
// token the app's web/src/styles/tokens.css does not define with the same value.
//
// The import replaces the files of docs/design_system/, writes the few files the app ships as the
// design system has them (fonts, favicon, logomark) at their app paths and nothing else there, and
// records each file's source and hash in docs/design_system/SOURCE.json; --check compares them with
// it, and the tokens with the app's, offline and read-only.
//
// Node built-ins only.

import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { existsSync, lstatSync, mkdirSync, readdirSync, readFileSync, rmdirSync, rmSync, writeFileSync } from 'node:fs'
import { dirname, join } from 'node:path'
import { fileURLToPath } from 'node:url'

const ROOT = fileURLToPath(new URL('..', import.meta.url))
const SNAPSHOT = 'docs/design_system'
const SOURCE = `${SNAPSHOT}/SOURCE.json`
const RUNTIME = 'artifact-type/dc-runtime.js'
const APP_TOKENS = 'web/src/styles/tokens.css'
// The snapshot's token files, in the order a page loads them: colors_and_type.css imports tokens.css.
const DESIGN_TOKENS = ['tokens.css', 'colors_and_type.css']
// The design system files the app ships byte for byte, at the app's own paths. Those folders hold
// other files too, so only these are ever written or checked there.
const SHIPPED = new Map([
  ['assets/favicon.svg', 'web/public/favicon.svg'],
  ['assets/logomark.svg', 'web/src/assets/logomark.svg'],
])
const SHIPPED_FONTS = 'web/src/assets/fonts'
// The design system files the prototype's ds/<folder>/ copy holds, beside the fonts: what its boards
// load and the tokens behind them. The sources, styles and docs are built into the bundle or read by
// no board, so the copy leaves them out.
const COPY_FILES = ['tokens.css', 'tokens.json', 'components/bundle.css', 'components/bundle.js', 'components/index.d.ts']
// The tokens the app defines and the design system does not: the agent and badge palettes, the
// stale-data marker's foreground, the shadcn-vue bridge, the modal sizes and the layout constants
// only the app has.
const APP_ONLY_TOKENS = [
  /^--agent-/,
  /^--badge-/,
  /^--stale$/,
  /^--(background|foreground|card|card-foreground|popover|popover-foreground|primary-foreground|secondary|secondary-foreground|muted|muted-foreground|accent|accent-foreground|destructive|destructive-foreground|border|input)$/,
  /^--modal-/,
  /^--topbar-h$/,
  /^--radius$/,
]
const ASSET_TYPES = new Map([
  ['text/javascript', 'js'],
  ['application/javascript', 'js'],
  ['image/svg+xml', 'svg'],
  ['image/png', 'png'],
])
// The theme and density each token check compares the two sides in.
const CONTEXTS = [
  { theme: 'dark', density: '' },
  { theme: 'light', density: '' },
  { theme: 'dark', density: 'compact' },
  { theme: 'light', density: 'compact' },
]

class Refusal extends Error {}

function sha256(bytes) {
  return createHash('sha256').update(bytes).digest('hex')
}

// Every file under a folder, as sorted slash-separated paths relative to base.
function walk(base, folder) {
  const found = []
  const visit = (path) => {
    for (const name of readdirSync(join(base, path)).sort()) {
      const child = `${path}/${name}`
      if (lstatSync(join(base, child)).isDirectory()) visit(child)
      else found.push(child)
    }
  }
  if (existsSync(join(base, folder))) visit(folder)
  return found
}

// Where a design system file goes, or null for one the page generates and nothing here reads.
function designSystemDestination(path) {
  if (path.startsWith('api/') || path === 'manifest.json') return null
  if (SHIPPED.has(path)) return SHIPPED.get(path)
  if (/^fonts\/[^/]+\.woff2$/.test(path)) return `${SHIPPED_FONTS}/${path.slice('fonts/'.length)}`
  if (/^assets\/[^/]+$/.test(path)) return `${SNAPSHOT}/${path}`
  if (['README.md', 'tokens.json', 'tokens.md', 'tokens.css', 'colors_and_type.css', 'design-system.json'].includes(path)) return `${SNAPSHOT}/${path}`
  if (path.startsWith('docs/components/') || path.startsWith('components/')) return `${SNAPSHOT}/${path}`
  return undefined
}

// Where a prototype file goes, or null for its copy of the design system.
function prototypeDestination(path) {
  if (path.startsWith('ds/')) return null
  if (path === 'canvas.json' || /^[^/]+\.dc\.html$/.test(path)) return `${SNAPSHOT}/prototype/${path}`
  return undefined
}

function isShipped(dest) {
  return !dest.startsWith(`${SNAPSHOT}/`)
}

function readJson(path) {
  if (!existsSync(path)) throw new Refusal(`no ${path}`)
  return JSON.parse(readFileSync(path, 'utf8'))
}

function unsafe(path) {
  return path.includes('\\') || path.split('/').some((part) => part === '' || part === '.' || part === '..')
}

// The listing of one downloaded folder and its project files by path, each checked against its
// listed hash.
function readDownload(dir) {
  const listing = readJson(join(dir, 'listing.json'))
  if (typeof listing.url !== 'string' || !Array.isArray(listing.files)) throw new Refusal(`${dir}/listing.json is not a list_files answer with the artifact's url`)
  const files = new Map()
  const problems = []
  for (const { path, sha256: listed } of listing.files) {
    if (typeof path !== 'string' || typeof listed !== 'string') throw new Refusal(`${dir}/listing.json lists a file without a path and a hash`)
    if (!path.startsWith('project/')) continue
    if (unsafe(path)) throw new Refusal(`unsafe path in ${dir}/listing.json: ${path}`)
    if (!existsSync(join(dir, path))) {
      problems.push(`missing: ${path}`)
      continue
    }
    const bytes = readFileSync(join(dir, path))
    if (sha256(bytes) !== listed) problems.push(`not the listed content: ${path}`)
    files.set(path.slice('project/'.length), bytes)
  }
  for (const path of walk(dir, 'project')) if (!files.has(path.slice('project/'.length)) && !problems.includes(`missing: ${path}`)) problems.push(`not listed: ${path}`)
  if (files.size === 0) problems.push('no project files')
  if (problems.length > 0) throw new Refusal(`${dir} is not what its listing.json says:\n  ${problems.join('\n  ')}`)
  return { listing, files }
}

// The assets the boards load (/_blob/<id> in any board), each listed in assets.json, downloaded and
// matching its listed hash. A listed asset no board loads, such as the fixtures an upload_asset
// replaced, is reported and left out.
function readAssets(dir, boards) {
  const answer = readJson(join(dir, 'assets.json'))
  const { assets } = answer.asset_list ?? answer
  if (!Array.isArray(assets)) throw new Refusal(`${dir}/assets.json is not a list_assets answer`)
  const listed = new Map(assets.map((asset) => [asset.opaque_id ?? asset.id, asset]))
  for (const [id, asset] of listed) if (typeof id !== 'string' || !/^[0-9a-f]{32}$/.test(id) || typeof asset.sha256 !== 'string') throw new Refusal(`${dir}/assets.json lists an asset without a 32-digit id and a hash`)
  const referenced = [...new Set(boards.flatMap((board) => [...board.toString('utf8').matchAll(/_blob\/([0-9a-f]{32})/g)].map((match) => match[1])))].sort()
  if (referenced.length === 0) throw new Refusal('the boards load no asset: the fixtures are expected')
  const downloaded = existsSync(join(dir, '_blob')) ? readdirSync(join(dir, '_blob')) : []
  const found = []
  for (const id of referenced) {
    const asset = listed.get(id)
    if (asset === undefined) throw new Refusal(`the boards load _blob/${id}, which the artifact does not list`)
    const ext = ASSET_TYPES.get(asset.content_type)
    if (ext === undefined) throw new Refusal(`_blob/${id} is ${asset.content_type}, a type this script has no place for`)
    const name = `${id}.${ext}`
    if (!downloaded.includes(name)) throw new Refusal(`missing: ${join(dir, '_blob', name)}`)
    const bytes = readFileSync(join(dir, '_blob', name))
    if (sha256(bytes) !== asset.sha256) throw new Refusal(`not the listed content: ${join(dir, '_blob', name)}`)
    found.push({ id, name, sha256: asset.sha256, bytes })
  }
  const unreferenced = [...listed.keys()].filter((id) => !referenced.includes(id)).sort()
  return { found, unreferenced }
}

// The prototype's copy of the design system is one ds/<folder>/ that holds exactly COPY_FILES and the
// fonts, each the design system's own file, and every file its boards load. Returns the folder's
// name.
function checkDesignSystemCopy(prototype, designSystem, boards) {
  const copies = new Map([...prototype].filter(([path]) => path.startsWith('ds/')))
  const folders = new Set([...copies.keys()].map((path) => path.split('/')[1]))
  if (folders.size !== 1) throw new Refusal(`the prototype holds ${folders.size} copies of the design system: one is expected`)
  const [folder] = folders
  const expected = [...designSystem.keys()].filter((path) => path.startsWith('fonts/') || COPY_FILES.includes(path)).map((path) => `ds/${folder}/${path}`)
  const loaded = boards.flatMap((board) => board.toString('utf8').match(/(?<![\w/-])ds\/[\w./-]+/g) ?? [])
  const missing = [...new Set([...loaded, ...expected])].filter((path) => !copies.has(path))
  if (missing.length > 0) throw new Refusal(`the prototype's copy of the design system lacks:\n  ${missing.join('\n  ')}`)
  const extra = [...copies.keys()].filter((path) => !expected.includes(path))
  if (extra.length > 0) throw new Refusal(`the prototype's copy of the design system holds files this script does not expect there:\n  ${extra.join('\n  ')}`)
  const stale = [...copies.keys()].filter((path) => {
    const own = designSystem.get(path.slice(`ds/${folder}/`.length))
    return own === undefined || !own.equals(copies.get(path))
  })
  if (stale.length > 0) throw new Refusal(`the prototype's copy is not the design system's own file:\n  ${stale.join('\n  ')}`)
  return folder
}

// The top-level rules of a stylesheet as [selector, body] pairs, without comments; at-rules
// (@font-face, @media, @import) are left out, since no token the check compares lives in one.
function topLevelRules(css) {
  const text = css.replace(/\/\*[\s\S]*?\*\//g, '')
  const rules = []
  let depth = 0
  let start = 0
  let selector = ''
  for (let index = 0; index < text.length; index++) {
    const char = text[index]
    if (char === ';' && depth === 0) start = index + 1
    else if (char === '{') {
      if (depth === 0) {
        selector = text.slice(start, index).trim()
        start = index + 1
      }
      depth++
    } else if (char === '}') {
      depth--
      if (depth < 0) throw new Refusal('unbalanced braces')
      if (depth === 0) {
        if (!selector.startsWith('@')) rules.push([selector, text.slice(start, index)])
        start = index + 1
      }
    }
  }
  if (depth !== 0) throw new Refusal('unbalanced braces')
  return rules
}

// Whether a selector list applies to the root element in a context: one of its selectors is :root
// or a run of data-theme / data-density attribute selectors the context has. A selector with a
// combinator styles something below the root and holds no root token. A compound selector naming the
// root, a theme or a density in any other spelling (html[data-theme="light"], [data-theme=light]) is
// refused rather than skipped, so that no theme drops out of the comparison unseen.
function appliesTo(selectorList, context) {
  return selectorList.split(',').some((selector) => {
    const trimmed = selector.trim()
    const parts = trimmed.match(/^(:root)?((?:\[data-(?:theme|density)="[\w-]+"\])*)$/)
    if (parts === null && !/[\s>+~]/.test(trimmed) && /:root|data-theme|data-density/.test(trimmed)) throw new Refusal(`a selector the token check cannot read: ${trimmed}`)
    if (parts === null || (parts[1] === undefined && parts[2] === '')) return false
    return [...parts[2].matchAll(/\[data-(theme|density)="([\w-]+)"\]/g)].every(([, name, value]) => context[name] === value)
  })
}

// Number formatting only: 0.70 and .7 are 0.7. A number inside a name or a hex colour is left alone.
function normalize(value) {
  return value
    .trim()
    .replace(/\s+/g, ' ')
    .replace(/(?<![\w.#-])-?(?:\d+\.?\d*|\.\d+)/g, (number) => String(Number(number)))
}

// The custom properties the root element ends up with in a context, by source order: :root and an
// attribute selector have the same specificity, so the later declaration wins.
function rootTokens(stylesheets, context) {
  const tokens = new Map()
  for (const css of stylesheets) {
    for (const [selector, body] of topLevelRules(css)) {
      if (!appliesTo(selector, context)) continue
      for (const match of body.matchAll(/(--[a-zA-Z][\w-]*)\s*:\s*([^;]*)/g)) tokens.set(match[1], normalize(match[2]))
    }
  }
  return tokens
}

function contextName(context) {
  return context.density === '' ? context.theme : `${context.theme}, ${context.density}`
}

// Every token the design system defines, with the app's value in each context, and no app token
// outside the design system but those APP_ONLY_TOKENS allows.
function tokenProblems(design, app) {
  // Each problem once, with the contexts it shows in.
  const problems = new Map()
  const add = (problem, context) => problems.set(problem, [...(problems.get(problem) ?? []), contextName(context)])
  for (const context of CONTEXTS) {
    const ours = rootTokens(app, context)
    const theirs = rootTokens(design, context)
    for (const [name, value] of theirs) {
      if (!ours.has(name)) add(`missing in ${APP_TOKENS}: ${name}`, context)
      else if (ours.get(name) !== value) add(`different in ${APP_TOKENS}: ${name}: ${ours.get(name)}, the design system has ${value}`, context)
    }
    for (const name of ours.keys()) {
      if (!theirs.has(name) && !APP_ONLY_TOKENS.some((pattern) => pattern.test(name))) add(`not in the design system: ${name}`, context)
    }
  }
  return [...problems].map(([problem, contexts]) => `${problem} (${contexts.join('; ')})`)
}

function customProperties(css) {
  return new Set([...css.replace(/\/\*[\s\S]*?\*\//g, '').matchAll(/(--[a-zA-Z][\w-]*)\s*:/g)].map((match) => match[1]))
}

// The tokens the design system no longer defines that web/src still names: the build does not fail
// on an undefined var().
function removedTokensInUse(before, after) {
  const kept = customProperties(after)
  const removed = [...customProperties(before)].filter((name) => !kept.has(name))
  const uses = []
  for (const path of walk(ROOT, 'web/src')) {
    if (!/\.(vue|ts|css)$/.test(path)) continue
    const named = new Set(readFileSync(join(ROOT, path), 'utf8').match(/(?<![\w-])--[a-zA-Z][\w-]*/g) ?? [])
    for (const name of removed) if (named.has(name)) uses.push(`${name}: ${path}`)
  }
  return uses.sort()
}

// The snapshot's token files as last committed, so that importing the same content twice reports
// the same.
function committedDesignTokens() {
  const tracked = execFileSync('git', ['ls-tree', '--name-only', 'HEAD', `${SNAPSHOT}/`], { cwd: ROOT, encoding: 'utf8' }).split('\n')
  return DESIGN_TOKENS.map((name) => `${SNAPSHOT}/${name}`)
    .filter((path) => tracked.includes(path))
    .map((path) => execFileSync('git', ['show', `HEAD:${path}`], { cwd: ROOT, encoding: 'utf8' }))
    .join('\n')
}

// A destination is written only through real folders inside the repository: a symbolic link on the
// way could carry the write anywhere.
function checkDestination(dest) {
  const parts = dest.split('/')
  for (let index = 1; index < parts.length; index++) {
    const folder = join(ROOT, ...parts.slice(0, index))
    if (existsSync(folder) && !lstatSync(folder).isDirectory()) throw new Refusal(`not a folder: ${parts.slice(0, index).join('/')}`)
  }
  const path = join(ROOT, dest)
  // A shipped destination that exists is a file of the app: only a regular file is replaced there.
  if (isShipped(dest) && existsSync(path) && !lstatSync(path).isFile()) throw new Refusal(`not a regular file: ${dest}`)
}

// Removes the files, and the folders they leave empty inside the snapshot.
function removeFiles(paths) {
  for (const path of paths) {
    rmSync(join(ROOT, path), { recursive: true })
    for (let folder = dirname(path); folder.startsWith(`${SNAPSHOT}/`) && existsSync(join(ROOT, folder)) && readdirSync(join(ROOT, folder)).length === 0; folder = dirname(folder)) rmdirSync(join(ROOT, folder))
  }
}

function report(title, lines) {
  console.log(`${title}: ${lines.length}`)
  for (const line of lines) console.log(`  ${line}`)
}

function importDesign(prototypeDir, designSystemDir) {
  const prototype = readDownload(prototypeDir)
  const designSystem = readDownload(designSystemDir)
  const runtime = prototype.listing.files.find((file) => file.path === RUNTIME)
  if (runtime === undefined || typeof runtime.sha256 !== 'string') throw new Refusal(`the prototype lists no ${RUNTIME} with a hash`)

  const entries = []
  const unknown = []
  const place = (artifact, path, bytes, dest) => {
    if (dest === undefined) unknown.push(`${artifact}: ${path}`)
    else if (dest !== null) entries.push({ artifact, path, dest, sha256: sha256(bytes), bytes })
  }
  for (const [path, bytes] of designSystem.files) place('design-system', `project/${path}`, bytes, designSystemDestination(path))
  for (const [path, bytes] of prototype.files) place('prototype', `project/${path}`, bytes, prototypeDestination(path))
  if (unknown.length > 0) throw new Refusal(`files this script has no place for:\n  ${unknown.join('\n  ')}`)
  const boards = entries.filter((entry) => entry.dest.endsWith('.dc.html')).map((entry) => entry.bytes)
  const folder = checkDesignSystemCopy(prototype.files, designSystem.files, boards)
  const { found: assets, unreferenced } = readAssets(prototypeDir, boards)
  for (const asset of assets) place('prototype', `_blob/${asset.id}`, asset.bytes, `${SNAPSHOT}/prototype/assets/${asset.name}`)
  entries.sort((a, b) => (a.dest < b.dest ? -1 : 1))

  const design = DESIGN_TOKENS.map((name) => {
    const entry = entries.find((candidate) => candidate.dest === `${SNAPSHOT}/${name}`)
    if (entry === undefined) throw new Refusal(`the design system holds no ${name}`)
    return entry.bytes.toString('utf8')
  })
  const tokens = tokenProblems(design, [readFileSync(join(ROOT, APP_TOKENS), 'utf8')])
  if (tokens.length > 0) throw new Refusal(`the app's tokens are not the design system's (update ${APP_TOKENS} first):\n  ${tokens.join('\n  ')}`)
  for (const { dest } of entries) checkDestination(dest)

  const previous = existsSync(join(ROOT, SOURCE)) ? readJson(join(ROOT, SOURCE)) : undefined
  const next = {
    prototype: prototype.listing.url,
    designSystem: designSystem.listing.url,
    retrieved: new Date().toISOString().slice(0, 10),
    runtime: { path: RUNTIME, sha256: runtime.sha256 },
    designSystemCopy: `ds/${folder}`,
    assets: assets.map(({ id, name, sha256: hash }) => ({ id, file: name, sha256: hash })),
    files: entries.map(({ artifact, path, dest, sha256: hash }) => ({ artifact, path, dest, sha256: hash })),
  }
  // The same content keeps its date, so importing it again changes nothing.
  if (previous !== undefined && JSON.stringify({ ...previous, retrieved: '' }) === JSON.stringify({ ...next, retrieved: '' })) next.retrieved = previous.retrieved

  const snapshotHeld = walk(ROOT, SNAPSHOT).filter((path) => path !== SOURCE)
  const held = new Map(
    [...snapshotHeld, ...entries.filter((entry) => isShipped(entry.dest) && existsSync(join(ROOT, entry.dest))).map((entry) => entry.dest)].map((path) => [
      path,
      lstatSync(join(ROOT, path)).isFile() ? sha256(readFileSync(join(ROOT, path))) : null,
    ]),
  )
  const wanted = new Set(entries.map((entry) => entry.dest))
  const removed = snapshotHeld.filter((path) => !wanted.has(path))
  const committed = committedDesignTokens()
  const dropped = (previous?.files ?? []).map((file) => file.dest).filter((dest) => isShipped(dest) && !wanted.has(dest))
  // Validated: from here on the tree changes. A snapshot destination held as something else, such
  // as a symbolic link, is replaced, not written through.
  removeFiles(snapshotHeld.filter((path) => !wanted.has(path) || held.get(path) === null))
  for (const { dest, bytes } of entries) {
    mkdirSync(dirname(join(ROOT, dest)), { recursive: true })
    writeFileSync(join(ROOT, dest), bytes)
  }
  writeFileSync(join(ROOT, SOURCE), `${JSON.stringify(next, null, 2)}\n`)

  report('Added', entries.filter((entry) => !held.has(entry.dest)).map((entry) => entry.dest))
  report('Changed', entries.filter((entry) => held.has(entry.dest) && held.get(entry.dest) !== entry.sha256).map((entry) => entry.dest))
  report('Removed', removed)
  report('Shipped files the design system no longer holds (left in place)', dropped)
  report('Listed assets no board loads (left out)', unreferenced)
  report('Removed tokens still used in web/src', removedTokensInUse(committed, design.join('\n')))
}

function check() {
  const { files } = readJson(join(ROOT, SOURCE))
  if (!Array.isArray(files) || files.length === 0) throw new Refusal(`${SOURCE} lists no files`)
  const listed = new Map(files.map((file) => [file.dest, file.sha256]))
  const problems = []
  for (const [dest, hash] of listed) {
    if (typeof dest !== 'string' || typeof hash !== 'string' || unsafe(dest) || (isShipped(dest) && ![...SHIPPED.values()].includes(dest) && !new RegExp(`^${SHIPPED_FONTS}/[^/]+\\.woff2$`).test(dest))) problems.push(`not a destination this script writes, with a hash: ${dest}`)
  }
  if (problems.length > 0) throw new Refusal(`${SOURCE} is malformed:\n  ${problems.join('\n  ')}`)
  const held = walk(ROOT, SNAPSHOT).filter((path) => path !== SOURCE)
  for (const path of held) if (!listed.has(path)) problems.push(`unexpected: ${path}`)
  for (const [dest, hash] of listed) {
    const path = join(ROOT, dest)
    if (!existsSync(path)) problems.push(`missing: ${dest}`)
    else if (!lstatSync(path).isFile() || sha256(readFileSync(path)) !== hash) problems.push(`changed: ${dest}`)
  }
  if (problems.length === 0) {
    const design = DESIGN_TOKENS.map((name) => readFileSync(join(ROOT, SNAPSHOT, name), 'utf8'))
    problems.push(...tokenProblems(design, [readFileSync(join(ROOT, APP_TOKENS), 'utf8')]))
  }
  if (problems.length > 0) throw new Refusal(`the design files are not what ${SOURCE} records, or the app's tokens differ (docs/internal/design-export.md, Design export):\n  ${problems.join('\n  ')}`)
  console.log(`Design files: ${files.length} match ${SOURCE}, and ${APP_TOKENS} matches the design system's tokens.`)
}

const args = process.argv.slice(2)
try {
  if (args.length === 1 && args[0] === '--check') check()
  else if (args.length === 2 && !args.some((arg) => arg.startsWith('-'))) importDesign(args[0], args[1])
  else {
    console.error('Usage: node scripts/design-import.mjs <prototype-dir> <design-system-dir>\n       node scripts/design-import.mjs --check')
    process.exit(2)
  }
} catch (error) {
  if (!(error instanceof Refusal)) throw error
  console.error(`design-import: ${error.message}`)
  process.exit(1)
}
