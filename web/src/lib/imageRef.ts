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

// An image's base reference, the way the controller names an Images row (internal/image
// BaseRefOf): the registry Docker would pull from, the repository with Docker Hub's library/
// prefix, and the tag — latest when none is written — without any digest. A run report and a
// workload carry the reference as declared, `nginx:1.27@sha256:…` say, and that is the row
// `docker.io/library/nginx:1.27`.
export function baseRef(ref: string): string {
  const name = ref.split('@')[0] ?? ref
  const slash = name.indexOf('/')
  const first = slash < 0 ? '' : name.slice(0, slash)
  // The first segment is a registry only when it looks like a host, which is Docker's own rule.
  const hasRegistry = first !== '' && (first.includes('.') || first.includes(':') || first === 'localhost')
  // index.docker.io is Docker Hub's other name, which the controller's parser folds into docker.io.
  const registry = !hasRegistry || first === 'index.docker.io' ? 'docker.io' : first
  let rest = hasRegistry ? name.slice(slash + 1) : name

  const colon = rest.lastIndexOf(':')
  const hasTag = colon > rest.lastIndexOf('/')
  const tag = hasTag ? rest.slice(colon + 1) : ref.includes('@') ? '' : 'latest'
  if (hasTag) rest = rest.slice(0, colon)

  if (registry === 'docker.io' && !rest.includes('/')) rest = `library/${rest}`

  return tag ? `${registry}/${rest}:${tag}` : `${registry}/${rest}`
}

// Whether two references name the same image, that is the same Images row.
export function sameImage(first: string, second: string): boolean {
  return baseRef(first) === baseRef(second)
}
