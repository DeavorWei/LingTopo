<template>
  <n-modal
    :show="modelValue"
    preset="card"
    title="批量规则创建设备"
    style="width: min(1020px, 95vw)"
    :mask-closable="false"
    @update:show="(v: boolean) => $emit('update:modelValue', v)"
  >
    <n-form :model="cfg" label-placement="top" size="small">
      <n-grid :cols="4" :x-gap="12">
        <n-form-item-gi label="设备型号模板" required :span="2">
          <n-select v-model:value="cfg.template_id" :options="templateOptions" filterable />
        </n-form-item-gi>
        <n-form-item-gi label="命名前缀" required>
          <n-input v-model:value="cfg.prefix" placeholder="如 ACC-SW-" />
        </n-form-item-gi>
        <n-form-item-gi label="序号规则 (起 / 数量 / 补零)">
          <div class="seq-row">
            <n-input-number v-model:value="cfg.startNum" :min="0" :max="9999" style="width: 72px" />
            <n-input-number v-model:value="cfg.count" :min="1" :max="100" style="width: 72px" />
            <n-input-number v-model:value="cfg.padWidth" :min="1" :max="5" style="width: 60px" />
          </div>
        </n-form-item-gi>
      </n-grid>

      <n-grid :cols="4" :x-gap="12">
        <n-form-item-gi label="设备角色">
          <n-select v-model:value="cfg.role" :options="roleOptions" filterable tag clearable />
        </n-form-item-gi>
        <n-form-item-gi label="网络层级">
          <n-select v-model:value="cfg.tier" :options="tierOptions" filterable tag clearable />
        </n-form-item-gi>
        <n-form-item-gi label="设备状态">
          <n-select v-model:value="cfg.status" :options="statusOptions" />
        </n-form-item-gi>
        <n-form-item-gi label="批量起始管理 IP (选填递增)">
          <n-input v-model:value="cfg.startIP" placeholder="如 10.10.1.11" clearable />
        </n-form-item-gi>
      </n-grid>

      <n-grid :cols="5" :x-gap="12">
        <n-form-item-gi label="所属区域">
          <n-select v-model:value="cfg.region" :options="regionOptions" filterable tag clearable />
        </n-form-item-gi>
        <n-form-item-gi label="所属机房">
          <n-select v-model:value="cfg.room" :options="roomOptions" filterable tag clearable />
        </n-form-item-gi>
        <n-form-item-gi label="起始机柜 (自动跨柜)">
          <n-input v-model:value="cfg.startCabinet" placeholder="如 A01（留空不分配）" clearable />
        </n-form-item-gi>
        <n-form-item-gi label="起始 U 位 (递增)">
          <n-input-number v-model:value="cfg.startU" :min="1" :max="60" clearable placeholder="留空不填U位" style="width: 100%" />
        </n-form-item-gi>
        <n-form-item-gi label="每柜台数 / 跨U步进">
          <div class="seq-row">
            <n-input-number v-model:value="cfg.perCabinet" :min="1" :max="42" title="每柜放置台数" style="width: 78px" />
            <n-input-number v-model:value="cfg.uStep" :min="1" :max="20" title="台间 U 位步进" style="width: 78px" />
          </div>
        </n-form-item-gi>
      </n-grid>

      <n-grid :cols="1">
        <n-form-item-gi label="整批设备标签">
          <device-tag-input v-model="cfg.tags" :options="tagOptions" :disabled="saving" />
        </n-form-item-gi>
      </n-grid>

      <div class="opt-bar">
        <n-checkbox v-model:checked="cfg.on_canvas">创建后自动排布并放入拓扑画布</n-checkbox>
        <span class="preview-summary">
          共生成 <strong>{{ previewRows.length }}</strong> 台预览，
          <span v-if="previewLoading" style="color: #64748b">正在校验目标机柜 U 位...</span>
          <span v-else-if="previewError" class="warn-txt">{{ previewError }}</span>
          <span v-else-if="!serverPreview" class="warn-txt">等待服务端预检通过</span>
          <span v-else-if="conflictCount > 0" class="warn-txt">存在 {{ conflictCount }} 项名称冲突或 U 越界提示</span>
          <span v-else class="ok-txt">未检测到重名或冲突</span>
        </span>
      </div>
    </n-form>

    <n-data-table
      :columns="previewColumns"
      :data="previewRows"
      :row-key="(r: PreviewRow) => r.idx"
      size="small"
      striped
      :bordered="true"
      :max-height="290"
      style="margin-top: 8px"
    />

    <template #footer>
      <div class="modal-footer-end">
        <n-button @click="$emit('update:modelValue', false)">取消</n-button>
        <n-button
          type="primary"
          :loading="saving"
          :disabled="!cfg.prefix.trim() || previewRows.length === 0 || conflictCount > 0 || previewLoading || !!previewError || !serverPreview"
          @click="submitBatch"
        >
          确认批量创建 {{ previewRows.length }} 台设备
        </n-button>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { reactive, ref, computed, watch, onBeforeUnmount, h } from 'vue'
import {
  NModal,
  NForm,
  NFormItemGi,
  NGrid,
  NSelect,
  NInput,
  NInputNumber,
  NCheckbox,
  NButton,
  NDataTable,
  NTag,
  useMessage,
  type DataTableColumns
} from 'naive-ui'
import { api } from '@/api/client'
import { useWorkspaceStore } from '@/stores/workspace'
import type { BatchCreateDeviceItem, BatchCreateDevicesPreview, DeviceStatus } from '@/types/models'
import DeviceTagInput from './common/DeviceTagInput.vue'
import DeviceTagBadges from './common/DeviceTagBadges.vue'
import { normalizeDeviceTags, projectTagOptions } from '@/utils/device_tags'

const props = defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ (e: 'update:modelValue', v: boolean): void }>()

const store = useWorkspaceStore()
const message = useMessage()
const saving = ref(false)
const previewLoading = ref(false)
const serverPreview = ref<BatchCreateDevicesPreview | null>(null)
const previewError = ref('')
let previewTimer: ReturnType<typeof setTimeout> | null = null
let previewSeq = 0
let batchSession = 0

interface PreviewRow extends BatchCreateDeviceItem {
  idx: number
  issue: string
}

const cfg = reactive<{
  template_id: string
  tags: string[]
  prefix: string
  startNum: number
  count: number
  padWidth: number
  role: string | null
  tier: string | null
  status: DeviceStatus
  region: string | null
  room: string | null
  startCabinet: string
  startU: number | null
  perCabinet: number
  uStep: number
  startIP: string
  on_canvas: boolean
}>({
  template_id: '',
  tags: [],
  prefix: 'ACC-SW-',
  startNum: 1,
  count: 8,
  padWidth: 2,
  role: '接入交换机',
  tier: '接入',
  status: 'new',
  region: null,
  room: null,
  startCabinet: 'A01',
  startU: 1,
  perCabinet: 12,
  uStep: 2,
  startIP: '',
  on_canvas: true
})

const templateOptions = computed(() =>
  store.projectTemplates.map((t) => ({ label: `${t.model} (${t.u_height}U · ${t.total_ports}口)`, value: t.id }))
)
const regionOptions = computed(() => store.uniqueRegions.map((r) => ({ label: r, value: r })))
const roomOptions = computed(() => store.uniqueRooms.map((r) => ({ label: r, value: r })))
const tagOptions = computed(() => projectTagOptions(store.devices))

watch(
  () => [props.modelValue, store.currentProject?.id, store.loadingProject] as const,
  () => {
    batchSession++
    previewSeq++
    saving.value = false
    previewLoading.value = false
    serverPreview.value = null
    previewError.value = ''
    cfg.tags = []
  },
  { flush: 'sync' }
)

const roleOptions = [
  { label: '核心交换机', value: '核心交换机' },
  { label: '汇聚交换机', value: '汇聚交换机' },
  { label: '接入交换机', value: '接入交换机' },
  { label: '业务服务器', value: '业务服务器' }
]
const tierOptions = [
  { label: '核心', value: '核心' },
  { label: '汇聚', value: '汇聚' },
  { label: '接入', value: '接入' },
  { label: 'TOR', value: 'TOR' },
  { label: '服务器', value: '服务器' }
]
const statusOptions: { label: string; value: DeviceStatus }[] = [
  { label: '新增 (新购)', value: 'new' },
  { label: '利旧 (现有)', value: 'reused' },
  { label: '搬迁', value: 'relocated' },
  { label: '替换退网', value: 'retired' }
]

watch(
  () => props.modelValue,
  (open) => {
    if (!open) return
    if (!cfg.template_id || !store.projectTemplates.some((t) => t.id === cfg.template_id)) {
      cfg.template_id = store.projectFixedTemplates[0]?.id || store.projectTemplates[0]?.id || ''
    }
    cfg.region = store.projectSettings.default_region || store.uniqueRegions[0] || null
    cfg.room = store.projectSettings.default_room || store.uniqueRooms[0] || null
  },
  { immediate: true }
)

function incrementCabinet(baseCab: string, cabOffset: number): string {
  const clean = baseCab.trim()
  if (!clean || cabOffset === 0) return clean
  const m = clean.match(/^(.*?)(\d+)$/)
  if (m) {
    const next = Number(m[2]) + cabOffset
    return `${m[1]}${String(next).padStart(m[2].length, '0')}`
  }
  return `${clean}-${cabOffset + 1}`
}

function incrementIPv4(baseIP: string, offset: number): string {
  const clean = baseIP.trim()
  if (!clean) return ''
  const parts = clean.split('.').map(Number)
  if (parts.length !== 4 || parts.some((p) => Number.isNaN(p) || p < 0 || p > 255)) return ''
  const total = ((parts[0] << 24) >>> 0) + (parts[1] << 16) + (parts[2] << 8) + parts[3] + offset
  return `${(total >>> 24) & 255}.${(total >>> 16) & 255}.${(total >>> 8) & 255}.${total & 255}`
}

const baseGeneratedRows = computed<PreviewRow[]>(() => {
  const tpl = store.projectTemplates.find((t) => t.id === cfg.template_id) || store.templates.find((t) => t.id === cfg.template_id)
  const uH = tpl?.u_height || 1
  const existingHosts = new Set(store.devices.map((d) => d.hostname.toLowerCase()))
  const defaultMaxU = store.projectSettings.default_rack_u || 42
  const rows: PreviewRow[] = []

  for (let i = 0; i < cfg.count; i++) {
    const seq = cfg.startNum + i
    const hostname = `${cfg.prefix.trim()}${String(seq).padStart(cfg.padWidth, '0')}`
    const cabIdx = Math.floor(i / Math.max(1, cfg.perCabinet))
    const posInCab = i % Math.max(1, cfg.perCabinet)
    const cab = incrementCabinet(cfg.startCabinet, cabIdx)
    const uStart = cfg.startU !== null && cfg.startU > 0 ? cfg.startU + posInCab * Math.max(1, cfg.uStep) : null
    const mgmtIP = incrementIPv4(cfg.startIP, i)

    let issue = ''
    if (!cfg.prefix.trim()) issue = '命名前缀必填'
    else if (!hostname) issue = '名称空'
    else if (existingHosts.has(hostname.toLowerCase())) issue = '项目内重名'
    else if (uStart !== null && uStart + uH - 1 > defaultMaxU) issue = `超出${defaultMaxU}U`

    rows.push({
      idx: i + 1,
      hostname,
      tags: [...cfg.tags],
      region: cfg.region || '',
      room: cfg.room || '',
      cabinet: cab,
      u_start: uStart,
      u_height: uH,
      mgmt_ip: mgmtIP,
      serial_no: '',
      remark: '',
      issue
    })
  }
  return rows
})

const previewRows = computed<PreviewRow[]>(() => {
  const base = baseGeneratedRows.value
  const srv = serverPreview.value
  if (!srv || srv.rows.length !== base.length) return base
  return base.map((row, idx) => ({
    ...row,
    issue: srv.rows[idx].issue || ''
  }))
})

async function refreshServerPreview() {
  const context = store.captureProjectContext()
  const owner = batchSession
  if (!props.modelValue || !context || !cfg.template_id || baseGeneratedRows.value.length === 0) {
    serverPreview.value = null
    return
  }
  const seq = ++previewSeq
  const isCurrent = () => seq === previewSeq && owner === batchSession && props.modelValue && store.isProjectContextCurrent(context)
  previewLoading.value = true
  previewError.value = ''
  try {
    const res = await api.previewBatchCreateDevices(context.projectId, {
      tags: normalizeDeviceTags(cfg.tags),
      template_id: cfg.template_id,
      role: cfg.role || '',
      tier: cfg.tier || '',
      status: cfg.status,
      on_canvas: cfg.on_canvas,
      items: baseGeneratedRows.value.map(({ idx: _idx, issue: _issue, ...rest }) => rest)
    })
    if (isCurrent()) {
      serverPreview.value = res
    }
  } catch (e: any) {
    if (isCurrent()) {
      serverPreview.value = null
      previewError.value = `服务端预检失败：${e?.message || '请稍后重试，暂不可提交'}`
    }
  } finally {
    if (isCurrent()) {
      previewLoading.value = false
    }
  }
}

watch(
  [() => props.modelValue, () => [cfg.template_id, cfg.role, cfg.tier, cfg.status, cfg.on_canvas], baseGeneratedRows, () => store.currentProject?.id, () => store.loadingProject],
  ([open]) => {
    if (previewTimer) clearTimeout(previewTimer)
    previewSeq++
    previewLoading.value = false
    serverPreview.value = null
    previewError.value = ''
    if (!open || store.loadingProject) {
      serverPreview.value = null
      return
    }
    previewTimer = setTimeout(() => {
      void refreshServerPreview()
    }, 200)
  },
  { immediate: true, flush: 'sync' }
)

onBeforeUnmount(() => {
  batchSession++
  previewSeq++
  if (previewTimer) clearTimeout(previewTimer)
})

const conflictCount = computed(() => previewRows.value.filter((r) => Boolean(r.issue)).length)

const previewColumns: DataTableColumns<PreviewRow> = [
  { title: '#', key: 'idx', width: 46, align: 'center' },
  { title: '设备名称', key: 'hostname', minWidth: 150, className: 'mono' },
  { title: '标签', key: 'tags', minWidth: 140, render: (row) => h(DeviceTagBadges, { tags: row.tags }) },
  { title: '机房', key: 'room', width: 120 },
  { title: '机柜', key: 'cabinet', width: 85, align: 'center' },
  {
    title: 'U位区间',
    key: 'u_start',
    width: 95,
    align: 'center',
    render: (r) => (r.u_start ? `U${r.u_start}${r.u_height > 1 ? `-U${r.u_start + r.u_height - 1}` : ''}` : '-')
  },
  { title: '管理 IP', key: 'mgmt_ip', width: 130, className: 'mono' },
  {
    title: '校验',
    key: 'issue',
    width: 110,
    align: 'center',
    render: (r) =>
      previewError.value || !serverPreview.value
        ? h(NTag, { type: 'warning', size: 'small', bordered: false }, { default: () => previewError.value ? '预检失败' : '待预检' })
        : r.issue
        ? h(NTag, { type: 'error', size: 'small', bordered: false }, { default: () => r.issue })
        : h(NTag, { type: 'success', size: 'small', bordered: false }, { default: () => '就绪' })
  }
]

async function submitBatch() {
  const context = store.captureProjectContext()
  const owner = batchSession
  const isCurrent = () => Boolean(context && owner === batchSession && props.modelValue && store.isProjectContextCurrent(context))
  if (!context || !props.modelValue || saving.value) return
  if (previewLoading.value || previewError.value || !serverPreview.value || conflictCount.value > 0) {
    message.warning(previewError.value || '请等待服务端预检通过并处理冲突后再提交')
    return
  }
  if (!cfg.template_id) {
    message.warning('请选择设备型号模板')
    return
  }
  if (!cfg.prefix.trim()) {
    message.warning('请填写设备命名前缀')
    return
  }
  let tags: string[]
  try { tags = normalizeDeviceTags(cfg.tags) } catch (cause) {
    message.warning(cause instanceof Error ? cause.message : '标签格式不正确')
    return
  }
  saving.value = true
  try {
    const res = await api.batchCreateDevices(context.projectId, {
      tags,
      template_id: cfg.template_id,
      role: cfg.role || '',
      tier: cfg.tier || '',
      status: cfg.status,
      on_canvas: cfg.on_canvas,
      items: previewRows.value.map(({ idx: _idx, issue: _issue, ...rest }) => rest)
    })
    if (!isCurrent()) return
    await store.reloadProjectAll(context.projectId)
    if (!isCurrent()) return
    message.success(`成功批量创建 ${res.created_count} 台设备（已入画布 ${res.auto_placed_count} 台）`)
    emit('update:modelValue', false)
  } catch (e: any) {
    if (isCurrent()) message.error(e.message)
  } finally {
    if (isCurrent()) saving.value = false
  }
}
</script>

<style scoped>
.seq-row {
  display: flex;
  gap: 6px;
}
.opt-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 4px 2px;
}
.preview-summary {
  font-size: 12.5px;
  color: #334155;
}
.warn-txt {
  color: #dc2626;
  font-weight: 600;
}
.ok-txt {
  color: #16a34a;
}
</style>
