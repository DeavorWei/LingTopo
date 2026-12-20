<template>
  <n-popover
    :show="show && !disabled"
    :disabled="disabled"
    trigger="click"
    placement="bottom-start"
    :width="420"
    style="max-width: calc(100vw - 32px)"
    @update:show="setShow"
  >
    <template #trigger>
      <slot name="trigger">
        <n-button size="tiny" secondary :disabled="disabled">
          <template #icon><LayoutGrid :size="13" /></template>
          排版与间距
        </n-button>
      </slot>
    </template>
    <div class="arrange-panel" data-testid="arrange-panel">
      <section class="arrange-section">
        <div class="section-heading">
          <span>设备定距</span><span class="section-hint">已选 {{ selectedCount }} 台 · 至少 2 台</span>
        </div>
        <div class="field-row">
          <span class="field-label">排列度量</span>
          <n-radio-group size="small" :disabled="!canSpace" :value="draft.spacingMode" data-testid="spacing-mode" @update:value="updatePref('spacingMode', $event)">
            <n-radio-button value="pitch">中心步长 Pitch</n-radio-button>
            <n-radio-button value="gap">视觉净距 Gap</n-radio-button>
          </n-radio-group>
        </div>
        <div class="check-row">
          <n-checkbox size="small" :disabled="!canSpace" :checked="draft.includeLabelBounds" data-testid="include-labels" @update:checked="updatePref('includeLabelBounds', $event)">计入文字包围盒</n-checkbox>
          <n-checkbox size="small" :disabled="!canSpace" :checked="draft.preventOverlap" data-testid="prevent-overlap" @update:checked="updatePref('preventOverlap', $event)">防重叠保底</n-checkbox>
        </div>
        <div class="field-row">
          <span class="field-label">基准锚点</span>
          <n-select size="small" :disabled="!canSpace" :value="draft.anchor" :options="anchorOptions" data-testid="anchor" @update:value="updatePref('anchor', $event)" />
          <span class="field-label">正交联动</span>
          <n-select size="small" :disabled="!canSpace" :value="draft.orthogonalAlign" :options="orthogonalOptions" data-testid="orthogonal-align" @update:value="updatePref('orthogonalAlign', $event)" />
        </div>
        <div class="preset-row">
          <n-button v-for="preset in presets" :key="preset.label" size="tiny" secondary :disabled="!canSpace" :type="draft.horizontalValue === preset.x && draft.verticalValue === preset.y ? 'primary' : 'default'" :data-testid="'preset-' + preset.key" @click="applyPreset(preset.x, preset.y)">{{ preset.label }} {{ preset.x }}×{{ preset.y }}</n-button>
        </div>
        <div v-for="axis in axes" :key="axis.key" class="axis-control">
          <div class="field-row">
            <label class="field-label" :for="'arrange-' + axis.key">{{ axis.label }}间距</label>
            <n-input-number :id="'arrange-' + axis.key" size="small" :value="draft[axis.field]" :min="spacingMin" :max="4096" :disabled="!canSpace" :data-testid="'spacing-' + axis.key" @update:value="onSpacingValue(axis.key, $event)"><template #suffix>px</template></n-input-number>
            <n-button size="small" type="primary" secondary :disabled="!canSpace" :data-testid="'arrange-' + axis.key" @click="arrange(axis.key)">立即{{ axis.label }}排列</n-button>
          </div>
          <div class="slider-row" :data-testid="'slider-wrap-' + axis.key" @keydown.capture="onSliderKeydown(axis.key, $event)" @focusout="onSliderFocusout">
            <n-slider :value="draft[axis.field]" :min="spacingMin" :max="4096" :step="1" :disabled="!canSpace" :data-testid="'slider-' + axis.key" :format-tooltip="formatPixels" @dragstart="onSliderDragstart(axis.key)" @update:value="onSpacingValue(axis.key, $event)" @dragend="onSliderDragend" />
          </div>
        </div>
        <div class="action-row">
          <span class="section-hint">间距吸取 · 恰好选择 2 台</span>
          <n-button size="tiny" :disabled="selectedCount !== 2" data-testid="sample-h" @click="sample('h')">吸取水平</n-button>
          <n-button size="tiny" :disabled="selectedCount !== 2" data-testid="sample-v" @click="sample('v')">吸取垂直</n-button>
        </div>
      </section>
      <section class="arrange-section">
        <div class="section-heading"><span>网格矩阵</span><span class="section-hint">至少 3 台设备</span></div>
        <div class="field-row">
          <label class="field-label" for="arrange-columns">每行列数</label>
          <div class="column-shortcuts">
            <n-button v-for="columns in [2, 3, 4, 6, 8]" :key="columns" size="tiny" :type="draft.gridColumns === columns ? 'primary' : 'default'" :disabled="!canGrid" :data-testid="'columns-' + columns" @click="updatePref('gridColumns', columns)">{{ columns }}</n-button>
          </div>
          <n-input-number id="arrange-columns" size="small" :value="draft.gridColumns" :min="1" :max="50" :precision="0" :disabled="!canGrid" data-testid="grid-columns" @update:value="updatePref('gridColumns', $event)" />
        </div>
        <div class="field-row">
          <span class="field-label">排序规则</span>
          <n-select size="small" :value="draft.gridOrderBy" :options="orderOptions" :disabled="!canGrid" data-testid="grid-order" @update:value="updatePref('gridOrderBy', $event)" />
          <span class="field-label">末行</span>
          <n-select size="small" :value="draft.gridLastRowAlign" :options="lastRowOptions" :disabled="!canGrid" data-testid="grid-last-row" @update:value="updatePref('gridLastRowAlign', $event)" />
        </div>
        <div v-if="hasCommonUplink" class="uplink-port-block">
          <div class="uplink-check-row">
            <n-checkbox size="small" :checked="draft.gridOrderByUplinkPort" data-testid="grid-order-uplink-port" @update:checked="updatePref('gridOrderByUplinkPort', $event)">基于端口序号排列</n-checkbox>
            <span v-if="uplinkList.length === 1 && activeUplink" class="section-hint uplink-hint" :title="activeUplink.hostname" data-testid="grid-uplink-hint">依据：{{ activeUplink.hostname }}</span>
          </div>
          <div v-if="uplinkList.length >= 2 && draft.gridOrderByUplinkPort" class="field-row">
            <span class="field-label">参考上行</span>
            <n-select size="small" :value="activeUplink?.deviceId ?? null" :options="uplinkOptions" data-testid="grid-uplink-select" @update:value="onUplinkSelect" />
          </div>
        </div>
        <n-button size="small" block :disabled="!canGrid" data-testid="grid" @click="applyGrid">应用网格矩阵排列</n-button>
      </section>
      <section class="arrange-section">
        <div class="section-heading"><span>机房 / 区域框</span><span class="section-hint">可用 {{ frameCount }} 个框 · 至少 2 个</span></div>
        <div class="field-row room-gaps">
          <label class="field-label" for="arrange-room-x">水平净距</label>
          <n-input-number id="arrange-room-x" size="small" :value="draft.roomGapX" :min="0" :max="4096" :disabled="!canFrames" data-testid="room-gap-x" @update:value="updatePref('roomGapX', $event)"><template #suffix>px</template></n-input-number>
          <label class="field-label" for="arrange-room-y">垂直净距</label>
          <n-input-number id="arrange-room-y" size="small" :value="draft.roomGapY" :min="0" :max="4096" :disabled="!canFrames" data-testid="room-gap-y" @update:value="updatePref('roomGapY', $event)"><template #suffix>px</template></n-input-number>
        </div>
        <div class="paired-actions">
          <n-button size="small" :disabled="!canFrames" data-testid="frames-h" @click="arrangeFrames('h')">水平排列框</n-button>
          <n-button size="small" :disabled="!canFrames" data-testid="frames-v" @click="arrangeFrames('v')">垂直排列框</n-button>
        </div>
        <n-button size="small" block :disabled="!canAlignBaselines" data-testid="baselines" @click="alignBaselines">跨机房同层基线对齐</n-button>
      </section>
      <div class="snap-row">
        <n-checkbox size="small" :checked="draft.snapToGrid" data-testid="snap-grid" @update:checked="updatePref('snapToGrid', $event)">拖拽吸附网格（16px）</n-checkbox>
        <span class="section-hint">Esc 取消预览</span>
      </div>
    </div>
  </n-popover>
</template>

<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { NButton, NCheckbox, NInputNumber, NPopover, NRadioButton, NRadioGroup, NSelect, NSlider } from 'naive-ui'
import { LayoutGrid } from 'lucide-vue-next'
import { normalizeCanvasArrangePrefs, type CanvasArrangePrefs } from '@/utils/canvas_theme'
import type { ArrangeUplinkCandidate } from '@/utils/canvas_arrange'

type Axis = 'h' | 'v'
type PreviewSource = 'pointer' | 'keyboard' | 'instant'
const props = defineProps<{
  modelValue: CanvasArrangePrefs
  show: boolean
  selectedCount: number
  frameCount: number
  canAlignBaselines: boolean
  disabled?: boolean
  uplinkCandidates?: ArrangeUplinkCandidate[]
  selectedUplinkId?: string
}>()
const emit = defineEmits<{
  'update:modelValue': [prefs: CanvasArrangePrefs]
  'update:show': [show: boolean]
  'update:selectedUplinkId': [deviceId: string]
  arrange: [axis: Axis]
  grid: []
  sample: [axis: Axis]
  frames: [axis: Axis]
  baselines: []
  previewStart: [axis: Axis]
  preview: [axis: Axis, value: number]
  previewEnd: [commit: boolean]
}>()
const draft = ref(normalizeCanvasArrangePrefs(props.modelValue))
const canSpace = computed(() => props.selectedCount >= 2)
const canGrid = computed(() => props.selectedCount >= 3)
const uplinkList = computed(() => props.uplinkCandidates ?? [])
const hasCommonUplink = computed(() => canGrid.value && uplinkList.value.length > 0)
const activeUplink = computed(() =>
  uplinkList.value.find((item) => item.deviceId === props.selectedUplinkId) || uplinkList.value[0] || null
)
const uplinkOptions = computed(() =>
  uplinkList.value.map((item) => {
    const kindLabel = item.linkKind === 'mgmt' ? '管理' : item.linkKind === 'mixed' ? '业务/管理' : '业务'
    const portRange = item.minPortName
      ? (item.minPortName === item.maxPortName ? item.minPortName : `${item.minPortName} ~ ${item.maxPortName}`)
      : ''
    return {
      label: `${item.hostname}（${kindLabel}${portRange ? ' · ' + portRange : ''}）`,
      value: item.deviceId
    }
  })
)
const canFrames = computed(() => props.frameCount >= 2)
const spacingMin = computed(() => draft.value.spacingMode === 'pitch' ? 1 : 0)
const axes = [
  { key: 'h', label: '水平', field: 'horizontalValue' },
  { key: 'v', label: '垂直', field: 'verticalValue' }
] as const
const presets = [
  { key: 'compact', label: '紧凑', x: 144, y: 96 },
  { key: 'standard', label: '标准', x: 192, y: 128 },
  { key: 'loose', label: '宽松', x: 256, y: 160 }
]
const anchorOptions = [{ label: '首端固定', value: 'start' }, { label: '中心对称', value: 'center' }, { label: '末端固定', value: 'end' }]
const orthogonalOptions = [{ label: '不联动', value: 'none' }, { label: '顶 / 左对齐', value: 'top' }, { label: '中心对齐', value: 'center' }]
const orderOptions = [{ label: '画布阅读顺序', value: 'canvas_reading' }, { label: '主机名自然序', value: 'hostname_natural' }, { label: '机柜 / U 位', value: 'cabinet_u' }, { label: '层级 / 高可用配对', value: 'tier_ha' }]
const lastRowOptions = [{ label: '居中', value: 'center' }, { label: '左对齐', value: 'left' }]
const spacingField = (axis: Axis) => axis === 'h' ? 'horizontalValue' : 'verticalValue'
const formatPixels = (value: number) => value + ' px'
let session: { axis: Axis; source: PreviewSource; original: number } | null = null
// A canceled native slider may keep reporting moves until its pointer/key is released.
let suppressUntilRelease = false

function publish(prefs: CanvasArrangePrefs) {
  draft.value = prefs
  emit('update:modelValue', { ...prefs })
}
function finishPreview(commit: boolean, restoreValue = true) {
  if (!session) return
  const current = session
  session = null
  if (!commit) {
    suppressUntilRelease = current.source !== 'instant'
    if (restoreValue) publish({ ...draft.value, [spacingField(current.axis)]: current.original })
  }
  emit('previewEnd', commit)
}
function beginPreview(axis: Axis, source: PreviewSource) {
  if (!canSpace.value || !props.show || suppressUntilRelease) return
  if (session?.axis === axis) return
  finishPreview(true)
  session = { axis, source, original: draft.value[spacingField(axis)] }
  emit('previewStart', axis)
}
function onSpacingValue(axis: Axis, value: number | number[] | null) {
  if (!canSpace.value || !props.show || suppressUntilRelease || typeof value !== 'number' || !Number.isFinite(value)) return
  beginPreview(axis, 'instant')
  if (!session) return
  const activeSession = session
  const prefs = normalizeCanvasArrangePrefs({ ...draft.value, [spacingField(axis)]: value })
  publish(prefs)
  emit('preview', axis, prefs[spacingField(axis)])
  // update:value also fires without dragstart (e.g. keyboard/input). Always close that transaction.
  if (activeSession.source === 'instant') void nextTick(() => { if (session === activeSession) finishPreview(true) })
}
function onSliderDragstart(axis: Axis) {
  suppressUntilRelease = false
  beginPreview(axis, 'pointer')
}
function onSliderDragend() {
  if (!suppressUntilRelease) finishPreview(true)
  suppressUntilRelease = false
}
function onSliderKeydown(axis: Axis, event: KeyboardEvent) {
  if (event.key.startsWith('Arrow')) {
    if (!event.repeat && !session) suppressUntilRelease = false
    beginPreview(axis, 'keyboard')
  }
}
function onKeyup(event: KeyboardEvent) {
  if (event.key.startsWith('Arrow')) {
    if (session?.source === 'keyboard') finishPreview(true)
    suppressUntilRelease = false
  }
}
function onSliderFocusout(event: FocusEvent) {
  if (!(event.currentTarget as HTMLElement).contains(event.relatedTarget as Node | null) && session?.source === 'keyboard') finishPreview(true)
}
function setShow(show: boolean) {
  if (show && props.disabled) return
  if (!show) finishPreview(false)
  emit('update:show', show)
}
function onEscape(event: KeyboardEvent) {
  if (props.show && event.key === 'Escape') {
    event.preventDefault()
    event.stopPropagation()
    setShow(false)
  }
}
function onInterrupted() { finishPreview(false) }
function onPointerReleased() {
  const activeSession = session
  // Run after Naive UI dispatches its final update/dragend on document.
  void nextTick(() => {
    if (activeSession && session === activeSession && activeSession.source === 'pointer') finishPreview(true)
    suppressUntilRelease = false
  })
}
function updatePref(key: keyof CanvasArrangePrefs, value: unknown) {
  if (value === null) return
  finishPreview(false)
  publish(normalizeCanvasArrangePrefs({ ...draft.value, [key]: value }))
}
function onUplinkSelect(value: string | null) {
  if (!value) return
  finishPreview(false)
  emit('update:selectedUplinkId', value)
}
function applyPreset(x: number, y: number) {
  finishPreview(false)
  publish({ ...draft.value, horizontalValue: x, verticalValue: y })
}
function arrange(axis: Axis) { if (canSpace.value) { finishPreview(true); emit('arrange', axis) } }
function sample(axis: Axis) { if (props.selectedCount === 2) { finishPreview(true); emit('sample', axis) } }
function applyGrid() { if (canGrid.value) { finishPreview(true); emit('grid') } }
function arrangeFrames(axis: Axis) { if (canFrames.value) { finishPreview(true); emit('frames', axis) } }
function alignBaselines() { if (props.canAlignBaselines) { finishPreview(true); emit('baselines') } }

watch(() => props.modelValue, (value) => {
  const next = normalizeCanvasArrangePrefs(value)
  const changed = (Object.keys(next) as Array<keyof CanvasArrangePrefs>).some((key) => next[key] !== draft.value[key])
  // A normal v-model echo keeps the transaction; loading another view cancels it.
  if (session && changed) finishPreview(false, false)
  draft.value = next
}, { deep: true })
// Process replacement preferences first when a view change also closes the panel/changes selection.
watch(() => props.show, (show) => { if (!show) finishPreview(false) }, { flush: 'post' })
watch(() => props.selectedCount, () => finishPreview(false), { flush: 'post' })
onMounted(() => {
  document.addEventListener('keydown', onEscape, true)
  document.addEventListener('keyup', onKeyup, true)
  window.addEventListener('blur', onInterrupted)
  window.addEventListener('mouseup', onPointerReleased)
  window.addEventListener('touchend', onPointerReleased)
  document.addEventListener('touchcancel', onInterrupted, true)
  document.addEventListener('pointercancel', onInterrupted, true)
})
onBeforeUnmount(() => {
  finishPreview(false)
  document.removeEventListener('keydown', onEscape, true)
  document.removeEventListener('keyup', onKeyup, true)
  window.removeEventListener('blur', onInterrupted)
  window.removeEventListener('mouseup', onPointerReleased)
  window.removeEventListener('touchend', onPointerReleased)
  document.removeEventListener('touchcancel', onInterrupted, true)
  document.removeEventListener('pointercancel', onInterrupted, true)
})
</script>

<style scoped>
.arrange-panel { display: flex; flex-direction: column; gap: 12px; max-height: min(720px, calc(100dvh - 130px)); overflow-y: auto; padding: 2px; }
.arrange-section { display: flex; flex-direction: column; gap: 9px; }
.arrange-section + .arrange-section { border-top: 1px solid var(--n-divider-color, #e2e8f0); padding-top: 12px; }
.section-heading, .field-row, .check-row, .action-row, .snap-row { display: flex; align-items: center; gap: 8px; }
.section-heading { justify-content: space-between; font-size: 12px; font-weight: 700; }
.section-hint { color: var(--lt-text-muted, #64748b); font-size: 11px; font-weight: 400; }
.field-label { flex-shrink: 0; font-size: 12px; }
.field-row > .n-select, .field-row > .n-input-number { flex: 1; min-width: 0; }
.preset-row { display: flex; gap: 6px; }
.preset-row > * { flex: 1; }
.axis-control { display: flex; flex-direction: column; gap: 4px; }
.slider-row { padding: 0 5px; }
.action-row { justify-content: flex-end; flex-wrap: wrap; }
.action-row > .section-hint { margin-right: auto; }
.column-shortcuts { display: flex; gap: 4px; }
.column-shortcuts .n-button { min-width: 25px; padding: 0 6px; }
.uplink-port-block { display: flex; flex-direction: column; gap: 6px; }
.uplink-check-row { display: flex; align-items: center; justify-content: space-between; gap: 8px; }
.uplink-hint { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; max-width: 210px; }
.paired-actions { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 8px; }
.snap-row { justify-content: space-between; border-top: 1px solid var(--n-divider-color, #e2e8f0); padding-top: 10px; }
@media (max-width: 480px) {
  .check-row, .room-gaps { flex-wrap: wrap; }
  .preset-row { gap: 3px; }
  .preset-row :deep(.n-button__content) { font-size: 11px; }
  .column-shortcuts { gap: 2px; }
  .section-heading { flex-wrap: wrap; gap: 2px; }
}
</style>
