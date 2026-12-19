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
  const coordinates = new Map(fixture.store.devices.map(row => [row.id, { x: row.canvas_x, y: row.canvas_y }]))
  const canvasState = { prefs: fixture.state.serializeCanvasPrefsPayload(), viewport: { ...fixture.graph.translate(), zoom: fixture.graph.zoom() } }
  vi.mocked(api.patchPositions).mockImplementation(async (_pid, patches) => {
    for (const patch of patches) coordinates.set(patch.id, { x: patch.canvas_x, y: patch.canvas_y })
    return { updated: patches.length }
  })
  vi.mocked(api.saveCanvasPrefs).mockImplementation(async (_pid, prefs) => { canvasState.prefs = prefs; return { saved: true } })
  vi.mocked(api.saveCanvasViewport).mockImplementation(async (_pid, viewport) => { canvasState.viewport = viewport; return { saved: true } })
  vi.mocked(api.updateAnnotation).mockImplementation(async (_pid, id, patch) => {
    const updated = { ...annotations.get(id)!, ...patch }
    annotations.set(id, updated)
    return { ...updated }
  })
  let sequence = 0
  vi.mocked(api.createAnnotation).mockImplementation(async (_pid, values) => {
    const created = { ...annotation('ledger-clone-' + ++sequence), ...values }
    annotations.set(created.id, { ...created })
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
  return { annotations, colors, coordinates, canvasState }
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
  vi.spyOn(HTMLCanvasElement.prototype, 'getContext').mockImplementation((kind) => kind === '2d'
    ? ({ font: '', measureText: (text: string) => ({ width: String(text).length * 8 }) } as any)
    : null)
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
describe('TopologyCanvas transfer failure regressions with real X6 History', () => {
  it('remaps clone movement through repeated transfer undo/redo and a compensated partial deletion', async () => {
    const fixture = await setup()
    const ledger = installServerLedger(fixture)
    const detail = sourceDetail()
    detail.annotations.push(annotation('second-linked', 's2'))
    open(fixture)
    await fixture.state.applyLayoutTransfer(payload({ copyAnnotations: true }, detail))
    await settle(fixture)
    const clone = fixture.store.annotations.find(a => a.id !== 'existing')!
    const initial = { x: clone.x, y: clone.y }
    const moved = { x: clone.x + 88, y: clone.y + 44 }
    fixture.graph.batchUpdate('outer-move', () => fixture.graph.batchUpdate('inner-move', () => {
      node(fixture.graph, 'ann_node_' + clone.id).position(moved.x, moved.y)
    }))
    fixture.state.commitDirtyMovedNodes(true)
    await settle(fixture)
    for (let round = 0; round < 3; round++) {
      historyKey()
      await settle(fixture)
      expect(fixture.store.annotations.find(a => a.title === clone.title)).toMatchObject(initial)
      if (round === 1) {
        const existingDelete = vi.mocked(api.deleteAnnotation).getMockImplementation()!
        vi.mocked(api.deleteAnnotation).mockImplementationOnce(existingDelete).mockRejectedValueOnce(new Error('partial deletion'))
        historyKey()
        await settle(fixture)
        expect(fixture.store.annotations.map(a => a.id).sort()).toEqual([...ledger.annotations.keys()].sort())
        expect(fixture.graph.canUndo()).toBe(true)
        expect(fixture.graph.canRedo()).toBe(true)
      }
      historyKey()
      await settle(fixture)
      expect(fixture.store.annotations).toHaveLength(1)
      historyKey(true)
      await settle(fixture)
      const replacement = fixture.store.annotations.find(a => a.title === clone.title)!
      expect(replacement.id).not.toBe(clone.id)
      historyKey(true)
      await settle(fixture)
      expect(fixture.store.annotations.find(a => a.id === replacement.id)).toMatchObject(moved)
      expect(node(fixture.graph, 'ann_node_' + replacement.id).getPosition()).toEqual(moved)
      expect(fixture.state.canUndo).toBe(true)
      expect(fixture.state.canRedo).toBe(false)
    }
  })

  it.each([['undo', 't1'], ['undo', 's1'], ['redo', 't1'], ['redo', 's1']] as const)('compensates exact %s transaction while retaining pending moves on %s', async (direction, movedId) => {
      const fixture = await setup()
      fixture.state.prefs.filter.pinnedHiddenIds = []
      await nextTick()
      await settle(fixture)
      const ledger = installServerLedger(fixture)
      const before = positions(fixture)
      open(fixture)
      await fixture.state.applyLayoutTransfer(payload())
      await settle(fixture)
      const applied = positions(fixture)
      if (direction === 'redo') { historyKey(); await settle(fixture) }
      const baseline = direction === 'undo' ? applied : before
      const colors = new Map(ledger.colors)
      let reject!: (error: Error) => void
      const pending = new Promise<any>((_resolve, fail) => { reject = fail })
      vi.mocked(api.batchUpdateDeviceColors).mockImplementationOnce(() => pending)
      const colorCalls = vi.mocked(api.batchUpdateDeviceColors).mock.calls.length
      historyKey(direction === 'redo')
      await flushPromises()
      node(fixture.graph, movedId).position(50, 60)
      fixture.state.commitDirtyMovedNodes(true)
      await settle(fixture)
      node(fixture.graph, movedId).position(70, 80)
      fixture.state.commitDirtyMovedNodes(true)
      await settle(fixture)
      reject(new Error('pending ' + direction + ' failure'))
      await settle(fixture)
      expect(node(fixture.graph, movedId).getPosition()).toEqual({ x: 70, y: 80 })
      expect(positions(fixture).find(d => d.id === 't2')).toEqual(baseline.find(d => d.id === 't2'))
      expect(new Map(fixture.store.devices.map(d => [d.id, d.canvas_color]))).toEqual(colors)
      expect(ledger.colors).toEqual(colors)
      // One failed call plus two rollback color groups: no recursive effect replay.
      expect(api.batchUpdateDeviceColors).toHaveBeenCalledTimes(colorCalls + 3)
      expect(fixture.state.canUndo).toBe(fixture.graph.canUndo())
      expect(fixture.state.canRedo).toBe(fixture.graph.canRedo())
      historyKey()
      await settle(fixture)
      expect(node(fixture.graph, movedId).getPosition()).toEqual({ x: 50, y: 60 })
      historyKey()
      await settle(fixture)
      const original = baseline.find(d => d.id === movedId)!
      expect(node(fixture.graph, movedId).getPosition()).toEqual({ x: original.x, y: original.y })
      expect(fixture.graph.canUndo()).toBe(direction === 'undo')
      if (direction === 'undo') {
        historyKey()
        await settle(fixture)
        expect(positions(fixture)).toEqual(before)
      }
  })

  it.each(['coordinates', 'preferences', 'viewport'] as const)('compensates the entire initial apply if %s persistence fails', async failing => {
    const fixture = await setup()
    const ledger = installServerLedger(fixture)
    const before = positions(fixture)
    const beforeColors = new Map(ledger.colors)
    const beforeAnnotations = [...ledger.annotations.values()]
    const beforePrefs = fixture.state.serializeCanvasPrefsPayload()
    const beforeViewport = { ...fixture.graph.translate(), zoom: fixture.graph.zoom() }
    const method = failing === 'coordinates' ? api.patchPositions : failing === 'preferences' ? api.saveCanvasPrefs : api.saveCanvasViewport
    vi.mocked(method).mockRejectedValueOnce(new Error('initial ' + failing + ' failure'))
    open(fixture)
    await fixture.state.applyLayoutTransfer(payload({ copyAnnotations: true, copyDisplayPrefs: true, copyViewport: true }))
    await settle(fixture)
    expect(positions(fixture)).toEqual(before)
    expect(ledger.colors).toEqual(beforeColors)
    expect([...ledger.annotations.values()]).toEqual(beforeAnnotations)
    expect(fixture.store.annotations).toEqual(beforeAnnotations)
    expect(fixture.state.serializeCanvasPrefsPayload()).toEqual(beforePrefs)
    expect({ ...fixture.graph.translate(), zoom: fixture.graph.zoom() }).toEqual(beforeViewport)
    expect(fixture.graph.canUndo()).toBe(false)
    expect(fixture.graph.canRedo()).toBe(false)
    expect(fixture.state.canUndo).toBe(false)
    expect(fixture.state.canRedo).toBe(false)
    expect(fixture.state.transferApplying).toBe(false)
    expect(api.saveCanvasPrefs).toHaveBeenLastCalledWith('A', beforePrefs)
    expect(api.saveCanvasViewport).toHaveBeenLastCalledWith('A', beforeViewport)
    expect(ledger.canvasState.prefs).toEqual(beforePrefs)
    expect(ledger.canvasState.viewport).toEqual(beforeViewport)
    expect(ledger.coordinates).toEqual(new Map(before.map(row => [row.id, { x: row.x, y: row.y }])))
  })

  it('invalidates native history for a physical change queued after an in-place preference update', async () => {
    const fixture = await setup()
    node(fixture.graph, 't1').position(35, 45)
    fixture.state.commitDirtyMovedNodes(true)
    await settle(fixture)
    expect(fixture.graph.canUndo()).toBe(true)
    fixture.state.prefs.gridMode = 'mesh'
    fixture.store.devices.push(device('added', 800, 300))
    await settle(fixture)
    expect(node(fixture.graph, 'added').getPosition()).toEqual({ x: 800, y: 300 })
    expect(fixture.graph.canUndo()).toBe(false)
    expect(fixture.graph.canRedo()).toBe(false)
  })

  it('retains a newer collapse effect, pending move, display preference and viewport when initial flush fails', async () => {
    const fixture = await setup()
    const ledger = installServerLedger(fixture)
    const before = positions(fixture)
    const beforePrefs = fixture.state.serializeCanvasPrefsPayload()
    let reject!: (error: Error) => void
    const pending = new Promise<any>((_resolve, fail) => { reject = fail })
    vi.mocked(api.patchPositions).mockImplementationOnce(() => pending)
    open(fixture)
    const applying = fixture.state.applyLayoutTransfer(payload({ copyAnnotations: true, copyDisplayPrefs: true, copyViewport: true }))
    await vi.waitFor(() => expect(api.patchPositions).toHaveBeenCalledTimes(1))
    node(fixture.graph, 't1').position(70, 80)
    fixture.state.commitDirtyMovedNodes(true)
    const frameKey = fixture.state.currentVisualFrames().find((frame: any) => frame.kind === 'room').key
    fixture.state.setCollapsedFrames([frameKey])
    fixture.state.prefs.showMiniMap = false
    fixture.graph.zoomTo(2)
    fixture.graph.translate(700, 500)
    await flushPromises()
    reject(new Error('initial late patch failed'))
    await applying
    await settle(fixture)
    expect(node(fixture.graph, 't1').getPosition()).toEqual({ x: 70, y: 80 })
    expect(fixture.state.prefs.collapsedFrameKeys).toEqual([frameKey])
    expect(fixture.state.prefs.showMiniMap).toBe(false)
    expect(fixture.state.prefs.nodeStyle).toBe(beforePrefs.nodeStyle)
    expect(fixture.state.prefs.gridMode).toBe(beforePrefs.gridMode)
    expect({ ...fixture.graph.translate(), zoom: fixture.graph.zoom() }).toEqual({ tx: 700, ty: 500, zoom: 2 })
    expect(ledger.coordinates.get('t1')).toEqual({ x: 70, y: 80 })
    expect(ledger.canvasState.prefs.collapsedFrameKeys).toEqual([frameKey])
    expect(ledger.canvasState.viewport).toEqual({ tx: 700, ty: 500, zoom: 2 })
    expect(fixture.store.annotations.map(row => row.id)).toEqual(['existing'])
    expect(fixture.graph.canUndo()).toBe(true)
    historyKey()
    await settle(fixture)
    expect(fixture.state.prefs.collapsedFrameKeys).toEqual([])
    expect(node(fixture.graph, 't1').getPosition()).toEqual({ x: 70, y: 80 })
    historyKey()
    await settle(fixture)
    const original = before.find(row => row.id === 't1')!
    expect(node(fixture.graph, 't1').getPosition()).toEqual({ x: original.x, y: original.y })
    expect(fixture.graph.canUndo()).toBe(false)
    expect(fixture.graph.canRedo()).toBe(true)
    historyKey(true)
    await settle(fixture)
    expect(node(fixture.graph, 't1').getPosition()).toEqual({ x: 70, y: 80 })
    historyKey(true)
    await settle(fixture)
    expect(fixture.state.prefs.collapsedFrameKeys).toEqual([frameKey])
  })
})

