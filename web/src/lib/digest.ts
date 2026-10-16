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

// A repo digest (repo@sha256:…) is shortened to its digest: the repository is not part of the
// image's identity, and prefixing "sha256:" onto a registry host would print "sha256:localhost…".
export function formatDigest(digest: string | null | undefined): string {
  if (!digest || digest === '—') return '—'

  const bare = digest.slice(digest.lastIndexOf('@') + 1)
  const normalized = bare.startsWith('sha256:') ? bare : `sha256:${bare}`
  const hash = normalized.slice(7)
  if (hash.length <= 13) return normalized

  return `sha256:${hash.slice(0, 9)}…${hash.slice(-4)}`
}
