<template>
  <n-modal
    :show="show && active"
    preset="card"
    title="套用布局至当前视图"
    style="width: min(1120px, 96vw)"
    :mask-closable="false"
    @update:show="onModalVisibility"
  >
    <div class="transfer-body">
      <div class="transfer-notice">
        当前目标：<strong>{{ targetDevices.length }} 台设备</strong>。坐标预览与套用仅针对这些设备；当前筛选条件保留。
        <span>确认后可通过一次 Ctrl+Z 撤销。</span>
      </div>

      <section class="transfer-section">
        <h3>1. 选择源布局</h3>
        <n-radio-group data-testid="source-kind" :value="sourceKind" @update:value="setSourceKind">
          <n-radio-button value="layout">项目内已保存视图</n-radio-button>
          <n-radio-button value="template">导入布局模板</n-radio-button>
        </n-radio-group>
        <div v-if="sourceKind === 'layout'" class="source-row">
          <n-select
            data-testid="source-layout"
            :value="sourceLayoutId"
            :options="layoutOptions"
            :disabled="!layouts.length"
            filterable
            placeholder="请选择已保存的拓扑视图"
            @update:value="setSourceLayout"
          />
          <n-button data-testid="reload-source" :disabled="!sourceLayoutId" :loading="loading" @click="loadSourceDetail">重新读取</n-button>
        </div>
        <div v-else class="source-row">
          <input ref="fileInput" data-testid="template-file" type="file" accept=".ltopo-layout.json,.json,application/json" hidden @change="onTemplateFile" />
          <n-button data-testid="import-template" :loading="loading" @click="fileInput?.click()">选择 .ltopo-layout.json 文件</n-button>
          <span class="muted">{{ importedTemplate ? importedTemplate.name + ' · ' + sourceDevices.length + ' 个坐标槽位' : '最大 2 MB；仅接受通过校验的布局模板' }}</span>
        </div>
        <div v-if="sourceKind === 'layout' && !layouts.length" class="muted">当前项目尚无已保存视图，可先保存视图，或导入跨项目布局模板。</div>
      </section>

      <section class="transfer-section">
        <h3>2. 分区与落位方式</h3>
        <div class="configuration-grid">
          <label class="field">
            <span>分区匹配粒度</span>
            <n-select data-testid="partition" :value="partition" :options="partitionOptions" @update:value="setPartition" />
          </label>
          <label class="field mode-field">
            <span>落位模式</span>
            <n-select data-testid="placement-mode" :value="mode" :options="modeOptions" @update:value="setMode" />
          </label>
          <label class="field gap-field">
            <span>并排净间距（px）</span>
            <n-input-number data-testid="offset-gap" :value="gap" :min="0" :max="10000" :disabled="mode === 'in_place'" @update:value="setGap" />
          </label>
        </div>
        <div class="muted">原位镜像保留源坐标；右侧或下方并排按源布局包围盒整体偏移，默认净间距 220px。</div>
      </section>

      <n-alert v-if="errorText" data-testid="transfer-error" type="error" :show-icon="true">{{ errorText }}</n-alert>
      <n-spin :show="loading">
        <section class="transfer-section">
          <div class="section-heading">
            <h3>3. 匹配诊断与人工微调</h3>
            <n-button data-testid="reset-mapping" size="small" :disabled="!hasManualMapping" @click="resetMappings">恢复自动匹配</n-button>
          </div>
          <div v-if="plan" class="diagnostic" :class="{ caution: needsReview }" data-testid="diagnostic">
            <strong>{{ diagnosticTitle }}</strong>
            <span>{{ matchedBucketCount }}/{{ plan.buckets.length }} 个分区配对 · {{ plan.matches.length }}/{{ targetDevices.length }} 台设备落位 · 平均置信度 {{ percent(averageConfidence) }}</span>
            <span v-if="overflowCount">{{ overflowCount }} 台顺延补位</span>
            <span v-if="plan.emptySourceIds.length">{{ plan.emptySourceIds.length }} 个源槽位留空</span>
            <span v-if="plan.unmatchedTargetIds.length">{{ plan.unmatchedTargetIds.length }} 台目标保留当前坐标</span>
            <span v-if="plan.offset.x || plan.offset.y">整体偏移：X {{ coordinate(plan.offset.x) }} / Y {{ coordinate(plan.offset.y) }} px</span>
          </div>
          <div v-else-if="!loading && !errorText" class="empty-state" data-testid="empty-state">{{ emptyHint }}</div>
          <div v-if="sourceDevices.length && targetDevices.length" class="mapping-wrap">
            <table class="bucket-table">
              <thead><tr><th>目标分区</th><th>源分区配对（可重绑）</th><th>配对诊断</th></tr></thead>
              <tbody>
                <tr v-for="bucket in pagedBucketTargets" :key="bucket.key">
                  <td>{{ bucket.label }} <span class="muted">{{ bucket.devices.length }} 台</span></td>
                  <td>
                    <n-select
                      :data-testid="'bucket-' + bucket.key"
                      :value="bucketMapping[bucket.key] === undefined ? AUTO : bucketMapping[bucket.key] === null ? SKIP : bucketMapping[bucket.key]"
                      :options="bucketOptionsFor(bucket.key)"
                      size="small"
                      filterable
                      @update:value="(value: string) => rebindBucket(bucket.key, value)"
                    />
                  </td>
                  <td class="diagnosis-cell">{{ bucketMethod(bucket.key) }}</td>
                </tr>
              </tbody>
            </table>
            <n-pagination v-if="targetBuckets.length > PAGE_SIZE" v-model:page="bucketPage" data-testid="bucket-pagination" :item-count="targetBuckets.length" :page-size="PAGE_SIZE" simple />
            <div class="mapping-heading">设备槽位对照 · 下拉选择源槽位可人工重绑，共用设备同 ID 槽位固定。</div>
            <div class="device-table-scroll">
              <table class="device-table">
                <thead><tr><th>目标分区 / 设备</th><th>源参考设备与槽位（可重绑）</th><th>目标坐标</th><th>匹配置信度</th></tr></thead>
                <tbody>
                  <template v-for="bucket in pagedDeviceBuckets" :key="bucket.key">
                    <tr v-for="target in bucket.devices" :key="target.id" :data-testid="'match-' + target.id">
                      <td><span class="muted bucket-label">{{ bucket.label }}</span><strong>{{ target.hostname || target.id }}</strong></td>
                      <td>
                        <n-select
                          :data-testid="'node-' + target.id"
                          :value="nodeMapping[target.id] === undefined ? AUTO : nodeMapping[target.id] === null ? SKIP : nodeMapping[target.id]"
                          :options="nodeOptionsFor(target.id)"
                          :disabled="matchByTarget.get(target.id)?.kind === 'same_id'"
                          size="small"
                          filterable
                          @update:value="(value: string) => rebindNode(target.id, value)"
                        />
                      </td>
                      <td class="coordinate-cell">{{ matchByTarget.has(target.id) ? '(' + coordinate(matchByTarget.get(target.id)!.x) + ', ' + coordinate(matchByTarget.get(target.id)!.y) + ')' : '保留原位' }}</td>
                      <td>
                        <n-tag v-if="matchByTarget.has(target.id)" size="small" :type="matchTagType(target.id)">{{ matchStatus(target.id) }}</n-tag>
                        <span v-else class="muted">未套用</span>
                      </td>
                    </tr>
                  </template>
                </tbody>
              </table>
            </div>
            <n-pagination v-if="targetDevices.length > PAGE_SIZE" v-model:page="devicePage" data-testid="node-pagination" :item-count="targetDevices.length" :page-size="PAGE_SIZE" simple />
          </div>
          <ul v-if="plan?.warnings.length" class="warning-list" data-testid="transfer-warnings"><li v-for="(warning, index) in plan.warnings" :key="index">{{ warning }}</li></ul>
        </section>
      </n-spin>

      <section class="transfer-section">
        <h3>4. 同步选项</h3>
        <div class="checkbox-row">
          <n-checkbox :checked="true" disabled>设备槽位坐标（必选）</n-checkbox>
          <n-checkbox data-testid="copy-colors" v-model:checked="copyColors">节点自定义底色</n-checkbox>
          <n-checkbox data-testid="copy-display" v-model:checked="copyDisplayPrefs">节点与连线显示设置</n-checkbox>
          <n-checkbox data-testid="copy-viewport" v-model:checked="copyViewport" :disabled="mode !== 'in_place' || !sourceViewport">镜头视口</n-checkbox>
          <n-checkbox data-testid="copy-annotations" v-model:checked="copyAnnotations" :disabled="sourceKind === 'template' || !linkedAnnotationCount">克隆关联标注（{{ linkedAnnotationCount }}）</n-checkbox>
        </div>
        <div class="muted">显示设置包含节点风格、文字字段、分组框及路由配置；不会覆盖当前筛选。并排模式由画布聚焦目标设备；模板不携带项目标注。</div>
      </section>
      <section class="transfer-section template-export">
        <label class="field"><span>跨项目模板名称</span><n-input data-testid="template-name" v-model:value="templateName" placeholder="可选，默认使用源视图或当前目标布局名称" maxlength="120" /></label>
        <div class="export-actions">
          <n-button data-testid="export-source" :disabled="!sourceDevices.length || loading" @click="exportTemplate('source')">导出源布局模板</n-button>
          <n-button data-testid="export-target" :disabled="!targetDevices.length" @click="exportTemplate('target')">导出当前目标布局模板</n-button>
        </div>
        <n-alert v-if="exportError" data-testid="export-error" type="error">{{ exportError }}</n-alert>
        <div v-if="exportNotice" data-testid="export-notice" class="muted" role="status">{{ exportNotice }}</div>
      </section>
    </div>
    <template #footer>
      <div class="transfer-footer">
        <span class="muted">画布幽灵框仅作预览，确认后统一写入。</span>
        <div class="footer-actions">
          <n-button data-testid="cancel-transfer" @click="closeModal">取消</n-button>
          <n-button data-testid="apply-transfer" type="primary" :disabled="!canApply" :loading="applying" @click="applyTransfer">确认套用布局（{{ plan?.matches.length || 0 }} 台）</n-button>
        </div>
      </div>
    </template>
  </n-modal>
</template>

<script lang="ts">
import type { CanvasLayoutDetail } from '@/types/models'
import type { LayoutTransferTemplate, TransferOptions, TransferPlan } from '@/utils/canvas_layout_transfer'

export interface LayoutTransferApplyOptions extends TransferOptions {
  copyDisplayPrefs: boolean
  copyViewport: boolean
  copyAnnotations: boolean
}

export interface LayoutTransferApplyPayload {
  plan: TransferPlan
  sourceDetail?: CanvasLayoutDetail
  template?: LayoutTransferTemplate
  options: LayoutTransferApplyOptions
}
</script>

<script setup lang="ts">
import { computed, onBeforeUnmount, ref, shallowRef, watch } from 'vue'
import { NAlert, NButton, NCheckbox, NInput, NInputNumber, NModal, NPagination, NRadioButton, NRadioGroup, NSelect, NSpin, NTag } from 'naive-ui'
import { api } from '@/api/client'
import type { CanvasLayoutSummary, CanvasViewport, ProjectDevice, ProjectLink } from '@/types/models'
import { matchesCanvasFilter, normalizeCanvasFilterState } from '@/utils/canvas_filter'
import {
  buildLayoutTransfer, createLayoutTransferTemplate, getTransferBuckets, makeTransferDevices,
  parseLayoutTransferTemplate, serializeLayoutTransferTemplate, templateTransferDevices,
  type TransferMode, type TransferPartition
} from '@/utils/canvas_layout_transfer'

const props = withDefaults(defineProps<{
  show: boolean
  projectId: string
  layouts: CanvasLayoutSummary[]
  devices: ProjectDevice[]
  links: ProjectLink[]
  targetIds: string[]
  contextKey: string
  applying?: boolean
  currentPrefs?: Record<string, any> | null
  currentViewport?: CanvasViewport | null
}>(), { applying: false, currentPrefs: null, currentViewport: null })
const emit = defineEmits<{
  (event: 'update:show', value: boolean): void
  (event: 'preview', plan: TransferPlan | null): void
  (event: 'apply', payload: LayoutTransferApplyPayload): void
}>()

const AUTO = '__automatic__'
const SKIP = '__preserve__'
const MAX_TEMPLATE_BYTES = 2 * 1024 * 1024
const PAGE_SIZE = 50
const bucketPage = ref(1)
const devicePage = ref(1)
const active = ref(false)
const submitted = ref(false)
const loading = ref(false)
const sourceKind = ref<'layout' | 'template'>('layout')
const sourceLayoutId = ref<string | null>(null)
const sourceDetail = shallowRef<CanvasLayoutDetail | null>(null)
const importedTemplate = shallowRef<LayoutTransferTemplate | null>(null)
const partition = ref<TransferPartition>('region_room')
const mode = ref<TransferMode>('in_place')
const gap = ref(220)
const copyColors = ref(true)
const copyDisplayPrefs = ref(true)
const copyViewport = ref(true)
const copyAnnotations = ref(false)
const bucketMapping = ref<Record<string, string | null>>({})
const nodeMapping = ref<Record<string, string | null>>({})
const localError = ref('')
const exportNotice = ref('')
const exportError = ref('')
const templateName = ref('')
const fileInput = ref<HTMLInputElement | null>(null)
let requestToken = 0
let resetting = false
let sessionProjectId = ''
let sessionContextKey = ''

const partitionOptions = [
  { label: '区域 + 机房', value: 'region_room' }, { label: '仅按机房', value: 'room_only' },
  { label: '按网络层级', value: 'tier_only' }, { label: '全图单桶', value: 'global' }
]
const modeOptions = [
  { label: '原位镜像', value: 'in_place' }, { label: '源布局右侧并排', value: 'offset_right' },
  { label: '源布局下方并排', value: 'offset_bottom' }
]
const layoutOptions = computed(() => props.layouts.map((layout) => ({ value: layout.id, label: layout.name + '（' + (layout.visible_device_count ?? layout.device_count) + ' 台可见）' })))
const targetDevices = computed(() => {
  const ids = new Set(props.targetIds)
  return makeTransferDevices(props.devices.filter((device) => ids.has(device.id) && device.on_canvas), props.links)
})
const sourceDevices = computed(() => {
  if (sourceKind.value === 'template') return importedTemplate.value ? templateTransferDevices(importedTemplate.value) : []
  const detail = sourceDetail.value
  if (!detail) return []
  const positions = new Map(detail.positions.filter((position) => position.on_canvas).map((position) => [position.device_id, position]))
  const filter = normalizeCanvasFilterState(detail.prefs?.filter)
  const devices = props.devices.flatMap((device) => {
    const position = positions.get(device.id)
    if (!position) return []
    const savedDevice = { ...device, on_canvas: true, canvas_x: position.canvas_x, canvas_y: position.canvas_y, canvas_color: position.canvas_color }
    return matchesCanvasFilter(savedDevice, filter) ? [savedDevice] : []
  })
  return makeTransferDevices(devices, props.links)
})
const sourceBuckets = computed(() => getTransferBuckets(sourceDevices.value, partition.value))
const targetBuckets = computed(() => getTransferBuckets(targetDevices.value, partition.value))
const pagedBucketTargets = computed(() => targetBuckets.value.slice((bucketPage.value - 1) * PAGE_SIZE, bucketPage.value * PAGE_SIZE))
const pagedDeviceBuckets = computed(() => {
  let index = 0
  const start = (devicePage.value - 1) * PAGE_SIZE
  const end = devicePage.value * PAGE_SIZE
  return targetBuckets.value.flatMap((bucket) => {
    const devices = bucket.devices.filter(() => { const position = index++; return position >= start && position < end })
    return devices.length ? [{ ...bucket, devices }] : []
  })
})
const sourceNodeOptions = computed(() => sourceDevices.value.map((device) => ({ value: device.id, label: (device.hostname || device.id) + '（' + coordinate(device.x) + ', ' + coordinate(device.y) + '）' })))
const sourceBucketOptions = computed(() => sourceBuckets.value.map((bucket) => ({ value: bucket.key, label: bucket.label + '（' + bucket.devices.length + ' 台）' })))
const engineOptions = computed<TransferOptions>(() => ({
  partition: partition.value, mode: mode.value, gap: gap.value, copyColors: copyColors.value,
  bucketMapping: { ...bucketMapping.value }, nodeMapping: { ...nodeMapping.value }
}))
const planResult = computed(() => {
  if (!active.value || !props.show || props.projectId !== sessionProjectId || props.contextKey !== sessionContextKey || loading.value || !sourceDevices.value.length || !targetDevices.value.length) return { plan: null, error: '' }
  try { return { plan: buildLayoutTransfer(sourceDevices.value, targetDevices.value, engineOptions.value), error: '' } }
  catch (error) { return { plan: null, error: errorMessage(error, '布局匹配失败，请检查人工重绑。') } }
})
const plan = computed(() => planResult.value.plan)
const errorText = computed(() => localError.value || planResult.value.error)
const canApply = computed(() => active.value && props.show && !submitted.value && !props.applying && !loading.value && !errorText.value && !!plan.value?.matches.length)
const sourceViewport = computed(() => sourceKind.value === 'layout' ? sourceDetail.value?.viewport : importedTemplate.value?.viewport)
const matchByTarget = computed(() => new Map(plan.value?.matches.map((match) => [match.targetId, match]) || []))
const bucketPairByTarget = computed(() => new Map(plan.value?.buckets.map((bucket) => [bucket.targetKey, bucket]) || []))
const sourceById = computed(() => new Map(sourceDevices.value.map((device) => [device.id, device])))
const hasManualMapping = computed(() => !!Object.keys(bucketMapping.value).length || !!Object.keys(nodeMapping.value).length)
const matchedBucketCount = computed(() => plan.value?.buckets.filter((bucket) => bucket.sourceKey !== null).length || 0)
const overflowCount = computed(() => plan.value?.matches.filter((match) => match.kind === 'overflow').length || 0)
const averageConfidence = computed(() => plan.value?.matches.length ? plan.value.matches.reduce((total, match) => total + match.confidence, 0) / plan.value.matches.length : 0)
const needsReview = computed(() => !!(overflowCount.value || plan.value?.unmatchedTargetIds.length || plan.value?.emptySourceIds.length || plan.value?.warnings.length || (plan.value && averageConfidence.value < 0.8)))
const diagnosticTitle = computed(() => needsReview.value ? '已生成可套用布局，请核对差异与低置信度映射' : '同构匹配完成，设备已一对一落槽')
const emptyHint = computed(() => !targetDevices.value.length ? '当前没有可套用的已入图目标设备。' : sourceKind.value === 'template' && !importedTemplate.value ? '请选择布局模板，导入后自动生成预览。' : sourceDetail.value || importedTemplate.value ? '源布局中没有可见且仍存在的设备槽位。' : '请选择源视图，读取后自动生成预览。')
const linkedAnnotationCount = computed(() => {
  if (sourceKind.value !== 'layout' || !sourceDetail.value) return 0
  const mapped = new Set(plan.value?.matches.flatMap((match) => match.sourceId ? [match.sourceId] : []) || [])
  return sourceDetail.value.annotations.filter((annotation) => !!annotation.linked_device_id && mapped.has(annotation.linked_device_id)).length
})

function errorMessage(error: unknown, fallback: string) { return error instanceof Error && error.message ? error.message : fallback }
function coordinate(value: number) { return Number.isInteger(value) ? String(value) : value.toFixed(1) }
function percent(value: number) { return Math.round(Math.max(0, Math.min(1, value)) * 100) + '%' }
function clone<T>(value: T): T { return JSON.parse(JSON.stringify(value)) as T }
function resetMappings() { bucketMapping.value = {}; nodeMapping.value = {}; bucketPage.value = 1; devicePage.value = 1 }
function revoke() {
  requestToken += 1
  active.value = false
  loading.value = false
  emit('preview', null)
}
function closeModal() { revoke(); emit('update:show', false) }
function onModalVisibility(value: boolean) { if (!value) closeModal() }
function ownsRequest(token: number, projectId: string, contextKey: string) {
  return token === requestToken && active.value && props.show && props.projectId === projectId && props.contextKey === contextKey
}
function setSourceKind(value: string) { if (value === 'layout' || value === 'template') sourceKind.value = value }
function setSourceLayout(value: string | null) { sourceLayoutId.value = value }
function setPartition(value: TransferPartition) { partition.value = value; resetMappings() }
function setMode(value: TransferMode) { mode.value = value; copyViewport.value = value === 'in_place' }
function setGap(value: number | null) { if (value !== null && Number.isFinite(value)) gap.value = Math.min(10000, Math.max(0, value)) }

async function loadSourceDetail() {
  if (!active.value || !props.show || sourceKind.value !== 'layout' || !sourceLayoutId.value) return
  const token = ++requestToken
  const projectId = props.projectId
  const contextKey = props.contextKey
  const layoutId = sourceLayoutId.value
  sourceDetail.value = null
  localError.value = ''
  loading.value = true
  emit('preview', null)
  try {
    const detail = await api.getCanvasLayoutDetail(projectId, layoutId)
    if (!ownsRequest(token, projectId, contextKey) || sourceKind.value !== 'layout' || sourceLayoutId.value !== layoutId) return
    sourceDetail.value = detail
  } catch (error) {
    if (ownsRequest(token, projectId, contextKey)) localError.value = errorMessage(error, '读取源布局失败，请重试。')
  } finally {
    if (ownsRequest(token, projectId, contextKey)) loading.value = false
  }
}
async function onTemplateFile(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  input.value = ''
  if (!file || !active.value || !props.show) return
  sourceKind.value = 'template'
  const token = ++requestToken
  const projectId = props.projectId
  const contextKey = props.contextKey
  importedTemplate.value = null
  localError.value = ''
  loading.value = true
  resetMappings()
  emit('preview', null)
  try {
    if (file.size > MAX_TEMPLATE_BYTES) throw new Error('模板文件不能超过 2 MB。')
    const text = await file.text()
    if (!ownsRequest(token, projectId, contextKey) || sourceKind.value !== 'template') return
    const template = parseLayoutTransferTemplate(text)
    importedTemplate.value = template
    partition.value = template.partition
    copyAnnotations.value = false
    templateName.value = template.name
  } catch (error) {
    if (ownsRequest(token, projectId, contextKey)) localError.value = errorMessage(error, '模板文件无法读取或格式无效。')
  } finally {
    if (ownsRequest(token, projectId, contextKey)) loading.value = false
  }
}
function bucketOptionsFor(targetKey: string) {
  const pair = bucketPairByTarget.value.get(targetKey)
  return [
    { value: AUTO, label: '自动推荐：' + (pair?.sourceLabel || '尚未配对') },
    { value: SKIP, label: '不套用此分区，保留原位' },
    ...sourceBucketOptions.value
  ]
}
function nodeOptionsFor(targetId: string) {
  const match = matchByTarget.value.get(targetId)
  const source = match?.sourceId ? sourceById.value.get(match.sourceId) : null
  const autoLabel = source ? (source.hostname || source.id) + '（' + coordinate(source.x) + ', ' + coordinate(source.y) + '）' : match?.kind === 'overflow' ? '顺延补位' : '尚未匹配'
  return [
    { value: AUTO, label: '自动：' + autoLabel }, { value: SKIP, label: '保留当前坐标，不套用' },
    ...sourceNodeOptions.value
  ]
}
function rebindBucket(targetKey: string, value: string) {
  const next = { ...bucketMapping.value }
  const oldSource = bucketPairByTarget.value.get(targetKey)?.sourceKey
  if (value === AUTO) delete next[targetKey]
  else if (value === SKIP) next[targetKey] = null
  else {
    const occupied = Object.keys(next).find((key) => key !== targetKey && next[key] === value)
    if (occupied) next[occupied] = oldSource && oldSource !== value ? oldSource : null
    next[targetKey] = value
  }
  nodeMapping.value = {}
  bucketMapping.value = next
}
function rebindNode(targetId: string, value: string) {
  const next = { ...nodeMapping.value }
  const oldSource = matchByTarget.value.get(targetId)?.sourceId
  if (value === AUTO) delete next[targetId]
  else if (value === SKIP) next[targetId] = null
  else {
    const occupied = Object.keys(next).find((id) => id !== targetId && next[id] === value)
    if (occupied) next[occupied] = oldSource && oldSource !== value ? oldSource : null
    next[targetId] = value
  }
  nodeMapping.value = next
}
function bucketMethod(targetKey: string) {
  const pair = bucketPairByTarget.value.get(targetKey)
  if (!pair || pair.sourceKey === null) return '未配对 / 保留原位'
  const labels = { exact: '精确匹配', normalized: '平面词缀归一化', cardinality: '数量特征推荐', manual: '人工配对', unmatched: '未配对' }
  return labels[pair.method] + ' · ' + pair.sourceCount + '/' + pair.targetCount + ' 台 · ' + percent(pair.confidence)
}
function matchTagType(targetId: string) {
  const match = matchByTarget.value.get(targetId)
  return match?.kind === 'overflow' || (match && match.confidence < 0.7) ? 'warning' : match?.kind === 'manual' ? 'info' : 'success'
}
function matchStatus(targetId: string) {
  const match = matchByTarget.value.get(targetId)
  if (!match) return '未套用'
  if (match.kind === 'overflow') return '顺延补位'
  return (match.kind === 'same_id' ? '同 ID 锁定 · ' : match.kind === 'manual' ? '人工重绑 · ' : '') + percent(match.confidence)
}
function exportTemplate(which: 'source' | 'target') {
  if (!active.value || !props.show) return
  exportError.value = ''
  exportNotice.value = ''
  let url: string | null = null
  let anchor: HTMLAnchorElement | null = null
  try {
    const devices = which === 'source' ? sourceDevices.value : targetDevices.value
    if (!devices.length) return
    const prefs = which === 'source' ? sourceKind.value === 'template' ? importedTemplate.value?.prefs : sourceDetail.value?.prefs : props.currentPrefs
    const viewport = which === 'source' ? sourceViewport.value : props.currentViewport
    const name = templateName.value.trim() || (which === 'source' ? sourceDetail.value?.summary.name || importedTemplate.value?.name || '源布局模板' : '当前视图布局模板')
    const template = createLayoutTransferTemplate(devices, { name, partition: partition.value, prefs: prefs || undefined, viewport: viewport || undefined })
    const text = serializeLayoutTransferTemplate(template)
    const safeName = name.replace(/[<>:"\/\\|?*\u0000-\u001f]/g, '_').slice(0, 100) || '布局模板'
    url = URL.createObjectURL(new Blob([text], { type: 'application/json;charset=utf-8' }))
    anchor = document.createElement('a')
    anchor.href = url
    anchor.download = safeName + '.ltopo-layout.json'
    document.body.appendChild(anchor)
    anchor.click()
    exportNotice.value = '已导出「' + name + '」：' + devices.length + ' 个槽位，已移除项目设备标识、IP 和筛选条件。'
  } catch (error) { exportError.value = errorMessage(error, '模板导出失败，请重试。') }
  finally {
    anchor?.remove()
    // Allow the browser to consume the object URL before releasing it.
    if (url) { const downloadUrl = url; setTimeout(() => URL.revokeObjectURL(downloadUrl), 1000) }
  }
}
function applyTransfer() {
  if (!canApply.value || !plan.value) return
  submitted.value = true
  const payload: LayoutTransferApplyPayload = {
    plan: clone(plan.value),
    options: {
      ...clone(engineOptions.value), copyDisplayPrefs: copyDisplayPrefs.value,
      copyViewport: copyViewport.value && mode.value === 'in_place' && !!sourceViewport.value,
      copyAnnotations: copyAnnotations.value && sourceKind.value === 'layout' && linkedAnnotationCount.value > 0
    },
    ...(sourceKind.value === 'layout' && sourceDetail.value ? { sourceDetail: clone(sourceDetail.value) } : {}),
    ...(sourceKind.value === 'template' && importedTemplate.value ? { template: clone(importedTemplate.value) } : {})
  }
  emit('apply', payload)
  closeModal()
}

watch([sourceKind, sourceLayoutId], () => {
  if (resetting || !active.value) return
  requestToken += 1
  loading.value = false
  sourceDetail.value = null
  importedTemplate.value = null
  localError.value = ''
  exportNotice.value = ''
  copyAnnotations.value = false
  resetMappings()
  emit('preview', null)
  if (sourceKind.value === 'layout') void loadSourceDetail()
}, { flush: 'sync' })
watch(() => plan.value, (value) => emit('preview', value), { flush: 'sync' })
watch(() => [props.show, props.projectId, props.contextKey] as const, ([show, projectId, contextKey], previous) => {
  revoke()
  if (!show || !projectId) return
  if (previous?.[0] && (previous[1] !== projectId || previous[2] !== contextKey)) { emit('update:show', false); return }
  resetting = true
  sourceKind.value = props.layouts.length ? 'layout' : 'template'
  sourceLayoutId.value = props.layouts[0]?.id || null
  sourceDetail.value = null
  importedTemplate.value = null
  partition.value = 'region_room'
  mode.value = 'in_place'
  gap.value = 220
  copyColors.value = true
  copyDisplayPrefs.value = true
  copyViewport.value = true
  copyAnnotations.value = false
  localError.value = ''
  exportNotice.value = ''
  templateName.value = ''
  submitted.value = false
  resetMappings()
  resetting = false
  sessionProjectId = projectId
  sessionContextKey = contextKey
  exportError.value = ''
  active.value = true
  if (sourceKind.value === 'layout') void loadSourceDetail()
}, { immediate: true })
watch(() => JSON.stringify([...new Set(props.targetIds)].sort()), (current, previous) => {
  if (current !== previous && active.value) closeModal()
}, { flush: 'sync' })
watch(() => props.layouts.map((layout) => layout.id).join('\u0000'), () => {
  if (active.value && sourceKind.value === 'layout' && sourceLayoutId.value && !props.layouts.some((layout) => layout.id === sourceLayoutId.value)) sourceLayoutId.value = props.layouts[0]?.id || null
})
onBeforeUnmount(revoke)
</script>

<style scoped>
.transfer-body { display: flex; flex-direction: column; gap: 16px; max-height: min(76dvh, 860px); overflow-y: auto; }
.transfer-notice { padding: 10px 12px; border: 1px solid var(--n-divider-color, #e2e8f0); border-radius: 6px; font-size: 12px; }
.transfer-notice span { display: block; margin-top: 4px; }
.transfer-section { display: flex; flex-direction: column; gap: 10px; }
.transfer-section h3 { margin: 0; font-size: 13px; }
.transfer-section + .transfer-section { border-top: 1px solid var(--n-divider-color, #e2e8f0); padding-top: 14px; }
.source-row, .section-heading, .export-actions, .footer-actions, .transfer-footer { display: flex; align-items: center; gap: 10px; }
.source-row > .n-select { flex: 1; min-width: 180px; }
.section-heading, .transfer-footer { justify-content: space-between; }
.configuration-grid { display: grid; grid-template-columns: 1fr 1.2fr 160px; gap: 12px; }
.field { display: flex; flex-direction: column; gap: 6px; font-size: 12px; }
.field .n-input-number { width: 100%; }
.muted { color: var(--n-text-color-disabled, #64748b); font-size: 12px; }
.diagnostic { display: flex; flex-wrap: wrap; gap: 6px 14px; padding: 12px; border-left: 3px solid #22a06b; background: rgba(34, 160, 107, 0.07); font-size: 12px; }
.diagnostic strong { width: 100%; }
.diagnostic.caution { border-left-color: #d49a22; background: rgba(212, 154, 34, 0.08); }
.empty-state { padding: 22px 10px; text-align: center; color: var(--n-text-color-disabled, #64748b); }
.mapping-wrap { border: 1px solid var(--n-divider-color, #e2e8f0); border-radius: 6px; overflow: hidden; }
.bucket-table, .device-table { width: 100%; border-collapse: collapse; text-align: left; table-layout: fixed; font-size: 12px; }
th, td { padding: 9px 10px; border-bottom: 1px solid var(--n-divider-color, #e2e8f0); vertical-align: middle; }
th { font-weight: 600; background: rgba(148, 163, 184, 0.08); }
.bucket-table th:first-child { width: 26%; }
.bucket-table th:nth-child(2) { width: 45%; }
.device-table th:first-child { width: 24%; }
.device-table th:nth-child(2) { width: 43%; }
.device-table th:nth-child(3) { width: 17%; }
.device-table th:last-child { width: 16%; }
.mapping-heading { padding: 10px; font-size: 12px; font-weight: 600; }
.device-table-scroll { max-height: 320px; overflow: auto; }
.device-table { min-width: 760px; }
.device-table th { position: sticky; top: 0; z-index: 1; background: var(--n-color-modal, #f8fafc); }
.bucket-label { display: block; margin-bottom: 3px; }
.coordinate-cell { font-variant-numeric: tabular-nums; white-space: nowrap; }
.diagnosis-cell { overflow-wrap: anywhere; }
.warning-list { margin: 0; padding-left: 20px; color: #b78018; font-size: 12px; }
.checkbox-row { display: flex; flex-wrap: wrap; gap: 10px 18px; }
.template-export .field { max-width: 480px; }
.transfer-footer { flex-wrap: wrap; }
@media (max-width: 700px) {
  .configuration-grid { grid-template-columns: 1fr 1fr; }
  .gap-field { grid-column: 1 / -1; max-width: 220px; }
  .source-row, .export-actions { flex-wrap: wrap; }
  .source-row > .n-select { width: 100%; flex-basis: 100%; }
  .bucket-table th:first-child { width: 25%; }
  .bucket-table th:nth-child(2) { width: 48%; }
  .transfer-footer { align-items: flex-end; }
  .footer-actions { margin-left: auto; }
}
</style>
