import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, ref } from 'vue'
import { NDialogProvider, NMessageProvider, NNotificationProvider } from 'naive-ui'
import type { Edge, EdgeView, Graph, Node } from '@antv/x6'
import { installSvgGeometrySupport } from '@/__tests__/helpers/svg_geometry'
import TopologyCanvas from '@/components/TopologyCanvas.vue'
import { api } from '@/api/client'
import { setAuthSession } from '@/api/auth_session'
import { useWorkspaceStore } from '@/stores/workspace'
import type { ProjectDevice, ProjectLink } from '@/types/models'
import { computeNodeTotalBounds } from '@/utils/canvas_theme'
import { captureX6RoutePath, isOrthogonalRoute } from '@/utils/canvas_edge_router'
import ELK from 'elkjs/lib/elk.bundled.js'
import type { ElkLayoutWorkerRequest, ElkLayoutWorkerResponse } from '@/utils/canvas_elk_layout'

const { graphs } = vi.hoisted(() => ({ graphs: [] as Graph[] }))

// Keep the production Graph, renderer, routing, History and Selection real. Only
// provide the viewport measurement missing from happy-dom and retain the graph.
vi.mock('@antv/x6', async (original) => {
  const actual = await original<typeof import('@antv/x6')>()
  return {
    ...actual,
    Graph: class extends actual.Graph {
      constructor(options: ConstructorParameters<typeof actual.Graph>[0]) {
        super({ ...options, width: 960, height: 640 })
        graphs.push(this)
      }
    }
  }
})

vi.mock('@/utils/fe_logger', () => ({ feLogger: { info: vi.fn(), error: vi.fn() } }))
vi.mock('@/api/client', async (original) => ({
  ...await original<typeof import('@/api/client')>(),
  CLIENT_ID: 'advanced-integration-client',
  api: {
    getSystemInfo: vi.fn(), getProject: vi.fn(), listProjects: vi.fn(),
    getProjectSnapshot: vi.fn().mockResolvedValue({ devices: [], links: [], racks: [] }),
    patchPositions: vi.fn().mockResolvedValue({ updated: 1 }),
    saveCanvasPrefs: vi.fn().mockResolvedValue({ saved: true }),
  getCanvasState: vi.fn().mockResolvedValue({ annotations: [], layouts: [], active_layout_id: '' }),
    clearActiveCanvasLayout: vi.fn().mockResolvedValue({ cleared: true }),
    applyCanvasLayout: vi.fn(), saveCanvasLayout: vi.fn(), updateCanvasLayout: vi.fn(), deleteCanvasLayout: vi.fn(),
    batchUpdateDevices: vi.fn().mockResolvedValue({ updated_count: 0, media_warnings: [] }),
    updateAnnotation: vi.fn(), listDevices: vi.fn().mockResolvedValue([]),
    listDeviceInterfaces: vi.fn().mockResolvedValue([]),
    createLinks: vi.fn(), updateLink: vi.fn(), deleteLink: vi.fn(),
    batchUpdateDeviceColors: vi.fn(), updateDevice: vi.fn()
  }
}))

function makeDevice(id: string, x: number, y: number, room = '', extra: Partial<ProjectDevice> = {}): ProjectDevice {
  return {
    id, hostname: id, template_id: 'tpl_1', vendor: 'Huawei', category: 'Switch',
    form_factor: 'fixed', model: 'CE6881', role: '核心交换机', tier: '核心', status: 'new',
    serial_no: '', region: '', room, cabinet: '', u_start: null, u_height: 1,
    u_range_text: '', power_w: 100, weight_kg: 5, mgmt_ip: '', chassis_ready: true,
    on_canvas: true, canvas_x: x, canvas_y: y, canvas_color: '', remark: '',
    total_ports: 48, used_ports: 0, cards_summary: '', chassis_cards: [], lpu_slots: [],
    u_conflict: false, u_conflict_detail: '', created_at: '', updated_at: '', ...extra
  }
}

function makeLink(id: string, src: string, dst: string): ProjectLink {
  return {
    id, src_device_id: src, src_interface_id: src + '-' + id, dst_device_id: dst, dst_interface_id: dst + '-' + id,
    part_category: '光纤', src_optic_type: '10GBASE-SR', dst_optic_type: '10GBASE-SR', fiber_type: '多模',
    cable_length: 5, link_group: '', link_usage: 'normal', space_type: 'cross_room', is_cross_room: 'yes', is_cross_cabinet: '',
    remark: 'physical connection must stay intact', created_at: '', updated_at: '',
    src_hostname: src, src_model: 'CE6881', src_region: '', src_room: 'A', src_cabinet: '', src_u_text: '',
    src_port_name: '10GE1/0/1', src_connector: 'SFP+', src_port_rate: '10G', src_supported_rates: ['10G'],
    dst_hostname: dst, dst_model: 'CE6881', dst_region: '', dst_room: 'B', dst_cabinet: '', dst_u_text: '',
    dst_port_name: '10GE1/0/1', dst_connector: 'SFP+', dst_port_rate: '10G', dst_supported_rates: ['10G'], media_warning: ''
  }
}

function roomDevices() {
  return [makeDevice('a1', 120, 180, 'A'), makeDevice('a2', 120, 400, 'A'),
    makeDevice('b1', 880, 180, 'B'), makeDevice('b2', 880, 400, 'B'),
    makeDevice('off', 9000.25, 9000.5, 'A', { on_canvas: false })]
}

function roomLinks() {
  return [makeLink('internal', 'a1', 'a2'), makeLink('cross-1', 'a1', 'b1'),
    makeLink('cross-2', 'a2', 'b1'), makeLink('cross-3', 'a2', 'b2')]
}

const mounted: VueWrapper[] = []
let restoreSvgGeometry: (() => void) | undefined

async function setup(devices = roomDevices(), links = roomLinks(), savedPrefs: Record<string, unknown> = {}, projectId = 'advanced-A') {
  const store = useWorkspaceStore()
  store.currentProject = { id: projectId, name: projectId, db_filename: projectId + '.ltopo' } as any
  store.devices = devices
  store.links = links
  store.annotations = []
  store.savedCanvasPrefs = { nodeStyle: 'card', gridMode: 'none', showRoomFrames: true,
    showDomainFrames: false, frameGroupMode: 'room', ...savedPrefs }
  store.canvasLayouts = []
  store.activeCanvasLayoutId = ''
  store.selectedDeviceIds = []
  const active = ref(true)
  const Wrapper = defineComponent({
    setup: () => () => h(NMessageProvider, null, {
      default: () => h(NDialogProvider, null, {
        default: () => h(NNotificationProvider, null, {
          default: () => h(TopologyCanvas, { active: active.value })
        })
      })
    })
  })
  const wrapper = mount(Wrapper, { attachTo: document.body })
  mounted.push(wrapper)
  await flushPromises()
  const canvas = wrapper.findComponent(TopologyCanvas)
  const state = (canvas.vm as any).$.setupState
  state.setInteractionMode('select')
  const graph = graphs.at(-1)!
  return { store, wrapper, canvas, state, graph, active }
}

type Fixture = Awaited<ReturnType<typeof setup>>

function deviceNode(graph: Graph, id: string): Node {
  const node = graph.getCellById(id)
  expect(node?.isNode(), 'device node ' + id).toBe(true)
  return node as Node
}

function frameFor(graph: Graph, deviceId: string): Node {
  const node = graph.getNodes().find((node) => node.getData()?.isDraggableFrame
    && node.getData()?.frameKind === 'room' && node.getData()?.memberDeviceIds?.includes(deviceId))
  expect(node, 'room frame for ' + deviceId).toBeTruthy()
  return node!
}

function physicalEdge(graph: Graph, linkId: string): Edge {
  const edge = graph.getEdges().find((edge) => !edge.getData()?.isVisualEdge && edge.getData()?.linkIds?.includes(linkId))
  expect(edge, 'physical edge for ' + linkId).toBeTruthy()
  return edge!
}

function expectNativePortAnchors(graph: Graph) {
  let checked = 0
  for (const edge of graph.getEdges().filter((edge) => edge.isVisible())) {
    const view = graph.findViewByCell(edge) as EdgeView
    for (const side of ['source', 'target'] as const) {
      const terminal = side === 'source' ? edge.getSource() : edge.getTarget()
      if (!('cell' in terminal) || !terminal.port) continue
      const node = graph.getCellById(String(terminal.cell)) as Node
      const port = node.getPort(terminal.port)
      expect(port?.args).toBeTruthy()
      const position = node.getPosition()
      const anchor = side === 'source' ? view.sourceAnchor : view.targetAnchor
      // X6 renders anchor coordinates to hundredths; ELK sections retain full precision.
      expect(anchor.x).toBeCloseTo(position.x + Number(port!.args!.x), 2)
      expect(anchor.y).toBeCloseTo(position.y + Number(port!.args!.y), 2)
      checked++
    }
  }
  expect(checked).toBeGreaterThan(0)
}

function physicalSnapshot(fixture: Fixture) {
  return JSON.parse(JSON.stringify({ devices: fixture.store.devices, links: fixture.store.links }))
}
function expectNoPhysicalWrites() {
  expect(api.patchPositions).not.toHaveBeenCalled()
  expect(api.updateDevice).not.toHaveBeenCalled()
  expect(api.batchUpdateDevices).not.toHaveBeenCalled()
  expect(api.createLinks).not.toHaveBeenCalled()
  expect(api.updateLink).not.toHaveBeenCalled()
  expect(api.deleteLink).not.toHaveBeenCalled()
}

function pressKey(key: string, options: KeyboardEventInit = {}) {
  document.body.dispatchEvent(new KeyboardEvent('keydown', { bubbles: true, cancelable: true, key, ...options }))
}

beforeEach(() => {
  setActivePinia(createPinia())
  vi.clearAllMocks()
  localStorage.clear()
  setAuthSession({ enabled: false, authenticated: false })
  graphs.length = 0
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} unobserve() {} })
  // X6 textWrap needs Canvas2D.measureText; happy-dom has no raster context.
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation((() => ({
    font: '', measureText: (text: string) => ({ width: Array.from(text).length * 7 })
  })) as any)
  restoreSvgGeometry = installSvgGeometrySupport()
  // Browser capability shims match CanvasArrangeIntegration. They do not replace
  // any graph model, geometry, routing, history, or production event handlers.
  vi.spyOn(SVGElement.prototype, 'className', 'get').mockImplementation(function (this: SVGElement) {
    const element = this
    return {
      get baseVal() { return element.getAttribute('class') || '' },
      set baseVal(value: string) { element.setAttribute('class', value) },
      get animVal() { return element.getAttribute('class') || '' }
    }
  })
  vi.spyOn(SVGSVGElement.prototype, 'createSVGPoint').mockImplementation(() => {
    const point = new DOMPoint()
    point.matrixTransform = (matrix = {}) => {
      const { a = 1, b = 0, c = 0, d = 1, e = 0, f = 0 } = matrix
      return new DOMPoint(a * point.x + c * point.y + e, b * point.x + d * point.y + f)
    }
    return point
  })
  vi.spyOn(console, 'log')
  vi.spyOn(console, 'warn')
  vi.spyOn(console, 'error')
})

afterEach(async () => {
  try {
    for (const wrapper of mounted.splice(0)) wrapper.unmount()
    await flushPromises()
    expect(console.log).not.toHaveBeenCalled()
    expect(console.warn).not.toHaveBeenCalled()
    expect(console.error).not.toHaveBeenCalled()
  } finally {
    restoreSvgGeometry?.()
    restoreSvgGeometry = undefined
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
    vi.useRealTimers()
  }
})

// Only the Worker boundary is delayed; every graph layout is computed by real ELK.
class DelayedElkWorker {
  static workers: DelayedElkWorker[] = []
  request?: ElkLayoutWorkerRequest
  onmessage: ((event: { data: ElkLayoutWorkerResponse }) => void) | null = null
  onerror: unknown = null
  onmessageerror: unknown = null
  terminate = vi.fn()
  constructor() { DelayedElkWorker.workers.push(this) }
  postMessage(request: ElkLayoutWorkerRequest) { this.request = request }
  async complete() {
    const request = this.request!
    const graph = await new ELK().layout(request.graph)
    this.onmessage?.({ data: { type: 'result', requestId: request.requestId, contextKey: request.contextKey, graph } })
    return graph
  }
}

beforeEach(() => { DelayedElkWorker.workers = []; vi.stubGlobal('Worker', DelayedElkWorker) })

async function start(fixture: Fixture) {
  const pending = fixture.state.autoLayoutWithElk()
  await vi.waitFor(() => expect(DelayedElkWorker.workers).toHaveLength(1))
  return { pending, worker: DelayedElkWorker.workers[0]! }
}

function positions(graph: Graph) {
  return graph.getNodes().filter(node => node.getData()?.deviceId)
    .map(node => ({ id: node.id, ...node.getPosition() })).sort((a, b) => a.id.localeCompare(b.id))
}

function expectNoStalePositionWrites(fixture: Fixture) {
  for (const call of vi.mocked(api.patchPositions).mock.calls) {
    for (const patch of call[1]) {
      const node = fixture.graph.getCellById(patch.id)
      if (node?.isNode() && patch.canvas_x != null && patch.canvas_y != null) {
        expect({ x: patch.canvas_x, y: patch.canvas_y }).toEqual(node.getPosition())
      }
    }
  }
}

describe('ELK live graph input guards (F05)', () => {
  it('rejects a stale result after a real X6 drag before store coordinates flush', async () => {
    const f = await setup()
    const before = physicalSnapshot(f)
    const { pending, worker } = await start(f)
    const node = deviceNode(f.graph, 'a1')
    node.position(4200, 4300)
    // The production node:change:position listener has queued, not persisted, the drag.
    expect(f.store.devices.find(device => device.id === 'a1')!.canvas_x).toBe(before.devices[0].canvas_x)
    const edited = positions(f.graph)
    await worker.complete()
    await pending
    await flushPromises()
    expect(positions(f.graph)).toEqual(edited)
    expect(node.getPosition()).toEqual({ x: 4200, y: 4300 })
    expect(f.state.prefs.edgeRouting.routerMode).not.toBe('elk_orth')
    expect(worker.terminate).toHaveBeenCalledOnce()
    expectNoStalePositionWrites(f)
    expect(JSON.stringify(f.store.links)).toBe(JSON.stringify(before.links))
    expect(f.store.devices.map(device => device.on_canvas)).toEqual(before.devices.map((device: ProjectDevice) => device.on_canvas))
  })

  const graphEdits: { name: string; edit: (fixture: Fixture) => void }[] = [
    { name: 'resized device', edit: f => deviceNode(f.graph, 'a1').resize(200, 150) },
    { name: 'remapped device identity', edit: f => deviceNode(f.graph, 'a1').setData({ deviceId: 'b1' }) },
    { name: 'changed frame membership', edit: f => frameFor(f.graph, 'a1').setData({ memberDeviceIds: ['a2'] }) },
    { name: 'added device', edit: f => { f.graph.addNode({ id: 'temporary-device', x: 2000, y: 2100, width: 68, height: 50, data: { deviceId: 'temporary-device' } }) } },
    { name: 'removed device', edit: f => { f.graph.removeNode(deviceNode(f.graph, 'b2')) } },
    { name: 'added physical edge', edit: f => { f.graph.addEdge({ id: 'temporary-edge', source: 'a1', target: 'b2', data: { linkIds: ['temporary-link'] } }) } },
    { name: 'removed physical edge', edit: f => { f.graph.removeEdge(physicalEdge(f.graph, 'cross-1')) } },
    { name: 'changed physical edge endpoint', edit: f => { physicalEdge(f.graph, 'cross-1').setTarget({ cell: 'b2' }) } },
    { name: 'changed physical link mapping', edit: f => { physicalEdge(f.graph, 'cross-1').setData({ linkIds: ['replacement-link'] }) } },
    { name: 'renamed physical edge port', edit: f => { physicalEdge(f.graph, 'cross-1').setData({ srcPortName: 'new-port-name' }) } },
    { name: 'edited physical edge vertices', edit: f => { physicalEdge(f.graph, 'cross-1').setVertices([{ x: 1600, y: 1800 }]) } }
  ]
  it.each(graphEdits)('rejects a stale result after a $name without mutating store topology', async ({ edit }) => {
    const f = await setup()
    const before = physicalSnapshot(f)
    const { pending, worker } = await start(f)
    edit(f)
    const edited = positions(f.graph)
    await worker.complete()
    await pending
    await flushPromises()
    expect(positions(f.graph)).toEqual(edited)
    expect(f.state.prefs.edgeRouting.routerMode).not.toBe('elk_orth')
    expect(worker.terminate).toHaveBeenCalledOnce()
    expect(physicalSnapshot(f)).toEqual(before)
    expectNoPhysicalWrites()
  })

  it.each(['device-position', 'device-add', 'device-remove', 'link-add', 'link-remove', 'link-endpoint', 'link-port', 'link-port-name', 'link-usage', 'link-group'] as const)(
    'rejects store %s changes synchronously before Vue graph synchronization', async kind => {
      const f = await setup()
      const { pending, worker } = await start(f)
      const computed = await new ELK().layout(worker.request!.graph)
      if (kind === 'device-position') f.store.devices.find(device => device.id === 'a1')!.canvas_x = 3600
      if (kind === 'device-add') f.store.devices.push(makeDevice('new-store-device', 2500, 2600, 'C'))
      if (kind === 'device-remove') f.store.devices = f.store.devices.filter(device => device.id !== 'b2')
      if (kind === 'link-add') f.store.links.push(makeLink('new-store-link', 'a1', 'b2'))
      if (kind === 'link-remove') f.store.links = f.store.links.filter(link => link.id !== 'cross-1')
      if (kind === 'link-endpoint') f.store.links.find(link => link.id === 'cross-1')!.dst_device_id = 'b2'
      if (kind === 'link-port') f.store.links.find(link => link.id === 'cross-1')!.dst_interface_id = 'new-physical-port'
      if (kind === 'link-port-name') f.store.links.find(link => link.id === 'cross-1')!.src_port_name = 'new-port-name'
      if (kind === 'link-usage') f.store.links.find(link => link.id === 'cross-1')!.link_usage = 'peer-link'
      if (kind === 'link-group') f.store.links.find(link => link.id === 'cross-1')!.link_group = 'new-bundle'
      // A real completed engine result is delivered before nextTick/flushPromises.
      const request = worker.request!
      worker.onmessage?.({ data: { type: 'result', requestId: request.requestId, contextKey: request.contextKey, graph: computed } })
      await pending
      await flushPromises()
      expect(f.state.prefs.edgeRouting.routerMode).not.toBe('elk_orth')
      expect(worker.terminate).toHaveBeenCalledOnce()
      expectNoPhysicalWrites()
    }
  )

  it('checks graph geometry again between worker resolution and applying positions', async () => {
    const f = await setup()
    const { pending, worker } = await start(f)
    const computed = await new ELK().layout(worker.request!.graph)
    const request = worker.request!
    worker.onmessage?.({ data: { type: 'result', requestId: request.requestId, contextKey: request.contextKey, graph: computed } })
    deviceNode(f.graph, 'a1').position(4200, 4300)
    const edited = positions(f.graph)
    await pending
    await flushPromises()
    expect(positions(f.graph)).toEqual(edited)
    expect(f.state.prefs.edgeRouting.routerMode).not.toBe('elk_orth')
    expect(worker.terminate).toHaveBeenCalledOnce()
    expectNoStalePositionWrites(f)
  })

  it('rejects changed store label clearance before the graph is rebuilt', async () => {
    const f = await setup(undefined, undefined, { nodeStyle: 'compact',
      labelFields: { hostname: true, location: false, ports: false, status: false, tags: true } })
    const { pending, worker } = await start(f)
    const computed = await new ELK().layout(worker.request!.graph)
    const device = f.store.devices.find(device => device.id === 'a1')!
    const height = deviceNode(f.graph, 'a1').getSize().height
    const before = computeNodeTotalBounds(device, f.state.prefs, height).bottomExtra
    device.tags = ['new-label-row']
    expect(computeNodeTotalBounds(device, f.state.prefs, height).bottomExtra).toBeGreaterThan(before)
    const request = worker.request!
    worker.onmessage?.({ data: { type: 'result', requestId: request.requestId, contextKey: request.contextKey, graph: computed } })
    await pending
    await flushPromises()
    expect(f.state.prefs.edgeRouting.routerMode).not.toBe('elk_orth')
    expect(worker.terminate).toHaveBeenCalledOnce()
    expectNoPhysicalWrites()
  })

  it('allows viewport pan/zoom and ignores unrelated ghost and history-marker geometry', async () => {
    const f = await setup()
    const { pending, worker } = await start(f)
    f.graph.translate(42, -24)
    f.graph.zoomTo(1.25)
    const ghost = f.graph.addNode({ id: 'unrelated-ghost', x: 0, y: 0, width: 1, height: 1, data: { isTransferGhost: true, deviceId: 'ghost' } })
    const historyMarker = f.graph.addNode({ id: 'unrelated-history', x: 0, y: 0, width: 1, height: 1, visible: false, data: { viewHistoryToken: 1 } })
    ghost.position(900, 900)
    historyMarker.position(800, 800)
    await worker.complete()
    await pending
    await flushPromises()
    expect(f.state.prefs.edgeRouting.routerMode).toBe('direct')
    expect(worker.terminate).toHaveBeenCalledOnce()
  })

  it('still cancels a real pending worker when the view filter changes', async () => {
    const f = await setup()
    const { pending, worker } = await start(f)
    f.state.prefs.filter.pinnedHiddenIds = ['a1']
    await flushPromises()
    await pending
    expect(worker.terminate).toHaveBeenCalledOnce()
    expect(f.state.prefs.edgeRouting.routerMode).not.toBe('elk_orth')
  })
})

describe('ELK body attachment and native history (F06)', () => {
  it.each([true, false])('keeps real compact sections and X6 port anchors on body sides (external labels: %s)', async labels => {
    const f = await setup(undefined, undefined, { nodeStyle: 'compact', edgeRouting: { routerMode: 'elk_orth' }, ...(!labels ? {
      labelFields: { hostname: false, location: false, ports: false, status: false }
    } : {}) })
    const physicalBefore = physicalSnapshot(f)
    const body = deviceNode(f.graph, 'a1').getSize()
    expect(body).toEqual({ width: 68, height: 50 })
    if (labels) expect(computeNodeTotalBounds(f.store.devices[0]!, f.state.prefs, body.height).bottomExtra).toBe(40)
    const { pending, worker } = await start(f)
    await worker.complete()
    await pending
    await flushPromises()
    f.state.refreshSmartRoutes()
    const paths = f.state.elkRoutePaths as Map<string, { x: number; y: number }[]>
    let checked = 0
    for (const edge of f.graph.getEdges().filter(edge => edge.isVisible())) {
      const path = paths.get(edge.id)!
      expect(path).toBeTruthy()
      for (let index = 1; index < path.length; index++) {
        const a = path[index - 1]!, b = path[index]!
        expect(a.x === b.x || a.y === b.y).toBe(true)
      }
      const rendered = captureX6RoutePath(f.graph.findViewByCell(edge) as EdgeView)
      expect(isOrthogonalRoute(rendered), edge.id + ': ' + JSON.stringify(rendered)).toBe(true)
      for (const side of ['source', 'target'] as const) {
        const endpoint = side === 'source' ? edge.getSource() : edge.getTarget()
        expect('cell' in endpoint && endpoint.port).toBeTruthy()
        if (!('cell' in endpoint) || !endpoint.port) continue
        const node = deviceNode(f.graph, String(endpoint.cell))
        const size = node.getSize(), position = node.getPosition()
        const args = node.getPort(endpoint.port)!.args as { x: number; y: number }
        expect(args.x).toBe(side === 'source' ? size.width : 0)
        expect(args.y).toBeGreaterThanOrEqual(0)
        expect(args.y).toBeLessThanOrEqual(size.height)
        const point = side === 'source' ? path[0]! : path[path.length - 1]!
        expect(point.x).toBeCloseTo(position.x + args.x, 6)
        expect(point.y).toBeCloseTo(position.y + args.y, 6)
        checked++
      }
    }
    expect(checked).toBe(8)
    expectNativePortAnchors(f.graph)
    expect(JSON.stringify(f.store.links)).toBe(JSON.stringify(physicalBefore.links))
    expect(f.store.devices.map(device => device.on_canvas)).toEqual(physicalBefore.devices.map((device: ProjectDevice) => device.on_canvas))
    expect(f.graph.getCellById('off')).toBeNull()
  })

  it('applies normal ELK layout without changing routing in one real X6 undo/redo transaction', async () => {
    const f = await setup()
    const before = positions(f.graph)
    const beforeRouting = f.state.prefs.edgeRouting.routerMode
    const beforePhysical = physicalSnapshot(f)
    const { pending, worker } = await start(f)
    await worker.complete()
    await pending
    await flushPromises()
    const after = positions(f.graph)
    expect(after).not.toEqual(before)
    expect(beforeRouting).toBe('direct')
    expect(f.state.prefs.edgeRouting.routerMode).toBe(beforeRouting)
    expect(f.graph.canUndo()).toBe(true)
    pressKey('z', { ctrlKey: true })
    await flushPromises()
    await f.state.flushPendingSaves()
    expect(positions(f.graph)).toEqual(before)
    expect(f.state.prefs.edgeRouting.routerMode).toBe(beforeRouting)
    expect(f.graph.canUndo()).toBe(false)
    pressKey('y', { ctrlKey: true })
    await flushPromises()
    await f.state.flushPendingSaves()
    expect(positions(f.graph)).toEqual(after)
    expect(f.state.prefs.edgeRouting.routerMode).toBe(beforeRouting)
    expect(f.graph.canUndo()).toBe(true)
    expect(JSON.stringify(f.store.links)).toBe(JSON.stringify(beforePhysical.links))
    expect(f.store.devices.find(device => device.id === 'off')).toEqual(beforePhysical.devices.find((device: ProjectDevice) => device.id === 'off'))
  })
})
