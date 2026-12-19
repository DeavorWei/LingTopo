import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, nextTick } from 'vue'
import { NDialogProvider, NMessageProvider, NNotificationProvider } from 'naive-ui'
import { EdgeView as X6EdgeView, type Edge, type EdgeView, type Graph, type Node } from '@antv/x6'
import { installSvgGeometrySupport } from './helpers/svg_geometry'
import TopologyCanvas from '@/components/TopologyCanvas.vue'
import { api } from '@/api/client'
import { setAuthSession } from '@/api/auth_session'
import { useWorkspaceStore } from '@/stores/workspace'
import type { ProjectDevice, ProjectLink } from '@/types/models'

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


const routingModes = ['direct', 'orth', 'manhattan', 'elk_orth'] as const

function physicalEdges(graph: Graph) {
  return graph.getEdges().filter((edge) => !edge.getData()?.isVisualEdge && edge.getData()?.linkIds?.length)
}
function expectEdgesPreserved(graph: Graph, original: Edge[]) {
  expect(physicalEdges(graph).map((edge) => edge.id).sort()).toEqual(original.map((edge) => edge.id).sort())
  for (const edge of original) expect(graph.getCellById(edge.id)).toBe(edge)
  for (const edge of graph.getEdges()) for (const side of ['source', 'target'] as const) {
    const terminal = edge.getTerminal(side)
    if ('cell' in terminal && terminal.port) {
      const node = graph.getCellById(String(terminal.cell)) as Node
      expect(node?.getPort(terminal.port), edge.id + ':' + side).toBeTruthy()
    }
  }
}
async function expectExportedVisibleEdges(fixture: Fixture) {
  const expected = fixture.graph.getEdges().filter((edge) => edge.isVisible()).map((edge) => edge.id).sort()
  const svg = await fixture.state.exportSVGString()
  expect(svg).toContain('<svg')
  const document = new DOMParser().parseFromString(svg, 'image/svg+xml')
  const exported = [...document.querySelectorAll('g.x6-edge')]
  // X6 serializes hidden views too; preserve their IDs but assert that they stay
  // display:none, while every currently visible edge has a real SVG path.
  expect(exported.map((edge) => edge.getAttribute('data-cell-id')).sort())
    .toEqual(fixture.graph.getEdges().map((edge) => edge.id).sort())
  const visible = exported.filter((edge) => !/(?:^|;)\s*display:\s*none(?:;|$)/.test(edge.getAttribute('style') || ''))
  expect(visible.map((edge) => edge.getAttribute('data-cell-id')).sort()).toEqual(expected)
  for (const edge of visible) expect(edge.querySelector('path[d]')?.getAttribute('d')).toMatch(/[ML]/)
}
async function setRoutingMode(fixture: Fixture, mode: typeof routingModes[number]) {
  fixture.state.prefs.edgeRouting.routerMode = mode
  await nextTick()
  await flushPromises()
}
function mouseGesture(graph: Graph, node: Node) {
  const view = graph.findViewByCell(node) as any
  const position = node.getPosition()
  const x = position.x + 20, y = position.y + 20
  const event = { target: view.container, currentTarget: view.container, button: 0, which: 1,
    clientX: x, clientY: y, data: {}, stopPropagation() {}, preventDefault() {} }
  return { view, event, x, y }
}

describe('TopologyCanvas routing regressions with real X6', () => {
  it('keeps initial port labels finite and horizontal at a degenerate rounded tangent', async () => {
    const { graph, state } = await setup()
    // Captured from a real Chrome rebuild: X6's rounded connector has a zero
    // tangent at distance 20 on this short bend, before smart labels are installed.
    const edge = graph.addEdge({
      source: { x: 1240, y: 173 }, target: { x: 1168, y: 165 },
      vertices: [{ x: 1220, y: 173 }, { x: 1220, y: 172 },
        { x: 1185.3333333333333, y: 172 }, { x: 1185.3333333333333, y: 165 }],
      router: { name: 'normal' }, connector: { name: 'rounded', args: { radius: 8 } }
    })
    const view = graph.findViewByCell(edge) as any
    const labels = state.buildIndividualLinkLabels('source-port', 'target-port', '#111', '#222', 8, 20)
    for (const index of [1, 2]) {
      const matrix = view.getLabelTransformationMatrix(labels[index].position)
      expect([matrix.a, matrix.b, matrix.c, matrix.d, matrix.e, matrix.f].every(Number.isFinite)).toBe(true)
      expect([matrix.a, matrix.b, matrix.c, matrix.d]).toEqual([1, 0, 0, 1])
    }
  })

  it.each(routingModes)('F01 preserves physical edge objects, IDs and SVG on every mode round-trip from %s', async (routerMode) => {
    const fixture = await setup(undefined, undefined, { edgeRouting: { routerMode, connectorMode: 'jumpover' } })
    const edges = physicalEdges(fixture.graph)
    const original = physicalSnapshot(fixture)
    expect(edges).toHaveLength(4)
    for (const mode of [...routingModes, routerMode]) {
      await setRoutingMode(fixture, mode)
      expectEdgesPreserved(fixture.graph, edges)
      if (mode === 'direct') {
        expect(edges.every((edge) => !edge.getSourcePortId() && !edge.getTargetPortId())).toBe(true)
      } else expectNativePortAnchors(fixture.graph)
      expect(edges.every((edge) => edge.getConnector()?.name === 'jumpover')).toBe(true)
      await expectExportedVisibleEdges(fixture)
    }
    expect(physicalSnapshot(fixture)).toEqual(original)
    expectNoPhysicalWrites()
  })

  it.each(['collapse', 'trunk'] as const)('F01 retains hidden physical edges through %s, direct/ELK switches and expansion', async (projection) => {
    const fixture = await setup()
    const { graph, state } = fixture
    const edges = physicalEdges(graph)
    const original = physicalSnapshot(fixture)
    if (projection === 'collapse') await collapse(fixture, 'a1')
    else {
      state.prefs.edgeRouting.crossRoomTrunkBundling = true
      await flushPromises()
      expect(visualEdges(graph).some((edge) => edge.getData()?.title?.includes('跨机房光缆'))).toBe(true)
    }
    expect(edges.filter((edge) => !edge.isVisible()).length).toBeGreaterThanOrEqual(3)
    for (const mode of routingModes) {
      await setRoutingMode(fixture, mode)
      expectEdgesPreserved(graph, edges)
      await expectExportedVisibleEdges(fixture)
    }
    if (projection === 'collapse') {
      const summary = visualNodes(graph).find((node) => node.getData()?.isCollapsedFrame)!
      graph.trigger('node:dblclick', { node: summary } as any)
    } else state.prefs.edgeRouting.crossRoomTrunkBundling = false
    await flushPromises()
    expectEdgesPreserved(graph, edges)
    expect(edges.every((edge) => edge.isVisible())).toBe(true)
    expectNativePortAnchors(graph)
    await expectExportedVisibleEdges(fixture)
    expect(physicalSnapshot(fixture)).toEqual(original)
    expectNoPhysicalWrites()
  })

  it.each(['device', 'frame'] as const)('F08 completes a no-move %s mouseup and restores jumpover without blur or export', async (kind) => {
    const fixture = await setup(undefined, undefined, { edgeRouting: { connectorMode: 'jumpover' } })
    const { graph, state } = fixture
    const node = kind === 'device' ? deviceNode(graph, 'a1') : frameFor(graph, 'a1')
    const edge = physicalEdge(graph, 'cross-1')
    const before = physicalSnapshot(fixture)
    const position = node.getPosition()
    const { view, event, x, y } = mouseGesture(graph, node)
    view.onMouseDown(event, x, y)
    expect(edge.getRouter()?.name).toBe('orth')
    expect(edge.getConnector()?.name).toBe('normal')
    view.onMouseUp(event, x, y)
    await flushPromises()
    expect(node.getPosition()).toEqual(position)
    expect(edge.getRouter()?.name).toBe('normal')
    expect(edge.getConnector()?.name).toBe('jumpover')
    expect(edge.getVertices().length).toBeGreaterThan(0)
    state.prefs.edgeRouting.connectorMode = 'rounded'
    await nextTick()
    await flushPromises()
    expect(edge.getConnector()?.name).toBe('rounded')
    expect(physicalSnapshot(fixture)).toEqual(before)
    expectNoPhysicalWrites()
  })

  it.each(['device', 'frame'] as const)('F08 keeps %s routes degraded throughout real movement and restores once on release', async (kind) => {
    const fixture = await setup(undefined, undefined, { edgeRouting: { connectorMode: 'jumpover' } })
    const { graph, state } = fixture
    const node = kind === 'device' ? deviceNode(graph, 'a1') : frameFor(graph, 'a1')
    const edge = physicalEdge(graph, 'cross-1')
    const originalPosition = deviceNode(graph, 'a1').getPosition()
    const { view, event, x, y } = mouseGesture(graph, node)
    view.onMouseDown(event, x, y)
    const router = vi.spyOn(edge, 'setRouter')
    for (let step = 1; step <= 3; step++) {
      view.onMouseMove(event, x + step * 30, y + step * 20)
      await flushPromises()
      expect(edge.getConnector()?.name).toBe('normal')
      expect(edge.getRouter()?.name).toBe('orth')
      expect(edge.getVertices()).toEqual([])
    }
    expect(deviceNode(graph, 'a1').getPosition()).not.toEqual(originalPosition)
    expect(router).not.toHaveBeenCalled()
    view.onMouseUp(event, x + 90, y + 60)
    await state.flushPositionsNow()
    await flushPromises()
    expect(edge.getConnector()?.name).toBe('jumpover')
    expect(edge.getRouter()?.name).toBe('normal')
    expect(edge.getVertices().length).toBeGreaterThan(0)
    expect(api.patchPositions).toHaveBeenCalled()
    expect(api.deleteLink).not.toHaveBeenCalled()
  })

  it('F08 retains the over-sixty-edge bulk fallback and restores on selection box mouseup', async () => {
    const links = Array.from({ length: 61 }, (_, index) => makeLink('bulk-' + index, 'a1', 'b1'))
    const fixture = await setup(undefined, links, { edgeRouting: { connectorMode: 'jumpover' } })
    const { graph, store, state } = fixture
    const edge = physicalEdge(graph, 'bulk-0')
    store.selectedDeviceIds = ['a1', 'b1']
    graph.trigger('box:mousedown' as any, {})
    expect(edge.getRouter()?.name).toBe('normal')
    expect(edge.getConnector()?.name).toBe('normal')
    const router = vi.spyOn(edge, 'setRouter')
    for (let index = 0; index < 3; index++) {
      deviceNode(graph, 'a1').translate(20, 10)
      deviceNode(graph, 'b1').translate(20, 10)
      await flushPromises()
      expect(edge.getVertices()).toEqual([])
      expect(edge.getConnector()?.name).toBe('normal')
    }
    expect(router).not.toHaveBeenCalled()
    graph.trigger('box:mouseup' as any, {})
    await state.flushPositionsNow()
    expect(edge.getConnector()?.name).toBe('jumpover')
    expectEdgesPreserved(graph, physicalEdges(graph))
  })

  it('centers port labels directly on their cables and keeps them clear of compact device icons', async () => {
    const devs = [
      makeDevice('sw-left', 100, 200, 'A'),
      makeDevice('sw-right', 420, 200, 'A'),
      makeDevice('sw-diag', 420, 380, 'A')
    ]
    const links = [
      { ...makeLink('p1', 'sw-left', 'sw-right'), src_port_name: 'GE1/0/1', dst_port_name: 'GE1/0/2' },
      { ...makeLink('p2', 'sw-left', 'sw-right'), src_port_name: 'GE1/0/20', dst_port_name: '10GE1/0/48' },
      { ...makeLink('diag', 'sw-left', 'sw-diag'), src_port_name: '10GE1/0/4', dst_port_name: '10GE1/0/3' }
    ]
    const fixture = await setup(devs, links, {
      nodeStyle: 'compact',
      showRoomFrames: false,
      edgeRouting: { routerMode: 'direct', connectorMode: 'normal' }
    })
    const { graph } = fixture

    const parseTranslate = (transform: string | null) => {
      const m = /translate\(([^,)]+)[,\s]+([^)]+)\)/.exec(transform || '') || /matrix\([^,]+,[^,]+,[^,]+,[^,]+,([^,]+),([^)]+)\)/.exec(transform || '')
      expect(m, 'label transform ' + transform).toBeTruthy()
      return { x: Number(m![1]), y: Number(m![2]) }
    }
    const pointToSegmentDist = (p: { x: number; y: number }, a: { x: number; y: number }, b: { x: number; y: number }) => {
      const dx = b.x - a.x, dy = b.y - a.y
      const lenSq = dx * dx + dy * dy
      if (lenSq === 0) return Math.hypot(p.x - a.x, p.y - a.y)
      const t = Math.max(0, Math.min(1, ((p.x - a.x) * dx + (p.y - a.y) * dy) / lenSq))
      return Math.hypot(p.x - (a.x + t * dx), p.y - (a.y + t * dy))
    }

    for (const id of ['p1', 'p2', 'diag']) {
      const edge = physicalEdge(graph, id)
      const view = graph.findViewByCell(edge) as EdgeView
      const labelNodes = [...view.container.querySelectorAll('.x6-edge-label')]
      expect(labelNodes).toHaveLength(4)
      for (const idx of [1, 2]) {
        const labelEl = labelNodes.find((el) => el.getAttribute('data-index') === String(idx))!
        expect(labelEl).toBeTruthy()
        const textEl = labelEl.querySelector('text')!
        expect(textEl.getAttribute('y')).toBe('0')
        const pos = parseTranslate(labelEl.getAttribute('transform'))
        expect(pointToSegmentDist(pos, view.sourcePoint, view.targetPoint)).toBeLessThanOrEqual(0.5)
      }
      const leftBox = deviceNode(graph, 'sw-left').getBBox()
      const srcLabelPos = parseTranslate(labelNodes.find((el) => el.getAttribute('data-index') === '1')!.getAttribute('transform'))
      expect(srcLabelPos.x).toBeGreaterThan(leftBox.x + leftBox.width + 12)
    }
  })

  it('does not shift or occlude port labels when hovering over a device icon', async () => {
    for (const routerMode of ['direct', 'manhattan'] as const) {
      const fixture = await setup(undefined, undefined, {
        nodeStyle: 'compact',
        edgeRouting: { routerMode, connectorMode: 'rounded' }
      })
      const { graph } = fixture
      const node = deviceNode(graph, 'a1')
      const captureTransforms = () => graph.getEdges()
        .filter((e) => e.isVisible() && (e.getSourceCellId() === 'a1' || e.getTargetCellId() === 'a1'))
        .map((e) => {
          const view = graph.findViewByCell(e) as EdgeView
          return {
            id: e.id,
            transforms: [...view.container.querySelectorAll('.x6-edge-label')].map((el) => el.getAttribute('transform'))
          }
        })

      const before = captureTransforms()
      expect(before.length).toBeGreaterThan(0)
      expect(before.every((entry) => entry.transforms.every(Boolean))).toBe(true)

      graph.trigger('node:mouseenter', { node } as any)
      await flushPromises()
      expect(captureTransforms()).toEqual(before)

      graph.trigger('node:mouseleave', { node } as any)
      await flushPromises()
      expect(captureTransforms()).toEqual(before)
    }
  })

  it('keeps cables in direct straight mode throughout device, frame, and selection box drags', async () => {
    const fixture = await setup(undefined, undefined, {
      edgeRouting: { routerMode: 'direct', connectorMode: 'jumpover' }
    })
    const { graph, store, state } = fixture
    const edge = physicalEdge(graph, 'cross-1')
    expect(edge.getRouter()?.name).toBe('normal')
    expect(edge.getVertices()).toEqual([])

    for (const kind of ['device', 'frame'] as const) {
      const target = kind === 'device' ? deviceNode(graph, 'a1') : frameFor(graph, 'a1')
      const { view, event, x, y } = mouseGesture(graph, target)
      view.onMouseDown(event, x, y)
      expect(edge.getRouter()?.name).toBe('normal')
      expect(edge.getVertices()).toEqual([])
      for (let step = 1; step <= 3; step++) {
        view.onMouseMove(event, x + step * 25, y + step * 15)
        await flushPromises()
        expect(edge.getRouter()?.name).toBe('normal')
        expect(edge.getVertices()).toEqual([])
      }
      view.onMouseUp(event, x + 75, y + 45)
      await state.flushPositionsNow()
      await flushPromises()
      expect(edge.getRouter()?.name).toBe('normal')
      expect(edge.getConnector()?.name).toBe('jumpover')
      expect(edge.getVertices()).toEqual([])
    }

    store.selectedDeviceIds = ['a1', 'a2']
    graph.trigger('box:mousedown' as any, {})
    expect(edge.getRouter()?.name).toBe('normal')
    expect(edge.getVertices()).toEqual([])
    deviceNode(graph, 'a1').translate(20, 10)
    await flushPromises()
    expect(edge.getRouter()?.name).toBe('normal')
    expect(edge.getVertices()).toEqual([])
    graph.trigger('box:mouseup' as any, {})
    await state.flushPositionsNow()
    await flushPromises()
    expect(edge.getRouter()?.name).toBe('normal')
    expect(edge.getConnector()?.name).toBe('jumpover')
  })

  it('does not degrade schematic annotation edges to orthogonal when dragging a device in manhattan mode', async () => {
    const fixture = await setup(undefined, undefined, { edgeRouting: { routerMode: 'manhattan' } })
    const { graph, store } = fixture
    store.annotations = [{
      id: 'ann-1', kind: 'cloud', title: 'Internet', content: '',
      x: 400, y: 40, width: 140, height: 54, bg_color: '', border_color: '', text_color: '',
      linked_device_id: 'a1', link_label: 'WAN', z_index: 11, created_at: '', updated_at: ''
    }]
    await flushPromises()
    const annEdge = graph.getCellById('ann_edge_ann-1') as Edge
    expect(annEdge).toBeTruthy()
    const node = deviceNode(graph, 'a1')
    const { view, event, x, y } = mouseGesture(graph, node)
    view.onMouseDown(event, x, y)
    expect(annEdge.getRouter()?.name ?? 'normal').toBe('normal')
    view.onMouseUp(event, x, y)
    await flushPromises()
  })

  it('staggers high-fanout port labels along cables without pairwise overlap or hostname collision', async () => {
    const hub = makeDevice('hub', 220, 260, 'A', { hostname: 'ATCB034-RDN-S6750-Core-A' })
    const peers = Array.from({ length: 8 }, (_, i) => makeDevice(`peer-${i}`, 760, 40 + i * 76, 'B'))
    const links = peers.map((peer, i) => ({
      ...makeLink(`fan-${i}`, 'hub', peer.id),
      src_port_name: `10GE1/0/${i + 1}`,
      dst_port_name: `10GE1/0/${i + 11}`
    }))
    const fixture = await setup([hub, ...peers], links, {
      nodeStyle: 'compact',
      showRoomFrames: false,
      edgeRouting: { routerMode: 'direct', connectorMode: 'normal' }
    })
    const { graph } = fixture

    const parseTranslate = (transform: string | null) => {
      const m = /translate\(([^,)]+)[,\s]+([^)]+)\)/.exec(transform || '') || /matrix\([^,]+,[^,]+,[^,]+,[^,]+,([^,]+),([^)]+)\)/.exec(transform || '')
      expect(m).toBeTruthy()
      return { x: Number(m![1]), y: Number(m![2]) }
    }
    const pointToSegmentDist = (p: { x: number; y: number }, a: { x: number; y: number }, b: { x: number; y: number }) => {
      const dx = b.x - a.x, dy = b.y - a.y, lenSq = dx * dx + dy * dy
      if (lenSq === 0) return Math.hypot(p.x - a.x, p.y - a.y)
      const t = Math.max(0, Math.min(1, ((p.x - a.x) * dx + (p.y - a.y) * dy) / lenSq))
      return Math.hypot(p.x - (a.x + t * dx), p.y - (a.y + t * dy))
    }
    const labelRect = (pos: { x: number; y: number }, text: string, anchor: string) => {
      const w = Math.min(46, Math.max(16, Math.ceil((text.length * 6.2 + 4) / 2))) * 2 + 4
      const h = 15
      const x = anchor === 'start' ? pos.x : anchor === 'end' ? pos.x - w : pos.x - w / 2
      return { x, y: pos.y - h / 2, width: w, height: h }
    }
    const overlaps = (a: { x: number; y: number; width: number; height: number }, b: { x: number; y: number; width: number; height: number }) =>
      Math.min(a.x + a.width, b.x + b.width) - Math.max(a.x, b.x) > 1e-6 &&
      Math.min(a.y + a.height, b.y + b.height) - Math.max(a.y, b.y) > 1e-6

    const hubBox = deviceNode(graph, 'hub').getBBox()
    const hostW = hub.hostname.length * 7 * 1.03 + 12
    const hostBox = { x: hubBox.x + hubBox.width / 2 - hostW / 2, y: hubBox.y + hubBox.height + 14 - 7.5, width: hostW, height: 15 }

    const srcRects: { id: string; rect: { x: number; y: number; width: number; height: number } }[] = []
    for (const link of links) {
      const edge = physicalEdge(graph, link.id)
      const view = graph.findViewByCell(edge) as EdgeView
      const srcEl = view.container.querySelector('.x6-edge-label[data-index="1"]')!
      const textEl = srcEl.querySelector('text')!
      const pos = parseTranslate(srcEl.getAttribute('transform'))
      expect(pointToSegmentDist(pos, view.sourcePoint, view.targetPoint)).toBeLessThanOrEqual(0.5)
      const rect = labelRect(pos, link.src_port_name, textEl.getAttribute('text-anchor') || 'middle')
      expect(overlaps(rect, hubBox), `${link.id} vs hub icon`).toBe(false)
      expect(overlaps(rect, hostBox), `${link.id} vs hostname`).toBe(false)
      srcRects.push({ id: link.id, rect })
    }
    for (let i = 0; i < srcRects.length; i++) {
      for (let j = i + 1; j < srcRects.length; j++) {
        expect(overlaps(srcRects[i]!.rect, srcRects[j]!.rect), `${srcRects[i]!.id} vs ${srcRects[j]!.id}`).toBe(false)
      }
    }
  })

  it('supports focus and hidden portLabelMode with device/edge hover highlighting without undo history', async () => {
    const fixture = await setup(undefined, undefined, {
      nodeStyle: 'compact',
      portLabelMode: 'focus',
      edgeRouting: { routerMode: 'direct', connectorMode: 'normal' }
    })
    const { graph, store, state } = fixture
    const crossEdge = physicalEdge(graph, 'cross-1') // a1 <-> b1
    const otherEdge = physicalEdge(graph, 'cross-3') // a2 <-> b2
    const labelDisplays = (edge: Edge) => {
      const view = graph.findViewByCell(edge) as EdgeView
      return [1, 2].map((idx) => view.container.querySelector(`.x6-edge-label[data-index="${idx}"] text`)?.getAttribute('display'))
    }
    const labelTransforms = (edge: Edge) => {
      const view = graph.findViewByCell(edge) as EdgeView
      return [1, 2].map((idx) => view.container.querySelector(`.x6-edge-label[data-index="${idx}"]`)?.getAttribute('transform'))
    }

    expect(labelDisplays(crossEdge)).toEqual(['none', 'none'])
    expect(labelDisplays(otherEdge)).toEqual(['none', 'none'])
    const beforeTransforms = labelTransforms(crossEdge)

    const a1Node = deviceNode(graph, 'a1')
    graph.trigger('node:mouseenter', { node: a1Node } as any)
    await flushPromises()
    expect(labelDisplays(crossEdge)).toEqual(['', ''])
    expect(labelDisplays(otherEdge)).toEqual(['none', 'none'])
    expect(labelTransforms(crossEdge)).toEqual(beforeTransforms)

    graph.trigger('node:mouseleave', { node: a1Node } as any)
    await flushPromises()
    expect(labelDisplays(crossEdge)).toEqual(['none', 'none'])

    store.selectedDeviceIds = ['a1']
    await flushPromises()
    expect(labelDisplays(crossEdge)).toEqual(['', ''])
    expect(labelDisplays(otherEdge)).toEqual(['none', 'none'])

    store.selectedDeviceIds = []
    await flushPromises()
    expect(labelDisplays(crossEdge)).toEqual(['none', 'none'])

    const baseWidth = otherEdge.attr('line/strokeWidth') as number
    graph.trigger('edge:mouseenter', { edge: otherEdge } as any)
    await flushPromises()
    expect(labelDisplays(otherEdge)).toEqual(['', ''])
    expect(otherEdge.attr('line/strokeWidth')).toBeGreaterThan(baseWidth)
    const hoveredText = (graph.findViewByCell(otherEdge) as EdgeView).container.querySelector('.x6-edge-label[data-index="1"] text')!
    expect(hoveredText.getAttribute('font-size')).toBe('11.5')

    graph.trigger('edge:mouseleave', { edge: otherEdge } as any)
    await flushPromises()
    expect(labelDisplays(otherEdge)).toEqual(['none', 'none'])
    expect(otherEdge.attr('line/strokeWidth')).toBe(baseWidth)

    state.prefs.portLabelMode = 'hidden'
    await flushPromises()
    graph.trigger('node:mouseenter', { node: a1Node } as any)
    graph.trigger('edge:mouseenter', { edge: otherEdge } as any)
    await flushPromises()
    expect(labelDisplays(crossEdge)).toEqual(['none', 'none'])
    expect(labelDisplays(otherEdge)).toEqual(['none', 'none'])

    const svg = await state.exportSVGString()
    const doc = new DOMParser().parseFromString(svg, 'image/svg+xml')
    const exportedText = doc.querySelector(`g.x6-edge[data-cell-id="${crossEdge.id}"] .x6-edge-label[data-index="1"] text`)
    expect(exportedText?.getAttribute('display')).toBe('none')
    expect(graph.canUndo()).toBe(false)
  })

  it('bundles multi-room trunks onto distinct border junctions with zero warnings and lossless exports', async () => {
    const devs = [
      makeDevice('h1', 80, 140, 'HUB'),
      makeDevice('h2', 80, 340, 'HUB'),
      makeDevice('b1', 760, 80, 'B'),
      makeDevice('c1', 760, 280, 'C'),
      makeDevice('d1', 760, 480, 'D')
    ]
    const links = [
      ...['b1', 'c1', 'd1'].flatMap((peer, idx) => [
        makeLink(`m-${idx}-1`, 'h1', peer),
        makeLink(`m-${idx}-2`, 'h2', peer),
        makeLink(`m-${idx}-3`, 'h1', peer)
      ])
    ]
    const fixture = await setup(devs, links, {
      nodeStyle: 'compact',
      edgeRouting: { routerMode: 'manhattan', connectorMode: 'rounded', crossRoomTrunkBundling: true, trunkMinLinkCount: 3 }
    })
    const { graph } = fixture
    const junctions = visualNodes(graph).filter((n) => !n.getData()?.isCollapsedFrame && n.getData()?.frameKey?.endsWith('HUB'))
    expect(junctions).toHaveLength(3)
    const coords = new Set(junctions.map((j) => `${j.getPosition().x},${j.getPosition().y}`))
    expect(coords.size).toBe(3)
    expect(visualEdges(graph).filter((e) => e.getData()?.title?.includes('跨机房光缆'))).toHaveLength(3)
    expectNativePortAnchors(graph)
    await expectExportedVisibleEdges(fixture)
  })

  it('avoids synchronous EdgeView redraws on hover and skips full reroutes on no-move clicks and mid-drag moves', async () => {
    const fixture = await setup(undefined, undefined, {
      edgeRouting: { routerMode: 'manhattan', connectorMode: 'jumpover', crossRoomTrunkBundling: true, trunkMinLinkCount: 3 }
    })
    const { graph, state } = fixture
    const a1 = deviceNode(graph, 'a1')
    const branchEdge = visualEdges(graph).find((e) => e.getSourceCellId() === 'a1' || e.getTargetCellId() === 'a1')!
    const trunkEdge = visualEdges(graph).find((e) => e.getData()?.title?.includes('跨机房光缆'))!
    expect(branchEdge).toBeTruthy()
    expect(trunkEdge).toBeTruthy()
    const origVerts = branchEdge.getVertices()
    expect(origVerts.length).toBeGreaterThan(0)

    const updateSpy = vi.spyOn(X6EdgeView.prototype, 'update')
    graph.trigger('node:mouseenter', { node: a1 } as any)
    graph.trigger('node:mouseleave', { node: a1 } as any)
    expect(updateSpy).not.toHaveBeenCalled()

    const unrelatedSpy = vi.spyOn(trunkEdge, 'setVertices')
    const { view, event, x, y } = mouseGesture(graph, a1)
    view.onMouseDown(event, x, y)
    view.onMouseUp(event, x, y)
    await flushPromises()
    expect(branchEdge.getVertices()).toEqual(origVerts)
    expect(branchEdge.getConnector()?.name).toBe('jumpover')
    expect(trunkEdge.getConnector()?.name).toBe('jumpover')
    expect(unrelatedSpy).not.toHaveBeenCalled()

    // Real drag should not tear down visual nodes mid-drag, and should update cleanly once on release.
    const removeSpy = vi.spyOn(graph, 'removeNode')
    const dragGesture = mouseGesture(graph, a1)
    dragGesture.view.onMouseDown(dragGesture.event, dragGesture.x, dragGesture.y)
    dragGesture.view.onMouseMove(dragGesture.event, dragGesture.x + 40, dragGesture.y + 30)
    await flushPromises()
    expect(removeSpy).not.toHaveBeenCalled()
    dragGesture.view.onMouseUp(dragGesture.event, dragGesture.x + 40, dragGesture.y + 30)
    await state.flushPositionsNow()
    await flushPromises()
    expect(visualEdges(graph).some((e) => e.getData()?.title?.includes('跨机房光缆'))).toBe(true)
    expectNativePortAnchors(graph)
  })
})
