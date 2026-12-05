/** Ten stable accent colors; translucent fills remain soft in light and dark themes. */
export const TAG_PALETTE = [
  '#3b82f6', '#0891b2', '#059669', '#d97706', '#8b5cf6',
  '#c026d3', '#6366f1', '#ea580c', '#64748b', '#e11d48'
] as const

function normalizeHex(value: string | undefined): string | undefined {
  if (!value || !/^#(?:[\da-f]{3}|[\da-f]{6})$/i.test(value)) return undefined
  const hex = value.slice(1).toLowerCase()
  return '#' + (hex.length === 3 ? [...hex].map((digit) => digit + digit).join('') : hex)
}

/** FNV-1a over UTF-8 bytes, unsigned on every multiply. */
export function tagHash(tag: string): number {
  let hash = 0x811c9dc5
  for (const byte of new TextEncoder().encode(tag.trim().toLowerCase())) {
    hash = Math.imul(hash ^ byte, 0x01000193) >>> 0
  }
  return hash
}

export function getTagColor(tag: string, overrides: Record<string, string> = {}): string {
  const key = tag.trim().toLowerCase()
  const exact = normalizeHex(overrides[tag])
  if (exact) return exact
  for (const [name, value] of Object.entries(overrides)) {
    if (name.trim().toLowerCase() === key) {
      const color = normalizeHex(value)
      if (color) return color
    }
  }
  return TAG_PALETTE[tagHash(tag) % TAG_PALETTE.length]!
}

export function tagBadgeColors(tag: string, overrides: Record<string, string> = {}) {
  const accent = getTagColor(tag, overrides)
  return { color: accent + '18', textColor: accent, borderColor: accent + '45' }
}
