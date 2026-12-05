<template>
  <n-modal
    :show="modelValue"
    preset="card"
    title="Excel 设备导入预检"
    style="width: min(980px, 94vw)"
    :mask-closable="false"
    @update:show="(v: boolean) => $emit('update:modelValue', v)"
  >
    <div v-if="preview" class="prev-wrap">
      <div class="prev-kpis">
        <n-tag type="info" size="small" :bordered="false">工作表：{{ preview.sheet_name }}</n-tag>
        <n-tag type="success" size="small" :bordered="false">新增：{{ preview.create_count }} 台</n-tag>
        <n-tag type="primary" size="small" :bordered="false">增量更新：{{ preview.update_count }} 台</n-tag>
        <n-tag :type="preview.error_count > 0 ? 'error' : 'default'" size="small" :bordered="false">
          报错跳过：{{ preview.error_count }} 行
        </n-tag>
        <n-tag v-if="preview.u_conflict_count > 0" type="warning" size="small" :bordered="false">
          预计 U 冲突：{{ preview.u_conflict_count }} 台
        </n-tag>
        <n-tag v-if="preview.chassis_pending > 0" type="warning" size="small" :bordered="false">
          待配板卡框式设备：{{ preview.chassis_pending }} 台
        </n-tag>
      </div>

      <n-data-table
        :columns="columns"
        :data="preview.rows"
        :row-key="(r: ExcelImportPreviewRow) => `${r.row_no}_${r.hostname}`"
        size="small"
        striped
        :bordered="true"
        :max-height="380"
        style="margin-top: 12px"
      />
    </div>

    <template #footer>
      <div class="modal-footer-end">
        <n-button @click="$emit('update:modelValue', false)">取消导入</n-button>
        <n-button
          type="primary"
          :loading="committing"
          :disabled="!preview?.can_import"
          @click="$emit('confirm-import')"
        >
          确认执行导入 ({{ (preview?.create_count || 0) + (preview?.update_count || 0) }} 台)
        </n-button>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { h } from 'vue'
import { NModal, NTag, NDataTable, NButton, type DataTableColumns } from 'naive-ui'
import type { ExcelImportPreviewResponse, ExcelImportPreviewRow } from '@/types/models'
import DeviceTagBadges from './common/DeviceTagBadges.vue'

defineProps<{
  modelValue: boolean
  preview: ExcelImportPreviewResponse | null
  committing?: boolean
}>()

defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'confirm-import'): void
}>()

const columns: DataTableColumns<ExcelImportPreviewRow> = [
  { title: '行号', key: 'row_no', width: 65, align: 'center' },
  {
    title: '动作',
    key: 'action',
    width: 82,
    align: 'center',
    render: (r) => {
      if (r.action === 'error') return h(NTag, { type: 'error', size: 'small', bordered: false }, { default: () => '报错跳过' })
      if (r.action === 'update') return h(NTag, { type: 'info', size: 'small', bordered: false }, { default: () => '增量更新' })
      return h(NTag, { type: 'success', size: 'small', bordered: false }, { default: () => '新增' })
    }
  },
  { title: '设备名称', key: 'hostname', minWidth: 150, className: 'mono' },
  { title: '标签', key: 'tags', minWidth: 150, render: (row) => h(DeviceTagBadges, { tags: row.tags }) },
  { title: '设备型号', key: 'model', minWidth: 180, ellipsis: { tooltip: true } },
  { title: '位置 / U位', key: 'location', minWidth: 150, ellipsis: { tooltip: true } },
  { title: '状态', key: 'status', width: 78, align: 'center' },
  {
    title: '预检说明',
    key: 'message',
    minWidth: 200,
    render: (r) =>
      r.u_conflict
        ? h(NTag, { type: 'warning', size: 'small', bordered: false }, { default: () => r.message })
        : r.message
  }
]
</script>

<style scoped>
.prev-kpis {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}
</style>
