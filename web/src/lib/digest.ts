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

// formatDigest's head…tail without its algorithm prefix, so a hash still reads the same as on every
// other digest surface. The Images table holds the running and the remote digest in one column, and
// this length keeps each on one line where the prefixed form would wrap to three; the full digest
// goes in the cell's title.
export function compactDigest(digest: string | null | undefined): string {
  const short = formatDigest(digest)

  return short.startsWith('sha256:') ? short.slice(7) : short
}

// The bare digest a value names, whether bare already or a repo digest (repo@sha256:…).
function bareDigest(value: string | null | undefined): string {
  return value ? value.slice(value.lastIndexOf('@') + 1) : ''
}

// Whether the running digest is the image the tag names: the platform manifest the check resolved,
// or the index it sits in, which is what Swarm pins a service to. The controller's verdict reads
// both (checkmodel.RunningIsCurrent), so the Images table does too.
export function runningIsCurrent(
  running: string | null | undefined,
  remote: string | null | undefined,
  index: string | null | undefined,
): boolean {
  const bare = bareDigest(running)
  if (!bare) return false

  return bare === bareDigest(remote) || bare === bareDigest(index)
}
