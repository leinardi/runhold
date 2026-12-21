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

import { joinSentences } from '@/lib/punctuation'
import type { Translate } from '@/lib/translate'

/** What a workload's CPU and memory figures were sampled from. */
export interface StatsSample {
  containers: number
  sampled: number
  unconfirmed: number
}

/**
 * The note under a workload's CPU and memory, or null when the figures need none. Replicas on an
 * engine that cannot confirm per-container accounting add their own sentence, since partial and
 * unconfirmed can both hold.
 */
export function statsNoteText(t: Translate, stats: StatsSample): string | null {
  if (stats.containers === 0) return t('workloads.detail.stats.noRunning')
  const notes: string[] = []
  if (stats.sampled < stats.containers) {
    notes.push(t('workloads.detail.stats.partial', { sampled: stats.sampled, total: stats.containers }))
  }
  if (stats.unconfirmed > 0) {
    notes.push(t('workloads.detail.stats.unconfirmed', { count: stats.unconfirmed }, stats.unconfirmed))
  }
  return notes.length > 0 ? joinSentences(notes) : null
}
