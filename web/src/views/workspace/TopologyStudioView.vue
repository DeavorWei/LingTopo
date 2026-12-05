<template>
  <div class="topo-studio">
    <!-- Left Palette (240px; auto-collapsed on <1440px when port panel opens) -->
    <aside v-show="!isPaletteAutoCollapsed" class="left-palette">
      <div class="palette-tabs-bar">
        <button class="seg-tab" :class="{ active: leftTab === 'templates' }" @click="leftTab = 'templates'">
          机型库
        </button>
        <button class="seg-tab" :class="{ active: leftTab === 'pending' }" @click="leftTab = 'pending'">
          待入图 ({{ offCanvasDevices.length }})
        </button>
      </div>

      <!-- Tab 1: Templates Library (All 7 Categories + Orthogonal Form Factor) -->
      <div v-if="leftTab === 'templates'" class="palette-inner">
        <n-input v-model:value="paletteSearch" size="small" clearable placeholder="搜索型号、厂商...">
          <template #prefix><Search :size="13" class="text-muted" /></template>
        </n-input>

        <div class="ff-filter-row">
          <button
            v-for="ff in formFactorPills"
            :key="ff.value"
            class="ff-pill"
            :class="{ active: paletteFormFactor === ff.value }"
            @click="paletteFormFactor = ff.value"
          >
            {{ ff.label }}
          </button>
        </div>

        <div class="cat-filter-row">
          <button
            v-for="cat in paletteCategories"
            :key="cat.value"
            class="cat-pill"
            :class="{ active: paletteCategory === cat.value }"
            @click="paletteCategory = cat.value"
          >
            {{ cat.label }}
          </button>
        </div>

        <div ref="tplListRef" class="tpl-list" @scroll="onPaletteListScroll">
          <div
            v-for="tpl in visiblePaletteTemplates"
            :key="tpl.id"
            class="tpl-card"
            :class="`cat-border-${tpl.category.toLowerCase()}`"
            draggable="true"
            title="拖拽至画布或双击快速添加"
            @dragstart="(e) => onDragStartTemplate(e, tpl)"
            @dblclick="$emit('create-from-template', { template: tpl, x: 0, y: 0, onCanvas: true, autoSpot: true })"
          >
            <div class="tpl-row1">
              <div style="display: flex; align-items: center; gap: 4px">
                <span class="cat-chip" :class="tpl.category.toLowerCase()">{{ tpl.category }}</span>
                <span v-if="tpl.form_factor === 'chassis'" class="ff-mini-badge">框式</span>
              </div>
              <div class="tpl-right-meta">
                <span class="u-chip tabular-nums">{{ tpl.u_height }}U · {{ tpl.total_ports }}口</span>
                <button
                  class="tpl-quick-add"
                  title="快速添加到画布"
                  @click.stop="$emit('create-from-template', { template: tpl, x: 0, y: 0, onCanvas: true, autoSpot: true })"
                >
                  +
                </button>
              </div>
            </div>
            <div class="tpl-model mono">{{ tpl.model }}</div>
            <div class="tpl-desc">{{ tpl.display_name || tpl.vendor }}</div>
          </div>
          <div v-if="visiblePaletteTemplates.length < filteredPaletteTemplates.length" class="tpl-load-more">
            <span class="tabular-nums">
              已显示 {{ visiblePaletteTemplates.length }} / {{ filteredPaletteTemplates.length }} 款机型
            </span>
            <button type="button" class="tpl-load-more-btn" @click="loadMorePaletteTemplates">
              加载更多
            </button>
          </div>
        </div>

        <div class="palette-footer">
          <n-button size="small" type="primary" secondary block @click="$emit('batch-create')">
            <template #icon><Plus :size="14" /></template>
            批量规则创建设备
          </n-button>
          <n-button size="small" dashed block @click="$emit('open-device-center')">
            <template #icon><Plus :size="14" /></template>
            去设备中心新增自定义机型
          </n-button>
        </div>
      </div>

      <!-- Tab 2: Pending On-Canvas Pool (All Form Factors) -->
      <div v-else class="palette-inner">
        <div class="pending-top-actions">
          <n-button type="primary" size="small" style="flex: 1" @click="$emit('create-device')">
            <template #icon><Plus :size="14" /></template>
            新增设备
          </n-button>
          <n-button
            size="small"
            secondary
            type="success"
            :disabled="placeableOffCanvasDevices.length === 0"
            :loading="placingAll"
            @click="placeAllReadyToCanvas"
          >
            {{ hasPendingFilters ? '筛选入图' : '一键全入图' }} ({{ placeableOffCanvasDevices.length }})
          </n-button>
        </div>

        <div class="pending-filters">
          <n-input v-model:value="pendingSearch" size="small" clearable placeholder="搜索主机 / 型号 / IP / 标签...">
            <template #prefix><Search :size="13" class="text-muted" /></template>
          </n-input>
          <DeviceTagFilter v-model="pendingTags" v-model:mode="pendingTagMode" :options="tagOptions" style="width: 100%" />
          <div class="pending-filter-stat">
            <span>匹配 {{ filteredOffCanvasDevices.length }} / {{ offCanvasDevices.length }} 台</span>
            <n-button v-if="hasPendingFilters" text size="tiny" @click="resetPendingFilters">重置</n-button>
          </div>
        </div>

        <div class="tpl-list" style="margin-top: 8px">
          <div v-if="filteredOffCanvasDevices.length === 0" class="empty-chassis">
            {{ offCanvasDevices.length === 0 ? '所有设备均已入拓扑画布' : '无匹配待入图设备' }}
          </div>
          <div
            v-for="cd in filteredOffCanvasDevices"
            :key="cd.id"
            class="tpl-card"
            :class="[cd.form_factor === 'chassis' ? 'cat-border-chassis' : `cat-border-${cd.category.toLowerCase()}`, { locked: cd.form_factor === 'chassis' && !cd.chassis_ready }]"
            :draggable="cd.form_factor !== 'chassis' || cd.chassis_ready"
            @dragstart="(e) => onDragStartExistingDevice(e, cd)"
          >
            <div class="tpl-row1">
              <strong class="chassis-host">{{ cd.hostname }}</strong>
              <n-tag v-if="cd.form_factor === 'chassis' && !cd.chassis_ready" type="warning" size="tiny" :bordered="false">待配板卡</n-tag>
              <n-tag v-else type="info" size="tiny" :bordered="false">待入画布</n-tag>
            </div>
            <div class="tpl-desc">{{ cd.category }} · {{ cd.model }} · {{ cd.total_ports }}口</div>
            <DeviceTagBadges v-if="cd.tags?.length" :tags="cd.tags" :max="2" />
            <div class="chassis-btns">
              <n-button
                v-if="cd.form_factor === 'chassis'"
                text
                type="primary"
                size="tiny"
                @click="store.openInspector(cd.id, 'chassis')"
              >
                配置板卡 ({{ cd.chassis_cards?.length || 0 }}槽)
              </n-button>
              <span v-else class="u-chip">{{ cd.room || '未设机房' }}{{ cd.cabinet ? ` / ${cd.cabinet}` : '' }}</span>
              <n-button
                v-if="cd.form_factor !== 'chassis' || cd.chassis_ready"
                text
                type="success"
                size="tiny"
                @click="$emit('place-smart', cd)"
              >
                放入画布 →
              </n-button>
            </div>
          </div>
        </div>
      </div>
    </aside>

    <!-- Center Canvas (100% full height, bottom drawer retired) -->
    <section class="center-workarea">
      <TopologyCanvas
        ref="canvasRef"
        :active="active"
        @request-drop-template="({ templateId, x, y }) => emitDropTemplate(templateId, x, y)"
        @request-place-existing="({ deviceId, x, y }) => $emit('place-at', { deviceId, x, y })"
        @request-connect-devices="(p) => $emit('connect-devices', p)"
        @edit-link="(l) => $emit('edit-link', l)"
        @edit-device="(d) => store.openInspector(d.id, 'info')"
        @open-port-panel="(d) => store.openInspector(d.id, 'ports')"
        @config-chassis="(d) => store.openInspector(d.id, 'chassis')"
        @change-template="(d) => $emit('change-template', d)"
      />
    </section>
  </div>
</template>

<script setup lang="ts">
import { ref, computed, watch, onMounted, onBeforeUnmount } from 'vue'
import { NInput, NButton, NTag, useMessage } from 'naive-ui'
import { Search, Plus } from 'lucide-vue-next'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import { matchesDeviceTags, projectTagOptions } from '@/utils/device_tags'
import DeviceTagFilter from '@/components/common/DeviceTagFilter.vue'
import DeviceTagBadges from '@/components/common/DeviceTagBadges.vue'
import TopologyCanvas from '@/components/TopologyCanvas.vue'
import type { DeviceTemplate, ProjectDevice, ProjectLink, TagFilterMode } from '@/types/models'

const props = defineProps<{ active: boolean }>()

const emit = defineEmits<{
  (e: 'open-device-center'): void
  (e: 'create-device'): void
  (e: 'batch-create'): void
  (e: 'create-from-template', payload: { template: DeviceTemplate; x: number; y: number; onCanvas: boolean; autoSpot: boolean }): void
  (e: 'place-smart', dev: ProjectDevice): void
  (e: 'place-at', payload: { deviceId: string; x: number; y: number }): void
  (e: 'connect-devices', payload: { srcDeviceId: string; srcInterfaceId?: string; dstDeviceId: string; dstInterfaceId?: string }): void
  (e: 'edit-link', link: ProjectLink): void
  (e: 'change-template', dev: ProjectDevice): void
}>()

const store = useWorkspaceStore()
const message = useMessage()

const canvasRef = ref<InstanceType<typeof TopologyCanvas> | null>(null)

const leftTab = ref<'templates' | 'pending'>('templates')
const paletteSearch = ref('')
const paletteCategory = ref('')
const paletteFormFactor = ref<'' | 'fixed' | 'chassis'>('')
const placingAll = ref(false)
const pendingSearch = ref('')
const pendingTags = ref<string[]>([])
const pendingTagMode = ref<TagFilterMode>('any')
const tagOptions = computed(() => projectTagOptions(store.devices))
const hasPendingFilters = computed(() => Boolean(pendingSearch.value.trim() || pendingTags.value.length))
let placementRequest = 0
let placementFitTimer: ReturnType<typeof setTimeout> | null = null
function resetPendingFilters() {
  pendingSearch.value = ''
  pendingTags.value = []
  pendingTagMode.value = 'any'
}
watch([() => store.currentProject?.id, () => store.projectEpoch], () => {
  resetPendingFilters()
  ++placementRequest
  placingAll.value = false
  if (placementFitTimer) clearTimeout(placementFitTimer)
})
onBeforeUnmount(() => {
  ++placementRequest
  if (placementFitTimer) clearTimeout(placementFitTimer)
})
const PALETTE_PAGE_SIZE = 40
const paletteVisibleCount = ref(PALETTE_PAGE_SIZE)
const tplListRef = ref<HTMLElement | null>(null)

const viewportWidth = ref(typeof window !== 'undefined' ? window.innerWidth : 1920)
function onResize() {
  viewportWidth.value = window.innerWidth
}
onMounted(() => window.addEventListener('resize', onResize))
onBeforeUnmount(() => window.removeEventListener('resize', onResize))

const isPaletteAutoCollapsed = computed(
  () =>
    props.active &&
    viewportWidth.value < 1440 &&
    store.inspectorVisible &&
    store.inspectorTab === 'ports'
)

const formFactorPills: { label: string; value: '' | 'fixed' | 'chassis' }[] = [
  { label: '全部形态', value: '' },
  { label: '盒式固定', value: 'fixed' },
  { label: '框式插卡', value: 'chassis' }
]

const paletteCategories = [
  { label: '全部', value: '' },
  { label: '交换', value: 'Switch' },
  { label: '防火', value: 'Firewall' },
  { label: '路由', value: 'Router' },
  { label: '存储', value: 'Storage' },
  { label: '服务', value: 'Server' },
  { label: '附件', value: 'Accessory' },
  { label: '其他', value: 'Other' }
]

const filteredPaletteTemplates = computed(() => {
  const kw = paletteSearch.value.trim().toLowerCase()
  return store.templates.filter((t) => {
    if (paletteFormFactor.value && t.form_factor !== paletteFormFactor.value) return false
    if (paletteCategory.value && t.category !== paletteCategory.value) return false
    if (!kw) return true
    return (
      t.model.toLowerCase().includes(kw) ||
      t.display_name.toLowerCase().includes(kw) ||
      t.vendor.toLowerCase().includes(kw) ||
      t.category.toLowerCase().includes(kw)
    )
  })
})

const visiblePaletteTemplates = computed(() =>
  filteredPaletteTemplates.value.slice(0, paletteVisibleCount.value)
)

watch([paletteSearch, paletteCategory, paletteFormFactor], () => {
  paletteVisibleCount.value = PALETTE_PAGE_SIZE
  if (tplListRef.value) tplListRef.value.scrollTop = 0
})

function loadMorePaletteTemplates() {
  if (paletteVisibleCount.value < filteredPaletteTemplates.value.length) {
    paletteVisibleCount.value += PALETTE_PAGE_SIZE
  }
}

function onPaletteListScroll(ev: Event) {
  const el = ev.target as HTMLElement | null
  if (!el) return
  if (el.scrollTop + el.clientHeight >= el.scrollHeight - 160) {
    loadMorePaletteTemplates()
  }
}

const offCanvasDevices = computed(() => store.devices.filter((d) => !d.on_canvas))
const filteredOffCanvasDevices = computed(() => {
  const keyword = pendingSearch.value.trim().toLowerCase()
  return offCanvasDevices.value.filter((device) => {
    if (!matchesDeviceTags(device.tags, pendingTags.value, pendingTagMode.value)) return false
    return !keyword || [
      device.hostname,
      device.model,
      device.mgmt_ip,
      device.room,
      device.cabinet,
      ...(device.tags || [])
    ].some((value) => value.toLowerCase().includes(keyword))
  })
})
const placeableOffCanvasDevices = computed(() =>
  filteredOffCanvasDevices.value.filter((d) => d.form_factor !== 'chassis' || d.chassis_ready)
)

function onDragStartTemplate(ev: DragEvent, tpl: DeviceTemplate) {
  ev.dataTransfer?.setData('application/lingtopo-template', tpl.id)
}

function onDragStartExistingDevice(ev: DragEvent, dev: ProjectDevice) {
  if (dev.form_factor === 'chassis' && !dev.chassis_ready) {
    ev.preventDefault()
    return
  }
  ev.dataTransfer?.setData('application/lingtopo-device', dev.id)
}

function emitDropTemplate(templateId: string, x: number, y: number) {
  const tpl = store.templates.find((t) => t.id === templateId)
  if (tpl) {
    emit('create-from-template', { template: tpl, x, y, onCanvas: true, autoSpot: false })
  }
}

async function placeAllReadyToCanvas() {
  const context = store.captureProjectContext()
  const ready = [...placeableOffCanvasDevices.value]
  if (!context || ready.length === 0 || placingAll.value) return
  const request = ++placementRequest
  placingAll.value = true
  try {
    const startIdx = store.devices.filter((d) => d.on_canvas).length
    const patches = ready.map((d, i) => {
      const idx = startIdx + i
      return {
        id: d.id,
        on_canvas: true,
        canvas_x: d.canvas_x > 0 ? d.canvas_x : 120 + (idx % 6) * 210,
        canvas_y: d.canvas_y > 0 ? d.canvas_y : 120 + Math.floor(idx / 6) * 145
      }
    })
    await api.patchPositions(context.projectId, patches)
    if (request !== placementRequest || !store.isProjectContextCurrent(context)) return
    await store.reloadProjectAll(context.projectId)
    if (request !== placementRequest || !store.isProjectContextCurrent(context)) return
    placementFitTimer = setTimeout(() => {
      if (request === placementRequest && store.isProjectContextCurrent(context)) canvasRef.value?.fitView()
    }, 80)
    message.success(`已智能放入 ${patches.length} 台设备到画布`)
  } catch (e: any) {
    if (request === placementRequest && store.isProjectContextCurrent(context)) message.error(e.message)
  } finally {
    if (request === placementRequest) placingAll.value = false
  }
}

defineExpose({
  focusDevice: (did: string) => canvasRef.value?.focusDevice(did),
  fitView: () => canvasRef.value?.fitView(),
  flushPendingSaves: () => canvasRef.value?.flushPendingSaves?.() ?? Promise.resolve(),
  exportPNGDataURL: (scale = 2) => (canvasRef.value ? canvasRef.value.exportPNGDataURL(scale) : Promise.resolve('')),
  exportSVGString: () => (canvasRef.value ? canvasRef.value.exportSVGString() : Promise.resolve('')),
  prepareOffscreenCapture: (w = 1440, h = 900) => canvasRef.value?.prepareOffscreenCapture(w, h)
})
</script>

<style scoped>
.topo-studio {
  height: 100%;
  width: 100%;
  display: flex;
  overflow: hidden;
  min-width: 0;
}
.left-palette {
  width: 240px;
  min-width: 240px;
  background: #ffffff;
  border-right: 1px solid #cbd5e1;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.palette-tabs-bar {
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 4px;
  padding: 6px 8px;
  background: #f8fafc;
  border-bottom: 1px solid #e2e8f0;
}
.seg-tab {
  border: none;
  background: transparent;
  color: #64748b;
  font-size: 12px;
  font-weight: 500;
  padding: 5px 6px;
  border-radius: 6px;
  cursor: pointer;
}
.seg-tab.active {
  background: #ffffff;
  color: #2563eb;
  font-weight: 600;
  box-shadow: 0 1px 3px rgba(15, 23, 42, 0.08);
}
.palette-inner {
  flex: 1;
  display: flex;
  flex-direction: column;
  padding: 8px;
  min-height: 0;
}
.text-muted {
  color: #94a3b8;
}
.pending-filters {
  display: flex;
  flex-direction: column;
  gap: 6px;
  margin-top: 8px;
}
.pending-filter-stat {
  display: flex;
  align-items: center;
  justify-content: space-between;
  color: #64748b;
  font-size: 11px;
}
.ff-filter-row {
  display: grid;
  grid-template-columns: repeat(3, 1fr);
  gap: 4px;
  margin-top: 6px;
}
.ff-pill {
  border: 1px solid #e2e8f0;
  background: #f8fafc;
  color: #475569;
  font-size: 11px;
  padding: 3px 0;
  border-radius: 5px;
  cursor: pointer;
}
.ff-pill.active {
  background: #eff6ff;
  border-color: #93c5fd;
  color: #1d4ed8;
  font-weight: 600;
}
.cat-filter-row {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
  margin: 6px 0 8px;
}
.cat-pill {
  border: 1px solid #e2e8f0;
  background: #f8fafc;
  color: #64748b;
  font-size: 11px;
  font-weight: 500;
  padding: 3px 6px;
  border-radius: 5px;
  cursor: pointer;
}
.cat-pill.active {
  background: #eff6ff;
  border-color: #93c5fd;
  color: #2563eb;
  font-weight: 600;
}
.tpl-list {
  flex: 1;
  overflow-y: auto;
  display: flex;
  flex-direction: column;
  gap: 6px;
  padding-right: 2px;
}
.tpl-card {
  position: relative;
  border: 1px solid #e2e8f0;
  border-left: 3px solid #3b82f6;
  border-radius: 7px;
  padding: 7px 9px;
  background: #ffffff;
  cursor: grab;
  transition: all 0.15s ease;
}
.tpl-card.cat-border-firewall {
  border-left-color: #ea580c;
}
.tpl-card.cat-border-router {
  border-left-color: #0d9488;
}
.tpl-card.cat-border-server {
  border-left-color: #64748b;
}
.tpl-card.cat-border-storage {
  border-left-color: #7c3aed;
}
.tpl-card.cat-border-accessory {
  border-left-color: #0284c7;
}
.tpl-card.cat-border-other {
  border-left-color: #94a3b8;
}
.tpl-card.cat-border-chassis {
  border-left-color: #4f46e5;
}
.tpl-card:hover {
  border-color: #93c5fd;
  background: #f8fafc;
}
.tpl-card.locked {
  cursor: default;
  background: #fffbeb;
  border-color: #fde68a;
  border-left-color: #d97706;
}
.tpl-row1 {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 3px;
}
.ff-mini-badge {
  font-size: 10px;
  background: #e0e7ff;
  color: #4338ca;
  padding: 0 4px;
  border-radius: 3px;
  font-weight: 600;
}
.tpl-right-meta {
  display: flex;
  align-items: center;
  gap: 4px;
}
.tpl-quick-add {
  width: 19px;
  height: 19px;
  border-radius: 4px;
  border: 1px solid #e2e8f0;
  background: #ffffff;
  color: #475569;
  font-size: 14px;
  font-weight: 600;
  line-height: 1;
  display: flex;
  align-items: center;
  justify-content: center;
  cursor: pointer;
  opacity: 0;
}
.tpl-load-more {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  padding: 6px 8px;
  border: 1px dashed #cbd5e1;
  border-radius: 6px;
  background: #f8fafc;
  color: #64748b;
  font-size: 11px;
}
.tpl-load-more-btn {
  border: 1px solid #93c5fd;
  background: #eff6ff;
  color: #1d4ed8;
  border-radius: 4px;
  padding: 2px 8px;
  font-size: 11px;
  font-weight: 600;
  cursor: pointer;
}
.tpl-load-more-btn:hover {
  background: #dbeafe;
}
.tpl-card:hover .tpl-quick-add {
  opacity: 1;
}
.tpl-quick-add:hover {
  background: #2563eb;
  border-color: #2563eb;
  color: #ffffff;
}
.cat-chip {
  font-size: 10.5px;
  font-weight: 600;
  padding: 1px 5px;
  border-radius: 4px;
  background: #eff6ff;
  color: #1d4ed8;
}
.cat-chip.firewall {
  background: #fff7ed;
  color: #c2410c;
}
.cat-chip.router {
  background: #f0fdfa;
  color: #0f766e;
}
.cat-chip.server {
  background: #f1f5f9;
  color: #334155;
}
.cat-chip.storage {
  background: #f5f3ff;
  color: #6d28d9;
}
.cat-chip.accessory {
  background: #e0f2fe;
  color: #0369a1;
}
.cat-chip.other {
  background: #f8fafc;
  color: #475569;
}
.u-chip {
  font-size: 11px;
  color: #64748b;
}
.tpl-model {
  font-size: 12px;
  font-weight: 600;
  color: #0f172a;
}
.tpl-desc {
  font-size: 11px;
  color: #64748b;
  margin-top: 2px;
}
.pending-top-actions {
  display: flex;
  gap: 6px;
}
.chassis-host {
  font-size: 12px;
  color: #0f172a;
}
.chassis-btns {
  display: flex;
  justify-content: space-between;
  margin-top: 5px;
  padding-top: 4px;
  border-top: 1px dashed #e2e8f0;
}
.empty-chassis {
  text-align: center;
  color: #94a3b8;
  font-size: 12px;
  padding: 28px 0;
}
.palette-footer {
  padding-top: 8px;
  border-top: 1px solid #f1f5f9;
  margin-top: 6px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.center-workarea {
  flex: 1;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  min-width: 0;
}
</style>
