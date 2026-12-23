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
        <n-tab name="backups">版本与备份快照 ({{ backups.length }})</n-tab>
        <n-tab name="diff">版本变更对比</n-tab>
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
        <div v-if="activeTab === 'backups'" style="display: flex; gap: 6px; align-items: center">
          <n-input
            v-model:value="snapshotLabel"
            size="small"
            placeholder="版本标签如 v1.0 (选填)"
            style="width: 170px"
          />
          <n-button
            size="small"
            type="primary"
            :loading="creatingBackup"
            @click="handleCreateBackup"
          >
            保存快照
          </n-button>
        </div>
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
          :data="recycleTreeRows"
          :row-key="(r: RecycleDisplayRow) => r.rowKey"
          :children-key="'children'"
          size="small"
          striped
          :bordered="true"
          :max-height="420"
        />
      </div>

      <div v-else-if="activeTab === 'backups'">
        <div v-if="backups.length === 0" class="empty-box">
          暂无备份记录。点击右上角「保存快照」，或系统在破坏性操作前及安全退出时会自动备份。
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

      <div v-else>
        <div class="diff-controls">
          <span class="diff-lbl">基准版本 (Base):</span>
          <n-select v-model:value="diffBaseId" :options="snapshotOptions" size="small" style="width: 240px" />
          <span class="diff-lbl">目标版本 (Target):</span>
          <n-select v-model:value="diffTargetId" :options="snapshotOptions" size="small" style="width: 240px" />
          <n-button size="small" type="primary" :loading="comparing" @click="runSnapshotDiff">开始对比</n-button>
          <n-button size="small" type="success" secondary :disabled="!diffReport" @click="exportDiffXlsx">
            导出变更说明表 (.xlsx)
          </n-button>
        </div>

        <div v-if="!diffReport" class="empty-box">
          请选择两个快照（或选择某个历史快照与「当前实时工程」）后点击【开始对比】。
        </div>
        <div v-else class="diff-result-wrap">
          <div class="diff-summary-bar">
            <n-tag type="success" size="small">设备新增 +{{ diffReport.added_devices }}</n-tag>
            <n-tag type="error" size="small">设备移除 -{{ diffReport.removed_devices }}</n-tag>
            <n-tag type="warning" size="small">设备修改 ~{{ diffReport.modified_devices }}</n-tag>
            <n-tag type="success" size="small">连线新增 +{{ diffReport.added_links }}</n-tag>
            <n-tag type="error" size="small">连线移除 -{{ diffReport.removed_links }}</n-tag>
            <n-tag type="warning" size="small">连线修改 ~{{ diffReport.modified_links }}</n-tag>
          </div>

          <div class="diff-section-title">设备变更明细 ({{ diffReport.device_diffs.length }})</div>
          <n-data-table
            :columns="diffDevColumns"
            :data="diffReport.device_diffs"
            :row-key="(r: DeviceDiffItem) => r.action + '_' + r.hostname"
            size="small"
            :max-height="190"
          />

          <div class="diff-section-title" style="margin-top: 12px">物理连线变更明细 ({{ diffReport.link_diffs.length }})</div>
          <n-data-table
            :columns="diffLinkColumns"
            :data="diffReport.link_diffs"
            :row-key="(r: LinkDiffItem) => r.action + '_' + r.key"
            size="small"
            :max-height="190"
          />
        </div>
      </div>
    </n-spin>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, computed, watch, h } from 'vue'
import { NModal, NTabs, NTab, NButton, NSpin, NDataTable, NTag, NInput, NSelect, useMessage, useDialog, useNotification, type DataTableColumns } from 'naive-ui'
import { storeToRefs } from 'pinia'
import { useWorkspaceStore } from '@/stores/workspace'
import { useNavigationStore } from '@/stores/navigation'
import { api } from '@/api/client'
import type { BackupItem, RecycleBinItem, DesignDiffReport, DeviceDiffItem, LinkDiffItem } from '@/types/models'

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

const { backupTab: activeTab } = storeToRefs(useNavigationStore())
const loading = ref(false)
const creatingBackup = ref(false)
const snapshotLabel = ref('')
const recycleItems = ref<RecycleBinItem[]>([])
const backups = ref<BackupItem[]>([])
const diffBaseId = ref('')
const diffTargetId = ref('current')
const comparing = ref(false)
const diffReport = ref<DesignDiffReport | null>(null)
const deleting = ref(false)
let loadSeq = 0
let modalSession = 0

const snapshotOptions = computed(() => [
  { label: '当前实时工程 (current)', value: 'current' },
  ...backups.value.map((b) => ({
    label: `${b.filename} (${b.reason})`,
    value: b.id
  }))
])

watch(
  () => [store.currentProject?.id, props.modelValue, store.loadingProject] as const,
  () => {
    modalSession++
    loadSeq++
    loading.value = false
    diffBaseId.value = ''
    diffTargetId.value = 'current'
    diffReport.value = null
    recycleItems.value = []
    backups.value = []
    snapshotLabel.value = ''
    if (props.modelValue && store.currentProject && !store.loadingProject) void loadAll()
  },
  { immediate: true, flush: 'sync' }
)

async function loadAll() {
  const seq = ++loadSeq
  const context = store.captureProjectContext()
  const owner = modalSession
  if (!context || !props.modelValue) return
  const isCurrent = () => seq === loadSeq && owner === modalSession && props.modelValue && store.isProjectContextCurrent(context)
  loading.value = true
  try {
    const [rb, bk] = await Promise.all([
      api.listRecycleBin(context.projectId),
      api.listBackups(context.projectId)
    ])
    if (!isCurrent()) return
    recycleItems.value = rb || []
    backups.value = bk || []
    if (!diffBaseId.value && backups.value.length > 0) {
      diffBaseId.value = backups.value[0].id
    }
  } catch (e: any) {
    if (isCurrent()) message.error(e.message)
  } finally {
    if (isCurrent()) loading.value = false
  }
}

function formatBytes(sz: number): string {
  if (sz < 1024) return `${sz} B`
  if (sz < 1024 * 1024) return `${(sz / 1024).toFixed(1)} KB`
  return `${(sz / 1024 / 1024).toFixed(2)} MB`
}

interface RecycleDisplayRow {
  rowKey: string
  isBatchGroup: boolean
  batch_id?: string
  item_type: string
  title: string
  summary: string
  deleted_at: string
  rawItem?: RecycleBinItem
  children?: RecycleDisplayRow[]
}

const recycleTreeRows = computed<RecycleDisplayRow[]>(() => {
  const byBatch = new Map<string, RecycleBinItem[]>()
  for (const it of recycleItems.value) {
    if (it.batch_id) {
      const arr = byBatch.get(it.batch_id) || []
      arr.push(it)
      byBatch.set(it.batch_id, arr)
    }
  }
  const seenBatches = new Set<string>()
  const out: RecycleDisplayRow[] = []
  for (const it of recycleItems.value) {
    if (it.batch_id && (byBatch.get(it.batch_id)?.length || 0) > 1) {
      if (seenBatches.has(it.batch_id)) continue
      seenBatches.add(it.batch_id)
      const group = byBatch.get(it.batch_id)!
      const devCnt = group.filter((x) => x.item_type === 'device').length
      const lnkCnt = group.filter((x) => x.item_type === 'link').length
      const parts: string[] = []
      if (devCnt > 0) parts.push(`${devCnt} 台设备`)
      if (lnkCnt > 0) parts.push(`${lnkCnt} 条连线`)
      out.push({
        rowKey: `batch_${it.batch_id}`,
        isBatchGroup: true,
        batch_id: it.batch_id,
        item_type: 'batch',
        title: `整批删除 (${parts.join(' + ')})`,
        summary: `首项：${group[0].title} 等（展开可单独恢复某一项）`,
        deleted_at: group[0].deleted_at,
        children: group.map((sub) => ({
          rowKey: sub.id,
          isBatchGroup: false,
          batch_id: sub.batch_id,
          item_type: sub.item_type,
          title: sub.title,
          summary: sub.summary,
          deleted_at: sub.deleted_at,
          rawItem: sub
        }))
      })
    } else {
      out.push({
        rowKey: it.id,
        isBatchGroup: false,
        batch_id: it.batch_id,
        item_type: it.item_type,
        title: it.title,
        summary: it.summary,
        deleted_at: it.deleted_at,
        rawItem: it
      })
    }
  }
  return out
})

const recycleColumns: DataTableColumns<RecycleDisplayRow> = [
  {
    title: '类型',
    key: 'item_type',
    width: 96,
    align: 'center',
    render: (row) => {
      if (row.isBatchGroup) {
        return h(NTag, { size: 'small', bordered: false, type: 'warning' }, { default: () => '整批' })
      }
      return h(
        NTag,
        { size: 'small', bordered: false, type: row.item_type === 'device' ? 'info' : 'success' },
        { default: () => (row.item_type === 'device' ? '设备' : '连线') }
      )
    }
  },
  { title: '名称 / 端点', key: 'title', minWidth: 190 },
  { title: '快照摘要', key: 'summary', minWidth: 220, ellipsis: { tooltip: true } },
  { title: '删除时间', key: 'deleted_at', width: 155, className: 'tabular-nums' },
  {
    title: '操作',
    key: 'actions',
    width: 145,
    align: 'center',
    render: (row) =>
      row.isBatchGroup
        ? h('div', { style: 'display: flex; gap: 10px; justify-content: center;' }, [
            h(NButton, { text: true, type: 'primary', size: 'small', onClick: () => restoreBatch(row.batch_id!) }, { default: () => '整批恢复' }),
            h(NButton, { text: true, type: 'error', size: 'small', onClick: () => purgeBatch(row.batch_id!) }, { default: () => '整批清除' })
          ])
        : h('div', { style: 'display: flex; gap: 10px; justify-content: center;' }, [
            h(NButton, { text: true, type: 'primary', size: 'small', onClick: () => restoreRecycle(row.rawItem!) }, { default: () => '恢复' }),
            h(NButton, { text: true, type: 'error', size: 'small', onClick: () => purgeRecycle(row.rawItem!) }, { default: () => '彻底删除' })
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

function purgeRecycle(row: RecycleBinItem) {
  confirmPermanentDelete('彻底删除回收站记录', `确认永久删除 [${row.title}] 吗？此操作不可恢复。`,
    (projectId) => api.purgeRecycleBinItem(projectId, row.id), '已彻底清除')
}

async function restoreBatch(batchId: string) {
  if (!store.currentProject || !batchId) return
  try {
    const res = await api.restoreRecycleBatch(store.currentProject.id, batchId)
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

function purgeBatch(batchId: string) {
  if (!batchId) return
  confirmPermanentDelete('彻底删除整批记录', '确认永久删除整批回收站记录吗？此操作不可恢复。',
    (projectId) => api.purgeRecycleBatch(projectId, batchId), '已彻底清除整批记录')
}

function handleEmptyRecycle() {
  confirmPermanentDelete('清空回收站', '确认永久清空当前项目的全部回收站记录吗？此操作不可恢复。',
    (projectId) => api.emptyRecycleBin(projectId), '回收站已清空')
}

function confirmPermanentDelete(title: string, content: string, action: (projectId: string) => Promise<unknown>, successText: string) {
  const context = store.captureProjectContext()
  const owner = modalSession
  if (!context || !props.modelValue || deleting.value) return
  deleting.value = true
  let executing = false
  const isCurrent = () => owner === modalSession && props.modelValue && store.isProjectContextCurrent(context)
  dialog.warning({
    title,
    content,
    positiveText: '确认永久删除',
    negativeText: '取消',
    maskClosable: false,
    closeOnEsc: false,
    closable: false,
    onNegativeClick: () => !executing,
    onAfterLeave: () => { deleting.value = false },
    onPositiveClick: async () => {
      if (executing) return false
      if (!isCurrent()) return
      executing = true
      try {
        await action(context.projectId)
        if (!isCurrent()) return
        await loadAll()
        if (isCurrent()) message.success(successText)
      } catch (e: any) {
        if (isCurrent()) message.error(e.message)
        return false
      } finally {
        executing = false
      }
    }
  })
}

async function handleCreateBackup() {
  const context = store.captureProjectContext()
  const owner = modalSession
  if (!context || creatingBackup.value || !props.modelValue) return
  const isCurrent = () => owner === modalSession && props.modelValue && store.isProjectContextCurrent(context)
  creatingBackup.value = true
  try {
    const tag = snapshotLabel.value.trim() || 'manual'
    await api.createBackup(context.projectId, tag)
    if (!isCurrent()) return
    snapshotLabel.value = ''
    await loadAll()
    if (isCurrent()) message.success('版本/备份快照创建成功')
  } catch (e: any) {
    if (isCurrent()) message.error(e.message)
  } finally {
    creatingBackup.value = false
  }
}

const diffActionTag = (a: string) => {
  const map: Record<string, { lbl: string; type: 'success' | 'error' | 'warning' }> = {
    added: { lbl: '新增', type: 'success' },
    removed: { lbl: '移除', type: 'error' },
    modified: { lbl: '修改', type: 'warning' }
  }
  const m = map[a] || { lbl: a, type: 'warning' as const }
  return h(NTag, { size: 'small', bordered: false, type: m.type }, { default: () => m.lbl })
}

const diffDevColumns: DataTableColumns<DeviceDiffItem> = [
  { title: '变更', key: 'action', width: 70, align: 'center', render: (r) => diffActionTag(r.action) },
  { title: '设备名称', key: 'hostname', width: 170, className: 'mono' },
  { title: '型号', key: 'model', width: 190 },
  { title: '变更字段与前后对比', key: 'summary', minWidth: 260, ellipsis: { tooltip: true } }
]

const diffLinkColumns: DataTableColumns<LinkDiffItem> = [
  { title: '变更', key: 'action', width: 70, align: 'center', render: (r) => diffActionTag(r.action) },
  { title: '物理链路两端', key: 'key', width: 260, className: 'mono' },
  { title: '变更字段与前后对比', key: 'summary', minWidth: 260, ellipsis: { tooltip: true } }
]

async function runSnapshotDiff() {
  const context = store.captureProjectContext()
  const owner = modalSession
  if (!context || comparing.value || !props.modelValue) return
  const isCurrent = () => owner === modalSession && props.modelValue && store.isProjectContextCurrent(context)
  comparing.value = true
  try {
    const report = await api.compareProjectSnapshots(context.projectId, diffBaseId.value || 'current', diffTargetId.value || 'current')
    if (isCurrent()) diffReport.value = report
  } catch (e: any) {
    if (isCurrent()) message.error(e.message)
  } finally {
    comparing.value = false
  }
}

async function exportDiffXlsx() {
  if (!store.currentProject) return
  try {
    await api.exportDesignDiffXLSX(store.currentProject.id, diffBaseId.value || 'current', diffTargetId.value || 'current')
    message.success('设计变更说明表 (.xlsx) 已导出')
  } catch (e: any) {
    message.error(e.message)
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

function deleteBackupItem(row: BackupItem) {
  confirmPermanentDelete('删除备份文件', `确认永久删除备份 [${row.filename}] 吗？此操作不可恢复。`,
    (projectId) => api.deleteBackup(projectId, row.id), '备份文件已删除')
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

.diff-controls {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 12px;
}

.diff-lbl {
  font-size: 12px;
  font-weight: 600;
  color: #334155;
}

.diff-summary-bar {
  display: flex;
  gap: 8px;
  flex-wrap: wrap;
  margin-bottom: 10px;
}

.diff-section-title {
  font-size: 12.5px;
  font-weight: 700;
  color: #0f172a;
  margin-bottom: 6px;
}
</style>
