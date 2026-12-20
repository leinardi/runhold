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

import { formatFixed, formatPercent, formatRounded, uiLocale } from './numberFormat'
import { formatBytes } from './pruneFormat'
import { unitLabels } from './units'

export const NO_VALUE = '—'

// The API sends null when a reading could not be taken, and 0 when the container really was idle.
// Only null becomes an em dash — collapsing the two would let an unreachable replica masquerade
// as a quiet one.
export function formatCpuPercent(cpuPercent: number | null | undefined): string {
  if (cpuPercent == null) return NO_VALUE
  return formatPercent(cpuPercent)
}

// Renders "used / limit" when the limit is meaningful. Docker reports the host's total memory as
// the limit for an unconstrained container, so a limit at or below the usage tells us nothing and
// is dropped rather than shown as a misleading ceiling.
export function formatMemory(
  memoryBytes: number | null | undefined,
  memoryLimitBytes?: number | null,
): string {
  if (memoryBytes == null) return NO_VALUE
  const used = formatBytes(memoryBytes)
  if (memoryLimitBytes == null || memoryLimitBytes <= memoryBytes) return used
  return `${used} / ${formatBytes(memoryLimitBytes)}`
}

// A size in the largest binary unit it reaches: one decimal from GiB up, whole below.
function binarySize(bytes: number, write: (value: number, digits: number) => string): string {
  const units = unitLabels(uiLocale()).binary
  let value = bytes
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit++
  }
  return `${unit >= 3 ? write(value, 1) : Math.round(value)} ${units[unit]}`
}

// A workload's memory, summed over its replicas, in the binary units Docker itself reports memory
// in ("98 MiB"). The sum has no single limit to set it against, so none is shown.
export function formatMemoryBinary(memoryBytes: number | null | undefined): string {
  return memoryBytes == null ? NO_VALUE : binarySize(memoryBytes, formatFixed)
}

// A memory size someone chose — a host's total, a container's limit or reservation ("32 GiB",
// "2 GiB"): the binary units Docker reports them in, a whole number of them without a trailing ".0".
export function formatMemorySize(memoryBytes: number | null | undefined): string {
  return memoryBytes == null ? NO_VALUE : binarySize(memoryBytes, formatRounded)
}

const DECIMAL_STEP = 1000
// Up to PB.
const LARGEST_DISK_UNIT = 5

// A disk's used-of-total, both in the total's decimal unit so the unit is written once ("64 of
// 120 GB"): a disk is sized in decimal units, and two units in one figure read as two scales.
export function formatUsedOfTotal(usedBytes: number, totalBytes: number): { used: string; total: string } {
  let scale = 1
  let unit = 0
  while (totalBytes / scale >= DECIMAL_STEP && unit < LARGEST_DISK_UNIT) {
    scale *= DECIMAL_STEP
    unit++
  }
  const figure = (bytes: number) => formatRounded(bytes / scale, 1)

  return { used: figure(usedBytes), total: `${figure(totalBytes)} ${unitLabels(uiLocale()).decimal[unit]}` }
}
