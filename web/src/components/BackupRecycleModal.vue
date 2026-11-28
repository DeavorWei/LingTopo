<template>
  <n-modal
    :show="modelValue"
    preset="card"
    title="工程备份与回收站"
    style="width: min(920px, 92vw)"
    @update:show="$emit('update:modelValue', $event)"
  >
    <div class="br-toolbar">
      <n-tabs v-model:value="activeTab" type="line" style="flex: 1">
        <n-tab name="recycle">回收站 ({{ recycleItems.length }})</n-tab>
        <n-tab name="backups">备份快照 ({{ backups.length }})</n-tab>
      </n-tabs>

      <div class="br-actions">
        <n-button
          v-if="activeTab === 'recycle' && recycleItems.length > 0"
          size="small"
          type="error"
          secondary
          @click="handleEmptyRecycle"
        >
          清空回收站
        </n-button>
        <n-button
          v-if="activeTab === 'backups'"
          size="small"
          type="primary"
          :loading="creatingBackup"
          @click="handleCreateBackup"
        >
          立即创建备份
        </n-button>
      </div>
    </div>

    <n-spin :show="loading">
      <div v-if="activeTab === 'recycle'">
        <div v-if="recycleItems.length === 0" class="empty-box">
          回收站为空。删除设备或连线时会自动暂存到此，误删后可一键恢复。
        </div>
        <n-data-table
          v-else
          :columns="recycleColumns"
          :data="recycleItems"
          :row-key="(r: RecycleBinItem) => r.id"
          size="small"
          striped
          :bordered="true"
          :max-height="420"
        />
      </div>

      <div v-else>
        <div v-if="backups.length === 0" class="empty-box">
          暂无备份记录。点击右上角「立即创建备份」，或系统在破坏性操作前及安全退出时会自动备份。
        </div>
        <n-data-table
          v-else
          :columns="backupColumns"
          :data="backups"
          :row-key="(r: BackupItem) => r.id"
          size="small"
          striped
          :bordered="true"
          :max-height="420"
        />
      </div>
    </n-spin>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, watch, h } from 'vue'
import { NModal, NTabs, NTab, NButton, NSpin, NDataTable, NTag, useMessage, useDialog, useNotification, type DataTableColumns } from 'naive-ui'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { BackupItem, RecycleBinItem } from '@/types/models'

const props = defineProps<{
  modelValue: boolean
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
}>()

const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()
const notification = useNotification()

const activeTab = ref<'recycle' | 'backups'>('recycle')
const loading = ref(false)
const creatingBackup = ref(false)
const recycleItems = ref<RecycleBinItem[]>([])
const backups = ref<BackupItem[]>([])

watch(
  () => props.modelValue,
  async (visible) => {
    if (visible && store.currentProject) {
      await loadAll()
    }
  }
)

async function loadAll() {
  if (!store.currentProject) return
  loading.value = true
  try {
    const [rb, bk] = await Promise.all([
      api.listRecycleBin(store.currentProject.id),
      api.listBackups(store.currentProject.id)
    ])
    recycleItems.value = rb || []
    backups.value = bk || []
  } catch (e: any) {
    message.error(e.message)
  } finally {
    loading.value = false
  }
}

function formatBytes(sz: number): string {
  if (sz < 1024) return `${sz} B`
  if (sz < 1024 * 1024) return `${(sz / 1024).toFixed(1)} KB`
  return `${(sz / 1024 / 1024).toFixed(2)} MB`
}

const recycleColumns: DataTableColumns<RecycleBinItem> = [
  {
    title: '类型',
    key: 'item_type',
    width: 80,
    align: 'center',
    render: (row) =>
      h(
        NTag,
        { size: 'small', bordered: false, type: row.item_type === 'device' ? 'info' : 'success' },
        { default: () => (row.item_type === 'device' ? '设备' : '连线') }
      )
  },
  { title: '名称 / 端点', key: 'title', minWidth: 180 },
  { title: '快照摘要', key: 'summary', minWidth: 220, ellipsis: { tooltip: true } },
  { title: '删除时间', key: 'deleted_at', width: 155, className: 'tabular-nums' },
  {
    title: '操作',
    key: 'actions',
    width: 130,
    align: 'center',
    render: (row) =>
      h('div', { style: 'display: flex; gap: 10px; justify-content: center;' }, [
        h(NButton, { text: true, type: 'primary', size: 'small', onClick: () => restoreRecycle(row) }, { default: () => '恢复' }),
        h(NButton, { text: true, type: 'error', size: 'small', onClick: () => purgeRecycle(row) }, { default: () => '彻底删除' })
      ])
  }
]

const backupColumns: DataTableColumns<BackupItem> = [
  { title: '备份文件名', key: 'filename', minWidth: 230, className: 'mono' },
  { title: '触发原因', key: 'reason', width: 140 },
  {
    title: '大小',
    key: 'size_bytes',
    width: 90,
    align: 'center',
    render: (row) => formatBytes(row.size_bytes)
  },
  { title: '创建时间', key: 'created_at', width: 155, className: 'tabular-nums' },
  {
    title: '操作',
    key: 'actions',
    width: 120,
    align: 'center',
    render: (row) =>
      h('div', { style: 'display: flex; gap: 10px; justify-content: center;' }, [
        h(NButton, { text: true, type: 'warning', size: 'small', onClick: () => restoreBackupItem(row) }, { default: () => '恢复' }),
        h(NButton, { text: true, type: 'error', size: 'small', onClick: () => deleteBackupItem(row) }, { default: () => '删除' })
      ])
  }
]

async function restoreRecycle(row: RecycleBinItem) {
  if (!store.currentProject) return
  try {
    const res = await api.restoreRecycleBinItem(store.currentProject.id, row.id)
    await Promise.all([loadAll(), store.reloadProjectAll()])
    message.success(res.message)
    if (res.skipped_links?.length) {
      notification.warning({
        title: '部分关联连线未能恢复',
        content: res.skipped_links.join('；'),
        duration: 8000
      })
    }
  } catch (e: any) {
    message.error(e.message)
  }
}

async function purgeRecycle(row: RecycleBinItem) {
  if (!store.currentProject) return
  try {
    await api.purgeRecycleBinItem(store.currentProject.id, row.id)
    await loadAll()
    message.success('已彻底清除')
  } catch (e: any) {
    message.error(e.message)
  }
}

function handleEmptyRecycle() {
  if (!store.currentProject) return
  dialog.warning({
    title: '清空回收站',
    content: '确认永久清空当前项目的全部回收站记录吗？此操作不可恢复。',
    positiveText: '确认清空',
    negativeText: '取消',
    onPositiveClick: async () => {
      await api.emptyRecycleBin(store.currentProject!.id)
      await loadAll()
      message.success('回收站已清空')
    }
  })
}

async function handleCreateBackup() {
  if (!store.currentProject) return
  creatingBackup.value = true
  try {
    await api.createBackup(store.currentProject.id, 'manual')
    await loadAll()
    message.success('备份快照创建成功')
  } catch (e: any) {
    message.error(e.message)
  } finally {
    creatingBackup.value = false
  }
}

function restoreBackupItem(row: BackupItem) {
  if (!store.currentProject) return
  dialog.warning({
    title: '从备份恢复工程',
    content: `确定将当前工程恢复至快照 [${row.filename}] 吗？系统在覆盖前会自动为当前状态留存一份保护备份。`,
    positiveText: '确认恢复',
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        await api.restoreBackup(store.currentProject!.id, row.id)
        await Promise.all([loadAll(), store.reloadProjectAll(), store.refreshCurrentProjectMeta()])
        message.success('工程已恢复至所选备份状态')
      } catch (e: any) {
        message.error(e.message)
      }
    }
  })
}

async function deleteBackupItem(row: BackupItem) {
  if (!store.currentProject) return
  try {
    await api.deleteBackup(store.currentProject.id, row.id)
    await loadAll()
    message.success('备份文件已删除')
  } catch (e: any) {
    message.error(e.message)
  }
}
</script>

<style scoped>
.br-toolbar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 12px;
  border-bottom: 1px solid #e2e8f0;
  margin-bottom: 14px;
}

.br-toolbar :deep(.n-tabs-nav) {
  border-bottom: none;
}

.br-actions {
  padding-bottom: 6px;
}

.empty-box {
  padding: 40px 16px;
  text-align: center;
  color: #64748b;
  background: #f8fafc;
  border: 1px dashed #cbd5e1;
  border-radius: 10px;
  font-size: 13px;
}
</style>
