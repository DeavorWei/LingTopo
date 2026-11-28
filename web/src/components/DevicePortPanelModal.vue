<template>
  <n-modal
    :show="modelValue"
    preset="card"
    :title="device ? `设备端口面板视图 · ${device.hostname} (${device.model})` : '设备端口面板视图'"
    style="width: min(1060px, 95vw)"
    @update:show="(v: boolean) => $emit('update:modelValue', v)"
  >
    <div v-if="device" class="panel-shell">
      <div class="panel-summary">
        <div class="summary-left">
          <n-tag size="small" type="info" :bordered="false">{{ device.vendor }} {{ device.category }}</n-tag>
          <span class="sum-stat">
            端口占用：<strong>{{ device.used_ports }}</strong> / {{ device.total_ports }}
            ({{ usagePct }}%)
          </span>
          <n-progress
            type="line"
            :percentage="usagePct"
            :show-indicator="false"
            :height="6"
            style="width: 140px"
            color="#2563eb"
          />
        </div>
        <div class="summary-filters">
          <n-radio-group v-model:value="statusFilter" size="small">
            <n-radio-button value="all">全部 ({{ ports.length }})</n-radio-button>
            <n-radio-button value="free">空闲 ({{ freeCount }})</n-radio-button>
            <n-radio-button value="occupied">已连线 ({{ occupiedCount }})</n-radio-button>
          </n-radio-group>
          <n-input v-model:value="keyword" size="small" clearable placeholder="搜索端口/对端..." style="width: 170px" />
        </div>
      </div>

      <div class="panel-legend">
        <span><i class="swatch free"></i>空闲</span>
        <span><i class="swatch normal"></i>普通连线</span>
        <span><i class="swatch peer"></i>peer-link</span>
        <span><i class="swatch dad"></i>dad</span>
        <span><i class="swatch stack"></i>stack-link</span>
        <span><i class="swatch mgmt"></i>管理/Console</span>
        <span class="hint">点击空闲端口发起连线；点击已连线端口查看对端或切换速率</span>
      </div>

      <div v-if="loading" class="panel-loading">加载端口面板数据中...</div>
      <div v-else-if="portGroups.length === 0" class="panel-empty">暂无匹配的端口</div>

      <div v-else class="chassis-faceplate">
        <div v-for="grp in portGroups" :key="grp.key" class="slot-module">
          <div class="slot-hdr">
            <span>{{ grp.title }}</span>
            <span class="slot-sub">{{ grp.free }} 空闲 / {{ grp.items.length }} 口</span>
          </div>
          <div class="port-matrix">
            <div v-for="rowIdx in [0, 1]" :key="rowIdx" class="port-matrix-row">
              <div
                v-for="p in grp.rows[rowIdx]"
                :key="p.id"
                class="port-cell"
                :class="[portStatusClass(p), { active: activePort?.id === p.id }]"
                :title="portTooltip(p)"
                @click="onSelectPort(p)"
              >
                <div class="port-num">{{ shortPortIndex(p.port_name) }}</div>
                <div class="port-socket" :class="p.connector === 'RJ45' ? 'rj45' : 'sfp'">
                  <span class="socket-notch"></span>
                </div>
                <div class="port-rate">{{ p.port_rate }}</div>
              </div>
            </div>
          </div>
        </div>
      </div>

      <!-- Selected Port Inspector Bar -->
      <div v-if="activePort" class="port-detail-bar">
        <div class="detail-main">
          <strong>{{ activePort.port_name }}</strong>
          <n-tag size="tiny" :bordered="false">{{ activePort.connector }}</n-tag>
          <n-tag size="tiny" type="primary" :bordered="false">{{ activePort.port_rate }}</n-tag>
          <template v-if="activePortLink">
            <span class="peer-text">
              对端：<strong>{{ activePortPeerName }}</strong>
              （{{ activePortLink.link_usage }} · {{ activePortLink.fiber_type || '未填线缆' }}）
            </span>
          </template>
          <span v-else class="peer-free">当前端口空闲，可直接从此端口发起连线</span>
        </div>
        <div class="detail-actions">
          <n-dropdown
            v-if="(activePort.supported_rates?.length || 0) > 1"
            trigger="click"
            :options="activePort.supported_rates.map((r) => ({ label: `切换速率为 ${r}`, key: r }))"
            @select="(r: string) => switchPortRate(activePort!, r)"
          >
            <n-button size="tiny" secondary>切换速率 ({{ activePort.port_rate }})</n-button>
          </n-dropdown>

          <n-button
            v-if="!activePort.occupied_link_id"
            size="tiny"
            type="primary"
            @click="$emit('connect-from-port', { deviceId: device.id, interfaceId: activePort.id })"
          >
            从此端口创建连线
          </n-button>
          <template v-else-if="activePortLink">
            <n-button size="tiny" secondary type="primary" @click="$emit('edit-link', activePortLink)">
              编辑此连线
            </n-button>
            <n-button size="tiny" secondary @click="jumpToPeerDevice">
              定位对端设备
            </n-button>
          </template>
        </div>
      </div>
    </div>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, computed, watch } from 'vue'
import { NModal, NTag, NProgress, NRadioGroup, NRadioButton, NInput, NButton, NDropdown, useMessage, useDialog } from 'naive-ui'
import { api } from '@/api/client'
import { useWorkspaceStore } from '@/stores/workspace'
import type { DeviceInterface, ProjectDevice, ProjectLink } from '@/types/models'

const props = defineProps<{
  modelValue: boolean
  device: ProjectDevice | null
}>()

const emit = defineEmits<{
  (e: 'update:modelValue', v: boolean): void
  (e: 'connect-from-port', payload: { deviceId: string; interfaceId: string }): void
  (e: 'edit-link', link: ProjectLink): void
  (e: 'focus-device', deviceId: string): void
}>()

const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()

const loading = ref(false)
const ports = ref<DeviceInterface[]>([])
const statusFilter = ref<'all' | 'free' | 'occupied'>('all')
const keyword = ref('')
const activePort = ref<DeviceInterface | null>(null)

const freeCount = computed(() => ports.value.filter((p) => !p.occupied_link_id).length)
const occupiedCount = computed(() => ports.value.filter((p) => !!p.occupied_link_id).length)
const usagePct = computed(() => {
  if (!props.device?.total_ports) return 0
  return Math.min(100, Math.round((props.device.used_ports / props.device.total_ports) * 100))
})

const linkById = computed(() => {
  const m: Record<string, ProjectLink> = {}
  for (const l of store.links) m[l.id] = l
  return m
})

const activePortLink = computed(() => {
  if (!activePort.value?.occupied_link_id) return null
  return linkById.value[activePort.value.occupied_link_id] || null
})

const activePortPeerName = computed(() => {
  const lnk = activePortLink.value
  if (!lnk || !props.device) return ''
  return lnk.src_device_id === props.device.id
    ? `${lnk.dst_hostname}:${lnk.dst_port_name}`
    : `${lnk.src_hostname}:${lnk.src_port_name}`
})

async function loadPorts() {
  if (!store.currentProject || !props.device) return
  loading.value = true
  activePort.value = null
  try {
    ports.value = (await api.listDeviceInterfaces(store.currentProject.id, props.device.id)) || []
    if (ports.value.length > 0) {
      activePort.value = ports.value[0]
    }
  } catch (e: any) {
    message.error(`加载端口列表失败: ${e.message}`)
  } finally {
    loading.value = false
  }
}

watch(
  () => [props.modelValue, props.device?.id],
  ([open]) => {
    if (open && props.device) {
      void loadPorts()
    }
  },
  { immediate: true }
)

const filteredPorts = computed(() => {
  const kw = keyword.value.trim().toLowerCase()
  return ports.value.filter((p) => {
    if (statusFilter.value === 'free' && p.occupied_link_id) return false
    if (statusFilter.value === 'occupied' && !p.occupied_link_id) return false
    if (!kw) return true
    return (
      p.port_name.toLowerCase().includes(kw) ||
      p.port_rate.toLowerCase().includes(kw) ||
      (p.peer_summary || '').toLowerCase().includes(kw)
    )
  })
})

const portGroups = computed(() => {
  const map = new Map<string, DeviceInterface[]>()
  for (const p of filteredPorts.value) {
    const key = p.slot_no ? `Slot ${p.slot_no}` : p.interface_spec_code || '默认面板'
    const arr = map.get(key) || []
    arr.push(p)
    map.set(key, arr)
  }
  const out: { key: string; title: string; free: number; items: DeviceInterface[]; rows: [DeviceInterface[], DeviceInterface[]] }[] = []
  for (const [key, items] of map.entries()) {
    const top: DeviceInterface[] = []
    const bottom: DeviceInterface[] = []
    items.forEach((p, idx) => {
      if (idx % 2 === 0) top.push(p)
      else bottom.push(p)
    })
    out.push({
      key,
      title: key,
      free: items.filter((x) => !x.occupied_link_id).length,
      items,
      rows: [top, bottom]
    })
  }
  return out
})

function portStatusClass(p: DeviceInterface): string {
  if (!p.occupied_link_id) return 'st-free'
  const lnk = linkById.value[p.occupied_link_id]
  if (!lnk) return 'st-normal'
  if (lnk.link_usage === 'peer-link') return 'st-peer'
  if (lnk.link_usage === 'dad') return 'st-dad'
  if (lnk.link_usage === 'stack-link') return 'st-stack'
  if (lnk.link_usage === 'mgmt' || lnk.link_usage === 'console') return 'st-mgmt'
  return 'st-normal'
}

function shortPortIndex(portName: string): string {
  const m = portName.match(/(\d+)$/)
  if (m) return m[1]
  return portName.slice(0, 6)
}

function portTooltip(p: DeviceInterface): string {
  if (!p.occupied_link_id) return `${p.port_name} (${p.connector} · ${p.port_rate}) - 空闲`
  return `${p.port_name} (${p.port_rate}) → ${p.peer_summary || '已连线'}`
}

function onSelectPort(p: DeviceInterface) {
  activePort.value = p
}

async function switchPortRate(p: DeviceInterface, rate: string) {
  if (!store.currentProject) return
  const pid = store.currentProject.id
  const runSwitch = async (confirmLinked: boolean) => {
    const res = await api.switchInterfaceRate(pid, p.id, rate, confirmLinked)
    await Promise.all([loadPorts(), store.reloadProjectAll()])
    message.success(`${p.port_name} 已切换为 ${rate}`)
    if (res?.warnings?.length) {
      message.warning(`速率变更提示：${res.warnings[0]}`)
    }
  }
  try {
    await runSwitch(false)
  } catch (e: any) {
    if (e?.status === 409 && e?.data?.requires_confirm) {
      dialog.warning({
        title: '已连线端口速率切换保护',
        content: e.message,
        positiveText: '确认切换并复核链路',
        negativeText: '取消',
        onPositiveClick: async () => {
          try {
            await runSwitch(true)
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

function jumpToPeerDevice() {
  const lnk = activePortLink.value
  if (!lnk || !props.device) return
  const peerId = lnk.src_device_id === props.device.id ? lnk.dst_device_id : lnk.src_device_id
  emit('update:modelValue', false)
  emit('focus-device', peerId)
}
</script>

<style scoped>
.panel-shell {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.panel-summary {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
}
.summary-left,
.summary-filters {
  display: flex;
  align-items: center;
  gap: 10px;
  flex-wrap: wrap;
}
.sum-stat {
  font-size: 13px;
  color: #334155;
}
.panel-legend {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 14px;
  font-size: 12px;
  color: #475569;
  background: #f8fafc;
  padding: 6px 10px;
  border-radius: 6px;
  border: 1px solid #e2e8f0;
}
.panel-legend .hint {
  margin-left: auto;
  color: #64748b;
}
.swatch {
  display: inline-block;
  width: 10px;
  height: 10px;
  border-radius: 2px;
  margin-right: 4px;
  vertical-align: middle;
}
.swatch.free {
  background: #475569;
}
.swatch.normal {
  background: #2563eb;
}
.swatch.peer {
  background: #7e22ce;
}
.swatch.dad {
  background: #d97706;
}
.swatch.stack {
  background: #059669;
}
.swatch.mgmt {
  background: #64748b;
}
.chassis-faceplate {
  background: #1e293b;
  border-radius: 10px;
  padding: 14px;
  max-height: 430px;
  overflow: auto;
  display: flex;
  flex-direction: column;
  gap: 14px;
}
.slot-module {
  background: #0f172a;
  border: 1px solid #334155;
  border-radius: 8px;
  padding: 10px 12px;
}
.slot-hdr {
  display: flex;
  justify-content: space-between;
  color: #e2e8f0;
  font-size: 12px;
  font-weight: 700;
  margin-bottom: 8px;
}
.slot-sub {
  font-weight: 400;
  color: #94a3b8;
}
.port-matrix {
  display: flex;
  flex-direction: column;
  gap: 6px;
  overflow-x: auto;
}
.port-matrix-row {
  display: flex;
  gap: 5px;
}
.port-cell {
  width: 34px;
  min-width: 34px;
  padding: 3px 2px;
  border-radius: 4px;
  border: 1.5px solid #334155;
  background: #1e293b;
  display: flex;
  flex-direction: column;
  align-items: center;
  gap: 2px;
  cursor: pointer;
  user-select: none;
  transition: transform 0.1s, border-color 0.1s;
}
.port-cell:hover {
  transform: translateY(-1px);
  border-color: #93c5fd;
}
.port-cell.active {
  border-color: #f59e0b !important;
  box-shadow: 0 0 0 2px rgba(245, 158, 11, 0.35);
}
.port-num {
  font-size: 9.5px;
  color: #cbd5e1;
  font-family: Consolas, monospace;
}
.port-socket {
  width: 22px;
  height: 14px;
  border-radius: 2px;
  background: #334155;
  position: relative;
}
.port-cell.st-normal .port-socket {
  background: #2563eb;
}
.port-cell.st-peer .port-socket {
  background: #7e22ce;
}
.port-cell.st-dad .port-socket {
  background: #d97706;
}
.port-cell.st-stack .port-socket {
  background: #059669;
}
.port-cell.st-mgmt .port-socket {
  background: #64748b;
}
.socket-notch {
  position: absolute;
  top: 2px;
  left: 6px;
  right: 6px;
  height: 3px;
  background: rgba(15, 23, 42, 0.55);
}
.port-rate {
  font-size: 8.5px;
  color: #94a3b8;
  font-family: Consolas, monospace;
}
.port-detail-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  background: #f8fafc;
  border: 1px solid #cbd5e1;
  border-radius: 8px;
  padding: 10px 12px;
  font-size: 12.5px;
}
.detail-main {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 8px;
}
.detail-actions {
  display: flex;
  align-items: center;
  gap: 8px;
}
.peer-text {
  color: #1e293b;
}
.peer-free {
  color: #64748b;
}
.panel-loading,
.panel-empty {
  padding: 36px;
  text-align: center;
  color: #64748b;
}
</style>
