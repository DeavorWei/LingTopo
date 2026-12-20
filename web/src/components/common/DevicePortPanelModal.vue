<template>
  <n-modal
    :show="store.portPanelVisible && Boolean(store.portPanelDevice)"
    preset="card"
    class="device-port-panel-modal"
    style="width: min(1140px, 95vw)"
    :segmented="{ content: true }"
    @update:show="onUpdateShow"
  >
    <template #header>
      <div v-if="store.portPanelDevice" class="ppm-header">
        <div class="ppm-title-group">
          <span class="ppm-badge">{{ store.portPanelDevice.category }}</span>
          <strong class="ppm-hostname mono">{{ store.portPanelDevice.hostname }}</strong>
          <span class="ppm-model">{{ store.portPanelDevice.vendor }} · {{ store.portPanelDevice.model }}</span>
        </div>
        <div class="ppm-header-right">
          <div class="ppm-usage tabular-nums">
            端口占用 <strong>{{ visibleOccupiedCount }} / {{ visiblePorts.length }}</strong>
          </div>
          <n-dropdown
            trigger="click"
            :options="singleExportOptions"
            @select="onSingleExportSelect"
          >
            <n-button
              size="tiny"
              type="primary"
              secondary
              class="ppm-export-btn"
              :loading="exportingSingle"
              :disabled="loadingPorts || fullLayout.totalPorts === 0"
            >
              <template #icon><Download :size="12" /></template>
              导出端口图 ▾
            </n-button>
          </n-dropdown>
        </div>
      </div>
    </template>

    <div v-if="store.portPanelDevice" class="ports-modal-body">
      <div class="ports-filter-row">
        <div class="ports-filter-left">
          <n-radio-group v-model:value="portStatusFilter" size="small">
            <n-radio-button value="all">全部 ({{ visiblePorts.length }})</n-radio-button>
            <n-radio-button value="free">空闲 ({{ freePortCount }})</n-radio-button>
            <n-radio-button value="occupied">已占 ({{ occupiedPortCount }})</n-radio-button>
          </n-radio-group>
          <n-checkbox v-model:checked="showOobPorts" class="ppm-oob-toggle">
            显示管理/Console口<span v-if="oobPortCount > 0" class="tabular-nums"> ({{ oobPortCount }})</span>
          </n-checkbox>
          <div class="ports-legend" aria-label="端口状态图例">
            <span class="legend-item"><i class="legend-swatch is-free"></i>未插线</span>
            <span class="legend-item"><i class="legend-swatch is-occupied"></i>已插线</span>
          </div>
        </div>
        <n-input
          v-model:value="portKeyword"
          size="small"
          clearable
          placeholder="搜索端口/对端..."
          style="width: 210px"
        />
      </div>

      <div v-if="loadingPorts" class="panel-loading">加载端口数据中...</div>
      <div v-else-if="filteredLayout.rows.length === 0" class="panel-empty">
        {{ oobPortCount > 0 && !showOobPorts && ports.length === oobPortCount ? '当前设备仅含管理/Console口，勾选上方「显示管理/Console口」可查看' : '暂无匹配端口' }}
      </div>
      <div v-else class="chassis-faceplate">
        <div v-for="row in filteredLayout.rows" :key="row.key" class="slot-module">
          <div v-if="row.isChassisSlot || row.isOobRow" class="slot-hdr">
            <span>{{ row.title }}</span>
            <span class="slot-sub">{{ row.free }} 空闲 / {{ row.total }} 口</span>
          </div>
          <div class="faceplate-row-scroll">
            <div class="faceplate-sections-track">
              <div
                v-for="(sec, sIdx) in row.sections"
                :key="sec.key"
                class="faceplate-section"
                :class="{ 'has-divider': sIdx > 0, 'is-oob': sec.isOob }"
              >
                <div class="section-hdr">
                  <span>{{ sec.title }}</span>
                  <span class="section-sub tabular-nums">{{ sec.total }}口</span>
                </div>
                <div class="port-matrix">
                  <div v-for="rowIdx in [0, 1]" :key="rowIdx" class="port-matrix-row">
                    <div
                      v-for="p in sec.rows[rowIdx]"
                      :key="p.id"
                      class="port-cell"
                      :class="[portStatusClass(p), { active: activePort?.id === p.id }]"
                      :title="portTooltip(p)"
                      @click="activePort = p"
                    >
                      <div class="port-num">{{ shortPortIndex(p.port_name) }}</div>
                      <div class="port-socket" :class="p.connector === 'RJ45' ? 'rj45' : 'sfp'">
                        <span class="socket-notch"></span>
                      </div>
                      <div class="port-rate">{{ shortPortRate(p.port_rate) }}</div>
                    </div>
                  </div>
                </div>
              </div>
            </div>
          </div>
        </div>
      </div>

      <div v-if="activePort" class="port-detail-card">
        <div class="detail-line">
          <strong class="mono">{{ activePort.port_name }}</strong>
          <n-tag size="tiny" :bordered="false">{{ activePort.connector }}</n-tag>
          <n-tag size="tiny" type="primary" :bordered="false">{{ activePort.port_rate }}</n-tag>
          <n-tag v-if="isManagementOrConsolePort(activePort)" size="tiny" type="info" :bordered="false">
            管理/Console
          </n-tag>
        </div>
        <div v-if="activePortLink" class="peer-desc">
          对端：<strong>{{ activePortPeerName }}</strong>（{{ activePortLink.link_usage }} · {{ activePortLink.fiber_type || '未填线缆' }}）
        </div>
        <div v-else class="peer-free-desc">端口空闲，可直接发起物理连线</div>
        <div class="detail-btns">
          <n-dropdown
            v-if="(activePort.supported_rates?.length || 0) > 1"
            trigger="click"
            :options="activePort.supported_rates.map((r) => ({ label: `切换速率 ${r}`, key: r }))"
            @select="(r: string) => switchPortRate(activePort!, r)"
          >
            <n-button size="tiny" secondary>切速率 ({{ activePort.port_rate }})</n-button>
          </n-dropdown>
          <n-button
            v-if="!activePort.occupied_link_id"
            size="tiny"
            type="primary"
            @click="$emit('connect-from-port', { deviceId: store.portPanelDevice!.id, interfaceId: activePort.id })"
          >
            发起连线
          </n-button>
          <template v-else-if="activePortLink">
            <n-button size="tiny" secondary type="primary" @click="$emit('edit-link', activePortLink)">
              编辑连线
            </n-button>
            <n-button size="tiny" secondary @click="jumpToPeerDevice">定位对端</n-button>
          </template>
        </div>
      </div>
    </div>
  </n-modal>
</template>

<script setup lang="ts">
import { ref, computed, watch, onBeforeUnmount } from 'vue'
import {
  NModal,
  NRadioGroup,
  NRadioButton,
  NInput,
  NCheckbox,
  NTag,
  NButton,
  NDropdown,
  useMessage,
  useDialog
} from 'naive-ui'
import { Download } from 'lucide-vue-next'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { DeviceInterface, ProjectLink } from '@/types/models'
import {
  buildPortPanelLayout,
  isManagementOrConsolePort,
  shortPortIndex,
  shortPortRate
} from '@/utils/port_panel_layout'
import { loadPortPanelExportConfig, renderDeviceNaming } from '@/utils/port_panel_naming'
import { renderPortPanelSVG, svgToPngDataUrl, triggerDataDownload } from '@/utils/port_panel_svg'

const emit = defineEmits<{
  (e: 'connect-from-port', payload: { deviceId: string; interfaceId: string }): void
  (e: 'edit-link', link: ProjectLink): void
  (e: 'focus-device', deviceId: string): void
  (e: 'open-batch-export', deviceId: string): void
}>()

const store = useWorkspaceStore()
const message = useMessage()
const dialog = useDialog()

const loadingPorts = ref(false)
const exportingSingle = ref(false)
const ports = ref<DeviceInterface[]>([])
const portStatusFilter = ref<'all' | 'free' | 'occupied'>('all')
const portKeyword = ref('')
const showOobPorts = ref(false)
const activePort = ref<DeviceInterface | null>(null)

let panelSession = 0
let portsRequestSequence = 0
let panelDisposed = false

type PortPanelContext = {
  project: NonNullable<ReturnType<typeof store.captureProjectContext>>
  deviceId: string
  session: number
}

function capturePortPanelContext(): PortPanelContext | null {
  const project = store.captureProjectContext()
  const deviceId = store.portPanelDevice?.id
  if (panelDisposed || !project || !deviceId || !store.portPanelVisible) return null
  return { project, deviceId, session: panelSession }
}

function isPortPanelContextCurrent(owner: PortPanelContext): boolean {
  return (
    !panelDisposed &&
    panelSession === owner.session &&
    store.portPanelVisible &&
    store.portPanelDevice?.id === owner.deviceId &&
    store.isProjectContextCurrent(owner.project)
  )
}

function invalidatePortPanelSession() {
  panelSession++
  portsRequestSequence++
  loadingPorts.value = false
  ports.value = []
  activePort.value = null
  portStatusFilter.value = 'all'
  portKeyword.value = ''
  showOobPorts.value = false
}

watch(
  () => [store.currentProject?.id, store.loadingProject, store.portPanelVisible, store.portPanelDeviceId] as const,
  invalidatePortPanelSession,
  { flush: 'sync' }
)

onBeforeUnmount(() => {
  panelDisposed = true
  invalidatePortPanelSession()
})

function onUpdateShow(visible: boolean) {
  if (!visible) store.closePortPanel()
}

const oobPortCount = computed(() => ports.value.filter((p) => isManagementOrConsolePort(p)).length)
const visiblePorts = computed(() =>
  showOobPorts.value ? ports.value : ports.value.filter((p) => !isManagementOrConsolePort(p))
)
const visibleOccupiedCount = computed(() => visiblePorts.value.filter((p) => Boolean(p.occupied_link_id)).length)
const freePortCount = computed(() => visiblePorts.value.filter((p) => !p.occupied_link_id).length)
const occupiedPortCount = visibleOccupiedCount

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
  const dev = store.portPanelDevice
  if (!lnk || !dev) return ''
  return lnk.src_device_id === dev.id
    ? `${lnk.dst_hostname}:${lnk.dst_port_name}`
    : `${lnk.src_hostname}:${lnk.src_port_name}`
})

async function loadPorts() {
  const owner = capturePortPanelContext()
  if (!owner) return
  const request = ++portsRequestSequence
  const isCurrent = () => isPortPanelContextCurrent(owner) && request === portsRequestSequence
  const prevActiveId = activePort.value?.id || null
  loadingPorts.value = true
  activePort.value = null
  try {
    const result = await api.listDeviceInterfaces(owner.project.projectId, owner.deviceId)
    if (!isCurrent()) return
    ports.value = result || []
    const defaultPool = showOobPorts.value
      ? ports.value
      : ports.value.filter((p) => !isManagementOrConsolePort(p))
    if (defaultPool.length > 0) {
      activePort.value = (prevActiveId && defaultPool.find((p) => p.id === prevActiveId)) || defaultPool[0]
    }
  } catch (e: any) {
    if (isCurrent()) message.error(`加载端口列表失败: ${e.message}`)
  } finally {
    if (isCurrent()) loadingPorts.value = false
  }
}

watch(
  () => [store.portPanelVisible, store.portPanelDevice?.id, store.currentProject?.id, store.loadingProject] as const,
  ([visible, deviceId, , loading]) => {
    if (visible && deviceId && !loading) {
      void loadPorts()
    }
  },
  { immediate: true }
)

watch(
  () => store.links.length,
  () => {
    if (store.portPanelVisible && store.portPanelDevice && !store.loadingProject) {
      void loadPorts()
    }
  }
)

watch(showOobPorts, () => {
  if (activePort.value && !showOobPorts.value && isManagementOrConsolePort(activePort.value)) {
    activePort.value = visiblePorts.value[0] || null
  } else if (!activePort.value && visiblePorts.value.length > 0) {
    activePort.value = visiblePorts.value[0]
  }
})

const filteredPorts = computed(() => {
  const kw = portKeyword.value.trim().toLowerCase()
  return visiblePorts.value.filter((p) => {
    if (portStatusFilter.value === 'free' && p.occupied_link_id) return false
    if (portStatusFilter.value === 'occupied' && !p.occupied_link_id) return false
    if (!kw) return true
    return (
      p.port_name.toLowerCase().includes(kw) ||
      p.port_rate.toLowerCase().includes(kw) ||
      (p.peer_summary || '').toLowerCase().includes(kw)
    )
  })
})

const viewMode = computed(() => (showOobPorts.value ? 'with_oob_right' : 'business_only'))

const fullLayout = computed(() =>
  buildPortPanelLayout(
    store.portPanelDevice || { form_factor: 'fixed' },
    ports.value,
    viewMode.value
  )
)

const filteredLayout = computed(() =>
  buildPortPanelLayout(
    store.portPanelDevice || { form_factor: 'fixed' },
    filteredPorts.value,
    viewMode.value
  )
)

function portStatusClass(p: DeviceInterface): 'st-free' | 'st-occupied' {
  return p.occupied_link_id ? 'st-occupied' : 'st-free'
}

function portTooltip(p: DeviceInterface): string {
  if (!p.occupied_link_id) return `${p.port_name} (${p.connector} · ${p.port_rate}) - 空闲`
  return `${p.port_name} (${p.port_rate}) → ${p.peer_summary || '已连线'}`
}

const singleExportOptions = computed(() => {
  const opts: { label: string; key: string; type?: string }[] = [
    { label: '导出高清 PNG (2x)', key: 'png2x' },
    { label: '导出超清 PNG (3x)', key: 'png3x' },
    { label: '导出矢量 SVG', key: 'svg' }
  ]
  if (oobPortCount.value > 0) {
    opts.push({ label: '单独导出管理/Console口 PNG', key: 'oob_png' })
  }
  opts.push({ type: 'divider', key: 'div', label: '' })
  opts.push({ label: '自定义命名与批量导出…', key: 'open_batch' })
  return opts
})

async function onSingleExportSelect(key: string) {
  const dev = store.portPanelDevice
  if (!dev) return
  if (key === 'open_batch') {
    emit('open-batch-export', dev.id)
    return
  }
  if (exportingSingle.value) return
  exportingSingle.value = true
  try {
    const cfg = loadPortPanelExportConfig()
    const isOobOnly = key === 'oob_png'
    const layout = buildPortPanelLayout(dev, ports.value, isOobOnly ? 'oob_only' : viewMode.value)
    if (layout.totalPorts === 0) {
      message.warning('当前选项下无可导出的端口')
      return
    }
    const naming = renderDeviceNaming(cfg.tokens, dev, {
      used: layout.occupiedPorts,
      total: layout.totalPorts
    })
    const title = isOobOnly ? `${naming.title}（管理/Console口）` : naming.title
    const stem = isOobOnly ? `${naming.filenameStem}_管理口` : naming.filenameStem
    const rendered = renderPortPanelSVG({ device: dev, layout, title, theme: cfg.theme })

    if (key === 'svg') {
      const blob = new Blob([rendered.svg], { type: 'image/svg+xml;charset=utf-8' })
      triggerDataDownload(blob, `${stem}.svg`)
      message.success(`已导出 ${stem}.svg`)
    } else {
      const scale = key === 'png3x' ? 3 : 2
      const dataUrl = await svgToPngDataUrl(rendered.svg, rendered.width, rendered.height, scale, cfg.theme)
      triggerDataDownload(dataUrl, `${stem}.png`)
      message.success(`已导出 ${stem}.png`)
    }
  } catch (e: any) {
    message.error(`导出端口图失败: ${e?.message || e}`)
  } finally {
    exportingSingle.value = false
  }
}

async function switchPortRate(p: DeviceInterface, rate: string) {
  const owner = capturePortPanelContext()
  if (
    !owner ||
    p.device_id !== owner.deviceId ||
    !ports.value.some((port) => port.id === p.id && port.device_id === owner.deviceId)
  ) {
    return
  }
  const interfaceId = p.id
  const portName = p.port_name
  const runSwitch = async (confirmLinked: boolean) => {
    if (!isPortPanelContextCurrent(owner)) return
    const res = await api.switchInterfaceRate(owner.project.projectId, interfaceId, rate, confirmLinked)
    if (!isPortPanelContextCurrent(owner)) return
    await Promise.all([loadPorts(), store.reloadProjectAll(owner.project.projectId)])
    if (!isPortPanelContextCurrent(owner)) return
    message.success(`${portName} 已切换为 ${rate}`)
    if (res?.warnings?.length) {
      message.warning(`速率变更提示：${res.warnings[0]}`)
    }
  }
  try {
    await runSwitch(false)
  } catch (e: any) {
    if (!isPortPanelContextCurrent(owner)) return
    if (e?.status === 409 && e?.data?.requires_confirm) {
      dialog.warning({
        title: '已连线端口速率切换保护',
        content: e.message,
        positiveText: '确认切换并复核链路',
        negativeText: '取消',
        onPositiveClick: async () => {
          if (!isPortPanelContextCurrent(owner)) return
          try {
            await runSwitch(true)
          } catch (err2: any) {
            if (isPortPanelContextCurrent(owner)) message.error(err2.message)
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
  const dev = store.portPanelDevice
  if (!lnk || !dev) return
  const peerId = lnk.src_device_id === dev.id ? lnk.dst_device_id : lnk.src_device_id
  store.closePortPanel()
  emit('focus-device', peerId)
  void store.openInspector(peerId, 'info')
}

defineExpose({
  loadPorts,
  switchPortRate
})
</script>

<style scoped>
.ppm-header {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 12px;
  padding-right: 12px;
  flex-wrap: wrap;
}
.ppm-title-group {
  display: flex;
  align-items: center;
  gap: 8px;
  min-width: 0;
}
.ppm-header-right {
  display: flex;
  align-items: center;
  gap: 12px;
}
.ppm-badge {
  background: #dbeafe;
  color: #1d4ed8;
  font-size: 11px;
  font-weight: 700;
  padding: 1px 6px;
  border-radius: 4px;
  flex-shrink: 0;
}
.ppm-hostname {
  font-size: 14px;
  color: #0f172a;
}
.ppm-model {
  font-size: 12px;
  color: #64748b;
}
.ppm-usage {
  font-size: 12px;
  color: #475569;
}
.ppm-usage strong {
  color: #0f172a;
}
.ports-modal-body {
  display: flex;
  flex-direction: column;
  gap: 12px;
}
.ports-filter-row {
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
}
.ports-filter-left {
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 12px;
}
.ppm-oob-toggle {
  font-size: 12px;
}
.ports-legend {
  display: inline-flex;
  align-items: center;
  gap: 12px;
  font-size: 12px;
  color: #475569;
}
.legend-item {
  display: inline-flex;
  align-items: center;
  gap: 5px;
}
.legend-swatch {
  display: inline-block;
  width: 14px;
  height: 9px;
  border-radius: 2px;
}
.legend-swatch.is-free {
  background: #334155;
}
.legend-swatch.is-occupied {
  background: #2563eb;
}
.chassis-faceplate {
  background: #1e293b;
  border-radius: 8px;
  padding: 12px;
  max-height: 58vh;
  overflow: auto;
  display: flex;
  flex-direction: column;
  gap: 10px;
}
.slot-module {
  background: #0f172a;
  border: 1px solid #334155;
  border-radius: 6px;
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
.faceplate-row-scroll {
  overflow-x: auto;
  padding-bottom: 2px;
}
.faceplate-sections-track {
  display: inline-flex;
  align-items: stretch;
  gap: 0;
  min-width: 100%;
}
.faceplate-section {
  display: flex;
  flex-direction: column;
  gap: 5px;
  flex-shrink: 0;
}
.faceplate-section.has-divider {
  margin-left: 12px;
  padding-left: 12px;
  border-left: 1px solid #334155;
}
.faceplate-section.is-oob.has-divider {
  border-left-style: dashed;
}
.section-hdr {
  display: flex;
  align-items: center;
  justify-content: space-between;
  gap: 8px;
  font-size: 11px;
  font-weight: 600;
  color: #cbd5e1;
}
.faceplate-section.is-oob .section-hdr {
  color: #93c5fd;
}
.section-sub {
  font-weight: 400;
  color: #94a3b8;
}
.port-matrix {
  display: flex;
  flex-direction: column;
  gap: 5px;
  padding: 2px 0;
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
}
.port-cell:hover {
  border-color: #93c5fd;
}
.port-cell.active {
  border-color: #f59e0b !important;
  box-shadow: 0 0 0 2px rgba(245, 158, 11, 0.35);
}
.port-num {
  font-size: 9px;
  color: #cbd5e1;
  font-family: var(--lt-font);
}
.port-socket {
  width: 20px;
  height: 12px;
  border-radius: 2px;
  background: #334155;
  position: relative;
}
.port-cell.st-occupied .port-socket {
  background: #2563eb;
}
.socket-notch {
  position: absolute;
  top: 2px;
  left: 5px;
  right: 5px;
  height: 2px;
  background: rgba(15, 23, 42, 0.55);
}
.port-rate {
  font-size: 8px;
  color: #94a3b8;
  font-family: var(--lt-font);
}
.port-detail-card {
  background: #f8fafc;
  border: 1px solid #cbd5e1;
  border-radius: 6px;
  padding: 10px 12px;
  display: flex;
  flex-direction: column;
  gap: 6px;
  font-size: 12px;
}
.detail-line {
  display: flex;
  align-items: center;
  gap: 6px;
}
.peer-desc {
  color: #1e293b;
}
.peer-free-desc {
  color: #64748b;
}
.detail-btns {
  display: flex;
  flex-wrap: wrap;
  gap: 6px;
}
.panel-loading,
.panel-empty {
  padding: 32px;
  text-align: center;
  color: #64748b;
  font-size: 12.5px;
}
</style>
