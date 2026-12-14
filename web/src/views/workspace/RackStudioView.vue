<template>
  <div class="rack-studio">
    <!-- 44px Toolbar -->
    <header class="rack-toolbar">
      <div class="rack-tb-left">
        <div class="room-pills">
          <button class="rm-pill" :class="{ active: selectedRoom === '' }" @click="selectedRoom = ''">
            全部机房 <span class="rm-cnt tabular-nums">{{ store.racks.length }}</span>
          </button>
          <button
            v-for="rm in rackRooms"
            :key="rm"
            class="rm-pill"
            :class="{ active: selectedRoom === rm }"
            @click="selectedRoom = rm"
          >
            {{ rm }}
          </button>
        </div>

        <div class="legend">
          <span class="lg-item lg-chassis">核心/框式</span>
          <span class="lg-item lg-switch">交换机</span>
          <span class="lg-item lg-fw">防火墙</span>
          <span class="lg-item lg-router">路由器</span>
          <span class="lg-item lg-srv">服务器</span>
          <span class="lg-item lg-accessory">附件</span>
          <span class="lg-item lg-conflict">U冲突</span>
        </div>
      </div>

      <DeviceTagFilter
        v-model="highlightTags"
        v-model:mode="highlightTagMode"
        :options="tagOptions"
        placeholder="按标签高亮柜内设备"
        style="width: 210px; flex-shrink: 0"
      />

      <div class="rack-tb-actions">
        <n-button size="small" type="primary" @click="openCreateCabinetModal">
          <template #icon><Plus :size="14" /></template>
          新建空机柜
        </n-button>
        <n-button size="small" secondary @click="openBatchUModal">批量调整 U 高</n-button>
        <n-button size="small" secondary @click="exportRackSVG">导出 SVG</n-button>
        <n-tooltip :disabled="hasHeadlessPDF" trigger="hover">
          <template #trigger>
            <n-button size="small" secondary :disabled="!hasHeadlessPDF" @click="exportRackPDF">导出 PDF</n-button>
          </template>
          未检测到本机 Chrome/Edge，无法导出 PDF，请使用矢量 SVG
        </n-tooltip>
      </div>
    </header>

    <!-- Studio Workspace: 256px Space Tree + Unmounted Pool | Elevation Canvas -->
    <div class="rack-body">
      <aside class="rack-sidebar">
        <!-- Upper: Space Directory Tree -->
        <div class="sidebar-tree-sec">
          <div class="sec-head">
            <span>空间机柜目录</span>
            <span class="sec-meta tabular-nums">{{ store.racks.length }} 柜</span>
          </div>
          <div class="tree-scroll">
            <div v-if="groupedTree.length === 0" class="sec-empty">
              暂无已建机柜，可点击右上角「新建空机柜」
            </div>
            <div v-for="reg in groupedTree" :key="reg.region" class="tree-region">
              <div class="tree-reg-title">{{ reg.region }}</div>
              <div v-for="rm in reg.rooms" :key="rm.room" class="tree-room">
                <div class="tree-rm-title">{{ rm.room }}</div>
                <button
                  v-for="cab in rm.cabinets"
                  :key="cab.id"
                  class="tree-cab-btn"
                  :class="{
                    active: highlightedCabinetId === cab.id,
                    conflict: cab.has_conflict
                  }"
                  @click="focusCabinet(cab)"
                >
                  <span class="cab-name">{{ cab.cabinet }}</span>
                  <span class="cab-u tabular-nums">{{ cab.used_u }}/{{ cab.total_u }}U</span>
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- Lower: Unmounted Pool (Drag out to mount, Drop back to unmount L1) -->
        <div
          class="sidebar-pool-sec"
          :class="{ 'pool-drop-hover': poolDropHover }"
          @dragover.prevent="onPoolDragOver"
          @dragleave="poolDropHover = false"
          @drop.prevent="onDropToPool"
        >
          <div class="sec-head">
            <span>待落柜设备池</span>
            <span class="sec-meta tabular-nums">{{ filteredUnmountedDevices.length }} / {{ unmountedDevices.length }} 台</span>
          </div>
          <div class="pool-search-wrap">
            <n-input
              v-model:value="poolSearch"
              size="tiny"
              clearable
              placeholder="搜索主机 / 型号 / 标签..."
            >
              <template #prefix><Search :size="12" class="text-muted" /></template>
            </n-input>
            <DeviceTagFilter v-model="poolTags" v-model:mode="poolTagMode" :options="tagOptions" style="width: 100%" />
          </div>
          <div class="pool-hint">
            拖拽下方设备到右侧空闲 U 位上架；将机柜内设备拖回此处即下架。
          </div>
          <div class="pool-scroll">
            <div v-if="filteredUnmountedDevices.length === 0" class="sec-empty">
              {{ unmountedDevices.length === 0 ? '所有设备均已落柜放置' : '无匹配待落柜设备' }}
            </div>
            <div
              v-for="dev in filteredUnmountedDevices"
              :key="dev.id"
              class="pool-item"
              draggable="true"
              @dragstart="onPoolDeviceDragStart(dev, $event)"
              @dragend="onDeviceDragEnd"
              @click="selectDeviceFromRack(dev.id)"
            >
              <div class="pi-row1">
                <strong class="pi-host mono">{{ dev.hostname }}</strong>
                <span class="pi-u tabular-nums">{{ dev.u_height }}U</span>
              </div>
              <div class="pi-sub">
                {{ dev.model }} · {{ dev.room || '未设机房' }}{{ dev.cabinet ? ` / ${dev.cabinet}(未定U)` : '' }}
              </div>
              <DeviceTagBadges v-if="dev.tags?.length" :tags="dev.tags" :max="2" />
            </div>
          </div>
        </div>
      </aside>

      <!-- Main Elevation Viewport -->
      <section class="rack-canvas-area">
        <div v-if="filteredRacks.length === 0" class="rack-empty">
          <Server :size="36" style="opacity: 0.35; margin-bottom: 8px" />
          <div>当前筛选范围暂无物理机柜。</div>
          <div class="empty-sub">可点击右上角「新建空机柜」，或从左侧待落柜设备先配置机房与机柜。</div>
          <n-button size="small" type="primary" style="margin-top: 10px" @click="openCreateCabinetModal">
            + 新建空机柜
          </n-button>
        </div>

        <div v-else class="racks-scroll">
          <div
            v-for="cab in filteredRacks"
            :key="cab.id"
            :ref="(el) => setCabinetEl(cab.id, el as HTMLElement | null)"
            class="rack-column"
            :class="{ highlighted: highlightedCabinetId === cab.id }"
          >
            <div class="rack-top-bar" :class="{ conflict: cab.has_conflict }">
              <div class="cab-title-block">
                <strong>{{ cab.room }} · {{ cab.cabinet }}</strong>
                <span class="u-cap">({{ cab.total_u }}U)</span>
                <div class="cab-region-sub">{{ cab.region || '默认区域' }}</div>
              </div>
              <div class="cab-head-btns">
                <n-button text size="tiny" style="color: #93c5fd" @click="openEditCabinetModal(cab)">编辑</n-button>
                <n-button text size="tiny" style="color: #fca5a5" @click="confirmDeleteCabinet(cab)">删除</n-button>
              </div>
            </div>

            <div v-if="cab.has_conflict" class="rack-conflict-banner">
              <AlertTriangle :size="14" style="flex-shrink: 0" />
              <span>{{ cab.conflicts.join('；') }}</span>
            </div>

            <div v-if="getOutOfBoundsDevices(cab).length > 0" class="rack-oob-zone">
              <div class="oob-title">越界 U 位设备（可拖拽回空闲 U 位）：</div>
              <div class="oob-chips">
                <div
                  v-for="dv in getOutOfBoundsDevices(cab)"
                  :key="dv.device_id"
                  class="oob-chip"
                  :class="{ 'tag-dimmed': !matchesRackHighlight(dv.device_id) }"
                  draggable="true"
                  @dragstart="onMountedDeviceDragStart(dv, cab, $event)"
                  @dragend="onDeviceDragEnd"
                  @click="selectDeviceFromRack(dv.device_id)"
                >
                  <span class="mono">{{ dv.hostname }}</span>
                  <span class="oob-u">
                    U{{ dv.u_start }}-U{{ dv.u_end }}{{ dv.rack_slot === 'left' ? ' (左)' : dv.rack_slot === 'right' ? ' (右)' : '' }}
                  </span>
                </div>
              </div>
            </div>

            <div class="rack-rails">
              <div
                v-for="row in buildRackRows(cab)"
                :key="row.u"
                class="u-row"
                :style="{ height: `${row.span * 22}px` }"
              >
                <div class="u-ruler tabular-nums">
                  <span v-if="row.span === 1">{{ row.u }}U</span>
                  <span v-else>{{ row.u }}~{{ row.u - row.span + 1 }}U</span>
                </div>
                <div
                  v-if="row.mode === 'full' && row.device"
                  class="u-device"
                  :class="[
                    deviceColorClass(row.device),
                    {
                      'single-u': row.span === 1,
                      'tag-dimmed': !matchesRackHighlight(row.device.device_id)
                    }
                  ]"
                  draggable="true"
                  :title="`${row.device.hostname} (${row.device.model}) · 拖拽可调U位或拖回待落柜池下架`"
                  @dragstart="onMountedDeviceDragStart(row.device, cab, $event)"
                  @dragend="onDeviceDragEnd"
                  @click="selectDeviceFromRack(row.device.device_id)"
                >
                  <div class="dv-host mono">{{ row.device.hostname }}</div>
                </div>
                <div v-else-if="row.mode === 'split'" class="u-half-grid">
                  <div
                    v-if="row.left"
                    class="u-device half-width single-u"
                    :class="[
                      deviceColorClass(row.left.device),
                      {
                        'tag-dimmed': !matchesRackHighlight(row.left.device.device_id),
                        'half-cont': !row.left.isTop
                      }
                    ]"
                    draggable="true"
                    :title="`${row.left.device.hostname} (${row.left.device.model}) · 左半槽`"
                    @dragstart="onMountedDeviceDragStart(row.left.device, cab, $event)"
                    @dragend="onDeviceDragEnd"
                    @click="selectDeviceFromRack(row.left.device.device_id)"
                  >
                    <div v-if="row.left.isTop" class="dv-host mono">{{ row.left.device.hostname }}</div>
                  </div>
                  <div
                    v-else
                    class="u-free half-slot"
                    :class="{ 'drop-hover': dropHoverKey === `${cab.id}:${row.u}:left` }"
                    @dragover.prevent="onFreeDragOver(cab.id, row.u, 'left')"
                    @dragleave="dropHoverKey = ''"
                    @drop.prevent="onFreeDrop(cab, row.u, 'left')"
                  ></div>

                  <div
                    v-if="row.right"
                    class="u-device half-width single-u"
                    :class="[
                      deviceColorClass(row.right.device),
                      {
                        'tag-dimmed': !matchesRackHighlight(row.right.device.device_id),
                        'half-cont': !row.right.isTop
                      }
                    ]"
                    draggable="true"
                    :title="`${row.right.device.hostname} (${row.right.device.model}) · 右半槽`"
                    @dragstart="onMountedDeviceDragStart(row.right.device, cab, $event)"
                    @dragend="onDeviceDragEnd"
                    @click="selectDeviceFromRack(row.right.device.device_id)"
                  >
                    <div v-if="row.right.isTop" class="dv-host mono">{{ row.right.device.hostname }}</div>
                  </div>
                  <div
                    v-else
                    class="u-free half-slot"
                    :class="{ 'drop-hover': dropHoverKey === `${cab.id}:${row.u}:right` }"
                    @dragover.prevent="onFreeDragOver(cab.id, row.u, 'right')"
                    @dragleave="dropHoverKey = ''"
                    @drop.prevent="onFreeDrop(cab, row.u, 'right')"
                  ></div>
                </div>
                <div
                  v-else
                  class="u-free"
                  :class="{ 'drop-hover': dropHoverKey === `${cab.id}:${row.u}:full` }"
                  @dragover.prevent="onFreeDragOver(cab.id, row.u, 'full')"
                  @dragleave="dropHoverKey = ''"
                  @drop.prevent="onFreeDrop(cab, row.u)"
                ></div>
              </div>
            </div>

            <div
              class="rack-bottom-bar tabular-nums"
              :class="{ 'cap-over': isPowerOver(cab) || isWeightOver(cab) }"
            >
              <div>已用 {{ cab.used_u }}U / 空闲 {{ Math.max(0, cab.total_u - cab.used_u) }}U · {{ cab.device_count }} 台</div>
              <div class="cap-line">
                功耗 {{ Math.round(cab.total_power_w || 0) }}W{{ cab.max_power_w ? ` / ${Math.round(cab.max_power_w)}W` : '' }}
                · 承重 {{ (cab.total_weight_kg || 0).toFixed(1) }}kg{{ cab.max_weight_kg ? ` / ${cab.max_weight_kg.toFixed(0)}kg` : '' }}
              </div>
            </div>
          </div>
        </div>
      </section>
    </div>

    <!-- Modal: Create Empty Cabinet -->
    <n-modal
      v-model:show="createModalVisible"
      preset="card"
      title="新建空物理机柜"
      style="width: min(500px, 92vw)"
      :mask-closable="false"
    >
      <n-form :model="createForm" label-placement="top" size="small">
        <n-grid :cols="2" :x-gap="12">
          <n-form-item-gi label="所属区域">
            <n-select v-model:value="createForm.region" :options="regionOptions" filterable tag placeholder="默认区域" />
          </n-form-item-gi>
          <n-form-item-gi label="所属机房" required>
            <n-select v-model:value="createForm.room" :options="roomSelectOptions" filterable tag placeholder="选择或输入机房名" />
          </n-form-item-gi>
          <n-form-item-gi label="机柜编号" required>
            <n-input v-model:value="createForm.cabinet" placeholder="如 A01 / B02" />
          </n-form-item-gi>
          <n-form-item-gi label="总高度 (U)">
            <n-input-number v-model:value="createForm.total_u" :min="4" :max="60" style="width: 100%" />
          </n-form-item-gi>
          <n-form-item-gi label="功耗上限告警 (W)">
            <n-input-number v-model:value="createForm.max_power_w" :min="100" :max="100000" style="width: 100%" />
          </n-form-item-gi>
          <n-form-item-gi label="承重上限告警 (kg)">
            <n-input-number v-model:value="createForm.max_weight_kg" :min="50" :max="5000" style="width: 100%" />
          </n-form-item-gi>
          <n-form-item-gi label="备注" :span="2">
            <n-input v-model:value="createForm.remark" placeholder="选填用途或配电说明" />
          </n-form-item-gi>
        </n-grid>
      </n-form>
      <template #footer>
        <div class="modal-footer-end">
          <n-button @click="createModalVisible = false">取消</n-button>
          <n-button type="primary" :loading="savingCreate" @click="submitCreateCabinet">创建机柜</n-button>
        </div>
      </template>
    </n-modal>

    <!-- Modal: Edit Cabinet Triplet / TotalU / Capacities -->
    <n-modal
      v-model:show="editModalVisible"
      preset="card"
      title="编辑机柜参数与空间位置（修改三元组将自动级联迁移柜内设备并重算链路）"
      style="width: min(560px, 92vw)"
      :mask-closable="false"
    >
      <n-form :model="editForm" label-placement="top" size="small">
        <n-grid :cols="3" :x-gap="12">
          <n-form-item-gi label="所属区域" required>
            <n-select v-model:value="editForm.region" :options="regionOptions" filterable tag />
          </n-form-item-gi>
          <n-form-item-gi label="所属机房" required>
            <n-select v-model:value="editForm.room" :options="roomSelectOptions" filterable tag />
          </n-form-item-gi>
          <n-form-item-gi label="机柜编号" required>
            <n-input v-model:value="editForm.cabinet" />
          </n-form-item-gi>
        </n-grid>
        <n-form-item label="机柜总高度 (U)">
          <RackUHeightPicker v-model="editForm.total_u" />
        </n-form-item>
        <n-grid :cols="3" :x-gap="12">
          <n-form-item-gi label="功耗上限 (W)">
            <n-input-number v-model:value="editForm.max_power_w" :min="100" :max="100000" style="width: 100%" />
          </n-form-item-gi>
          <n-form-item-gi label="承重上限 (kg)">
            <n-input-number v-model:value="editForm.max_weight_kg" :min="50" :max="5000" style="width: 100%" />
          </n-form-item-gi>
          <n-form-item-gi label="排序号">
            <n-input-number v-model:value="editForm.sort_order" :min="0" :max="9999" style="width: 100%" />
          </n-form-item-gi>
        </n-grid>
        <n-form-item label="备注">
          <n-input v-model:value="editForm.remark" />
        </n-form-item>
      </n-form>
      <template #footer>
        <div class="modal-footer-end">
          <n-button @click="editModalVisible = false">取消</n-button>
          <n-button type="primary" :loading="savingEdit" @click="submitEditCabinet(false)">保存更新</n-button>
        </div>
      </template>
    </n-modal>

    <!-- Modal: Batch Update Project Rack U -->
    <n-modal
      v-model:show="batchUModalVisible"
      preset="card"
      title="批量调整项目机柜 U 高"
      style="width: min(520px, 92vw)"
      :mask-closable="false"
    >
      <div class="batch-u-desc">
        调整后将同步更新「项目设置」中的默认机柜 U 高，并将当前项目全部 {{ store.racks.length }} 个机柜批量调整为所选 U 高。
      </div>
      <RackUHeightPicker v-model="batchRackU" />
      <template #footer>
        <div class="modal-footer-end">
          <n-button @click="batchUModalVisible = false">取消</n-button>
          <n-button type="primary" :loading="savingBatchU" @click="applyBatchRackU">确认批量调整</n-button>
        </div>
      </template>
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, computed, watch, nextTick, h } from 'vue'
import {
  NButton,
  NInput,
  NInputNumber,
  NSelect,
  NModal,
  NForm,
  NFormItem,
  NFormItemGi,
  NGrid,
  NTooltip,
  useMessage,
  useDialog,
  useNotification
} from 'naive-ui'
import { Plus, Search, Server, AlertTriangle } from 'lucide-vue-next'
import RackUHeightPicker from '@/components/RackUHeightPicker.vue'
import { storeToRefs } from 'pinia'
import { useWorkspaceStore } from '@/stores/workspace'
import { useNavigationStore } from '@/stores/navigation'
import { api } from '@/api/client'
import { matchesDeviceTags, projectTagOptions } from '@/utils/device_tags'
import DeviceTagFilter from '@/components/common/DeviceTagFilter.vue'
import DeviceTagBadges from '@/components/common/DeviceTagBadges.vue'
import type { ProjectCabinet, ProjectDevice, RackDeviceSlot, TagFilterMode } from '@/types/models'

const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()
const notification = useNotification()

const { rackRoom: selectedRoom } = storeToRefs(useNavigationStore())
const poolSearch = ref('')
const poolTags = ref<string[]>([])
const poolTagMode = ref<TagFilterMode>('any')
const highlightTags = ref<string[]>([])
const highlightTagMode = ref<TagFilterMode>('any')
const tagOptions = computed(() => projectTagOptions(store.devices))
const devicesById = computed(() => new Map(store.devices.map((device) => [device.id, device])))
function matchesRackHighlight(deviceId: string) {
  return matchesDeviceTags(devicesById.value.get(deviceId)?.tags, highlightTags.value, highlightTagMode.value)
}
const highlightedCabinetId = ref('')
const cabinetElMap = new Map<string, HTMLElement>()
const hasHeadlessPDF = computed(() => Boolean(store.systemInfo?.headless_pdf))

function setCabinetEl(id: string, el: HTMLElement | null) {
  if (el) cabinetElMap.set(id, el)
  else cabinetElMap.delete(id)
}

const rackRooms = computed(() => {
  const s = new Set<string>()
  for (const r of store.racks) {
    if (r.room) s.add(r.room)
  }
  return Array.from(s)
})

// Wait for the project snapshot before validating a deep-linked room.
watch(
  [selectedRoom, rackRooms, () => store.currentProject?.id, () => store.loadingProject],
  () => {
    if (!store.currentProject || store.loadingProject) return
    if (selectedRoom.value && !rackRooms.value.includes(selectedRoom.value)) selectedRoom.value = ''
  },
  { immediate: true }
)

const filteredRacks = computed(() =>
  selectedRoom.value ? store.racks.filter((r) => r.room === selectedRoom.value) : store.racks
)

const groupedTree = computed(() => {
  const regMap = new Map<string, Map<string, ProjectCabinet[]>>()
  for (const r of store.racks) {
    const reg = (r.region || '').trim() || '默认区域'
    const rm = (r.room || '').trim() || '未设机房'
    if (!regMap.has(reg)) regMap.set(reg, new Map())
    const rmMap = regMap.get(reg)!
    if (!rmMap.has(rm)) rmMap.set(rm, [])
    rmMap.get(rm)!.push(r)
  }
  const out: { region: string; rooms: { room: string; cabinets: ProjectCabinet[] }[] }[] = []
  for (const [region, rmMap] of regMap.entries()) {
    const rooms: { room: string; cabinets: ProjectCabinet[] }[] = []
    for (const [room, cabinets] of rmMap.entries()) {
      rooms.push({ room, cabinets })
    }
    out.push({ region, rooms })
  }
  return out
})

const unmountedDevices = computed(() =>
  store.devices.filter((d) => !d.cabinet?.trim() || d.u_start === null || d.u_start === undefined || d.u_start <= 0)
)
const filteredUnmountedDevices = computed(() => {
  const kw = poolSearch.value.trim().toLowerCase()
  return unmountedDevices.value.filter((d) => {
    if (!matchesDeviceTags(d.tags, poolTags.value, poolTagMode.value)) return false
    return !kw || [d.hostname, d.model, d.room, d.cabinet, ...(d.tags || [])].some((value) => value.toLowerCase().includes(kw))
  })
})

function focusCabinet(cab: ProjectCabinet) {
  if (selectedRoom.value && selectedRoom.value !== cab.room) {
    selectedRoom.value = cab.room
  }
  highlightedCabinetId.value = cab.id
  void nextTick(() => {
    const el = cabinetElMap.get(cab.id)
    el?.scrollIntoView({ behavior: 'smooth', block: 'nearest', inline: 'center' })
  })
}

function getOutOfBoundsDevices(cab: ProjectCabinet): RackDeviceSlot[] {
  return cab.devices.filter((dv) => dv.u_start < 1 || dv.u_start > cab.total_u || dv.u_end > cab.total_u)
}

type RackSlotSide = 'full' | 'left' | 'right'
interface HalfSlotEntry {
  device: RackDeviceSlot
  isTop: boolean
}
interface RenderedRow {
  u: number
  span: number
  mode: 'full' | 'split' | 'empty'
  device: RackDeviceSlot | null
  left?: HalfSlotEntry | null
  right?: HalfSlotEntry | null
}

function normRackSlot(raw?: string): RackSlotSide {
  return raw === 'left' || raw === 'right' ? raw : 'full'
}

function buildRackRows(cab: ProjectCabinet): RenderedRow[] {
  const fullAtU = new Map<number, RackDeviceSlot>()
  const leftAtU = new Map<number, RackDeviceSlot>()
  const rightAtU = new Map<number, RackDeviceSlot>()
  const splitOrConflictU = new Set<number>()

  for (const dv of cab.devices) {
    const top = Math.min(dv.u_end, cab.total_u)
    const bot = Math.max(dv.u_start, 1)
    if (top < bot) continue
    const slot = normRackSlot(dv.rack_slot)
    for (let u = bot; u <= top; u++) {
      if (slot === 'left') {
        splitOrConflictU.add(u)
        if (leftAtU.has(u) || fullAtU.has(u)) {
          leftAtU.set(u, { ...dv, u_start: u, u_end: u, u_height: 1, has_conflict: true })
        } else {
          leftAtU.set(u, dv)
        }
      } else if (slot === 'right') {
        splitOrConflictU.add(u)
        if (rightAtU.has(u) || fullAtU.has(u)) {
          rightAtU.set(u, { ...dv, u_start: u, u_end: u, u_height: 1, has_conflict: true })
        } else {
          rightAtU.set(u, dv)
        }
      } else {
        if (fullAtU.has(u) || leftAtU.has(u) || rightAtU.has(u)) {
          splitOrConflictU.add(u)
          fullAtU.set(u, { ...dv, u_start: u, u_end: u, u_height: 1, has_conflict: true })
        } else {
          fullAtU.set(u, dv)
        }
      }
    }
  }

  const out: RenderedRow[] = []
  let u = cab.total_u
  while (u >= 1) {
    if (leftAtU.has(u) || rightAtU.has(u)) {
      const lDv = leftAtU.get(u) || null
      const rDv = rightAtU.get(u) || null
      out.push({
        u,
        span: 1,
        mode: 'split',
        device: null,
        left: lDv ? { device: lDv, isTop: Math.min(lDv.u_end, cab.total_u) === u || lDv.has_conflict } : null,
        right: rDv ? { device: rDv, isTop: Math.min(rDv.u_end, cab.total_u) === u || rDv.has_conflict } : null
      })
      u -= 1
      continue
    }

    const fDv = fullAtU.get(u)
    if (fDv) {
      const top = Math.min(fDv.u_end, cab.total_u)
      const bot = Math.max(fDv.u_start, 1)
      let cleanSpan = !splitOrConflictU.has(u) && u === top
      if (cleanSpan) {
        for (let k = bot; k <= top; k++) {
          if (splitOrConflictU.has(k) || fullAtU.get(k)?.device_id !== fDv.device_id) {
            cleanSpan = false
            break
          }
        }
      }
      if (cleanSpan) {
        const span = Math.max(1, top - bot + 1)
        out.push({ u, span, mode: 'full', device: fDv })
        u -= span
      } else {
        out.push({
          u,
          span: 1,
          mode: 'full',
          device: { ...fDv, u_start: u, u_end: u, u_height: 1, has_conflict: true }
        })
        u -= 1
      }
      continue
    }

    out.push({ u, span: 1, mode: 'empty', device: null })
    u -= 1
  }
  return out
}

function deviceColorClass(dv: RackDeviceSlot): string {
  if (dv.has_conflict) return 'lg-conflict'
  if (dv.category === 'Accessory') return 'lg-accessory'
  if (dv.form_factor === 'chassis' || dv.role?.includes('核心')) return 'lg-chassis'
  if (dv.category === 'Firewall') return 'lg-fw'
  if (dv.category === 'Router') return 'lg-router'
  if (dv.category === 'Server') return 'lg-srv'
  return 'lg-switch'
}

function isPowerOver(cab: ProjectCabinet) {
  return Boolean(cab.max_power_w && cab.max_power_w > 0 && (cab.total_power_w || 0) > cab.max_power_w)
}

function isWeightOver(cab: ProjectCabinet) {
  return Boolean(cab.max_weight_kg && cab.max_weight_kg > 0 && (cab.total_weight_kg || 0) > cab.max_weight_kg)
}

// ===================== Drag & Drop (Mount / Re-slot / L1 Unmount) =====================
const draggingDeviceId = ref<string | null>(null)
const draggingFromCab = ref<{ region: string; room: string; cabinet: string; u_start: number; rack_slot: RackSlotSide; hostname: string } | null>(null)
const dropHoverKey = ref('')
const poolDropHover = ref(false)

function onPoolDeviceDragStart(dev: ProjectDevice, ev: DragEvent) {
  draggingDeviceId.value = dev.id
  draggingFromCab.value = null
  if (ev.dataTransfer) {
    ev.dataTransfer.effectAllowed = 'move'
    ev.dataTransfer.setData('text/plain', dev.id)
  }
}

function onMountedDeviceDragStart(dv: RackDeviceSlot, cab: ProjectCabinet, ev: DragEvent) {
  draggingDeviceId.value = dv.device_id
  draggingFromCab.value = {
    region: cab.region || '',
    room: cab.room,
    cabinet: cab.cabinet,
    u_start: dv.u_start,
    rack_slot: normRackSlot(dv.rack_slot),
    hostname: dv.hostname
  }
  if (ev.dataTransfer) {
    ev.dataTransfer.effectAllowed = 'move'
    ev.dataTransfer.setData('text/plain', dv.device_id)
  }
}

watch([() => store.currentProject?.id, () => store.projectEpoch], () => {
  poolTags.value = []
  poolTagMode.value = 'any'
  highlightTags.value = []
  highlightTagMode.value = 'any'
  onDeviceDragEnd()
})

function onDeviceDragEnd() {
  draggingDeviceId.value = null
  draggingFromCab.value = null
  dropHoverKey.value = ''
  poolDropHover.value = false
}

function onFreeDragOver(cabId: string, u: number, slot: RackSlotSide = 'full') {
  if (!draggingDeviceId.value) return
  dropHoverKey.value = `${cabId}:${u}:${slot}`
}

async function onFreeDrop(cab: ProjectCabinet, uStart: number, targetSlot?: 'left' | 'right') {
  const devId = draggingDeviceId.value
  onDeviceDragEnd()
  const context = store.captureProjectContext()
  if (!devId || !context) return
  try {
    await api.moveDeviceRackSlot(context.projectId, devId, {
      region: cab.region || '',
      room: cab.room,
      cabinet: cab.cabinet,
      u_start: uStart,
      ...(targetSlot ? { rack_slot: targetSlot } : {})
    })
    if (!store.isProjectContextCurrent(context)) return
    await store.reloadProjectAll(context.projectId)
    if (store.isProjectContextCurrent(context)) {
      const slotText = targetSlot === 'left' ? ' (左半槽)' : targetSlot === 'right' ? ' (右半槽)' : ''
      message.success(`已上架/调整至 ${cab.room} · ${cab.cabinet} 机柜 U${uStart}${slotText}`)
    }
  } catch (e: any) {
    if (store.isProjectContextCurrent(context)) message.error(e.message)
  }
}

function onPoolDragOver() {
  if (draggingFromCab.value) {
    poolDropHover.value = true
  }
}

// L1 Unmount from rack -> clear cabinet/u_start and show 6s undo notification
async function onDropToPool() {
  const devId = draggingDeviceId.value
  const prevLoc = draggingFromCab.value
  onDeviceDragEnd()
  const context = store.captureProjectContext()
  if (!context || !devId || !prevLoc) return
  const pid = context.projectId
  try {
    await api.batchUpdateDevices(pid, {
      device_ids: [devId],
      clear_rack: true
    })
    if (!store.isProjectContextCurrent(context)) return
    await store.reloadProjectAll(pid)
    if (!store.isProjectContextCurrent(context)) return
    const nRef = notification.info({
      title: '已移出机柜（保留台账与连线）',
      content: `已将 [${prevLoc.hostname}] 从 ${prevLoc.room}/${prevLoc.cabinet} U${prevLoc.u_start} 移入待落柜池。`,
      duration: 6000,
      keepAliveOnHover: true,
      action: () =>
        h(
          NButton,
          {
            text: true,
            type: 'primary',
            size: 'small',
            onClick: async () => {
              nRef.destroy()
              if (!store.isProjectContextCurrent(context)) return
              try {
                await api.moveDeviceRackSlot(pid, devId, {
                  region: prevLoc.region,
                  room: prevLoc.room,
                  cabinet: prevLoc.cabinet,
                  u_start: prevLoc.u_start,
                  rack_slot: prevLoc.rack_slot
                })
                if (!store.isProjectContextCurrent(context)) return
                await store.reloadProjectAll(pid)
                if (store.isProjectContextCurrent(context)) message.success(`已撤销下架 [${prevLoc.hostname}]`)
              } catch (err2: any) {
                if (store.isProjectContextCurrent(context)) message.error(err2?.message || '撤销下架失败')
              }
            }
          },
          { default: () => '撤销下架' }
        )
    })
  } catch (e: any) {
    if (store.isProjectContextCurrent(context)) message.error(e?.message || '移出机柜失败')
  }
}

function selectDeviceFromRack(deviceId: string) {
  void store.openInspector(deviceId, 'info')
}

// ===================== Create / Edit / Delete Cabinet =====================
const regionOptions = computed(() => {
  const vals = new Set<string>(['默认区域', ...store.uniqueRegions])
  return Array.from(vals).map((v) => ({ label: v, value: v }))
})
const roomSelectOptions = computed(() => {
  const vals = new Set<string>([...store.uniqueRooms, ...rackRooms.value])
  return Array.from(vals).map((v) => ({ label: v, value: v }))
})

const createModalVisible = ref(false)
const savingCreate = ref(false)
const createForm = reactive({
  region: '默认区域',
  room: '',
  cabinet: '',
  total_u: 42,
  max_power_w: 5000,
  max_weight_kg: 800,
  remark: ''
})

function openCreateCabinetModal() {
  createForm.region = store.projectSettings.default_region || '默认区域'
  createForm.room = selectedRoom.value || store.projectSettings.default_room || store.uniqueRooms[0] || ''
  createForm.cabinet = ''
  createForm.total_u = store.projectSettings.default_rack_u || 42
  createForm.max_power_w = 5000
  createForm.max_weight_kg = 800
  createForm.remark = ''
  createModalVisible.value = true
}

async function submitCreateCabinet() {
  if (!store.currentProject) return
  if (!createForm.room.trim() || !createForm.cabinet.trim()) {
    message.warning('请填写所属机房和机柜编号')
    return
  }
  savingCreate.value = true
  try {
    const cab = await api.createRack(store.currentProject.id, {
      region: createForm.region || '默认区域',
      room: createForm.room.trim(),
      cabinet: createForm.cabinet.trim(),
      total_u: createForm.total_u,
      max_power_w: createForm.max_power_w,
      max_weight_kg: createForm.max_weight_kg,
      remark: createForm.remark.trim()
    })
    createModalVisible.value = false
    await store.reloadProjectAll()
    focusCabinet(cab)
    message.success(`已创建空机柜 ${cab.room} / ${cab.cabinet}`)
  } catch (e: any) {
    message.error(e?.message || '创建机柜失败')
  } finally {
    savingCreate.value = false
  }
}

const editModalVisible = ref(false)
const savingEdit = ref(false)
const editingCabId = ref('')
const editForm = reactive({
  region: '默认区域',
  room: '',
  cabinet: '',
  total_u: 42,
  max_power_w: 5000,
  max_weight_kg: 800,
  sort_order: 0,
  remark: ''
})

function openEditCabinetModal(cab: ProjectCabinet) {
  editingCabId.value = cab.id
  editForm.region = cab.region || '默认区域'
  editForm.room = cab.room
  editForm.cabinet = cab.cabinet
  editForm.total_u = cab.total_u
  editForm.max_power_w = cab.max_power_w || 5000
  editForm.max_weight_kg = cab.max_weight_kg || 800
  editForm.sort_order = cab.sort_order || 0
  editForm.remark = cab.remark || ''
  editModalVisible.value = true
}

async function submitEditCabinet(forceShrink: boolean) {
  if (!store.currentProject || !editingCabId.value) return
  if (!editForm.room.trim() || !editForm.cabinet.trim()) {
    message.warning('所属机房与机柜编号不能为空')
    return
  }
  savingEdit.value = true
  try {
    const res = await api.updateRack(store.currentProject.id, editingCabId.value, {
      region: editForm.region || '默认区域',
      room: editForm.room.trim(),
      cabinet: editForm.cabinet.trim(),
      total_u: editForm.total_u,
      sort_order: editForm.sort_order,
      remark: editForm.remark.trim(),
      force: forceShrink,
      max_power_w: editForm.max_power_w,
      max_weight_kg: editForm.max_weight_kg
    })
    editModalVisible.value = false
    await store.reloadProjectAll()
    message.success('机柜参数及空间绑定已更新')
    if (res?.media_warnings?.length) {
      message.warning(`链路空间提示：${res.media_warnings[0]}`)
    }
  } catch (e: any) {
    if (!forceShrink && String(e.message || '').includes('缩容保护')) {
      dialog.warning({
        title: '机柜缩容安全保护',
        content: e.message,
        positiveText: '仍要强制缩小 (标红冲突)',
        negativeText: '取消',
        onPositiveClick: () => submitEditCabinet(true)
      })
      return
    }
    message.error(e?.message || '更新机柜失败')
  } finally {
    savingEdit.value = false
  }
}

async function confirmDeleteCabinet(cab: ProjectCabinet) {
  const pid = store.currentProject?.id
  if (!pid) return
  if (cab.device_count === 0) {
    try {
      const res = await api.deleteRack(pid, cab.id, false)
      await store.reloadProjectAll()
      message.success(`已删除空机柜 [${res.cabinet_label}]`)
    } catch (e: any) {
      message.error(e?.message || '删除机柜失败')
    }
    return
  }

  dialog.warning({
    title: '删除非空机柜确认',
    content: `机柜 [${cab.room} / ${cab.cabinet}] 内当前有 ${cab.device_count} 台设备。确认将全部设备移出至左侧「待落柜设备池」（保留台账与连线）后删除该机柜吗？`,
    positiveText: `清出设备并删柜 (${cab.device_count} 台)`,
    negativeText: '取消',
    onPositiveClick: async () => {
      try {
        const res = await api.deleteRack(pid, cab.id, true)
        await store.reloadProjectAll()
        message.success(`已删除机柜 [${res.cabinet_label}]，并将 ${res.evicted_devices} 台设备移回待落柜池`)
      } catch (err: any) {
        message.error(err?.message || '删除机柜失败')
      }
    }
  })
}

// ===================== Batch Update Rack U & SVG/PDF Export =====================
const batchUModalVisible = ref(false)
const batchRackU = ref(42)
const savingBatchU = ref(false)

function openBatchUModal() {
  batchRackU.value = store.projectSettings.default_rack_u || 42
  batchUModalVisible.value = true
}

async function applyBatchRackU() {
  if (!store.currentProject) return
  savingBatchU.value = true
  try {
    const res = await api.batchUpdateRackU(store.currentProject.id, batchRackU.value)
    await store.reloadProjectAll()
    batchUModalVisible.value = false
    message.success(`已将当前项目机柜（共 ${res.affected_count} 个）及默认 U 高调整为 ${res.total_u}U`)
  } catch (e: any) {
    message.error(e.message)
  } finally {
    savingBatchU.value = false
  }
}

async function exportRackSVG() {
  if (!store.currentProject) return
  try {
    await api.exportRackElevationSVG(store.currentProject.id, selectedRoom.value)
    message.success('机柜立面安装图 (.svg) 已导出')
  } catch (e: any) {
    message.error(e.message)
  }
}

async function exportRackPDF() {
  if (!store.currentProject) return
  try {
    await api.exportRackElevationPDF(store.currentProject.id, { room_filter: selectedRoom.value, paper_size: 'A3' })
    message.success('机柜立面安装图 PDF 已导出')
  } catch (e: any) {
    message.error(e.message)
  }
}

// ===================== Intent Consumption =====================
function applyIntentNow() {
  if (store.activeView !== 'racks' || !store.pendingIntent) return
  const intent = store.consumeViewIntent()
  if (!intent) return
  if (intent.rackRoom !== undefined) {
    selectedRoom.value = intent.rackRoom
  }
  if (intent.highlightCabinetId) {
    const target = store.racks.find((r) => r.id === intent.highlightCabinetId)
    if (target) focusCabinet(target)
  }
}

watch(() => [store.activeView, store.pendingIntent] as const, () => applyIntentNow(), { immediate: true })
</script>

<style scoped>
.rack-studio {
  flex: 1;
  min-width: 0;
  min-height: 0;
  height: 100%;
  display: flex;
  flex-direction: column;
  background: #f8fafc;
  overflow: hidden;
}
.rack-toolbar {
  min-height: 44px;
  padding: 6px 12px;
  flex-wrap: wrap;
  background: #ffffff;
  border-bottom: 1px solid #e2e8f0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 10px;
}
.rack-tb-left {
  display: flex;
  align-items: center;
  gap: 12px;
  min-width: 0;
  overflow-x: auto;
}
.room-pills {
  display: flex;
  align-items: center;
  gap: 5px;
}
.rm-pill {
  height: 28px;
  padding: 0 10px;
  border: 1px solid #e2e8f0;
  background: #ffffff;
  color: #334155;
  border-radius: 6px;
  font-size: 12px;
  font-weight: 500;
  display: inline-flex;
  align-items: center;
  gap: 5px;
  cursor: pointer;
  white-space: nowrap;
}
.rm-pill.active {
  background: #eff6ff;
  border-color: #3b82f6;
  color: #1d4ed8;
  font-weight: 600;
}
.rm-cnt {
  font-size: 11px;
  padding: 0 5px;
  border-radius: 999px;
  background: rgba(15, 23, 42, 0.06);
}
.rack-tb-actions {
  display: flex;
  align-items: center;
  gap: 6px;
  flex-shrink: 0;
}
.legend {
  display: flex;
  align-items: center;
  gap: 4px;
  flex-shrink: 0;
}
.lg-item {
  font-size: 10.5px;
  font-weight: 600;
  padding: 2px 6px;
  border-radius: 4px;
}
.lg-chassis { background: #dbeafe; color: #1e3a8a; }
.lg-switch { background: #e0f2fe; color: #0369a1; }
.lg-fw { background: #ffedd5; color: #c2410c; }
.lg-router { background: #dcfce7; color: #15803d; }
.lg-srv { background: #f1f5f9; color: #334155; }
.lg-accessory { background: #f3e8ff; color: #6b21a8; }
.lg-conflict { background: #fee2e2; color: #991b1b; }

.rack-body {
  flex: 1;
  min-height: 0;
  display: flex;
  overflow: hidden;
}
.rack-sidebar {
  width: 256px;
  min-width: 256px;
  background: #ffffff;
  border-right: 1px solid #cbd5e1;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.sidebar-tree-sec {
  height: 38%;
  min-height: 150px;
  border-bottom: 1px solid #cbd5e1;
  display: flex;
  flex-direction: column;
  overflow: hidden;
}
.sidebar-pool-sec {
  flex: 1;
  min-height: 0;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  transition: background 0.14s;
}
.sidebar-pool-sec.pool-drop-hover {
  background: #eff6ff;
  outline: 2px dashed #2563eb;
  outline-offset: -3px;
}
.sec-head {
  height: 32px;
  min-height: 32px;
  padding: 0 10px;
  background: #f8fafc;
  border-bottom: 1px solid #e2e8f0;
  display: flex;
  align-items: center;
  justify-content: space-between;
  font-size: 12px;
  font-weight: 700;
  color: #0f172a;
}
.sec-meta {
  font-size: 11px;
  font-weight: 500;
  color: #64748b;
}
.tree-scroll,
.pool-scroll {
  flex: 1;
  min-height: 0;
  overflow-y: auto;
  padding: 8px;
}
.sec-empty {
  padding: 16px 8px;
  text-align: center;
  font-size: 11.5px;
  color: #94a3b8;
}
.tree-region {
  margin-bottom: 8px;
}
.tree-reg-title {
  font-size: 11px;
  font-weight: 700;
  color: #64748b;
  padding: 2px 4px;
}
.tree-room {
  margin-left: 6px;
}
.tree-rm-title {
  font-size: 11.5px;
  font-weight: 600;
  color: #334155;
  padding: 2px 4px;
}
.tree-cab-btn {
  width: 100%;
  border: 1px solid transparent;
  background: transparent;
  border-radius: 5px;
  padding: 4px 8px;
  margin-top: 2px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 11.5px;
  color: #1e293b;
  cursor: pointer;
}
.tree-cab-btn:hover {
  background: #f1f5f9;
}
.tree-cab-btn.active {
  background: #eff6ff;
  border-color: #3b82f6;
  color: #1d4ed8;
  font-weight: 600;
}
.tree-cab-btn.conflict .cab-name::after {
  content: ' !';
  color: #dc2626;
  font-weight: 700;
}
.cab-u {
  font-size: 10.5px;
  color: #64748b;
}
.pool-search-wrap {
  padding: 6px 8px 4px;
  display: flex;
  flex-direction: column;
  gap: 6px;
}
.pool-hint {
  padding: 0 8px 6px;
  font-size: 10.5px;
  color: #64748b;
  line-height: 1.35;
}
.pool-item {
  border: 1px solid #e2e8f0;
  border-radius: 6px;
  padding: 6px 8px;
  margin-bottom: 6px;
  background: #ffffff;
  cursor: grab;
  transition: border-color 0.14s, box-shadow 0.14s;
}
.pool-item:hover {
  border-color: #3b82f6;
  box-shadow: 0 2px 6px rgba(37, 99, 235, 0.12);
}
.pi-row1 {
  display: flex;
  justify-content: space-between;
  align-items: center;
  gap: 6px;
}
.pi-host {
  font-size: 11.5px;
  color: #0f172a;
}
.pi-u {
  font-size: 10.5px;
  padding: 0 5px;
  border-radius: 4px;
  background: #f1f5f9;
  color: #475569;
  font-weight: 600;
}
.pi-sub {
  font-size: 10.5px;
  color: #64748b;
  margin-top: 2px;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.rack-canvas-area {
  flex: 1;
  min-width: 0;
  overflow: auto;
  padding: 14px;
}
.rack-empty {
  height: 100%;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  color: #64748b;
  font-size: 13px;
}
.empty-sub {
  font-size: 12px;
  color: #94a3b8;
  margin-top: 4px;
}
.racks-scroll {
  display: flex;
  gap: 18px;
  align-items: flex-start;
  padding-bottom: 16px;
}
.rack-column {
  min-width: 280px;
  max-width: 280px;
  border: 2px solid #1e293b;
  border-radius: 10px;
  background: #ffffff;
  display: flex;
  flex-direction: column;
  overflow: hidden;
  box-shadow: 0 4px 14px rgba(15, 23, 42, 0.08);
}
.rack-column.highlighted {
  border-color: #2563eb;
  box-shadow: 0 0 0 3px rgba(37, 99, 235, 0.28);
}
.rack-top-bar {
  background: #0f172a;
  color: #f8fafc;
  padding: 7px 10px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 12.5px;
}
.rack-top-bar.conflict {
  background: #991b1b;
}
.cab-region-sub {
  font-size: 10px;
  color: #94a3b8;
}
.u-cap {
  font-size: 11px;
  color: #94a3b8;
  margin-left: 4px;
}
.cab-head-btns {
  display: flex;
  gap: 8px;
}
.rack-conflict-banner {
  display: flex;
  align-items: flex-start;
  gap: 6px;
  background: #fef2f2;
  color: #b91c1c;
  font-size: 11px;
  padding: 6px 10px;
  border-bottom: 1px solid #fecaca;
}
.rack-oob-zone {
  background: #fffbeb;
  border-bottom: 1px solid #fde68a;
  padding: 6px 8px;
}
.oob-title {
  font-size: 10.5px;
  font-weight: 600;
  color: #92400e;
  margin-bottom: 4px;
}
.oob-chips {
  display: flex;
  flex-wrap: wrap;
  gap: 4px;
}
.oob-chip {
  display: inline-flex;
  align-items: center;
  gap: 4px;
  background: #fef3c7;
  border: 1px dashed #d97706;
  color: #78350f;
  border-radius: 4px;
  padding: 2px 6px;
  font-size: 10.5px;
  cursor: grab;
}
.rack-rails {
  display: flex;
  flex-direction: column;
}
.u-row {
  display: flex;
  border-bottom: 1px solid #e2e8f0;
}
.u-ruler {
  width: 50px;
  min-width: 50px;
  background: #f1f5f9;
  border-right: 1px solid #cbd5e1;
  font-size: 10px;
  color: #64748b;
  display: flex;
  align-items: center;
  justify-content: center;
}
.u-device {
  flex: 1;
  padding: 2px 8px;
  display: flex;
  flex-direction: column;
  justify-content: center;
  cursor: pointer;
  overflow: hidden;
  border-bottom: 1px solid rgba(15, 23, 42, 0.08);
}
.u-device.tag-dimmed,
.oob-chip.tag-dimmed {
  opacity: 0.35;
}
.u-device:hover {
  filter: brightness(0.95);
}
.u-device.single-u {
  flex-direction: row;
  align-items: center;
  justify-content: flex-start;
}
.dv-host {
  font-size: 11.5px;
  font-weight: 700;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.u-free {
  flex: 1;
  background: #fafafa;
  transition: background 0.12s;
}
.u-half-grid {
  flex: 1;
  min-width: 0;
  display: grid;
  grid-template-columns: 1fr 1fr;
  gap: 2px;
  background: #e2e8f0;
}
.u-device.half-width {
  padding: 2px 5px;
  min-width: 0;
}
.u-device.half-width.half-cont {
  border-top: none;
  opacity: 0.92;
}
.u-device.half-width .dv-host {
  font-size: 10.5px;
}
.u-free.half-slot {
  min-width: 0;
}
.u-free.drop-hover {
  background: #dbeafe;
  outline: 1.5px dashed #2563eb;
}
.rack-bottom-bar {
  background: #f8fafc;
  border-top: 1px solid #e2e8f0;
  padding: 7px 10px;
  font-size: 11px;
  color: #475569;
  text-align: center;
  display: flex;
  flex-direction: column;
  gap: 2px;
}
.rack-bottom-bar.cap-over {
  background: #fef2f2;
  color: #b91c1c;
}
.cap-line {
  font-size: 10.5px;
  opacity: 0.9;
}
.batch-u-desc {
  font-size: 12.5px;
  color: #475569;
  margin-bottom: 12px;
  line-height: 1.5;
}
.modal-footer-end {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}
</style>
