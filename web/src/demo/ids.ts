// Deterministic slug → UUID-shaped hex ID (FNV-32 hash).
// The reverse map is populated on first slugToId call so idToSlug round-trips.

const toId = new Map<string, string>()
const toSlug = new Map<string, string>()

function fnv32(s: string): number {
  let h = 0x811c9dc5
  for (let i = 0; i < s.length; i++) {
    h ^= s.charCodeAt(i)
    h = Math.imul(h, 0x01000193)
  }
  return h >>> 0
}

function makeId(slug: string): string {
  const a = fnv32(slug).toString(16).padStart(8, '0')
  const b = fnv32(slug + '\x01').toString(16).padStart(8, '0')
  const c = fnv32(slug + '\x02').toString(16).padStart(8, '0')
  const d = fnv32(slug + '\x03').toString(16).padStart(8, '0')
  // 8-4-4-4-12 UUID format
  return `${a}-${b.slice(0, 4)}-4${b.slice(5, 8)}-8${c.slice(1, 4)}-${d}${a.slice(0, 4)}`
}

export function slugToId(slug: string): string {
  let id = toId.get(slug)
  if (!id) {
    id = makeId(slug)
    toId.set(slug, id)
    toSlug.set(id, slug)
  }
  return id
}

export function idToSlug(id: string): string | undefined {
  return toSlug.get(id)
}
