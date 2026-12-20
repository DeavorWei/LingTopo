<template>
  <div
    class="tch-root"
    :class="{
      'is-filtered': isFiltered,
      'is-sorted': !!sortOrder,
      'is-disabled': disabled,
      'align-center': align === 'center',
      'align-right': align === 'right'
    }"
    :data-testid="'col-header-' + columnKey"
  >
    <button
      v-if="sortable"
      type="button"
      class="tch-title-btn"
      :disabled="disabled"
      :title="sortTitleTooltip"
      :data-testid="'col-sort-trigger-' + columnKey"
      @click.stop="onToggleSort"
    >
      <span class="tch-title-text">{{ title }}</span>
      <span class="tch-sort-indicator" :class="{ active: !!sortOrder }" aria-hidden="true">
        <ArrowUp v-if="sortOrder === 'asc'" :size="12" />
        <ArrowDown v-else-if="sortOrder === 'desc'" :size="12" />
        <ArrowUpDown v-else :size="11" class="tch-sort-idle" />
      </span>
    </button>
    <span v-else class="tch-title-static">{{ title }}</span>

    <n-popover
      v-if="filterable || sortable"
      v-model:show="popoverOpen"
      trigger="click"
      placement="bottom-start"
      :disabled="disabled"
      :show-arrow="false"
      :style="{ padding: '10px' }"
    >
      <template #trigger>
        <n-tooltip trigger="hover" :disabled="popoverOpen || (!isFiltered && !disabled)">
          <template #trigger>
            <button
              type="button"
              class="tch-filter-btn"
              :class="{ active: isFiltered, open: popoverOpen }"
              :disabled="disabled"
              :aria-label="`筛选或排序 ${title}`"
              :aria-expanded="popoverOpen"
              :data-testid="'col-filter-trigger-' + columnKey"
              @click.stop
            >
              <Filter v-if="isFiltered" :size="11" class="tch-filter-filled" />
              <ChevronDown v-else :size="12" />
            </button>
          </template>
          {{ filterButtonTooltip }}
        </n-tooltip>
      </template>

      <TableColumnFilterPopover
        v-if="popoverOpen"
        :column-key="columnKey"
        :title="title"
        :sort-kind="sortKind"
        :sortable="sortable"
        :filterable="filterable"
        :sort-order="sortOrder"
        :selected-values="selectedValues"
        :options="resolvedOptions"
        :load-options="loadOptions"
        @apply-filter="onApplyFilter"
        @clear-filter="onClearFilter"
        @sort="onSetSort"
        @close="popoverOpen = false"
      />
    </n-popover>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { NPopover, NTooltip } from 'naive-ui'
import { ArrowDown, ArrowUp, ArrowUpDown, ChevronDown, Filter } from 'lucide-vue-next'
import TableColumnFilterPopover, { type RemoteColumnOptionsResult } from './TableColumnFilterPopover.vue'
import type { ColumnSortKind, ColumnValueOption, SortDirection } from '@/utils/table_column_filter'

const props = withDefaults(
  defineProps<{
    columnKey: string
    title: string
    align?: 'left' | 'center' | 'right'
    sortKind?: ColumnSortKind
    sortable?: boolean
    filterable?: boolean
    sortOrder?: SortDirection | null
    selectedValues: string[]
    selectedSummary?: string
    getOptions?: () => ColumnValueOption[]
    loadOptions?: (search: string, signal: AbortSignal) => Promise<RemoteColumnOptionsResult>
    disabled?: boolean
  }>(),
  {
    align: 'left',
    sortKind: 'text',
    sortable: true,
    filterable: true,
    sortOrder: null,
    selectedSummary: '',
    disabled: false
  }
)

const emit = defineEmits<{
  (e: 'applyFilter', values: string[]): void
  (e: 'clearFilter'): void
  (e: 'toggleSort'): void
  (e: 'setSort', order: SortDirection | null): void
}>()

const popoverOpen = ref(false)
const isFiltered = computed(() => props.selectedValues.length > 0)

// Lazily compute options only when the popover is actually open.
const resolvedOptions = computed<ColumnValueOption[] | undefined>(() => {
  if (!popoverOpen.value || !props.getOptions) return undefined
  return props.getOptions()
})

watch(
  () => props.disabled,
  (isDisabled) => {
    if (isDisabled) popoverOpen.value = false
  }
)

const sortTitleTooltip = computed(() => {
  if (props.disabled) return '当前筛选尚未就绪'
  if (props.sortOrder === 'asc') return `${props.title}：当前升序，点击切换降序`
  if (props.sortOrder === 'desc') return `${props.title}：当前降序，点击取消排序`
  return `${props.title}：点击快速升序排列`
})

const filterButtonTooltip = computed(() => {
  if (props.disabled) return '请等待关键词筛选就绪或修正正则'
  if (props.selectedSummary) return props.selectedSummary
  if (isFiltered.value) return `已筛选 ${props.selectedValues.length} 项`
  return `筛选 ${props.title}`
})

function onToggleSort() {
  if (props.disabled || !props.sortable) return
  emit('toggleSort')
}

function onApplyFilter(values: string[]) {
  emit('applyFilter', values)
}

function onClearFilter() {
  emit('clearFilter')
}

function onSetSort(order: SortDirection | null) {
  emit('setSort', order)
}
</script>

<style scoped>
.tch-root {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  max-width: 100%;
  width: 100%;
  min-width: 0;
  justify-content: flex-start;
}

.tch-root.align-center {
  justify-content: center;
}

.tch-root.align-right {
  justify-content: flex-end;
}

.tch-title-btn {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  min-width: 0;
  border: none;
  background: transparent;
  padding: 0;
  margin: 0;
  font: inherit;
  font-weight: inherit;
  color: inherit;
  cursor: pointer;
  line-height: 1.25;
}

.tch-title-btn:hover:not(:disabled) .tch-title-text {
  color: #1d4ed8;
}

.tch-title-btn:disabled {
  cursor: not-allowed;
  opacity: 0.65;
}

.tch-title-text,
.tch-title-static {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.tch-sort-indicator {
  display: inline-flex;
  align-items: center;
  flex-shrink: 0;
  color: #94a3b8;
  transition: color 0.12s, opacity 0.12s;
}

.tch-sort-idle {
  opacity: 0.38;
}

.tch-title-btn:hover:not(:disabled) .tch-sort-idle {
  opacity: 0.9;
  color: #64748b;
}

.tch-sort-indicator.active {
  color: #2563eb;
}

.tch-filter-btn {
  width: 18px;
  height: 18px;
  padding: 0;
  border: 1px solid transparent;
  border-radius: 4px;
  background: transparent;
  color: #64748b;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
  cursor: pointer;
  transition: background-color 0.12s, border-color 0.12s, color 0.12s;
}

.tch-filter-btn:hover:not(:disabled),
.tch-filter-btn.open {
  background: #e2e8f0;
  color: #0f172a;
}

.tch-filter-btn.active {
  background: #dbeafe;
  border-color: #93c5fd;
  color: #1d4ed8;
}

.tch-filter-btn.active:hover:not(:disabled) {
  background: #bfdbfe;
}

.tch-filter-btn:disabled {
  cursor: not-allowed;
  opacity: 0.45;
}

.tch-filter-filled {
  fill: currentColor;
}
</style>
