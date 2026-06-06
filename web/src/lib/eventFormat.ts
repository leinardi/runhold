export function fmtEventTime(dateStr: string): string {
  return new Date(dateStr).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' })
}

export function eventKind(result: string): 'ok' | 'danger' | 'warn' {
  if (result === 'success') return 'ok'
  if (result === 'failure') return 'danger'
  return 'warn'
}
