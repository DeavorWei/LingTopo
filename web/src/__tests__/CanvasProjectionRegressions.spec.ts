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
import { DEFAULT_EDGE_ROUTING_PREFS } from '@/utils/canvas_theme'
import { captureX6RoutePath, isOrthogonalRoute } from '@/utils/canvas_edge_router'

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
  CLIENT_ID: 'projection-regression-client',
  api: {
    getSystemInfo: vi.fn(), getProject: vi.fn(), listProjects: vi.fn(),
    getProjectSnapshot: vi.fn().mockResolvedValue({ devices: [], links: [], racks: [] }),
    patchPositions: vi.fn().mockResolvedValue({ updated: 1 }),
    saveCanvasViewport: vi.fn().mockResolvedValue({ saved: true }),
    saveCanvasPrefs: vi.fn().mockResolvedValue({ saved: true }),
    getCanvasState: vi.fn().mockResolvedValue({ viewport: null, annotations: [], layouts: [], active_layout_id: '' }),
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
  return [makeDevice('a1', 120, 180, 'A', { region: 'West' }), makeDevice('a2', 120, 400, 'A', { region: 'West' }),
    makeDevice('b1', 1880, 180, 'B', { region: 'East' }), makeDevice('b2', 1880, 400, 'B', { region: 'East' }),
    makeDevice('c1', 880, 180, 'C', { region: 'West' }),
    makeDevice('hidden', 120, 700, 'A', { region: 'West' }),
    makeDevice('off', 9000.25, 9000.5, 'A', { region: 'West', on_canvas: false })]
}

function roomLinks() {
  return [makeLink('internal', 'a1', 'a2'), makeLink('cross-1', 'a1', 'b1'),
    makeLink('cross-2', 'a2', 'b1'), makeLink('cross-3', 'a2', 'b2')]
}

const mounted: VueWrapper[] = []
const resizeObservers: { callback: ResizeObserverCallback; targets: Set<Element>; disconnect: ReturnType<typeof vi.fn> }[] = []
let restoreSvgGeometry: (() => void) | undefined

async function setup(devices = roomDevices(), links = roomLinks(), savedPrefs: Record<string, unknown> = {}, projectId = 'projection-A') {
  const store = useWorkspaceStore()
  store.currentProject = { id: projectId, name: projectId, db_filename: projectId + '.ltopo' } as any
  store.devices = devices
  store.links = links
  store.annotations = []
  store.savedCanvasPrefs = { nodeStyle: 'card', gridMode: 'none', showRoomFrames: true,
    showDomainFrames: false, frameGroupMode: 'region_room',
    edgeRouting: { ...DEFAULT_EDGE_ROUTING_PREFS, routerMode: 'direct', connectorMode: 'normal' },
    filter: { pinnedHiddenIds: ['hidden'] }, ...savedPrefs }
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

function frameFor(graph: Graph, deviceId: string, kind: 'room' | 'region' = 'room'): Node {
  const node = graph.getNodes().find((node) => node.getData()?.isDraggableFrame
    && node.getData()?.frameKind === kind && node.getData()?.memberDeviceIds?.includes(deviceId))
  expect(node, kind + ' frame for ' + deviceId).toBeTruthy()
  return node!
}

function physicalEdge(graph: Graph, linkId: string): Edge {
  const edge = graph.getEdges().find((edge) => !edge.getData()?.isVisualEdge && edge.getData()?.linkIds?.includes(linkId))
  expect(edge, 'physical edge for ' + linkId).toBeTruthy()
  return edge!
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

async function collapse(fixture: Fixture, deviceId: string, kind: 'room' | 'region' = 'room') {
  const node = frameFor(fixture.graph, deviceId, kind)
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
  resizeObservers.length = 0
  vi.stubGlobal('ResizeObserver', class {
    targets = new Set<Element>()
    disconnect = vi.fn(() => this.targets.clear())
    constructor(public callback: ResizeObserverCallback) { resizeObservers.push(this) }
    observe(target: Element) { this.targets.add(target) }
    unobserve(target: Element) { this.targets.delete(target) }
  })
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

async function history(fixture: Fixture, direction: 'undo' | 'redo') {
  pressKey(direction === 'undo' ? 'z' : 'y', { ctrlKey: true })
  await flushPromises()
  await fixture.state.flushPendingSaves()
  await flushPromises()
}

function expectPhysicalUnchanged(fixture: Fixture, before: ReturnType<typeof physicalSnapshot>) {
  expect(physicalSnapshot(fixture)).toEqual(before)
  expect(fixture.graph.getCellById('hidden')).toBeNull()
  expect(fixture.graph.getCellById('off')).toBeNull()
  expectNoPhysicalWrites()
}

function expectCollapsed(fixture: Fixture, key: string, members: string[]) {
  const summary = visualNodes(fixture.graph).find((node) => node.getData()?.isCollapsedFrame && node.getData()?.frameKey === key)
  expect(summary, 'visible collapsed summary ' + key).toBeTruthy()
  expect([...summary!.getData().memberDeviceIds].sort()).toEqual([...members].sort())
  for (const id of members) expect(deviceNode(fixture.graph, id).isVisible()).toBe(false)
}

async function replaceInactivePrefs(fixture: Fixture, patch: Record<string, unknown>) {
  fixture.active.value = false
  await flushPromises()
  fixture.store.savedCanvasPrefs = { ...fixture.store.savedCanvasPrefs, ...patch }
  await flushPromises()
}

async function reactivate(fixture: Fixture) {
  fixture.active.value = true
  await flushPromises()
  fixture.state.flushPendingGraphBuild()
  await flushPromises()
}

describe('TopologyCanvas viewport navigation regressions with real X6', () => {
  it('keeps a saved view clean when panning, zooming or fitting while still saving its viewport', async () => {
    const f = await setup()
    f.store.canvasLayouts = [{ id: 'saved', name: 'Saved', description: '', device_count: 7, created_at: '', updated_at: '' }]
    f.store.activeCanvasLayoutId = 'saved'
    f.state.setCanvasViewBaseline()
    const before = physicalSnapshot(f)
    expect(f.state.canvasViewDirty).toBe(false)

    f.graph.translate(340, -180)
    expect(f.state.canvasViewDirty).toBe(false)
    f.graph.zoom(0.7, { absolute: true })
    expect(f.state.canvasViewDirty).toBe(false)
    f.state.fitView()
    expect(f.state.canvasViewDirty).toBe(false)
    await f.state.flushPendingSaves()
    expect(api.saveCanvasViewport).toHaveBeenLastCalledWith('projection-A', f.state.getCurrentViewportSnapshot())
    expectPhysicalUnchanged(f, before)
    await f.state.switchToRealtimeView()
    expect(api.clearActiveCanvasLayout).toHaveBeenCalledWith('projection-A')

    f.store.activeCanvasLayoutId = 'saved'
    f.state.setCanvasViewBaseline()
    f.store.devices[0]!.canvas_x += 20
    expect(f.state.canvasViewDirty).toBe(true)
    f.state.setCanvasViewBaseline()
    f.state.prefs.filter.keyword = 'a1'
    expect(f.state.canvasViewDirty).toBe(true)
  })

  it('fits only filtered visible content, excluding hidden geometry, history and transfer previews', async () => {
    const f = await setup([makeDevice('focus', 8000, 4000), makeDevice('excluded', -20000, -10000)], [], { showRoomFrames: false })
    f.state.prefs.filter.enabled = true
    f.state.prefs.filter.keyword = 'focus'
    await flushPromises()
    expect(f.graph.getCellById('excluded')).toBeNull()
    expect(f.graph.getCellById('__canvas_view_history__')).toBeTruthy()
    f.graph.addNode({ id: 'hidden-geometry', x: -30000, y: -30000, width: 100, height: 100, visible: false })
    f.graph.addNode({ id: 'transfer-preview', x: -40000, y: -40000, width: 100, height: 100, data: { isTransferGhost: true } })
    const before = physicalSnapshot(f)
    f.state.fitView()
    expect(f.graph.zoom()).toBeCloseTo(1.2)
    const node = deviceNode(f.graph, 'focus')
    const position = node.getPosition(), size = node.getSize()
    const center = f.graph.localToGraph({ x: position.x + size.width / 2, y: position.y + size.height / 2 })
    expect(Math.abs(center.x - 480)).toBeLessThan(80)
    expect(Math.abs(center.y - 320)).toBeLessThan(80)
    expect(physicalSnapshot(f)).toEqual(before)
    expectNoPhysicalWrites()
  })

  it('preserves the viewport when filtering leaves no visible content', async () => {
    const f = await setup([makeDevice('focus', 8000, 4000)], [], { showRoomFrames: false })
    f.state.prefs.filter.enabled = true
    f.state.prefs.filter.keyword = 'no-match'
    await flushPromises()
    f.graph.zoom(0.7, { absolute: true })
    f.graph.translate(123, 456)
    f.state.fitView()
    expect(f.graph.zoom()).toBeCloseTo(0.7)
    expect(f.graph.translate()).toEqual({ tx: 123, ty: 456 })
    expectNoPhysicalWrites()
  })

  it('resizes from the available wrapper on enlargement, shrink and reactivation without moving content', async () => {
    const f = await setup()
    const wrapper = f.canvas.find('.canvas-wrapper').element as HTMLElement
    const stage = f.canvas.find('.x6-stage').element as HTMLElement
    let width = 1440, height = 900
    Object.defineProperties(wrapper, { clientWidth: { get: () => width }, clientHeight: { get: () => height } })
    // X6 writes fixed inline dimensions to its stage; the wrapper follows layout.
    Object.defineProperties(stage, {
      clientWidth: { get: () => parseFloat(stage.style.width) },
      clientHeight: { get: () => parseFloat(stage.style.height) }
    })
    const observer = resizeObservers.find((observer) => observer.targets.has(wrapper) || observer.targets.has(stage))!
    const notify = () => observer.callback([], observer as unknown as ResizeObserver)
    const before = physicalSnapshot(f)
    f.graph.zoom(0.75, { absolute: true })
    f.graph.translate(120, -80)
    const undoable = f.graph.canUndo()
    notify()
    expect(f.graph.options.width).toBe(1440)
    expect(f.graph.options.height).toBe(900)
    expect(observer.targets.has(wrapper)).toBe(true)
    width = 720; height = 480
    notify()
    expect(f.graph.options.width).toBe(720)
    expect(f.graph.options.height).toBe(480)
    width = 0; height = 0
    notify()
    expect(f.graph.options.width).toBe(720)
    expect(f.graph.options.height).toBe(480)

    f.active.value = false
    await flushPromises()
    width = 1600; height = 1000
    notify()
    expect(f.graph.options.width).toBe(720)
    await reactivate(f)
    expect(f.graph.options.width).toBe(1600)
    expect(f.graph.options.height).toBe(1000)
    expect(f.graph.zoom()).toBeCloseTo(0.75)
    expect(f.graph.translate()).toEqual({ tx: 120, ty: -80 })
    expect(f.graph.canUndo()).toBe(undoable)
    expectPhysicalUnchanged(f, before)
    f.wrapper.unmount()
    expect(observer.disconnect).toHaveBeenCalledOnce()
    mounted.splice(mounted.indexOf(f.wrapper), 1)
  })
})

describe('TopologyCanvas projection regressions with real X6 History', () => {
  it('reveals a search hit through both collapsed room and region in one undoable view change', async () => {
    const f = await setup()
    const before = physicalSnapshot(f)
    const filter = JSON.parse(JSON.stringify(f.state.prefs.filter))
    const room = await collapse(f, 'a1')
    const region = await collapse(f, 'a1', 'region')
    const unrelated = await collapse(f, 'b1')
    const collapsed = [...f.state.prefs.collapsedFrameKeys]
    expect(collapsed).toEqual([room, region, unrelated])
    expectCollapsed(f, region, ['a1', 'a2', 'c1'])
    expectCollapsed(f, unrelated, ['b1', 'b2'])
    const center = vi.spyOn(f.graph, 'centerCell')

    f.state.onSearchSelectDevice('a1')
    await flushPromises()
    expect(f.state.prefs.collapsedFrameKeys).toEqual([unrelated])
    expect(deviceNode(f.graph, 'a1').isVisible()).toBe(true)
    expect(deviceNode(f.graph, 'a2').isVisible()).toBe(true)
    expect(deviceNode(f.graph, 'c1').isVisible()).toBe(true)
    expect(f.store.selectedDeviceId).toBe('a1')
    expect(f.store.selectedDeviceIds).toEqual(['a1'])
    expect(f.graph.getSelectedCells().map((cell) => cell.id)).toEqual(['a1'])
    expect(center).toHaveBeenLastCalledWith(deviceNode(f.graph, 'a1'))
    expectCollapsed(f, unrelated, ['b1', 'b2'])
    expect(f.state.prefs.filter).toEqual(filter)
    expectPhysicalUnchanged(f, before)

    await history(f, 'undo')
    expect(f.state.prefs.collapsedFrameKeys).toEqual(collapsed)
    expectCollapsed(f, region, ['a1', 'a2', 'c1'])
    expectCollapsed(f, unrelated, ['b1', 'b2'])
    expect(f.graph.canRedo()).toBe(true)
    expectPhysicalUnchanged(f, before)

    await history(f, 'redo')
    expect(f.state.prefs.collapsedFrameKeys).toEqual([unrelated])
    expect(deviceNode(f.graph, 'a1').isVisible()).toBe(true)
    expect(deviceNode(f.graph, 'c1').isVisible()).toBe(true)
    expectCollapsed(f, unrelated, ['b1', 'b2'])
    expect(f.graph.canRedo()).toBe(false)
    expect(f.state.prefs.filter).toEqual(filter)
    expectPhysicalUnchanged(f, before)
  })

  it('leaves history and filters unchanged when focusing an already visible device', async () => {
    const f = await setup()
    const before = physicalSnapshot(f)
    const filter = JSON.parse(JSON.stringify(f.state.prefs.filter))
    expect(f.graph.canUndo()).toBe(false)
    f.state.onSearchSelectDevice('a1')
    f.state.onSearchSelectDevice('a1')
    await flushPromises()
    expect(deviceNode(f.graph, 'a1').isVisible()).toBe(true)
    expect(f.store.selectedDeviceIds).toEqual(['a1'])
    expect(f.state.prefs.collapsedFrameKeys).toEqual([])
    expect(f.state.prefs.filter).toEqual(filter)
    expect(f.graph.canUndo()).toBe(false)
    expectPhysicalUnchanged(f, before)
  })

  it('retains existing force-visible filter behavior and never revives off-canvas devices', async () => {
    const f = await setup(undefined, undefined, { filter: { pinnedHiddenIds: ['hidden', 'a1'], pinnedVisibleIds: ['c1'] } })
    const before = physicalSnapshot(f)
    const room = await collapse(f, 'a2')
    const region = await collapse(f, 'a2', 'region')
    expect(f.graph.getCellById('a1')).toBeNull()
    f.state.onSearchSelectDevice('a1')
    expect(f.store.selectedDeviceIds).toEqual(['a1'])
    await flushPromises()
    expect(deviceNode(f.graph, 'a1').isVisible()).toBe(true)
    expect(f.state.prefs.collapsedFrameKeys).not.toContain(room)
    expect(f.state.prefs.collapsedFrameKeys).not.toContain(region)
    expect(f.state.prefs.filter.pinnedHiddenIds).toEqual(['hidden'])
    expect(f.state.prefs.filter.pinnedVisibleIds).toEqual(['c1', 'a1'])
    const selected = [...f.store.selectedDeviceIds]
    const filter = JSON.parse(JSON.stringify(f.state.prefs.filter))
    f.state.onSearchSelectDevice('off')
    f.state.onSearchSelectDevice('missing')
    f.state.onSearchSelectDevice(null)
    await flushPromises()
    expect(f.state.prefs.filter).toEqual(filter)
    expect(f.store.selectedDeviceIds).toEqual(selected)
    expectPhysicalUnchanged(f, before)
  })

  it('F07 reapplies collapse-only saved preferences after inactive-to-active transitions in both directions', async () => {
    const f = await setup()
    const before = physicalSnapshot(f)
    const key = frameFor(f.graph, 'a1').getData().frameKey as string
    const routing = JSON.parse(JSON.stringify(f.state.prefs.edgeRouting))
    await replaceInactivePrefs(f, { collapsedFrameKeys: [key] })
    expect(f.state.prefs.collapsedFrameKeys).toEqual([key])
    expect(f.state.prefs.edgeRouting).toEqual(routing)
    expect(deviceNode(f.graph, 'a1').isVisible()).toBe(true)
    expect(visualNodes(f.graph)).toHaveLength(0)
    await reactivate(f)
    expectCollapsed(f, key, ['a1', 'a2'])
    expect(deviceNode(f.graph, 'c1').isVisible()).toBe(true)
    expectPhysicalUnchanged(f, before)

    await replaceInactivePrefs(f, { collapsedFrameKeys: [] })
    expectCollapsed(f, key, ['a1', 'a2'])
    await reactivate(f)
    expect(f.state.prefs.collapsedFrameKeys).toEqual([])
    expect(visualNodes(f.graph)).toHaveLength(0)
    expect(deviceNode(f.graph, 'a1').isVisible()).toBe(true)
    expect(deviceNode(f.graph, 'a2').isVisible()).toBe(true)
    expectPhysicalUnchanged(f, before)
  })

  it('F07 reapplies routing-only saved router and connector settings on reactivation', async () => {
    const f = await setup()
    const before = physicalSnapshot(f)
    const initial = JSON.parse(JSON.stringify(f.state.prefs.edgeRouting))
    const oldRouter = physicalEdge(f.graph, 'cross-1').getRouter()
    const oldConnector = physicalEdge(f.graph, 'cross-1').getConnector()
    const edgeRouting = { ...initial, routerMode: 'orth', connectorMode: 'jumpover' }
    await replaceInactivePrefs(f, { edgeRouting })
    expect(f.state.prefs.edgeRouting).toEqual(edgeRouting)
    expect(f.state.prefs.collapsedFrameKeys).toEqual([])
    expect(physicalEdge(f.graph, 'cross-1').getRouter()).toEqual(oldRouter)
    expect(physicalEdge(f.graph, 'cross-1').getConnector()).toEqual(oldConnector)
    await reactivate(f)
    const edge = physicalEdge(f.graph, 'cross-1')
    expect(edge.getSource()).toEqual(expect.objectContaining({ cell: 'a1', port: expect.stringMatching(/^auto_route_/) }))
    expect(edge.getTarget()).toEqual(expect.objectContaining({ cell: 'b1', port: expect.stringMatching(/^auto_route_/) }))
    const points = captureX6RoutePath(f.graph.findViewByCell(edge) as EdgeView)
    expect(points.length).toBeGreaterThan(2)
    expect(isOrthogonalRoute(points)).toBe(true)
    expect(edge.getConnector()?.name).toBe('jumpover')
    expectPhysicalUnchanged(f, before)

    await replaceInactivePrefs(f, { edgeRouting: initial })
    expect(physicalEdge(f.graph, 'cross-1').getConnector()?.name).toBe('jumpover')
    await reactivate(f)
    expect(physicalEdge(f.graph, 'cross-1').getRouter()).toEqual(oldRouter)
    expect(physicalEdge(f.graph, 'cross-1').getConnector()).toEqual(oldConnector)
    expectPhysicalUnchanged(f, before)
  })

  it('F07 rebuilds routing-only trunk projection after inactive updates without changing physical links', async () => {
    const f = await setup()
    const before = physicalSnapshot(f)
    const initial = JSON.parse(JSON.stringify(f.state.prefs.edgeRouting))
    const expectedLinks = ['cross-1', 'cross-2', 'cross-3']
    await replaceInactivePrefs(f, { edgeRouting: { ...initial, crossRoomTrunkBundling: true } })
    expect(visualEdges(f.graph)).toHaveLength(0)
    await reactivate(f)
    expect(visualEdges(f.graph).some((edge) => JSON.stringify([...edge.getData().linkIds].sort()) === JSON.stringify(expectedLinks))).toBe(true)
    for (const id of expectedLinks) expect(physicalEdge(f.graph, id).isVisible()).toBe(false)
    expect(physicalEdge(f.graph, 'internal').isVisible()).toBe(true)
    expect(f.state.prefs.collapsedFrameKeys).toEqual([])
    expectPhysicalUnchanged(f, before)

    await replaceInactivePrefs(f, { edgeRouting: initial })
    expect(visualEdges(f.graph).length).toBeGreaterThan(0)
    await reactivate(f)
    expect(visualNodes(f.graph)).toHaveLength(0)
    expect(visualEdges(f.graph)).toHaveLength(0)
    for (const id of ['internal', ...expectedLinks]) expect(physicalEdge(f.graph, id).isVisible()).toBe(true)
    expectPhysicalUnchanged(f, before)
  })

  it('keeps the existing deep active preference watcher effective for nested routing and collapse edits', async () => {
    const f = await setup()
    const before = physicalSnapshot(f)
    const key = frameFor(f.graph, 'a1').getData().frameKey as string
    f.state.prefs.edgeRouting.crossRoomTrunkBundling = true
    await flushPromises()
    expect(visualEdges(f.graph).length).toBeGreaterThan(0)
    f.state.prefs.collapsedFrameKeys.push(key)
    await flushPromises()
    expectCollapsed(f, key, ['a1', 'a2'])
    f.state.prefs.collapsedFrameKeys.splice(0)
    f.state.prefs.edgeRouting.crossRoomTrunkBundling = false
    await flushPromises()
    expect(deviceNode(f.graph, 'a1').isVisible()).toBe(true)
    expect(visualNodes(f.graph)).toHaveLength(0)
    expect(visualEdges(f.graph)).toHaveLength(0)
    expectPhysicalUnchanged(f, before)
  })
})

describe('link color rules integration', () => {
  it('colors links by first matching rule and renders the bound legend without usage presets', async () => {
    const links = roomLinks()
    links[0].link_usage = 'mgmt'
    const devices = roomDevices().map((device) => device.id === 'a1' ? { ...device, tags: ['MGMT-A'] } : device)
    const f = await setup(devices, links)
    expect(f.wrapper.find('[data-testid="link-legend"]').exists()).toBe(false)
    // Without rules the old cross-room red must be gone: cross-1 is now the theme default.
    expect(physicalEdge(f.graph, 'cross-1').attr('line/stroke')).toBe('#1e293b')
    expect(physicalEdge(f.graph, 'cross-1').attr('line/strokeDasharray')).toBeFalsy()

    const rules = {
      schema_version: 1,
      legend: { only_matched: true },
      rules: [
        { id: 'mgmt-green', name: 'mgmt', enabled: true, color: '#16a34a', legend_label: 'MGMT', conditions: [{ type: 'link_usage', values: ['mgmt'] }] },
        { id: 'mgmt-a-red', name: 'MGMT-A devices', enabled: true, color: '#dc2626', legend_label: 'RED', conditions: [{ type: 'device_tag', tags: ['MGMT-A'], tag_mode: 'any', endpoint: 'any' }] }
      ]
    }
    f.store.projectSettings = { ...f.store.projectSettings, link_color_rules: rules as any }
    await flushPromises()
    f.state.flushPendingGraphBuild?.()
    await flushPromises()

    expect(physicalEdge(f.graph, 'internal').attr('line/stroke')).toBe('#16a34a')
    // MGMT-A is on a1: every non-mgmt normal cable touching it becomes red (OR / either endpoint).
    expect(physicalEdge(f.graph, 'cross-1').attr('line/stroke')).toBe('#dc2626')
    // cross-2 (a2-b1) and cross-3 (a2-b2) do not touch a1 and match no rule: theme default.
    expect(physicalEdge(f.graph, 'cross-2').attr('line/stroke')).toBe('#1e293b')
    expect(physicalEdge(f.graph, 'cross-3').attr('line/stroke')).toBe('#1e293b')
    expect(physicalEdge(f.graph, 'internal').attr('line/strokeDasharray')).toBeFalsy()
    expect(f.wrapper.find('[data-testid="link-legend"]').text()).toContain('MGMT')
    expect(f.wrapper.find('[data-testid="link-legend"]').text()).toContain('RED')
    expect(f.wrapper.find('[data-testid="link-legend"]').text()).not.toContain('普通')
  })

  it('AND device_tag colors only links whose both endpoints are in the matched device set', async () => {
    const devices = roomDevices().map((device) => device.id === 'a1' || device.id === 'b1' ? { ...device, tags: ['MGMT-A'] } : device)
    const f = await setup(devices, roomLinks())
    f.store.projectSettings = {
      ...f.store.projectSettings,
      link_color_rules: {
        schema_version: 1, legend: { only_matched: true },
        rules: [{ id: 'between', name: 'between', enabled: true, color: '#7c3aed', legend_label: 'A-B 互联', conditions: [{ type: 'device_tag', tags: ['MGMT-A'], tag_mode: 'any', endpoint: 'both' }] }]
      } as any
    }
    await flushPromises()
    f.state.flushPendingGraphBuild?.()
    await flushPromises()
    // cross-1 is a1-b1 where both endpoints carry MGMT-A.
    expect(physicalEdge(f.graph, 'cross-1').attr('line/stroke')).toBe('#7c3aed')
    // cross-2 is a2-b1 and internal is a1-a2: only one endpoint qualifies.
    expect(physicalEdge(f.graph, 'cross-2').attr('line/stroke')).toBe('#1e293b')
    expect(physicalEdge(f.graph, 'internal').attr('line/stroke')).toBe('#1e293b')
  })
})
