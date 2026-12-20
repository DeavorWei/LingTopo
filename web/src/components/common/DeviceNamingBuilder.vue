<template>
  <div class="dnb-root">
    <div class="dnb-top-bar">
      <span class="dnb-label">自定义命名模板（同时用于导出文件名与图片顶部标题）</span>
      <div class="dnb-top-actions">
        <n-dropdown trigger="click" :options="presetOptions" @select="applyPreset">
          <n-button size="tiny" secondary>快捷预设 ▾</n-button>
        </n-dropdown>
        <n-button size="tiny" quaternary @click="clearTokens">清空</n-button>
      </div>
    </div>

    <!-- Visual Drag-and-Drop Token Input Box -->
    <div
      class="dnb-editor"
      :class="{ 'is-drag-over': isDraggingOverBox }"
      @dragover.prevent="onBoxDragOver"
      @dragleave="onBoxDragLeave"
      @drop.prevent="onDropAtSlot(slots.length - 1)"
    >
      <template v-for="(slot, idx) in slots" :key="`slot-${idx}`">
        <!-- Insertion indicator + inline free-text slot -->
        <div
          class="dnb-text-slot"
          :class="{ 'drop-active': dropSlotIndex === idx }"
          @dragover.prevent.stop="onSlotDragOver(idx)"
          @drop.prevent.stop="onDropAtSlot(idx)"
        >
          <span v-if="dropSlotIndex === idx" class="dnb-drop-caret" />
          <input
            :ref="(el) => setSlotInputRef(idx, el as HTMLInputElement | null)"
            type="text"
            class="dnb-inline-input"
            :value="slot.text"
            :size="Math.max(slot.text.length + 1, idx === slots.length - 1 && fieldChips.length === 0 ? 22 : 1)"
            :placeholder="idx === slots.length - 1 && fieldChips.length === 0 ? '将下方字段拖到此处，或直接输入文字…' : ''"
            @input="onSlotTextInput(idx, ($event.target as HTMLInputElement).value)"
            @keydown="onSlotKeyDown(idx, $event)"
          />
        </div>

        <!-- Draggable Field Chip -->
        <span
          v-if="idx < fieldChips.length"
          class="dnb-chip"
          :class="{ 'is-dragging': dragPayload?.source === 'chip' && dragPayload.chipIndex === idx }"
          draggable="true"
          :data-field-key="fieldChips[idx].key"
          @dragstart="onChipDragStart(idx, $event)"
          @dragend="onDragEnd"
          @dragover.prevent.stop="onChipDragOver(idx, $event)"
          @drop.prevent.stop="onChipDrop(idx, $event)"
        >
          <GripVertical :size="11" class="dnb-chip-grip" />
          <span class="dnb-chip-text">{{ fieldLabel(fieldChips[idx].key) }}</span>
          <button
            type="button"
            class="dnb-chip-remove"
            :aria-label="`移除 ${fieldLabel(fieldChips[idx].key)}`"
            @click.stop="removeChip(idx)"
          >
            <X :size="11" />
          </button>
        </span>
      </template>
    </div>

    <!-- Draggable / Clickable Device Field Palette -->
    <div class="dnb-palette">
      <div class="dnb-palette-row">
        <span class="dnb-palette-lbl">常用信息</span>
        <div class="dnb-palette-chips">
          <button
            v-for="f in commonFields"
            :key="f.key"
            type="button"
            class="dnb-source-chip"
            draggable="true"
            :data-source-field="f.key"
            :title="`拖拽到上方输入框，或点击追加「${f.label}」（示例：${f.sample}）`"
            @dragstart="onPaletteDragStart(f.key, $event)"
            @dragend="onDragEnd"
            @click="appendField(f.key)"
          >
            <GripVertical :size="11" class="dnb-src-grip" />
            <span>{{ f.label }}</span>
          </button>
        </div>
      </div>

      <div class="dnb-palette-row">
        <span class="dnb-palette-lbl">扩展信息</span>
        <div class="dnb-palette-chips">
          <button
            v-for="f in extraFields"
            :key="f.key"
            type="button"
            class="dnb-source-chip is-secondary"
            draggable="true"
            :data-source-field="f.key"
            :title="`拖拽到上方输入框，或点击追加「${f.label}」（示例：${f.sample}）`"
            @dragstart="onPaletteDragStart(f.key, $event)"
            @dragend="onDragEnd"
            @click="appendField(f.key)"
          >
            <GripVertical :size="11" class="dnb-src-grip" />
            <span>{{ f.label }}</span>
          </button>
        </div>
      </div>

      <div class="dnb-palette-row">
        <span class="dnb-palette-lbl">快捷分隔</span>
        <div class="dnb-palette-chips">
          <button
            v-for="sep in quickSeparators"
            :key="sep.label"
            type="button"
            class="dnb-sep-btn"
            @click="appendSeparator(sep.value)"
          >
            {{ sep.label }}
          </button>
          <span class="dnb-hint">提示：字段可直接拖入输入框指定位置、框内拖拽排序，或单击快速追加</span>
        </div>
      </div>
    </div>

    <!-- Real-time Preview -->
    <div class="dnb-preview">
      <div class="dnb-preview-title">实时命名预览</div>
      <div v-for="(item, idx) in previewItems" :key="idx" class="dnb-preview-row">
        <span class="dnb-preview-tag">示例 {{ idx + 1 }}</span>
        <span class="dnb-preview-main mono" :title="item.title">{{ item.title }}</span>
        <span class="dnb-preview-arrow">→</span>
        <span class="dnb-preview-file mono" :title="item.filename">{{ item.filename }}</span>
      </div>
    </div>
  </div>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { NButton, NDropdown } from 'naive-ui'
import { GripVertical, X } from 'lucide-vue-next'
import type { ProjectDevice } from '@/types/models'
import {
  DEVICE_NAMING_FIELDS,
  DEVICE_NAMING_FIELD_MAP,
  NAMING_PRESETS,
  createTokenId,
  instantiateNamingPreset,
  renderDeviceNaming,
  type DeviceNamingFieldKey,
  type NamingToken,
  type PortPanelExportFormat
} from '@/utils/port_panel_naming'
import type { OobPortExportMode } from '@/utils/port_panel_layout'

const props = withDefaults(
  defineProps<{
    modelValue: NamingToken[]
    previewDevices?: ProjectDevice[]
    format?: PortPanelExportFormat
    oobMode?: OobPortExportMode
  }>(),
  {
    previewDevices: () => [],
    format: 'png2x',
    oobMode: 'hide'
  }
)

const emit = defineEmits<{
  (e: 'update:modelValue', tokens: NamingToken[]): void
}>()

const commonFields = DEVICE_NAMING_FIELDS.filter((f) => f.group === 'common')
const extraFields = DEVICE_NAMING_FIELDS.filter((f) => f.group === 'extra')
const quickSeparators = [
  { label: '_', value: '_' },
  { label: '-', value: '-' },
  { label: '空格', value: ' ' },
  { label: '·', value: '·' }
]
const presetOptions = NAMING_PRESETS.map((p) => ({ label: p.label, key: p.id }))

interface FieldChipItem {
  id: string
  key: DeviceNamingFieldKey
}
interface TextSlotItem {
  text: string
}

/**
 * Normalizes any flat NamingToken[] into interleaved [slot0, chip0, slot1, chip1, ..., slotN].
 * This guarantees users can always click or drop between any two chips cleanly.
 */
const normalized = computed<{ slots: TextSlotItem[]; chips: FieldChipItem[] }>(() => {
  const slots: TextSlotItem[] = [{ text: '' }]
  const chips: FieldChipItem[] = []
  for (const tok of props.modelValue || []) {
    if (tok.kind === 'field') {
      chips.push({ id: tok.id, key: tok.key })
      slots.push({ text: '' })
    } else if (tok.value) {
      slots[slots.length - 1].text += tok.value
    }
  }
  return { slots, chips }
})

const slots = computed(() => normalized.value.slots)
const fieldChips = computed(() => normalized.value.chips)

function emitFromInterleaved(nextSlots: TextSlotItem[], nextChips: FieldChipItem[]) {
  const out: NamingToken[] = []
  for (let i = 0; i < nextSlots.length; i++) {
    if (nextSlots[i].text) {
      out.push({ id: createTokenId('txt'), kind: 'text', value: nextSlots[i].text })
    }
    if (i < nextChips.length) {
      out.push({ id: nextChips[i].id, kind: 'field', key: nextChips[i].key })
    }
  }
  emit('update:modelValue', out)
}

function fieldLabel(key: DeviceNamingFieldKey): string {
  return DEVICE_NAMING_FIELD_MAP[key]?.label || key
}

const slotInputRefs = new Map<number, HTMLInputElement>()
function setSlotInputRef(idx: number, el: HTMLInputElement | null) {
  if (el) slotInputRefs.set(idx, el)
  else slotInputRefs.delete(idx)
}

function onSlotTextInput(slotIdx: number, val: string) {
  const nextSlots = slots.value.map((s) => ({ ...s }))
  nextSlots[slotIdx].text = val
  emitFromInterleaved(nextSlots, [...fieldChips.value])
}

function onSlotKeyDown(slotIdx: number, ev: KeyboardEvent) {
  const input = ev.target as HTMLInputElement
  if (ev.key === 'Backspace' && input.selectionStart === 0 && input.selectionEnd === 0 && slotIdx > 0) {
    ev.preventDefault()
    removeChip(slotIdx - 1)
  }
}

function insertFieldAtSlot(key: DeviceNamingFieldKey, slotIdx: number) {
  const nextSlots = slots.value.map((s) => ({ ...s }))
  const nextChips = [...fieldChips.value]
  const clampedIdx = Math.max(0, Math.min(slotIdx, nextChips.length))

  // Split the target slot; auto-insert '_' when placed directly adjacent to another chip with no separator.
  const existingText = nextSlots[clampedIdx].text
  let leftText = existingText
  let rightText = ''
  if (clampedIdx > 0 && !leftText) {
    leftText = '_'
  }
  if (clampedIdx < nextChips.length && !existingText) {
    rightText = '_'
  }

  nextSlots[clampedIdx].text = leftText
  nextSlots.splice(clampedIdx + 1, 0, { text: rightText })
  nextChips.splice(clampedIdx, 0, { id: createTokenId('fld'), key })
  emitFromInterleaved(nextSlots, nextChips)
}

function moveChipToSlot(fromChipIdx: number, targetSlotIdx: number) {
  if (fromChipIdx < 0 || fromChipIdx >= fieldChips.value.length) return
  if (targetSlotIdx === fromChipIdx || targetSlotIdx === fromChipIdx + 1) return

  const nextSlots = slots.value.map((s) => ({ ...s }))
  const nextChips = [...fieldChips.value]
  const [moved] = nextChips.splice(fromChipIdx, 1)

  // Merge adjacent slots around the removed chip without duplicating identical separators
  const left = nextSlots[fromChipIdx].text
  const right = nextSlots[fromChipIdx + 1].text
  const merged = left && right && left === right ? left : left || right
  nextSlots.splice(fromChipIdx, 2, { text: merged })

  const insertIdx = targetSlotIdx > fromChipIdx ? targetSlotIdx - 1 : targetSlotIdx
  const clamped = Math.max(0, Math.min(insertIdx, nextChips.length))
  const curText = nextSlots[clamped].text
  nextSlots[clamped].text = clamped > 0 && !curText ? '_' : curText
  nextSlots.splice(clamped + 1, 0, { text: clamped < nextChips.length && !curText ? '_' : '' })
  nextChips.splice(clamped, 0, moved)

  emitFromInterleaved(nextSlots, nextChips)
}

function removeChip(chipIdx: number) {
  if (chipIdx < 0 || chipIdx >= fieldChips.value.length) return
  const nextSlots = slots.value.map((s) => ({ ...s }))
  const nextChips = [...fieldChips.value]
  nextChips.splice(chipIdx, 1)
  const left = nextSlots[chipIdx].text
  const right = nextSlots[chipIdx + 1].text
  let merged = ''
  if (chipIdx > 0 && chipIdx < nextChips.length) {
    merged = left || right
  } else if (chipIdx === 0) {
    merged = right && /^[_-\s·]+$/.test(right) ? '' : right
  } else {
    merged = left && /^[_-\s·]+$/.test(left) ? '' : left
  }
  nextSlots.splice(chipIdx, 2, { text: merged })
  emitFromInterleaved(nextSlots, nextChips)
}

function appendField(key: DeviceNamingFieldKey) {
  insertFieldAtSlot(key, fieldChips.value.length)
}

function appendSeparator(sep: string) {
  const nextSlots = slots.value.map((s) => ({ ...s }))
  nextSlots[nextSlots.length - 1].text += sep
  emitFromInterleaved(nextSlots, [...fieldChips.value])
}

function applyPreset(presetId: string) {
  emit('update:modelValue', instantiateNamingPreset(presetId))
}

function clearTokens() {
  emit('update:modelValue', [])
}

// --- Native HTML5 Drag & Drop ---
type DragPayload =
  | { source: 'palette'; key: DeviceNamingFieldKey }
  | { source: 'chip'; chipIndex: number }

const dragPayload = ref<DragPayload | null>(null)
const isDraggingOverBox = ref(false)
const dropSlotIndex = ref<number | null>(null)

function onPaletteDragStart(key: DeviceNamingFieldKey, ev: DragEvent) {
  dragPayload.value = { source: 'palette', key }
  ev.dataTransfer?.setData('application/x-lingtopo-field', key)
  ev.dataTransfer?.setData('text/plain', key)
  if (ev.dataTransfer) ev.dataTransfer.effectAllowed = 'copy'
}

function onChipDragStart(chipIndex: number, ev: DragEvent) {
  dragPayload.value = { source: 'chip', chipIndex }
  ev.dataTransfer?.setData('application/x-lingtopo-chip', String(chipIndex))
  if (ev.dataTransfer) ev.dataTransfer.effectAllowed = 'move'
}

function onDragEnd() {
  dragPayload.value = null
  isDraggingOverBox.value = false
  dropSlotIndex.value = null
}

function onBoxDragOver() {
  isDraggingOverBox.value = true
  if (dropSlotIndex.value === null) {
    dropSlotIndex.value = slots.value.length - 1
  }
}

function onBoxDragLeave(ev: DragEvent) {
  const current = ev.currentTarget as HTMLElement | null
  const related = ev.relatedTarget as Node | null
  if (current && related && current.contains(related)) return
  isDraggingOverBox.value = false
  dropSlotIndex.value = null
}

function onSlotDragOver(slotIdx: number) {
  isDraggingOverBox.value = true
  dropSlotIndex.value = slotIdx
}

function onChipDragOver(chipIdx: number, ev: DragEvent) {
  isDraggingOverBox.value = true
  const rect = (ev.currentTarget as HTMLElement)?.getBoundingClientRect()
  const isRightHalf = rect ? ev.clientX > rect.left + rect.width / 2 : false
  dropSlotIndex.value = isRightHalf ? chipIdx + 1 : chipIdx
}

function onChipDrop(chipIdx: number, ev: DragEvent) {
  const rect = (ev.currentTarget as HTMLElement)?.getBoundingClientRect()
  const isRightHalf = rect ? ev.clientX > rect.left + rect.width / 2 : false
  onDropAtSlot(isRightHalf ? chipIdx + 1 : chipIdx, ev)
}

function onDropAtSlot(slotIdx: number, ev?: DragEvent) {
  let payload = dragPayload.value
  if (!payload && ev?.dataTransfer) {
    const fieldKey = ev.dataTransfer.getData('application/x-lingtopo-field') as DeviceNamingFieldKey
    const chipIdxStr = ev.dataTransfer.getData('application/x-lingtopo-chip')
    if (fieldKey && fieldKey in DEVICE_NAMING_FIELD_MAP) {
      payload = { source: 'palette', key: fieldKey }
    } else if (chipIdxStr !== '' && Number.isFinite(Number(chipIdxStr))) {
      payload = { source: 'chip', chipIndex: Number(chipIdxStr) }
    }
  }
  onDragEnd()
  if (!payload) return
  if (payload.source === 'palette') {
    insertFieldAtSlot(payload.key, slotIdx)
  } else {
    moveChipToSlot(payload.chipIndex, slotIdx)
  }
}

const fallbackSampleDevice: ProjectDevice = {
  id: 'sample_1',
  hostname: 'SW-CORE-01',
  template_id: 'tpl_sample',
  vendor: 'Huawei',
  category: 'Switch',
  form_factor: 'fixed',
  model: 'CE6820H-48S6CQ',
  role: '核心交换机',
  tier: '核心',
  status: 'new',
  serial_no: 'SN20260001',
  region: '核心区',
  room: 'A1机房',
  cabinet: 'C01',
  u_start: 10,
  u_height: 1,
  u_range_text: 'U10',
  mgmt_ip: '10.0.0.10',
  chassis_ready: true,
  on_canvas: true,
  canvas_x: 0,
  canvas_y: 0,
  remark: '',
  total_ports: 54,
  used_ports: 14,
  cards_summary: '',
  chassis_cards: [],
  lpu_slots: [],
  u_conflict: false,
  u_conflict_detail: '',
  created_at: '',
  updated_at: ''
}

const previewItems = computed(() => {
  const ext = props.format === 'svg' ? 'svg' : 'png'
  const list = props.previewDevices.length > 0 ? props.previewDevices.slice(0, 2) : [fallbackSampleDevice]
  return list.map((dev) => {
    const res = renderDeviceNaming(props.modelValue, dev)
    const fileBase = `${res.filenameStem}.${ext}`
    return {
      title: res.title,
      filename: props.oobMode === 'separate' ? `${fileBase}  /  ${res.filenameStem}_管理口.${ext}` : fileBase
    }
  })
})
</script>

<style scoped>
.dnb-root {
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.dnb-top-bar {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
}
.dnb-label {
  font-size: 12.5px;
  font-weight: 700;
  color: #0f172a;
}
.dnb-top-actions {
  display: flex;
  align-items: center;
  gap: 6px;
}
.dnb-editor {
  min-height: 44px;
  padding: 6px 8px;
  border: 1.5px solid #cbd5e1;
  border-radius: 8px;
  background: #ffffff;
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 2px;
  transition: border-color 0.15s ease, box-shadow 0.15s ease, background-color 0.15s ease;
}
.dnb-editor:focus-within {
  border-color: #2563eb;
  box-shadow: 0 0 0 2px rgba(37, 99, 235, 0.14);
}
.dnb-editor.is-drag-over {
  border-color: #2563eb;
  background: #eff6ff;
  border-style: dashed;
}
.dnb-text-slot {
  display: inline-flex;
  align-items: center;
  position: relative;
  min-height: 26px;
}
.dnb-drop-caret {
  display: inline-block;
  width: 2.5px;
  height: 22px;
  background: #2563eb;
  border-radius: 2px;
  margin: 0 2px;
}
.dnb-inline-input {
  border: none;
  outline: none;
  background: transparent;
  font-size: 13px;
  color: #0f172a;
  font-family: var(--lt-font);
  padding: 2px 3px;
  min-width: 14px;
}
.dnb-inline-input::placeholder {
  color: #94a3b8;
  font-size: 12px;
}
.dnb-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  height: 25px;
  padding: 0 6px 0 5px;
  border-radius: 6px;
  background: #dbeafe;
  border: 1px solid #93c5fd;
  color: #1e40af;
  font-size: 12px;
  font-weight: 600;
  cursor: grab;
  user-select: none;
}
.dnb-chip:active {
  cursor: grabbing;
}
.dnb-chip.is-dragging {
  opacity: 0.45;
}
.dnb-chip-grip {
  color: #60a5fa;
  flex-shrink: 0;
}
.dnb-chip-remove {
  border: none;
  background: transparent;
  color: #3b82f6;
  cursor: pointer;
  padding: 1px;
  display: inline-flex;
  align-items: center;
  border-radius: 3px;
}
.dnb-chip-remove:hover {
  background: #bfdbfe;
  color: #1d4ed8;
}
.dnb-palette {
  background: #f8fafc;
  border: 1px solid #e2e8f0;
  border-radius: 8px;
  padding: 8px 10px;
  display: flex;
  flex-direction: column;
  gap: 7px;
}
.dnb-palette-row {
  display: flex;
  align-items: flex-start;
  gap: 8px;
}
.dnb-palette-lbl {
  font-size: 11.5px;
  color: #64748b;
  font-weight: 600;
  width: 54px;
  flex-shrink: 0;
  line-height: 24px;
}
.dnb-palette-chips {
  display: flex;
  flex-wrap: wrap;
  align-items: center;
  gap: 6px;
  flex: 1;
}
.dnb-source-chip {
  display: inline-flex;
  align-items: center;
  gap: 3px;
  height: 24px;
  padding: 0 8px 0 5px;
  border-radius: 6px;
  border: 1px solid #cbd5e1;
  background: #ffffff;
  color: #1e293b;
  font-size: 12px;
  font-weight: 500;
  cursor: grab;
  transition: border-color 0.14s ease, background-color 0.14s ease, color 0.14s ease;
}
.dnb-source-chip:hover {
  border-color: #2563eb;
  background: #eff6ff;
  color: #1d4ed8;
}
.dnb-source-chip.is-secondary {
  color: #475569;
  background: #f8fafc;
}
.dnb-src-grip {
  color: #94a3b8;
}
.dnb-sep-btn {
  height: 22px;
  padding: 0 8px;
  border-radius: 4px;
  border: 1px solid #cbd5e1;
  background: #ffffff;
  color: #334155;
  font-size: 11.5px;
  cursor: pointer;
}
.dnb-sep-btn:hover {
  border-color: #2563eb;
  color: #1d4ed8;
}
.dnb-hint {
  font-size: 11px;
  color: #64748b;
  margin-left: 4px;
}
.dnb-preview {
  background: #f1f5f9;
  border: 1px solid #e2e8f0;
  border-radius: 6px;
  padding: 7px 10px;
  display: flex;
  flex-direction: column;
  gap: 4px;
}
.dnb-preview-title {
  font-size: 11px;
  font-weight: 700;
  color: #475569;
}
.dnb-preview-row {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 12px;
  min-width: 0;
}
.dnb-preview-tag {
  font-size: 10.5px;
  color: #64748b;
  background: #e2e8f0;
  padding: 0 5px;
  border-radius: 3px;
  flex-shrink: 0;
}
.dnb-preview-main {
  color: #0f172a;
  font-weight: 600;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
.dnb-preview-arrow {
  color: #94a3b8;
  flex-shrink: 0;
}
.dnb-preview-file {
  color: #2563eb;
  overflow: hidden;
  text-overflow: ellipsis;
  white-space: nowrap;
}
</style>
