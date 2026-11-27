<template>
  <n-drawer
    :show="modelValue"
    width="88%"
    placement="right"
    @update:show="$emit('update:modelValue', $event)"
  >
    <n-drawer-content title="机柜立面排布图 (Rack Elevation)" closable>
      <div v-if="store.racks.length === 0" class="rack-empty">
        当前工程暂无已填写「机房 + 机柜编号」的设备。为设备设置机房、机柜和起始 U 位后，将在此实时生成 42U→1U 机柜立面图。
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
              <n-popover placement="bottom" trigger="click" :width="210">
                <template #trigger>
                  <n-button text size="tiny" style="color: #93c5fd">设U高</n-button>
                </template>
                <div style="display: flex; flex-direction: column; gap: 8px">
                  <div style="font-size: 12px; color: #334155">调整机柜总高度 (U)：</div>
                  <n-select
                    :value="cab.total_u"
                    :options="uHeightOptions"
                    size="small"
                    @update:value="(val: number) => changeCabinetTotalU(cab, val)"
                  />
                </div>
              </n-popover>
            </div>

            <div v-if="cab.has_conflict" class="rack-conflict-banner">
              <AlertTriangle :size="14" style="flex-shrink: 0" />
              <span>{{ cab.conflicts.join('；') }}</span>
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
                  @click="selectDeviceFromRack(row.device.device_id)"
                >
                  <div class="dv-host mono">{{ row.device.hostname }}</div>
                  <div class="dv-model">{{ row.device.model }}</div>
                </div>
                <div v-else class="u-free"></div>
              </div>
            </div>

            <div class="rack-bottom-bar tabular-nums">
              已用 {{ cab.used_u }}U / 空闲 {{ Math.max(0, cab.total_u - cab.used_u) }}U · {{ cab.device_count }} 台设备
            </div>
          </div>
        </div>
      </div>
    </n-drawer-content>
  </n-drawer>
</template>

<script setup lang="ts">
import { ref, computed } from 'vue'
import { NDrawer, NDrawerContent, NRadioGroup, NRadioButton, NPopover, NButton, NSelect, useMessage } from 'naive-ui'
import { AlertTriangle } from 'lucide-vue-next'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { ProjectCabinet, RackDeviceSlot } from '@/types/models'

defineProps<{ modelValue: boolean }>()
const emit = defineEmits<{ (e: 'update:modelValue', v: boolean): void }>()

const store = useWorkspaceStore()
const message = useMessage()
const selectedRoom = ref('')

const uHeightOptions = [
  { value: 42, label: '42U (标准机柜)' },
  { value: 45, label: '45U' },
  { value: 47, label: '47U' },
  { value: 48, label: '48U (高密机柜)' }
]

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
  if (dv.form_factor === 'chassis' || dv.role?.includes('核心')) return 'lg-chassis'
  if (dv.category === 'Firewall') return 'lg-fw'
  if (dv.category === 'Router') return 'lg-router'
  if (dv.category === 'Server') return 'lg-srv'
  return 'lg-switch'
}

async function changeCabinetTotalU(cab: ProjectCabinet, newTotalU: number) {
  if (!store.currentProject) return
  try {
    await api.updateRack(store.currentProject.id, cab.id, {
      total_u: newTotalU,
      sort_order: cab.sort_order,
      remark: cab.remark
    })
    await store.reloadProjectAll()
    message.success(`机柜 ${cab.cabinet} 高度已更新为 ${newTotalU}U`)
  } catch (e: any) {
    message.error(e.message)
  }
}

function selectDeviceFromRack(deviceId: string) {
  store.selectedDeviceId = deviceId
  emit('update:modelValue', false)
}
</script>

<style scoped>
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
  justify-content: space-between;
  gap: 6px;
}

.dv-host {
  font-size: 11.5px;
  font-weight: 700;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.dv-model {
  font-size: 10px;
  opacity: 0.8;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}

.u-free {
  flex: 1;
  background: #fafafa;
}

.rack-bottom-bar {
  background: #f8fafc;
  border-top: 1px solid #e2e8f0;
  padding: 7px 10px;
  font-size: 11.5px;
  color: #475569;
  text-align: center;
}
</style>
