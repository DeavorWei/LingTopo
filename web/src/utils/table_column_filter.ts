export const EMPTY_FILTER_VALUE = '__EMPTY__'
export const EMPTY_FILTER_LABEL = '(空白)'

export type SortDirection = 'asc' | 'desc'

export interface TableSortState {
  key: string
  order: SortDirection
}

export type ColumnFilterMap = Record<string, string[]>

export type ColumnSortKind = 'text' | 'number' | 'ip' | 'rate' | 'custom'

export interface ColumnValueOption {
  value: string
  label: string
  count: number
}

export interface ActiveColumnFilterChip {
  key: string
  label: string
  values: string[]
  displayValues: string[]
}

export interface ColumnFilterSpec<T> {
  key: string
  label: string
  emptyLabel?: string
  sortKind?: ColumnSortKind
  filterable?: boolean
  sortable?: boolean
  getFilterValues: (row: T) => Array<string | number | null | undefined>
  formatValue?: (value: string) => string
  getSortValue?: (row: T) => string | number | null | undefined
  isEmptySortRow?: (row: T) => boolean
  compare?: (a: T, b: T) => number
  compareOptionValues?: (a: string, b: string) => number
}

const zhNaturalCollator = new Intl.Collator('zh-CN', {
  numeric: true,
  sensitivity: 'base'
})

export function naturalCompare(a: string, b: string): number {
  const cmp = zhNaturalCollator.compare(a, b)
  if (cmp !== 0) return cmp
  if (a < b) return -1
  if (a > b) return 1
  return 0
}

export function parseIPv4ToUint32(raw: string): number | null {
  const trimmed = raw.trim()
  if (!trimmed) return null
  const slashIdx = trimmed.indexOf('/')
  const host = slashIdx >= 0 ? trimmed.slice(0, slashIdx) : trimmed
  if (slashIdx >= 0) {
    const mask = trimmed.slice(slashIdx + 1)
    if (!/^\d{1,2}$/.test(mask)) return null
    const maskNum = Number(mask)
    if (maskNum < 0 || maskNum > 32) return null
  }
  const parts = host.split('.')
  if (parts.length !== 4) return null
  let acc = 0
  for (const part of parts) {
    if (!/^\d{1,3}$/.test(part)) return null
    const octet = Number(part)
    if (!Number.isInteger(octet) || octet < 0 || octet > 255) return null
    acc = acc * 256 + octet
  }
  return acc
}

export function parsePortRateMbps(raw: string): number | null {
  const match = raw.trim().match(/^(\d+(?:\.\d+)?)\s*(k|m|g|t)(?:b(?:ps)?|e)?\b/i)
  if (!match) return null
  const amount = Number(match[1])
  if (!Number.isFinite(amount)) return null
  const unit = match[2].toLowerCase()
  if (unit === 'k') return amount * 0.001
  if (unit === 'm') return amount
  if (unit === 'g') return amount * 1000
  if (unit === 't') return amount * 1_000_000
  return null
}

export function normalizeRowFilterValues(rawValues: Array<string | number | null | undefined>): string[] {
  const seen = new Set<string>()
  const out: string[] = []
  for (const raw of rawValues) {
    if (raw === null || raw === undefined) continue
    const text = String(raw).trim()
    if (!text) continue
    if (seen.has(text)) continue
    seen.add(text)
    out.push(text)
  }
  if (out.length === 0) return [EMPTY_FILTER_VALUE]
  return out
}

export function formatFilterOptionValue<T>(
  spec: Pick<ColumnFilterSpec<T>, 'emptyLabel' | 'formatValue'> | undefined,
  value: string
): string {
  if (value === EMPTY_FILTER_VALUE) return spec?.emptyLabel || EMPTY_FILTER_LABEL
  return spec?.formatValue ? spec.formatValue(value) : value
}

export function sortDirectionLabels(sortKind: ColumnSortKind = 'text'): { asc: string; desc: string } {
  switch (sortKind) {
    case 'number':
      return { asc: '升序排列 (从小到大)', desc: '降序排列 (从大到小)' }
    case 'ip':
      return { asc: '升序排列 (IP 从小到大)', desc: '降序排列 (IP 从大到小)' }
    case 'rate':
      return { asc: '升序排列 (速率从低到高)', desc: '降序排列 (速率从高到低)' }
    case 'custom':
      return { asc: '升序排列', desc: '降序排列' }
    default:
      return { asc: '升序排列 (A → Z)', desc: '降序排列 (Z → A)' }
  }
}

export function hasActiveColumnFilters(filters: ColumnFilterMap): boolean {
  for (const values of Object.values(filters)) {
    if (Array.isArray(values) && values.length > 0) return true
  }
  return false
}

export function serializeColumnFilters(filters: ColumnFilterMap): Record<string, string[]> | undefined {
  const clean: Record<string, string[]> = {}
  let count = 0
  for (const [key, rawValues] of Object.entries(filters)) {
    if (!key || !Array.isArray(rawValues) || rawValues.length === 0) continue
    const dedup = Array.from(new Set(rawValues.filter((v) => typeof v === 'string' && v.length > 0)))
    if (dedup.length === 0) continue
    clean[key] = dedup
    count++
  }
  return count > 0 ? clean : undefined
}

export function applyColumnFilters<T>(
  rows: readonly T[],
  specs: Record<string, ColumnFilterSpec<T>>,
  filters: ColumnFilterMap,
  excludeColumnKey?: string
): T[] {
  const active: Array<{ spec: ColumnFilterSpec<T>; allowed: Set<string> }> = []
  for (const [key, values] of Object.entries(filters)) {
    if (key === excludeColumnKey) continue
    if (!Array.isArray(values) || values.length === 0) continue
    const spec = specs[key]
    if (!spec || spec.filterable === false) continue
    active.push({ spec, allowed: new Set(values) })
  }
  if (active.length === 0) return rows as T[]

  const result: T[] = []
  for (const row of rows) {
    let matchedAll = true
    for (const { spec, allowed } of active) {
      const rowValues = normalizeRowFilterValues(spec.getFilterValues(row))
      let matchedAny = false
      for (const value of rowValues) {
        if (allowed.has(value)) {
          matchedAny = true
          break
        }
      }
      if (!matchedAny) {
        matchedAll = false
        break
      }
    }
    if (matchedAll) result.push(row)
  }
  return result
}

function compareOptionStrings<T>(spec: ColumnFilterSpec<T>, a: string, b: string): number {
  if (spec.compareOptionValues) return spec.compareOptionValues(a, b)
  const kind = spec.sortKind || 'text'
  if (kind === 'number') {
    const na = Number(a)
    const nb = Number(b)
    if (Number.isFinite(na) && Number.isFinite(nb)) {
      if (na !== nb) return na - nb
    }
  } else if (kind === 'ip') {
    const ia = parseIPv4ToUint32(a)
    const ib = parseIPv4ToUint32(b)
    if (ia !== null && ib !== null && ia !== ib) return ia - ib
    if (ia !== null && ib === null) return -1
    if (ia === null && ib !== null) return 1
  } else if (kind === 'rate') {
    const ra = parsePortRateMbps(a)
    const rb = parsePortRateMbps(b)
    if (ra !== null && rb !== null && ra !== rb) return ra - rb
    if (ra !== null && rb === null) return -1
    if (ra === null && rb !== null) return 1
  }
  return naturalCompare(formatFilterOptionValue(spec, a), formatFilterOptionValue(spec, b))
}

export function buildColumnFilterOptions<T>(
  rows: readonly T[],
  specs: Record<string, ColumnFilterSpec<T>>,
  filters: ColumnFilterMap,
  columnKey: string
): ColumnValueOption[] {
  const spec = specs[columnKey]
  if (!spec || spec.filterable === false) return []

  const scopedRows = applyColumnFilters(rows, specs, filters, columnKey)
  const counts = new Map<string, number>()
  for (const row of scopedRows) {
    const values = normalizeRowFilterValues(spec.getFilterValues(row))
    for (const value of values) {
      counts.set(value, (counts.get(value) || 0) + 1)
    }
  }

  // Keep selected values that have count=0 under current upstream filters so users can still uncheck them.
  const selected = filters[columnKey] || []
  for (const value of selected) {
    if (!counts.has(value)) counts.set(value, 0)
  }

  const options: ColumnValueOption[] = []
  for (const [value, count] of counts.entries()) {
    options.push({
      value,
      label: formatFilterOptionValue(spec, value),
      count
    })
  }

  options.sort((a, b) => {
    const aOrphan = a.count === 0
    const bOrphan = b.count === 0
    if (aOrphan !== bOrphan) return aOrphan ? -1 : 1
    const aEmpty = a.value === EMPTY_FILTER_VALUE
    const bEmpty = b.value === EMPTY_FILTER_VALUE
    if (aEmpty !== bEmpty) return aEmpty ? 1 : -1
    return compareOptionStrings(spec, a.value, b.value)
  })

  return options
}

function isEmptySortValue(value: string | number | null | undefined): boolean {
  if (value === null || value === undefined) return true
  if (typeof value === 'number') return !Number.isFinite(value)
  const trimmed = value.trim()
  return trimmed === '' || trimmed === EMPTY_FILTER_VALUE
}

function defaultSortValue<T>(row: T, spec: ColumnFilterSpec<T>): string | number | null {
  if (spec.getSortValue) {
    const val = spec.getSortValue(row)
    return val === undefined ? null : val
  }
  const values = normalizeRowFilterValues(spec.getFilterValues(row))
  if (values.length === 0 || values[0] === EMPTY_FILTER_VALUE) return null
  return spec.formatValue ? spec.formatValue(values[0]) : values[0]
}

export function sortRowsByColumn<T>(
  rows: readonly T[],
  specs: Record<string, ColumnFilterSpec<T>>,
  sortState: TableSortState | null
): T[] {
  if (!sortState) return rows as T[]
  const spec = specs[sortState.key]
  if (!spec || spec.sortable === false) return rows as T[]

  const direction = sortState.order === 'desc' ? -1 : 1
  const kind = spec.sortKind || 'text'

  const decorated = rows.map((row, index) => {
    const value = defaultSortValue(row, spec)
    const empty = spec.isEmptySortRow ? spec.isEmptySortRow(row) : isEmptySortValue(value)
    return { row, index, value, empty }
  })

  decorated.sort((a, b) => {
    // Empty values always stay at the bottom regardless of asc/desc.
    if (a.empty && b.empty) return a.index - b.index
    if (a.empty) return 1
    if (b.empty) return -1

    let cmp = 0
    if (kind === 'custom' && spec.compare) {
      cmp = spec.compare(a.row, b.row)
    } else if (kind === 'number') {
      const na = typeof a.value === 'number' ? a.value : Number(a.value)
      const nb = typeof b.value === 'number' ? b.value : Number(b.value)
      if (Number.isFinite(na) && Number.isFinite(nb)) cmp = na - nb
      else cmp = naturalCompare(String(a.value), String(b.value))
    } else if (kind === 'ip') {
      const sa = String(a.value)
      const sb = String(b.value)
      const ia = parseIPv4ToUint32(sa)
      const ib = parseIPv4ToUint32(sb)
      if (ia !== null && ib !== null) cmp = ia - ib
      else if (ia !== null) cmp = -1
      else if (ib !== null) cmp = 1
      else cmp = naturalCompare(sa, sb)
    } else if (kind === 'rate') {
      const sa = String(a.value)
      const sb = String(b.value)
      const ra = parsePortRateMbps(sa)
      const rb = parsePortRateMbps(sb)
      if (ra !== null && rb !== null) cmp = ra - rb
      else if (ra !== null) cmp = -1
      else if (rb !== null) cmp = 1
      else cmp = naturalCompare(sa, sb)
    } else {
      cmp = naturalCompare(String(a.value), String(b.value))
    }

    if (cmp !== 0) return cmp * direction
    return a.index - b.index
  })

  return decorated.map((item) => item.row)
}

export function buildActiveFilterChips<T>(
  specs: Record<string, Pick<ColumnFilterSpec<T>, 'label' | 'emptyLabel' | 'formatValue'>>,
  filters: ColumnFilterMap
): ActiveColumnFilterChip[] {
  const chips: ActiveColumnFilterChip[] = []
  for (const [key, values] of Object.entries(filters)) {
    if (!Array.isArray(values) || values.length === 0) continue
    const spec = specs[key]
    chips.push({
      key,
      label: spec?.label || key,
      values: [...values],
      displayValues: values.map((v) => formatFilterOptionValue(spec, v))
    })
  }
  return chips
}
