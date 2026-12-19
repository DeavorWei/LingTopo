import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, nextTick } from 'vue'
import { NDialogProvider, NMessageProvider, NNotificationProvider } from 'naive-ui'
import type { Edge, EdgeView, Graph, Node } from '@antv/x6'
import { installSvgGeometrySupport } from './helpers/svg_geometry'
import TopologyCanvas from '@/components/TopologyCanvas.vue'
import { api } from '@/api/client'
import { setAuthSession } from '@/api/auth_session'
import { useWorkspaceStore } from '@/stores/workspace'
import type { ProjectDevice, ProjectLink } from '@/types/models'
import { CANVAS_PREFS_STORAGE_KEY, computeNodeTotalBounds } from '@/utils/canvas_theme'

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
  const Wrapper = defineComponent({
    setup: () => () => h(NMessageProvider, null, {
      default: () => h(NDialogProvider, null, {
        default: () => h(NNotificationProvider, null, {
          default: () => h(TopologyCanvas, { active: true })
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
  return { store, wrapper, canvas, state, graph }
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
      expect(anchor.x).toBeCloseTo(position.x + Number(port!.args!.x), 6)
      expect(anchor.y).toBeCloseTo(position.y + Number(port!.args!.y), 6)
      checked++
    }
  }
  expect(checked).toBeGreaterThan(0)
}

function visualNodes(graph: Graph) { return graph.getNodes().filter((node) => node.isVisible() && node.getData()?.isVisualNode) }
function visualEdges(graph: Graph) { return graph.getEdges().filter((edge) => edge.isVisible() && edge.getData()?.isVisualEdge) }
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

async function collapse(fixture: Fixture, deviceId: string) {
  const node = frameFor(fixture.graph, deviceId)
  const key = node.getData().frameKey as string
  fixture.graph.trigger('node:toggle-collapse' as any, { node, e: new MouseEvent('click') })
  await flushPromises()
  return key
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

describe('TopologyCanvas advanced integration with real X6', () => {
  it('collapses a room into a summary with lossless physical links and expands to the exact original coordinates', async () => {
    const fixture = await setup(undefined, undefined, { edgeRouting: { routerMode: 'manhattan' } })
    const { graph, store, state } = fixture
    const before = physicalSnapshot(fixture)
    const positions = ['a1', 'a2', 'b1', 'b2'].map((id) => ({ id, ...deviceNode(graph, id).getPosition() }))
    expectNativePortAnchors(graph)
    const key = await collapse(fixture, 'a1')
    expect(state.prefs.collapsedFrameKeys).toEqual([key])
    expect(deviceNode(graph, 'a1').isVisible()).toBe(false)
    expect(deviceNode(graph, 'a2').isVisible()).toBe(false)
    expect(deviceNode(graph, 'b1').isVisible()).toBe(true)
    const summary = visualNodes(graph).find((node) => node.getData()?.isCollapsedFrame)!
    expect(summary).toBeTruthy()
    expect(summary.getSize()).toEqual({ width: 220, height: 84 })
    expect(summary.getData().memberDeviceIds.sort()).toEqual(['a1', 'a2'])
    expect(summary.attr('label/text')).toContain('2 台设备')
    expectNativePortAnchors(graph)
    expect(physicalEdge(graph, 'internal').isVisible()).toBe(false)
    expect(visualEdges(graph).map((edge) => [...edge.getData().linkIds].sort()).sort()).toEqual([
      ['cross-1', 'cross-2'], ['cross-3']
    ])
    expect(physicalSnapshot(fixture)).toEqual(before)
    expect(store.devices.map((device) => device.on_canvas)).toEqual([true, true, true, true, false])
    graph.trigger('node:dblclick', { node: summary } as any)
    await flushPromises()
    await state.flushPendingSaves()
    expect(state.prefs.collapsedFrameKeys).toEqual([])
    expect(visualNodes(graph)).toEqual([])
    expect(visualEdges(graph)).toEqual([])
    expect(['a1', 'a2', 'b1', 'b2'].map((id) => ({ id, ...deviceNode(graph, id).getPosition() }))).toEqual(positions)
    expect(graph.getEdges().every((edge) => edge.isVisible())).toBe(true)
    expect(physicalSnapshot(fixture)).toEqual(before)
    expectNoPhysicalWrites()
  })

  it('bundles only the threshold-crossing room links, exposes their original detail rows, and restores physical edges when disabled', async () => {
    const fixture = await setup(undefined, undefined, { edgeRouting: { crossRoomTrunkBundling: true, trunkMinLinkCount: 3 } })
    const { graph, state } = fixture
    const before = physicalSnapshot(fixture)
    const trunks = visualEdges(graph).filter((edge) => edge.getData()?.title?.includes('跨机房光缆'))
    expect(trunks).toHaveLength(1)
    expect([...trunks[0]!.getData().linkIds].sort()).toEqual(['cross-1', 'cross-2', 'cross-3'])
    expect(trunks[0]!.attr('line/strokeWidth')).toBe(3.6)
    expect(visualNodes(graph).filter((node) => !node.getData()?.isCollapsedFrame)).toHaveLength(2)
    for (const id of ['cross-1', 'cross-2', 'cross-3']) expect(physicalEdge(graph, id).isVisible()).toBe(false)
    expect(physicalEdge(graph, 'internal').isVisible()).toBe(true)
    graph.trigger('edge:click', { edge: trunks[0]!, e: new MouseEvent('click') } as any)
    await nextTick()
    expect(state.bundleDialogVisible).toBe(true)
    expect(state.activeBundleLinks.map((link: ProjectLink) => link.id).sort()).toEqual(['cross-1', 'cross-2', 'cross-3'])
    state.bundleDialogVisible = false
    state.prefs.edgeRouting.trunkMinLinkCount = 4
    await flushPromises()
    expect(visualEdges(graph)).toEqual([])
    expect(graph.getEdges().every((edge) => edge.isVisible())).toBe(true)
    state.prefs.edgeRouting.trunkMinLinkCount = 3
    await flushPromises()
    expect(visualEdges(graph)).toHaveLength(5)
    state.prefs.edgeRouting.crossRoomTrunkBundling = false
    await flushPromises()
    await state.flushPendingSaves()
    expect(visualNodes(graph)).toEqual([])
    expect(visualEdges(graph)).toEqual([])
    expect(graph.getEdges().every((edge) => edge.isVisible())).toBe(true)
    expect(physicalSnapshot(fixture)).toEqual(before)
    expectNoPhysicalWrites()
  })

  it('records a collapsed-frame preference marker as exactly one real undo/redo step without position saves', async () => {
    const fixture = await setup()
    const { graph, state } = fixture
    const before = physicalSnapshot(fixture)
    expect(graph.canUndo()).toBe(false)
    const key = await collapse(fixture, 'a1')
    expect(graph.canUndo()).toBe(true)
    expect(graph.canRedo()).toBe(false)
    expect(graph.getCellById('__canvas_view_history__')?.isVisible()).toBe(false)
    pressKey('z', { ctrlKey: true })
    await flushPromises()
    await state.flushPendingSaves()
    expect(state.prefs.collapsedFrameKeys).toEqual([])
    expect(deviceNode(graph, 'a1').isVisible()).toBe(true)
    expect(visualNodes(graph)).toEqual([])
    expect(graph.canUndo()).toBe(false)
    expect(graph.canRedo()).toBe(true)
    pressKey('y', { ctrlKey: true })
    await flushPromises()
    await state.flushPendingSaves()
    expect(state.prefs.collapsedFrameKeys).toEqual([key])
    expect(deviceNode(graph, 'a1').isVisible()).toBe(false)
    expect(graph.canUndo()).toBe(true)
    expect(graph.canRedo()).toBe(false)
    expect(physicalSnapshot(fixture)).toEqual(before)
    expectNoPhysicalWrites()
  })

  it('persists routing/connector/collapse preferences per project and restores them on a fresh mount', async () => {
    const fixture = await setup()
    const { graph, state, wrapper } = fixture
    const before = physicalSnapshot(fixture)
    state.prefs.edgeRouting.routerMode = 'direct'
    state.prefs.edgeRouting.connectorMode = 'jumpover'
    state.prefs.edgeRouting.avoidThirdPartyRooms = false
    state.prefs.edgeRouting.trunkMinLinkCount = 2
    const key = await collapse(fixture, 'a1')
    await state.flushPendingSaves()
    expect(api.saveCanvasPrefs).toHaveBeenLastCalledWith('advanced-A', expect.objectContaining({
      collapsedFrameKeys: [key], edgeRouting: {
        routerMode: 'direct', connectorMode: 'jumpover', avoidThirdPartyRooms: false,
        corridorTrackSeparation: true, crossRoomTrunkBundling: false, trunkMinLinkCount: 2
      }
    }))
    const saved = JSON.parse(localStorage.getItem(CANVAS_PREFS_STORAGE_KEY + ':advanced-A')!)
    expect(saved.collapsedFrameKeys).toEqual([key])
    expect(saved.edgeRouting).toEqual(state.prefs.edgeRouting)
    expect(localStorage.getItem(CANVAS_PREFS_STORAGE_KEY + ':advanced-B')).toBeNull()
    expect(physicalSnapshot(fixture)).toEqual(before)
    expectNoPhysicalWrites()
    expect(graph.canUndo()).toBe(true)
    wrapper.unmount()
    mounted.splice(mounted.indexOf(wrapper), 1)
    await flushPromises()
    const restored = await setup(undefined, undefined, saved)
    expect(restored.state.prefs.edgeRouting).toEqual(saved.edgeRouting)
    expect(restored.state.prefs.collapsedFrameKeys).toEqual([key])
    expect(deviceNode(restored.graph, 'a1').isVisible()).toBe(false)
    expect(visualNodes(restored.graph).filter((node) => node.getData()?.isCollapsedFrame)).toHaveLength(1)
    expect(restored.graph.canUndo()).toBe(false)
    const visibleEdges = restored.graph.getEdges().filter((edge) => edge.isVisible())
    expect(visibleEdges.length).toBeGreaterThan(0)
    for (const edge of visibleEdges) {
      expect(edge.getRouter()).toMatchObject({ name: 'normal' })
      expect(edge.getConnector()).toMatchObject({ name: 'jumpover' })
    }
    expectNoPhysicalWrites()
  })

  it('keeps smart port metadata unchanged through repeated hide and manual hover operations', async () => {
    const { graph, state } = await setup(undefined, undefined, { edgeRouting: { routerMode: 'manhattan' } })
    const node = deviceNode(graph, 'b1')
    const smartPorts = () => JSON.parse(JSON.stringify(node.getPorts().filter((port) => port.id?.startsWith('auto_route_'))))
    const before = smartPorts()
    expect(before.length).toBeGreaterThan(0)
    const changed = vi.fn()
    node.on('change:ports', changed)
    state.setAllPortMagnetsOpacity(0)
    state.setAllPortMagnetsOpacity(0)
    expect(changed).not.toHaveBeenCalled()
    expect(smartPorts()).toEqual(before)
    graph.trigger('node:mouseenter', { node } as any)
    const manual = node.getPorts().filter((port) => !port.id?.startsWith('auto_route_'))
    expect(manual).toHaveLength(4)
    expect(manual.every((port) => node.getPortProp(port.id!, 'attrs/circle/opacity') === 1)).toBe(true)
    expect(changed).toHaveBeenCalledTimes(1)
    expect(smartPorts()).toEqual(before)
    graph.trigger('node:mouseenter', { node } as any)
    expect(changed).toHaveBeenCalledTimes(1)
    state.setAllPortMagnetsOpacity(0)
    expect(changed).toHaveBeenCalledTimes(2)
    state.setAllPortMagnetsOpacity(0)
    expect(changed).toHaveBeenCalledTimes(2)
    expect(smartPorts()).toEqual(before)
    expect(graph.canUndo()).toBe(false)
    expectNativePortAnchors(graph)
    expectNoPhysicalWrites()
  })

  it('extends visible device label bounds by exactly 16px in all directions for SVG and PNG exports', async () => {
    const fixture = await setup([makeDevice('only', 500, 600)], [], { showRoomFrames: false, showDomainFrames: false })
    const { graph, state, canvas } = fixture
    const node = deviceNode(graph, 'only')
    const bounds = computeNodeTotalBounds(fixture.store.devices[0]!, state.prefs, node.getSize().height)
    const expected = { x: 500 - bounds.sidePad - 16, y: 600 - 16,
      width: node.getSize().width + bounds.sidePad * 2 + 32,
      height: node.getSize().height + bounds.bottomExtra + 32 }
    const svg = vi.spyOn(graph, 'toSVG').mockImplementation((callback) => callback('<svg/>'))
    const png = vi.spyOn(graph, 'toPNG').mockImplementation((callback) => callback('data:image/png;base64,test'))
    expect(await (canvas.vm as any).exportSVGString()).toBe('<svg/>')
    expect(await (canvas.vm as any).exportPNGDataURL(2)).toBe('data:image/png;base64,test')
    expect(svg.mock.calls.at(-1)![1]?.viewBox).toEqual(expected)
    expect(png.mock.calls.at(-1)![1]?.viewBox).toEqual(expected)
    expectNoPhysicalWrites()
  })

  it('exports the visible collapsed projection without hidden physical extents or the history/preview cells', async () => {
    const fixture = await setup([makeDevice('a1', 500, 600, 'A'), makeDevice('a2', 9000, 9000, 'A')], [])
    const { graph, state, canvas } = fixture
    await collapse(fixture, 'a1')
    const summary = visualNodes(graph).find((node) => node.getData()?.isCollapsedFrame)!
    expect(summary).toBeTruthy()
    // Preview and marker are view-only cells. Their remote positions must not
    // expand export bounds, even while a transfer preview exists in the graph.
    graph.addNode({ id: 'transfer_ghost_remote', x: -20000, y: -30000, width: 800, height: 800,
      data: { isTransferGhost: true } })
    const marker = graph.getCellById('__canvas_view_history__')
    expect(marker?.isNode()).toBe(true)
    ;(marker as Node).position(-40000, -50000, { silent: true })
    const box = summary.getBBox()
    const expected = { x: box.x - 16, y: box.y - 16, width: box.width + 32, height: box.height + 32 }
    const svg = vi.spyOn(graph, 'toSVG').mockImplementation((callback) => callback('<svg/>'))
    const png = vi.spyOn(graph, 'toPNG').mockImplementation((callback) => callback('data:image/png;base64,test'))
    await (canvas.vm as any).exportSVGString()
    await (canvas.vm as any).exportPNGDataURL(2)
    // Viewport matrix conversions can introduce subnanopixel roundoff.
    for (const viewBox of [svg.mock.calls.at(-1)![1]?.viewBox, png.mock.calls.at(-1)![1]?.viewBox]) {
      expect(viewBox).toBeDefined()
      for (const key of ['x', 'y', 'width', 'height'] as const) expect(viewBox?.[key]).toBeCloseTo(expected[key], 8)
    }
    expect(deviceNode(graph, 'a2').isVisible()).toBe(false)
    expect(summary.isVisible()).toBe(true)
    expectNoPhysicalWrites()
  })

  it.each(['collapse', 'trunk'] as const)('serializes the %s projection through the real SVG exporter with hidden magnets and normalized pan/zoom', async (mode) => {
    const fixture = await setup(undefined, undefined, { edgeRouting: {
      routerMode: 'direct', connectorMode: 'normal', crossRoomTrunkBundling: mode === 'trunk'
    } })
    const { graph, canvas } = fixture
    const before = physicalSnapshot(fixture)
    if (mode === 'collapse') await collapse(fixture, 'a1')
    const visibleVisual = [...visualNodes(graph), ...visualEdges(graph)]
    expect(visibleVisual.length).toBeGreaterThan(0)
    const hovered = deviceNode(graph, 'b1')
    graph.trigger('node:mouseenter', { node: hovered } as any)
    expect(hovered.getPorts().length).toBeGreaterThan(0)
    expect(hovered.getPorts().every((port) => hovered.getPortProp(port.id!, 'attrs/circle/opacity') === 1)).toBe(true)
    const liveTransform = 'matrix(1.2,0,0,1.2,116.2,39)'
    graph.view.viewport.setAttribute('transform', liveTransform)
    const serializer = vi.spyOn(graph, 'toSVG') // Transparent spy; invoke the native exporter.
    const svg = await (canvas.vm as any).exportSVGString()
    const rendered = new DOMParser().parseFromString(svg, 'image/svg+xml')
    expect(rendered.querySelector('parsererror')).toBeNull()
    expect(rendered.querySelector('.x6-graph-svg-viewport')?.getAttribute('transform')).toBeNull()
    expect(graph.view.viewport.getAttribute('transform')).toBe(liveTransform)
    const expectedBox = serializer.mock.calls.at(-1)![1]!.viewBox!
    expect(rendered.documentElement.getAttribute('viewBox')).toBe(
      [expectedBox.x, expectedBox.y, expectedBox.width, expectedBox.height].join(' '))
    const cellElement = (id: string) => [...rendered.querySelectorAll('[data-cell-id]')]
      .find((element) => element.getAttribute('data-cell-id') === id)
    const isVisible = (element: Element | undefined) => {
      for (let current: Element | null | undefined = element; current; current = current.parentElement) {
        if (current.getAttribute('display') === 'none' || (current as HTMLElement).style?.display === 'none') return false
      }
      return !!element
    }
    for (const cell of visibleVisual) expect(isVisible(cellElement(cell.id)), cell.id).toBe(true)
    if (mode === 'collapse') {
      expect(isVisible(cellElement('a1'))).toBe(false)
      expect(isVisible(cellElement('a2'))).toBe(false)
      expect(isVisible(cellElement(physicalEdge(graph, 'internal').id))).toBe(false)
    } else {
      for (const id of ['cross-1', 'cross-2', 'cross-3']) {
        expect(isVisible(cellElement(physicalEdge(graph, id).id))).toBe(false)
      }
    }
    const magnets = [...rendered.querySelectorAll('[magnet="true"]')]
    expect(magnets.length).toBeGreaterThan(0)
    expect(magnets.every((magnet) => magnet.getAttribute('opacity') === '0')).toBe(true)
    expect(physicalSnapshot(fixture)).toEqual(before)
    expectNoPhysicalWrites()
  })
})

describe('TopologyCanvas link color export integration', () => {
  it('injects the bound link legend into exported SVG and expands only the export viewBox', async () => {
    const links = roomLinks()
    links[0].tags = ['核心']
    const fixture = await setup(undefined, links)
    const { graph, canvas, state, store, wrapper } = fixture
    store.projectSettings = {
      ...store.projectSettings,
      link_color_rules: {
        schema_version: 1, legend: { only_matched: true },
        rules: [{ id: 'core', name: '核心', enabled: true, color: '#16a34a', legend_label: '核心', conditions: [{ type: 'link_tag', mode: 'any', tags: ['核心'] }] }]
      } as any
    }
    await flushPromises()
    state.flushPendingGraphBuild?.()
    await flushPromises()
    expect(physicalEdge(graph, 'internal').attr('line/stroke')).toBe('#16a34a')
    expect(wrapper.find('[data-testid="link-legend"]').text()).toContain('核心')
    const base = state.canvasContentViewBox()
    const liveTransform = graph.view.viewport.getAttribute('transform')
    const svg = await (canvas.vm as any).exportSVGString()
    expect(svg).toContain('data-lt-link-legend="1"')
    expect(svg).toContain('核心')
    const doc = new DOMParser().parseFromString(svg, 'image/svg+xml')
    expect(doc.querySelector('parsererror')).toBeNull()
    expect(doc.querySelectorAll('[data-lt-link-legend="1"]').length).toBe(1)
    const legend = doc.querySelector('[data-lt-link-legend="1"]')!
    expect(legend.textContent).toContain('核心')
    expect(legend.textContent).toContain('链路图例')
    const vb = (doc.documentElement.getAttribute('viewBox') || '').split(/\s+/).map(Number)
    expect(vb).toHaveLength(4)
    expect(vb[2]).toBeGreaterThan(base.width + 30)
    expect(vb[3]).toBeCloseTo(base.height, 5)
    // The live viewport is untouched by export-time legend injection.
    expect(graph.view.viewport.getAttribute('transform')).toBe(liveTransform)
  })
})

describe('TopologyCanvas link tag canvas filter', () => {
  function taggedRoomLinks() {
    const links = roomLinks()
    links[0].tags = ['核心']          // internal
    links[1].tags = ['核心', '骨干']   // cross-1
    links[2].tags = ['备份']          // cross-2
    links[3].tags = []                // cross-3
    return links
  }

  it('hides only links that miss the link-tag filter and restores them when rules are bypassed', async () => {
    const fixture = await setup(undefined, taggedRoomLinks(), { filter: { enabled: true, linkTags: ['核心'] } })
    const { graph, state } = fixture
    const visibleLinkIds = () => graph.getEdges().filter((edge) => edge.isVisible())
      .flatMap((edge) => [...(edge.getData().linkIds || [])]).sort()
    expect(visibleLinkIds()).toEqual(['cross-1', 'internal'])
    for (const id of ['a1', 'a2', 'b1', 'b2']) expect(deviceNode(graph, id).isVisible()).toBe(true)
    expect(state.visibleCanvasLinkCount).toBe(2)
    expect(state.totalCanvasLinkCount).toBe(4)

    state.prefs.filter.linkTagMode = 'all'
    state.prefs.filter.linkTags = ['核心', '骨干']
    await flushPromises()
    state.flushPendingGraphBuild?.()
    await flushPromises()
    expect(visibleLinkIds()).toEqual(['cross-1'])

    state.prefs.filter.linkTagMode = 'exclude'
    state.prefs.filter.linkTags = ['核心']
    await flushPromises()
    state.flushPendingGraphBuild?.()
    await flushPromises()
    expect(visibleLinkIds()).toEqual(['cross-2', 'cross-3'])

    // The master filter switch bypasses link-tag rules without dropping the stored selection.
    state.prefs.filter.enabled = false
    await flushPromises()
    state.flushPendingGraphBuild?.()
    await flushPromises()
    expect(visibleLinkIds()).toEqual(['cross-1', 'cross-2', 'cross-3', 'internal'])
    expect(state.prefs.filter.linkTags).toEqual(['核心'])

    state.prefs.filter.enabled = true
    state.prefs.filter.linkTags = []
    await flushPromises()
    state.flushPendingGraphBuild?.()
    await flushPromises()
    expect(visibleLinkIds()).toEqual(['cross-1', 'cross-2', 'cross-3', 'internal'])
    expectNoPhysicalWrites()
  })

  it('limits the link color legend to the links that pass the link-tag filter', async () => {
    const fixture = await setup(undefined, taggedRoomLinks(), { filter: { enabled: true, linkTags: ['核心'] } })
    const { store, state, wrapper } = fixture
    store.projectSettings = {
      ...store.projectSettings,
      link_color_rules: {
        schema_version: 1, legend: { only_matched: true },
        rules: [
          { id: 'core', name: '核心', enabled: true, color: '#16a34a', legend_label: '核心链路', conditions: [{ type: 'link_tag', mode: 'any', tags: ['核心'] }] },
          { id: 'backup', name: '备份', enabled: true, color: '#f59e0b', legend_label: '备份链路', conditions: [{ type: 'link_tag', mode: 'any', tags: ['备份'] }] }
        ]
      } as any
    }
    await flushPromises()
    state.flushPendingGraphBuild?.()
    await flushPromises()
    expect(wrapper.find('[data-testid="link-legend"]').text()).toContain('核心链路')
    expect(wrapper.find('[data-testid="link-legend"]').text()).not.toContain('备份链路')
    state.prefs.filter.linkTags = []
    await flushPromises()
    state.flushPendingGraphBuild?.()
    await flushPromises()
    expect(wrapper.find('[data-testid="link-legend"]').text()).toContain('备份链路')
  })
  it('shows the link-tag filter in the filter panel instead of the removed usage highlight', async () => {
    const fixture = await setup(undefined, taggedRoomLinks())
    const { wrapper, state } = fixture
    const filterButton = wrapper.findAll('.canvas-hud-top button').find((button) => button.text().includes('筛选'))
    expect(filterButton).toBeTruthy()
    await filterButton!.trigger('click')
    await flushPromises()
    const panelText = document.body.textContent || ''
    expect(panelText).toContain('链路标签筛选')
    expect(panelText).toContain('只筛连线，不隐藏设备')
    expect(panelText).toContain('当前显示 4 / 4 条链路')
    expect(panelText).not.toContain('仅高亮链路')
    expect((state as any).usageFilter).toBeUndefined()
    expect(state.canvasLinkTagFilterOptions[0]).toMatchObject({ value: '__untagged__', count: 1 })
    const optionValues = state.canvasLinkTagFilterOptions.map((option: any) => option.value)
    expect(optionValues).toHaveLength(4)
    expect(optionValues).toEqual(expect.arrayContaining(['__untagged__', '备份', '核心', '骨干']))
  })
  it('keeps aggregate bundles and collapsed projections limited to the filtered link subset', async () => {
    const links = [makeLink('x1', 'a1', 'b1'), makeLink('x2', 'a1', 'b1'), makeLink('x3', 'a2', 'b1')]
    links[0].tags = ['核心']
    links[1].tags = ['备份']
    links[2].tags = ['核心']
    const fixture = await setup(undefined, links, { aggregateLinksMode: true, filter: { enabled: true, linkTags: ['核心'] } })
    const { graph, state } = fixture
    expect(graph.getEdges().filter((edge) => edge.isVisible()).map((edge) => [...edge.getData().linkIds].sort()).sort())
      .toEqual([['x1'], ['x3']])

    await collapse(fixture, 'a1')
    expect(visualEdges(graph).map((edge) => [...edge.getData().linkIds].sort()))
      .toEqual([['x1', 'x3']])

    state.prefs.filter.linkTags = []
    await flushPromises()
    state.flushPendingGraphBuild?.()
    await flushPromises()
    expect(visualEdges(graph).map((edge) => [...edge.getData().linkIds].sort()))
      .toEqual([['x1', 'x2', 'x3']])
  })
})
