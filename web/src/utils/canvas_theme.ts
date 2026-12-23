import type { CanvasFilterState, ProjectDevice } from '@/types/models'
import { normalizeCanvasFilterState } from '@/utils/canvas_filter'
import { SYSTEM_FONT_FAMILY } from '@/utils/system_font'

export type CanvasNodeStyle = 'compact' | 'card'
export type CanvasThemePreset = 'light_grid' | 'pure_white' | 'eye_care' | 'dark_tech' | 'custom'
export type CanvasGridMode = 'dot' | 'mesh' | 'none'
export type CanvasGroupMode = 'room' | 'region' | 'region_room' | 'room_only' | 'tier'

export interface CanvasLabelFields {
  hostname: boolean
  model: boolean
  location: boolean
  ports: boolean
  mgmt_ip: boolean
  role: boolean
  tier: boolean
  status: boolean
  tags: boolean
}

export interface CanvasArrangePrefs {
  spacingMode: 'pitch' | 'gap'
  includeLabelBounds: boolean
  preventOverlap: boolean
  anchor: 'start' | 'center' | 'end'
  orthogonalAlign: 'none' | 'top' | 'center'
  horizontalValue: number
  verticalValue: number
  gridColumns: number
  gridOrderBy: 'canvas_reading' | 'hostname_natural' | 'cabinet_u' | 'tier_ha'
  gridOrderByUplinkPort: boolean
  gridLastRowAlign: 'center' | 'left'
  roomGapX: number
  roomGapY: number
  snapToGrid: boolean
}

export const DEFAULT_ARRANGE_PREFS: CanvasArrangePrefs = {
  spacingMode: 'pitch',
  includeLabelBounds: true,
  preventOverlap: true,
  anchor: 'start',
  orthogonalAlign: 'top',
  horizontalValue: 192,
  verticalValue: 128,
  gridColumns: 4,
  gridOrderBy: 'canvas_reading',
  gridOrderByUplinkPort: true,
  gridLastRowAlign: 'center',
  roomGapX: 80,
  roomGapY: 64,
  snapToGrid: false
}

/** Upgrade partial/old view JSON without coercing malformed values or sharing defaults. */
export function normalizeCanvasArrangePrefs(raw: unknown): CanvasArrangePrefs {
  const value = raw && typeof raw === 'object' && !Array.isArray(raw) ? raw as Record<string, unknown> : {}
  const defaults = DEFAULT_ARRANGE_PREFS
  const finite = (input: unknown, fallback: number, min = 0, max = 4096): number =>
    typeof input === 'number' && Number.isFinite(input) ? Math.min(max, Math.max(min, input)) : fallback
  const boolean = (input: unknown, fallback: boolean): boolean => typeof input === 'boolean' ? input : fallback
  const spacingMode = value.spacingMode === 'gap' ? 'gap' : 'pitch'
  return {
    spacingMode,
    includeLabelBounds: boolean(value.includeLabelBounds, defaults.includeLabelBounds),
    preventOverlap: boolean(value.preventOverlap, defaults.preventOverlap),
    anchor: value.anchor === 'center' || value.anchor === 'end' ? value.anchor : defaults.anchor,
    orthogonalAlign: value.orthogonalAlign === 'none' || value.orthogonalAlign === 'center' || value.orthogonalAlign === 'top'
      ? value.orthogonalAlign : defaults.orthogonalAlign,
    horizontalValue: finite(value.horizontalValue, defaults.horizontalValue, spacingMode === 'pitch' ? 1 : 0),
    verticalValue: finite(value.verticalValue, defaults.verticalValue, spacingMode === 'pitch' ? 1 : 0),
    gridColumns: Math.round(finite(value.gridColumns, defaults.gridColumns, 1, 50)),
    gridOrderBy: value.gridOrderBy === 'hostname_natural' || value.gridOrderBy === 'cabinet_u' || value.gridOrderBy === 'tier_ha'
      ? value.gridOrderBy : defaults.gridOrderBy,
    gridOrderByUplinkPort: boolean(value.gridOrderByUplinkPort, defaults.gridOrderByUplinkPort),
    gridLastRowAlign: value.gridLastRowAlign === 'left' ? 'left' : defaults.gridLastRowAlign,
    roomGapX: finite(value.roomGapX, defaults.roomGapX),
    roomGapY: finite(value.roomGapY, defaults.roomGapY),
    snapToGrid: boolean(value.snapToGrid, defaults.snapToGrid)
  }
}

export type EdgeRouterMode = 'manhattan' | 'orth' | 'elk_orth' | 'direct'
export type EdgeConnectorMode = 'rounded' | 'jumpover' | 'normal'

export interface CanvasEdgeRoutingPrefs {
  routerMode: EdgeRouterMode
  connectorMode: EdgeConnectorMode
  avoidThirdPartyRooms: boolean
  corridorTrackSeparation: boolean
  crossRoomTrunkBundling: boolean
  trunkMinLinkCount: number
}

export const DEFAULT_EDGE_ROUTING_PREFS: CanvasEdgeRoutingPrefs = {
  routerMode: 'direct',
  connectorMode: 'rounded',
  avoidThirdPartyRooms: true,
  corridorTrackSeparation: true,
  crossRoomTrunkBundling: false,
  trunkMinLinkCount: 3
}

/** Accept only view preferences; never coerce imported strings into booleans/numbers. */
export function normalizeCanvasEdgeRoutingPrefs(raw: unknown): CanvasEdgeRoutingPrefs {
  const value = raw && typeof raw === 'object' && !Array.isArray(raw) ? raw as Record<string, unknown> : {}
  const defaults = DEFAULT_EDGE_ROUTING_PREFS
  return {
    routerMode: value.routerMode === 'manhattan' || value.routerMode === 'orth' || value.routerMode === 'elk_orth' || value.routerMode === 'direct'
      ? value.routerMode : defaults.routerMode,
    connectorMode: value.connectorMode === 'jumpover' || value.connectorMode === 'normal'
      ? value.connectorMode : defaults.connectorMode,
    avoidThirdPartyRooms: typeof value.avoidThirdPartyRooms === 'boolean' ? value.avoidThirdPartyRooms : defaults.avoidThirdPartyRooms,
    corridorTrackSeparation: typeof value.corridorTrackSeparation === 'boolean' ? value.corridorTrackSeparation : defaults.corridorTrackSeparation,
    crossRoomTrunkBundling: typeof value.crossRoomTrunkBundling === 'boolean' ? value.crossRoomTrunkBundling : defaults.crossRoomTrunkBundling,
    trunkMinLinkCount: typeof value.trunkMinLinkCount === 'number' && Number.isFinite(value.trunkMinLinkCount)
      ? Math.min(50, Math.max(2, Math.round(value.trunkMinLinkCount))) : defaults.trunkMinLinkCount
  }
}

/** Match the server's 200-key / 128-codepoint bounds without changing frame-key identity. */
export function normalizeCollapsedFrameKeys(raw: unknown): string[] {
  if (!Array.isArray(raw)) return []
  const keys = new Set<string>()
  for (const entry of raw) {
    if (typeof entry !== 'string') continue
    const key = entry.trim()
    if (!key || Array.from(key).length > 128 || /[\u0000-\u001f\u007f]/.test(key)) continue
    keys.add(key)
    if (keys.size === 200) break
  }
  return [...keys]
}

export type CanvasPortLabelMode = 'all' | 'focus' | 'hidden'

export function normalizeCanvasPortLabelMode(raw: unknown): CanvasPortLabelMode {
  return raw === 'focus' || raw === 'hidden' ? raw : 'all'
}

export interface CanvasPreferences {
  nodeStyle: CanvasNodeStyle
  labelFields: CanvasLabelFields
  canvasTheme: CanvasThemePreset
  customBgColor: string
  gridMode: CanvasGridMode
  showRoomFrames: boolean
  showDomainFrames: boolean
  showMiniMap: boolean
  neighborHighlight: boolean
  portLabelMode: CanvasPortLabelMode
  frameGroupMode: CanvasGroupMode
  aggregateLinksMode?: boolean
  filter: CanvasFilterState
  arrangePrefs: CanvasArrangePrefs
  edgeRouting: CanvasEdgeRoutingPrefs
  collapsedFrameKeys: string[]
}

export const CANVAS_PREFS_STORAGE_KEY = 'lingtopo_canvas_prefs_v1'

export const DEFAULT_CANVAS_PREFS: CanvasPreferences = {
  nodeStyle: 'compact',
  labelFields: {
    hostname: true,
    model: false,
    location: true,
    ports: true,
    mgmt_ip: false,
    role: false,
    tier: false,
    status: true,
    tags: false
  },
  canvasTheme: 'light_grid',
  customBgColor: '#f8fafc',
  gridMode: 'dot',
  showRoomFrames: true,
  showDomainFrames: true,
  showMiniMap: true,
  neighborHighlight: false,
  portLabelMode: 'all',
  frameGroupMode: 'room',
  filter: normalizeCanvasFilterState(null),
  arrangePrefs: { ...DEFAULT_ARRANGE_PREFS },
  edgeRouting: { ...DEFAULT_EDGE_ROUTING_PREFS },
  collapsedFrameKeys: []
}

export function loadCanvasPreferences(projectId?: string): CanvasPreferences {
  if (typeof window === 'undefined') {
    return structuredClone(DEFAULT_CANVAS_PREFS)
  }
  try {
    const raw = window.localStorage.getItem(projectId ? `${CANVAS_PREFS_STORAGE_KEY}:${projectId}` : CANVAS_PREFS_STORAGE_KEY)
    if (!raw) return structuredClone(DEFAULT_CANVAS_PREFS)
    const parsed = JSON.parse(raw)
    return {
      ...DEFAULT_CANVAS_PREFS,
      ...parsed,
      labelFields: {
        ...DEFAULT_CANVAS_PREFS.labelFields,
        ...(parsed?.labelFields || {})
      },
      portLabelMode: normalizeCanvasPortLabelMode(parsed?.portLabelMode),
      filter: normalizeCanvasFilterState(parsed?.filter),
      arrangePrefs: normalizeCanvasArrangePrefs(parsed?.arrangePrefs),
      edgeRouting: normalizeCanvasEdgeRoutingPrefs(parsed?.edgeRouting),
      collapsedFrameKeys: normalizeCollapsedFrameKeys(parsed?.collapsedFrameKeys)
    }
  } catch {
    return structuredClone(DEFAULT_CANVAS_PREFS)
  }
}

export function saveCanvasPreferences(prefs: CanvasPreferences, projectId?: string) {
  if (typeof window === 'undefined') return
  try {
    window.localStorage.setItem(projectId ? `${CANVAS_PREFS_STORAGE_KEY}:${projectId}` : CANVAS_PREFS_STORAGE_KEY, JSON.stringify(prefs))
  } catch {
    // ignore storage quota errors
  }
}

export interface NodeColorPreset {
  label: string
  value: string // '' = category default
  preview: string
}

export const NODE_COLOR_PRESETS: NodeColorPreset[] = [
  { label: '按分类默认', value: '', preview: 'linear-gradient(135deg,#2563eb,#0d9488)' },
  { label: '晴空蓝', value: '#dbeafe', preview: '#dbeafe' },
  { label: '深海蓝', value: '#1d4ed8', preview: '#1d4ed8' },
  { label: '碧青绿', value: '#ccfbf1', preview: '#ccfbf1' },
  { label: '森翠绿', value: '#15803d', preview: '#15803d' },
  { label: '琥珀橙', value: '#ffedd5', preview: '#ffedd5' },
  { label: '烈焰红', value: '#fee2e2', preview: '#fee2e2' },
  { label: '紫罗兰', value: '#ede9fe', preview: '#ede9fe' },
  { label: '石墨灰', value: '#334155', preview: '#334155' },
  { label: '藏青蓝', value: '#1e3a8a', preview: '#1e3a8a' }
]

export interface CanvasThemeColors {
  id: CanvasThemePreset
  label: string
  bg: string
  gridColor: string
  textPrimary: string
  textSecondary: string
  labelHalo: string
  normalEdgeStroke: string
  normalEdgeText: string
  isDark: boolean
}

export const CANVAS_THEMES: Record<Exclude<CanvasThemePreset, 'custom'>, CanvasThemeColors> = {
  light_grid: {
    id: 'light_grid',
    label: '浅灰点阵',
    bg: '#f8fafc',
    gridColor: '#cbd5e1',
    textPrimary: '#0f172a',
    textSecondary: '#475569',
    labelHalo: '#f8fafc',
    normalEdgeStroke: '#1e293b',
    normalEdgeText: '#0f172a',
    isDark: false
  },
  pure_white: {
    id: 'pure_white',
    label: '纯白图纸',
    bg: '#ffffff',
    gridColor: '#e2e8f0',
    textPrimary: '#0f172a',
    textSecondary: '#475569',
    labelHalo: '#ffffff',
    normalEdgeStroke: '#1e293b',
    normalEdgeText: '#0f172a',
    isDark: false
  },
  eye_care: {
    id: 'eye_care',
    label: '护眼浅绿',
    bg: '#f0fdf4',
    gridColor: '#bbf7d0',
    textPrimary: '#064e3b',
    textSecondary: '#374151',
    labelHalo: '#f0fdf4',
    normalEdgeStroke: '#065f46',
    normalEdgeText: '#064e3b',
    isDark: false
  },
  dark_tech: {
    id: 'dark_tech',
    label: '深蓝暗黑',
    bg: '#0f172a',
    gridColor: '#334155',
    textPrimary: '#f1f5f9',
    textSecondary: '#94a3b8',
    labelHalo: '#0f172a',
    normalEdgeStroke: '#94a3b8',
    normalEdgeText: '#e2e8f0',
    isDark: true
  }
}

export function isLightHex(hex: string): boolean {
  const clean = (hex || '').trim().replace('#', '')
  if (clean.length !== 3 && clean.length !== 6) return true
  const full =
    clean.length === 3
      ? clean
          .split('')
          .map((c) => c + c)
          .join('')
      : clean
  const r = parseInt(full.slice(0, 2), 16)
  const g = parseInt(full.slice(2, 4), 16)
  const b = parseInt(full.slice(4, 6), 16)
  const luminance = (0.299 * r + 0.587 * g + 0.114 * b) / 255
  return luminance > 0.62
}

export function darkenHex(hex: string, factor = 0.22): string {
  const clean = (hex || '').trim().replace('#', '')
  if (clean.length !== 3 && clean.length !== 6) return '#334155'
  const full =
    clean.length === 3
      ? clean
          .split('')
          .map((c) => c + c)
          .join('')
      : clean
  const r = Math.max(0, Math.round(parseInt(full.slice(0, 2), 16) * (1 - factor)))
  const g = Math.max(0, Math.round(parseInt(full.slice(2, 4), 16) * (1 - factor)))
  const b = Math.max(0, Math.round(parseInt(full.slice(4, 6), 16) * (1 - factor)))
  return `#${r.toString(16).padStart(2, '0')}${g.toString(16).padStart(2, '0')}${b.toString(16).padStart(2, '0')}`
}

export function resolveCanvasTheme(preset: CanvasThemePreset, customBgColor: string): CanvasThemeColors {
  if (preset !== 'custom') {
    return CANVAS_THEMES[preset] || CANVAS_THEMES.light_grid
  }
  const bg = /^#(?:[0-9a-fA-F]{3}|[0-9a-fA-F]{6})$/.test(customBgColor) ? customBgColor : '#f8fafc'
  const light = isLightHex(bg)
  return {
    id: 'custom',
    label: '自定义',
    bg,
    gridColor: light ? darkenHex(bg, 0.14) : '#475569',
    textPrimary: light ? '#0f172a' : '#f8fafc',
    textSecondary: light ? '#475569' : '#cbd5e1',
    labelHalo: bg,
    normalEdgeStroke: light ? '#1e293b' : '#94a3b8',
    normalEdgeText: light ? '#0f172a' : '#e2e8f0',
    isDark: !light
  }
}

export function deviceShortCode(dev: Pick<ProjectDevice, 'category' | 'form_factor'>): string {
  if (dev.category === 'Firewall') return 'FW'
  if (dev.category === 'Router') return 'RT'
  if (dev.category === 'Server') return 'SRV'
  if (dev.category === 'Storage') return 'STO'
  if (dev.category === 'Switch' && dev.form_factor === 'chassis') return 'CSW'
  if (dev.category === 'Switch') return 'SW'
  return 'DEV'
}

export function deviceStatusPrefix(status?: string): string {
  switch (status) {
    case 'reused':
      return '[利旧]'
    case 'relocated':
      return '[搬迁]'
    case 'retired':
      return '[退网]'
    default:
      return ''
  }
}

export function formatCanvasCabinetUText(dev: ProjectDevice): string {
  if (dev.u_start !== null && dev.u_start !== undefined && dev.u_start > 0) {
    const h = Math.max(1, dev.u_height || 1)
    return h <= 1 ? `${dev.u_start}U` : `${dev.u_start}U-${dev.u_start + h - 1}U`
  }
  if (dev.u_range_text) {
    return dev.u_range_text.replace(/\bU(\d+)\b/gi, '$1U')
  }
  return ''
}

export const COMPACT_ICON_W = 68
export const COMPACT_ICON_H = 50
export const CARD_NODE_W = 190
export const CARD_NODE_BASE_H = 74

export function buildCompactExternalLines(dev: ProjectDevice, fields: CanvasLabelFields): string[] {
  const lines: string[] = []
  const stPrefix = fields.status ? deviceStatusPrefix(dev.status) : ''

  if (fields.hostname) {
    lines.push(stPrefix ? `${stPrefix} ${dev.hostname}` : dev.hostname)
  } else if (stPrefix) {
    lines.push(stPrefix)
  }

  const metaParts: string[] = []
  if (fields.model && dev.model) {
    metaParts.push(dev.model.length > 20 ? dev.model.slice(0, 19) + '…' : dev.model)
  }
  if (fields.tier && dev.tier) {
    metaParts.push(dev.tier)
  }
  if (fields.role && dev.role) {
    metaParts.push(dev.role)
  }
  if (metaParts.length > 0) {
    lines.push(metaParts.join(' · '))
  }

  const locParts: string[] = []
  if (fields.location) {
    const uStr = formatCanvasCabinetUText(dev)
    const loc = [dev.cabinet, uStr].filter(Boolean).join('·') || dev.room || ''
    if (loc) locParts.push(loc)
  }
  if (fields.mgmt_ip && dev.mgmt_ip) {
    locParts.push(dev.mgmt_ip)
  }
  if (fields.ports && dev.total_ports > 0) {
    locParts.push(`${dev.used_ports}/${dev.total_ports}口`)
  }
  if (locParts.length > 0) {
    lines.push(locParts.join(' | '))
  }

  return lines
}

let _measureCtx: CanvasRenderingContext2D | null | undefined = undefined
const _textWidthCache = new Map<string, number>()

function fallbackEstimateTextWidth(text: string, fontSize: number, fontWeight: number): number {
  let units = 0
  for (const ch of text) {
    const code = ch.codePointAt(0) || 0
    if (code > 0x2e7f) {
      // CJK / fullwidth characters
      units += 1.05
    } else if (/[MW@#%&]/.test(ch)) {
      units += 0.88
    } else if (/[A-Z]/.test(ch)) {
      units += 0.72
    } else if (/[0-9a-z]/.test(ch)) {
      units += 0.62
    } else if (/[.\-|/:,;!'"()[\]\s]/.test(ch)) {
      units += 0.42
    } else {
      units += 0.66
    }
  }
  const weightMul = fontWeight >= 600 ? 1.06 : 1.0
  return Math.ceil(units * fontSize * weightMul)
}

/**
 * Measures rendered pixel width of a single canvas text line with caching.
 * Uses Canvas 2D measureText in browser environments and falls back to per-class estimation.
 */
export function measureCanvasTextWidth(
  text: string,
  fontSize: number,
  fontWeight = 500,
  fontFamily = SYSTEM_FONT_FAMILY
): number {
  if (!text) return 0
  const cacheKey = `${fontWeight}|${fontSize}|${fontFamily}|${text}`
  const cached = _textWidthCache.get(cacheKey)
  if (cached !== undefined) return cached

  let width = 0
  if (_measureCtx === undefined) {
    if (typeof document !== 'undefined') {
      try {
        const canvas = document.createElement('canvas')
        _measureCtx = canvas.getContext('2d')
      } catch {
        _measureCtx = null
      }
    } else {
      _measureCtx = null
    }
  }

  if (_measureCtx) {
    _measureCtx.font = `${fontWeight} ${fontSize}px ${fontFamily}`
    // Add slight safety factor for SVG vs Canvas subpixel kerning differences
    width = Math.ceil(_measureCtx.measureText(text).width * 1.03)
  } else {
    width = fallbackEstimateTextWidth(text, fontSize, fontWeight)
  }

  if (_textWidthCache.size > 4000) {
    _textWidthCache.clear()
  }
  _textWidthCache.set(cacheKey, width)
  return width
}

/**
 * Computes minimum width of a group frame so its header title never overflows the right border.
 */
export function estimateFrameMinWidth(title: string, fontSize: number, refX: number, baseMinW: number): number {
  const titleW = measureCanvasTextWidth(title, fontSize, 700, SYSTEM_FONT_FAMILY)
  return Math.max(baseMinW, Math.ceil(titleW + refX + 18))
}

/** SVG chip geometry shared by node rendering, frames and automatic layout. */
export function canvasTagRowLayout(dev: ProjectDevice, prefs: CanvasPreferences, cardTotalHeight: number) {
  const tags = [...new Map((dev.tags || []).map((tag) => [tag.trim().toLowerCase(), tag.trim()])).values()].filter(Boolean)
  const chips = prefs.labelFields.tags ? tags.slice(0, 2).map((tag) => {
    let text = tag
    const letters = Array.from(tag)
    while (letters.length > 1 && measureCanvasTextWidth(text, 10, 600) > 60) {
      letters.pop()
      text = letters.join('') + '…'
    }
    return { tag, text, title: tag, width: Math.min(72, Math.max(24, measureCanvasTextWidth(text, 10, 600) + 12)) }
  }) : []
  if (chips.length && tags.length > 2) chips.push({ tag: '', text: '+' + (tags.length - 2), title: tags.slice(2).join(' / '), width: 34 })
  const width = chips.reduce((sum, chip) => sum + chip.width, 0) + Math.max(0, chips.length - 1) * 4
  const bodyWidth = prefs.nodeStyle === 'compact' ? COMPACT_ICON_W : CARD_NODE_W
  const baseExtra = prefs.nodeStyle === 'compact' ? (buildCompactExternalLines(dev, prefs.labelFields).length * 15 + 10) : 4
  let x = (bodyWidth - width) / 2
  const y = (prefs.nodeStyle === 'compact' ? COMPACT_ICON_H : cardTotalHeight) + baseExtra
  return { width, y, height: chips.length ? 18 : 0, chips: chips.map((chip) => { const item = { ...chip, x, y }; x += chip.width + 4; return item }) }
}

/**
 * Estimates total vertical & horizontal extent (icon + external labels below) so frames & exports never clip text.
 */
export function computeNodeTotalBounds(
  dev: ProjectDevice,
  prefs: CanvasPreferences,
  cardTotalHeight: number
): { width: number; topHeight: number; bottomExtra: number; sidePad: number } {
  const tagRow = canvasTagRowLayout(dev, prefs, cardTotalHeight)
  if (prefs.nodeStyle === 'card') {
    return {
      width: CARD_NODE_W,
      topHeight: cardTotalHeight,
      bottomExtra: tagRow.height ? tagRow.y + tagRow.height + 4 - cardTotalHeight : 4,
      sidePad: 4
    }
  }
  const lines = buildCompactExternalLines(dev, prefs.labelFields)
  const lineCount = lines.length
  let maxLineW = COMPACT_ICON_W
  lines.forEach((line, i) => {
    const fontSize = i === 0 ? 11.5 : 10.5
    const fontWeight = i === 0 ? 700 : 500
    const fontFamily = SYSTEM_FONT_FAMILY
    // +8 accounts for 3.5px paintOrder stroke halo on both ends
    const w = measureCanvasTextWidth(line, fontSize, fontWeight, fontFamily) + 8
    if (w > maxLineW) maxLineW = w
  })
  maxLineW = Math.max(maxLineW, tagRow.width)
  const halfExtra = Math.ceil((maxLineW - COMPACT_ICON_W) / 2)
  return {
    width: COMPACT_ICON_W,
    topHeight: COMPACT_ICON_H,
    bottomExtra: tagRow.height ? tagRow.y + tagRow.height + 4 - COMPACT_ICON_H : lineCount > 0 ? 10 + lineCount * 15 : 4,
    sidePad: Math.max(6, halfExtra + 4)
  }
}
