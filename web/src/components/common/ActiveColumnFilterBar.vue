<template>
  <div v-if="chips.length > 0 || sortLabel" class="acfb-bar" data-testid="active-column-filter-bar">
    <div class="acfb-items">
      <template v-if="chips.length > 0">
        <span class="acfb-prefix">
          <Filter :size="12" />
          列筛选：
        </span>
        <span
          v-for="chip in chips"
          :key="chip.key"
          class="acfb-chip"
          :title="`${chip.label}：${chip.displayValues.join('、')}`"
          :data-testid="'active-col-chip-' + chip.key"
        >
          <span class="acfb-chip-col">{{ chip.label }}:</span>
          <span class="acfb-chip-vals">{{ formatChipValues(chip.displayValues) }}</span>
          <button
            type="button"
            class="acfb-chip-close"
            :disabled="disabled"
            :aria-label="`清除 ${chip.label} 列筛选`"
            @click="emit('clearColumn', chip.key)"
          >
            <X :size="11" />
          </button>
        </span>
      </template>

      <span v-if="sortLabel" class="acfb-chip sort-chip" data-testid="active-col-sort-chip">
        <ArrowUp v-if="sortOrder === 'asc'" :size="11" />
        <ArrowDown v-else :size="11" />
        <span class="acfb-chip-col">{{ sortLabel }}</span>
        <span class="acfb-chip-vals">{{ sortOrder === 'asc' ? '升序' : '降序' }}</span>
        <button
          type="button"
          class="acfb-chip-close"
          :disabled="disabled"
          aria-label="清除列排序"
          @click="emit('clearSort')"
        >
          <X :size="11" />
        </button>
      </span>
    </div>

    <button
      v-if="chips.length > 0"
      type="button"
      class="acfb-clear-all"
      :disabled="disabled"
      data-testid="clear-all-col-filters"
      @click="emit('clearAll')"
    >
      清除全部列筛选
    </button>
  </div>
</template>

<script setup lang="ts">
import { ArrowDown, ArrowUp, Filter, X } from 'lucide-vue-next'
import type { ActiveColumnFilterChip, SortDirection } from '@/utils/table_column_filter'

defineProps<{
  chips: ActiveColumnFilterChip[]
  sortLabel?: string
  sortOrder?: SortDirection | null
  disabled?: boolean
}>()

const emit = defineEmits<{
  (e: 'clearColumn', key: string): void
  (e: 'clearSort'): void
  (e: 'clearAll'): void
}>()

function formatChipValues(values: string[]): string {
  if (values.length <= 2) return values.join('、')
  return `${values.slice(0, 2).join('、')} 等 ${values.length} 项`
}
</script>

<style scoped>
.acfb-bar {
  min-height: 28px;
  padding: 3px 12px;
  background: #f8fafc;
  border-bottom: 1px solid #e2e8f0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 11.5px;
}

.acfb-items {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 6px;
  min-width: 0;
  flex: 1;
}

.acfb-prefix {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  color: #475569;
  font-weight: 600;
  flex-shrink: 0;
}

.acfb-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 21px;
  padding: 0 6px;
  border-radius: 999px;
  background: #eff6ff;
  border: 1px solid #bfdbfe;
  color: #1e40af;
  max-width: 260px;
}

.acfb-chip.sort-chip {
  background: #f1f5f9;
  border-color: #cbd5e1;
  color: #334155;
}

.acfb-chip-col {
  font-weight: 600;
  flex-shrink: 0;
}

.acfb-chip-vals {
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.acfb-chip-close {
  width: 15px;
  height: 15px;
  padding: 0;
  border: none;
  border-radius: 50%;
  background: transparent;
  color: inherit;
  display: inline-flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  opacity: 0.72;
  flex-shrink: 0;
}

.acfb-chip-close:hover:not(:disabled) {
  opacity: 1;
  background: rgba(30, 64, 175, 0.12);
}

.acfb-chip-close:disabled {
  cursor: not-allowed;
  opacity: 0.4;
}

.acfb-clear-all {
  border: none;
  background: transparent;
  padding: 0 4px;
  color: #2563eb;
  font-size: 11.5px;
  cursor: pointer;
  flex-shrink: 0;
}

.acfb-clear-all:hover:not(:disabled) {
  text-decoration: underline;
}

.acfb-clear-all:disabled {
  color: #94a3b8;
  cursor: not-allowed;
}
</style>
