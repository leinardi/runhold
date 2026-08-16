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

export function formatDigest(digest: string | null | undefined): string {
  if (!digest || digest === '—') return '—'

  const normalized = digest.startsWith('sha256:') ? digest : `sha256:${digest}`
  const hash = normalized.slice(7)
  if (hash.length <= 13) return normalized

  return `sha256:${hash.slice(0, 9)}…${hash.slice(-4)}`
}
