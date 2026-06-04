function detectMacPlatform(): boolean {
  if (typeof navigator === 'undefined') return false

  const nav = navigator as Navigator & { userAgentData?: { platform?: string } }
  const platform = nav.userAgentData?.platform || navigator.platform || navigator.userAgent || ''

  return /Mac|iP(hone|ad)/.test(platform)
}

export const isMacPlatform = detectMacPlatform()
export const commandPaletteShortcutLabel = isMacPlatform ? '⌘K' : 'Ctrl+K'
