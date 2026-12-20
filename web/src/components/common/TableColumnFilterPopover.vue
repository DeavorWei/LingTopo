<template>
  <div
    class="tcf-panel"
    :data-testid="'column-filter-popover-' + columnKey"
    @keydown.esc.stop.prevent="emit('close')"
  >
    <!-- 1. Quick Sort Section -->
    <div v-if="sortable" class="tcf-sort-section">
      <button
        type="button"
        class="tcf-sort-btn"
        :class="{ active: sortOrder === 'asc' }"
        :data-testid="'col-sort-asc-' + columnKey"
        @click="handleSort('asc')"
      >
        <ArrowUpNarrowWide :size="14" class="tcf-sort-icon" />
        <span class="tcf-sort-label">{{ sortLabels.asc }}</span>
        <Check v-if="sortOrder === 'asc'" :size="13" class="tcf-sort-check" />
      </button>
      <button
        type="button"
        class="tcf-sort-btn"
        :class="{ active: sortOrder === 'desc' }"
        :data-testid="'col-sort-desc-' + columnKey"
        @click="handleSort('desc')"
      >
        <ArrowDownWideNarrow :size="14" class="tcf-sort-icon" />
        <span class="tcf-sort-label">{{ sortLabels.desc }}</span>
        <Check v-if="sortOrder === 'desc'" :size="13" class="tcf-sort-check" />
      </button>
    </div>

    <div v-if="sortable && filterable" class="tcf-divider" />

    <!-- 2. Value Filter Section -->
    <template v-if="filterable">
      <div class="tcf-search-wrap">
        <n-input
          ref="searchInputRef"
          v-model:value="searchQuery"
          size="tiny"
          clearable
          :placeholder="`搜索 ${title}...`"
          :data-testid="'col-filter-search-' + columnKey"
          @keydown.enter.stop.prevent="handleConfirm"
        >
          <template #prefix><Search :size="12" class="tcf-muted" /></template>
        </n-input>
      </div>

      <!-- Select-All / Invert Controls -->
      <div class="tcf-controls">
        <n-checkbox
          size="small"
          :checked="allVisibleChecked"
          :indeterminate="someVisibleChecked"
          :disabled="loading || visibleOptions.length === 0"
          :data-testid="'col-filter-select-all-' + columnKey"
          @update:checked="toggleAllVisible"
        >
          <span class="tcf-ctrl-label">
            {{ isSearching ? `全选搜索结果 (${visibleOptions.length})` : '(全选)' }}
          </span>
        </n-checkbox>
        <div class="tcf-ctrl-right">
          <span class="tcf-ctrl-stat tabular-nums">
            {{ activeSelectedCount }}/{{ visibleOptions.length }}
          </span>
          <button
            v-if="visibleOptions.length > 0 && !loading"
            type="button"
            class="tcf-link-btn"
            :data-testid="'col-filter-invert-' + columnKey"
            @click="invertVisible"
          >
            反选
          </button>
        </div>
      </div>

      <div v-if="isSearching && hasPriorSelection" class="tcf-append-row">
        <n-checkbox v-model:checked="appendToExisting" size="small">
          <span class="tcf-append-label">追加至当前已选条件</span>
        </n-checkbox>
      </div>

      <!-- Option List -->
      <div ref="listRef" class="tcf-list" @scroll="onListScroll">
        <div v-if="loading" class="tcf-state-tip">
          <n-spin size="small" />
          <span>正在加载候选项...</span>
        </div>
        <div v-else-if="loadError" class="tcf-state-tip error">
          <span>{{ loadError }}</span>
          <button type="button" class="tcf-link-btn" @click="triggerRemoteLoad">重试</button>
        </div>
        <div v-else-if="visibleOptions.length === 0" class="tcf-state-tip">
          {{ isSearching ? '无匹配候选值' : '当前筛选范围内无数据' }}
        </div>
        <template v-else>
          <label
            v-for="opt in renderedOptions"
            :key="opt.value"
            class="tcf-item"
            :class="{ empty: opt.value === EMPTY_FILTER_VALUE, orphan: opt.count === 0 }"
            :title="opt.label"
          >
            <n-checkbox
              size="small"
              :checked="isOptionChecked(opt.value)"
              @update:checked="(checked: boolean) => toggleOption(opt.value, checked)"
            />
            <span class="tcf-item-label">{{ opt.label }}</span>
            <span class="tcf-item-count tabular-nums">({{ opt.count }})</span>
          </label>
          <div v-if="renderedOptions.length < visibleOptions.length" class="tcf-more-tip">
            向下滚动加载更多（已显示 {{ renderedOptions.length }} / {{ visibleOptions.length }}）
          </div>
          <div v-if="remoteTruncated" class="tcf-trunc-tip">
            共 {{ remoteTotalDistinct }} 个唯一值，当前仅展示前 {{ remoteOptions.length }} 项，请输入关键词缩小范围
          </div>
        </template>
      </div>

      <div v-if="confirmDisabledReason" class="tcf-warn-tip">{{ confirmDisabledReason }}</div>

      <!-- 3. Footer Actions -->
      <div class="tcf-footer">
        <button
          type="button"
          class="tcf-clear-btn"
          :disabled="!hasAppliedFilter"
          :data-testid="'col-filter-clear-' + columnKey"
          @click="handleClear"
        >
          清除此列筛选
        </button>
        <div class="tcf-footer-actions">
          <n-button size="tiny" @click="emit('close')">取消</n-button>
          <n-button
            size="tiny"
            type="primary"
            :disabled="confirmDisabled"
            :data-testid="'col-filter-confirm-' + columnKey"
            @click="handleConfirm"
          >
            确定
          </n-button>
        </div>
      </div>
    </template>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onBeforeUnmount, nextTick } from 'vue'
import { NButton, NCheckbox, NInput, NSpin } from 'naive-ui'
import { ArrowDownWideNarrow, ArrowUpNarrowWide, Check, Search } from 'lucide-vue-next'
import {
  EMPTY_FILTER_VALUE,
  sortDirectionLabels,
  type ColumnSortKind,
  type ColumnValueOption,
  type SortDirection
} from '@/utils/table_column_filter'

export interface RemoteColumnOptionsResult {
  items: ColumnValueOption[]
  totalDistinct: number
  truncated: boolean
}

const props = withDefaults(
  defineProps<{
    columnKey: string
    title: string
    sortKind?: ColumnSortKind
    sortable?: boolean
    filterable?: boolean
    sortOrder?: SortDirection | null
    selectedValues: string[]
    options?: ColumnValueOption[]
    loadOptions?: (search: string, signal: AbortSignal) => Promise<RemoteColumnOptionsResult>
  }>(),
  {
    sortKind: 'text',
    sortable: true,
    filterable: true,
    sortOrder: null
  }
)

const emit = defineEmits<{
  (e: 'applyFilter', values: string[]): void
  (e: 'clearFilter'): void
  (e: 'sort', order: SortDirection | null): void
  (e: 'close'): void
}>()

const SLICE_STEP = 150
const searchInputRef = ref<any>(null)
const listRef = ref<HTMLElement | null>(null)
const searchQuery = ref('')
const visibleLimit = ref(SLICE_STEP)
const appendToExisting = ref(false)

// Remote state (used when props.loadOptions is supplied, e.g., server-side port matrix)
const loading = ref(false)
const loadError = ref('')
const remoteOptions = ref<ColumnValueOption[]>([])
const remoteTotalDistinct = ref(0)
const remoteTruncated = ref(false)
let remoteTimer: ReturnType<typeof setTimeout> | null = null
let remoteController: AbortController | null = null
let remoteRequestSeq = 0

// Draft selection state:
// When searchQuery is empty: `baseSelected` holds the full column selection (or null when "implicitly all selected" in remote mode).
// When searchQuery is non-empty: `searchSelected` tracks the selection within the current search matches (Excel behavior).
const baseSelected = ref<Set<string>>(new Set())
const baseImplicitAll = ref(false)
const searchSelected = ref<Set<string>>(new Set())

const isRemote = computed(() => typeof props.loadOptions === 'function')
const isSearching = computed(() => searchQuery.value.trim() !== '')
const hasAppliedFilter = computed(() => props.selectedValues.length > 0)
const hasPriorSelection = computed(() => hasAppliedFilter.value || (!baseImplicitAll.value && baseSelected.value.size > 0 && baseSelected.value.size < allSourceOptions.value.length))
const sortLabels = computed(() => sortDirectionLabels(props.sortKind))

const allSourceOptions = computed<ColumnValueOption[]>(() =>
  isRemote.value ? remoteOptions.value : props.options || []
)

const visibleOptions = computed<ColumnValueOption[]>(() => {
  const list = allSourceOptions.value
  if (isRemote.value) return list
  const kw = searchQuery.value.trim().toLowerCase()
  if (!kw) return list
  return list.filter((opt) => opt.label.toLowerCase().includes(kw))
})

const renderedOptions = computed(() => visibleOptions.value.slice(0, visibleLimit.value))

function initBaseSelection(source: ColumnValueOption[]) {
  if (props.selectedValues.length === 0) {
    baseImplicitAll.value = true
    baseSelected.value = new Set(source.map((o) => o.value))
  } else {
    baseImplicitAll.value = false
    baseSelected.value = new Set(props.selectedValues)
  }
}

function initSearchSelection(matches: ColumnValueOption[]) {
  searchSelected.value = new Set(matches.map((o) => o.value))
}

function isOptionChecked(value: string): boolean {
  if (isSearching.value) return searchSelected.value.has(value)
  if (baseImplicitAll.value) return true
  return baseSelected.value.has(value)
}

const activeSelectedCount = computed(() => {
  let count = 0
  for (const opt of visibleOptions.value) {
    if (isOptionChecked(opt.value)) count++
  }
  return count
})

const allVisibleChecked = computed(
  () => visibleOptions.value.length > 0 && activeSelectedCount.value === visibleOptions.value.length
)

const someVisibleChecked = computed(
  () => activeSelectedCount.value > 0 && activeSelectedCount.value < visibleOptions.value.length
)

function toggleOption(value: string, checked: boolean) {
  if (isSearching.value) {
    const next = new Set(searchSelected.value)
    if (checked) next.add(value)
    else next.delete(value)
    searchSelected.value = next
    return
  }
  const next = baseImplicitAll.value
    ? new Set(allSourceOptions.value.map((o) => o.value))
    : new Set(baseSelected.value)
  baseImplicitAll.value = false
  if (checked) next.add(value)
  else next.delete(value)
  baseSelected.value = next
}

function toggleAllVisible(checked: boolean) {
  if (isSearching.value) {
    searchSelected.value = checked ? new Set(visibleOptions.value.map((o) => o.value)) : new Set()
    return
  }
  if (checked) {
    baseImplicitAll.value = !remoteTruncated.value
    baseSelected.value = new Set(visibleOptions.value.map((o) => o.value))
  } else {
    baseImplicitAll.value = false
    baseSelected.value = new Set()
  }
}

function invertVisible() {
  if (isSearching.value) {
    const next = new Set<string>()
    for (const opt of visibleOptions.value) {
      if (!searchSelected.value.has(opt.value)) next.add(opt.value)
    }
    searchSelected.value = next
    return
  }
  const current = baseImplicitAll.value
    ? new Set(allSourceOptions.value.map((o) => o.value))
    : baseSelected.value
  const next = new Set<string>()
  for (const opt of visibleOptions.value) {
    if (!current.has(opt.value)) next.add(opt.value)
  }
  baseImplicitAll.value = false
  baseSelected.value = next
}

const confirmDisabled = computed(() => {
  if (loading.value || !!loadError.value) return true
  if (visibleOptions.value.length === 0) return true
  if (isSearching.value) {
    return searchSelected.value.size === 0 && !appendToExisting.value
  }
  return !baseImplicitAll.value && baseSelected.value.size === 0
})

const confirmDisabledReason = computed(() => {
  if (loading.value || loadError.value || visibleOptions.value.length === 0) return ''
  if (isSearching.value && searchSelected.value.size === 0 && !appendToExisting.value) {
    return '请至少勾选 1 个筛选值，或点击“清除此列筛选”'
  }
  if (!isSearching.value && !baseImplicitAll.value && baseSelected.value.size === 0) {
    return '请至少勾选 1 个筛选值，或点击“清除此列筛选”'
  }
  return ''
})

function handleSort(order: SortDirection) {
  emit('sort', props.sortOrder === order ? null : order)
  emit('close')
}

function handleClear() {
  emit('clearFilter')
  emit('close')
}

function handleConfirm() {
  if (confirmDisabled.value) return
  if (isSearching.value) {
    const next = appendToExisting.value
      ? new Set([...(hasAppliedFilter.value ? props.selectedValues : Array.from(baseSelected.value)), ...searchSelected.value])
      : new Set(searchSelected.value)
    emit('applyFilter', Array.from(next))
    emit('close')
    return
  }

  // When not searching and all available options remain selected (and not truncated), clear the filter instead of storing all values.
  if (
    baseImplicitAll.value ||
    (!remoteTruncated.value &&
      allSourceOptions.value.length > 0 &&
      allSourceOptions.value.every((opt) => baseSelected.value.has(opt.value)) &&
      baseSelected.value.size === allSourceOptions.value.length)
  ) {
    emit('applyFilter', [])
    emit('close')
    return
  }

  emit('applyFilter', Array.from(baseSelected.value))
  emit('close')
}

function onListScroll() {
  const el = listRef.value
  if (!el) return
  if (el.scrollTop + el.clientHeight >= el.scrollHeight - 40) {
    if (visibleLimit.value < visibleOptions.value.length) {
      visibleLimit.value += SLICE_STEP
    }
  }
}

async function triggerRemoteLoad() {
  if (!props.loadOptions) return
  if (remoteTimer) {
    clearTimeout(remoteTimer)
    remoteTimer = null
  }
  remoteController?.abort()
  const controller = new AbortController()
  remoteController = controller
  const seq = ++remoteRequestSeq
  loading.value = true
  loadError.value = ''
  const kw = searchQuery.value.trim()
  try {
    const res = await props.loadOptions(kw, controller.signal)
    if (seq !== remoteRequestSeq || controller.signal.aborted) return
    // Ensure orphan selected values stay visible when search is empty
    const merged = [...res.items]
    if (!kw && props.selectedValues.length > 0) {
      const existing = new Set(merged.map((m) => m.value))
      for (const val of props.selectedValues) {
        if (!existing.has(val)) {
          merged.unshift({
            value: val,
            label: val === EMPTY_FILTER_VALUE ? '(空白)' : val,
            count: 0
          })
        }
      }
    }
    remoteOptions.value = merged
    remoteTotalDistinct.value = res.totalDistinct
    remoteTruncated.value = res.truncated
    visibleLimit.value = SLICE_STEP
    if (kw) {
      initSearchSelection(merged)
    } else if (baseImplicitAll.value) {
      baseSelected.value = new Set(merged.map((o) => o.value))
    }
  } catch (err: any) {
    if (seq !== remoteRequestSeq || controller.signal.aborted) return
    loadError.value = err?.message || '加载列候选项失败'
  } finally {
    if (seq === remoteRequestSeq) loading.value = false
  }
}

watch(searchQuery, (nextVal) => {
  visibleLimit.value = SLICE_STEP
  if (listRef.value) listRef.value.scrollTop = 0
  if (isRemote.value) {
    if (remoteTimer) clearTimeout(remoteTimer)
    remoteTimer = setTimeout(() => {
      remoteTimer = null
      void triggerRemoteLoad()
    }, 180)
  } else if (nextVal.trim() !== '') {
    initSearchSelection(visibleOptions.value)
  }
})

onMounted(() => {
  if (isRemote.value) {
    initBaseSelection([])
    void triggerRemoteLoad()
  } else {
    initBaseSelection(props.options || [])
  }
  void nextTick(() => {
    searchInputRef.value?.focus?.()
  })
})

onBeforeUnmount(() => {
  if (remoteTimer) clearTimeout(remoteTimer)
  remoteController?.abort()
})
</script>

<style scoped>
.tcf-panel {
  width: 256px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 12px;
  color: #1e293b;
  user-select: none;
}

.tcf-sort-section {
  display: flex;
  flex-direction: column;
  gap: 2px;
}

.tcf-sort-btn {
  width: 100%;
  height: 28px;
  padding: 0 8px;
  border: none;
  border-radius: 5px;
  background: transparent;
  color: #334155;
  font-size: 12px;
  display: flex;
  align-items: center;
  gap: 7px;
  cursor: pointer;
  text-align: left;
  transition: background-color 0.12s, color 0.12s;
}

.tcf-sort-btn:hover {
  background: #f1f5f9;
  color: #0f172a;
}

.tcf-sort-btn.active {
  background: #eff6ff;
  color: #1d4ed8;
  font-weight: 600;
}

.tcf-sort-icon {
  flex-shrink: 0;
  color: inherit;
}

.tcf-sort-label {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tcf-sort-check {
  flex-shrink: 0;
  color: #2563eb;
}

.tcf-divider {
  height: 1px;
  background: #e2e8f0;
  margin: 1px 0;
}

.tcf-search-wrap {
  padding: 0;
}

.tcf-muted {
  color: #94a3b8;
}

.tcf-controls {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 6px;
  padding: 2px 2px 0;
}

.tcf-ctrl-label {
  font-size: 12px;
  font-weight: 600;
  color: #334155;
}

.tcf-ctrl-right {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}

.tcf-ctrl-stat {
  font-size: 11px;
  color: #64748b;
}

.tcf-link-btn {
  border: none;
  background: transparent;
  padding: 0;
  color: #2563eb;
  font-size: 11.5px;
  cursor: pointer;
}

.tcf-link-btn:hover {
  text-decoration: underline;
}

.tcf-append-row {
  padding: 2px 4px;
  background: #f8fafc;
  border-radius: 4px;
}

.tcf-append-label {
  font-size: 11.5px;
  color: #475569;
}

.tcf-list {
  max-height: 220px;
  min-height: 44px;
  overflow-y: auto;
  border: 1px solid #e2e8f0;
  border-radius: 6px;
  background: #ffffff;
  padding: 3px;
  display: flex;
  flex-direction: column;
  gap: 1px;
}

.tcf-item {
  display: flex;
  align-items: center;
  gap: 6px;
  padding: 3px 6px;
  border-radius: 4px;
  cursor: pointer;
  min-height: 24px;
  transition: background-color 0.1s;
}

.tcf-item:hover {
  background: #f1f5f9;
}

.tcf-item.empty .tcf-item-label {
  font-style: italic;
  color: #64748b;
}

.tcf-item.orphan .tcf-item-label,
.tcf-item.orphan .tcf-item-count {
  color: #b45309;
}

.tcf-item-label {
  flex: 1;
  min-width: 0;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
  font-size: 12px;
  color: #1e293b;
}

.tcf-item-count {
  flex-shrink: 0;
  font-size: 11px;
  color: #94a3b8;
}

.tcf-state-tip {
  padding: 16px 8px;
  text-align: center;
  color: #64748b;
  font-size: 12px;
  display: flex;
  align-items: center;
  justify-content: center;
  gap: 6px;
}

.tcf-state-tip.error {
  color: #dc2626;
  flex-direction: column;
}

.tcf-more-tip,
.tcf-trunc-tip {
  padding: 4px 6px;
  font-size: 11px;
  color: #64748b;
  text-align: center;
  border-top: 1px dashed #e2e8f0;
  margin-top: 2px;
}

.tcf-trunc-tip {
  color: #b45309;
  background: #fffbeb;
  border-radius: 4px;
  border-top: none;
}

.tcf-warn-tip {
  font-size: 11px;
  color: #b45309;
  padding: 0 2px;
}

.tcf-footer {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding-top: 4px;
  border-top: 1px solid #e2e8f0;
}

.tcf-clear-btn {
  border: none;
  background: transparent;
  padding: 2px 0;
  font-size: 11.5px;
  color: #2563eb;
  cursor: pointer;
}

.tcf-clear-btn:hover:not(:disabled) {
  text-decoration: underline;
}

.tcf-clear-btn:disabled {
  color: #94a3b8;
  cursor: not-allowed;
}

.tcf-footer-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}
</style>
