<template>
  <n-modal
    :show="modelValue"
    preset="card"
    title="拓扑规划 — 基于连线表还原物理拓扑"
    style="width: min(1120px, 94vw)"
    :mask-closable="false"
    @update:show="$emit('update:modelValue', $event)"
  >
    <div class="restore-body">
      <!-- Prerequisite Status & Standard Template Strip -->
      <div class="prereq-strip" :class="{ warn: store.devices.length === 0 || unreadyChassisCount > 0 }">
        <div class="prereq-info">
          <div class="prereq-title">
            <Server :size="15" />
            <span>
              前置检查：当前项目已录入 <strong class="tabular-nums">{{ store.devices.length }}</strong> 台设备
              <template v-if="unreadyChassisCount > 0">
                （其中 <strong class="err-txt">{{ unreadyChassisCount }}</strong> 台框式设备待配板卡）
              </template>
            </span>
          </div>
          <div class="prereq-sub">
            还原拓扑前需先完成连线表涉及设备的录入（可通过「Excel 导入」或左侧设备库添加，框式设备需先配好板卡）。兼容标准连线表模板及导出的 LLD Sheet 3。
          </div>
        </div>
        <div class="prereq-actions">
          <n-button size="small" secondary @click="$emit('request-import-devices')">
            <template #icon><FileUp :size="14" /></template>
            导入设备清单
          </n-button>
          <n-button size="small" type="primary" secondary @click="downloadTemplate">
            <template #icon><Download :size="14" /></template>
            下载标准连线表模板
          </n-button>
        </div>
      </div>

      <!-- File Dropzone & Restore Options -->
      <div class="upload-config-row">
        <div
          class="drop-zone"
          :class="{ dragging: isDraggingFile, hasFile: !!selectedFile }"
          @click="triggerFileSelect"
          @dragover.prevent="isDraggingFile = true"
          @dragleave.prevent="isDraggingFile = false"
          @drop.prevent="onFileDrop"
        >
          <input
            ref="fileInputRef"
            type="file"
            accept=".xlsx"
            style="display: none"
            @change="onFileInputChange"
          />
          <div class="drop-icon">
            <FileSpreadsheet v-if="selectedFile" :size="24" />
            <Upload v-else :size="24" />
          </div>
          <div class="drop-text">
            <template v-if="selectedFile">
              <strong class="mono">{{ selectedFile.name }}</strong>
              <span>{{ (selectedFile.size / 1024).toFixed(1) }} KB · 点击或拖拽新文件替换</span>
            </template>
            <template v-else>
              <strong>点击选择或拖拽连线表 Excel (.xlsx) 到此处</strong>
              <span>系统将一次性全量校验设备录入、板卡就绪度及端口唯一性，校验通过后再写入并自动布局</span>
            </template>
          </div>
        </div>

        <div class="options-panel">
          <div class="opt-item">
            <span class="opt-lbl">拓扑排版策略</span>
            <n-radio-group v-model:value="options.layout_mode" size="small" @update:value="runPreflight">
              <n-radio-button value="smart_hierarchy">机房+层级智能排版</n-radio-button>
              <n-radio-button value="preserve_existing">保留画布已有坐标</n-radio-button>
            </n-radio-group>
          </div>
          <div class="opt-item">
            <n-checkbox v-model:checked="options.replace_existing_links" @update:checked="runPreflight">
              清空当前已有连线后全新重建（当前 {{ store.links.length }} 条）
            </n-checkbox>
          </div>
        </div>
      </div>

      <!-- Loading / Preflight Results -->
      <n-spin :show="loadingPreview">
        <div v-if="preview" class="preview-section">
          <!-- Status Banner -->
          <div class="status-banner" :class="preview.can_restore ? 'ok' : 'blocked'">
            <div class="status-head">
              <AlertTriangle v-if="!preview.can_restore" :size="17" />
              <Network v-else :size="17" />
              <strong>{{ preview.summary_message }}</strong>
            </div>
            <div class="status-meta">
              工作表：<code>{{ preview.sheet_name || '-' }}</code> · 解析数据行：
              <strong class="tabular-nums">{{ preview.total_rows_parsed }}</strong> · 有效可还原连线：
              <strong class="tabular-nums">{{ preview.valid_link_count }}</strong>
              <template v-if="preview.can_restore">
                （新增 {{ preview.create_count }} / 更新 {{ preview.update_count }} · 涉及 {{ preview.involved_device_count }} 台设备）
              </template>
            </div>
          </div>

          <!-- Blocker 1: Missing Devices (Not Entered in System) -->
          <div v-if="preview.missing_devices?.length" class="blocker-card missing">
            <div class="blocker-header">
              <div class="blocker-title">
                <AlertTriangle :size="15" />
                <span>
                  以下 <strong>{{ preview.missing_devices.length }}</strong> 台连线表涉及的设备尚未录入系统（已拦截还原，请先完成录入）
                </span>
              </div>
              <div class="blocker-actions">
                <n-button size="tiny" secondary @click="copyMissingHostnames">
                  <template #icon><Copy :size="12" /></template>
                  复制设备名称清单
                </n-button>
                <n-button size="tiny" type="primary" @click="$emit('request-import-devices')">
                  <template #icon><FileUp :size="12" /></template>
                  导入设备 Excel 补录
                </n-button>
              </div>
            </div>
            <n-data-table
              :columns="missingDevColumns"
              :data="preview.missing_devices"
              :row-key="(r: MissingDeviceIssue) => r.hostname"
              size="small"
              :bordered="true"
              :max-height="190"
            />
          </div>

          <!-- Blocker 2: Unready Chassis Devices -->
          <div v-if="preview.unready_chassis?.length" class="blocker-card chassis">
            <div class="blocker-header">
              <div class="blocker-title">
                <AlertTriangle :size="15" />
                <span>
                  以下 <strong>{{ preview.unready_chassis.length }}</strong> 台框式交换机尚未配置业务板卡，无法展开业务接口
                </span>
              </div>
            </div>
            <div class="chassis-chip-list">
              <div v-for="uc in preview.unready_chassis" :key="uc.device_id" class="chassis-chip">
                <div>
                  <strong class="mono">{{ uc.hostname }}</strong>
                  <span class="chip-sub">({{ uc.model }} · 第 {{ uc.row_numbers.join(', ') }} 行)</span>
                </div>
                <n-button size="tiny" type="warning" secondary @click="openChassisConfigById(uc.device_id)">
                  去配板卡
                </n-button>
              </div>
            </div>
          </div>

          <!-- Blocker 3: Port / Row Validation Issues -->
          <div v-if="preview.row_issues?.length" class="blocker-card row-err">
            <div class="blocker-header">
              <div class="blocker-title">
                <AlertTriangle :size="15" />
                <span>端口匹配与行级校验异常 ({{ preview.row_issues.length }} 处)</span>
              </div>
            </div>
            <n-data-table
              :columns="rowIssueColumns"
              :data="preview.row_issues"
              :row-key="(r: LinkPlanRowIssue, idx?: number) => `${r.row_no}_${r.issue_type}_${idx}`"
              size="small"
              :bordered="true"
              :max-height="200"
            />
          </div>

          <!-- Non-blocking Warnings -->
          <div v-if="preview.warnings?.length" class="warn-box">
            <div class="warn-title">智能兼容与介质核查提醒 ({{ preview.warnings.length }})：</div>
            <ul>
              <li v-for="(w, idx) in preview.warnings.slice(0, 8)" :key="idx">{{ w }}</li>
              <li v-if="preview.warnings.length > 8">... 其余 {{ preview.warnings.length - 8 }} 条提醒略</li>
            </ul>
          </div>

          <!-- Valid Links Preview Table -->
          <div v-if="preview.items?.length" class="valid-table-wrap">
            <div class="valid-table-title">
              通过校验的物理连线预览 ({{ preview.items.length }} 条)
            </div>
            <n-data-table
              :columns="previewLinkColumns"
              :data="preview.items"
              :row-key="(r: LinkPlanPreviewItem) => r.row_no"
              size="small"
              striped
              :bordered="true"
              :scroll-x="1020"
              :max-height="260"
            />
          </div>
        </div>

        <div v-else-if="!loadingPreview" class="empty-preview-hint">
          <Cable :size="30" style="opacity: 0.45; margin-bottom: 8px" />
          <div>请先下载连线表模板或上传已有连线表 Excel 进行全量预检</div>
        </div>
      </n-spin>
    </div>

    <template #footer>
      <div class="modal-footer-between">
        <span class="footer-tip">
          <template v-if="preview && !preview.can_restore">
            当前存在未满足条件，系统已严格拦截写入以保障拓扑完整性
          </template>
          <template v-else-if="preview && preview.can_restore">
            将在单个数据库事务内写入连线、自动将涉及设备入图并按机房/层级排版
          </template>
        </span>
        <div class="modal-footer-end">
          <n-button @click="$emit('update:modelValue', false)">取消</n-button>
          <n-button :disabled="!selectedFile || loadingPreview" @click="runPreflight">
            重新预检校验
          </n-button>
          <n-button
            type="primary"
            :loading="restoring"
            :disabled="!preview?.can_restore || loadingPreview"
            @click="executeRestore"
          >
            <template #icon><LayoutGrid :size="14" /></template>
            一键还原拓扑 ({{ preview?.valid_link_count || 0 }} 条连线)
          </n-button>
        </div>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch, h } from 'vue'
import {
  NModal,
  NButton,
  NRadioGroup,
  NRadioButton,
  NCheckbox,
  NSpin,
  NDataTable,
  NTag,
  useMessage,
  useNotification,
  type DataTableColumns
} from 'naive-ui'
import {
  Server,
  FileUp,
  Download,
  FileSpreadsheet,
  Upload,
  AlertTriangle,
  Network,
  Copy,
  Cable,
  LayoutGrid
} from 'lucide-vue-next'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type {
  LinkPlanPreviewItem,
  LinkPlanRowIssue,
  MissingDeviceIssue,
  ProjectDevice,
  TopologyPlanPreviewResponse,
  TopologyRestoreOptions
} from '@/types/models'

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'restored'): void
  (e: 'request-import-devices'): void
  (e: 'config-chassis', dev: ProjectDevice): void
}>()

const store = useWorkspaceStore()
const message = useMessage()
const notification = useNotification()

const fileInputRef = ref<HTMLInputElement | null>(null)
const selectedFile = ref<File | null>(null)
const isDraggingFile = ref(false)
const loadingPreview = ref(false)
const restoring = ref(false)
const preview = ref<TopologyPlanPreviewResponse | null>(null)
let preflightRequest = 0
let modalSession = 0
let previewContext: ReturnType<typeof store.captureProjectContext> = null

const options = reactive<TopologyRestoreOptions>({
  layout_mode: 'smart_hierarchy',
  replace_existing_links: false
})

const unreadyChassisCount = computed(
  () => store.projectChassisDevices.filter((d) => !d.chassis_ready).length
)

const missingDevColumns: DataTableColumns<MissingDeviceIssue> = [
  {
    title: '未录入设备名称 (Hostname)',
    key: 'hostname',
    minWidth: 190,
    render: (row) => h('strong', { class: 'mono', style: 'color: #b91c1c' }, row.hostname)
  },
  {
    title: '引用次数',
    key: 'occurrence_count',
    width: 90,
    align: 'center',
    className: 'tabular-nums'
  },
  {
    title: '涉及 Excel 行号',
    key: 'row_numbers',
    minWidth: 150,
    render: (row) => `第 ${row.row_numbers.join(', ')} 行`
  },
  {
    title: '连线表引用端口参考 (辅助选型)',
    key: 'sample_ports',
    minWidth: 220,
    ellipsis: { tooltip: true },
    render: (row) => h('span', { class: 'mono', style: 'font-size: 12px' }, row.sample_ports.join(', ') || '-')
  }
]

function issueTypeLabel(t: string): { text: string; type: 'error' | 'warning' } {
  switch (t) {
    case 'port_not_found':
      return { text: '端口不存在', type: 'error' }
    case 'duplicate_port_in_sheet':
      return { text: '表内端口重复', type: 'error' }
    case 'port_occupied_in_project':
      return { text: '端口已被占用', type: 'warning' }
    default:
      return { text: '格式异常', type: 'error' }
  }
}

const rowIssueColumns: DataTableColumns<LinkPlanRowIssue> = [
  {
    title: '行号',
    key: 'row_no',
    width: 72,
    align: 'center',
    render: (row) => `第 ${row.row_no} 行`
  },
  {
    title: '异常类型',
    key: 'issue_type',
    width: 118,
    align: 'center',
    render: (row) => {
      const meta = issueTypeLabel(row.issue_type)
      return h(NTag, { type: meta.type, size: 'small', bordered: false }, { default: () => meta.text })
    }
  },
  {
    title: '涉及端点',
    key: 'endpoint_desc',
    width: 190,
    className: 'mono',
    ellipsis: { tooltip: true }
  },
  {
    title: '详细说明与建议',
    key: 'message',
    minWidth: 300
  }
]

const previewLinkColumns: DataTableColumns<LinkPlanPreviewItem> = [
  { title: '行号', key: 'row_no', width: 64, align: 'center', className: 'tabular-nums' },
  {
    title: '动作',
    key: 'action',
    width: 68,
    align: 'center',
    render: (row) =>
      h(
        NTag,
        { type: row.action === 'update' ? 'info' : 'success', size: 'tiny', bordered: false },
        { default: () => (row.action === 'update' ? '更新' : '新增') }
      )
  },
  {
    title: '源设备 : 源接口',
    key: 'src',
    minWidth: 205,
    render: (row) =>
      h('span', [
        h('strong', row.src_hostname),
        ' : ',
        h('code', row.src_port_name),
        row.target_src_rate ? h('span', { style: 'color:#0284c7;font-size:11px' }, ` →${row.target_src_rate}`) : ''
      ])
  },
  {
    title: '目的设备 : 目的接口',
    key: 'dst',
    minWidth: 205,
    render: (row) =>
      h('span', [
        h('strong', row.dst_hostname),
        ' : ',
        h('code', row.dst_port_name),
        row.target_dst_rate ? h('span', { style: 'color:#0284c7;font-size:11px' }, ` →${row.target_dst_rate}`) : ''
      ])
  },
  {
    title: '用途 / 逻辑组',
    key: 'usage',
    width: 145,
    render: (row) =>
      h('span', [
        h(NTag, { size: 'tiny', bordered: false }, { default: () => row.link_usage }),
        row.link_group ? ` ${row.link_group}` : ''
      ])
  },
  { title: '光纤/线缆类型', key: 'fiber_type', minWidth: 160, ellipsis: { tooltip: true } },
  {
    title: '长度(m)',
    key: 'cable_length',
    width: 82,
    align: 'center',
    render: (row) => (row.cable_length !== null ? `${row.cable_length}m` : '未填')
  },
  {
    title: '空间分类',
    key: 'space_type',
    width: 105,
    align: 'center',
    render: (row) => {
      if (row.space_type === 'cross_room') return '跨机房'
      if (row.space_type === 'cross_cabinet') return '同机房跨柜'
      if (row.space_type === 'intra_cabinet') return '同机柜内'
      return '待定'
    }
  }
]

watch(
  [() => props.modelValue, () => store.currentProject?.id, () => store.projectEpoch],
  () => {
    ++modalSession
    ++preflightRequest
    selectedFile.value = null
    preview.value = null
    previewContext = null
    loadingPreview.value = false
    isDraggingFile.value = false
    options.replace_existing_links = false
    if (fileInputRef.value) fileInputRef.value.value = ''
  },
  { immediate: true, flush: 'sync' }
)

// Automatically re-run preflight if user imports devices or configures chassis cards while modal is open
watch(
  () => [
    store.devices.length,
    store.projectChassisDevices.map((d) => `${d.id}:${d.chassis_ready}`).join(','),
    store.links.length
  ],
  () => {
    if (props.modelValue && selectedFile.value && !restoring.value) {
      void runPreflight()
    }
  }
)

function triggerFileSelect() {
  fileInputRef.value?.click()
}

function onFileInputChange(ev: Event) {
  const input = ev.target as HTMLInputElement
  const f = input.files?.[0]
  input.value = ''
  if (!f) return
  selectedFile.value = f
  void runPreflight()
}

function onFileDrop(ev: DragEvent) {
  isDraggingFile.value = false
  const f = ev.dataTransfer?.files?.[0]
  if (!f) return
  if (!f.name.toLowerCase().endsWith('.xlsx')) {
    message.warning('请上传 .xlsx 格式的连线表文件')
    return
  }
  selectedFile.value = f
  void runPreflight()
}

async function downloadTemplate() {
  if (!store.currentProject) return
  try {
    await api.downloadTopologyPlanTemplate(store.currentProject.id)
  } catch (e: any) {
    message.error(e.message)
  }
}

async function runPreflight() {
  const request = ++preflightRequest
  const context = store.captureProjectContext()
  preview.value = null
  previewContext = null
  if (!props.modelValue || !context || !selectedFile.value) return
  const isCurrent = () => request === preflightRequest && props.modelValue && store.isProjectContextCurrent(context)
  loadingPreview.value = true
  try {
    const result = await api.previewTopologyPlan(context.projectId, selectedFile.value, {
      layout_mode: options.layout_mode,
      replace_existing_links: options.replace_existing_links
    })
    if (!isCurrent()) return
    preview.value = result
    previewContext = context
  } catch (e: any) {
    if (!isCurrent()) return
    preview.value = null
    message.error(e.message)
  } finally {
    if (isCurrent()) loadingPreview.value = false
  }
}

async function executeRestore() {
  if (restoring.value) return
  const context = previewContext
  if (!props.modelValue || loadingPreview.value || !context || !store.isProjectContextCurrent(context) || !selectedFile.value || !preview.value?.can_restore) return
  const session = modalSession
  const isCurrent = () => session === modalSession && props.modelValue && store.isProjectContextCurrent(context)
  restoring.value = true
  try {
    const res = await api.restoreTopologyPlan(context.projectId, selectedFile.value, {
      layout_mode: options.layout_mode,
      replace_existing_links: options.replace_existing_links
    })
    if (!isCurrent()) return
    await store.reloadProjectAll(context.projectId)
    if (!isCurrent()) return
    notification.success({
      title: '基于连线表还原拓扑成功',
      content: res.summary_message,
      duration: 6000
    })
    emit('restored')
    emit('update:modelValue', false)
  } catch (e: any) {
    if (!isCurrent()) return
    message.error(e.message)
    await runPreflight()
  } finally {
    restoring.value = false
  }
}

function openChassisConfigById(deviceId: string) {
  const dev = store.devices.find((d) => d.id === deviceId)
  if (dev) {
    emit('config-chassis', dev)
  }
}

async function copyMissingHostnames() {
  if (!preview.value?.missing_devices?.length) return
  const txt = preview.value.missing_devices.map((d) => d.hostname).join('\n')
  try {
    await navigator.clipboard.writeText(txt)
    message.success(`已复制 ${preview.value.missing_devices.length} 台未录入设备名称到剪贴板`)
  } catch {
    message.info(`未录入设备：${preview.value.missing_devices.map((d) => d.hostname).join('、')}`)
  }
}
</script>

<style scoped>
.restore-body {
  display: flex;
  flex-direction: column;
  gap: 14px;
}

.prereq-strip {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 14px;
  padding: 12px 14px;
  background: #eff6ff;
  border: 1px solid #bfdbfe;
  border-radius: 10px;
  flex-wrap: wrap;
}

.prereq-strip.warn {
  background: #fffbeb;
  border-color: #fde68a;
}

.prereq-info {
  flex: 1;
  min-width: 280px;
}

.prereq-title {
  display: flex;
  align-items: center;
  gap: 7px;
  font-size: 13.5px;
  font-weight: 600;
  color: #0f172a;
}

.err-txt {
  color: #b45309;
}

.prereq-sub {
  font-size: 12px;
  color: #475569;
  margin-top: 4px;
  line-height: 1.45;
}

.prereq-actions {
  display: flex;
  align-items: center;
  gap: 8px;
  flex-shrink: 0;
}

.upload-config-row {
  display: grid;
  grid-template-columns: 1.35fr 1fr;
  gap: 12px;
  align-items: stretch;
}

.drop-zone {
  border: 1.5px dashed #94a3b8;
  border-radius: 10px;
  background: #f8fafc;
  padding: 14px 16px;
  display: flex;
  align-items: center;
  gap: 14px;
  cursor: pointer;
  transition: all 0.15s ease;
}

.drop-zone:hover,
.drop-zone.dragging {
  border-color: #2563eb;
  background: #eff6ff;
}

.drop-zone.hasFile {
  border-style: solid;
  border-color: #60a5fa;
  background: #f8fafc;
}

.drop-icon {
  width: 44px;
  height: 44px;
  border-radius: 10px;
  background: #dbeafe;
  color: #2563eb;
  display: flex;
  align-items: center;
  justify-content: center;
  flex-shrink: 0;
}

.drop-text {
  display: flex;
  flex-direction: column;
  gap: 3px;
  min-width: 0;
}

.drop-text strong {
  font-size: 13.5px;
  color: #0f172a;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}

.drop-text span {
  font-size: 12px;
  color: #64748b;
}

.options-panel {
  border: 1px solid #e2e8f0;
  border-radius: 10px;
  background: #f8fafc;
  padding: 10px 14px;
  display: flex;
  flex-direction: column;
  justify-content: center;
  gap: 10px;
}

.opt-item {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}

.opt-lbl {
  font-size: 12.5px;
  font-weight: 600;
  color: #334155;
}

.preview-section {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.status-banner {
  border-radius: 10px;
  padding: 12px 14px;
  border: 1px solid;
}

.status-banner.ok {
  background: #ecfdf5;
  border-color: #a7f3d0;
  color: #065f46;
}

.status-banner.blocked {
  background: #fef2f2;
  border-color: #fecaca;
  color: #991b1b;
}

.status-head {
  display: flex;
  align-items: center;
  gap: 8px;
  font-size: 13.5px;
}

.status-meta {
  margin-top: 5px;
  font-size: 12px;
  opacity: 0.9;
}

.blocker-card {
  border-radius: 10px;
  padding: 10px 12px;
  border: 1px solid #fecaca;
  background: #fffafa;
}

.blocker-card.chassis {
  border-color: #fde68a;
  background: #fffbeb;
}

.blocker-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 10px;
  margin-bottom: 8px;
  flex-wrap: wrap;
}

.blocker-title {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 13px;
  font-weight: 600;
  color: #991b1b;
}

.blocker-card.chassis .blocker-title {
  color: #92400e;
}

.blocker-actions {
  display: flex;
  gap: 8px;
}

.chassis-chip-list {
  display: flex;
  flex-wrap: wrap;
  gap: 8px;
}

.chassis-chip {
  display: flex;
  align-items: center;
  gap: 10px;
  background: #ffffff;
  border: 1px solid #fde68a;
  border-radius: 8px;
  padding: 6px 10px;
  font-size: 12.5px;
}

.chip-sub {
  margin-left: 6px;
  font-size: 11.5px;
  color: #64748b;
}

.warn-box {
  background: #fffbeb;
  border: 1px solid #fde68a;
  border-radius: 8px;
  padding: 10px 14px;
  font-size: 12px;
  color: #92400e;
}

.warn-title {
  font-weight: 600;
  margin-bottom: 4px;
}

.warn-box ul {
  margin: 0;
  padding-left: 18px;
}

.valid-table-title {
  font-size: 13px;
  font-weight: 600;
  color: #0f172a;
  margin-bottom: 6px;
}

.empty-preview-hint {
  border: 1px dashed #cbd5e1;
  border-radius: 10px;
  padding: 40px 20px;
  text-align: center;
  color: #64748b;
  font-size: 13px;
  background: #fafbfc;
}

.footer-tip {
  font-size: 12px;
  color: #64748b;
}
</style>
