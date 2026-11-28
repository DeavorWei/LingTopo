<template>
  <div
    ref="wrapperRef"
    class="canvas-wrapper"
    :class="{ 'connect-cursor': interactionMode === 'connect' }"
    @dragover.prevent
    @drop="onDropToCanvas"
    @mousemove="onWrapperMouseMove"
  >
    <!-- Floating Glassmorphic Canvas Controls -->
    <div class="canvas-hud-top">
      <div class="hud-pill">
        <div class="hud-switch-item">
          <n-switch v-model:value="store.aggregateLinksMode" size="small" />
          <span>聚合多线</span>
        </div>
        <div class="hud-sep"></div>
        <div class="hud-switch-item">
          <n-switch v-model:value="showRoomFrames" size="small" />
          <span>区域/机房框</span>
        </div>
        <div class="hud-sep"></div>
        <n-button size="tiny" secondary type="primary" @click="autoLayoutByRegion">
          <template #icon><Layers :size="13" /></template>
          按区域自动排版
        </n-button>
        <n-tooltip trigger="hover" placement="bottom">
          <template #trigger>
            <n-button size="tiny" secondary type="primary" @click="onRoomLayoutBtnClick">
              <template #icon><LayoutGrid :size="13" /></template>
              按机房自动排版
            </n-button>
          </template>
          单击：在区域排版基础上按机房排版；双击：仅按机房排版
        </n-tooltip>
      </div>

      <div class="hud-pill">
        <span class="usage-legend">
          <i class="dot normal"></i>普通
          <i class="dot peer"></i>peer-link
          <i class="dot dad"></i>dad
          <i class="dot stack"></i>stack-link
          <i class="dot cross"></i>跨机房
        </span>
        <div class="hud-sep"></div>
        <n-button-group size="tiny">
          <n-tooltip trigger="hover">
            <template #trigger>
              <n-button @click="zoomBy(-0.15)">
                <template #icon><ZoomOut :size="14" /></template>
              </n-button>
            </template>
            缩小画布
          </n-tooltip>
          <n-button @click="fitView">
            <template #icon><Maximize2 :size="13" /></template>
            自适应
          </n-button>
          <n-tooltip trigger="hover">
            <template #trigger>
              <n-button @click="zoomBy(0.15)">
                <template #icon><ZoomIn :size="14" /></template>
              </n-button>
            </template>
            放大画布
          </n-tooltip>
        </n-button-group>
      </div>
    </div>

    <!-- Left Floating Tool Strip -->
    <div class="canvas-tool-strip">
      <n-tooltip placement="right" trigger="hover">
        <template #trigger>
          <button
            class="tool-btn"
            :class="{ active: interactionMode === 'select' }"
            @click="setInteractionMode('select')"
          >
            <MousePointer2 :size="16" />
            <span>选择</span>
          </button>
        </template>
        选择与拖拽移动节点 (Esc)
      </n-tooltip>
      <n-tooltip placement="right" trigger="hover">
        <template #trigger>
          <button
            class="tool-btn"
            :class="{ active: interactionMode === 'connect' }"
            @click="setInteractionMode(interactionMode === 'connect' ? 'select' : 'connect')"
          >
            <Cable :size="16" />
            <span>连线</span>
          </button>
        </template>
        点击设备选择端口并创建连线
      </n-tooltip>
    </div>

    <!-- Connect Mode Status Banner -->
    <div v-if="interactionMode === 'connect'" class="connect-mode-banner">
      <template v-if="!pendingSrc">
        <span>连线模式：请点击 <strong>源设备</strong> 选择起始端口</span>
      </template>
      <template v-else>
        <span>
          已选源端：<strong>{{ pendingSrc.hostname }}</strong> (<code>{{ pendingSrc.portName }}</code>) →
          请点击 <strong>目标设备</strong> 选择对端端口
        </span>
      </template>
      <n-button text size="tiny" style="color: #93c5fd; margin-left: 10px" @click="cancelConnectFlow(true)">
        取消 (Esc)
      </n-button>
    </div>

    <div ref="containerRef" class="x6-stage"></div>

    <!-- Live Rubber-band Preview Line while pending source port -->
    <svg v-if="rubberBandLine" class="connect-preview-overlay">
      <line
        :x1="rubberBandLine.x1"
        :y1="rubberBandLine.y1"
        :x2="rubberBandLine.x2"
        :y2="rubberBandLine.y2"
        stroke="#2563eb"
        stroke-width="2"
        stroke-dasharray="6 4"
      />
      <circle :cx="rubberBandLine.x1" :cy="rubberBandLine.y1" r="3.5" fill="#f59e0b" />
      <circle :cx="rubberBandLine.x2" :cy="rubberBandLine.y2" r="3.5" fill="#2563eb" />
    </svg>

    <!-- Sleek Dark Floating On-Canvas Port Picker -->
    <div
      v-if="portPicker.visible"
      class="canvas-port-picker"
      :style="{ left: `${portPicker.x}px`, top: `${portPicker.y}px` }"
      @mousedown.stop
      @click.stop
    >
      <div class="pp-header">
        <span class="pp-title">
          {{ portPicker.hostname }} · {{ portPicker.step === 'src' ? '选择源接口' : '选择对端接口' }}
        </span>
        <button class="pp-close" title="关闭" @click="closePortPicker">
          <X :size="14" />
        </button>
      </div>
      <div v-if="portPicker.ports.length > 10" class="pp-search">
        <input
          v-model="portPicker.keyword"
          type="text"
          class="pp-search-input"
          placeholder="筛选接口名 / 速率..."
        />
      </div>
      <div v-if="portPicker.loading" class="pp-loading">加载接口列表...</div>
      <div v-else-if="filteredPickerPorts.length === 0" class="pp-empty">暂无匹配接口</div>
      <div v-else class="pp-list">
        <div
          v-for="p in filteredPickerPorts"
          :key="p.id"
          class="pp-item"
          :class="{ disabled: !!p.occupied_link_id }"
          @click="onSelectPortFromPicker(p)"
        >
          <span class="pp-port-left">
            <svg class="pp-jack-icon" viewBox="0 0 16 16" width="14" height="14">
              <rect x="1.5" y="2.5" width="13" height="11" rx="1.5" fill="none" stroke="currentColor" stroke-width="1.3" />
              <rect x="4" y="4.5" width="8" height="4.5" fill="currentColor" opacity="0.85" />
              <rect x="5.8" y="9" width="4.4" height="2.3" fill="currentColor" opacity="0.85" />
            </svg>
            <span class="pp-port-name">{{ p.port_name }}</span>
          </span>
          <span v-if="p.occupied_link_id" class="pp-occ">已占</span>
          <span v-else class="pp-rate">{{ p.port_rate }}</span>
        </div>
      </div>
    </div>

    <div v-if="canvasDevicesCount === 0" class="canvas-empty-hint">
      <h3>拓扑画布尚无设备</h3>
      <p>从左侧【标准/自建设备】拖拽或双击设备添加到此画布，或点击顶部【Excel 导入】批量生成。</p>
      <p class="sub">规划还原：先录入设备台账后，可点击顶部「连线表还原拓扑」按连线表一键生成全网连线与分层拓扑。</p>
      <p class="sub">连线操作：点击左侧「连线」工具后依次点选两台设备，即可在画布上直接挑选端口并连线。</p>
    </div>

    <!-- Centered Link Bundle Details Modal -->
    <n-modal
      v-model:show="bundleDialogVisible"
      preset="card"
      :title="`链路明细 (${activeBundleTitle})`"
      style="width: min(1040px, 92vw)"
    >
      <div class="bundle-bar">
        <span>共包含 <strong>{{ activeBundleLinks.length }}</strong> 条物理端口连线</span>
        <n-button
          v-if="activeBundlePair"
          type="primary"
          size="small"
          @click="addMoreLinksBetweenPair"
        >
          <template #icon><Plus :size="14" /></template>
          在这两台设备间继续添加连线
        </n-button>
      </div>
      <n-data-table
        :columns="bundleColumns"
        :data="activeBundleLinks"
        :row-key="(r: ProjectLink) => r.id"
        size="small"
        :bordered="true"
        :single-line="false"
        max-height="420"
        style="margin-top: 12px"
      />
    </n-modal>
  </div>
</template>

<script setup lang="ts">
import { ref, reactive, onMounted, onBeforeUnmount, watch, computed, h } from 'vue'
import { Graph, Edge } from '@antv/x6'
import { Export } from '@antv/x6-plugin-export'
import { Snapline } from '@antv/x6-plugin-snapline'
import {
  NSwitch,
  NButton,
  NButtonGroup,
  NTooltip,
  NModal,
  NDataTable,
  NTag,
  useMessage,
  type DataTableColumns
} from 'naive-ui'
import { Layers, LayoutGrid, ZoomIn, ZoomOut, Maximize2, MousePointer2, Cable, X, Plus } from 'lucide-vue-next'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import type { DeviceInterface, ProjectDevice, ProjectLink } from '@/types/models'

const message = useMessage()

const bundleColumns: DataTableColumns<ProjectLink> = [
  {
    title: '源设备 : 源端口',
    key: 'src',
    minWidth: 180,
    render: (row) => h('span', [h('strong', row.src_hostname), ' : ', h('code', row.src_port_name)])
  },
  {
    title: '目的设备 : 目的端口',
    key: 'dst',
    minWidth: 180,
    render: (row) => h('span', [h('strong', row.dst_hostname), ' : ', h('code', row.dst_port_name)])
  },
  {
    title: '用途',
    key: 'link_usage',
    width: 100,
    align: 'center',
    render: (row) => h(NTag, { size: 'small', bordered: false }, { default: () => row.link_usage })
  },
  { title: '逻辑组', key: 'link_group', width: 110, ellipsis: { tooltip: true } },
  { title: '线缆类型', key: 'fiber_type', minWidth: 150, ellipsis: { tooltip: true } },
  {
    title: '长度(m)',
    key: 'cable_length',
    width: 85,
    align: 'center',
    render: (row) => (row.cable_length !== null ? `${row.cable_length}m` : '未填')
  },
  {
    title: '操作',
    key: 'actions',
    width: 115,
    align: 'center',
    render: (row) =>
      h('div', { style: 'display: flex; gap: 10px; justify-content: center;' }, [
        h(NButton, { text: true, type: 'primary', size: 'small', onClick: () => editSingleFromBundle(row) }, { default: () => '编辑' }),
        h(NButton, { text: true, type: 'error', size: 'small', onClick: () => deleteSingleFromBundle(row) }, { default: () => '删除' })
      ])
  }
]

const emit = defineEmits<{
  (e: 'request-drop-template', payload: { templateId: string; x: number; y: number }): void
  (e: 'request-place-existing', payload: { deviceId: string; x: number; y: number }): void
  (
    e: 'request-connect-devices',
    payload: {
      srcDeviceId: string
      srcInterfaceId?: string
      dstDeviceId: string
      dstInterfaceId?: string
    }
  ): void
  (e: 'edit-link', link: ProjectLink): void
}>()

const store = useWorkspaceStore()
const wrapperRef = ref<HTMLDivElement | null>(null)
const containerRef = ref<HTMLDivElement | null>(null)
const showRoomFrames = ref(true)
const frameGroupMode = ref<'room' | 'region' | 'region_room' | 'room_only'>('room')
const interactionMode = ref<'select' | 'connect'>('select')

let graph: Graph | null = null
let resizeObserver: ResizeObserver | null = null
let posDebounceTimer: ReturnType<typeof setTimeout> | null = null
let roomLayoutClickTimer: ReturnType<typeof setTimeout> | null = null
const pendingPositions = new Map<string, { x: number; y: number }>()
let isSyncingGraph = false

function onRoomLayoutBtnClick() {
  if (roomLayoutClickTimer) {
    clearTimeout(roomLayoutClickTimer)
    roomLayoutClickTimer = null
    void autoLayoutByRoomOnly()
    return
  }
  roomLayoutClickTimer = setTimeout(() => {
    roomLayoutClickTimer = null
    void autoLayoutByRegionThenRoom()
  }, 250)
}

const bundleDialogVisible = ref(false)
const activeBundleTitle = ref('')
const activeBundleLinks = ref<ProjectLink[]>([])
const activeBundlePair = ref<{ a: string; b: string } | null>(null)

const pendingSrc = ref<{
  deviceId: string
  hostname: string
  interfaceId: string
  portName: string
  portRate: string
} | null>(null)
const queuedDstDeviceId = ref<string | null>(null)
const pointerPos = ref<{ x: number; y: number } | null>(null)

const portPicker = reactive<{
  visible: boolean
  deviceId: string
  hostname: string
  step: 'src' | 'dst'
  x: number
  y: number
  loading: boolean
  keyword: string
  ports: DeviceInterface[]
}>({
  visible: false,
  deviceId: '',
  hostname: '',
  step: 'src',
  x: 0,
  y: 0,
  loading: false,
  keyword: '',
  ports: []
})

const filteredPickerPorts = computed(() => {
  const kw = portPicker.keyword.trim().toLowerCase()
  if (!kw) return portPicker.ports
  return portPicker.ports.filter(
    (p) => p.port_name.toLowerCase().includes(kw) || p.port_rate.toLowerCase().includes(kw)
  )
})

const rubberBandLine = computed(() => {
  if (!pendingSrc.value || !pointerPos.value || !graph || !wrapperRef.value) return null
  const n = graph.getCellById(pendingSrc.value.deviceId)
  if (!n || !n.isNode()) return null
  const center = n.getBBox().center
  const gPt = graph.localToGraph(center)
  return {
    x1: gPt.x,
    y1: gPt.y,
    x2: pointerPos.value.x,
    y2: pointerPos.value.y
  }
})

const canvasDevicesCount = computed(() => store.devices.filter((d) => d.on_canvas).length)

const NODE_W = 190
const NODE_H = 74
const HOST_LINE_H = 16
const HOST_MAX_PX = 168

function charVisualPx(ch: string): number {
  const code = ch.charCodeAt(0)
  if (code > 0xff) return 13.5
  if ('WM@%#&'.includes(ch)) return 10.2
  if ((code >= 65 && code <= 90) || (code >= 48 && code <= 57)) return 8.3
  if ('ilI1-.:/|'.includes(ch)) return 5.2
  return 7.5
}

function wrapHostnameLines(hostname: string): string[] {
  const raw = (hostname || '').trim()
  if (!raw) return ['']
  const out: string[] = []
  for (const segment of raw.split(/\r?\n/)) {
    let cur = ''
    let curPx = 0
    for (const ch of segment) {
      const w = charVisualPx(ch)
      if (cur.length > 0 && curPx + w > HOST_MAX_PX) {
        let breakAt = -1
        const minKeep = Math.max(1, Math.floor(cur.length * 0.45))
        for (let i = cur.length - 1; i >= Math.max(minKeep, cur.length - 8); i--) {
          if ('-_/.: '.includes(cur[i])) {
            breakAt = i
            break
          }
        }
        if (breakAt >= 0) {
          out.push(cur.slice(0, breakAt + 1))
          cur = cur.slice(breakAt + 1) + ch
          curPx = Array.from(cur).reduce((sum, c) => sum + charVisualPx(c), 0)
        } else {
          out.push(cur)
          cur = ch
          curPx = w
        }
      } else {
        cur += ch
        curPx += w
      }
    }
    if (cur.length > 0) out.push(cur)
  }
  return out.length > 0 ? out : [raw]
}

function getDeviceNodeLayout(hostname: string) {
  const lines = wrapHostnameLines(hostname)
  const extraH = Math.max(0, lines.length - 1) * HOST_LINE_H
  return {
    text: lines.join('\n'),
    nodeH: NODE_H + extraH,
    hostRefY: 40 + extraH / 2,
    subRefY: 59 + extraH
  }
}

function formatCanvasCabinetUText(dev: ProjectDevice): string {
  if (dev.u_start !== null && dev.u_start !== undefined && dev.u_start > 0) {
    const h = Math.max(1, dev.u_height || 1)
    return h <= 1 ? `${dev.u_start}U` : `${dev.u_start}U-${dev.u_start + h - 1}U`
  }
  if (dev.u_range_text) {
    return dev.u_range_text.replace(/\bU(\d+)\b/gi, '$1U')
  }
  return ''
}

function setInteractionMode(mode: 'select' | 'connect') {
  interactionMode.value = mode
  if (mode === 'select') {
    cancelConnectFlow(false)
  } else {
    closePortPicker()
    setAllPortMagnetsOpacity(0)
  }
}

function cancelConnectFlow(exitConnectMode = false) {
  pendingSrc.value = null
  queuedDstDeviceId.value = null
  closePortPicker()
  if (exitConnectMode) {
    interactionMode.value = 'select'
  }
  refreshNodeHighlights()
}

function closePortPicker() {
  portPicker.visible = false
  portPicker.deviceId = ''
  portPicker.keyword = ''
  portPicker.ports = []
  refreshNodeHighlights()
}

function refreshNodeHighlights() {
  if (!graph) return
  const activeDevId = portPicker.visible ? portPicker.deviceId : pendingSrc.value?.deviceId || ''
  for (const node of graph.getNodes()) {
    const data = node.getData()
    if (!data?.deviceId) continue
    const dev = store.devices.find((d) => d.id === data.deviceId)
    if (!dev) continue
    const theme = categoryTheme(dev)
    const isHighlighted = store.selectedDeviceId === dev.id || activeDevId === dev.id
    node.attr('card/stroke', isHighlighted ? '#f59e0b' : theme.border)
    node.attr('card/strokeWidth', isHighlighted ? 3.2 : 1.6)
  }
}

async function openPortPickerForNode(deviceId: string, step: 'src' | 'dst') {
  if (!graph || !wrapperRef.value || !store.currentProject) return
  const dev = store.devices.find((d) => d.id === deviceId)
  const node = graph.getCellById(deviceId)
  if (!dev || !node || !node.isNode()) return

  const bbox = node.getBBox()
  const rightTop = graph.localToGraph(bbox.x + bbox.width + 10, bbox.y)
  const leftTop = graph.localToGraph(bbox.x - 230, bbox.y)
  const stageW = wrapperRef.value.clientWidth || 800
  const stageH = wrapperRef.value.clientHeight || 500

  let px = rightTop.x
  if (px + 225 > stageW - 12 && leftTop.x >= 12) {
    px = leftTop.x
  }
  px = Math.max(12, Math.min(px, stageW - 230))
  const py = Math.max(52, Math.min(rightTop.y, stageH - 290))

  portPicker.visible = true
  portPicker.deviceId = deviceId
  portPicker.hostname = dev.hostname
  portPicker.step = step
  portPicker.x = Math.round(px)
  portPicker.y = Math.round(py)
  portPicker.keyword = ''
  portPicker.loading = true
  portPicker.ports = []
  refreshNodeHighlights()

  try {
    const list = await api.listDeviceInterfaces(store.currentProject.id, deviceId)
    // Ensure still opening for the same device
    if (portPicker.visible && portPicker.deviceId === deviceId) {
      portPicker.ports = list || []
    }
  } catch (e: any) {
    message.error(`加载设备接口失败: ${e.message}`)
    closePortPicker()
  } finally {
    portPicker.loading = false
  }
}

function onSelectPortFromPicker(port: DeviceInterface) {
  if (port.occupied_link_id) return
  const devId = portPicker.deviceId
  const hostname = portPicker.hostname

  if (portPicker.step === 'src') {
    pendingSrc.value = {
      deviceId: devId,
      hostname,
      interfaceId: port.id,
      portName: port.port_name,
      portRate: port.port_rate
    }
    const nextDst = queuedDstDeviceId.value
    queuedDstDeviceId.value = null
    closePortPicker()
    if (nextDst && nextDst !== devId) {
      void openPortPickerForNode(nextDst, 'dst')
    } else {
      refreshNodeHighlights()
    }
    return
  }

  // step === 'dst'
  if (!pendingSrc.value) {
    closePortPicker()
    return
  }
  const src = pendingSrc.value
  pendingSrc.value = null
  queuedDstDeviceId.value = null
  closePortPicker()
  emit('request-connect-devices', {
    srcDeviceId: src.deviceId,
    srcInterfaceId: src.interfaceId,
    dstDeviceId: devId,
    dstInterfaceId: port.id
  })
}

function onWrapperMouseMove(ev: MouseEvent) {
  if (!pendingSrc.value || !wrapperRef.value) return
  const rect = wrapperRef.value.getBoundingClientRect()
  pointerPos.value = {
    x: ev.clientX - rect.left,
    y: ev.clientY - rect.top
  }
}

function onGlobalKeyDown(ev: KeyboardEvent) {
  if (ev.key === 'Escape') {
    if (portPicker.visible || pendingSrc.value) {
      cancelConnectFlow(false)
    } else if (interactionMode.value === 'connect') {
      setInteractionMode('select')
    }
  }
}

function categoryTheme(dev: ProjectDevice) {
  if (dev.u_conflict) {
    return { header: '#dc2626', border: '#dc2626', bg: '#fef2f2', badge: 'U冲突' }
  }
  if (dev.form_factor === 'chassis') {
    return { header: '#1e3a8a', border: '#1e3a8a', bg: '#eff6ff', badge: '框式交换' }
  }
  switch (dev.category) {
    case 'Firewall':
      return { header: '#c2410c', border: '#ea580c', bg: '#fff7ed', badge: '防火墙' }
    case 'Router':
      return { header: '#0f766e', border: '#0d9488', bg: '#f0fdfa', badge: '路由器' }
    case 'Server':
      return { header: '#334155', border: '#64748b', bg: '#f8fafc', badge: '服务器' }
    default:
      return { header: '#1d4ed8', border: '#3b82f6', bg: '#ffffff', badge: '交换机' }
  }
}

function makeDevicePortAttrs() {
  const portCircle = {
    r: 5,
    magnet: true,
    stroke: '#2563eb',
    strokeWidth: 1.5,
    fill: '#ffffff',
    opacity: 0,
    style: { cursor: 'crosshair' }
  }
  return {
    groups: {
      top: { position: 'top', attrs: { circle: portCircle } },
      right: { position: 'right', attrs: { circle: portCircle } },
      bottom: { position: 'bottom', attrs: { circle: portCircle } },
      left: { position: 'left', attrs: { circle: portCircle } }
    },
    items: [
      { id: 'p_top', group: 'top' },
      { id: 'p_right', group: 'right' },
      { id: 'p_bottom', group: 'bottom' },
      { id: 'p_left', group: 'left' }
    ]
  }
}

function setNodeMagnetsOpacity(node: any, opacity: number) {
  if (!node?.getPorts) return
  for (const pt of node.getPorts()) {
    node.portProp(pt.id, 'attrs/circle/opacity', opacity)
  }
}

function setAllPortMagnetsOpacity(opacity: number) {
  if (!graph) return
  for (const node of graph.getNodes()) {
    if (node.getData()?.isRoomFrame) continue
    setNodeMagnetsOpacity(node, opacity)
  }
}

function initGraph() {
  if (!containerRef.value) return

  graph = new Graph({
    container: containerRef.value,
    background: { color: '#f8fafc' },
    grid: {
      visible: true,
      size: 16,
      type: 'dot',
      args: { color: '#cbd5e1', thickness: 1 }
    },
    panning: {
      enabled: true,
      modifiers: undefined
    },
    mousewheel: {
      enabled: true,
      zoomAtMousePosition: true,
      minScale: 0.25,
      maxScale: 2.5
    },
    interacting: {
      nodeMovable: () => interactionMode.value === 'select'
    },
    connecting: {
      allowBlank: false,
      allowLoop: false,
      allowNode: true,
      allowPort: true,
      allowEdge: false,
      highlight: true,
      snap: { radius: 28 },
      createEdge() {
        return graph!.createEdge({
          attrs: {
            line: {
              stroke: '#2563eb',
              strokeWidth: 2,
              strokeDasharray: '5 5',
              targetMarker: null
            }
          }
        })
      }
    }
  })

  graph.use(new Export())
  graph.use(new Snapline({ enabled: true }))

  graph.on('node:mouseenter', ({ node }) => {
    if (interactionMode.value !== 'select' || node.getData()?.isRoomFrame) return
    setNodeMagnetsOpacity(node, 1)
  })

  graph.on('node:mouseleave', ({ node }) => {
    if (node.getData()?.isRoomFrame) return
    setNodeMagnetsOpacity(node, 0)
  })

  graph.on('node:click', ({ node }) => {
    const data = node.getData()
    if (data?.isRoomFrame || !data?.deviceId) return
    if (interactionMode.value === 'connect') {
      if (!pendingSrc.value) {
        void openPortPickerForNode(data.deviceId, 'src')
      } else if (pendingSrc.value.deviceId === data.deviceId) {
        // Re-open source port picker if clicking the same source device
        void openPortPickerForNode(data.deviceId, 'src')
      } else {
        void openPortPickerForNode(data.deviceId, 'dst')
      }
      return
    }
    store.selectedDeviceId = data.deviceId
  })

  graph.on('blank:click', () => {
    if (portPicker.visible) {
      closePortPicker()
      return
    }
    if (pendingSrc.value) {
      pendingSrc.value = null
      refreshNodeHighlights()
      return
    }
    store.selectedDeviceId = null
  })

  graph.on('translate', () => {
    if (portPicker.visible) closePortPicker()
  })

  graph.on('scale', () => {
    if (portPicker.visible) closePortPicker()
  })

  graph.on('node:change:position', ({ node }) => {
    if (isSyncingGraph) return
    const data = node.getData()
    if (!data?.deviceId) return
    updateParallelEdgesForNode(node)
  })

  graph.on('node:moved', ({ node }) => {
    if (isSyncingGraph) return
    const data = node.getData()
    if (!data?.deviceId) return
    const pos = node.getPosition()
    pendingPositions.set(data.deviceId, { x: Math.round(pos.x), y: Math.round(pos.y) })
    renderRoomFramesOnly()
    scheduleFlushPositions()
  })

  graph.on('edge:connected', ({ edge }) => {
    const srcNodeId = edge.getSourceCellId()
    const dstNodeId = edge.getTargetCellId()
    // Remove temporary rubber-band edge safely after X6 finishes event dispatch; real edges come from backend SSoT
    setTimeout(() => {
      graph?.removeEdge(edge)
    }, 0)
    if (srcNodeId && dstNodeId && srcNodeId !== dstNodeId && !srcNodeId.startsWith('room_frame_')) {
      pendingSrc.value = null
      queuedDstDeviceId.value = dstNodeId
      void openPortPickerForNode(srcNodeId, 'src')
    }
  })

  graph.on('edge:click', ({ edge }) => {
    const data = edge.getData()
    if (!data?.linkIds?.length) return
    const idSet = new Set<string>(data.linkIds)
    activeBundleLinks.value = store.links.filter((l) => idSet.has(l.id))
    activeBundleTitle.value = data.title || `${activeBundleLinks.value.length} 条连线`
    activeBundlePair.value = data.pair || null
    bundleDialogVisible.value = true
  })

  graph.on('edge:dblclick', ({ edge }) => {
    const data = edge.getData()
    if (!data?.linkIds?.length || data.linkIds.length !== 1) return
    const lnk = store.links.find((l) => l.id === data.linkIds[0])
    if (lnk) {
      bundleDialogVisible.value = false
      emit('edit-link', lnk)
    }
  })

  resizeObserver = new ResizeObserver(() => {
    if (graph && containerRef.value) {
      graph.resize(containerRef.value.clientWidth, containerRef.value.clientHeight)
    }
  })
  resizeObserver.observe(containerRef.value)

  syncGraphFromStore()
}

function scheduleFlushPositions() {
  if (posDebounceTimer) clearTimeout(posDebounceTimer)
  posDebounceTimer = setTimeout(async () => {
    if (!store.currentProject || pendingPositions.size === 0) return
    const patches = Array.from(pendingPositions.entries()).map(([id, p]) => ({
      id,
      on_canvas: true,
      canvas_x: p.x,
      canvas_y: p.y
    }))
    pendingPositions.clear()
    try {
      await api.patchPositions(store.currentProject.id, patches)
      for (const pt of patches) {
        const d = store.devices.find((x) => x.id === pt.id)
        if (d) {
          d.canvas_x = pt.canvas_x
          d.canvas_y = pt.canvas_y
        }
      }
    } catch (e: any) {
      message.error(e.message)
    }
  }, 300)
}

interface PairParallelMetrics {
  nx: number
  ny: number
  spacing: number
  dotDist: number
  portDist: number
}

function computePairParallelMetrics(pairA: string, pairB: string, total: number): PairParallelMetrics {
  if (!graph) {
    return { nx: 0, ny: 1, spacing: 18, dotDist: 7, portDist: 32 }
  }
  const nA = graph.getCellById(pairA)
  const nB = graph.getCellById(pairB)
  if (!nA || !nB || !nA.isNode() || !nB.isNode()) {
    return { nx: 0, ny: 1, spacing: 18, dotDist: 7, portDist: 32 }
  }
  const cA = nA.getBBox().center
  const cB = nB.getBBox().center
  const dx = cB.x - cA.x
  const dy = cB.y - cA.y
  const dist = Math.hypot(dx, dy) || 1
  const nx = -dy / dist
  const ny = dx / dist

  const halfH = Math.min(nA.getBBox().height, nB.getBBox().height) / 2
  const projHalfSpan = Math.abs(nx) * (NODE_W / 2 - 12) + Math.abs(ny) * Math.max(20, halfH - 9)
  const spacing = total <= 1 ? 0 : Math.min(22, Math.max(12, (projHalfSpan * 2) / (total - 1)))

  const segLen = Math.max(24, dist - 110)
  const dotDist = Math.round(Math.min(10, Math.max(5, segLen * 0.1)))
  const portDist = Math.round(Math.min(44, Math.max(18, segLen * 0.25)))

  return { nx, ny, spacing, dotDist, portDist }
}

function buildIndividualLinkLabels(
  srcPortName: string,
  dstPortName: string,
  dotColor: string,
  textColor: string,
  dotDist: number,
  portDist: number
) {
  return [
    {
      position: { distance: dotDist },
      markup: [{ tagName: 'circle', selector: 'dot' }],
      attrs: {
        dot: {
          r: 2.8,
          fill: dotColor,
          stroke: '#ffffff',
          strokeWidth: 0.8
        }
      }
    },
    {
      position: {
        distance: portDist,
        offset: 0,
        options: { keepGradient: true, ensureLegibility: true }
      },
      markup: [{ tagName: 'text', selector: 'txt' }],
      attrs: {
        txt: {
          text: srcPortName,
          x: 0,
          y: -6,
          textAnchor: 'middle',
          textVerticalAnchor: 'bottom',
          fill: textColor,
          stroke: '#f8fafc',
          strokeWidth: 3,
          paintOrder: 'stroke',
          fontSize: 10.5,
          fontWeight: 700,
          fontFamily: 'Consolas, Microsoft YaHei, sans-serif'
        }
      }
    },
    {
      position: {
        distance: -portDist,
        offset: 0,
        options: { keepGradient: true, ensureLegibility: true }
      },
      markup: [{ tagName: 'text', selector: 'txt' }],
      attrs: {
        txt: {
          text: dstPortName,
          x: 0,
          y: -6,
          textAnchor: 'middle',
          textVerticalAnchor: 'bottom',
          fill: textColor,
          stroke: '#f8fafc',
          strokeWidth: 3,
          paintOrder: 'stroke',
          fontSize: 10.5,
          fontWeight: 700,
          fontFamily: 'Consolas, Microsoft YaHei, sans-serif'
        }
      }
    },
    {
      position: { distance: -dotDist },
      markup: [{ tagName: 'circle', selector: 'dot' }],
      attrs: {
        dot: {
          r: 2.8,
          fill: dotColor,
          stroke: '#ffffff',
          strokeWidth: 0.8
        }
      }
    }
  ]
}

function buildAggregatedEdgeLabel(label: string, textColor: string, strokeColor: string) {
  return [
    {
      position: 0.5,
      attrs: {
        label: {
          text: label,
          fill: textColor,
          fontSize: 11,
          fontWeight: 600,
          fontFamily: 'Consolas, Microsoft YaHei, sans-serif'
        },
        body: {
          fill: '#ffffff',
          stroke: strokeColor,
          strokeWidth: 1,
          rx: 4,
          ry: 4,
          refWidth: '100%',
          refHeight: '100%',
          refWidth2: 8,
          refHeight2: 4,
          refX: -4,
          refY: -2
        }
      }
    }
  ]
}

function updateParallelEdgesForNode(node: any) {
  if (!graph) return
  const connected = graph.getConnectedEdges(node)
  if (!connected.length) return

  const pairKeys = new Set<string>()
  for (const edge of connected) {
    const pk = edge.getData()?.pairKey
    if (pk) pairKeys.add(pk)
  }
  if (pairKeys.size === 0) return

  const allEdges = graph.getEdges()
  graph.batchUpdate('drag-parallel-edges', () => {
    for (const pk of pairKeys) {
      const group: Edge[] = allEdges.filter((e) => e.getData()?.pairKey === pk)
      if (!group.length) continue
      group.sort((a, b) => (a.getData()?.pairIdx ?? 0) - (b.getData()?.pairIdx ?? 0))

      const firstData = group[0].getData()
      const total = group.length
      const metrics = computePairParallelMetrics(firstData.pairA, firstData.pairB, total)

      group.forEach((edge, idx) => {
        const d = edge.getData()
        const offset = (idx - (total - 1) / 2) * metrics.spacing
        const ox = Math.round(metrics.nx * offset * 10) / 10
        const oy = Math.round(metrics.ny * offset * 10) / 10

        edge.setSource({
          cell: d.nodeA,
          anchor: { name: 'center', args: { dx: ox, dy: oy } },
          connectionPoint: 'bbox'
        })
        edge.setTarget({
          cell: d.nodeB,
          anchor: { name: 'center', args: { dx: ox, dy: oy } },
          connectionPoint: 'bbox'
        })
        if (d.isIndividual) {
          edge.setLabels(
            buildIndividualLinkLabels(
              d.srcPortName,
              d.dstPortName,
              d.strokeColor,
              d.textColor,
              metrics.dotDist,
              metrics.portDist
            )
          )
        }
      })
    }
  })
}

function syncGraphFromStore() {
  if (!graph) return
  isSyncingGraph = true
  try {
    graph.clearCells()

    const onCanvasDevs = store.devices.filter((d) => d.on_canvas)
    const onCanvasSet = new Set(onCanvasDevs.map((d) => d.id))
    const activeHighlightId = portPicker.visible ? portPicker.deviceId : pendingSrc.value?.deviceId || ''

    // 1. Add device nodes
    for (const dev of onCanvasDevs) {
      const theme = categoryTheme(dev)
      const isSelected = store.selectedDeviceId === dev.id || activeHighlightId === dev.id
      const uLabel = formatCanvasCabinetUText(dev)
      const locStr = [dev.cabinet, uLabel].filter(Boolean).join('·') || dev.room || '未落柜'
      const subText = `${truncateText(dev.model, 22)} (${dev.used_ports}/${dev.total_ports})`
      const layout = getDeviceNodeLayout(dev.hostname)
      const statusTag =
        dev.status === 'reused'
          ? '[利旧] '
          : dev.status === 'relocated'
            ? '[搬迁] '
            : dev.status === 'retired'
              ? '[退网] '
              : ''
      const isDashedStatus = dev.status === 'reused' || dev.status === 'relocated' || dev.status === 'retired'

      graph.addNode({
        id: dev.id,
        x: dev.canvas_x || 160,
        y: dev.canvas_y || 140,
        width: NODE_W,
        height: layout.nodeH,
        zIndex: 10,
        data: { deviceId: dev.id, region: dev.region, room: dev.room },
        ports: makeDevicePortAttrs(),
        markup: [
          { tagName: 'rect', selector: 'card' },
          { tagName: 'rect', selector: 'headerBar' },
          { tagName: 'text', selector: 'badgeText' },
          { tagName: 'text', selector: 'locText' },
          { tagName: 'text', selector: 'hostText' },
          { tagName: 'text', selector: 'subText' }
        ],
        attrs: {
          card: {
            width: NODE_W,
            height: layout.nodeH,
            rx: 7,
            ry: 7,
            fill: theme.bg,
            stroke: isSelected ? '#f59e0b' : theme.border,
            strokeWidth: isSelected ? 3.2 : 1.6,
            strokeDasharray: isDashedStatus ? '6 3' : undefined
          },
          headerBar: {
            width: NODE_W,
            height: 22,
            rx: 6,
            ry: 6,
            fill: theme.header
          },
          badgeText: {
            text: `${statusTag}${theme.badge}`,
            refX: 8,
            refY: 11,
            textAnchor: 'start',
            textVerticalAnchor: 'middle',
            fill: '#ffffff',
            fontSize: 10.5,
            fontWeight: 700,
            fontFamily: 'Microsoft YaHei, sans-serif'
          },
          locText: {
            text: truncateText(locStr, 18),
            refX: NODE_W - 8,
            refY: 11,
            textAnchor: 'end',
            textVerticalAnchor: 'middle',
            fill: '#e2e8f0',
            fontSize: 10,
            fontFamily: 'Consolas, Microsoft YaHei, sans-serif'
          },
          hostText: {
            text: layout.text,
            lineHeight: `${HOST_LINE_H}px`,
            refX: 0.5,
            refY: layout.hostRefY,
            textAnchor: 'middle',
            textVerticalAnchor: 'middle',
            fill: '#0f172a',
            fontSize: 13,
            fontWeight: 700,
            fontFamily: 'Microsoft YaHei, sans-serif'
          },
          subText: {
            text: subText,
            refX: 0.5,
            refY: layout.subRefY,
            textAnchor: 'middle',
            textVerticalAnchor: 'middle',
            fill: '#64748b',
            fontSize: 10.5,
            fontFamily: 'Consolas, Microsoft YaHei, sans-serif'
          }
        }
      })
    }

    // 2. Render Region / Room container frames behind nodes
    renderRoomFramesOnly()

    // 3. Render Edges (Individual Parallel eNSP-Style Lines vs Aggregated Bundles)
    const visibleLinks = store.links.filter(
      (l) => onCanvasSet.has(l.src_device_id) && onCanvasSet.has(l.dst_device_id)
    )

    interface EdgeDescriptor {
      id: string
      nodeA: string
      nodeB: string
      pairA: string
      pairB: string
      pairKey: string
      usage: string
      isCrossRoom: boolean
      isIndividual: boolean
      srcPortName: string
      dstPortName: string
      label: string
      linkIds: string[]
      title: string
    }

    const descriptors: EdgeDescriptor[] = []
    if (store.aggregateLinksMode) {
      const bundleMap = new Map<string, ProjectLink[]>()
      for (const l of visibleLinks) {
        const [a, b] = l.src_device_id < l.dst_device_id
          ? [l.src_device_id, l.dst_device_id]
          : [l.dst_device_id, l.src_device_id]
        const key = `${a}||${b}||${l.link_usage}||${l.link_group || ''}`
        const arr = bundleMap.get(key) || []
        arr.push(l)
        bundleMap.set(key, arr)
      }

      for (const [key, list] of bundleMap.entries()) {
        const first = list[0]
        const [a, b] = first.src_device_id < first.dst_device_id
          ? [first.src_device_id, first.dst_device_id]
          : [first.dst_device_id, first.src_device_id]
        let label = ''
        if (first.link_usage === 'peer-link') {
          label = `peer-link (×${list.length})`
        } else if (first.link_usage === 'dad') {
          label = `DAD (×${list.length})`
        } else if (first.link_usage === 'stack-link') {
          label = `stack-link (×${list.length})`
        } else if (first.link_group) {
          label = `${first.link_group} (×${list.length})`
        } else if (list.length > 1) {
          label = `×${list.length} · ${first.src_port_rate}`
        } else {
          label = `${first.src_port_name} ↔ ${first.dst_port_name}`
        }

        descriptors.push({
          id: `edge_${key}`,
          nodeA: first.src_device_id,
          nodeB: first.dst_device_id,
          pairA: a,
          pairB: b,
          pairKey: `${a}||${b}`,
          usage: first.link_usage,
          isCrossRoom: first.space_type === 'cross_room',
          isIndividual: false,
          srcPortName: first.src_port_name,
          dstPortName: first.dst_port_name,
          label,
          linkIds: list.map((x) => x.id),
          title: `${first.src_hostname} ↔ ${first.dst_hostname} · ${label}`
        })
      }
    } else {
      for (const l of visibleLinks) {
        const [a, b] = l.src_device_id < l.dst_device_id
          ? [l.src_device_id, l.dst_device_id]
          : [l.dst_device_id, l.src_device_id]
        descriptors.push({
          id: `edge_lnk_${l.id}`,
          nodeA: l.src_device_id,
          nodeB: l.dst_device_id,
          pairA: a,
          pairB: b,
          pairKey: `${a}||${b}`,
          usage: l.link_usage,
          isCrossRoom: l.space_type === 'cross_room',
          isIndividual: true,
          srcPortName: l.src_port_name,
          dstPortName: l.dst_port_name,
          label: `${l.src_port_name} ↔ ${l.dst_port_name}`,
          linkIds: [l.id],
          title: `${l.src_hostname}(${l.src_port_name}) ↔ ${l.dst_hostname}(${l.dst_port_name})`
        })
      }
    }

    // Group descriptors by undirected canonical pairKey so parallel lines never overlap regardless of direction
    const byPair = new Map<string, EdgeDescriptor[]>()
    for (const desc of descriptors) {
      const arr = byPair.get(desc.pairKey) || []
      arr.push(desc)
      byPair.set(desc.pairKey, arr)
    }

    for (const group of byPair.values()) {
      group.sort((x, y) => x.srcPortName.localeCompare(y.srcPortName) || x.id.localeCompare(y.id))
      const total = group.length
      const metrics = computePairParallelMetrics(group[0].pairA, group[0].pairB, total)

      group.forEach((desc, idx) => {
        const style = edgeVisualStyle(desc.usage, desc.isCrossRoom, desc.linkIds.length, desc.isIndividual)
        const offset = (idx - (total - 1) / 2) * metrics.spacing
        const ox = Math.round(metrics.nx * offset * 10) / 10
        const oy = Math.round(metrics.ny * offset * 10) / 10

        const labels = desc.isIndividual
          ? buildIndividualLinkLabels(
              desc.srcPortName,
              desc.dstPortName,
              style.stroke,
              style.textColor,
              metrics.dotDist,
              metrics.portDist
            )
          : buildAggregatedEdgeLabel(desc.label, style.textColor, style.stroke)

        graph!.addEdge({
          id: desc.id,
          source: {
            cell: desc.nodeA,
            anchor: { name: 'center', args: { dx: ox, dy: oy } },
            connectionPoint: 'bbox'
          },
          target: {
            cell: desc.nodeB,
            anchor: { name: 'center', args: { dx: ox, dy: oy } },
            connectionPoint: 'bbox'
          },
          vertices: [],
          router: { name: 'normal' },
          connector: { name: 'normal' },
          zIndex: 6,
          data: {
            linkIds: desc.linkIds,
            title: desc.title,
            pair: { a: desc.nodeA, b: desc.nodeB },
            pairKey: desc.pairKey,
            pairA: desc.pairA,
            pairB: desc.pairB,
            pairIdx: idx,
            nodeA: desc.nodeA,
            nodeB: desc.nodeB,
            isIndividual: desc.isIndividual,
            srcPortName: desc.srcPortName,
            dstPortName: desc.dstPortName,
            strokeColor: style.stroke,
            textColor: style.textColor
          },
          attrs: {
            line: {
              stroke: style.stroke,
              strokeWidth: style.width,
              strokeDasharray: style.dash,
              targetMarker: null,
              sourceMarker: null,
              style: { cursor: 'pointer' }
            }
          },
          labels
        })
      })
    }
  } finally {
    isSyncingGraph = false
  }
}

function edgeVisualStyle(usage: string, isCrossRoom: boolean, count: number, isIndividual: boolean) {
  switch (usage) {
    case 'peer-link':
      return { stroke: '#7e22ce', width: isIndividual ? 2.2 : 3.4, dash: undefined, textColor: '#6b21a8' }
    case 'dad':
      return { stroke: '#d97706', width: 1.8, dash: '6 4', textColor: '#92400e' }
    case 'stack-link':
      return { stroke: '#059669', width: isIndividual ? 2.2 : 3.2, dash: '9 3 2 3', textColor: '#065f46' }
    case 'mgmt':
    case 'console':
      return { stroke: '#64748b', width: 1.5, dash: '4 4', textColor: '#475569' }
    default:
      if (isCrossRoom) {
        return { stroke: '#dc2626', width: isIndividual ? 1.8 : count > 1 ? 2.8 : 2, dash: undefined, textColor: '#991b1b' }
      }
      return { stroke: '#1e293b', width: isIndividual ? 1.7 : count > 1 ? 2.8 : 1.9, dash: undefined, textColor: '#0f172a' }
  }
}

function resolveDeviceRegion(data: { region?: string; room?: string }): string {
  const r = (data?.region || '').trim()
  if (r && r !== '默认区域') return r
  const rm = (data?.room || '').trim()
  if (rm && store.roomRegionMap[rm]) return store.roomRegionMap[rm]
  if (r === '默认区域') return '默认区域'
  return ''
}

function classifyDeviceTier(dev: ProjectDevice, degree: number): number {
  const role = (dev.role || '').toLowerCase()
  const host = (dev.hostname || '').toLowerCase()
  const cat = (dev.category || '').toLowerCase()
  const text = `${role} ${host}`

  if (cat === 'router' || cat === 'firewall' || text.includes('出口') || text.includes('边界') || text.includes('fw') || text.includes('rt')) {
    return 0
  }
  if (dev.form_factor === 'chassis' || text.includes('核心') || text.includes('core') || text.includes('spine')) {
    return 1
  }
  if (text.includes('汇聚') || text.includes('agg') || text.includes('dist')) {
    return 2
  }
  if (cat === 'server' || cat === 'storage' || text.includes('服务器') || text.includes('srv') || text.includes('存储')) {
    return 4
  }
  if (text.includes('接入') || text.includes('access') || text.includes('leaf') || text.includes('tor')) {
    return 3
  }
  if (degree >= 4) {
    return 2
  }
  return 3
}

function orderTierDevices(devs: ProjectDevice[], haMap: Map<string, Set<string>>): ProjectDevice[] {
  const sorted = [...devs].sort((a, b) => {
    const rmCmp = (a.room || '').localeCompare(b.room || '', 'zh-CN')
    if (rmCmp !== 0) return rmCmp
    const cabCmp = (a.cabinet || '').localeCompare(b.cabinet || '', 'zh-CN')
    if (cabCmp !== 0) return cabCmp
    return a.hostname.localeCompare(b.hostname, 'zh-CN')
  })
  const tierIdSet = new Set(sorted.map((d) => d.id))
  const byId = new Map(sorted.map((d) => [d.id, d]))
  const visited = new Set<string>()
  const out: ProjectDevice[] = []

  for (const d of sorted) {
    if (visited.has(d.id)) continue
    visited.add(d.id)
    out.push(d)
    const partners = haMap.get(d.id)
    if (partners) {
      for (const pid of partners) {
        if (!visited.has(pid) && tierIdSet.has(pid)) {
          const p = byId.get(pid)
          if (p) {
            visited.add(pid)
            out.push(p)
          }
        }
      }
    }
  }
  return out
}

function buildCanvasLinkMaps(onCanvas: ProjectDevice[]) {
  const onCanvasIds = new Set(onCanvas.map((d) => d.id))
  const degreeMap = new Map<string, number>()
  const haMap = new Map<string, Set<string>>()

  for (const l of store.links) {
    if (!onCanvasIds.has(l.src_device_id) || !onCanvasIds.has(l.dst_device_id)) continue
    degreeMap.set(l.src_device_id, (degreeMap.get(l.src_device_id) || 0) + 1)
    degreeMap.set(l.dst_device_id, (degreeMap.get(l.dst_device_id) || 0) + 1)
    if (l.link_usage === 'peer-link' || l.link_usage === 'dad' || l.link_usage === 'stack-link') {
      if (!haMap.has(l.src_device_id)) haMap.set(l.src_device_id, new Set())
      if (!haMap.has(l.dst_device_id)) haMap.set(l.dst_device_id, new Set())
      haMap.get(l.src_device_id)!.add(l.dst_device_id)
      haMap.get(l.dst_device_id)!.add(l.src_device_id)
    }
  }
  return { degreeMap, haMap }
}

function buildOrderedRegionKeys(keys: Iterable<string>): string[] {
  const keySet = new Set(keys)
  const ordered: string[] = []
  const used = new Set<string>()
  for (const r of store.uniqueRegions) {
    if (keySet.has(r) && !used.has(r)) {
      ordered.push(r)
      used.add(r)
    }
  }
  const rest = Array.from(keySet)
    .filter((k) => !used.has(k) && k !== '默认区域' && k !== '未分配区域')
    .sort((a, b) => a.localeCompare(b, 'zh-CN'))
  ordered.push(...rest)
  if (keySet.has('默认区域') && !used.has('默认区域')) ordered.push('默认区域')
  if (keySet.has('未分配区域') && !used.has('未分配区域')) ordered.push('未分配区域')
  return ordered
}

function buildOrderedRoomKeys(keys: Iterable<string>): string[] {
  const keySet = new Set(keys)
  const ordered: string[] = []
  const used = new Set<string>()
  for (const rm of store.uniqueRooms) {
    if (keySet.has(rm) && !used.has(rm)) {
      ordered.push(rm)
      used.add(rm)
    }
  }
  const rest = Array.from(keySet)
    .filter((k) => !used.has(k) && k !== '未分配机房')
    .sort((a, b) => a.localeCompare(b, 'zh-CN'))
  ordered.push(...rest)
  if (keySet.has('未分配机房') && !used.has('未分配机房')) ordered.push('未分配机房')
  return ordered
}

function buildTierSubRows(
  devs: ProjectDevice[],
  degreeMap: Map<string, number>,
  haMap: Map<string, Set<string>>,
  maxCols: number
): ProjectDevice[][] {
  const tiers: ProjectDevice[][] = [[], [], [], [], []]
  for (const d of devs) {
    tiers[classifyDeviceTier(d, degreeMap.get(d.id) || 0)].push(d)
  }
  const subRows: ProjectDevice[][] = []
  for (const tierList of tiers) {
    if (tierList.length === 0) continue
    const ordered = orderTierDevices(tierList, haMap)
    for (let i = 0; i < ordered.length; i += maxCols) {
      subRows.push(ordered.slice(i, i + maxCols))
    }
  }
  return subRows
}

function measureAndLayoutSubRows(subRows: ProjectDevice[][], colStep: number, rowGapY: number) {
  const blockMaxCols = Math.max(1, ...subRows.map((rw) => rw.length))
  const width = (blockMaxCols - 1) * colStep + NODE_W
  const items: { device: ProjectDevice; relX: number; relY: number }[] = []
  let localY = 0
  for (const rw of subRows) {
    const rwW = (rw.length - 1) * colStep + NODE_W
    const offsetX = Math.round((width - rwW) / 2)
    let maxRowH = NODE_H
    rw.forEach((d, cIdx) => {
      const nodeH = getDeviceNodeLayout(d.hostname).nodeH
      if (nodeH > maxRowH) maxRowH = nodeH
      items.push({
        device: d,
        relX: offsetX + cIdx * colStep,
        relY: localY
      })
    })
    localY += maxRowH + rowGapY
  }
  const height = Math.max(NODE_H, localY - rowGapY)
  return { width, height, items }
}

function renderRoomFramesOnly() {
  if (!graph) return
  const existingFrames = graph.getNodes().filter((n) => n.id.startsWith('room_frame_'))
  for (const f of existingFrames) {
    graph.removeNode(f)
  }
  if (!showRoomFrames.value) return

  const devNodes = graph.getNodes().filter((n) => !n.id.startsWith('room_frame_'))
  const palette = [
    { stroke: '#93c5fd', fill: 'rgba(219, 234, 254, 0.28)', outerFill: 'rgba(219, 234, 254, 0.18)', pill: '#1d4ed8' },
    { stroke: '#6ee7b7', fill: 'rgba(209, 250, 229, 0.28)', outerFill: 'rgba(209, 250, 229, 0.18)', pill: '#047857' },
    { stroke: '#fcd34d', fill: 'rgba(254, 243, 199, 0.28)', outerFill: 'rgba(254, 243, 199, 0.18)', pill: '#b45309' },
    { stroke: '#c4b5fd', fill: 'rgba(237, 233, 254, 0.28)', outerFill: 'rgba(237, 233, 254, 0.18)', pill: '#6d28d9' }
  ]

  let idx = 0
  const addFrameNode = (opts: {
    x: number
    y: number
    width: number
    height: number
    zIndex: number
    rx: number
    fill: string
    stroke: string
    strokeWidth: number
    dash: string
    title: string
    titleColor: string
    fontSize: number
    refX: number
  }) => {
    idx++
    graph!.addNode({
      id: `room_frame_${idx}`,
      x: opts.x,
      y: opts.y,
      width: opts.width,
      height: opts.height,
      zIndex: opts.zIndex,
      movable: false,
      selectable: false,
      data: { isRoomFrame: true },
      markup: [
        { tagName: 'rect', selector: 'box' },
        { tagName: 'text', selector: 'title' }
      ],
      attrs: {
        box: {
          width: opts.width,
          height: opts.height,
          rx: opts.rx,
          ry: opts.rx,
          fill: opts.fill,
          stroke: opts.stroke,
          strokeWidth: opts.strokeWidth,
          strokeDasharray: opts.dash,
          style: { pointerEvents: 'none' }
        },
        title: {
          text: opts.title,
          refX: opts.refX,
          refY: 18,
          textAnchor: 'start',
          textVerticalAnchor: 'middle',
          fill: opts.titleColor,
          fontSize: opts.fontSize,
          fontWeight: 700,
          fontFamily: 'Microsoft YaHei, sans-serif',
          style: { pointerEvents: 'none' }
        }
      }
    })
  }

  if (frameGroupMode.value === 'region_room') {
    const regGroups = new Map<string, { title: string; xs: number[]; ys: number[]; hasInnerRoom: boolean }>()
    const roomGroups = new Map<string, { title: string; xs: number[]; ys: number[] }>()

    for (const n of devNodes) {
      const data = n.getData()
      const reg = resolveDeviceRegion(data || {})
      const room = (data?.room || '').trim()
      const pos = n.getPosition()
      const size = n.getSize()

      if (reg) {
        let rg = regGroups.get(reg)
        if (!rg) {
          rg = { title: `[区域] ${reg}`, xs: [], ys: [], hasInnerRoom: false }
          regGroups.set(reg, rg)
        }
        rg.xs.push(pos.x, pos.x + size.width)
        rg.ys.push(pos.y, pos.y + size.height)
        if (room) rg.hasInnerRoom = true
      }

      if (room) {
        const rk = `${reg || '__noreg__'}::${room}`
        let rmg = roomGroups.get(rk)
        if (!rmg) {
          rmg = { title: `[机房] ${room}`, xs: [], ys: [] }
          roomGroups.set(rk, rmg)
        }
        rmg.xs.push(pos.x, pos.x + size.width)
        rmg.ys.push(pos.y, pos.y + size.height)
      }
    }

    let colorIdx = 0
    for (const [, rg] of regGroups.entries()) {
      const padX = rg.hasInnerRoom ? 46 : 28
      const padTop = rg.hasInnerRoom ? 70 : 40
      const padBot = rg.hasInnerRoom ? 38 : 24
      const minX = Math.min(...rg.xs) - padX
      const maxX = Math.max(...rg.xs) + padX
      const minY = Math.min(...rg.ys) - padTop
      const maxY = Math.max(...rg.ys) + padBot
      const c = palette[colorIdx % palette.length]
      colorIdx++

      addFrameNode({
        x: minX,
        y: minY,
        width: Math.max(260, maxX - minX),
        height: Math.max(150, maxY - minY),
        zIndex: 1,
        rx: 12,
        fill: c.outerFill,
        stroke: c.stroke,
        strokeWidth: 2.2,
        dash: '12 6',
        title: rg.title,
        titleColor: c.pill,
        fontSize: 13.5,
        refX: 16
      })
    }

    for (const [, rmg] of roomGroups.entries()) {
      const padX = 24
      const padTop = 36
      const padBot = 20
      const minX = Math.min(...rmg.xs) - padX
      const maxX = Math.max(...rmg.xs) + padX
      const minY = Math.min(...rmg.ys) - padTop
      const maxY = Math.max(...rmg.ys) + padBot

      addFrameNode({
        x: minX,
        y: minY,
        width: Math.max(220, maxX - minX),
        height: Math.max(120, maxY - minY),
        zIndex: 2,
        rx: 8,
        fill: 'rgba(255, 255, 255, 0.58)',
        stroke: '#64748b',
        strokeWidth: 1.6,
        dash: '6 4',
        title: rmg.title,
        titleColor: '#334155',
        fontSize: 12,
        refX: 12
      })
    }
    return
  }

  const groups = new Map<string, { title: string; xs: number[]; ys: number[] }>()
  for (const n of devNodes) {
    const data = n.getData()
    const reg = resolveDeviceRegion(data || {})
    const room = (data?.room || '').trim()
    let groupKey = ''
    let title = ''

    if (frameGroupMode.value === 'region') {
      if (!reg) continue
      groupKey = `region::${reg}`
      title = `[区域] ${reg}`
    } else if (frameGroupMode.value === 'room_only') {
      if (!room) continue
      groupKey = `room_only::${room}`
      title = `[机房] ${room}`
    } else if (room) {
      const label = reg && reg !== '默认区域' ? `${reg} · ${room}` : room
      groupKey = `room::${label}`
      title = `[机房] ${label}`
    } else if (reg) {
      groupKey = `region_only::${reg}`
      title = `[区域] ${reg}`
    } else {
      continue
    }

    const pos = n.getPosition()
    const size = n.getSize()
    let g = groups.get(groupKey)
    if (!g) {
      g = { title, xs: [], ys: [] }
      groups.set(groupKey, g)
    }
    g.xs.push(pos.x, pos.x + size.width)
    g.ys.push(pos.y, pos.y + size.height)
  }

  let colorIdx = 0
  for (const [, g] of groups.entries()) {
    const padX = 28
    const padTop = 40
    const padBot = 24
    const minX = Math.min(...g.xs) - padX
    const maxX = Math.max(...g.xs) + padX
    const minY = Math.min(...g.ys) - padTop
    const maxY = Math.max(...g.ys) + padBot
    const c = palette[colorIdx % palette.length]
    colorIdx++

    addFrameNode({
      x: minX,
      y: minY,
      width: Math.max(240, maxX - minX),
      height: Math.max(130, maxY - minY),
      zIndex: 1,
      rx: 10,
      fill: c.fill,
      stroke: c.stroke,
      strokeWidth: 2,
      dash: '8 5',
      title: g.title,
      titleColor: c.pill,
      fontSize: 13,
      refX: 14
    })
  }
}

async function autoLayoutByRegion() {
  if (!store.currentProject) return
  const onCanvas = store.devices.filter((d) => d.on_canvas)
  if (onCanvas.length === 0) return

  const { degreeMap, haMap } = buildCanvasLinkMaps(onCanvas)
  const byRegion = new Map<string, ProjectDevice[]>()
  for (const d of onCanvas) {
    const regKey = resolveDeviceRegion(d) || '未分配区域'
    const arr = byRegion.get(regKey) || []
    arr.push(d)
    byRegion.set(regKey, arr)
  }

  const orderedKeys = buildOrderedRegionKeys(byRegion.keys())
  const colStep = 240
  const maxCols = 4
  const maxRegionCols = 3
  const gapX = 130
  const gapY = 130

  const patches: { id: string; on_canvas: boolean; canvas_x: number; canvas_y: number }[] = []
  let gridX = 80
  let gridY = 90
  let gridCol = 0
  let rowMaxBlockH = 0

  for (const key of orderedKeys) {
    const list = byRegion.get(key) || []
    const subRows = buildTierSubRows(list, degreeMap, haMap, maxCols)
    const block = measureAndLayoutSubRows(subRows, colStep, 62)

    if (gridCol >= maxRegionCols) {
      gridX = 80
      gridY += rowMaxBlockH + gapY
      gridCol = 0
      rowMaxBlockH = 0
    }

    for (const item of block.items) {
      patches.push({
        id: item.device.id,
        on_canvas: true,
        canvas_x: gridX + item.relX,
        canvas_y: gridY + item.relY
      })
    }

    if (block.height > rowMaxBlockH) rowMaxBlockH = block.height
    gridX += block.width + gapX
    gridCol++
  }

  frameGroupMode.value = 'region'
  try {
    await api.patchPositions(store.currentProject.id, patches)
    await store.reloadProjectAll()
    setTimeout(() => fitView(), 60)
    message.success('已按区域自动分组排版')
  } catch (e: any) {
    message.error(e.message)
  }
}

async function autoLayoutByRegionThenRoom() {
  if (!store.currentProject) return
  const onCanvas = store.devices.filter((d) => d.on_canvas)
  if (onCanvas.length === 0) return

  const { degreeMap, haMap } = buildCanvasLinkMaps(onCanvas)
  const byRegion = new Map<string, ProjectDevice[]>()
  for (const d of onCanvas) {
    const regKey = resolveDeviceRegion(d) || '未分配区域'
    const arr = byRegion.get(regKey) || []
    arr.push(d)
    byRegion.set(regKey, arr)
  }

  const orderedRegionKeys = buildOrderedRegionKeys(byRegion.keys())
  const colStep = 240
  const maxDevColsInRoom = 3
  const nodeRowGapY = 62
  const maxRoomsPerRegionRow = 2
  const innerRoomGapX = 88
  const innerRoomGapY = 96
  const maxRegionCols = 2
  const outerRegionGapX = 156
  const outerRegionGapY = 170

  const patches: { id: string; on_canvas: boolean; canvas_x: number; canvas_y: number }[] = []
  let gridX = 100
  let gridY = 110
  let gridCol = 0
  let rowMaxRegionH = 0

  for (const regKey of orderedRegionKeys) {
    const regDevs = byRegion.get(regKey) || []
    const byRoom = new Map<string, ProjectDevice[]>()
    for (const d of regDevs) {
      const rmKey = (d.room || '').trim() || '未分配机房'
      const arr = byRoom.get(rmKey) || []
      arr.push(d)
      byRoom.set(rmKey, arr)
    }
    const orderedRooms = buildOrderedRoomKeys(byRoom.keys())

    const roomPlacements: {
      offsetX: number
      offsetY: number
      items: { device: ProjectDevice; relX: number; relY: number }[]
    }[] = []
    let innerX = 0
    let innerY = 0
    let innerCol = 0
    let innerRowMaxH = 0
    let regionW = NODE_W
    let regionH = NODE_H

    for (const rmKey of orderedRooms) {
      const roomDevs = byRoom.get(rmKey) || []
      const subRows = buildTierSubRows(roomDevs, degreeMap, haMap, maxDevColsInRoom)
      const roomBlock = measureAndLayoutSubRows(subRows, colStep, nodeRowGapY)

      if (innerCol >= maxRoomsPerRegionRow) {
        innerX = 0
        innerY += innerRowMaxH + innerRoomGapY
        innerCol = 0
        innerRowMaxH = 0
      }

      roomPlacements.push({
        offsetX: innerX,
        offsetY: innerY,
        items: roomBlock.items
      })

      regionW = Math.max(regionW, innerX + roomBlock.width)
      regionH = Math.max(regionH, innerY + roomBlock.height)
      if (roomBlock.height > innerRowMaxH) innerRowMaxH = roomBlock.height
      innerX += roomBlock.width + innerRoomGapX
      innerCol++
    }

    if (gridCol >= maxRegionCols) {
      gridX = 100
      gridY += rowMaxRegionH + outerRegionGapY
      gridCol = 0
      rowMaxRegionH = 0
    }

    for (const rp of roomPlacements) {
      for (const item of rp.items) {
        patches.push({
          id: item.device.id,
          on_canvas: true,
          canvas_x: gridX + rp.offsetX + item.relX,
          canvas_y: gridY + rp.offsetY + item.relY
        })
      }
    }

    if (regionH > rowMaxRegionH) rowMaxRegionH = regionH
    gridX += regionW + outerRegionGapX
    gridCol++
  }

  frameGroupMode.value = 'region_room'
  try {
    await api.patchPositions(store.currentProject.id, patches)
    await store.reloadProjectAll()
    setTimeout(() => fitView(), 60)
    message.success('已在区域排版基础上按机房自动排版（双击可仅按机房排版）')
  } catch (e: any) {
    message.error(e.message)
  }
}

async function autoLayoutByRoomOnly() {
  if (!store.currentProject) return
  const onCanvas = store.devices.filter((d) => d.on_canvas)
  if (onCanvas.length === 0) return

  const { degreeMap, haMap } = buildCanvasLinkMaps(onCanvas)
  const byRoom = new Map<string, ProjectDevice[]>()
  for (const d of onCanvas) {
    const rmKey = (d.room || '').trim() || '未分配机房'
    const arr = byRoom.get(rmKey) || []
    arr.push(d)
    byRoom.set(rmKey, arr)
  }

  const orderedRooms = buildOrderedRoomKeys(byRoom.keys())
  const colStep = 240
  const maxCols = 3
  const maxRoomCols = 3
  const roomGapX = 130
  const roomGapY = 130

  const patches: { id: string; on_canvas: boolean; canvas_x: number; canvas_y: number }[] = []
  let gridX = 80
  let gridY = 90
  let gridCol = 0
  let rowMaxH = 0

  for (const rmKey of orderedRooms) {
    const list = byRoom.get(rmKey) || []
    const subRows = buildTierSubRows(list, degreeMap, haMap, maxCols)
    const block = measureAndLayoutSubRows(subRows, colStep, 62)

    if (gridCol >= maxRoomCols) {
      gridX = 80
      gridY += rowMaxH + roomGapY
      gridCol = 0
      rowMaxH = 0
    }

    for (const item of block.items) {
      patches.push({
        id: item.device.id,
        on_canvas: true,
        canvas_x: gridX + item.relX,
        canvas_y: gridY + item.relY
      })
    }

    if (block.height > rowMaxH) rowMaxH = block.height
    gridX += block.width + roomGapX
    gridCol++
  }

  frameGroupMode.value = 'room_only'
  try {
    await api.patchPositions(store.currentProject.id, patches)
    await store.reloadProjectAll()
    setTimeout(() => fitView(), 60)
    message.success('已仅按机房自动分组排版')
  } catch (e: any) {
    message.error(e.message)
  }
}

function onDropToCanvas(ev: DragEvent) {
  if (!graph || !ev.dataTransfer) return
  const pt = graph.clientToLocal({ x: ev.clientX, y: ev.clientY })
  const tplId = ev.dataTransfer.getData('application/lingtopo-template')
  const existingDevId = ev.dataTransfer.getData('application/lingtopo-device')

  if (tplId) {
    emit('request-drop-template', {
      templateId: tplId,
      x: Math.round(pt.x - NODE_W / 2),
      y: Math.round(pt.y - NODE_H / 2)
    })
  } else if (existingDevId) {
    emit('request-place-existing', {
      deviceId: existingDevId,
      x: Math.round(pt.x - NODE_W / 2),
      y: Math.round(pt.y - NODE_H / 2)
    })
  }
}

function zoomBy(delta: number) {
  graph?.zoom(delta)
}

function fitView() {
  if (!graph || canvasDevicesCount.value === 0) return
  graph.zoomToFit({ padding: 48, maxScale: 1.2 })
}

function editSingleFromBundle(lnk: ProjectLink) {
  bundleDialogVisible.value = false
  emit('edit-link', lnk)
}

async function deleteSingleFromBundle(lnk: ProjectLink) {
  if (!store.currentProject) return
  try {
    await api.deleteLink(store.currentProject.id, lnk.id)
    await store.reloadProjectAll()
    activeBundleLinks.value = activeBundleLinks.value.filter((x) => x.id !== lnk.id)
    if (activeBundleLinks.value.length === 0) {
      bundleDialogVisible.value = false
    }
    message.success('已删除该条物理连线')
  } catch (e: any) {
    message.error(e.message)
  }
}

function addMoreLinksBetweenPair() {
  if (!activeBundlePair.value) return
  const pair = activeBundlePair.value
  bundleDialogVisible.value = false
  queuedDstDeviceId.value = pair.b
  void openPortPickerForNode(pair.a, 'src')
}

// Export helpers exposed to WorkspaceView for PNG / SVG / LLD Sheet 1 embedding / PDF
function exportSVGString(): Promise<string> {
  return new Promise((resolve) => {
    if (!graph || canvasDevicesCount.value === 0) {
      resolve('')
      return
    }
    setAllPortMagnetsOpacity(0)
    let settled = false
    const timer = setTimeout(() => {
      if (!settled) {
        settled = true
        resolve('')
      }
    }, 4000)
    try {
      graph.toSVG(
        (svgStr: string) => {
          if (!settled) {
            settled = true
            clearTimeout(timer)
            resolve(svgStr || '')
          }
        },
        { preserveDimensions: true, copyStyles: false }
      )
    } catch {
      if (!settled) {
        settled = true
        clearTimeout(timer)
        resolve('')
      }
    }
  })
}

function exportPNGDataURL(scale = 2): Promise<string> {
  return new Promise((resolve) => {
    if (!graph || canvasDevicesCount.value === 0) {
      resolve('')
      return
    }
    setAllPortMagnetsOpacity(0)
    let settled = false
    const timer = setTimeout(() => {
      if (!settled) {
        settled = true
        resolve('')
      }
    }, 5000)
    try {
      graph.toPNG(
        (dataUri: string) => {
          if (!settled) {
            settled = true
            clearTimeout(timer)
            resolve(dataUri || '')
          }
        },
        {
          padding: 36,
          backgroundColor: '#ffffff',
          ratio: String(scale),
          quality: 1,
          copyStyles: false
        }
      )
    } catch {
      if (!settled) {
        settled = true
        clearTimeout(timer)
        resolve('')
      }
    }
  })
}

defineExpose({
  fitView,
  exportSVGString,
  exportPNGDataURL
})

function truncateText(s: string, maxLen: number): string {
  if (!s) return ''
  return s.length > maxLen ? s.slice(0, maxLen - 1) + '…' : s
}

watch(
  () => [store.devices, store.links, store.aggregateLinksMode, store.selectedDeviceId, showRoomFrames.value, frameGroupMode.value],
  () => {
    syncGraphFromStore()
  },
  { deep: true }
)

onMounted(() => {
  initGraph()
  window.addEventListener('keydown', onGlobalKeyDown)
  setTimeout(() => fitView(), 120)
})

onBeforeUnmount(() => {
  window.removeEventListener('keydown', onGlobalKeyDown)
  if (posDebounceTimer) clearTimeout(posDebounceTimer)
  if (roomLayoutClickTimer) clearTimeout(roomLayoutClickTimer)
  resizeObserver?.disconnect()
  graph?.dispose()
  graph = null
})
</script>

<style scoped>
.canvas-wrapper {
  flex: 1;
  position: relative;
  overflow: hidden;
  display: flex;
  flex-direction: column;
}
.canvas-wrapper.connect-cursor :deep(.x6-graph-svg) {
  cursor: crosshair;
}
.x6-stage {
  flex: 1;
  width: 100%;
  height: 100%;
}
.canvas-hud-top {
  position: absolute;
  top: 12px;
  left: 12px;
  right: 12px;
  z-index: 8;
  display: flex;
  justify-content: space-between;
  align-items: center;
  flex-wrap: wrap;
  pointer-events: none;
  gap: 12px;
}
.hud-pill {
  background: rgba(255, 255, 255, 0.9);
  backdrop-filter: blur(10px);
  border: 1px solid #e2e8f0;
  border-radius: 10px;
  padding: 5px 10px;
  display: flex;
  align-items: center;
  flex-wrap: wrap;
  gap: 10px;
  pointer-events: auto;
  box-shadow: 0 4px 14px rgba(15, 23, 42, 0.08);
  font-size: 12px;
  color: #334155;
}
.hud-switch-item {
  display: inline-flex;
  align-items: center;
  gap: 6px;
}
.hud-sep {
  width: 1px;
  height: 16px;
  background: #e2e8f0;
}
.canvas-tool-strip {
  position: absolute;
  top: 56px;
  left: 12px;
  z-index: 12;
  background: rgba(255, 255, 255, 0.96);
  border: 1px solid #cbd5e1;
  border-radius: 8px;
  padding: 4px;
  display: flex;
  flex-direction: column;
  gap: 4px;
  box-shadow: 0 3px 10px rgba(15, 23, 42, 0.08);
}
.tool-btn {
  width: 44px;
  height: 44px;
  border: 1px solid transparent;
  background: transparent;
  border-radius: 6px;
  display: flex;
  flex-direction: column;
  align-items: center;
  justify-content: center;
  gap: 2px;
  cursor: pointer;
  color: #334155;
  font-size: 10.5px;
  transition: all 0.15s;
}
.tool-btn:hover {
  background: #f1f5f9;
  color: #1d4ed8;
}
.tool-btn.active {
  background: #eff6ff;
  border-color: #3b82f6;
  color: #1d4ed8;
  font-weight: 700;
}
.connect-mode-banner {
  position: absolute;
  top: 54px;
  left: 50%;
  transform: translateX(-50%);
  z-index: 15;
  background: rgba(15, 23, 42, 0.9);
  color: #f8fafc;
  padding: 6px 14px;
  border-radius: 999px;
  font-size: 12px;
  display: flex;
  align-items: center;
  box-shadow: 0 4px 12px rgba(15, 23, 42, 0.25);
}
.connect-mode-banner code {
  color: #38bdf8;
  font-family: Consolas, monospace;
}
.connect-preview-overlay {
  position: absolute;
  inset: 0;
  width: 100%;
  height: 100%;
  pointer-events: none;
  z-index: 11;
}
.canvas-port-picker {
  position: absolute;
  z-index: 30;
  width: 222px;
  background: #263238;
  color: #f1f5f9;
  border-radius: 6px;
  border: 1px solid #37474f;
  box-shadow: 0 10px 26px rgba(15, 23, 42, 0.42);
  overflow: hidden;
  user-select: none;
}
.pp-header {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 7px 10px;
  background: #1e272c;
  border-bottom: 1px solid #37474f;
  font-size: 12px;
  font-weight: 700;
}
.pp-title {
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.pp-close {
  border: none;
  background: transparent;
  color: #94a3b8;
  cursor: pointer;
  font-size: 12px;
  padding: 0 2px;
}
.pp-close:hover {
  color: #ffffff;
}
.pp-search {
  padding: 5px 8px;
  background: #1e272c;
  border-bottom: 1px solid #37474f;
}
.pp-search-input {
  width: 100%;
  box-sizing: border-box;
  background: #2e3b42;
  border: 1px solid #455a64;
  border-radius: 4px;
  color: #f8fafc;
  font-size: 11.5px;
  padding: 3px 7px;
  outline: none;
}
.pp-search-input:focus {
  border-color: #38bdf8;
}
.pp-loading,
.pp-empty {
  padding: 16px 10px;
  text-align: center;
  font-size: 12px;
  color: #94a3b8;
}
.pp-list {
  max-height: 256px;
  overflow-y: auto;
  padding: 4px 0;
}
.pp-list::-webkit-scrollbar {
  width: 6px;
}
.pp-list::-webkit-scrollbar-thumb {
  background: #455a64;
  border-radius: 3px;
}
.pp-item {
  display: flex;
  justify-content: space-between;
  align-items: center;
  padding: 5px 10px;
  font-size: 12px;
  cursor: pointer;
  transition: background 0.1s;
}
.pp-item:hover:not(.disabled) {
  background: #37474f;
  color: #ffffff;
}
.pp-item.disabled {
  opacity: 0.42;
  cursor: not-allowed;
}
.pp-port-left {
  display: flex;
  align-items: center;
  gap: 7px;
  min-width: 0;
}
.pp-jack-icon {
  flex-shrink: 0;
  color: #cbd5e1;
}
.pp-port-name {
  font-family: Consolas, Arial, sans-serif;
  white-space: nowrap;
  overflow: hidden;
  text-overflow: ellipsis;
}
.pp-rate {
  font-size: 10.5px;
  color: #94a3b8;
  font-family: Consolas, monospace;
}
.pp-occ {
  font-size: 10.5px;
  color: #fca5a5;
}
.usage-legend {
  display: flex;
  align-items: center;
  gap: 6px;
  font-size: 11.5px;
  color: #475569;
}
.dot {
  display: inline-block;
  width: 12px;
  height: 3px;
  margin-left: 4px;
  border-radius: 2px;
}
.dot.normal {
  background: #1e293b;
}
.dot.peer {
  background: #7e22ce;
  height: 4px;
}
.dot.dad {
  background: #d97706;
}
.dot.stack {
  background: #059669;
}
.dot.cross {
  background: #dc2626;
}
.canvas-empty-hint {
  position: absolute;
  top: 50%;
  left: 50%;
  transform: translate(-50%, -50%);
  text-align: center;
  pointer-events: none;
  background: rgba(255, 255, 255, 0.88);
  padding: 24px 36px;
  border-radius: 10px;
  border: 1px dashed #cbd5e1;
}
.canvas-empty-hint h3 {
  margin: 0 0 8px;
  color: #1e293b;
}
.canvas-empty-hint p {
  margin: 4px 0;
  font-size: 13px;
  color: #64748b;
}
.canvas-empty-hint .sub {
  color: #2563eb;
}
.bundle-bar {
  display: flex;
  justify-content: space-between;
  align-items: center;
}
</style>
