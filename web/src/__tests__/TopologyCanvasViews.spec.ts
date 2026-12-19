import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, nextTick, ref } from 'vue'
import { NDialogProvider, NMessageProvider, NNotificationProvider } from 'naive-ui'
import TopologyCanvas from '@/components/TopologyCanvas.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import { setAuthSession } from '@/api/auth_session'
import type { CanvasAnnotation, ProjectDevice } from '@/types/models'
import { canvasTagRowLayout, computeNodeTotalBounds, DEFAULT_CANVAS_PREFS, measureCanvasTextWidth } from '@/utils/canvas_theme'

const { mockDialogWarning, mockMessage } = vi.hoisted(() => ({
  mockDialogWarning: vi.fn(),
  mockMessage: { success: vi.fn(), info: vi.fn(), warning: vi.fn(), error: vi.fn() }
}))
vi.mock('naive-ui', async (original) => ({
  ...await original<typeof import('naive-ui')>(),
  useDialog: () => ({ warning: mockDialogWarning }),
  useMessage: () => mockMessage
}))
const mockGraphInstances: any[] = []
const mockResizeCallbacks: ResizeObserverCallback[] = []

vi.mock('@antv/x6', async (original) => {
  const actual = await original<typeof import('@antv/x6')>()
  // Keep the model semantics used by routing/history; only DOM rendering is mocked.
  function writePath(target: any, path: string | string[], value: unknown) {
    const keys = Array.isArray(path) ? path : path.split('/')
    let owner = target
    for (const key of keys.slice(0, -1)) owner = owner[key] ||= {}
    owner[keys[keys.length - 1]!] = value
  }
  class MockGraph {
    static registerNode = vi.fn((...args: Parameters<typeof actual.Graph.registerNode>) => actual.Graph.registerNode(...args))
    opts: any
    handlers: Record<string, Function[]> = {}
    nodesById = new Map<string, any>()
    edgesById = new Map<string, any>()
    resize = vi.fn()
    use = vi.fn()
    dispose = vi.fn()
    clearCells = vi.fn(() => {
      this.nodesById.clear()
      this.edgesById.clear()
    })
    resetCells = vi.fn(() => {
      this.nodesById.clear()
      this.edgesById.clear()
    })
    batchUpdate = vi.fn((_name: string, fn: Function) => fn())
    renderer = { requestViewUpdate: vi.fn() }
    addNode = vi.fn((cfg: any) => {
      let curX = cfg?.x ?? 0
      let curY = cfg?.y ?? 0
      let curW = cfg?.width ?? 68
      let curH = cfg?.height ?? 50
      let ports: any[] = Array.isArray(cfg?.ports?.items) ? [...cfg.ports.items] : []
      cfg.ports = { ...cfg.ports, items: ports }
      cfg.attrs ||= {}
      const node = {
        id: cfg?.id || 'n1',
        cfg,
        isNode: () => true,
        isEdge: () => false,
        isVisible: () => cfg.visible !== false,
        show: vi.fn(() => { cfg.visible = true }),
        hide: vi.fn(() => { cfg.visible = false }),
        getPropByPath: vi.fn((path: string | string[]) => {
          const keys = Array.isArray(path) ? path : path.split('/')
          let cur: any = cfg
          for (const key of keys) cur = cur?.[key]
          return cur
        }),
        setPropByPath: vi.fn((path: string | string[], value: unknown) => {
          writePath(cfg, path, value)
          ports = cfg.ports.items
        }),
        setPortProp: vi.fn((id: string, path: string | string[], value: unknown) => {
          const port = ports.find((item) => item.id === id)
          if (port) writePath(port, path, value)
        }),
        getData: () => cfg?.data || {},
        getZIndex: () => cfg?.zIndex ?? 0,
        getPosition: () => ({ x: curX, y: curY }),
        getSize: () => ({ width: curW, height: curH }),
        getBBox: () => ({
          x: curX,
          y: curY,
          width: curW,
          height: curH,
          center: { x: curX + curW / 2, y: curY + curH / 2 }
        }),
        attr: vi.fn((path: string, value: unknown) => {
          const [selector, name] = path.split('/')
          if (name) cfg.attrs[selector] = { ...cfg.attrs[selector], [name]: value }
        }),
        setAttrs: vi.fn((patch: Record<string, any>) => {
          for (const [selector, attrs] of Object.entries(patch)) cfg.attrs[selector] = { ...cfg.attrs[selector], ...attrs }
        }),
        resize: vi.fn((w: number, h: number) => {
          curW = w
          curH = h
        }),
        position: vi.fn((x?: number, y?: number) => {
          if (x === undefined) return { x: curX, y: curY }
          curX = x
          curY = y ?? curY
          return node
        }),
        setData: vi.fn((data: any, options?: { overwrite?: boolean }) => {
          cfg.data = options?.overwrite ? { ...data } : { ...cfg.data, ...data }
        }),
        getPorts: vi.fn(() => ports),
        addPorts: vi.fn((items: any[]) => {
          ports.push(...items)
          return node
        }),
        portProp: vi.fn()
      }
      this.nodesById.set(node.id, node)
      return node
    })
    removeNode = vi.fn((cell: any) => {
      const id = typeof cell === 'string' ? cell : cell?.id
      if (id) this.nodesById.delete(id)
    })
    addEdge = vi.fn((cfg: any) => {
      let curZIndex = cfg?.zIndex ?? 0
      const edge = {
        id: cfg?.id || 'e1',
        cfg,
        isNode: () => false,
        isEdge: () => true,
        isVisible: () => cfg.visible !== false,
        show: vi.fn(() => { cfg.visible = true }),
        hide: vi.fn(() => { cfg.visible = false }),
        getZIndex: () => curZIndex,
        setZIndex: vi.fn((z: number) => {
          curZIndex = z
          cfg.zIndex = z
        }),
        getSource: () => typeof cfg.source === 'string' ? { cell: cfg.source } : cfg.source,
        getTarget: () => typeof cfg.target === 'string' ? { cell: cfg.target } : cfg.target,
        getSourceCellId: () => typeof cfg.source === 'string' ? cfg.source : cfg.source?.cell,
        getTargetCellId: () => typeof cfg.target === 'string' ? cfg.target : cfg.target?.cell,
        getSourcePortId: () => cfg.source?.port,
        getTargetPortId: () => cfg.target?.port,
        setSource: vi.fn((value: any) => { cfg.source = value }),
        setTarget: vi.fn((value: any) => { cfg.target = value }),
        getVertices: () => cfg.vertices || [],
        setVertices: vi.fn((value: any[]) => { cfg.vertices = value }),
        getRouter: () => cfg.router,
        setRouter: vi.fn((value: any) => { cfg.router = value }),
        getConnector: () => cfg.connector,
        setConnector: vi.fn((value: any) => { cfg.connector = value }),
        getLabels: () => cfg.labels || [],
        getBBox: () => {
          const points = [this.terminalPoint(cfg.source), ...(cfg.vertices || []), this.terminalPoint(cfg.target)]
          const x = Math.min(...points.map((point) => point.x)), y = Math.min(...points.map((point) => point.y))
          return { x, y, width: Math.max(...points.map((point) => point.x)) - x, height: Math.max(...points.map((point) => point.y)) - y }
        },
        getData: () => cfg?.data || {},
        attr: vi.fn(),
        setAttrs: vi.fn(),
        setLabels: vi.fn((value: any[]) => { cfg.labels = value })
      }
      this.edgesById.set(edge.id, edge)
      return edge
    })
    getNodes = vi.fn(() => Array.from(this.nodesById.values()))
    getEdges = vi.fn(() => Array.from(this.edgesById.values()))
    getCells = vi.fn(() => [...this.nodesById.values(), ...this.edgesById.values()])
    getConnectedEdges = vi.fn((node: any) => this.getEdges().filter((edge) => edge.getSourceCellId() === node.id || edge.getTargetCellId() === node.id))
    getCellById = vi.fn((id: string) => this.nodesById.get(id) || this.edgesById.get(id) || null)
    terminalPoint = (terminal: any) => {
      if (terminal && Number.isFinite(terminal.x) && Number.isFinite(terminal.y)) return { x: terminal.x, y: terminal.y }
      const cell = this.nodesById.get(typeof terminal === 'string' ? terminal : terminal?.cell)
      if (!cell) return { x: 0, y: 0 }
      const position = cell.getPosition(), size = cell.getSize()
      const port = cell.getPorts().find((entry: any) => entry.id === terminal?.port)
      return { x: position.x + (port?.args?.x ?? size.width / 2), y: position.y + (port?.args?.y ?? size.height / 2) }
    }
    findViewByCell = vi.fn((cell: any) => {
      if (typeof cell === 'string') cell = this.getCellById(cell)
      if (!cell) return null
      return { cell, getFlag: vi.fn(() => 1), getBBox: () => cell.getBBox(), sourcePoint: this.terminalPoint(cell.cfg.source),
        targetPoint: this.terminalPoint(cell.cfg.target), routePoints: cell.cfg.vertices || [] }
    })
    enablePanning = vi.fn()
    disablePanning = vi.fn()
    enableRubberband = vi.fn()
    disableRubberband = vi.fn()
    enableSelection = vi.fn()
    disableSelection = vi.fn()
    enableSelectionMovable = vi.fn()
    disableSelectionMovable = vi.fn()
    cleanSelection = vi.fn()
    select = vi.fn()
    resetSelection = vi.fn()
    cleanHistory = vi.fn()
    canUndo = vi.fn(() => true)
    canRedo = vi.fn(() => false)
    undo = vi.fn()
    redo = vi.fn()
    translate = vi.fn(() => ({ tx: 0, ty: 0 }))
    zoom = vi.fn(() => 1)
    zoomTo = vi.fn()
    zoomToRect = vi.fn()
    getContentBBox = vi.fn(() => {
      const boxes = [...this.nodesById.values()].map((node) => node.getBBox())
      const x = Math.min(...boxes.map((box) => box.x))
      const y = Math.min(...boxes.map((box) => box.y))
      return { x, y, width: Math.max(...boxes.map((box) => box.x + box.width)) - x, height: Math.max(...boxes.map((box) => box.y + box.height)) - y }
    })
    graphToLocal = vi.fn((box: any) => box)
    toSVG = vi.fn((callback: (svg: string) => void, _options: any) => callback('<svg/>'))
    toPNG = vi.fn((callback: (uri: string) => void, _options: any) => callback('data:image/png;base64,test'))
    clientToLocal = vi.fn(({ x, y }: { x: number; y: number }) => ({ x, y }))
    localToGraph = vi.fn((x: number, y: number) => ({ x, y }))
    centerPoint = vi.fn()
    centerCell = vi.fn()
    drawBackground = vi.fn()
    drawGrid = vi.fn()
    showGrid = vi.fn()
    hideGrid = vi.fn()
    on = vi.fn((evt: string, fn: Function) => {
      if (!this.handlers[evt]) this.handlers[evt] = []
      this.handlers[evt].push(fn)
    })
    emitMock(evt: string, payload: any) {
      for (const fn of this.handlers[evt] || []) fn(payload)
    }
    constructor(opts: any) {
      this.opts = opts
      mockGraphInstances.push(this)
    }
  }
  return { ...actual, Graph: MockGraph }
})

vi.mock('@antv/x6-plugin-export', () => ({ Export: class {} }))
vi.mock('@antv/x6-plugin-snapline', () => ({ Snapline: class {} }))
vi.mock('@antv/x6-plugin-history', () => ({ History: class {} }))
vi.mock('@antv/x6-plugin-selection', () => ({ Selection: class {} }))

vi.mock('@/utils/fe_logger', () => ({ feLogger: { info: vi.fn(), error: vi.fn() } }))

vi.mock('@/api/client', async (original) => ({
  ...await original<typeof import('@/api/client')>(),
  CLIENT_ID: 'test-client',
  api: {
    cloneDevice: vi.fn(),
    deleteLink: vi.fn().mockResolvedValue({ deleted: true }),
    batchDeleteLinks: vi.fn().mockResolvedValue({ deleted_link_count: 1 }),
    getSystemInfo: vi.fn(),
    getProject: vi.fn(),
    updateAnnotation: vi.fn(),
    listProjects: vi.fn(),
    getProjectSnapshot: vi.fn().mockResolvedValue({ devices: [], links: [], racks: [] }),
    patchPositions: vi.fn().mockResolvedValue({ updated: 1 }),
    saveCanvasViewport: vi.fn().mockResolvedValue({ saved: true }),
    saveCanvasPrefs: vi.fn().mockResolvedValue({ saved: true }),
    getCanvasState: vi.fn().mockResolvedValue({ viewport: null, annotations: [], layouts: [], active_layout_id: '' }),
    saveCanvasLayout: vi.fn(),
    updateCanvasLayout: vi.fn(),
    reorderCanvasLayouts: vi.fn(),
    applyCanvasLayout: vi.fn(),
    deleteCanvasLayout: vi.fn(),
    clearActiveCanvasLayout: vi.fn().mockResolvedValue({ cleared: true }),
    batchUpdateDevices: vi.fn().mockResolvedValue({ updated: 1 }),
    listDevices: vi.fn().mockResolvedValue([]),
    listDeviceInterfaces: vi.fn().mockResolvedValue([])
  }
}))

function makeDevice(id: string, hostname: string, x = 120, y = 120): ProjectDevice {
  return {
    id,
    hostname,
    template_id: 'tpl_1',
    vendor: 'Huawei',
    category: 'Switch',
    form_factor: 'fixed',
    model: 'CE6881',
    role: '核心交换机',
    tier: '核心',
    status: 'new',
    serial_no: '',
    region: '',
    room: '',
    cabinet: '',
    u_start: null,
    u_height: 1,
    u_range_text: '',
    power_w: 100,
    weight_kg: 5,
    mgmt_ip: '',
    chassis_ready: true,
    on_canvas: true,
    canvas_x: x,
    canvas_y: y,
    canvas_color: '',
    remark: '',
    total_ports: 48,
    used_ports: 0,
    cards_summary: '',
    chassis_cards: [],
    lpu_slots: [],
    u_conflict: false,
    u_conflict_detail: '',
    created_at: '',
    updated_at: ''
  }
}

function deferred<T = any>() {
  let resolve!: (value: T) => void
  let reject!: (reason: unknown) => void
  const promise = new Promise<T>((res, rej) => { resolve = res; reject = rej })
  return { promise, resolve, reject }
}

function makeAnnotation(id: string, x = 10, y = 20): CanvasAnnotation {
  return {
    id, kind: 'text', title: id, content: '', x, y, width: 140, height: 60,
    bg_color: '', border_color: '', text_color: '', linked_device_id: '', link_label: '',
    z_index: 1, created_at: '', updated_at: ''
  }
}

const layout = (id: string) => ({ id, name: id, description: '', device_count: 1, created_at: '', updated_at: '' })

function showProject(id: string, savedPrefs: Record<string, any> | null = null) {
  const store = useWorkspaceStore()
  store.currentProject = { id, name: id, db_filename: id + '.ltopo' } as any
  store.devices = [makeDevice('shared', id, 10, 20)]
  store.annotations = [makeAnnotation('shared')]
  store.savedCanvasPrefs = savedPrefs
  store.canvasLayouts = [layout(id + '-layout')]
  store.activeCanvasLayoutId = id + '-layout'
  return store
}

describe('TopologyCanvas view and filter regressions', () => {
  const mounted: ReturnType<typeof mount>[] = []
  afterEach(async () => {
    for (const wrapper of mounted.splice(0)) if (wrapper.exists()) wrapper.unmount()
    await flushPromises()
    vi.unstubAllGlobals()
  })
  beforeEach(() => {
    setActivePinia(createPinia())
    vi.resetAllMocks()
    setAuthSession({ enabled: false, authenticated: false })
    localStorage.clear()
    vi.mocked(api.clearActiveCanvasLayout).mockResolvedValue({ cleared: true })
    vi.mocked(api.batchUpdateDevices).mockResolvedValue({ updated_count: 1, media_warnings: [] })
    vi.mocked(api.patchPositions).mockResolvedValue({ updated: 1 })
    vi.mocked(api.saveCanvasViewport).mockResolvedValue({ saved: true })
    vi.mocked(api.saveCanvasPrefs).mockResolvedValue({ saved: true })
    vi.mocked(api.getCanvasState).mockResolvedValue({ viewport: null, annotations: [], layouts: [], active_layout_id: '' })
    vi.mocked(api.listDevices).mockResolvedValue([])
    vi.mocked(api.listDeviceInterfaces).mockResolvedValue([])
    vi.mocked(api.getProjectSnapshot).mockResolvedValue({ devices: [], links: [], racks: [] } as any)
    mockGraphInstances.length = 0
    mockResizeCallbacks.length = 0

    vi.stubGlobal(
      'ResizeObserver',
      class {
        cb: ResizeObserverCallback
        constructor(cb: ResizeObserverCallback) {
          this.cb = cb
          mockResizeCallbacks.push(cb)
        }
        observe() {}
        disconnect() {}
        unobserve() {}
      }
    )
  })

  function mountCanvas(initialActive = true, attachToBody = false) {
    const active = ref(initialActive)
    const canvasRef = ref<any>(null)
    const Wrapper = defineComponent({
      setup() {
        return () =>
          h(NMessageProvider, null, {
            default: () =>
              h(NDialogProvider, null, {
                default: () =>
                  h(NNotificationProvider, null, {
                    default: () => h(TopologyCanvas, { ref: canvasRef, active: active.value })
                  })
              })
          })
      }
    })
    const wrapper = mount(Wrapper, attachToBody ? { attachTo: document.body } : undefined)
    mounted.push(wrapper)
    return { wrapper, active, canvasRef }
  }

  async function setup(savedPrefs: Record<string, any> | null = null) {
    const store = showProject('A', savedPrefs)
    const mountedCanvas = mountCanvas()
    await flushPromises()
    const state = (mountedCanvas.wrapper.findComponent(TopologyCanvas).vm as any).$.setupState
    return { store, state, graph: mockGraphInstances[0], ...mountedCanvas }
  }

  it('flushes an outstanding drag before clearing the persisted active view', async () => {
    const { store, state, graph } = await setup({ filter: { enabled: true, keyword: 'A' } })
    state.setInteractionMode('select')
    const saving = deferred()
    vi.mocked(api.patchPositions).mockImplementationOnce(() => saving.promise)
    const node = graph.getCellById('shared')
    node.position(150, 160)
    graph.emitMock('node:change:position', { node })
    const switching = state.switchToRealtimeView(true)
    await flushPromises()
    expect(api.patchPositions).toHaveBeenCalledWith('A', [expect.objectContaining({ id: 'shared', canvas_x: 150, canvas_y: 160 })])
    expect(api.clearActiveCanvasLayout).not.toHaveBeenCalled()
    expect(store.activeCanvasLayoutId).toBe('A-layout')
    saving.resolve({ updated: 1 })
    await switching
    expect(api.clearActiveCanvasLayout).toHaveBeenCalledExactlyOnceWith('A')
    expect(store.activeCanvasLayoutId).toBe('')
    expect(state.prefs.filter).toEqual(DEFAULT_CANVAS_PREFS.filter)
    expect(store.devices[0]).toMatchObject({ canvas_x: 150, canvas_y: 160 })
    expect(store.annotations).toHaveLength(1)
  })

  it('keeps the named view and its filter intact if persisted realtime clear fails', async () => {
    const { store, state } = await setup({ filter: { enabled: true, keyword: 'A', pinnedHiddenIds: ['missing'] } })
    const before = structuredClone(JSON.parse(JSON.stringify(state.prefs.filter)))
    vi.mocked(api.clearActiveCanvasLayout).mockRejectedValueOnce(new Error('clear failed'))
    await state.switchToRealtimeView(true)
    expect(store.activeCanvasLayoutId).toBe('A-layout')
    expect(state.prefs.filter).toEqual(before)
    expect(state.switchingLayoutId).toBe('')
    expect(mockMessage.error).toHaveBeenCalledWith('clear failed')
  })

  it('isolates old realtime responses from the new project and its own pending operation', async () => {
    const { store, state } = await setup()
    const first = deferred()
    const second = deferred()
    vi.mocked(api.clearActiveCanvasLayout).mockImplementationOnce(() => first.promise).mockImplementationOnce(() => second.promise)
    const oldSwitch = state.switchToRealtimeView(true)
    await flushPromises()
    showProject('B', { filter: { enabled: true, keyword: 'B' } })
    await flushPromises()
    const newSwitch = state.switchToRealtimeView(true)
    await flushPromises()
    first.resolve({ cleared: true })
    await oldSwitch
    expect(store.activeCanvasLayoutId).toBe('B-layout')
    expect(state.prefs.filter.keyword).toBe('B')
    expect(state.switchingLayoutId).toBe('__realtime__')
    second.resolve({ cleared: true })
    await newSwitch
    expect(store.activeCanvasLayoutId).toBe('')
    expect(vi.mocked(api.clearActiveCanvasLayout).mock.calls.map(([pid]) => pid)).toEqual(['A', 'B'])
  })

  it.each(['success', 'failure'])('keeps a reopened batch-tag draft and busy state after old %s', async (outcome) => {
    const { store, state } = await setup()
    store.selectedDeviceIds = ['shared']
    const first = deferred()
    const second = deferred()
    vi.mocked(api.batchUpdateDevices).mockImplementationOnce(() => first.promise).mockImplementationOnce(() => second.promise)
    state.openBatchTagModal('append')
    state.batchTags = ['A-draft']
    const oldSubmit = state.submitCanvasBatchTags()
    await flushPromises()
    state.batchTagModalVisible = false
    state.openBatchTagModal('remove')
    state.batchTags = ['B-draft']
    expect(state.batchTagsSaving).toBe(false)
    const newSubmit = state.submitCanvasBatchTags()
    await flushPromises()
    expect(state.batchTagsSaving).toBe(true)
    if (outcome === 'success') first.resolve({ updated: 1 })
    else first.reject(new Error('old modal failed'))
    await oldSubmit
    expect(state.batchTagModalVisible).toBe(true)
    expect(state.batchTagsSaving).toBe(true)
    expect(state.batchTags).toEqual(['B-draft'])
    expect(mockMessage.error).not.toHaveBeenCalled()
    expect(mockMessage.success).not.toHaveBeenCalled()
    vi.mocked(api.listDevices).mockResolvedValueOnce([{ ...makeDevice('shared', 'A', 10, 20), tags: [] }])
    second.resolve({ updated: 1 })
    await newSubmit
    expect(state.batchTagModalVisible).toBe(false)
    expect(state.batchTagsSaving).toBe(false)
    expect(vi.mocked(api.batchUpdateDevices).mock.calls.map(([, payload]) => payload)).toEqual([
      { device_ids: ['shared'], tags: ['A-draft'], tag_op: 'append' },
      { device_ids: ['shared'], tags: ['B-draft'], tag_op: 'remove' }
    ])
  })

  it('keeps annotations and hidden coordinates when rules change, and search reveals only on-canvas devices', async () => {
    const { store, state, graph, canvasRef } = await setup()
    const other = { ...makeDevice('other', 'other', 400, 500), tags: ['Other'] }
    const offCanvas = { ...makeDevice('off', 'off', 600, 700), on_canvas: false, tags: ['Other'] }
    store.devices[0].tags = ['Core']
    store.devices.push(other, offCanvas)
    store.annotations[0].linked_device_id = 'shared'
    await flushPromises()
    graph.cleanHistory.mockClear()
    state.prefs.filter = { ...structuredClone(DEFAULT_CANVAS_PREFS.filter), enabled: true, tags: ['other'] }
    await flushPromises()
    expect(graph.getCellById('shared')).toBeNull()
    expect(graph.getCellById('ann_node_shared')).toBeNull()
    expect(store.annotations).toHaveLength(1)
    expect(store.annotations[0].linked_device_id).toBe('shared')
    expect(store.devices[0]).toMatchObject({ canvas_x: 10, canvas_y: 20, on_canvas: true })
    expect(graph.cleanHistory).not.toHaveBeenCalled()
    expect(api.updateAnnotation).not.toHaveBeenCalled()
    expect(api.patchPositions).not.toHaveBeenCalled()
    expect(state.searchDeviceOptions.find((option: any) => option.value === 'shared').label).toContain('Core')
    expect(state.searchDeviceOptions.some((option: any) => option.value === 'off')).toBe(false)
    state.prefs.filter.pinnedHiddenIds = ['shared']
    canvasRef.value.focusDevice('shared')
    await flushPromises()
    expect(state.prefs.filter.pinnedHiddenIds).toEqual([])
    expect(state.prefs.filter.pinnedVisibleIds).toContain('shared')
    expect(graph.getCellById('shared')).not.toBeNull()
    expect(graph.getCellById('ann_node_shared')).not.toBeNull()
    expect(graph.centerCell).toHaveBeenCalled()
    canvasRef.value.focusDevice('off')
    expect(graph.getCellById('off')).toBeNull()
  })

  it('hydrates filtered device and annotation cells for undo without showing them or dropping history', async () => {
    const { store, state, graph, canvasRef } = await setup()
    state.setInteractionMode('select')
    store.annotations[0].linked_device_id = 'shared'
    state.prefs.filter = { ...structuredClone(DEFAULT_CANVAS_PREFS.filter), pinnedHiddenIds: ['shared'] }
    await flushPromises()
    graph.cleanHistory.mockClear()
    graph.undo.mockImplementationOnce(() => {
      expect(graph.getCellById('shared')).not.toBeNull()
      expect(graph.getCellById('ann_node_shared')).not.toBeNull()
      graph.getCellById('shared').position(30, 40)
      graph.getCellById('ann_node_shared').position(50, 60)
    })
    vi.mocked(api.updateAnnotation).mockResolvedValueOnce({ ...makeAnnotation('shared', 50, 60), linked_device_id: 'shared' })
    state.doUndo()
    await canvasRef.value.flushPendingSaves()
    expect(graph.undo).toHaveBeenCalledOnce()
    expect(graph.cleanHistory).not.toHaveBeenCalled()
    expect(graph.getCellById('shared')).toBeNull()
    expect(graph.getCellById('ann_node_shared')).toBeNull()
    expect(store.devices[0]).toMatchObject({ canvas_x: 30, canvas_y: 40 })
    expect(store.annotations[0]).toMatchObject({ x: 50, y: 60, linked_device_id: 'shared' })
    expect(state.prefs.filter.pinnedHiddenIds).toEqual(['shared'])
  })

  it('does not round or persist an unrelated filtered device during undo and redo', async () => {
    const { store, state, graph, canvasRef } = await setup()
    state.setInteractionMode('select')
    store.devices.push(makeDevice('untouched', 'Untouched', -3200.25, 4700.75))
    state.prefs.filter = { ...structuredClone(DEFAULT_CANVAS_PREFS.filter), pinnedHiddenIds: ['untouched'] }
    await flushPromises()
    vi.mocked(api.patchPositions).mockClear()
    graph.canRedo.mockReturnValue(true)
    for (const [direction, position] of [['undo', { x: 30, y: 40 }], ['redo', { x: 10, y: 20 }]] as const) {
      graph[direction].mockImplementationOnce(() => {
        expect(graph.getCellById('untouched').getPosition()).toEqual({ x: -3200.25, y: 4700.75 })
        graph.getCellById('shared').position(position.x, position.y)
      })
      if (direction === 'undo') state.doUndo()
      else state.doRedo()
      await canvasRef.value.flushPendingSaves()
      expect(store.devices.find((dev) => dev.id === 'untouched')).toMatchObject({ canvas_x: -3200.25, canvas_y: 4700.75 })
      expect(graph.getCellById('untouched')).toBeNull()
      expect(api.patchPositions).toHaveBeenLastCalledWith('A', [
        { id: 'shared', on_canvas: true, canvas_x: position.x, canvas_y: position.y }
      ])
    }
    expect(api.patchPositions).toHaveBeenCalledTimes(2)
  })

  it('marks canvas color edits dirty and honors cancel, direct switch and save-before-switch choices', async () => {
    const { store, state } = await setup()
    state.setCanvasViewBaseline()
    expect(state.canvasViewDirty).toBe(false)
    store.devices[0].canvas_color = '#123456'
    expect(state.canvasViewDirty).toBe(true)
    await state.switchToRealtimeView()
    expect(mockDialogWarning).toHaveBeenCalledOnce()
    expect(api.clearActiveCanvasLayout).not.toHaveBeenCalled()
    expect(store.activeCanvasLayoutId).toBe('A-layout')
    const direct = mockDialogWarning.mock.calls[0][0]
    direct.onNegativeClick()
    await flushPromises()
    expect(api.clearActiveCanvasLayout).toHaveBeenCalledOnce()
    store.activeCanvasLayoutId = 'A-layout'
    state.setCanvasViewBaseline()
    state.prefs.filter.keyword = 'changed'
    await state.switchToRealtimeView()
    const saveFirst = mockDialogWarning.mock.calls[1][0]
    vi.mocked(api.updateCanvasLayout).mockResolvedValueOnce(layout('A-layout'))
    await saveFirst.onPositiveClick()
    await flushPromises()
    expect(api.updateCanvasLayout).toHaveBeenCalledWith('A', 'A-layout', expect.objectContaining({ update_snapshot: true, prefs: expect.objectContaining({ filter: expect.objectContaining({ keyword: 'changed' }) }) }))
    expect(api.clearActiveCanvasLayout).toHaveBeenCalledTimes(2)
  })

  it.each(['compact', 'card'] as const)('renders %s tag chips with real X6 SVG markup and updates their state in place', async (nodeStyle) => {
    const { store, state, graph, canvasRef } = await setup({ nodeStyle, labelFields: { tags: false } })
    store.devices[0].tags = ['Production', '管理网']
    store.projectSettings.tag_colors = { Production: '#123456', '管理网': '#ab12ef' }
    await flushPromises()
    const node = graph.getCellById('shared')
    expect(node.cfg.attrs.tagGroup0.display).toBe('none')
    graph.resetCells.mockClear()
    graph.cleanHistory.mockClear()
    state.prefs.labelFields.tags = true
    await flushPromises()
    expect(graph.getCellById('shared')).toBe(node)
    expect(node.cfg.attrs.tagGroup0.display).toBe('')
    expect(node.cfg.attrs.tagBody0).toMatchObject({ fill: '#12345618', stroke: '#12345645' })
    expect(node.cfg.attrs.tagText1).toMatchObject({ text: '管理网', fill: '#ab12ef' })

    // Consume the production node configuration with the actual X6 renderer and
    // exporter: attribute-only mock assertions cannot catch invalid SVG markup.
    const { Graph: RealGraph } = await vi.importActual<typeof import('@antv/x6')>('@antv/x6')
    const { Export: RealExport } = await vi.importActual<typeof import('@antv/x6-plugin-export')>('@antv/x6-plugin-export')
    const className = vi.spyOn(SVGElement.prototype, 'className', 'get').mockImplementation(function (this: SVGElement) {
      const element = this
      return { get baseVal() { return element.getAttribute('class') || '' }, set baseVal(value: string) { element.setAttribute('class', value) }, get animVal() { return element.getAttribute('class') || '' } }
    })
    const point = vi.spyOn(SVGSVGElement.prototype, 'createSVGPoint').mockImplementation(() => {
      const result = new DOMPoint()
      result.matrixTransform = (matrix = {}) => {
        const { a = 1, b = 0, c = 0, d = 1, e = 0, f = 0 } = matrix
        return new DOMPoint(a * result.x + c * result.y + e, b * result.x + d * result.y + f)
      }
      return result
    })
    const error = vi.spyOn(console, 'error')
    const container = document.createElement('div')
    document.body.appendChild(container)
    const realGraph = new RealGraph({ container, width: 640, height: 480, async: false })
    try {
      realGraph.addNode(node.cfg)
      const exporter = new RealExport()
      exporter.init(realGraph)
      // Happy DOM does not implement SVG matrix math; reproduce the viewport
      // attribute observed in Chrome after fitting and panning the live graph.
      const liveTransform = 'matrix(1.2,0,0,1.2,116.2,39)'
      realGraph.view.viewport.setAttribute('transform', liveTransform)
      await canvasRef.value.exportSVGString()
      await canvasRef.value.exportPNGDataURL(2)
      // Exercise both production export options through the real X6 SVG
      // serializer used by SVG and PNG. Pan/zoom must affect only the live graph.
      for (const options of [graph.toSVG.mock.calls.at(-1)[1], graph.toPNG.mock.calls.at(-1)[1]]) {
        const svg = await new Promise<string>((resolve) => exporter.toSVG(resolve, { ...options, preserveDimensions: true }))
        const rendered = new DOMParser().parseFromString(svg, 'image/svg+xml')
        expect(rendered.querySelector('.x6-graph-svg-viewport')?.getAttribute('transform')).toBeNull()
        expect(realGraph.view.viewport.getAttribute('transform')).toBe(liveTransform)
        const groups = [...rendered.querySelectorAll('g')].filter((group) => group.querySelector(':scope > title'))
        expect(groups).toHaveLength(3)
        for (const group of groups.slice(0, 2)) {
          // Rect shapes give all text a default center reference. Tag text
          // already has absolute x/y and must not inherit that extra offset.
          expect(group.querySelector('text')?.getAttribute('transform')).toBe('matrix(1,0,0,1,0,0)')
        }
        expect(groups[0].querySelector('rect')?.getAttribute('fill')).toBe('#12345618')
        expect(groups[1].querySelector('text')?.textContent).toBe('管理网')
        expect(groups[0].querySelector('title')?.textContent).toBe('Production')
      }
      expect(error).not.toHaveBeenCalled()
    } finally {
      realGraph.dispose()
      container.remove()
      className.mockRestore()
      point.mockRestore()
      error.mockRestore()
    }

    store.projectSettings.tag_colors.Production = '#654321'
    await flushPromises()
    expect(node.cfg.attrs.tagBody0.fill).toBe('#65432118')
    state.prefs.labelFields.tags = false
    await flushPromises()
    expect(node.cfg.attrs.tagGroup0.display).toBe('none')
    expect(node.getPosition()).toEqual({ x: 10, y: 20 })
    expect(graph.resetCells).not.toHaveBeenCalled()
    expect(graph.cleanHistory).not.toHaveBeenCalled()
    expect(api.patchPositions).not.toHaveBeenCalled()
  })

  it('defers inactive tag visibility and palette changes without rebuilding nodes or clearing history', async () => {
    const { store, state, graph, active } = await setup({ labelFields: { tags: false } })
    store.devices[0].tags = ['Production']
    await flushPromises()
    const node = graph.getCellById('shared')
    graph.resetCells.mockClear()
    graph.cleanHistory.mockClear()
    active.value = false
    await flushPromises()
    state.prefs.labelFields.tags = true
    store.projectSettings.tag_colors = { Production: '#bc1234' }
    await flushPromises()
    active.value = true
    await flushPromises()
    expect(graph.getCellById('shared')).toBe(node)
    expect(node.cfg.attrs.tagGroup0.display).toBe('')
    expect(node.cfg.attrs.tagBody0.fill).toBe('#bc123418')
    expect(graph.resetCells).not.toHaveBeenCalled()
    expect(graph.cleanHistory).not.toHaveBeenCalled()
  })

  it.each(['compact', 'card'] as const)('keeps 20 long %s tags inside layout bounds and both export view boxes', async (nodeStyle) => {
    const { store, state, graph, canvasRef } = await setup({ nodeStyle, labelFields: { tags: true }, showRoomFrames: false, showDomainFrames: false })
    store.annotations = []
    store.devices[0].tags = Array.from({ length: 20 }, (_, i) => '很长的生产管理标签-WWWWWWWW-' + i)
    store.devices.push({ ...makeDevice('hidden', 'hidden', 9000, 9000), tags: ['hidden'] })
    state.prefs.filter.pinnedHiddenIds = ['hidden']
    await flushPromises()
    const node = graph.getCellById('shared')
    const row = canvasTagRowLayout(store.devices[0], state.prefs, node.getSize().height)
    const bounds = computeNodeTotalBounds(store.devices[0], state.prefs, node.getSize().height)
    expect(row.chips.map((chip) => chip.text).at(-1)).toBe('+18')
    expect(row.chips[2].title.split(' / ')).toHaveLength(18)
    expect(row.width).toBeLessThanOrEqual(190)
    for (const chip of row.chips) {
      expect(measureCanvasTextWidth(chip.text, 10, 600) + 12).toBeLessThanOrEqual(chip.width)
      expect(chip.x).toBeGreaterThanOrEqual(-bounds.sidePad)
      expect(chip.x + chip.width).toBeLessThanOrEqual(bounds.width + bounds.sidePad)
      expect(chip.y + row.height).toBeLessThanOrEqual(bounds.topHeight + bounds.bottomExtra)
    }
    const planned = state.measureAndLayoutSubRows([[store.devices[0], store.devices[0]], [store.devices[0]]], 10, 10)
    expect(planned.items[1].relX - planned.items[0].relX).toBeGreaterThanOrEqual(bounds.width + bounds.sidePad * 2 + 24)
    expect(planned.items[2].relY).toBeGreaterThanOrEqual(bounds.topHeight + bounds.bottomExtra + 10)
    // X6's default content bbox is cell geometry: these external chips extend
    // beyond the icon/card and must explicitly enlarge SVG and PNG view boxes.
    await canvasRef.value.exportSVGString()
    await canvasRef.value.exportPNGDataURL(2)
    for (const options of [graph.toSVG.mock.calls.at(-1)[1], graph.toPNG.mock.calls.at(-1)[1]]) {
      expect(options.viewBox.x).toBeLessThanOrEqual(10 - bounds.sidePad)
      expect(options.viewBox.x + options.viewBox.width).toBeGreaterThanOrEqual(10 + bounds.width + bounds.sidePad)
      expect(options.viewBox.y + options.viewBox.height).toBeGreaterThanOrEqual(20 + bounds.topHeight + bounds.bottomExtra)
      expect(options.viewBox.x + options.viewBox.width).toBeLessThan(1000)
      expect(options.viewBox.y + options.viewBox.height).toBeLessThan(1000)
    }
    expect(graph.toPNG.mock.calls.at(-1)[1]).toMatchObject({ padding: 64, ratio: '2' })
  })

  it('shares exact tag and untagged semantics across chips and the filter dropdown', async () => {
    const { store, state } = await setup()
    store.devices[0].tags = ['Core']
    store.devices.push({ ...makeDevice('untagged', 'empty'), tags: [] }, { ...makeDevice('partial', 'partial'), tags: ['Core-X'] })
    await flushPromises()
    state.toggleCanvasTag('core')
    expect([...state.visibleCanvasDeviceIdSet]).toEqual(['shared'])
    state.toggleCanvasUntagged()
    expect([...state.visibleCanvasDeviceIdSet]).toEqual(['shared', 'untagged'])
    state.prefs.filter.tags = ['__untagged__']
    state.prefs.filter.includeUntagged = false
    expect([...state.visibleCanvasDeviceIdSet]).toEqual(['untagged'])
    expect(state.canvasUntaggedSelected).toBe(true)
    state.toggleCanvasUntagged()
    expect(state.prefs.filter.tags).toEqual([])
    expect(state.prefs.filter.includeUntagged).toBe(false)
    expect(state.canvasUntaggedSelected).toBe(false)
  })

  it('excludes global style, display settings, and viewport from saved views and always fits panorama on view switch', async () => {
    const { store, state, graph } = await setup({
      canvasTheme: 'dark_tech',
      gridMode: 'mesh',
      nodeStyle: 'card',
      labelFields: { hostname: true, mgmt_ip: true, model: true, location: false, ports: false, role: false, tier: false, status: false, tags: false },
      showRoomFrames: false,
      showDomainFrames: false,
      showMiniMap: false,
      neighborHighlight: true,
      portLabelMode: 'focus',
      aggregateLinksMode: true,
      edgeRouting: { routerMode: 'direct', connectorMode: 'normal', avoidThirdPartyRooms: false, corridorTrackSeparation: false, crossRoomTrunkBundling: true, trunkMinLinkCount: 5 },
      arrangePrefs: { spacingMode: 'gap', horizontalValue: 88, verticalValue: 64 },
      frameGroupMode: 'tier',
      collapsedFrameKeys: ['tier::0'],
      filter: { enabled: true, tags: ['Core'] }
    })
    store.savedViewport = { tx: 100, ty: 200, zoom: 1.8 }

    // Global style / display tweaks must NOT mark the active saved view dirty
    state.setCanvasViewBaseline()
    expect(state.canvasViewDirty).toBe(false)
    state.prefs.canvasTheme = 'eye_care'
    state.prefs.gridMode = 'none'
    state.prefs.nodeStyle = 'compact'
    state.prefs.labelFields.mgmt_ip = false
    state.prefs.showMiniMap = true
    state.prefs.portLabelMode = 'hidden'
    store.aggregateLinksMode = false
    expect(state.canvasViewDirty).toBe(false)

    // Saving and overwriting send only view-scoped prefs and omit viewport
    vi.mocked(api.saveCanvasLayout).mockResolvedValueOnce(layout('created-view'))
    state.layoutModalMode = 'create'
    state.layoutForm.name = '核心视图'
    state.layoutForm.description = '仅保存视图范围'
    await state.submitLayoutModal()
    const createPayload = vi.mocked(api.saveCanvasLayout).mock.calls[0][1]
    expect(createPayload.viewport).toBeUndefined()
    expect(createPayload.prefs).toEqual({
      frameGroupMode: 'tier',
      filter: state.prefs.filter,
      collapsedFrameKeys: ['tier::0']
    })

    vi.mocked(api.updateCanvasLayout).mockResolvedValueOnce(layout('created-view'))
    await state.overwriteCanvasLayout(layout('created-view'))
    const updatePayload = vi.mocked(api.updateCanvasLayout).mock.calls[0][2]
    expect(updatePayload.viewport).toBeUndefined()
    expect(updatePayload.prefs).toEqual({
      frameGroupMode: 'tier',
      filter: state.prefs.filter,
      collapsedFrameKeys: ['tier::0']
    })

    // Switching to a legacy view with conflicting global style/display prefs and saved viewport
    // preserves current global settings and always calls fitView (zoomToRect)
    store.devices[0].tags = ['LAN']
    graph.zoomTo.mockClear()
    graph.translate.mockClear()
    graph.zoomToRect.mockClear()
    vi.mocked(api.applyCanvasLayout).mockResolvedValueOnce({
      layout: layout('legacy-view'),
      applied_devices: 1,
      skipped_devices: 0,
      viewport: { tx: -300, ty: -400, zoom: 0.45 },
      prefs: {
        canvasTheme: 'pure_white',
        gridMode: 'dot',
        nodeStyle: 'card',
        labelFields: { hostname: false, mgmt_ip: true },
        showMiniMap: false,
        portLabelMode: 'all',
        aggregateLinksMode: true,
        frameGroupMode: 'room_only',
        collapsedFrameKeys: ['room::A'],
        filter: { enabled: true, tags: ['LAN'] }
      }
    })
    vi.mocked(api.listDevices).mockResolvedValueOnce([{ ...makeDevice('shared', 'A', 220, 330), tags: ['LAN'] }])
    vi.mocked(api.getCanvasState).mockResolvedValueOnce({
      viewport: { tx: -300, ty: -400, zoom: 0.45 },
      annotations: [],
      layouts: [layout('legacy-view')],
      active_layout_id: 'legacy-view'
    })
    await state.switchToCanvasLayout(layout('legacy-view'), true)
    expect(state.prefs.canvasTheme).toBe('eye_care')
    expect(state.prefs.gridMode).toBe('none')
    expect(state.prefs.nodeStyle).toBe('compact')
    expect(state.prefs.labelFields.mgmt_ip).toBe(false)
    expect(state.prefs.showMiniMap).toBe(true)
    expect(state.prefs.portLabelMode).toBe('hidden')
    expect(store.aggregateLinksMode).toBe(false)
    expect(state.prefs.frameGroupMode).toBe('room_only')
    expect(state.prefs.collapsedFrameKeys).toEqual(['room::A'])
    expect(state.prefs.filter.tags).toEqual(['LAN'])
    expect(store.savedViewport).toEqual({ tx: 100, ty: 200, zoom: 1.8 })
    expect(graph.zoomToRect).toHaveBeenCalled()
    expect(graph.zoomTo).not.toHaveBeenCalledWith(0.45)
    expect(graph.translate).not.toHaveBeenCalledWith(-300, -400)
  })

  it('collapses the view bar to the first 3 saved views and expands back with persisted state', async () => {
    const { store, wrapper } = await setup()
    store.canvasLayouts = [layout('v1'), layout('v2'), layout('v3')]

    const leftColumn = wrapper.find('.canvas-hud-top > .canvas-hud-left')
    expect(leftColumn.exists()).toBe(true)
    expect(leftColumn.find('.hud-pill').exists()).toBe(true)
    expect(leftColumn.find('.canvas-view-bar-row .canvas-view-bar').exists()).toBe(true)
    // The link legend lives in the right-hand HUD column and is taller than the
    // left toolbar; keeping both left bars in their own column stops that height
    // from stretching the toolbar row and pushing the view bar down.
    expect(leftColumn.find('.canvas-hud-right').exists()).toBe(false)
    expect(wrapper.find('.canvas-hud-top > .canvas-hud-right').exists()).toBe(true)

    await flushPromises()
    expect(wrapper.find('.canvas-view-toggle-btn').exists()).toBe(false)
    expect(wrapper.findAll('.canvas-view-chip')).toHaveLength(4) // 全部/实时 + 3

    store.canvasLayouts = [layout('v1'), layout('v2'), layout('v3'), layout('v4'), layout('v5'), layout('v6')]
    await flushPromises()
    const toggle = wrapper.find('.canvas-view-toggle-btn')
    expect(toggle.exists()).toBe(true)
    expect(toggle.attributes('aria-expanded')).toBe('true')
    expect(toggle.text()).toContain('收起')
    expect(wrapper.findAll('.canvas-view-chip')).toHaveLength(7) // 全部/实时 + 6

    await toggle.trigger('click')
    await flushPromises()
    expect(localStorage.getItem('lingtopo.topology.view-bar-expanded')).toBe('false')
    expect(wrapper.find('.canvas-view-toggle-btn').attributes('aria-expanded')).toBe('false')
    expect(wrapper.find('.canvas-view-toggle-btn').text()).toContain('展开 +3')
    expect(wrapper.findAll('.canvas-view-chip').map((c) => c.text().trim())).toEqual([
      '全部 / 实时',
      'v1 1',
      'v2 1',
      'v3 1'
    ])

    await wrapper.find('.canvas-view-toggle-btn').trigger('click')
    await flushPromises()
    expect(localStorage.getItem('lingtopo.topology.view-bar-expanded')).toBe('true')
    expect(wrapper.findAll('.canvas-view-chip')).toHaveLength(7)
  })

  it('appends new views at the end, keeps order on updates, and labels the save button 保存为新视图', async () => {
    const { store, state, wrapper } = await setup()
    store.canvasLayouts = [layout('A'), layout('B')]
    await flushPromises()
    expect(wrapper.find('.canvas-view-bar').text()).toContain('保存为新视图')
    expect(wrapper.find('.canvas-view-bar').text()).not.toContain('保存为视图')

    vi.mocked(api.saveCanvasLayout).mockResolvedValueOnce(layout('C'))
    state.layoutModalMode = 'create'
    state.layoutForm.name = 'C'
    state.layoutForm.description = ''
    await state.submitLayoutModal()
    expect(store.canvasLayouts.map((item: any) => item.id)).toEqual(['A', 'B', 'C'])
    expect(store.activeCanvasLayoutId).toBe('C')

    vi.mocked(api.updateCanvasLayout).mockResolvedValueOnce({ ...layout('B'), name: 'B-updated' })
    await state.overwriteCanvasLayout(layout('B'))
    expect(store.canvasLayouts.map((item: any) => item.id)).toEqual(['A', 'B', 'C'])
    expect(store.canvasLayouts[1].name).toBe('B-updated')
  })

  it('reorders saved views only after a long press drag and persists the order', async () => {
    const { store, wrapper } = await setup()
    store.canvasLayouts = [layout('A'), layout('B'), layout('C')]
    await flushPromises()
    vi.mocked(api.reorderCanvasLayouts).mockResolvedValueOnce([layout('B'), layout('C'), layout('A')] as any)
    vi.useFakeTimers()
    try {
      const chips = wrapper.findAll('.canvas-view-chip[data-layout-id]')
      await chips[0].trigger('pointerdown', { button: 0, clientX: 10, clientY: 10 })
      vi.advanceTimersByTime(450)
      await nextTick()
      const ghost = document.body.querySelector('.canvas-view-chip-ghost') as HTMLElement | null
      expect(ghost).not.toBeNull()
      expect(ghost?.textContent).toContain('A')
      expect(wrapper.find('.canvas-view-chip[data-layout-id="A"]').exists()).toBe(false)
      expect(wrapper.find('.canvas-view-chip-placeholder[data-layout-placeholder="A"]').exists()).toBe(true)
      expect(wrapper.findAll('.canvas-view-chip[data-layout-id]').map((chip) => chip.attributes('data-layout-id'))).toEqual(['B', 'C'])

      const visualOrder = () => Array.from(wrapper.find('.canvas-view-bar').element.children)
        .map((el) => el.getAttribute('data-layout-id')
          ? `chip:${el.getAttribute('data-layout-id')}`
          : el.hasAttribute('data-layout-placeholder') ? `slot:${el.getAttribute('data-layout-placeholder')}` : '')
        .filter(Boolean)
      expect(visualOrder()).toEqual(['slot:A', 'chip:B', 'chip:C'])
      await wrapper.find('.canvas-view-chip[data-layout-id="C"]').trigger('pointermove', { clientX: 300, clientY: 10 })
      expect(visualOrder()).toEqual(['chip:B', 'chip:C', 'slot:A'])
      expect(store.canvasLayouts.map((item: any) => item.id)).toEqual(['A', 'B', 'C'])
      await wrapper.find('.canvas-view-bar').trigger('pointerup', { clientX: 300, clientY: 10 })
    } finally {
      vi.useRealTimers()
    }
    await flushPromises()
    expect(store.canvasLayouts.map((item: any) => item.id)).toEqual(['B', 'C', 'A'])
    expect(api.reorderCanvasLayouts).toHaveBeenCalledWith('A', ['B', 'C', 'A'])
    expect(api.applyCanvasLayout).not.toHaveBeenCalled()
    expect(document.body.querySelector('.canvas-view-chip-ghost')).toBeNull()
  })

  it('supports read-only preview mode with hover highlight and side-panel inspection while blocking canvas edits', async () => {
    const { store, state, wrapper, graph } = await setup({ portLabelMode: 'focus' })
    store.devices.push(makeDevice('peer', 'PEER-01', 360, 120))
    store.links = [{
      id: 'lnk-1',
      src_device_id: 'shared',
      src_hostname: 'A',
      src_interface_id: 'if-1',
      src_port_name: 'GE0/0/1',
      src_port_rate: '1G',
      src_optic_type: '',
      dst_device_id: 'peer',
      dst_hostname: 'PEER-01',
      dst_interface_id: 'if-2',
      dst_port_name: 'GE0/0/2',
      dst_port_rate: '1G',
      dst_optic_type: '',
      fiber_type: 'Cat6',
      cable_length: 10,
      link_usage: 'normal',
      link_group: '',
      space_type: 'same_room',
      media_warning: false,
      media_warning_detail: '',
      created_at: '',
      updated_at: ''
    } as any]
    await flushPromises()

    // Preview button is first above 选择/框选/连线/标注/外部 and active by default
    const stripBtns = wrapper.findAll('.canvas-tool-strip .tool-btn')
    expect(stripBtns.map((b) => b.text().trim())).toEqual(['预览', '选择', '框选', '连线', '标注', '外部'])
    expect(state.interactionMode).toBe('preview')
    expect(wrapper.find('.canvas-wrapper').classes()).toContain('preview-mode')

    // Multi-select before re-entering preview mode -> cleared on entry
    state.setInteractionMode('select')
    store.selectedDeviceIds = ['shared', 'peer']
    store.selectedDeviceId = 'shared'
    await flushPromises()
    expect(wrapper.find('.multi-select-bar').exists()).toBe(true)

    graph.disableSelection.mockClear()
    graph.disableSelectionMovable.mockClear()
    graph.cleanSelection.mockClear()
    graph.enablePanning.mockClear()
    await stripBtns[0].trigger('click')
    await flushPromises()

    expect(state.interactionMode).toBe('preview')
    expect(wrapper.find('.canvas-wrapper').classes()).toContain('preview-mode')
    expect(wrapper.find('.multi-select-bar').exists()).toBe(false)
    expect(wrapper.find('.box-select-hint').text()).toContain('预览模式')
    expect(graph.disableSelection).toHaveBeenCalled()
    expect(graph.disableSelectionMovable).toHaveBeenCalled()
    expect(graph.cleanSelection).toHaveBeenCalled()
    expect(graph.enablePanning).toHaveBeenCalled()
    expect(graph.opts.interacting.nodeMovable({ cell: graph.getCellById('shared') })).toBe(false)
    expect(graph.opts.interacting.magnetConnectable()).toBe(false)
    expect(graph.opts.connecting.validateMagnet()).toBe(false)
    expect(stripBtns[4].attributes('disabled')).toBeDefined()
    expect(stripBtns[5].attributes('disabled')).toBeDefined()

    // Hovering a device highlights it without mounting magnets and updates focus port labels
    const peerNode = graph.getCellById('peer')
    const edge = graph.getEdges()[0]
    peerNode.setAttrs.mockClear()
    peerNode.setPropByPath.mockClear()
    graph.emitMock('node:mouseenter', { node: peerNode })
    await flushPromises()
    expect(peerNode.setAttrs).toHaveBeenCalledWith(expect.objectContaining({
      card: expect.objectContaining({ stroke: '#3b82f6' }),
      connectHalo: { opacity: 0 }
    }))
    expect(peerNode.setPropByPath).not.toHaveBeenCalled()
    expect(peerNode.getPorts().some((p: any) => ['p_top', 'p_right', 'p_bottom', 'p_left'].includes(p.id))).toBe(false)

    // Hovering an edge highlights it
    edge.setAttrs.mockClear()
    graph.emitMock('edge:mouseenter', { edge })
    await flushPromises()
    expect(edge.setAttrs).toHaveBeenCalledWith(expect.objectContaining({
      line: expect.objectContaining({ opacity: 1 })
    }))

    // Clicking a device still opens the side inspector
    graph.emitMock('node:click', { node: peerNode })
    await flushPromises()
    expect(store.inspectorVisible).toBe(true)
    expect(store.inspectorDeviceId).toBe('peer')

    // Double-clicking a device still emits open-port-panel
    const canvasComp = wrapper.findComponent(TopologyCanvas)
    graph.emitMock('node:dblclick', { node: peerNode })
    expect(canvasComp.emitted('open-port-panel')?.[0]?.[0]).toMatchObject({ id: 'peer' })

    // Double-clicking annotations and edges are blocked in preview mode
    const annNode = graph.getCellById('ann_node_shared')
    graph.emitMock('node:dblclick', { node: annNode })
    expect(state.annModalVisible).toBe(false)
    graph.emitMock('edge:dblclick', { edge })
    expect(canvasComp.emitted('edit-link')).toBeUndefined()

    // Clicking a link opens read-only bundle modal (no add button, no action column)
    graph.emitMock('edge:click', { edge })
    await flushPromises()
    expect(state.bundleDialogVisible).toBe(true)
    expect(state.bundleColumns.some((c: any) => c.key === 'actions')).toBe(false)
    // Preview popup uses a dedicated content-adaptive, restyled table instead of the fixed-width data table
    const previewModal = document.querySelector('.bundle-detail-modal--preview') as HTMLElement | null
    expect(previewModal).not.toBeNull()
    expect(previewModal!.style.width).toBe('fit-content')
    expect(previewModal!.style.maxWidth).toContain('100vw')
    expect(previewModal!.querySelector('.lp-table')).not.toBeNull()
    expect(previewModal!.querySelector('.n-data-table')).toBeNull()
    expect(previewModal!.querySelector('.lp-header-title')?.textContent).toContain('链路明细')
    expect(previewModal!.querySelector('.lp-readonly-badge')?.textContent).toContain('只读预览')
    expect(previewModal!.querySelector('.lp-header-sub')?.textContent).toContain('1')
    expect(Array.from(previewModal!.querySelectorAll('.lp-th')).map((th) => th.textContent?.trim())).toEqual([
      '源设备',
      '源端口',
      '源端模块',
      '目的设备',
      '目的端口',
      '目的端模块',
      '用途',
      '逻辑组',
      '线缆类型',
      '标签',
      '长度(m)',
      '备注'
    ])
    const previewCells = Array.from(previewModal!.querySelectorAll('.lp-row .lp-td')).map((td) => td.textContent?.trim())
    expect(previewCells).toEqual([
      'A',
      'GE0/0/1',
      '-',
      'PEER-01',
      'GE0/0/2',
      '-',
      'normal',
      '-',
      'Cat6',
      '-',
      '10m',
      '-'
    ])
    state.bundleDialogVisible = false
    await flushPromises()
    expect(state.bundleDialogVisible).toBe(false)
    expect((document.querySelector('.bundle-detail-modal--preview') as HTMLElement | null)?.style.display).toBe('none')
    // Non-preview bundle modal keeps the editable data table and fixed workspace width
    state.setInteractionMode('select')
    expect(state.bundleDialogStyle).toEqual({ width: 'min(1040px, 92vw)' })
    state.setInteractionMode('preview')
    await flushPromises()
    state.bundleDialogVisible = false

    // Drag/position mutations & edit shortcuts are ignored in preview mode
    vi.mocked(api.patchPositions).mockClear()
    peerNode.position(999, 999)
    graph.emitMock('node:change:position', { node: peerNode })
    graph.emitMock('node:moved', { node: peerNode })
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'ArrowRight' }))
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Delete' }))
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'd', ctrlKey: true }))
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'z', ctrlKey: true }))
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'a', ctrlKey: true }))
    await flushPromises()
    expect(api.patchPositions).not.toHaveBeenCalled()
    expect(api.cloneDevice).not.toHaveBeenCalled()
    expect(graph.undo).not.toHaveBeenCalled()
    expect(graph.resetSelection).not.toHaveBeenCalled()

    // Dropping a device template onto canvas is blocked with info toast
    const dropEvent = {
      clientX: 100,
      clientY: 100,
      dataTransfer: { getData: (type: string) => type === 'application/lingtopo-template' ? 'tpl_1' : '' }
    } as any
    state.onDropToCanvas(dropEvent)
    expect(canvasComp.emitted('request-drop-template')).toBeUndefined()
    expect(mockMessage.info).toHaveBeenCalledWith(expect.stringContaining('预览模式'))

    // Pressing Escape closes inspector while staying in preview mode
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    await flushPromises()
    expect(store.inspectorVisible).toBe(false)
    expect(state.interactionMode).toBe('preview')
  })

  it('shows top floating link detail card with 4 split columns and endpoint modules (incl. RJ45), promotes zIndex on hover, edits on single click, and confirms delete on Del', async () => {
    const { store, state, wrapper, graph } = await setup()
    store.currentProject = { id: 'p_hover', name: 'HoverDemo', db_filename: 'p_hover.ltopo' } as any
    store.devices = [
      makeDevice('sw1', 'ATCB034-RDN-S5732-Access-1-A', 120, 120),
      makeDevice('srv1', 'ATCB034-RDN-SPS-1-A', 360, 120)
    ]
    store.links = [
      {
        id: 'lnk_copper_mix',
        src_device_id: 'sw1',
        src_interface_id: 'if_1',
        dst_device_id: 'srv1',
        dst_interface_id: 'if_2',
        part_category: 'copper_module',
        src_optic_type: 'GE-SFP-Copper-RJ45 (千兆光电模块)',
        dst_optic_type: '',
        fiber_type: 'Cat6非屏蔽网线',
        cable_length: 3,
        link_group: 'Eth-Trunk1',
        link_usage: 'normal',
        space_type: 'intra_cabinet',
        is_cross_room: '否',
        is_cross_cabinet: '否',
        remark: '核心上联链路',
        created_at: '',
        updated_at: '',
        src_hostname: 'ATCB034-RDN-S5732-Access-1-A',
        src_model: 'S5732',
        src_region: '',
        src_room: '',
        src_cabinet: '',
        src_u_text: '',
        src_port_name: 'GE1/0/1',
        src_connector: 'SFP',
        src_port_rate: '1G',
        src_supported_rates: ['1G'],
        dst_hostname: 'ATCB034-RDN-SPS-1-A',
        dst_model: 'Server',
        dst_region: '',
        dst_room: '',
        dst_cabinet: '',
        dst_u_text: '',
        dst_port_name: 'port1',
        dst_connector: 'RJ45',
        dst_port_rate: '1G',
        dst_supported_rates: ['1G'],
        media_warning: ''
      },
      {
        id: 'lnk_rj45',
        src_device_id: 'sw1',
        src_interface_id: 'if_3',
        dst_device_id: 'srv1',
        dst_interface_id: 'if_4',
        part_category: 'rj45_cable',
        src_optic_type: '',
        dst_optic_type: '',
        fiber_type: 'Cat6A屏蔽网线',
        cable_length: null,
        link_group: '',
        link_usage: 'mgmt',
        space_type: 'intra_cabinet',
        is_cross_room: '否',
        is_cross_cabinet: '否',
        remark: '',
        created_at: '',
        updated_at: '',
        src_hostname: 'ATCB034-RDN-S5732-Access-1-A',
        src_model: 'S5732',
        src_region: '',
        src_room: '',
        src_cabinet: '',
        src_u_text: '',
        src_port_name: 'GE1/0/2',
        src_connector: 'RJ45',
        src_port_rate: '1G',
        src_supported_rates: ['1G'],
        dst_hostname: 'ATCB034-RDN-SPS-1-A',
        dst_model: 'Server',
        dst_region: '',
        dst_room: '',
        dst_cabinet: '',
        dst_u_text: '',
        dst_port_name: 'meth',
        dst_connector: 'RJ45',
        dst_port_rate: '1G',
        dst_supported_rates: ['1G'],
        media_warning: ''
      }
    ] as any
    store.reloadProjectAll = vi.fn().mockResolvedValue(undefined)
    await flushPromises()
    const canvasComp = wrapper.findComponent(TopologyCanvas)
    expect(state.interactionMode).toBe('preview')
    const mixEdge = graph.getEdges().find((e: any) => e.id === 'edge_lnk_lnk_copper_mix')
    const rj45Edge = graph.getEdges().find((e: any) => e.id === 'edge_lnk_lnk_rj45')
    expect(mixEdge).toBeDefined()
    expect(rj45Edge).toBeDefined()
    expect(mixEdge.getZIndex()).toBe(6)

    // 1. Hovering mixed copper_module edge promotes zIndex & renders floating card
    graph.emitMock('edge:mouseenter', { edge: mixEdge })
    await flushPromises()
    expect(mixEdge.getZIndex()).toBe(50)
    const card = wrapper.find('[data-testid="hover-link-detail-card"]')
    expect(card.exists()).toBe(true)
    const headText = card.find('.hover-link-card-head').text()
    expect(headText).toContain('链路明细')
    expect(headText).not.toContain('ATCB034-RDN-S5732-Access-1-A(GE1/0/1)')
    expect(headText).not.toContain('↔')
    const headers = card.findAll('th').map((th) => th.text())
    expect(headers).toEqual([
      '源设备',
      '源端口',
      '源端模块',
      '目的设备',
      '目的端口',
      '目的端模块',
      '用途',
      '逻辑组',
      '线缆类型',
      '标签',
      '长度(m)',
      '备注'
    ])
    const cells = card.findAll('tbody tr td').map((td) => td.text())
    expect(cells).toEqual([
      'ATCB034-RDN-S5732-Access-1-A',
      'GE1/0/1',
      'GE-SFP-Copper-RJ45 (千兆光电模块)',
      'ATCB034-RDN-SPS-1-A',
      'port1',
      'RJ45内置电口',
      'normal',
      'Eth-Trunk1',
      'Cat6非屏蔽网线',
      '-',
      '3m',
      '核心上联链路'
    ])
    expect(state.bundleColumns.map((c: any) => c.title)).toContain('备注')

    // 2. Switching hover to pure RJ45 edge restores previous zIndex & promotes new edge
    graph.emitMock('edge:mouseenter', { edge: rj45Edge })
    await flushPromises()
    expect(mixEdge.getZIndex()).toBe(6)
    expect(rj45Edge.getZIndex()).toBe(50)
    const rjCells = wrapper.findAll('[data-testid="hover-link-detail-card"] tbody tr td').map((td) => td.text())
    expect(rjCells[2]).toBe('RJ45内置电口')
    expect(rjCells[5]).toBe('RJ45内置电口')
    expect(rjCells[11]).toBe('-')

    // 3. Preview mode ignores Delete while hovering
    mockDialogWarning.mockClear()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Delete' }))
    await flushPromises()
    expect(mockDialogWarning).not.toHaveBeenCalled()

    // 3b. Pointer reconciliation catches X6's lost mouseleave during a fast sweep
    const wrapperEl = wrapper.find('.canvas-wrapper').element as HTMLElement
    const rectSpy = vi.spyOn(wrapperEl, 'getBoundingClientRect').mockReturnValue({
      x: 0, y: 0, left: 0, top: 0, right: 1000, bottom: 800, width: 1000, height: 800, toJSON: () => ({})
    } as DOMRect)
    const fakeEdgeEl = (id: string) => {
      const el = document.createElement('div')
      el.className = 'x6-edge'
      el.setAttribute('data-cell-id', id)
      return el
    }
    let hitTarget: Element = fakeEdgeEl(mixEdge.id)
    Object.defineProperty(document, 'elementFromPoint', { configurable: true, value: () => hitTarget })
    try {
      // Sweep directly onto the other edge: hover follows the real pointer target and restores the old edge.
      window.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: 120, clientY: 120 }))
      await flushPromises()
      expect(state.hoveredEdgeId).toBe(mixEdge.id)
      expect(rj45Edge.getZIndex()).toBe(6)
      expect(mixEdge.getZIndex()).toBe(50)

      // Sweep off onto blank canvas: stale card, highlight and zIndex must all clear.
      hitTarget = document.body
      mixEdge.setAttrs.mockClear()
      window.dispatchEvent(new MouseEvent('mousemove', { bubbles: true, clientX: 300, clientY: 300 }))
      await flushPromises()
      expect(state.hoveredEdgeId).toBeNull()
      expect(mixEdge.getZIndex()).toBe(6)
      expect(wrapper.find('[data-testid="hover-link-detail-card"]').exists()).toBe(false)
      expect(mixEdge.setAttrs).toHaveBeenCalledWith(expect.objectContaining({
        line: expect.objectContaining({ filter: 'none' })
      }))

      // Leaving the canvas wrapper also clears hover immediately.
      graph.emitMock('edge:mouseenter', { edge: mixEdge })
      await flushPromises()
      expect(state.hoveredEdgeId).toBe(mixEdge.id)
      await wrapper.find('.canvas-wrapper').trigger('mouseleave')
      await flushPromises()
      expect(state.hoveredEdgeId).toBeNull()
      expect(mixEdge.getZIndex()).toBe(6)
      expect(wrapper.find('[data-testid="hover-link-detail-card"]').exists()).toBe(false)
    } finally {
      rectSpy.mockRestore()
      delete (document as any).elementFromPoint
    }
    // Restore rj45 hover for the Delete confirmation steps.
    graph.emitMock('edge:mouseenter', { edge: rj45Edge })
    await flushPromises()
    expect(state.hoveredEdgeId).toBe(rj45Edge.id)

    // 4. Switch to select mode -> pressing Delete while hovering opens confirm dialog; cancel does not delete
    state.setInteractionMode('select')
    mockDialogWarning.mockClear()
    vi.mocked(api.deleteLink).mockClear()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Delete' }))
    await flushPromises()
    expect(mockDialogWarning).toHaveBeenCalledTimes(1)
    const firstOpts = mockDialogWarning.mock.calls[0]![0]
    firstOpts.onNegativeClick?.()
    expect(api.deleteLink).not.toHaveBeenCalled()

    // 5. Confirming Delete deletes the snapshotted link even after mouseleave
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Delete' }))
    await flushPromises()
    expect(mockDialogWarning).toHaveBeenCalledTimes(2)
    const secondOpts = mockDialogWarning.mock.calls[1]![0]
    graph.emitMock('edge:mouseleave', { edge: rj45Edge })
    await flushPromises()
    expect(rj45Edge.getZIndex()).toBe(6)
    expect(wrapper.find('[data-testid="hover-link-detail-card"]').exists()).toBe(false)
    await secondOpts.onPositiveClick()
    expect(api.deleteLink).toHaveBeenCalledWith('p_hover', 'lnk_rj45')

    // 6. Normal mode single-click emits edit-link directly without opening bundle modal
    graph.emitMock('edge:mouseenter', { edge: mixEdge })
    await flushPromises()
    expect(state.hoveredEdgeId).toBe(mixEdge.id)
    state.bundleDialogVisible = false
    graph.emitMock('edge:click', { edge: mixEdge })
    await flushPromises()
    expect(state.hoveredEdgeId).toBeNull()
    expect(wrapper.find('[data-testid="hover-link-detail-card"]').exists()).toBe(false)
    expect(state.bundleDialogVisible).toBe(false)
    expect(canvasComp.emitted('edit-link')?.[0]?.[0]).toMatchObject({ id: 'lnk_copper_mix' })
    expect(mixEdge.getZIndex()).toBe(6)
  })
})
