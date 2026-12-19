import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { flushPromises, mount, type VueWrapper } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, nextTick, ref } from 'vue'
import { NDialogProvider, NMessageProvider, NNotificationProvider } from 'naive-ui'
import type { Graph, Node } from '@antv/x6'
import TopologyCanvas from '@/components/TopologyCanvas.vue'
import { api } from '@/api/client'
import { setAuthSession } from '@/api/auth_session'
import { useWorkspaceStore } from '@/stores/workspace'
import type { CanvasAnnotation, CanvasLayoutDetail, ProjectDevice } from '@/types/models'
import { buildLayoutTransfer, makeTransferDevices, type TransferOptions } from '@/utils/canvas_layout_transfer'

const { graphs } = vi.hoisted(() => ({ graphs: [] as Graph[] }))

// Preserve production X6 geometry, selection, batching and History. happy-dom
// supplies no viewport size, so only that browser boundary is adapted.
vi.mock('@antv/x6', async (original) => {
  const actual = await original<typeof import('@antv/x6')>()
  return { ...actual, Graph: class extends actual.Graph {
    constructor(options: ConstructorParameters<typeof actual.Graph>[0]) {
      super({ ...options, width: 960, height: 640 })
      graphs.push(this)
    }
  } }
})
vi.mock('@/utils/fe_logger', () => ({ feLogger: { info: vi.fn(), error: vi.fn() } }))
vi.mock('@/api/client', async (original) => ({
  ...await original<typeof import('@/api/client')>(), CLIENT_ID: 'transfer-integration-client',
  api: {
    getSystemInfo: vi.fn(), getProject: vi.fn(), listProjects: vi.fn(),
    getProjectSnapshot: vi.fn().mockResolvedValue({ devices: [], links: [], racks: [] }),
    patchPositions: vi.fn().mockResolvedValue({ updated: 2 }),
    saveCanvasViewport: vi.fn().mockResolvedValue({ saved: true }),
    saveCanvasPrefs: vi.fn().mockResolvedValue({ saved: true }),
    getCanvasState: vi.fn().mockResolvedValue({ viewport: null, annotations: [], layouts: [], active_layout_id: '' }),
    clearActiveCanvasLayout: vi.fn().mockResolvedValue({ cleared: true }),
    getCanvasLayout: vi.fn(), applyCanvasLayout: vi.fn(), saveCanvasLayout: vi.fn(),
    updateCanvasLayout: vi.fn(), deleteCanvasLayout: vi.fn(),
    batchUpdateDevices: vi.fn(), updateDevice: vi.fn(),
    createAnnotation: vi.fn(), deleteAnnotation: vi.fn().mockResolvedValue({ deleted: true }),
    updateAnnotation: vi.fn().mockResolvedValue({}),
    listDevices: vi.fn().mockResolvedValue([]), listDeviceInterfaces: vi.fn().mockResolvedValue([]),
    createLinks: vi.fn(), updateLink: vi.fn(), deleteLink: vi.fn(),
    batchUpdateDeviceColors: vi.fn().mockResolvedValue({ updated: 1 })
  }
}))

function device(id: string, x: number, y: number, color = ''): ProjectDevice {
  return {
    id, hostname: id, template_id: 'tpl', vendor: 'Huawei', category: 'Switch',
    form_factor: 'fixed', model: 'CE6881', role: '核心交换机', tier: '核心', status: 'new',
    serial_no: '', region: 'R', room: 'room', cabinet: '', u_start: null, u_height: 1,
    u_range_text: '', power_w: 100, weight_kg: 5, mgmt_ip: '', chassis_ready: true,
    on_canvas: true, canvas_x: x, canvas_y: y, canvas_color: color, remark: '',
    total_ports: 48, used_ports: 0, cards_summary: '', chassis_cards: [], lpu_slots: [],
    u_conflict: false, u_conflict_detail: '', created_at: '', updated_at: ''
  }
}
function annotation(id: string, linked_device_id = ''): CanvasAnnotation {
  return { id, kind: 'cloud', title: id, content: 'network note', x: 140, y: 80,
    width: 120, height: 70, bg_color: '#fff', border_color: '#444', text_color: '#111',
    linked_device_id, link_label: 'logical only', z_index: 10, created_at: '', updated_at: '' }
}
function sourceDetail(): CanvasLayoutDetail {
  return {
    summary: { id: 'source-view', name: 'Source view', description: '', device_count: 2, created_at: '', updated_at: '' },
    positions: [
      { device_id: 's1', on_canvas: true, canvas_x: 110, canvas_y: 120, canvas_color: '#ff0000' },
      { device_id: 's2', on_canvas: true, canvas_x: 410, canvas_y: 120, canvas_color: '#0000ff' }
    ],
    annotations: [annotation('source-linked', 's1'), annotation('source-unlinked')],
    prefs: { nodeStyle: 'compact', gridMode: 'mesh', showMiniMap: true,
      labelFields: { hostname: true, model: false }, filter: { pinnedHiddenIds: ['t1', 't2'] } },
    viewport: { tx: 120, ty: 80, zoom: 1.5 }
  }
}
const mounted: VueWrapper[] = []
async function setup() {
  const store = useWorkspaceStore()
  store.currentProject = { id: 'A', name: 'A', db_filename: 'A.ltopo' } as any
  store.devices = [device('t1', 10, 20, '#11aa11'), device('t2', 510, 80, '#22bb22'), device('s1', 110, 120, '#f0f0f0')]
  store.links = []
  store.annotations = [annotation('existing', 't2')]
  store.savedCanvasPrefs = { nodeStyle: 'card', gridMode: 'none', showMiniMap: false, filter: { pinnedHiddenIds: ['s1'] } }
  store.canvasLayouts = []
  store.activeCanvasLayoutId = ''
  store.selectedDeviceIds = []
  store.savedViewport = { tx: 8, ty: 9, zoom: 0.9 }
  const active = ref(true)
  const Wrapper = defineComponent({ setup: () => () => h(NMessageProvider, null, {
    default: () => h(NDialogProvider, null, { default: () => h(NNotificationProvider, null, {
      default: () => h(TopologyCanvas, { active: active.value })
    }) })
  }) })
  const wrapper = mount(Wrapper, { attachTo: document.body, global: { stubs: { LayoutTransferModal: true } } })
  mounted.push(wrapper)
  await flushPromises()
  const canvas = wrapper.findComponent(TopologyCanvas)
  const state = (canvas.vm as any).$.setupState
  state.setInteractionMode('select')
  const graph = graphs.at(-1)!
  await state.flushPendingSaves()
  let cloneSequence = 0
  vi.mocked(api.createAnnotation).mockImplementation(async (_pid, values) => ({
    ...annotation('clone-' + ++cloneSequence), ...values
  }))
  vi.clearAllMocks()
  return { wrapper, canvas, state, graph, store, active }
}
type Fixture = Awaited<ReturnType<typeof setup>>
function node(graph: Graph, id: string): Node {
  const cell = graph.getCellById(id)
  expect(cell?.isNode(), id).toBe(true)
  return cell as Node
}
function positions(fixture: Fixture) {
  return fixture.store.devices.map(row => ({ id: row.id, x: row.canvas_x, y: row.canvas_y, onCanvas: row.on_canvas }))
}
function payload(options: Partial<TransferOptions & { copyDisplayPrefs: boolean; copyViewport: boolean; copyAnnotations: boolean }> = {}, detail = sourceDetail()) {
  const effective = { partition: 'global' as const, mode: 'offset_right' as const, copyColors: true,
    copyDisplayPrefs: false, copyViewport: false, copyAnnotations: false, ...options }
  const source = makeTransferDevices(detail.positions.map(row => device(row.device_id, row.canvas_x, row.canvas_y, row.canvas_color)))
  const target = makeTransferDevices([device('t1', 10, 20), device('t2', 510, 80)])
  return { plan: buildLayoutTransfer(source, target, effective), sourceDetail: detail, options: effective }
}
function open(fixture: Fixture) {
  fixture.state.openLayoutTransfer()
  expect(fixture.state.layoutTransferVisible).toBe(true)
}
async function settle(fixture: Fixture) {
  await flushPromises()
  await fixture.state.flushPendingSaves()
  await flushPromises()
}
function historyKey(redo = false) {
  document.body.dispatchEvent(new KeyboardEvent('keydown', { key: 'z', ctrlKey: true, shiftKey: redo, bubbles: true, cancelable: true }))
}
function deferred<T>() {
  let resolve!: (value: T) => void
  const promise = new Promise<T>(done => { resolve = done })
  return { promise, resolve }
}
async function switchTransferContext(fixture: Fixture, change: string) {
  const restore = change.endsWith('-return')
  if (change.startsWith('view')) {
    const previous = fixture.store.activeCanvasLayoutId
    fixture.store.activeCanvasLayoutId = 'new-view'
    if (restore) fixture.store.activeCanvasLayoutId = previous
  }
  if (change.startsWith('filter')) {
    const previous = fixture.state.prefs.filter.pinnedHiddenIds
    fixture.state.prefs.filter.pinnedHiddenIds = ['s1', 't2']
    if (restore) fixture.state.prefs.filter.pinnedHiddenIds = previous
  }
  if (change.startsWith('inactive')) {
    fixture.active.value = false
    if (restore) {
      await nextTick()
      fixture.active.value = true
    }
  }
  if (change.startsWith('loading')) {
    fixture.store.loadingProject = true
    if (restore) fixture.store.loadingProject = false
  }
}
function installServerLedger(fixture: Fixture) {
  const annotations = new Map(fixture.store.annotations.map(row => [row.id, { ...row }]))
  const colors = new Map(fixture.store.devices.map(row => [row.id, row.canvas_color]))
  let sequence = 0
  vi.mocked(api.createAnnotation).mockImplementation(async (_pid, values) => {
    const created = { ...annotation('ledger-clone-' + ++sequence), ...values }
    annotations.set(created.id, created)
    return created
  })
  vi.mocked(api.deleteAnnotation).mockImplementation(async (_pid, id) => {
    annotations.delete(id)
    return { deleted: true } as any
  })
  vi.mocked(api.batchUpdateDeviceColors).mockImplementation(async (_pid, ids, color) => {
    for (const id of ids) colors.set(id, color)
    return { updated: ids.length } as any
  })
  return { annotations, colors }
}
function annotationContent(rows: Iterable<CanvasAnnotation>) {
  return [...rows].map(({ id, created_at, updated_at, ...values }) => values).sort((a, b) => a.title.localeCompare(b.title))
}
function assertNoWrites() {
  for (const method of ['patchPositions', 'saveCanvasPrefs', 'saveCanvasViewport', 'batchUpdateDeviceColors',
    'createAnnotation', 'deleteAnnotation', 'updateAnnotation', 'applyCanvasLayout', 'saveCanvasLayout',
    'updateCanvasLayout', 'deleteCanvasLayout', 'batchUpdateDevices', 'updateDevice', 'createLinks', 'updateLink', 'deleteLink'] as const) {
    expect(api[method], method).not.toHaveBeenCalled()
  }
}
beforeEach(() => {
  setActivePinia(createPinia())
  vi.resetAllMocks()
  vi.mocked(api.patchPositions).mockResolvedValue({ updated: 2 })
  vi.mocked(api.saveCanvasViewport).mockResolvedValue({ saved: true })
  vi.mocked(api.saveCanvasPrefs).mockResolvedValue({ saved: true })
  vi.mocked(api.batchUpdateDeviceColors).mockResolvedValue({ updated: 1 } as any)
  vi.mocked(api.deleteAnnotation).mockResolvedValue({ deleted: true } as any)
  vi.mocked(api.updateAnnotation).mockResolvedValue({} as any)
  localStorage.clear()
  setAuthSession({ enabled: false, authenticated: false })
  graphs.length = 0
  vi.stubGlobal('ResizeObserver', class { observe() {} disconnect() {} unobserve() {} })
  vi.spyOn(SVGElement.prototype, 'className', 'get').mockImplementation(function (this: SVGElement) {
    const element = this
    return { get baseVal() { return element.getAttribute('class') || '' },
      set baseVal(value: string) { element.setAttribute('class', value) },
      get animVal() { return element.getAttribute('class') || '' } }
  })
  // X6 clones SVGMatrix using for..in. Browser SVG IDL attributes are
  // enumerable; happy-dom class getters are not. Preserve the real matrix math.
  const matrixPrototype = Object.getPrototypeOf(document.createElementNS('http://www.w3.org/2000/svg', 'svg').createSVGMatrix())
  for (const key of ['a', 'b', 'c', 'd', 'e', 'f']) {
    vi.spyOn(matrixPrototype, key, 'get')
    Object.defineProperty(matrixPrototype, key, { ...Object.getOwnPropertyDescriptor(matrixPrototype, key), enumerable: true })
  }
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
    vi.restoreAllMocks()
    vi.unstubAllGlobals()
  }
})

describe('TopologyCanvas layout transfer with real X6 History', () => {
  it('previews only ghosts, then cancels with zero API writes or history', async () => {
    const fixture = await setup()
    const before = positions(fixture)
    const beforeAnnotations = JSON.stringify(fixture.store.annotations)
    open(fixture)
    fixture.state.renderTransferPreview(payload().plan)
    expect(fixture.graph.getNodes().filter(row => row.getData()?.isTransferGhost)).toHaveLength(2)
    expect(positions(fixture)).toEqual(before)
    expect(node(fixture.graph, 't1').getPosition()).toEqual({ x: 10, y: 20 })
    fixture.state.layoutTransferVisible = false
    await settle(fixture)
    expect(fixture.graph.getNodes().some(row => row.getData()?.isTransferGhost)).toBe(false)
    expect(JSON.stringify(fixture.store.annotations)).toBe(beforeAnnotations)
    expect(fixture.graph.canUndo()).toBe(false)
    assertNoWrites()
  })

  it.each(['filter', 'view', 'inactive', 'loading', 'project'] as const)('cancels preview and rejects stale Apply after %s changes', async change => {
    const fixture = await setup()
    const before = positions(fixture)
    const data = payload()
    open(fixture)
    fixture.state.renderTransferPreview(data.plan)
    if (change === 'filter') fixture.state.prefs.filter.pinnedHiddenIds = ['s1', 't2']
    if (change === 'view') fixture.store.activeCanvasLayoutId = 'other-view'
    if (change === 'inactive') fixture.active.value = false
    if (change === 'loading') fixture.store.loadingProject = true
    if (change === 'project') fixture.store.currentProject = { id: 'B', name: 'B', db_filename: 'B.ltopo' } as any
    await nextTick()
    expect(fixture.state.layoutTransferVisible).toBe(false)
    expect(fixture.graph.getNodes().some(row => row.getData()?.isTransferGhost)).toBe(false)
    await fixture.state.applyLayoutTransfer(data)
    await settle(fixture)
    expect(positions(fixture)).toEqual(before)
    expect(api.patchPositions).not.toHaveBeenCalled()
    expect(api.batchUpdateDeviceColors).not.toHaveBeenCalled()
    expect(api.createAnnotation).not.toHaveBeenCalled()
  })

  it('undoes and redoes coordinates, colors, display prefs, viewport and linked annotation clones in one step', async () => {
    const fixture = await setup()
    const { graph, state, store } = fixture
    graph.zoomTo(0.9)
    graph.translate(8, 9)
    expect(graph.zoom()).toBeCloseTo(0.9)
    expect(graph.translate()).toEqual({ tx: 8, ty: 9 })
    await settle(fixture)
    vi.clearAllMocks()
    const before = positions(fixture)
    const beforeColors = store.devices.map(row => row.canvas_color)
    const beforePrefs = JSON.parse(JSON.stringify(state.serializeCanvasPrefsPayload()))
    const beforeAnnotations = JSON.parse(JSON.stringify(store.annotations))
    const data = payload({ copyDisplayPrefs: true, copyViewport: true, copyAnnotations: true })
    const untouchedSource = JSON.stringify(data.sourceDetail)
    open(fixture)
    await state.applyLayoutTransfer(data)
    await settle(fixture)
    expect(state.prefs.nodeStyle).toBe('compact')
    expect(state.prefs.filter).toEqual(beforePrefs.filter)
    expect(state.prefs.gridMode).toBe('mesh')
    expect(graph.zoom()).toBeCloseTo(1.5)
    expect(graph.translate()).toEqual({ tx: 120, ty: 80 })
    for (const match of data.plan.matches) {
      expect(node(graph, match.targetId).getPosition()).toEqual({ x: match.x, y: match.y })
      expect(store.devices.find(row => row.id === match.targetId)?.canvas_color).toBe(match.color)
    }
    expect(store.annotations).toHaveLength(2)
    const match = data.plan.matches.find(row => row.sourceId === 's1')!
    expect(store.annotations.at(-1)).toMatchObject({ linked_device_id: match.targetId, x: 140 + match.x - 110, y: 80 + match.y - 120 })
    expect(JSON.stringify(data.sourceDetail)).toBe(untouchedSource)
    expect(positions(fixture).at(-1)).toEqual(before.at(-1))
    expect(graph.canUndo()).toBe(true)
    historyKey()
    await settle(fixture)
    expect(positions(fixture)).toEqual(before)
    expect(store.devices.map(row => row.canvas_color)).toEqual(beforeColors)
    expect(state.serializeCanvasPrefsPayload()).toEqual(beforePrefs)
    expect(graph.zoom()).toBeCloseTo(0.9)
    expect(graph.translate()).toEqual({ tx: 8, ty: 9 })
    expect(store.annotations).toEqual(beforeAnnotations)
    expect(graph.canUndo()).toBe(false)
    expect(graph.canRedo()).toBe(true)
    historyKey(true)
    await settle(fixture)
    expect(state.prefs.nodeStyle).toBe('compact')
    expect(graph.zoom()).toBeCloseTo(1.5)
    expect(store.annotations).toHaveLength(2)
    expect(store.annotations.at(-1)?.id).not.toBe('clone-1')
    expect(store.devices.find(row => row.id === 't1')?.canvas_x).toBe(data.plan.matches.find(row => row.targetId === 't1')!.x)
    expect(graph.canRedo()).toBe(false)
    expect(api.createAnnotation).toHaveBeenCalledTimes(2)
    expect(api.deleteAnnotation).toHaveBeenCalledExactlyOnceWith('A', 'clone-1')
    expect(api.updateCanvasLayout).not.toHaveBeenCalled()
    expect(api.saveCanvasLayout).not.toHaveBeenCalled()
    expect(api.applyCanvasLayout).not.toHaveBeenCalled()
    expect(api.createLinks).not.toHaveBeenCalled()
    expect(api.updateLink).not.toHaveBeenCalled()
    expect(api.deleteLink).not.toHaveBeenCalled()
    expect(api.batchUpdateDevices).not.toHaveBeenCalled()
    expect(api.updateDevice).not.toHaveBeenCalled()
  })

  it.each(['colors', 'display', 'viewport', 'annotations'] as const)('retains one undo and redo when copying only %s', async (kind) => {
    const fixture = await setup()
    const before = positions(fixture)
    const data = payload({ copyColors: kind === 'colors', copyDisplayPrefs: kind === 'display',
      copyViewport: kind === 'viewport', copyAnnotations: kind === 'annotations' })
    open(fixture)
    await fixture.state.applyLayoutTransfer(data)
    await settle(fixture)
    expect(positions(fixture)).not.toEqual(before)
    historyKey()
    await settle(fixture)
    expect(positions(fixture)).toEqual(before)
    expect(fixture.graph.canUndo()).toBe(false)
    expect(fixture.graph.canRedo()).toBe(true)
    historyKey(true)
    await settle(fixture)
    expect(positions(fixture)).not.toEqual(before)
    expect(fixture.graph.canRedo()).toBe(false)
    expect(fixture.graph.canUndo()).toBe(true)
  })

  it('honors all optional copy flags off while keeping coordinate undo atomic', async () => {
    const fixture = await setup()
    const before = positions(fixture)
    const colors = fixture.store.devices.map(row => row.canvas_color)
    const prefs = JSON.stringify(fixture.state.serializeCanvasPrefsPayload())
    const annotations = JSON.stringify(fixture.store.annotations)
    const beforeViewport = { ...fixture.graph.translate(), zoom: fixture.graph.zoom() }
    open(fixture)
    await fixture.state.applyLayoutTransfer(payload({ copyColors: false }))
    await settle(fixture)
    expect(positions(fixture)).not.toEqual(before)
    expect(fixture.store.devices.map(row => row.canvas_color)).toEqual(colors)
    expect(JSON.stringify(fixture.state.serializeCanvasPrefsPayload())).toBe(prefs)
    expect(JSON.stringify(fixture.store.annotations)).toBe(annotations)
    expect(api.batchUpdateDeviceColors).not.toHaveBeenCalled()
    expect(api.createAnnotation).not.toHaveBeenCalled()
    expect(api.saveCanvasPrefs).not.toHaveBeenCalled()
    const focusedViewport = { ...fixture.graph.translate(), zoom: fixture.graph.zoom() }
    expect(focusedViewport).not.toEqual(beforeViewport)
    historyKey()
    await settle(fixture)
    expect(positions(fixture)).toEqual(before)
    expect({ ...fixture.graph.translate(), zoom: fixture.graph.zoom() }).toEqual(beforeViewport)
    expect(fixture.graph.canUndo()).toBe(false)
    historyKey(true)
    await settle(fixture)
    expect({ ...fixture.graph.translate(), zoom: fixture.graph.zoom() }).toEqual(focusedViewport)
  })

  it('admits only one concurrent Apply while preparation is awaiting colors', async () => {
    const fixture = await setup()
    const pending = deferred<any>()
    vi.mocked(api.batchUpdateDeviceColors).mockImplementationOnce(() => pending.promise)
    open(fixture)
    const data = payload()
    const first = fixture.state.applyLayoutTransfer(data)
    await flushPromises()
    expect(api.batchUpdateDeviceColors).toHaveBeenCalledTimes(1)
    await fixture.state.applyLayoutTransfer(data)
    expect(api.batchUpdateDeviceColors).toHaveBeenCalledTimes(1)
    pending.resolve({ updated: 1 })
    await first
    await settle(fixture)
    expect(api.patchPositions).toHaveBeenCalledTimes(1)
    expect(api.batchUpdateDeviceColors).toHaveBeenCalledTimes(2)
    historyKey()
    await settle(fixture)
    expect(fixture.graph.canUndo()).toBe(false)
  })

  it.each(['colors', 'annotation'] as const)('cancels initial Apply after a same-project view switches away and back during %s preparation', async phase => {
    const fixture = await setup()
    const server = installServerLedger(fixture)
    const beforePositions = positions(fixture)
    const beforeColors = new Map(server.colors)
    const beforeAnnotations = [...server.annotations.values()]
    const pending = deferred<void>()
    if (phase === 'colors') {
      vi.mocked(api.batchUpdateDeviceColors).mockImplementationOnce(async (_pid, ids, color) => {
        await pending.promise
        for (const id of ids) server.colors.set(id, color)
        return { updated: ids.length } as any
      })
    } else {
      vi.mocked(api.createAnnotation).mockImplementationOnce(async (_pid, values) => {
        await pending.promise
        const created = { ...annotation('late-initial-clone'), ...values }
        server.annotations.set(created.id, created)
        return created
      })
    }
    const detail = sourceDetail()
    detail.annotations.push(annotation('second-linked', 's2'))
    open(fixture)
    const applying = fixture.state.applyLayoutTransfer(payload({ copyAnnotations: true, copyDisplayPrefs: true, copyViewport: true }, detail))
    await flushPromises()
    expect(phase === 'colors' ? api.batchUpdateDeviceColors : api.createAnnotation).toHaveBeenCalledTimes(1)
    await switchTransferContext(fixture, 'view-return')
    fixture.graph.zoomTo(2.25)
    fixture.graph.translate(700, 500)
    await nextTick()
    const nextViewport = { ...fixture.graph.translate(), zoom: fixture.graph.zoom() }
    const nextPrefs = JSON.parse(JSON.stringify(fixture.state.serializeCanvasPrefsPayload()))
    pending.resolve()
    await applying
    await settle(fixture)
    expect.soft(positions(fixture)).toEqual(beforePositions)
    expect.soft(new Map(fixture.store.devices.map(row => [row.id, row.canvas_color]))).toEqual(beforeColors)
    expect.soft(server.colors).toEqual(beforeColors)
    expect.soft([...server.annotations.values()]).toEqual(beforeAnnotations)
    expect.soft(fixture.store.annotations).toEqual(beforeAnnotations)
    expect.soft(fixture.state.serializeCanvasPrefsPayload()).toEqual(nextPrefs)
    expect.soft({ ...fixture.graph.translate(), zoom: fixture.graph.zoom() }).toEqual(nextViewport)
    expect.soft(api.createAnnotation).toHaveBeenCalledTimes(phase === 'colors' ? 0 : 1)
    expect.soft(api.deleteAnnotation).toHaveBeenCalledTimes(phase === 'colors' ? 0 : 1)
    if (phase === 'annotation') expect.soft(api.deleteAnnotation).toHaveBeenCalledWith('A', 'late-initial-clone')
    expect.soft(api.patchPositions).not.toHaveBeenCalled()
    expect.soft(fixture.graph.canUndo()).toBe(false)
    expect.soft(fixture.state.transferApplying).toBe(false)
  })

  it('rolls back prepared colors and created clones if a later clone fails before graph commit', async () => {
    const fixture = await setup()
    const before = positions(fixture)
    const colors = fixture.store.devices.map(row => row.canvas_color)
    const annotations = JSON.stringify(fixture.store.annotations)
    const detail = sourceDetail()
    detail.annotations.push(annotation('second-linked', 's2'))
    vi.mocked(api.createAnnotation).mockResolvedValueOnce({ ...annotation('prepared-clone', 't1') })
      .mockRejectedValueOnce(new Error('clone preparation failed'))
    open(fixture)
    await fixture.state.applyLayoutTransfer(payload({ copyAnnotations: true, copyDisplayPrefs: true, copyViewport: true }, detail))
    await settle(fixture)
    expect(positions(fixture)).toEqual(before)
    expect(fixture.store.devices.map(row => row.canvas_color)).toEqual(colors)
    expect(JSON.stringify(fixture.store.annotations)).toBe(annotations)
    expect(api.deleteAnnotation).toHaveBeenCalledExactlyOnceWith('A', 'prepared-clone')
    expect(api.batchUpdateDeviceColors).toHaveBeenCalledWith('A', ['t1'], '#11aa11')
    expect(api.batchUpdateDeviceColors).toHaveBeenCalledWith('A', ['t2'], '#22bb22')
    expect(api.patchPositions).not.toHaveBeenCalled()
    expect(api.saveCanvasPrefs).not.toHaveBeenCalled()
    expect(fixture.graph.canUndo()).toBe(false)
    expect(fixture.state.transferApplying).toBe(false)
  })

  it.each(['view', 'filter', 'inactive', 'loading', 'view-return', 'filter-return', 'inactive-return', 'loading-return'] as const)('does not apply stale undo prefs or viewport after same-project %s changes during its color request', async change => {
    const fixture = await setup()
    const data = payload({ copyAnnotations: true, copyDisplayPrefs: true, copyViewport: true })
    open(fixture)
    await fixture.state.applyLayoutTransfer(data)
    await settle(fixture)
    const pending = deferred<any>()
    vi.mocked(api.batchUpdateDeviceColors).mockImplementationOnce(() => pending.promise)
    historyKey()
    await flushPromises()
    await switchTransferContext(fixture, change)
    fixture.state.prefs.nodeStyle = 'compact'
    fixture.graph.zoomTo(2.25)
    fixture.graph.translate(700, 500)
    await nextTick()
    const nextViewport = { ...fixture.graph.translate(), zoom: fixture.graph.zoom() }
    const nextFilter = JSON.parse(JSON.stringify(fixture.state.prefs.filter))
    const nextAnnotations = JSON.parse(JSON.stringify(fixture.store.annotations))
    pending.resolve({ updated: 1 })
    await settle(fixture)
    expect.soft(fixture.state.prefs.nodeStyle).toBe('compact')
    expect.soft(fixture.state.prefs.filter).toEqual(nextFilter)
    expect.soft(fixture.store.annotations).toEqual(nextAnnotations)
    expect.soft({ ...fixture.graph.translate(), zoom: fixture.graph.zoom() }).toEqual(nextViewport)
    expect.soft(api.deleteAnnotation).not.toHaveBeenCalled()
  })

  it('cleans up newly created clones and restores server colors if the second redo clone fails', async () => {
    const fixture = await setup()
    const detail = sourceDetail()
    detail.annotations.push(annotation('second-linked', 's2'))
    open(fixture)
    await fixture.state.applyLayoutTransfer(payload({ copyAnnotations: true }, detail))
    await settle(fixture)
    historyKey()
    await settle(fixture)
    const beforeRedoPositions = positions(fixture)
    const beforeRedoColors = fixture.store.devices.map(row => row.canvas_color)
    const beforeRedoViewport = { ...fixture.graph.translate(), zoom: fixture.graph.zoom() }
    vi.clearAllMocks()
    vi.mocked(api.createAnnotation).mockResolvedValueOnce(annotation('redo-first', 't1'))
      .mockRejectedValueOnce(new Error('second redo clone failed'))
    historyKey(true)
    await settle(fixture)
    expect(api.createAnnotation).toHaveBeenCalledTimes(2)
    expect.soft(api.deleteAnnotation).toHaveBeenCalledWith('A', 'redo-first')
    expect.soft(api.batchUpdateDeviceColors).toHaveBeenCalledWith('A', ['t1'], '#11aa11')
    expect.soft(api.batchUpdateDeviceColors).toHaveBeenCalledWith('A', ['t2'], '#22bb22')
    expect.soft(fixture.store.annotations).toEqual([annotation('existing', 't2')])
    expect.soft(positions(fixture)).toEqual(beforeRedoPositions)
    expect.soft(fixture.store.devices.map(row => row.canvas_color)).toEqual(beforeRedoColors)
    expect.soft({ ...fixture.graph.translate(), zoom: fixture.graph.zoom() }).toEqual(beforeRedoViewport)
    expect.soft(fixture.graph.canUndo()).toBe(false)
    expect.soft(fixture.graph.canRedo()).toBe(true)
  })

  it('compensates a partial undo deletion with fresh server IDs and leaves the transaction retryable', async () => {
    const fixture = await setup()
    const ledger = installServerLedger(fixture)
    const originalPositions = positions(fixture)
    const originalColors = new Map(ledger.colors)
    const originalViewport = { ...fixture.graph.translate(), zoom: fixture.graph.zoom() }
    const detail = sourceDetail()
    detail.annotations.push(annotation('second-linked', 's2'))
    open(fixture)
    await fixture.state.applyLayoutTransfer(payload({ copyAnnotations: true, copyDisplayPrefs: true, copyViewport: true }, detail))
    await settle(fixture)
    const appliedPositions = positions(fixture)
    const appliedColors = new Map(ledger.colors)
    const appliedPrefs = fixture.state.serializeCanvasPrefsPayload()
    const appliedViewport = { ...fixture.graph.translate(), zoom: fixture.graph.zoom() }
    const appliedAnnotations = annotationContent(fixture.store.annotations)
    vi.clearAllMocks()
    vi.mocked(api.deleteAnnotation).mockImplementationOnce(async (_pid, id) => {
      ledger.annotations.delete(id)
      return { deleted: true } as any
    }).mockRejectedValueOnce(new Error('second undo deletion failed'))

    historyKey()
    await settle(fixture)
    expect(api.deleteAnnotation).toHaveBeenCalledTimes(2)
    expect.soft(api.createAnnotation).toHaveBeenCalledTimes(1)
    expect.soft(annotationContent(ledger.annotations.values())).toEqual(appliedAnnotations)
    expect.soft(annotationContent(fixture.store.annotations)).toEqual(appliedAnnotations)
    expect.soft(fixture.store.annotations.map(row => row.id).sort()).toEqual([...ledger.annotations.keys()].sort())
    expect.soft(ledger.colors).toEqual(appliedColors)
    expect.soft(fixture.store.devices.map(row => [row.id, row.canvas_color])).toEqual([...appliedColors])
    expect.soft(positions(fixture)).toEqual(appliedPositions)
    expect.soft(fixture.state.serializeCanvasPrefsPayload()).toEqual(appliedPrefs)
    expect.soft({ ...fixture.graph.translate(), zoom: fixture.graph.zoom() }).toEqual(appliedViewport)
    expect.soft(fixture.graph.canUndo()).toBe(true)
    expect.soft(fixture.graph.canRedo()).toBe(false)

    historyKey()
    await settle(fixture)
    expect.soft([...ledger.annotations.keys()]).toEqual(['existing'])
    expect.soft(fixture.store.annotations.map(row => row.id)).toEqual(['existing'])
    expect.soft(ledger.colors).toEqual(originalColors)
    expect.soft(positions(fixture)).toEqual(originalPositions)
    expect.soft({ ...fixture.graph.translate(), zoom: fixture.graph.zoom() }).toEqual(originalViewport)
    expect.soft(fixture.graph.canUndo()).toBe(false)
    expect.soft(fixture.graph.canRedo()).toBe(true)
  })

  it.each(['view', 'filter', 'inactive', 'loading', 'view-return', 'filter-return', 'inactive-return', 'loading-return'] as const)('cleans a late redo clone without overwriting the new same-project %s context', async change => {
    const fixture = await setup()
    const ledger = installServerLedger(fixture)
    const detail = sourceDetail()
    detail.annotations.push(annotation('second-linked', 's2'))
    open(fixture)
    await fixture.state.applyLayoutTransfer(payload({ copyAnnotations: true, copyDisplayPrefs: true, copyViewport: true }, detail))
    await settle(fixture)
    historyKey()
    await settle(fixture)
    vi.clearAllMocks()
    const pending = deferred<void>()
    vi.mocked(api.createAnnotation).mockImplementationOnce(async (_pid, values) => {
      await pending.promise
      const created = { ...annotation('late-redo-clone'), ...values }
      ledger.annotations.set(created.id, created)
      return created
    })
    historyKey(true)
    await flushPromises()
    expect(api.createAnnotation).toHaveBeenCalledTimes(1)
    await switchTransferContext(fixture, change)
    fixture.state.prefs.nodeStyle = 'compact'
    fixture.graph.zoomTo(2.25)
    fixture.graph.translate(700, 500)
    await nextTick()
    const nextPrefs = fixture.state.serializeCanvasPrefsPayload()
    const nextAnnotations = JSON.parse(JSON.stringify(fixture.store.annotations))
    const nextViewport = { ...fixture.graph.translate(), zoom: fixture.graph.zoom() }
    pending.resolve()
    await settle(fixture)
    expect.soft(api.createAnnotation).toHaveBeenCalledTimes(1)
    expect.soft(api.deleteAnnotation).toHaveBeenCalledExactlyOnceWith('A', 'late-redo-clone')
    expect.soft([...ledger.annotations.keys()]).toEqual(['existing'])
    expect.soft(fixture.store.annotations).toEqual(nextAnnotations)
    expect.soft(fixture.state.serializeCanvasPrefsPayload()).toEqual(nextPrefs)
    expect.soft({ ...fixture.graph.translate(), zoom: fixture.graph.zoom() }).toEqual(nextViewport)
  })

  it('serializes rapid keyboard undo redo undo effects and keeps later redo functional', async () => {
    const fixture = await setup()
    const ledger = installServerLedger(fixture)
    const originalPositions = positions(fixture)
    const originalColors = new Map(ledger.colors)
    const originalViewport = { ...fixture.graph.translate(), zoom: fixture.graph.zoom() }
    const detail = sourceDetail()
    detail.annotations.push(annotation('second-linked', 's2'))
    open(fixture)
    await fixture.state.applyLayoutTransfer(payload({ copyAnnotations: true, copyDisplayPrefs: true, copyViewport: true }, detail))
    await settle(fixture)
    const appliedPositions = positions(fixture)
    const appliedColors = new Map(ledger.colors)
    const appliedAnnotations = annotationContent(fixture.store.annotations)
    vi.clearAllMocks()
    const pending = deferred<any>()
    vi.mocked(api.batchUpdateDeviceColors).mockImplementationOnce(async (_pid, ids, color) => {
      await pending.promise
      for (const id of ids) ledger.colors.set(id, color)
      return { updated: ids.length } as any
    })
    historyKey()
    await flushPromises()
    expect(api.batchUpdateDeviceColors).toHaveBeenCalledTimes(1)
    historyKey(true)
    historyKey()
    await flushPromises()
    expect(api.batchUpdateDeviceColors).toHaveBeenCalledTimes(1)
    expect(api.createAnnotation).not.toHaveBeenCalled()
    expect(api.deleteAnnotation).not.toHaveBeenCalled()
    pending.resolve({ updated: 1 })
    await settle(fixture)
    expect.soft(positions(fixture)).toEqual(originalPositions)
    expect.soft(ledger.colors).toEqual(originalColors)
    expect.soft(fixture.store.devices.map(row => [row.id, row.canvas_color])).toEqual([...originalColors])
    expect.soft([...ledger.annotations.keys()]).toEqual(['existing'])
    expect.soft(fixture.store.annotations.map(row => row.id)).toEqual(['existing'])
    expect.soft({ ...fixture.graph.translate(), zoom: fixture.graph.zoom() }).toEqual(originalViewport)
    expect.soft(fixture.state.prefs.nodeStyle).toBe('card')
    expect.soft(fixture.graph.canUndo()).toBe(false)
    expect.soft(fixture.graph.canRedo()).toBe(true)
    expect.soft(api.createAnnotation).toHaveBeenCalledTimes(2)
    expect.soft(api.deleteAnnotation).toHaveBeenCalledTimes(4)
    expect.soft(new Set(vi.mocked(api.deleteAnnotation).mock.calls.map(([, id]) => id)).size).toBe(4)

    historyKey(true)
    await settle(fixture)
    expect.soft(positions(fixture)).toEqual(appliedPositions)
    expect.soft(ledger.colors).toEqual(appliedColors)
    expect.soft(annotationContent(ledger.annotations.values())).toEqual(appliedAnnotations)
    expect.soft(annotationContent(fixture.store.annotations)).toEqual(appliedAnnotations)
    expect.soft(fixture.store.annotations.map(row => row.id).sort()).toEqual([...ledger.annotations.keys()].sort())
    expect.soft(fixture.state.prefs.nodeStyle).toBe('compact')
    expect.soft(fixture.graph.canUndo()).toBe(true)
    expect.soft(fixture.graph.canRedo()).toBe(false)
  })

  it('rolls back preparation if the target view changes during the colors request', async () => {
    const fixture = await setup()
    const before = positions(fixture)
    const colors = fixture.store.devices.map(row => row.canvas_color)
    const pending = deferred<any>()
    vi.mocked(api.batchUpdateDeviceColors).mockImplementationOnce(() => pending.promise)
    open(fixture)
    const applying = fixture.state.applyLayoutTransfer(payload({ copyAnnotations: true }))
    await flushPromises()
    fixture.store.activeCanvasLayoutId = 'new-view'
    await nextTick()
    pending.resolve({ updated: 1 })
    await applying
    await settle(fixture)
    expect(positions(fixture)).toEqual(before)
    expect(fixture.store.devices.map(row => row.canvas_color)).toEqual(colors)
    expect(api.createAnnotation).not.toHaveBeenCalled()
    expect(api.patchPositions).not.toHaveBeenCalled()
    expect(api.batchUpdateDeviceColors).toHaveBeenCalledWith('A', ['t1'], '#11aa11')
    expect(api.batchUpdateDeviceColors).toHaveBeenCalledWith('A', ['t2'], '#22bb22')
    expect(fixture.state.transferApplying).toBe(false)
    expect(fixture.graph.canUndo()).toBe(false)
  })
})
