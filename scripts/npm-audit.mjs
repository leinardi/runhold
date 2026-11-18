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
 */

/**
 * npm-audit.mjs <npm-root> <audit-level> <exceptions-file>
 *
 * `npm audit --audit-level=<level>` for one npm root, with one addition: the advisories listed in
 * the exceptions file are accepted, and nothing else is. npm audit has no way to accept a single
 * advisory, and an advisory with no patched version (or a fix only as a semver-major downgrade)
 * would otherwise leave the whole audit red with no commit able to turn it green.
 *
 * The verdict is npm's own: a package's severity in an npm audit report is the highest severity of
 * the advisories it reaches, so failing on every advisory at or above the level fails on exactly
 * what `npm audit --audit-level` fails on. An exception is refused, and fails the run, when it:
 *
 *   - has no reason on the comment line directly above it;
 *   - is not a GitHub advisory ID with an expiry date (`GHSA-xxxx-xxxx-xxxx exp:YYYY-MM-DD`);
 *   - has expired, or expires more than MAX_EXPIRY_DAYS from today, so it is re-checked on a
 *     schedule instead of being renewed once and forgotten;
 *   - names an advisory the audit no longer reports at the level, so a fixed advisory leaves no
 *     stale entry behind;
 *   - names an advisory that a production dependency reaches (`npm audit --omit=dev`): only build
 *     and test tooling can be excepted, never what ships. The one way past this is a `build-only:`
 *     list naming the direct production dependencies the advisory is reached through, each of
 *     them a build-time plugin whose code never ships in the bundle (the reason line says why).
 *     The list is checked, not trusted: the run fails if a direct production dependency outside
 *     it reaches the advisory, so a new path to it is caught the day it appears, and if a listed
 *     package no longer reaches it, so the list cannot outlive its reason.
 *
 * Anything this script cannot read the way it expects (npm failing, a report it does not
 * recognise, a severity it does not know) fails the run rather than passing it.
 */

import { spawnSync } from 'node:child_process'
import { readFileSync } from 'node:fs'

const MAX_EXPIRY_DAYS = 92
const DAY_MS = 24 * 60 * 60 * 1000
const SEVERITIES = ['info', 'low', 'moderate', 'high', 'critical']
const ENTRY =
  /^(GHSA(?:-[0-9a-z]{4}){3}) exp:(\d{4}-\d{2}-\d{2})(?: build-only:([@a-z0-9._/-]+(?:,[@a-z0-9._/-]+)*))?$/
const GHSA_URL = /\/(GHSA(?:-[0-9a-z]{4}){3})$/

function fail(message) {
  console.error(`[npm-audit] ${message}`)
  process.exit(1)
}

function rank(severity) {
  const index = SEVERITIES.indexOf(severity)
  // Unknown is treated as the worst there is: a severity this script cannot place must not pass.
  return index === -1 ? SEVERITIES.length : index
}

function todayUTC() {
  const now = new Date()
  return Date.UTC(now.getUTCFullYear(), now.getUTCMonth(), now.getUTCDate())
}

function parseDate(text) {
  const [year, month, day] = text.split('-').map(Number)
  const time = Date.UTC(year, month - 1, day)
  // Date.UTC rolls 2026-02-31 over into March; a date that does not round-trip is not a date.
  return new Date(time).toISOString().slice(0, 10) === text ? time : null
}

function readExceptions(path, errors) {
  let text
  try {
    text = readFileSync(path, 'utf8')
  } catch (error) {
    fail(`cannot read the exceptions file ${path}: ${error.message}`)
  }

  const today = todayUTC()
  const exceptions = new Map()
  let previous = ''

  for (const [index, raw] of text.split('\n').entries()) {
    const line = raw.trim()
    const where = `${path}:${index + 1}`

    if (line !== '' && !line.startsWith('#')) {
      const match = ENTRY.exec(line)
      const expiry = match ? parseDate(match[2]) : null

      if (!match) {
        errors.push(`${where}: "${line}" is not "GHSA-xxxx-xxxx-xxxx exp:YYYY-MM-DD [build-only:pkg,…]"`)
      } else if (expiry === null) {
        errors.push(`${where}: ${match[2]} is not a calendar date`)
      } else if (!/^#\s*\S/.test(previous)) {
        errors.push(`${where}: ${match[1]} has no reason on the comment line directly above it`)
      } else if (exceptions.has(match[1])) {
        errors.push(`${where}: ${match[1]} is listed twice`)
      } else if (expiry < today) {
        errors.push(`${where}: the exception for ${match[1]} expired on ${match[2]}; re-check the advisory and renew or remove it`)
      } else if (expiry > today + MAX_EXPIRY_DAYS * DAY_MS) {
        errors.push(`${where}: ${match[1]} expires on ${match[2]}, more than ${MAX_EXPIRY_DAYS} days from today`)
      } else {
        exceptions.set(match[1], {
          expiry: match[2],
          buildOnly: new Set(match[3] ? match[3].split(',') : []),
        })
      }
    }

    previous = line
  }

  return exceptions
}

function audit(root, extraArgs) {
  const result = spawnSync('npm', ['--prefix', root, 'audit', '--json', ...extraArgs], {
    encoding: 'utf8',
    maxBuffer: 256 * 1024 * 1024,
  })
  const command = `npm --prefix ${root} audit --json ${extraArgs.join(' ')}`.trim()

  if (result.error) {
    fail(`${command} did not run: ${result.error.message}`)
  }

  let report
  try {
    report = JSON.parse(result.stdout)
  } catch {
    fail(`${command} printed no JSON report (exit ${result.status}):\n${result.stderr}${result.stdout}`)
  }

  // npm audit exits 1 whenever it finds anything, so the exit status says nothing on its own; what
  // matters is that the output is a report and not an error.
  if (report.error || report.auditReportVersion !== 2 || typeof report.vulnerabilities !== 'object') {
    fail(`${command} did not produce an audit report (exit ${result.status}):\n${result.stdout}${result.stderr}`)
  }

  return report
}

// advisories returns the advisories of a report, each with the vulnerable packages that name it.
// A package whose `via` is a package name only inherits its severity from an advisory listed on
// another package, so every severity in the report is accounted for by these objects.
function advisories(report) {
  const found = new Map()

  for (const vulnerability of Object.values(report.vulnerabilities)) {
    for (const via of vulnerability.via ?? []) {
      if (typeof via !== 'object' || via === null) {
        continue
      }

      const id = GHSA_URL.exec(via.url ?? '')?.[1] ?? `npm advisory ${via.source}`
      const advisory = found.get(id) ?? {
        id,
        severity: via.severity,
        title: via.title,
        url: via.url,
        packages: new Set(),
      }
      if (rank(via.severity) > rank(advisory.severity)) {
        advisory.severity = via.severity
      }
      advisory.packages.add(`${via.name} ${via.range}`)
      found.set(id, advisory)
    }
  }

  return found
}

// directReachers returns the direct dependencies of a report whose vulnerability chain reaches the
// advisory id, however deep the vulnerable package sits under them. It searches backwards from the
// packages that name the advisory, along every package-name `via`, so a cycle in the graph can
// neither hide a path nor be followed forever.
function directReachers(report, id) {
  const vulnerabilities = report.vulnerabilities
  const dependents = new Map()
  const queue = []

  for (const [name, vulnerability] of Object.entries(vulnerabilities)) {
    for (const via of vulnerability.via ?? []) {
      if (typeof via === 'string') {
        dependents.set(via, [...(dependents.get(via) ?? []), name])
      } else if (via !== null && typeof via === 'object') {
        if ((GHSA_URL.exec(via.url ?? '')?.[1] ?? `npm advisory ${via.source}`) === id) {
          queue.push(name)
        }
      }
    }
  }

  const reached = new Set(queue)
  while (queue.length > 0) {
    for (const dependent of dependents.get(queue.shift()) ?? []) {
      if (!reached.has(dependent)) {
        reached.add(dependent)
        queue.push(dependent)
      }
    }
  }

  return [...reached].filter((name) => vulnerabilities[name]?.isDirect)
}

function atLevel(found, level) {
  return [...found.values()].filter((advisory) => rank(advisory.severity) >= rank(level))
}

function npmCountAtLevel(report, level) {
  const counts = report.metadata?.vulnerabilities ?? {}
  return Object.entries(counts)
    .filter(([severity]) => severity !== 'total' && rank(severity) >= rank(level))
    .reduce((sum, [, count]) => sum + count, 0)
}

function describe(advisory) {
  return `${advisory.id} (${advisory.severity}) in ${[...advisory.packages].join(', ')}: ${advisory.title}\n    ${advisory.url}`
}

const [root, level, exceptionsPath] = process.argv.slice(2)

if (!root || !exceptionsPath || !SEVERITIES.includes(level)) {
  console.error(`usage: npm-audit.mjs <npm-root> <${SEVERITIES.join('|')}> <exceptions-file>`)
  process.exit(2)
}

const errors = []
const exceptions = readExceptions(exceptionsPath, errors)
const report = audit(root, [])
const reported = atLevel(advisories(report), level)

if (reported.length === 0 && npmCountAtLevel(report, level) > 0) {
  fail(`npm counts vulnerabilities at ${level} or above, but none of them names an advisory this script can read; run npm audit in ${root}`)
}

const accepted = reported.filter((advisory) => exceptions.has(advisory.id))
const failing = reported.filter((advisory) => !exceptions.has(advisory.id))

for (const id of exceptions.keys()) {
  if (!accepted.some((advisory) => advisory.id === id)) {
    errors.push(`${exceptionsPath}: ${id} is accepted, but the audit does not report it at ${level} or above; remove the entry`)
  }
}

if (accepted.length > 0) {
  const productionReport = audit(root, ['--omit=dev'])
  const production = advisories(productionReport)
  for (const advisory of accepted) {
    const { buildOnly } = exceptions.get(advisory.id)
    const reachers = production.has(advisory.id) ? directReachers(productionReport, advisory.id) : []

    if (production.has(advisory.id) && reachers.length === 0) {
      // Reached from production, but through no direct dependency this script can name: nothing
      // a build-only list could vouch for.
      errors.push(`${exceptionsPath}: ${advisory.id} is reached from a production dependency this script cannot attribute, which an exception may never cover`)
      continue
    }

    for (const name of reachers.filter((reacher) => !buildOnly.has(reacher))) {
      errors.push(`${exceptionsPath}: ${advisory.id} is reached from the production dependency ${name}, which its build-only list does not name; an exception may never cover what ships`)
    }

    for (const name of [...buildOnly].filter((listed) => !reachers.includes(listed))) {
      errors.push(`${exceptionsPath}: ${advisory.id} lists ${name} as build-only, but ${name} no longer reaches it in production; remove it from the list`)
    }
  }
}

for (const advisory of accepted) {
  const { expiry, buildOnly } = exceptions.get(advisory.id)
  const through = buildOnly.size > 0 ? ` (build-only through ${[...buildOnly].join(', ')})` : ''
  console.log(`[npm-audit] accepted until ${expiry}${through}: ${describe(advisory)}`)
}

for (const advisory of failing) {
  errors.push(describe(advisory))
}

if (errors.length > 0) {
  console.error(`[npm-audit] ${root}: ${errors.length} problem(s) at audit level ${level}; npm audit there has the full report`)
  for (const error of errors) {
    console.error(`  ${error}`)
  }
  process.exit(1)
}

console.log(`[npm-audit] ${root}: no unaccepted advisory at ${level} or above`)
