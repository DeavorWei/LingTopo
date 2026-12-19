<template>
  <n-modal
    :show="show"
    preset="card"
    :title="'列设置 · ' + tableLabel"
    style="width: min(580px, 94vw)"
    :mask-closable="false"
    data-testid="table-column-settings-modal"
    @update:show="onShowChange"
  >
    <div class="tc-hint">
      默认所有列宽自适应表头与内容；可手动填写列宽（px）或隐藏列。修改即时保存为全局配置，对所有项目生效。
    </div>
    <div class="tc-list">
      <div v-for="col in columns" :key="col.key" class="tc-row" :data-testid="'column-setting-' + col.key">
        <n-checkbox
          :checked="!hiddenSet.has(col.key)"
          :disabled="!hiddenSet.has(col.key) && visibleCount <= 1"
          :data-testid="'col-visible-' + col.key"
          @update:checked="(checked: boolean) => toggleVisible(col.key, checked)"
        >
          {{ col.title }}
        </n-checkbox>
        <div class="tc-width">
          <n-input-number
            :value="setting.widths[col.key] ?? null"
            :min="40"
            :max="1200"
            :step="10"
            :show-button="false"
            size="small"
            clearable
            placeholder="自适应"
            :disabled="hiddenSet.has(col.key)"
            :data-testid="'col-width-' + col.key"
            @update:value="(value: number | null) => changeWidth(col.key, value)"
          >
            <template #suffix>px</template>
          </n-input-number>
          <n-button
            v-if="setting.widths[col.key] !== undefined"
            size="tiny"
            quaternary
            :disabled="hiddenSet.has(col.key)"
            @click="changeWidth(col.key, null)"
          >
            自适应
          </n-button>
        </div>
      </div>
    </div>
    <template #footer>
      <div class="tc-footer">
        <n-button size="small" secondary @click="reset">恢复默认</n-button>
        <n-button size="small" type="primary" @click="emit('update:show', false)">完成</n-button>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { computed } from 'vue'
import { NButton, NCheckbox, NInputNumber, NModal } from 'naive-ui'
import {
  normalizeTableColumnSetting,
  resetTableColumnSetting,
  updateColumnVisibility,
  updateColumnWidth,
  type TableColumnDefinition,
  type TableColumnSetting
} from '@/utils/table_column_settings'

const props = defineProps<{
  show: boolean
  tableLabel: string
  columns: TableColumnDefinition[]
  setting: TableColumnSetting
}>()

const emit = defineEmits<{
  (e: 'update:show', value: boolean): void
  (e: 'update:setting', value: TableColumnSetting): void
}>()

const hiddenSet = computed(() => new Set(props.setting.hidden))
const visibleCount = computed(() => props.columns.filter((col) => !hiddenSet.value.has(col.key)).length)

function update(next: TableColumnSetting) {
  emit('update:setting', normalizeTableColumnSetting(next))
}

function toggleVisible(key: string, visible: boolean) {
  update(updateColumnVisibility(props.setting, key, visible))
}

function changeWidth(key: string, width: number | null) {
  update(updateColumnWidth(props.setting, key, width))
}

function reset() {
  update(resetTableColumnSetting())
}

function onShowChange(value: boolean) {
  emit('update:show', value)
}
</script>

<style scoped>
.tc-hint {
  margin-bottom: 12px;
  padding: 8px 10px;
  border-radius: 6px;
  background: #f8fafc;
  color: #64748b;
  font-size: 12px;
  line-height: 1.5;
}
.tc-list {
  display: flex;
  flex-direction: column;
  gap: 6px;
  max-height: min(58dvh, 520px);
  overflow-y: auto;
  padding-right: 4px;
}
.tc-row {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  min-height: 34px;
  padding: 3px 8px;
  border: 1px solid #e2e8f0;
  border-radius: 6px;
  background: #fff;
}
.tc-width {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
  width: 168px;
}
.tc-width :deep(.n-input-number) {
  width: 112px;
}
.tc-footer {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
</style>
