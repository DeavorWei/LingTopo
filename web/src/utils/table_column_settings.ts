import type { DataTableColumns } from 'naive-ui'

export interface TableColumnSetting {
  /** Manual column widths in px; columns without an entry use adaptive width. */
  widths: Record<string, number>
  /** Hidden column keys. */
  hidden: string[]
}

export interface TableColumnDefinition {
  key: string
  title: string
}

export const TABLE_COLUMN_SETTINGS_STORAGE_KEY = 'lingtopo.table-column-settings.v1'
export const TABLE_COLUMN_WIDTH_MIN = 40
export const TABLE_COLUMN_WIDTH_MAX = 1200

export function emptyTableColumnSetting(): TableColumnSetting {
  return { widths: {}, hidden: [] }
}

function normalizeWidth(value: unknown): number | null {
  if (typeof value !== 'number' || !Number.isFinite(value)) return null
  return Math.min(TABLE_COLUMN_WIDTH_MAX, Math.max(TABLE_COLUMN_WIDTH_MIN, Math.round(value)))
}

export function normalizeTableColumnSetting(raw: unknown): TableColumnSetting {
  const result = emptyTableColumnSetting()
  if (!raw || typeof raw !== 'object' || Array.isArray(raw)) return result
  const source = raw as { widths?: unknown; hidden?: unknown }
  if (source.widths && typeof source.widths === 'object' && !Array.isArray(source.widths)) {
    for (const [key, value] of Object.entries(source.widths)) {
      if (!key) continue
      const width = normalizeWidth(value)
      if (width !== null) result.widths[key] = width
    }
  }
  if (Array.isArray(source.hidden)) {
    const seen = new Set<string>()
    for (const value of source.hidden) {
      if (typeof value !== 'string' || !value || seen.has(value)) continue
      seen.add(value)
      result.hidden.push(value)
    }
  }
  return result
}

function defaultStorage(): Storage | null {
  try {
    return typeof window !== 'undefined' ? window.localStorage : null
  } catch {
    return null
  }
}

export function readTableColumnSettingsMap(storage: Storage | null = defaultStorage()): Record<string, TableColumnSetting> {
  if (!storage) return {}
  try {
    const raw = storage.getItem(TABLE_COLUMN_SETTINGS_STORAGE_KEY)
    if (!raw) return {}
    const parsed: unknown = JSON.parse(raw)
    if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) return {}
    const result: Record<string, TableColumnSetting> = {}
    for (const [tableId, value] of Object.entries(parsed)) {
      if (!tableId) continue
      result[tableId] = normalizeTableColumnSetting(value)
    }
    return result
  } catch {
    return {}
  }
}

export function loadTableColumnSetting(tableId: string, storage: Storage | null = defaultStorage()): TableColumnSetting {
  return readTableColumnSettingsMap(storage)[tableId] ?? emptyTableColumnSetting()
}

export function saveTableColumnSetting(tableId: string, setting: TableColumnSetting, storage: Storage | null = defaultStorage()): void {
  if (!storage) return
  try {
    const all = readTableColumnSettingsMap(storage)
    all[tableId] = normalizeTableColumnSetting(setting)
    storage.setItem(TABLE_COLUMN_SETTINGS_STORAGE_KEY, JSON.stringify(all))
  } catch {
    // Ignore private-mode / quota failures; the in-memory setting still applies for this session.
  }
}

function columnTitleText(column: unknown): string {
  const title = (column as { title?: unknown } | null)?.title
  return typeof title === 'string' ? title : ''
}

function isWideChar(char: string): boolean {
  const cp = char.codePointAt(0) ?? 0
  if (cp < 0x1100) return false
  return (
    cp <= 0x115f ||
    cp === 0x2329 ||
    cp === 0x232a ||
    (cp >= 0x2e80 && cp <= 0xa4cf && cp !== 0x303f) ||
    (cp >= 0xac00 && cp <= 0xd7a3) ||
    (cp >= 0xf900 && cp <= 0xfaff) ||
    (cp >= 0xfe30 && cp <= 0xfe6f) ||
    (cp >= 0xff00 && cp <= 0xff60) ||
    (cp >= 0xffe0 && cp <= 0xffe6) ||
    (cp >= 0x1f300 && cp <= 0x1faff) ||
    (cp >= 0x20000 && cp <= 0x3fffd)
  )
}

function textDisplayWidth(text: string): number {
  let width = 0
  for (const char of text) {
    width += isWideChar(char) ? 13 : 7.5
  }
  return Math.ceil(width)
}

/** Approximate natural header width: CJK glyphs are wider than ASCII, plus cell padding. */
export function adaptiveColumnWidth(title: string, extraPadding = 0): number {
  return Math.max(40, textDisplayWidth(title) + 24 + extraPadding)
}

function measureTagBadgesWidth(tags: unknown[], max = 3): number {
  const seen = new Set<string>()
  const normalized: string[] = []
  for (const raw of tags) {
    if (typeof raw !== 'string') continue
    const tag = raw.trim()
    if (!tag) continue
    const key = tag.toLowerCase()
    if (seen.has(key)) continue
    seen.add(key)
    normalized.push(tag)
  }
  if (!normalized.length) return 0
  const limit = Math.max(0, Math.floor(max))
  const visible = normalized.slice(0, limit)
  const hiddenCount = normalized.length - visible.length
  let width = 0
  visible.forEach((tag, index) => {
    if (index > 0) width += 4
    width += Math.min(textDisplayWidth(tag), 180) + 18
  })
  if (hiddenCount > 0) {
    if (visible.length > 0) width += 4
    width += textDisplayWidth(`+${hiddenCount}`) + 14
  }
  return width
}

/** Measures the widest text/badge content rendered by a cell VNode without mounting it. */
function measureVNodeWidth(vnode: unknown): number {
  if (vnode === null || vnode === undefined || typeof vnode === 'boolean') return 0
  if (typeof vnode === 'string') return textDisplayWidth(vnode)
  if (typeof vnode === 'number') return textDisplayWidth(String(vnode))
  if (Array.isArray(vnode)) {
    let total = 0
    let count = 0
    for (const child of vnode) {
      const width = measureVNodeWidth(child)
      if (width > 0) {
        total += width
        count++
      }
    }
    return count > 1 ? total + (count - 1) * 4 : total
  }
  if (typeof vnode !== 'object') return 0
  const props = (vnode as { props?: Record<string, unknown> | null }).props
  if (props && Array.isArray(props.tags)) {
    return measureTagBadgesWidth(props.tags, typeof props.max === 'number' ? props.max : 3)
  }
  const children = (vnode as { children?: unknown }).children
  if (typeof children === 'string' || typeof children === 'number' || Array.isArray(children)) {
    return measureVNodeWidth(children)
  }
  if (typeof children === 'function') {
    try {
      return measureVNodeWidth((children as () => unknown)())
    } catch {
      return 0
    }
  }
  if (children && typeof children === 'object') {
    const slots = children as Record<string, unknown>
    if (typeof slots.default === 'function') {
      try {
        return measureVNodeWidth((slots.default as () => unknown)())
      } catch {
        return 0
      }
    }
    let total = 0
    let count = 0
    for (const slot of Object.values(slots)) {
      if (typeof slot !== 'function') continue
      try {
        const width = measureVNodeWidth((slot as () => unknown)())
        if (width > 0) {
          total += width
          count++
        }
      } catch {
        // Ignore slots that require render context; fall back to other columns/rows.
      }
    }
    return count > 1 ? total + (count - 1) * 4 : total
  }
  return 0
}

function measureCellContent(row: Record<string, any>, column: Record<string, any>, key: string): number {
  if (typeof column.render === 'function') {
    try {
      const rendered = column.render(row, 0)
      const width = measureVNodeWidth(rendered)
      if (width > 0) return width
    } catch {
      // Fall through to the raw row field when a custom renderer cannot run headlessly.
    }
  }
  const value = row[key]
  if (value === null || value === undefined) return 0
  if (typeof value === 'string') return textDisplayWidth(value)
  if (typeof value === 'number') return textDisplayWidth(String(value))
  if (Array.isArray(value)) return measureTagBadgesWidth(value, 3)
  return textDisplayWidth(String(value))
}

export interface AdaptiveColumnWidthOptions {
  /** Horizontal cell padding (left + right) added to measured content. */
  cellPadding?: number
  /** Maximum adaptive width in px. */
  maxWidth?: number
  /** Minimum adaptive width in px. */
  minWidth?: number
  /** Per-column maximum width override keyed by column key. */
  columnMaxWidth?: Record<string, number>
}

/**
 * Computes content-adaptive widths (px) for every keyed column using visible rows.
 * Header text and cell padding are included so narrow columns shrink to their content
 * while long values expand instead of being truncated by equal-width distribution.
 */
export function computeAdaptiveColumnWidths<T extends Record<string, any>>(
  columns: DataTableColumns<T>,
  rows: readonly T[],
  options: AdaptiveColumnWidthOptions = {}
): Record<string, number> {
  const padding = options.cellPadding ?? 24
  const defaultMax = options.maxWidth ?? 360
  const floor = Math.max(TABLE_COLUMN_WIDTH_MIN, options.minWidth ?? 0)
  const widths: Record<string, number> = {}
  for (const column of columns) {
    const raw = column as Record<string, any>
    if (raw.type === 'selection' || raw.type === 'expand') continue
    const key = raw.key === undefined || raw.key === null ? '' : String(raw.key)
    if (!key) continue
    const title = columnTitleText(raw)
    let maxContent = 0
    for (const row of rows) {
      if (!row || typeof row !== 'object') continue
      const width = measureCellContent(row as Record<string, any>, raw, key)
      if (width > maxContent) maxContent = width
    }
    const headerWidth = adaptiveColumnWidth(title)
    const natural = Math.max(headerWidth, maxContent > 0 ? maxContent + padding : 0)
    const maxAllowed = Math.max(floor, Math.min(TABLE_COLUMN_WIDTH_MAX, options.columnMaxWidth?.[key] ?? defaultMax))
    widths[key] = Math.max(floor, Math.min(Math.max(floor, natural), maxAllowed))
  }
  return widths
}

/** Sums resolved widths so Naive UI's horizontal scroll extent matches the real column total. */
export function sumTableColumnWidths<T extends Record<string, any>>(columns: DataTableColumns<T>): number {
  let total = 0
  for (const column of columns) {
    const raw = column as Record<string, any>
    if (typeof raw.width === 'number' && Number.isFinite(raw.width)) total += raw.width
    else if (typeof raw.minWidth === 'number' && Number.isFinite(raw.minWidth)) total += raw.minWidth
  }
  return Math.ceil(total)
}

export function tableColumnDefinitions<T extends Record<string, any>>(columns: DataTableColumns<T>): TableColumnDefinition[] {
  const result: TableColumnDefinition[] = []
  for (const column of columns) {
    const key = (column as { key?: unknown }).key
    const title = columnTitleText(column)
    if (key === undefined || key === null || !title) continue
    result.push({ key: String(key), title })
  }
  return result
}

/**
 * Applies global column width/visibility settings.
 * Without a manual width, columns adapt to their header/content; fixed columns keep a
 * numeric baseline width because Naive UI uses it to calculate pinned offsets.
 * Passing measured content widths switches every adaptive column to an explicit numeric
 * width so fixed table layout no longer shares leftover space equally between columns.
 */
export function applyTableColumnSettings<T extends Record<string, any>>(
  columns: DataTableColumns<T>,
  setting: TableColumnSetting,
  contentWidths?: Record<string, number>
): DataTableColumns<T> {
  const normalized = normalizeTableColumnSetting(setting)
  const hidden = new Set(normalized.hidden)
  const output: DataTableColumns<T> = []
  for (const column of columns) {
    const raw = column as Record<string, any>
    const key = raw.key === undefined || raw.key === null ? '' : String(raw.key)
    if (key && hidden.has(key)) continue
    if (raw.type === 'selection' || raw.type === 'expand') {
      output.push(column)
      continue
    }
    const manual = key ? normalized.widths[key] : undefined
    if (manual !== undefined) {
      const { minWidth: _minWidth, maxWidth: _maxWidth, ...rest } = raw
      output.push({ ...rest, width: manual } as DataTableColumns<T>[number])
      continue
    }
    const title = columnTitleText(column)
    const headerWidth = adaptiveColumnWidth(title)
    if (contentWidths !== undefined) {
      const measured = key ? contentWidths[key] : undefined
      const contentWidth = typeof measured === 'number' && Number.isFinite(measured) ? measured : headerWidth
      const { minWidth: _minWidth, maxWidth: _maxWidth, ...rest } = raw
      if (raw.fixed) {
        const baseline = typeof raw.width === 'number' && Number.isFinite(raw.width) ? raw.width : headerWidth
        output.push({ ...rest, width: Math.max(baseline, headerWidth, contentWidth) } as DataTableColumns<T>[number])
      } else {
        const declaredMin = typeof raw.minWidth === 'number' && Number.isFinite(raw.minWidth) ? raw.minWidth : 0
        output.push({ ...rest, width: Math.max(declaredMin, headerWidth, contentWidth) } as DataTableColumns<T>[number])
      }
      continue
    }
    if (raw.fixed) {
      const baseline = typeof raw.width === 'number' && Number.isFinite(raw.width) ? raw.width : headerWidth
      output.push({ ...raw, width: Math.max(baseline, headerWidth) } as DataTableColumns<T>[number])
      continue
    }
    const { width: _width, maxWidth: _maxWidth, minWidth, ...rest } = raw
    const declaredMin = typeof minWidth === 'number' && Number.isFinite(minWidth) ? minWidth : 0
    output.push({ ...rest, minWidth: Math.max(declaredMin, headerWidth) } as DataTableColumns<T>[number])
  }
  return output
}

export function updateColumnVisibility(setting: TableColumnSetting, key: string, visible: boolean): TableColumnSetting {
  const next = normalizeTableColumnSetting(setting)
  const hidden = new Set(next.hidden)
  if (visible) hidden.delete(key)
  else hidden.add(key)
  next.hidden = Array.from(hidden)
  return next
}

export function updateColumnWidth(setting: TableColumnSetting, key: string, width: number | null | undefined): TableColumnSetting {
  const next = normalizeTableColumnSetting(setting)
  const normalized = width === null || width === undefined ? null : normalizeWidth(width)
  if (normalized === null) delete next.widths[key]
  else next.widths[key] = normalized
  return next
}

export function resetTableColumnSetting(): TableColumnSetting {
  return emptyTableColumnSetting()
}
