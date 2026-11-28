<template>
  <n-drawer
    :show="modelValue"
    width="88%"
    placement="right"
    @update:show="$emit('update:modelValue', $event)"
  >
    <n-drawer-content closable>
      <template #header>
        <div class="rack-drawer-header">
          <span>机柜立面排布图 (Rack Elevation · 支持直接拖拽设备调整U位或跨机柜)</span>
          <div style="display: flex; gap: 8px">
            <n-button size="small" secondary @click="exportRackSVG">
              导出立面 SVG
            </n-button>
            <n-tooltip :disabled="hasHeadlessPDF" trigger="hover">
              <template #trigger>
                <n-button size="small" secondary :disabled="!hasHeadlessPDF" @click="exportRackPDF">
                  导出立面 PDF
                </n-button>
              </template>
              未检测到本机 Chrome/Edge，无法导出 PDF，请使用矢量 SVG
            </n-tooltip>
            <n-button size="small" secondary type="primary" @click="openBatchUModal">
              批量调整U高
            </n-button>
          </div>
        </div>
      </template>

      <div v-if="store.racks.length === 0" class="rack-empty">
        当前工程暂无已填写「机房 + 机柜编号」的设备。为设备设置机房、机柜和起始 U 位后，将在此实时生成 {{ store.projectSettings.default_rack_u || 42 }}U→1U 机柜立面图。
      </div>

      <div v-else class="rack-drawer-body">
        <div class="room-tabs">
          <n-radio-group v-model:value="selectedRoom" size="small">
            <n-radio-button value="">全部机房 ({{ store.racks.length }} 柜)</n-radio-button>
            <n-radio-button v-for="rm in rackRooms" :key="rm" :value="rm">{{ rm }}</n-radio-button>
          </n-radio-group>

          <div class="legend">
            <span class="lg-item lg-chassis">核心/框式</span>
            <span class="lg-item lg-switch">盒式交换机</span>
            <span class="lg-item lg-fw">防火墙</span>
            <span class="lg-item lg-router">路由器</span>
            <span class="lg-item lg-srv">服务器</span>
            <span class="lg-item lg-accessory">机柜附件</span>
            <span class="lg-item lg-conflict">U位冲突</span>
          </div>
        </div>

        <div class="racks-scroll">
          <div v-for="cab in filteredRacks" :key="cab.id" class="rack-column">
            <div class="rack-top-bar" :class="{ conflict: cab.has_conflict }">
              <div>
                <strong>{{ cab.room }} · {{ cab.cabinet }}</strong>
                <span class="u-cap">({{ cab.total_u }}U)</span>
              </div>
              <n-popover placement="bottom" trigger="click" :width="290">
                <template #trigger>
                  <n-button text size="tiny" style="color: #93c5fd">机柜参数</n-button>
                </template>
                <div style="display: flex; flex-direction: column; gap: 10px">
                  <div style="font-size: 12px; color: #334155">调整机柜总高度 (U)：</div>
                  <RackUHeightPicker
                    :model-value="cab.total_u"
                    compact
                    @update:model-value="(val: number) => changeCabinetTotalU(cab, val)"
                  />
                  <div style="font-size: 12px; color: #334155; border-top: 1px solid #e2e8f0; padding-top: 8px">
                    功耗与承重上限告警阈值 (E3，0 表示不限制)：
                  </div>
                  <div style="display: flex; gap: 6px; align-items: center">
                    <span style="font-size: 11px; width: 66px">功耗上限(W)</span>
                    <n-input-number
                      :value="cab.max_power_w || 0"
                      :min="0"
                      :max="100000"
                      size="tiny"
                      style="flex: 1"
                      @update:value="(v: number | null) => saveCabinetCaps(cab, v ?? 0, cab.max_weight_kg || 0)"
                    />
                  </div>
                  <div style="display: flex; gap: 6px; align-items: center">
                    <span style="font-size: 11px; width: 66px">承重上限(kg)</span>
                    <n-input-number
                      :value="cab.max_weight_kg || 0"
                      :min="0"
                      :max="5000"
                      size="tiny"
                      style="flex: 1"
                      @update:value="(v: number | null) => saveCabinetCaps(cab, cab.max_power_w || 0, v ?? 0)"
                    />
                  </div>
                </div>
              </n-popover>
            </div>

            <div v-if="cab.has_conflict" class="rack-conflict-banner">
              <AlertTriangle :size="14" style="flex-shrink: 0" />
              <span>{{ cab.conflicts.join('；') }}</span>
            </div>

            <div v-if="getOutOfBoundsDevices(cab).length > 0" class="rack-oob-zone">
              <div class="oob-title">越界 U 位设备（可拖拽回下方空闲 U 位）：</div>
              <div class="oob-chips">
                <div
                  v-for="dv in getOutOfBoundsDevices(cab)"
                  :key="dv.device_id"
                  class="oob-chip"
                  draggable="true"
                  :title="`${dv.hostname} (当前 U${dv.u_start}-U${dv.u_end} 超出 ${cab.total_u}U 范围，拖拽可归位)`"
                  @dragstart="onDeviceDragStart(dv, $event)"
                  @dragend="onDeviceDragEnd"
                  @click="selectDeviceFromRack(dv.device_id)"
                >
                  <span class="mono">{{ dv.hostname }}</span>
                  <span class="oob-u">U{{ dv.u_start }}-U{{ dv.u_end }}</span>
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
                  v-if="row.device"
                  class="u-device"
                  :class="[deviceColorClass(row.device), { 'single-u': row.span === 1 }]"
                  draggable="true"
                  :title="`${row.device.hostname} (${row.device.model}${row.device.role ? ' · ' + row.device.role : ''}) · 拖拽可调整U位`"
                  @dragstart="onDeviceDragStart(row.device, $event)"
                  @dragend="onDeviceDragEnd"
                  @click="selectDeviceFromRack(row.device.device_id)"
                >
                  <div class="dv-host mono">{{ row.device.hostname }}</div>
                </div>
                <div
                  v-else
                  class="u-free"
                  :class="{ 'drop-hover': dropHoverKey === `${cab.id}:${row.u}` }"
                  @dragover.prevent="onFreeDragOver(cab.id, row.u)"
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
      </div>
    </n-drawer-content>
  </n-drawer>

  <n-modal
    v-model:show="batchUModalVisible"
    preset="card"
    title="批量调整项目机柜 U 高"
    style="width: min(520px, 92vw)"
    :mask-closable="false"
  >
    <div class="batch-u-body">
      <div class="batch-u-desc">
        调整后将同步更新「项目设置」中的默认机柜 U 高，并将当前项目全部 {{ store.racks.length }} 个机柜批量调整为所选 U 高。
      </div>
      <RackUHeightPicker v-model="batchRackU" />
    </div>
    <template #footer>
      <div class="modal-footer-end">
        <n-button @click="batchUModalVisible = false">取消</n-button>
        <n-button type="primary" :loading="savingBatchU" @click="applyBatchRackU">
          确认批量调整
        </n-button>
      </div>
    </template>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { NDrawer, NDrawerContent, NRadioGroup, NRadioButton, NPopover, NButton, NModal, NInputNumber, NTooltip, useMessage, useDialog } from 'naive-ui'
import { AlertTriangle } from 'lucide-vue-next'
import RackUHeightPicker from '@/components/RackUHeightPicker.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { ProjectCabinet, RackDeviceSlot } from '@/types/models'

defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ (e: 'update:modelValue', v: boolean): void }>()

const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()
const selectedRoom = ref('')
const batchUModalVisible = ref(false)
const batchRackU = ref(42)
const savingBatchU = ref(false)
const hasHeadlessPDF = computed(() => Boolean(store.systemInfo?.headless_pdf))

function getOutOfBoundsDevices(cab: ProjectCabinet): RackDeviceSlot[] {
  return cab.devices.filter((dv) => dv.u_start < 1 || dv.u_start > cab.total_u || dv.u_end > cab.total_u)
}

const rackRooms = computed(() => {
  const s = new Set<string>()
  for (const r of store.racks) s.add(r.room)
  return Array.from(s)
})

const filteredRacks = computed(() =>
  selectedRoom.value ? store.racks.filter((r) => r.room === selectedRoom.value) : store.racks
)

interface RenderedRow {
  u: number
  span: number
  device: RackDeviceSlot | null
}

function buildRackRows(cab: ProjectCabinet): RenderedRow[] {
  const topMap = new Map<number, RackDeviceSlot>()
  const covered = new Set<number>()

  for (const dv of cab.devices) {
    const top = Math.min(dv.u_end, cab.total_u)
    const bot = Math.max(dv.u_start, 1)
    if (top < bot) continue
    let overlap = false
    for (let u = bot; u <= top; u++) {
      if (covered.has(u)) overlap = true
    }
    if (!overlap) {
      topMap.set(top, dv)
      for (let u = bot; u <= top; u++) covered.add(u)
    } else {
      for (let u = bot; u <= top; u++) {
        if (!topMap.has(u)) {
          topMap.set(u, { ...dv, u_start: u, u_end: u, u_height: 1, has_conflict: true })
        }
      }
    }
  }

  const out: RenderedRow[] = []
  let u = cab.total_u
  while (u >= 1) {
    const dv = topMap.get(u)
    if (dv) {
      const span = Math.max(1, Math.min(u, dv.u_end) - Math.max(1, dv.u_start) + 1)
      out.push({ u, span, device: dv })
      u -= span
    } else {
      out.push({ u, span: 1, device: null })
      u -= 1
    }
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

const draggingDeviceId = ref<string | null>(null)
const dropHoverKey = ref('')

function isPowerOver(cab: ProjectCabinet) {
  return Boolean(cab.max_power_w && cab.max_power_w > 0 && (cab.total_power_w || 0) > cab.max_power_w)
}

function isWeightOver(cab: ProjectCabinet) {
  return Boolean(cab.max_weight_kg && cab.max_weight_kg > 0 && (cab.total_weight_kg || 0) > cab.max_weight_kg)
}

function onDeviceDragStart(dv: RackDeviceSlot, ev: DragEvent) {
  draggingDeviceId.value = dv.device_id
  if (ev.dataTransfer) {
    ev.dataTransfer.effectAllowed = 'move'
    ev.dataTransfer.setData('text/plain', dv.device_id)
  }
}

function onDeviceDragEnd() {
  draggingDeviceId.value = null
  dropHoverKey.value = ''
}

function onFreeDragOver(cabId: string, u: number) {
  if (!draggingDeviceId.value) return
  dropHoverKey.value = `${cabId}:${u}`
}

async function onFreeDrop(cab: ProjectCabinet, uStart: number) {
  const devId = draggingDeviceId.value
  onDeviceDragEnd()
  if (!devId || !store.currentProject) return
  try {
    await api.moveDeviceRackSlot(store.currentProject.id, devId, {
      region: cab.region || '',
      room: cab.room,
      cabinet: cab.cabinet,
      u_start: uStart
    })
    await store.reloadProjectAll()
    message.success(`已将设备调整至 ${cab.room} · ${cab.cabinet} 机柜 U${uStart}`)
  } catch (e: any) {
    message.error(e.message)
  }
}

async function saveCabinetCaps(cab: ProjectCabinet, maxPowerW: number, maxWeightKg: number) {
  if (!store.currentProject) return
  try {
    await api.updateRackCapacities(store.currentProject.id, cab.id, {
      max_power_w: maxPowerW,
      max_weight_kg: maxWeightKg
    })
    await store.reloadProjectAll()
  } catch (e: any) {
    message.error(e.message)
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

async function changeCabinetTotalU(cab: ProjectCabinet, newTotalU: number) {
  if (!store.currentProject || newTotalU === cab.total_u) return
  const pid = store.currentProject.id
  try {
    await api.updateRack(pid, cab.id, {
      total_u: newTotalU,
      sort_order: cab.sort_order,
      remark: cab.remark
    })
    await store.reloadProjectAll()
    message.success(`机柜 ${cab.cabinet} 高度已更新为 ${newTotalU}U`)
  } catch (e: any) {
    if (String(e.message || '').includes('缩容保护')) {
      dialog.warning({
        title: '机柜缩容安全保护',
        content: e.message,
        positiveText: '仍要强制缩小 (标红冲突)',
        negativeText: '取消',
        onPositiveClick: async () => {
          try {
            await api.updateRack(pid, cab.id, {
              total_u: newTotalU,
              sort_order: cab.sort_order,
              remark: cab.remark,
              force: true
            })
            await store.reloadProjectAll()
            message.warning(`机柜 ${cab.cabinet} 已强制调整为 ${newTotalU}U，请及时处理 U 位超限冲突`)
          } catch (err2: any) {
            message.error(err2.message)
          }
        }
      })
      return
    }
    message.error(e.message)
  }
}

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

function selectDeviceFromRack(deviceId: string) {
  store.selectedDeviceId = deviceId
  emit('update:modelValue', false)
}
</script>

<style scoped>
.rack-drawer-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  width: 100%;
  gap: 12px;
}

.batch-u-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}

.batch-u-desc {
  font-size: 13px;
  color: #475569;
  line-height: 1.5;
}

.modal-footer-end {
  display: flex;
  justify-content: flex-end;
  gap: 8px;
}

.rack-empty {
  padding: 56px;
  text-align: center;
  color: #64748b;
}

.room-tabs {
  display: flex;
  justify-content: space-between;
  align-items: center;
  margin-bottom: 16px;
  flex-wrap: wrap;
  gap: 10px;
}

.legend {
  display: flex;
  gap: 8px;
  font-size: 12px;
  flex-wrap: wrap;
}

.lg-item {
  padding: 2px 9px;
  border-radius: 6px;
  font-weight: 600;
}

.lg-chassis {
  background: #1e3a8a;
  color: #ffffff;
}

.lg-switch {
  background: #dbeafe;
  color: #1e3a8a;
}

.lg-fw {
  background: #ffedd5;
  color: #9a3412;
}

.lg-router {
  background: #ccfbf1;
  color: #115e59;
}

.lg-srv {
  background: #e2e8f0;
  color: #334155;
}

.lg-accessory {
  background: #f3e8ff;
  color: #6b21a8;
}

.lg-conflict {
  background: #fee2e2;
  color: #991b1b;
}

.racks-scroll {
  display: flex;
  gap: 20px;
  overflow-x: auto;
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

.rack-top-bar {
  background: #0f172a;
  color: #f8fafc;
  padding: 8px 12px;
  display: flex;
  justify-content: space-between;
  align-items: center;
  font-size: 13px;
}

.rack-top-bar.conflict {
  background: #991b1b;
}

.u-cap {
  font-size: 11px;
  color: #94a3b8;
  margin-left: 4px;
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

.oob-u {
  font-size: 10px;
  opacity: 0.85;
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
  transition: filter 0.12s;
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
</style>
