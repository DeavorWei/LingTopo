import { ref, computed, h, type Ref, type ComputedRef } from 'vue'
import type { DataTableColumns } from 'naive-ui'
import TableColumnHeader from '@/components/common/TableColumnHeader.vue'
import { adaptiveColumnWidth, type TableColumnSetting } from '@/utils/table_column_settings'
import {
  applyColumnFilters,
  buildActiveFilterChips,
  buildColumnFilterOptions,
  formatFilterOptionValue,
  hasActiveColumnFilters as checkHasActiveColumnFilters,
  serializeColumnFilters,
  sortRowsByColumn,
  type ActiveColumnFilterChip,
  type ColumnFilterMap,
  type ColumnFilterSpec,
  type ColumnValueOption,
  type SortDirection,
  type TableSortState
} from '@/utils/table_column_filter'

export interface UseTableHeaderFilterOptions {
  onFilterChange?: () => void
  onSortChange?: () => void
}

export const HEADER_TOOL_EXTRA_WIDTH = 28

export function enhanceColumnWithHeader<T>(
  column: DataTableColumns<T>[number],
  manualWidth: number | undefined,
  headerProps: Record<string, any>
): DataTableColumns<T>[number] {
  const raw = column as Record<string, any>
  const titleText = typeof raw.title === 'string' ? raw.title : headerProps.title || ''
  const next: Record<string, any> = {
    ...raw,
    sorter: false,
    title: () => h(TableColumnHeader as any, { ...headerProps, title: titleText, align: raw.align || 'left' })
  }
  if (manualWidth === undefined) {
    const needed = adaptiveColumnWidth(titleText, HEADER_TOOL_EXTRA_WIDTH)
    if (raw.fixed) {
      const cur = typeof raw.width === 'number' && Number.isFinite(raw.width) ? raw.width : needed
      next.width = Math.max(cur, needed)
    } else {
      const curMin = typeof raw.minWidth === 'number' && Number.isFinite(raw.minWidth) ? raw.minWidth : 0
      next.minWidth = Math.max(curMin, needed)
      if (typeof raw.width === 'number' && Number.isFinite(raw.width)) {
        next.width = Math.max(raw.width, needed)
      }
    }
  }
  return next as DataTableColumns<T>[number]
}

export function useTableHeaderFilter<T extends Record<string, any>>(
  baseRows: Ref<readonly T[]> | ComputedRef<readonly T[]>,
  specs: Record<string, ColumnFilterSpec<T>>,
  options: UseTableHeaderFilterOptions = {}
) {
  const columnFilters = ref<ColumnFilterMap>({})
  const sortState = ref<TableSortState | null>(null)

  const filteredRows = computed<T[]>(() =>
    applyColumnFilters(baseRows.value, specs, columnFilters.value)
  )

  const sortedRows = computed<T[]>(() =>
    sortRowsByColumn(filteredRows.value, specs, sortState.value)
  )

  const hasColumnFilters = computed(() => checkHasActiveColumnFilters(columnFilters.value))
  const hasSort = computed(() => sortState.value !== null)
  const activeFilterChips = computed<ActiveColumnFilterChip[]>(() =>
    buildActiveFilterChips(specs, columnFilters.value)
  )
  const activeSortLabel = computed(() => {
    if (!sortState.value) return ''
    return specs[sortState.value.key]?.label || sortState.value.key
  })
  const serializedColumnFilters = computed(() => serializeColumnFilters(columnFilters.value))

  function getColumnOptions(columnKey: string): ColumnValueOption[] {
    return buildColumnFilterOptions(baseRows.value, specs, columnFilters.value, columnKey)
  }

  function applyColumnFilter(columnKey: string, values: string[]) {
    const next = { ...columnFilters.value }
    if (!values || values.length === 0) {
      delete next[columnKey]
    } else {
      next[columnKey] = Array.from(new Set(values))
    }
    columnFilters.value = next
    options.onFilterChange?.()
  }

  function clearColumnFilter(columnKey: string) {
    if (!(columnKey in columnFilters.value)) return
    const next = { ...columnFilters.value }
    delete next[columnKey]
    columnFilters.value = next
    options.onFilterChange?.()
  }

  function clearAllColumnFilters() {
    if (!hasColumnFilters.value) return
    columnFilters.value = {}
    options.onFilterChange?.()
  }

  function setSort(columnKey: string, order: SortDirection | null) {
    if (!order) {
      if (sortState.value !== null) {
        sortState.value = null
        options.onSortChange?.()
      }
      return
    }
    sortState.value = { key: columnKey, order }
    options.onSortChange?.()
  }

  function toggleSort(columnKey: string) {
    const cur = sortState.value
    if (!cur || cur.key !== columnKey) {
      setSort(columnKey, 'asc')
    } else if (cur.order === 'asc') {
      setSort(columnKey, 'desc')
    } else {
      setSort(columnKey, null)
    }
  }

  function clearSort() {
    if (sortState.value !== null) {
      sortState.value = null
      options.onSortChange?.()
    }
  }

  function resetAll() {
    const changedFilter = hasColumnFilters.value
    const changedSort = sortState.value !== null
    columnFilters.value = {}
    sortState.value = null
    if (changedFilter) options.onFilterChange?.()
    else if (changedSort) options.onSortChange?.()
  }

  function selectedSummary(columnKey: string): string {
    const values = columnFilters.value[columnKey]
    if (!values || values.length === 0) return ''
    const spec = specs[columnKey]
    const labels = values.map((v) => formatFilterOptionValue(spec, v))
    const preview = labels.length <= 3 ? labels.join('、') : `${labels.slice(0, 3).join('、')} 等 ${labels.length} 项`
    return `已筛选 ${values.length} 项：${preview}`
  }

  function enhanceColumns(
    columns: DataTableColumns<T>,
    setting: TableColumnSetting,
    disabled = false
  ): DataTableColumns<T> {
    return columns.map((col) => {
      const raw = col as Record<string, any>
      const key = raw.key === undefined || raw.key === null ? '' : String(raw.key)
      const spec = key ? specs[key] : undefined
      if (!spec) return col
      const selected = columnFilters.value[key] || []
      const order = sortState.value?.key === key ? sortState.value.order : null
      return enhanceColumnWithHeader(col, setting.widths[key], {
        columnKey: key,
        title: typeof raw.title === 'string' ? raw.title : spec.label,
        sortKind: spec.sortKind || 'text',
        sortable: spec.sortable !== false,
        filterable: spec.filterable !== false,
        sortOrder: order,
        selectedValues: selected,
        selectedSummary: selectedSummary(key),
        getOptions: () => getColumnOptions(key),
        disabled,
        onApplyFilter: (vals: string[]) => applyColumnFilter(key, vals),
        onClearFilter: () => clearColumnFilter(key),
        onToggleSort: () => toggleSort(key),
        onSetSort: (nextOrder: SortDirection | null) => setSort(key, nextOrder)
      })
    })
  }

  return {
    columnFilters,
    sortState,
    filteredRows,
    sortedRows,
    hasColumnFilters,
    hasSort,
    activeFilterChips,
    activeSortLabel,
    serializedColumnFilters,
    getColumnOptions,
    applyColumnFilter,
    clearColumnFilter,
    clearAllColumnFilters,
    setSort,
    toggleSort,
    clearSort,
    resetAll,
    enhanceColumns
  }
}
