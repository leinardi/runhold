export type Status =
  | 'running'
  | 'restarting'
  | 'pending'
  | 'paused'
  | 'failed'
  | 'complete'
  | 'shutdown'
  | 'starting'
  | 'healthy'
  | 'exited'
  | 'rejected'
  | 'updating'

const KNOWN: Status[] = [
  'running',
  'restarting',
  'pending',
  'paused',
  'failed',
  'complete',
  'shutdown',
  'starting',
  'healthy',
  'exited',
  'rejected',
  'updating',
]

// fallow-ignore-next-line unused-export complexity
export function toStatus(raw: string | null | undefined): Status {
  if (!raw) return 'pending'
  const s = raw.toLowerCase()
  if ((KNOWN as string[]).includes(s)) return s as Status
  if (s === 'created') return 'starting'
  if (s === 'dead' || s === 'removing') return 'shutdown'
  if (s === 'allocated' || s === 'assigned' || s === 'accepted' || s === 'preparing' || s === 'ready') return 'pending'
  return 'pending'
}
