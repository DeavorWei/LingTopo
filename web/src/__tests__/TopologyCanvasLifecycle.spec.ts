import { describe, it, expect, beforeEach, afterEach, vi } from 'vitest'
import { mount, flushPromises } from '@vue/test-utils'
import { createPinia, setActivePinia } from 'pinia'
import { defineComponent, h, nextTick, ref } from 'vue'
import { NDialogProvider, NMessageProvider, NNotificationProvider } from 'naive-ui'
import TopologyCanvas from '@/components/TopologyCanvas.vue'
import { useWorkspaceStore } from '@/stores/workspace'
import { api } from '@/api/client'
import { canSendSessionRequest, sessionWriteHeaders, setAuthSession } from '@/api/auth_session'
import type { CanvasAnnotation, ProjectDevice } from '@/types/models'
import { feLogger } from '@/utils/fe_logger'
import { CANVAS_PREFS_STORAGE_KEY, CARD_NODE_W, COMPACT_ICON_W, DEFAULT_CANVAS_PREFS } from '@/utils/canvas_theme'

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
          return keys.reduce((value: any, key) => value?.[key], cfg)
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
        getPosition: () => ({ x: curX, y: curY }),
        getSize: () => ({ width: curW, height: curH }),
        getBBox: () => ({
          x: curX,
          y: curY,
          width: curW,
          height: curH,
          center: { x: curX + curW / 2, y: curY + curH / 2 }
        }),
        attr: vi.fn(),
        setAttrs: vi.fn((patch: Record<string, any>) => {
          cfg.attrs = cfg.attrs || {}
          for (const [k, v] of Object.entries(patch || {})) {
            if (v && typeof v === 'object' && !Array.isArray(v)) {
              cfg.attrs[k] = { ...(cfg.attrs[k] || {}), ...v }
            } else {
              cfg.attrs[k] = v
            }
          }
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
      const edge = {
        id: cfg?.id || 'e1',
        cfg,
        isNode: () => false,
        isEdge: () => true,
        isVisible: () => cfg.visible !== false,
        show: vi.fn(() => { cfg.visible = true }),
        hide: vi.fn(() => { cfg.visible = false }),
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
        setAttrs: vi.fn((patch: Record<string, any>) => {
          cfg.attrs = cfg.attrs || {}
          for (const [k, v] of Object.entries(patch || {})) {
            if (v && typeof v === 'object' && !Array.isArray(v)) {
              cfg.attrs[k] = { ...(cfg.attrs[k] || {}), ...v }
            } else {
              cfg.attrs[k] = v
            }
          }
        }),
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
    clientToLocal = vi.fn(({ x, y }: { x: number; y: number }) => ({ x, y }))
    localToGraph = vi.fn((x: number, y: number) => ({ x, y }))
    // Mock views already return model-space bounds; the viewport transform is identity.
    graphToLocal = vi.fn((rect: import('@antv/x6').Rectangle.RectangleLike) => actual.Rectangle.create(rect))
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
    applyCanvasLayout: vi.fn(),
    deleteCanvasLayout: vi.fn(),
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

describe('TopologyCanvas.vue keep-alive & lifecycle guards', () => {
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
    const state = (wrapper.findComponent(TopologyCanvas).vm as any)?.$.setupState
    state?.setInteractionMode?.('select')
    return { wrapper, active, canvasRef }
  }

  it.each([
    { name: 'default preferences', savedPrefs: null, nodeWidth: COMPACT_ICON_W, background: '#f8fafc' },
    { name: 'saved preferences', savedPrefs: { nodeStyle: 'card', canvasTheme: 'dark_tech' }, nodeWidth: CARD_NODE_W, background: '#0f172a' }
  ])('builds the initial graph only once with $name', async ({ savedPrefs, nodeWidth, background }) => {
    showProject('A', savedPrefs)
    mountCanvas()
    await flushPromises()

    expect(mockGraphInstances).toHaveLength(1)
    const graph = mockGraphInstances[0]
    expect(graph.opts.async).toBe(false)
    expect(graph.opts.background).toEqual({ color: background })
    expect(graph.resetCells).toHaveBeenCalledExactlyOnceWith([])
    expect(graph.addNode.mock.calls.filter(([config]: any[]) => config.data?.deviceId || config.data?.annotationId)
      .map(([config]: any[]) => config.id)).toEqual(['shared', 'ann_node_shared'])
    expect(graph.getCellById('__canvas_view_history__').isVisible()).toBe(false)
    expect(graph.getCellById('shared').getSize().width).toBe(nodeWidth)
  })

  it.each([true, false])('preserves cells for an equivalent preference object while active=%s', async (isActive) => {
    const savedPrefs = { canvasTheme: 'pure_white', nodeStyle: 'compact', labelFields: { model: true, mgmt_ip: true } }
    const store = showProject('A', savedPrefs)
    const { active, canvasRef } = mountCanvas()
    await flushPromises()
    const graph = mockGraphInstances[0]
    const deviceNode = graph.getCellById('shared')
    const annotationNode = graph.getCellById('ann_node_shared')
    active.value = isActive
    await flushPromises()
    graph.resetCells.mockClear()
    graph.addNode.mockClear()

    const previousPrefs = store.savedCanvasPrefs
    // Equivalent nested values and a different insertion order must not rebuild cells.
    store.savedCanvasPrefs = { labelFields: { mgmt_ip: true, model: true }, nodeStyle: 'compact', canvasTheme: 'pure_white' }
    expect(store.savedCanvasPrefs).not.toBe(previousPrefs)
    await flushPromises()
    expect(graph.resetCells).not.toHaveBeenCalled()
    active.value = true
    await flushPromises()

    expect(graph.resetCells).not.toHaveBeenCalled()
    expect(graph.addNode).not.toHaveBeenCalled()
    expect(graph.getCellById('shared')).toBe(deviceNode)
    expect(graph.getCellById('ann_node_shared')).toBe(annotationNode)
    await canvasRef.value.flushPendingSaves()
    expect(api.saveCanvasPrefs).not.toHaveBeenCalled()
  })

  it.each([
    { name: 'null', savedPrefs: null },
    { name: 'an empty object', savedPrefs: {} },
    {
      name: 'unknown fields and invalid enums',
      savedPrefs: {
        nodeStyle: 'unsupported', canvasTheme: 'unsupported', gridMode: 'unsupported', frameGroupMode: 'unsupported',
        unknownPreference: true, labelFields: { unknownLabel: true }
      }
    }
  ])('keeps default cells when remote preferences normalize from $name', async ({ savedPrefs }) => {
    const store = showProject('A', structuredClone(DEFAULT_CANVAS_PREFS))
    const { canvasRef } = mountCanvas()
    await flushPromises()
    const graph = mockGraphInstances[0]
    const deviceNode = graph.getCellById('shared')
    const annotationNode = graph.getCellById('ann_node_shared')
    const previousPrefs = store.savedCanvasPrefs
    graph.resetCells.mockClear()
    graph.addNode.mockClear()

    store.savedCanvasPrefs = savedPrefs
    expect(store.savedCanvasPrefs).not.toBe(previousPrefs)
    await flushPromises()

    expect(graph.resetCells).not.toHaveBeenCalled()
    expect(graph.addNode).not.toHaveBeenCalled()
    expect(graph.getCellById('shared')).toBe(deviceNode)
    expect(graph.getCellById('ann_node_shared')).toBe(annotationNode)
    expect(store.aggregateLinksMode).toBe(false)
    await canvasRef.value.flushPendingSaves()
    expect(api.saveCanvasPrefs).not.toHaveBeenCalled()
    expect(localStorage.getItem(CANVAS_PREFS_STORAGE_KEY + ':A')).toBeNull()
  })

  it('applies an in-place mutation of nested remote label preferences without saving it back', async () => {
    const store = showProject('A', { nodeStyle: 'card', labelFields: { hostname: true } })
    const { canvasRef } = mountCanvas()
    await flushPromises()
    const graph = mockGraphInstances[0]
    const deviceNode = graph.getCellById('shared')
    expect(deviceNode.cfg.attrs.hostText.text).toBe('A')
    const previousPrefs = store.savedCanvasPrefs!
    const previousLabelFields = previousPrefs.labelFields
    deviceNode.setAttrs.mockClear()

    store.savedCanvasPrefs!.labelFields.hostname = false
    expect(store.savedCanvasPrefs).toBe(previousPrefs)
    expect(store.savedCanvasPrefs!.labelFields).toBe(previousLabelFields)
    await flushPromises()

    const currentDeviceNode = graph.getCellById('shared')
    const hostTextUpdates = currentDeviceNode.setAttrs.mock.calls
      .map(([attrs]: any[]) => attrs.hostText?.text)
      .filter((text: string | undefined) => text !== undefined)
    expect(hostTextUpdates.at(-1) ?? currentDeviceNode.cfg.attrs.hostText.text).toBe('CE6881')
    await canvasRef.value.flushPendingSaves()
    expect(api.saveCanvasPrefs).not.toHaveBeenCalled()
  })

  it('still syncs structural changes arriving with equivalent remote preferences', async () => {
    const savedPrefs = { nodeStyle: 'compact', canvasTheme: 'pure_white' }
    const store = showProject('A', savedPrefs)
    mountCanvas()
    await flushPromises()
    const graph = mockGraphInstances[0]
    graph.resetCells.mockClear()

    store.savedCanvasPrefs = { ...savedPrefs }
    store.devices = [makeDevice('shared', 'updated-device', 30, 40), makeDevice('new-device', 'new-device', 50, 60)]
    store.annotations = [makeAnnotation('new-annotation', 70, 80)]
    await flushPromises()

    expect(graph.resetCells).toHaveBeenCalledExactlyOnceWith([])
    expect(graph.getCellById('shared').getPosition()).toEqual({ x: 30, y: 40 })
    expect(graph.getCellById('new-device').getPosition()).toEqual({ x: 50, y: 60 })
    expect(graph.getCellById('ann_node_new-annotation').getPosition()).toEqual({ x: 70, y: 80 })
    expect(graph.getCellById('ann_node_shared')).toBeNull()
  })

  it.each([true, false])('syncs new structure with changed card preferences in the same tick (preferences first=%s)', async (prefsFirst) => {
    const store = showProject('A', {
      nodeStyle: 'card', labelFields: { hostname: true }, canvasTheme: 'pure_white', gridMode: 'dot'
    })
    const { wrapper, canvasRef } = mountCanvas()
    await flushPromises()
    const graph = mockGraphInstances[0]
    graph.resetCells.mockClear()
    graph.drawBackground.mockClear()

    const applyPreferences = () => {
      store.savedCanvasPrefs = {
        nodeStyle: 'card', labelFields: { hostname: false, model: true }, canvasTheme: 'dark_tech', gridMode: 'none'
      }
    }
    const applyStructure = () => {
      store.devices = [makeDevice('shared', 'updated-device', 30, 40), makeDevice('new-device', 'new-device', 50, 60)]
      store.annotations = [makeAnnotation('new-annotation', 70, 80)]
    }
    if (prefsFirst) {
      applyPreferences()
      applyStructure()
    } else {
      applyStructure()
      applyPreferences()
    }
    await flushPromises()

    expect(graph.getCellById('new-device')).not.toBeNull()
    expect(graph.getCellById('ann_node_new-annotation')).not.toBeNull()
    expect(graph.resetCells).toHaveBeenCalledExactlyOnceWith([])
    expect(graph.getCellById('shared').getPosition()).toEqual({ x: 30, y: 40 })
    expect(graph.getCellById('shared').cfg.attrs.hostText.text).toBe('CE6881')
    expect(graph.getCellById('new-device').getPosition()).toEqual({ x: 50, y: 60 })
    expect(graph.getCellById('ann_node_new-annotation').getPosition()).toEqual({ x: 70, y: 80 })
    expect(graph.getCellById('ann_node_shared')).toBeNull()
    expect(graph.drawBackground).toHaveBeenLastCalledWith({ color: '#0f172a' })
    expect(graph.hideGrid).toHaveBeenCalled()
    expect(wrapper.find('.canvas-wrapper').classes()).toContain('dark-stage')
    await canvasRef.value.flushPendingSaves()
    expect(api.saveCanvasPrefs).not.toHaveBeenCalled()
  })

  it('preserves cells when a compensation snapshot repeats the current project and preferences', async () => {
    const store = showProject('A', { canvasTheme: 'pure_white', labelFields: { model: true } })
    const { canvasRef } = mountCanvas()
    await flushPromises()
    const graph = mockGraphInstances[0]
    const deviceNode = graph.getCellById('shared')
    const annotationNode = graph.getCellById('ann_node_shared')
    const previousDevice = store.devices[0]
    const previousAnnotation = store.annotations[0]
    const previousPrefs = store.savedCanvasPrefs
    vi.mocked(api.getProjectSnapshot).mockResolvedValueOnce(JSON.parse(JSON.stringify({
      project: store.currentProject,
      devices: store.devices,
      links: store.links,
      racks: store.racks,
      canvas: {
        annotations: store.annotations,
        viewport: store.savedViewport,
        prefs: store.savedCanvasPrefs,
        layouts: store.canvasLayouts,
        active_layout_id: store.activeCanvasLayoutId
      }
    })))
    graph.resetCells.mockClear()
    graph.addNode.mockClear()

    // The WebSocket handshake compensation uses this real store merge path.
    await store.reloadProjectAll()
    await flushPromises()

    expect(api.getProjectSnapshot).toHaveBeenCalledExactlyOnceWith('A')
    expect(store.devices[0]).not.toBe(previousDevice)
    expect(store.annotations[0]).not.toBe(previousAnnotation)
    expect(store.savedCanvasPrefs).not.toBe(previousPrefs)
    expect(graph.resetCells).not.toHaveBeenCalled()
    expect(graph.addNode).not.toHaveBeenCalled()
    expect(graph.getCellById('shared')).toBe(deviceNode)
    expect(graph.getCellById('ann_node_shared')).toBe(annotationNode)
    await canvasRef.value.flushPendingSaves()
    expect(api.saveCanvasPrefs).not.toHaveBeenCalled()
  })

  it.each([true, false])('applies changed remote preferences while active=%s without saving them back', async (isActive) => {
    const store = showProject('A', { nodeStyle: 'compact', canvasTheme: 'pure_white' })
    const { wrapper, active, canvasRef } = mountCanvas()
    await flushPromises()
    const graph = mockGraphInstances[0]
    expect(graph.getCellById('shared').getSize().width).toBe(COMPACT_ICON_W)
    active.value = isActive
    await flushPromises()
    graph.resetCells.mockClear()
    graph.drawBackground.mockClear()

    store.savedCanvasPrefs = { nodeStyle: 'card', canvasTheme: 'dark_tech', gridMode: 'none', aggregateLinksMode: true }
    await flushPromises()
    if (!isActive) expect(graph.resetCells).not.toHaveBeenCalled()
    active.value = true
    await flushPromises()

    expect(graph.resetCells).toHaveBeenCalledExactlyOnceWith([])
    expect(graph.getCellById('shared').getSize().width).toBe(CARD_NODE_W)
    expect(graph.drawBackground).toHaveBeenLastCalledWith({ color: '#0f172a' })
    expect(graph.hideGrid).toHaveBeenCalled()
    expect(wrapper.find('.canvas-wrapper').classes()).toContain('dark-stage')
    expect(store.aggregateLinksMode).toBe(true)
    await canvasRef.value.flushPendingSaves()
    expect(api.saveCanvasPrefs).not.toHaveBeenCalled()
  })

  it('isolates a project switch even when preferences and graph content are identical', async () => {
    const savedPrefs = { nodeStyle: 'card', canvasTheme: 'pure_white' }
    const store = showProject('A', savedPrefs)
    store.devices = [makeDevice('shared', 'same-device', 10, 20)]
    store.savedViewport = { tx: 10, ty: 20, zoom: 1.1 }
    mountCanvas()
    await flushPromises()
    const graph = mockGraphInstances[0]
    const previousDeviceNode = graph.getCellById('shared')
    const previousAnnotationNode = graph.getCellById('ann_node_shared')
    graph.resetCells.mockClear()
    graph.translate.mockClear()
    graph.zoomTo.mockClear()

    showProject('B', { ...savedPrefs })
    store.devices = [makeDevice('shared', 'same-device', 10, 20)]
    store.savedViewport = { tx: 70, ty: 80, zoom: 1.4 }
    await flushPromises()

    expect(store.currentProject?.id).toBe('B')
    expect(mockGraphInstances).toHaveLength(1)
    expect(graph.resetCells).toHaveBeenCalledExactlyOnceWith([])
    expect(graph.getCellById('shared')).not.toBe(previousDeviceNode)
    expect(graph.getCellById('ann_node_shared')).not.toBe(previousAnnotationNode)
    expect(graph.getCellById('shared').getPosition()).toEqual({ x: 10, y: 20 })
    expect(graph.getCellById('shared').getSize().width).toBe(CARD_NODE_W)
    // Dirty-view snapshots also call the zero-argument getter; assert every viewport write.
    expect(graph.translate.mock.calls.filter((args: unknown[]) => args.length > 0)).toEqual([[70, 80]])
    expect(graph.zoomTo).toHaveBeenLastCalledWith(1.4)
  })

  it('isolates keyboard shortcuts, blocks zero-size ResizeObserver, flushes positions, and defers sync when inactive', async () => {
    const store = useWorkspaceStore()
    store.currentProject = {
      id: 'proj_canvas',
      name: 'Canvas Proj',
      db_filename: 'canvas.ltopo',
      project_code: 'C01',
      customer: '',
      author: '',
      version: 'v1.0',
      description: '',
      device_count: 1,
      link_count: 0,
      last_opened_at: '',
      created_at: '',
      updated_at: ''
    }
    store.devices = [makeDevice('dev_1', 'SW-01', 100, 120)]
    store.selectedDeviceIds = ['dev_1']
    store.selectedDeviceId = 'dev_1'

    const { wrapper, active, canvasRef } = mountCanvas(true)
    await flushPromises()
    expect(mockGraphInstances.length).toBe(1)
    const graph = mockGraphInstances[0]

    // The available wrapper follows layout even when X6 fixes the stage size.
    const wrapperEl = wrapper.find('.canvas-wrapper').element as HTMLElement
    Object.defineProperty(wrapperEl, 'clientWidth', { configurable: true, value: 1000 })
    Object.defineProperty(wrapperEl, 'clientHeight', { configurable: true, value: 600 })

    // Simulate node move (queues pendingPositions with 300ms debounce)
    const mockNode = {
      id: 'dev_1',
      getData: () => ({ deviceId: 'dev_1' }),
      getPosition: () => ({ x: 355, y: 266 })
    }
    graph.emitMock('node:moved', { node: mockNode })

    // Switch active: true -> false: must immediately flush pendingPositions!
    active.value = false
    await flushPromises()
    expect(api.patchPositions).toHaveBeenCalledTimes(1)
    expect(api.patchPositions).toHaveBeenCalledWith('proj_canvas', [
      { id: 'dev_1', on_canvas: true, canvas_x: 355, canvas_y: 266 }
    ])

    // While inactive: Ctrl+Z, Ctrl+A, Ctrl+D, Delete on window must NOT invoke graph methods or remove/clone
    graph.undo.mockClear()
    graph.resetSelection.mockClear()
    vi.mocked(api.patchPositions).mockClear()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'z', ctrlKey: true }))
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'a', ctrlKey: true }))
    window.dispatchEvent(new KeyboardEvent('keydown', { key: 'Delete' }))
    await flushPromises()
    expect(graph.undo).not.toHaveBeenCalled()
    expect(graph.resetSelection).not.toHaveBeenCalled()
    expect(api.patchPositions).not.toHaveBeenCalled()

    // ResizeObserver fired while inactive OR zero-sized must NOT call graph.resize
    graph.resize.mockClear()
    for (const cb of mockResizeCallbacks) cb([], {} as any)
    expect(graph.resize).not.toHaveBeenCalled()

    // Mutate store.devices while inactive: resetCells must be deferred!
    graph.resetCells.mockClear()
    store.devices = [makeDevice('dev_1', 'SW-01', 355, 266), makeDevice('dev_2', 'SW-02', 500, 120)]
    await flushPromises()
    expect(graph.resetCells).not.toHaveBeenCalled()

    // Offscreen capture preparation syncs deferred graph & resizes to 1440x900
    canvasRef.value.prepareOffscreenCapture(1440, 900)
    expect(graph.resetCells).toHaveBeenCalledTimes(1)
    expect(graph.resize).toHaveBeenCalledWith(1440, 900)
    expect(graph.zoomToRect).toHaveBeenCalled()

    // Switch back to active: true -> false -> mutating -> true triggers deferred sync cleanly
    graph.resetCells.mockClear()
    store.devices = [makeDevice('dev_1', 'SW-01', 355, 266)]
    await flushPromises()
    expect(graph.resetCells).not.toHaveBeenCalled()

    graph.resize.mockClear()
    active.value = true
    await flushPromises()
    expect(graph.resize).toHaveBeenCalledWith(1000, 600)
    expect(graph.resetCells).toHaveBeenCalledTimes(1)

    wrapper.unmount()
  })

  it('temporarily switches select and box_select to hand panning while holding Space and restores on keyup or blur', async () => {
    const store = useWorkspaceStore()
    store.currentProject = {
      id: 'proj_space',
      name: 'Space Proj',
      db_filename: 'space.ltopo',
      project_code: 'S01',
      customer: '',
      author: '',
      version: 'v1.0',
      description: '',
      device_count: 1,
      link_count: 0,
      last_opened_at: '',
      created_at: '',
      updated_at: ''
    }
    store.devices = [makeDevice('dev_1', 'SW-01', 120, 140)]

    const { wrapper } = mountCanvas(true, true)
    await flushPromises()
    const graph = mockGraphInstances[0]
    const canvasRoot = wrapper.find('.canvas-wrapper')

    const selectBtn = wrapper.find('.canvas-tool-strip .tool-btn[data-tool-mode="select"]')
    const boxSelectBtn = wrapper.find('.canvas-tool-strip .tool-btn[data-tool-mode="box_select"]')
    const connectBtn = wrapper.find('.canvas-tool-strip .tool-btn[data-tool-mode="connect"]')

    // In select mode, pressing Space activates temporary hand panning & disables selection/nodeMovable
    graph.enablePanning.mockClear()
    graph.disableSelection.mockClear()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', code: 'Space', cancelable: true }))
    await flushPromises()
    expect(canvasRoot.classes()).toContain('space-pan-active')
    expect(selectBtn.classes()).toContain('active')
    expect(selectBtn.classes()).toContain('temp-hand')
    expect(selectBtn.text()).toContain('抓手')
    expect(wrapper.find('.box-select-hint').text()).toContain('松开 Space 恢复选择')
    expect(graph.disableSelection).toHaveBeenCalled()
    expect(graph.enablePanning).toHaveBeenCalled()
    expect(graph.opts.interacting.nodeMovable()).toBe(false)

    // Release Space -> restores select mode cleanly
    graph.enableSelection.mockClear()
    window.dispatchEvent(new KeyboardEvent('keyup', { key: ' ', code: 'Space', cancelable: true }))
    await flushPromises()
    expect(canvasRoot.classes()).not.toContain('space-pan-active')
    expect(selectBtn.classes()).toContain('active')
    expect(selectBtn.text()).toContain('选择')
    expect(wrapper.find('.box-select-hint').exists()).toBe(false)
    expect(graph.enableSelection).toHaveBeenCalled()
    expect(graph.opts.interacting.nodeMovable()).toBe(true)

    // In connect mode, Space must NOT activate temporary hand panning
    await connectBtn.trigger('click')
    await flushPromises()
    window.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', code: 'Space', cancelable: true }))
    await flushPromises()
    expect(canvasRoot.classes()).not.toContain('space-pan-active')
    await selectBtn.trigger('click')
    await flushPromises()

    // Switch to box_select mode
    await boxSelectBtn.trigger('click')
    await flushPromises()
    expect(boxSelectBtn.classes()).toContain('active')
    expect(canvasRoot.classes()).toContain('box-select-cursor')
    expect(graph.disablePanning).toHaveBeenCalled()
    expect(graph.enableRubberband).toHaveBeenCalled()
    expect(graph.opts.interacting.nodeMovable()).toBe(true)

    // Space inside an editable input must be ignored
    const fakeInput = document.createElement('input')
    document.body.appendChild(fakeInput)
    fakeInput.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', code: 'Space', bubbles: true, cancelable: true }))
    await flushPromises()
    expect(canvasRoot.classes()).not.toContain('space-pan-active')
    fakeInput.remove()

    // Press Space while box_select button has focus -> activates temporary hand panning & prevents default
    graph.enablePanning.mockClear()
    graph.disableRubberband.mockClear()
    graph.disableSelection.mockClear()
    const spaceDown = new KeyboardEvent('keydown', { key: ' ', code: 'Space', bubbles: true, cancelable: true })
    boxSelectBtn.element.dispatchEvent(spaceDown)
    await flushPromises()

    expect(spaceDown.defaultPrevented).toBe(true)
    expect(canvasRoot.classes()).toContain('space-pan-active')
    expect(canvasRoot.classes()).not.toContain('box-select-cursor')
    expect(boxSelectBtn.classes()).toContain('active')
    expect(boxSelectBtn.classes()).toContain('temp-hand')
    expect(boxSelectBtn.text()).toContain('抓手')
    expect(wrapper.find('.box-select-hint').text()).toContain('松开 Space 恢复框选')
    expect(graph.disableRubberband).toHaveBeenCalled()
    expect(graph.disableSelection).toHaveBeenCalled()
    expect(graph.enablePanning).toHaveBeenCalled()
    expect(graph.opts.interacting.nodeMovable()).toBe(false)

    // Release Space -> restores box_select mode cleanly
    graph.disablePanning.mockClear()
    graph.enableSelection.mockClear()
    graph.enableRubberband.mockClear()
    window.dispatchEvent(new KeyboardEvent('keyup', { key: ' ', code: 'Space', cancelable: true }))
    await flushPromises()

    expect(canvasRoot.classes()).not.toContain('space-pan-active')
    expect(canvasRoot.classes()).toContain('box-select-cursor')
    expect(boxSelectBtn.classes()).toContain('active')
    expect(boxSelectBtn.text()).toContain('框选')
    expect(graph.disablePanning).toHaveBeenCalled()
    expect(graph.enableSelection).toHaveBeenCalled()
    expect(graph.enableRubberband).toHaveBeenCalled()
    expect(graph.opts.interacting.nodeMovable()).toBe(true)

    // Press Space again then blur window -> restores box_select mode safely
    window.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', code: 'Space', cancelable: true }))
    await flushPromises()
    expect(canvasRoot.classes()).toContain('space-pan-active')

    window.dispatchEvent(new Event('blur'))
    await flushPromises()
    expect(canvasRoot.classes()).not.toContain('space-pan-active')
    expect(canvasRoot.classes()).toContain('box-select-cursor')

    wrapper.unmount()
  })

  it('highlights hovered devices in connect mode with halo, floating hint, and full-port warning', async () => {
    const store = useWorkspaceStore()
    store.currentProject = {
      id: 'proj_connect',
      name: 'Connect Proj',
      db_filename: 'connect.ltopo',
      project_code: 'L01',
      customer: '',
      author: '',
      version: 'v1.0',
      description: '',
      device_count: 2,
      link_count: 0,
      last_opened_at: '',
      created_at: '',
      updated_at: ''
    }
    const dev1 = makeDevice('dev_1', 'CORE-SW-01', 160, 180)
    dev1.total_ports = 48
    dev1.used_ports = 8
    const dev2 = makeDevice('dev_2', 'FULL-SW-02', 420, 180)
    dev2.total_ports = 24
    dev2.used_ports = 24
    store.devices = [dev1, dev2]

    const { wrapper } = mountCanvas(true, true)
    await flushPromises()
    const graph = mockGraphInstances[0]
    const node1 = graph.getCellById('dev_1')
    const node2 = graph.getCellById('dev_2')
    expect(node1).toBeTruthy()
    expect(node2).toBeTruthy()

    const connectBtn = wrapper.find('.canvas-tool-strip .tool-btn[data-tool-mode="connect"]')
    await connectBtn.trigger('click')
    await flushPromises()
    expect(connectBtn.classes()).toContain('active')

    // Hover dev_1 (has free ports)
    node1.setAttrs.mockClear()
    graph.emitMock('node:mouseenter', { node: node1 })
    await flushPromises()

    expect(node1.setAttrs).toHaveBeenCalledWith(
      expect.objectContaining({
        card: expect.objectContaining({ stroke: '#2563eb' }),
        connectHalo: expect.objectContaining({ opacity: 1, stroke: '#2563eb' })
      })
    )
    const hint1 = wrapper.find('.connect-hover-hint')
    expect(hint1.exists()).toBe(true)
    expect(hint1.classes()).toContain('candidate')
    expect(hint1.text()).toContain('CORE-SW-01')
    expect(hint1.text()).toContain('空闲 40/48口')
    expect(hint1.text()).toContain('点击选源端口')

    // Leave dev_1
    node1.setAttrs.mockClear()
    graph.emitMock('node:mouseleave', { node: node1 })
    await flushPromises()

    expect(node1.setAttrs).toHaveBeenCalledWith(
      expect.objectContaining({
        connectHalo: { opacity: 0 }
      })
    )
    expect(wrapper.find('.connect-hover-hint').exists()).toBe(false)

    // Hover dev_2 (all ports occupied -> full warning)
    node2.setAttrs.mockClear()
    graph.emitMock('node:mouseenter', { node: node2 })
    await flushPromises()

    expect(node2.setAttrs).toHaveBeenCalledWith(
      expect.objectContaining({
        card: expect.objectContaining({ stroke: '#ef4444' }),
        connectHalo: expect.objectContaining({ opacity: 1, stroke: '#ef4444' })
      })
    )
    const hint2 = wrapper.find('.connect-hover-hint')
    expect(hint2.exists()).toBe(true)
    expect(hint2.classes()).toContain('full')
    expect(hint2.text()).toContain('FULL-SW-02')
    expect(hint2.text()).toContain('端口已满')

    // Exit connect mode clears hover highlight
    node2.setAttrs.mockClear()
    await connectBtn.trigger('click')
    await flushPromises()
    expect(wrapper.find('.connect-hover-hint').exists()).toBe(false)
    expect(node2.setAttrs).toHaveBeenCalledWith(
      expect.objectContaining({
        connectHalo: { opacity: 0 }
      })
    )

    wrapper.unmount()
  })

  it('persists selection-box multi-node drags on box:mouseup, preserves 0,0 coords, and flushes on unmount', async () => {
    const store = useWorkspaceStore()
    store.currentProject = {
      id: 'proj_persist',
      name: 'Persist Proj',
      db_filename: 'persist.ltopo',
      project_code: 'P02',
      customer: '',
      author: '',
      version: 'v1.0',
      description: '',
      device_count: 2,
      link_count: 0,
      last_opened_at: '',
      created_at: '',
      updated_at: ''
    }
    const devZero = makeDevice('dev_zero', 'ZERO-01', 0, 0)
    const devTwo = makeDevice('dev_two', 'TWO-02', 300, 220)
    store.devices = [devZero, devTwo]

    const { wrapper } = mountCanvas(true)
    await flushPromises()
    const graph = mockGraphInstances[0]
    const nZero = graph.getCellById('dev_zero')
    const nTwo = graph.getCellById('dev_two')

    // Zero coordinates must NOT fall back to 160/140
    expect(nZero.getPosition()).toEqual({ x: 0, y: 0 })

    // Simulate selection-box drag moving both nodes (only emits node:change:position + box:mouseup, NOT node:moved)
    nZero.position(45, 65)
    nTwo.position(345, 285)
    graph.emitMock('node:change:position', { node: nZero })
    graph.emitMock('node:change:position', { node: nTwo })
    graph.emitMock('box:mouseup', {})

    // Immediately unmount before 180ms debounce fires -> onBeforeUnmount must flush all pending positions!
    wrapper.unmount()
    await flushPromises()

    expect(api.patchPositions).toHaveBeenCalledTimes(1)
    expect(api.patchPositions).toHaveBeenCalledWith(
      'proj_persist',
      expect.arrayContaining([
        { id: 'dev_zero', on_canvas: true, canvas_x: 45, canvas_y: 65 },
        { id: 'dev_two', on_canvas: true, canvas_x: 345, canvas_y: 285 }
      ])
    )
  })

  it('updates labelFields in-place via setAttrs without calling resetCells, and switches saved layouts', async () => {
    const store = useWorkspaceStore()
    store.currentProject = {
      id: 'proj_perf',
      name: 'Perf Proj',
      db_filename: 'perf.ltopo',
      project_code: 'P03',
      customer: '',
      author: '',
      version: 'v1.0',
      description: '',
      device_count: 2,
      link_count: 0,
      last_opened_at: '',
      created_at: '',
      updated_at: ''
    }
    const d1 = makeDevice('dev_1', 'SW-PERF-01', 100, 120)
    d1.mgmt_ip = '10.1.1.1'
    const d2 = makeDevice('dev_2', 'SW-PERF-02', 320, 120)
    store.devices = [d1, d2]
    store.canvasLayouts = [
      {
        id: 'tlay_demo',
        name: '演示视图1',
        description: '测试快速切换',
        device_count: 2,
        created_at: '2026-12-05 10:00:00',
        updated_at: '2026-12-05 10:00:00'
      }
    ]

    const { wrapper } = mountCanvas(true, true)
    await flushPromises()
    const graph = mockGraphInstances[0]
    const n1 = graph.getCellById('dev_1')
    expect(n1).toBeTruthy()

    graph.resetCells.mockClear()
    n1.setAttrs.mockClear()

    // Open 显示设置 popover and toggle 管理 IP checkbox
    const btns = wrapper.findAll('.canvas-hud-top button')
    const displayBtn = btns.find((b) => b.text().includes('显示设置'))
    expect(displayBtn).toBeTruthy()
    await displayBtn!.trigger('click')
    await flushPromises()

    const minimalPresetBtn = Array.from(document.querySelectorAll('button.mini-chip')).find((el) =>
      el.textContent?.includes('全量')
    ) as HTMLButtonElement | undefined
    expect(minimalPresetBtn).toBeTruthy()
    minimalPresetBtn!.click()
    await flushPromises()

    // In-place update must NOT destroy and recreate graph cells!
    expect(graph.resetCells).not.toHaveBeenCalled()
    expect(n1.setAttrs).toHaveBeenCalled()

    // Switch saved layout via 拓扑视图 popover
    vi.mocked(api.applyCanvasLayout).mockResolvedValue({
      layout: store.canvasLayouts[0],
      applied_devices: 2,
      skipped_devices: 0,
      viewport: { tx: 25, ty: 35, zoom: 1.2 },
      prefs: { nodeStyle: 'compact' }
    })
    vi.mocked(api.listDevices).mockResolvedValue([
      makeDevice('dev_1', 'SW-PERF-01', 500, 400),
      makeDevice('dev_2', 'SW-PERF-02', 700, 400)
    ])
    vi.mocked(api.getCanvasState).mockResolvedValue({
      viewport: { tx: 25, ty: 35, zoom: 1.2 },
      annotations: [],
      layouts: store.canvasLayouts,
      active_layout_id: 'tlay_demo'
    })

    const layoutBtn = wrapper.find('.layout-switcher-btn')
    await layoutBtn.trigger('click')
    await flushPromises()

    const layItem = document.querySelector('.layout-item') as HTMLElement | null
    expect(layItem).toBeTruthy()
    layItem!.click()
    await flushPromises()

    const state = (wrapper.findComponent(TopologyCanvas).vm as any).$.setupState
    expect(api.applyCanvasLayout).toHaveBeenCalledWith('proj_perf', 'tlay_demo')
    expect(graph.zoomToRect).toHaveBeenCalled()
    expect(graph.zoomTo).not.toHaveBeenCalledWith(1.2)
    expect(graph.translate).not.toHaveBeenCalledWith(25, 35)
    expect(state.prefs.labelFields.mgmt_ip).toBe(true)
    expect(state.prefs.labelFields.model).toBe(true)
    expect(store.activeCanvasLayoutId).toBe('tlay_demo')

    wrapper.unmount()
  })

  it('drags region and room frames in select mode to move all member devices together and persist positions', async () => {
    const store = useWorkspaceStore()
    store.currentProject = {
      id: 'proj_frame_drag',
      name: 'Frame Drag Proj',
      db_filename: 'frame.ltopo',
      project_code: 'FD1',
      customer: '',
      author: '',
      version: 'v1.0',
      description: '',
      device_count: 3,
      link_count: 0,
      last_opened_at: '',
      created_at: '',
      updated_at: ''
    }
    const d1 = makeDevice('dev_r1_1', 'A-SW-01', 100, 120)
    d1.region = '核心区'
    d1.room = 'A机房'
    const d2 = makeDevice('dev_r1_2', 'A-SW-02', 260, 120)
    d2.region = '核心区'
    d2.room = 'A机房'
    const d3 = makeDevice('dev_r2_1', 'B-SW-01', 600, 120)
    d3.region = '接入区'
    d3.room = 'B机房'
    store.devices = [d1, d2, d3]
    store.savedCanvasPrefs = { showRoomFrames: true, frameGroupMode: 'room' }

    const { wrapper, canvasRef } = mountCanvas(true, true)
    await flushPromises()
    const graph = mockGraphInstances[0]

    const frames = graph.getNodes().filter((n: any) => n.id.startsWith('room_frame_'))
    expect(frames.length).toBe(2)
    const frameA = frames.find((f: any) => (f.getData()?.memberDeviceIds || []).includes('dev_r1_1'))
    expect(frameA).toBeTruthy()
    expect(frameA.getData().isDraggableFrame).toBe(true)
    expect(frameA.getData().memberDeviceIds).toEqual(['dev_r1_1', 'dev_r1_2'])

    // Movable in select mode with move cursor, disabled in box_select & spacePanActive
    expect(graph.opts.interacting.nodeMovable({ cell: frameA })).toBe(true)
    expect(frameA.cfg.attrs.box.style.cursor).toBe('move')
    expect(wrapper.find('.canvas-wrapper').classes()).toContain('select-frame-drag')

    const boxSelectBtn = wrapper.find('.canvas-tool-strip .tool-btn[data-tool-mode="box_select"]')
    await boxSelectBtn.trigger('click')
    await flushPromises()
    expect(graph.opts.interacting.nodeMovable({ cell: frameA })).toBe(false)
    expect(frameA.setAttrs).toHaveBeenCalledWith(
      expect.objectContaining({
        box: { style: { pointerEvents: 'none', cursor: 'default' } }
      })
    )

    const selectBtn = wrapper.find('.canvas-tool-strip .tool-btn[data-tool-mode="select"]')
    await selectBtn.trigger('click')
    await flushPromises()
    expect(graph.opts.interacting.nodeMovable({ cell: frameA })).toBe(true)
    expect(frameA.setAttrs).toHaveBeenCalledWith(
      expect.objectContaining({
        box: { style: { pointerEvents: 'auto', cursor: 'move' } }
      })
    )

    // Hold Space in select mode -> disables frame dragging temporarily
    window.dispatchEvent(new KeyboardEvent('keydown', { key: ' ', code: 'Space', cancelable: true }))
    await flushPromises()
    expect(graph.opts.interacting.nodeMovable({ cell: frameA })).toBe(false)
    expect(frameA.setAttrs).toHaveBeenCalledWith(
      expect.objectContaining({
        box: { style: { pointerEvents: 'none', cursor: 'default' } }
      })
    )
    window.dispatchEvent(new KeyboardEvent('keyup', { key: ' ', code: 'Space', cancelable: true }))
    await flushPromises()
    expect(graph.opts.interacting.nodeMovable({ cell: frameA })).toBe(true)

    // Simulate dragging Frame A by (+110, +70)
    const startFramePos = frameA.getPosition()
    graph.emitMock('node:mousedown', { node: frameA })
    frameA.position(startFramePos.x + 110, startFramePos.y + 70)
    graph.emitMock('node:change:position', {
      node: frameA,
      previous: { x: startFramePos.x, y: startFramePos.y }
    })
    graph.emitMock('node:moved', { node: frameA })

    // Member devices moved by (+110, +70); Room B device unchanged
    expect(graph.getCellById('dev_r1_1').getPosition()).toEqual({ x: 210, y: 190 })
    expect(graph.getCellById('dev_r1_2').getPosition()).toEqual({ x: 370, y: 190 })
    expect(graph.getCellById('dev_r2_1').getPosition()).toEqual({ x: 600, y: 120 })

    // Flush positions -> persists both member devices cleanly
    vi.mocked(api.patchPositions).mockClear()
    await canvasRef.value.flushPositionsNow()
    expect(api.patchPositions).toHaveBeenCalledTimes(1)
    expect(api.patchPositions).toHaveBeenCalledWith(
      'proj_frame_drag',
      expect.arrayContaining([
        { id: 'dev_r1_1', on_canvas: true, canvas_x: 210, canvas_y: 190 },
        { id: 'dev_r1_2', on_canvas: true, canvas_x: 370, canvas_y: 190 }
      ])
    )

    wrapper.unmount()
  })

  async function persistenceCanvas() {
    const store = showProject('A', { canvasTheme: 'pure_white' })
    const { wrapper, canvasRef } = mountCanvas()
    await flushPromises()
    const state = (wrapper.findComponent(TopologyCanvas).vm as any).$.setupState
    return { store, wrapper, canvasRef, state, graph: mockGraphInstances[0] }
  }

  function move(graph: any, cellId: string, x: number, y: number) {
    const node = graph.getCellById(cellId)
    node.position(x, y)
    graph.emitMock('node:moved', { node })
  }

  it.each(['positions', 'viewport', 'prefs'] as const)('invalidates the real auth session after native %s keepalive returns 401', async (kind) => {
    const { state, canvasRef, graph } = await persistenceCanvas()
    setAuthSession({ enabled: true, authenticated: true, csrf_token: 'csrf-canvas' })
    const fetcher = vi.fn().mockResolvedValue({ status: 401, ok: false })
    vi.stubGlobal('fetch', fetcher)
    const authRequired = vi.fn()
    window.addEventListener('lingtopo:auth-required', authRequired)
    try {
      if (kind === 'positions') move(graph, 'shared', 30, 40)
      else if (kind === 'viewport') state.scheduleSaveViewport()
      else state.prefs.canvasTheme = 'dark_tech'
      await expect(canvasRef.value.flushPendingSaves(true)).rejects.toThrow()
      const endpoint = kind === 'positions' ? 'devices/positions' : `canvas/${kind}`
      expect(fetcher).toHaveBeenCalledExactlyOnceWith(`/api/v1/projects/A/${endpoint}`, expect.objectContaining({
        method: kind === 'positions' ? 'PATCH' : 'PUT',
        credentials: 'same-origin', keepalive: true,
        headers: expect.objectContaining({ 'Content-Type': 'application/json', 'X-LingTopo-Client': '1', 'X-LingTopo-CSRF': 'csrf-canvas' })
      }))
      expect(authRequired).toHaveBeenCalledOnce()
      expect(canSendSessionRequest()).toBe(false)
      expect(sessionWriteHeaders()).toEqual({})
      expect(api.patchPositions).not.toHaveBeenCalled()
      expect(api.saveCanvasViewport).not.toHaveBeenCalled()
      expect(api.saveCanvasPrefs).not.toHaveBeenCalled()
    } finally {
      window.removeEventListener('lingtopo:auth-required', authRequired)
    }
  })

  it.each([false, true])('orders canvas removal after an in-flight drag and revokes unsent movement (in-flight=%s)', async (inFlight) => {
    const { store, state, graph, canvasRef } = await persistenceCanvas()
    const first = deferred()
    const removal = deferred()
    if (inFlight) vi.mocked(api.patchPositions).mockReturnValueOnce(first.promise)
    vi.mocked(api.patchPositions).mockReturnValueOnce(removal.promise)
    vi.mocked(api.getProjectSnapshot).mockResolvedValue({ devices: [{ ...makeDevice('shared', 'A', 30, 40), on_canvas: false }], links: [], racks: [] } as any)
    const detachedNode = graph.getCellById('shared')
    move(graph, 'shared', 30, 40)
    const saving = inFlight ? canvasRef.value.flushPositionsNow() : Promise.resolve()
    await flushPromises()
    const removing = state.softRemoveDevicesFromCanvas([...store.devices])
    await flushPromises()
    expect(store.devices[0].on_canvas).toBe(false)
    // X6 may dispatch a queued event after its node has left the graph.
    detachedNode.position(70, 80)
    graph.emitMock('node:moved', { node: detachedNode })
    if (inFlight) {
      expect(api.patchPositions).toHaveBeenCalledTimes(1)
      first.resolve({ updated: 1 })
      await flushPromises()
    }
    expect(api.patchPositions).toHaveBeenCalledTimes(inFlight ? 2 : 1)
    removal.resolve({ updated: 1 })
    await Promise.all([saving, removing])
    await canvasRef.value.flushPendingSaves()
    const calls = vi.mocked(api.patchPositions).mock.calls
    expect(calls).toHaveLength(inFlight ? 2 : 1)
    expect(calls.at(-1)).toEqual(['A', [{ id: 'shared', on_canvas: false, canvas_x: 30, canvas_y: 40 }]])
    expect(store.devices[0]).toMatchObject({ on_canvas: false, canvas_x: 30, canvas_y: 40 })
  })

  it('rolls failed removal back after a pending snapshot has merged the membership overlay', async () => {
    const { store, state } = await persistenceCanvas()
    const request = deferred()
    vi.mocked(api.patchPositions).mockReturnValueOnce(request.promise)
    const removing = state.softRemoveDevicesFromCanvas([...store.devices])
    await flushPromises()
    store.devices = state.mergeQueuedDevices('A', [makeDevice('shared', 'remote', 10, 20)])
    expect(store.devices[0].on_canvas).toBe(false)
    request.reject(new Error('remove failed'))
    await removing
    expect(store.devices[0]).toMatchObject({ on_canvas: true, canvas_x: 10, canvas_y: 20 })
  })

  it('stops the remaining clone requests when A changes to B with the same device IDs', async () => {
    const { store, state } = await persistenceCanvas()
    store.devices.push(makeDevice('second', 'second'))
    const request = deferred()
    vi.mocked(api.cloneDevice).mockReturnValueOnce(request.promise)
    const copying = state.cloneDeviceList(['shared', 'second'])
    await flushPromises()
    showProject('B')
    await flushPromises()
    request.resolve({})
    await copying
    expect(api.cloneDevice).toHaveBeenCalledExactlyOnceWith('A', 'shared', 45, 45)
    expect(api.getProjectSnapshot).not.toHaveBeenCalled()
    expect(store.devices[0].hostname).toBe('B')
  })

  it.each([false, true])('rolls device Q2 failure back to the last API-confirmed position (Q1 success=%s)', async (firstSucceeds) => {
    const { store, canvasRef, graph } = await persistenceCanvas()
    const first = deferred()
    const second = deferred()
    vi.mocked(api.patchPositions).mockImplementationOnce(() => first.promise).mockImplementationOnce(() => second.promise)
    move(graph, 'shared', 30, 40)
    const firstFlush = canvasRef.value.flushPositionsNow()
    await flushPromises()
    move(graph, 'shared', 50, 60)
    const secondFlush = canvasRef.value.flushPositionsNow()
    expect(api.patchPositions).toHaveBeenCalledTimes(1)
    if (firstSucceeds) first.resolve({ updated: 1 })
    else first.reject(new Error('first disk failure'))
    await firstFlush
    await flushPromises()
    expect(api.patchPositions).toHaveBeenCalledTimes(2)
    expect(store.devices[0].canvas_x).toBe(50)
    expect(graph.getCellById('shared').getPosition()).toEqual({ x: 50, y: 60 })
    const flush = canvasRef.value.flushPendingSaves()
    const rejected = expect(flush).rejects.toThrow('second disk failure')
    second.reject(new Error('second disk failure'))
    await Promise.all([secondFlush, rejected])
    const expected = firstSucceeds ? { x: 30, y: 40 } : { x: 10, y: 20 }
    expect(store.devices[0]).toMatchObject({ canvas_x: expected.x, canvas_y: expected.y })
    expect(graph.getCellById('shared').getPosition()).toEqual(expected)
    expect(feLogger.error).toHaveBeenCalledWith('topology_canvas', expect.stringContaining('second disk failure'))
    await expect(canvasRef.value.flushPendingSaves()).resolves.toBeUndefined()
  })

  it.each([false, true])('serializes annotation writes and rolls Q2 failure back to confirmed coordinates (Q1 success=%s)', async (firstSucceeds) => {
    const { store, canvasRef, graph } = await persistenceCanvas()
    const first = deferred()
    const second = deferred()
    vi.mocked(api.updateAnnotation).mockImplementationOnce(() => first.promise).mockImplementationOnce(() => second.promise)
    move(graph, 'ann_node_shared', 30, 40)
    await flushPromises()
    move(graph, 'ann_node_shared', 50, 60)
    expect(api.updateAnnotation).toHaveBeenCalledTimes(1)
    if (firstSucceeds) first.resolve(makeAnnotation('shared', 30, 40))
    else first.reject(new Error('first annotation failure'))
    await flushPromises()
    expect(api.updateAnnotation).toHaveBeenCalledTimes(2)
    expect(store.annotations[0]).toMatchObject({ x: 50, y: 60 })
    const rejected = expect(canvasRef.value.flushPendingSaves()).rejects.toThrow('second annotation failure')
    second.reject(new Error('second annotation failure'))
    await rejected
    const expected = firstSucceeds ? { x: 30, y: 40 } : { x: 10, y: 20 }
    expect(store.annotations[0]).toMatchObject(expected)
    expect(graph.getCellById('ann_node_shared').getPosition()).toEqual(expected)
  })

  it('propagates one failed coordinate write to concurrent workspace flushes and blocks project switching/snapshot reload', async () => {
    const { store, canvasRef, graph } = await persistenceCanvas()
    const response = deferred()
    vi.mocked(api.patchPositions).mockImplementationOnce(() => response.promise)
    move(graph, 'shared', 30, 40)
    const saving = canvasRef.value.flushPositionsNow()
    await flushPromises()
    const reload = expect(store.reloadProjectAll()).rejects.toThrow('disk unavailable')
    const opening = expect(store.openProject('B')).rejects.toThrow('disk unavailable')
    response.reject(new Error('disk unavailable'))
    await Promise.all([saving, reload, opening])
    expect(store.currentProject?.id).toBe('A')
    expect(store.devices[0]).toMatchObject({ canvas_x: 10, canvas_y: 20 })
    expect(store.loadingProject).toBe(false)
    expect(api.getProjectSnapshot).not.toHaveBeenCalled()
    expect(api.getProject).not.toHaveBeenCalled()
  })

  it.each([false, true])('waits for the pending save before closing and retains the project on failure (save success=%s)', async (saveSucceeds) => {
    const { store, graph } = await persistenceCanvas()
    const response = deferred()
    vi.mocked(api.patchPositions).mockImplementationOnce(() => response.promise)
    const node = graph.getCellById('shared')
    node.position(50, 60)
    graph.emitMock('node:change:position', { node })
    const closing = Promise.resolve(store.closeCurrentProject()).then(() => null, (error) => error)
    await flushPromises()
    const projectWhileSaving = store.currentProject?.id
    if (saveSucceeds) response.resolve({ updated: 1 })
    else response.reject(new Error('close disk failure'))
    const error = await closing
    await flushPromises()
    expect(projectWhileSaving).toBe('A')
    expect(api.patchPositions).toHaveBeenCalledWith('A', [expect.objectContaining({ id: 'shared', canvas_x: 50, canvas_y: 60 })])
    if (saveSucceeds) {
      expect(error).toBeNull()
      expect(store.currentProject).toBeNull()
      expect(store.devices).toEqual([])
    } else {
      expect(error).toBeInstanceOf(Error)
      expect(error?.message).toBe('close disk failure')
      expect(store.currentProject?.id).toBe('A')
      expect(store.devices[0]).toMatchObject({ id: 'shared', canvas_x: 10, canvas_y: 20 })
    }
    expect(store.loadingProject).toBe(false)
  })

  it.each(['device', 'annotation', 'preferences', 'viewport'] as const)('waits for %s edits added while a coordinate flush is still pending', async (resource) => {
    const { canvasRef, state, graph } = await persistenceCanvas()
    const first = deferred()
    const last = deferred()
    vi.mocked(api.updateAnnotation).mockImplementationOnce(() => first.promise)
    const lastWrite = resource === 'device' ? vi.mocked(api.patchPositions)
      : resource === 'annotation' ? vi.mocked(api.updateAnnotation)
        : resource === 'preferences' ? vi.mocked(api.saveCanvasPrefs) : vi.mocked(api.saveCanvasViewport)
    lastWrite.mockImplementationOnce(() => last.promise)
    move(graph, 'ann_node_shared', 30, 40)
    let settled = false
    const flush = canvasRef.value.flushPendingSaves().then(() => { settled = true })
    await flushPromises()
    if (resource === 'device') move(graph, 'shared', 50, 60)
    else if (resource === 'annotation') move(graph, 'ann_node_shared', 50, 60)
    else if (resource === 'preferences') state.prefs.canvasTheme = 'dark_tech'
    else {
      graph.translate.mockReturnValue({ tx: 50, ty: 60 })
      graph.emitMock('translate', {})
    }
    await flushPromises()
    first.resolve(makeAnnotation('shared', 30, 40))
    await flushPromises()
    const settledBeforeLastWrite = settled
    const lastWriteCalls = lastWrite.mock.calls.length
    last.resolve(makeAnnotation('shared', 50, 60))
    await flush
    expect(settledBeforeLastWrite).toBe(false)
    expect(lastWriteCalls).toBe(resource === 'annotation' ? 2 : 1)
  })

  it.each(['device', 'annotation'] as const)('flushes %s drags made while the next project is loading and stays on A if saving fails', async (resource) => {
    const { store, graph } = await persistenceCanvas()
    vi.stubGlobal('WebSocket', class { close() {} })
    const projectResponse = deferred()
    vi.mocked(api.getProject).mockImplementationOnce(() => projectResponse.promise)
    const write = resource === 'device' ? vi.mocked(api.patchPositions) : vi.mocked(api.updateAnnotation)
    write.mockRejectedValueOnce(new Error('late drag disk failure'))
    const opening = store.openProject('B').then(() => null, (error) => error)
    await flushPromises()
    expect(api.getProject).toHaveBeenCalledWith('B', true)
    const node = graph.getCellById(resource === 'device' ? 'shared' : 'ann_node_shared')
    node.position(50, 60)
    graph.emitMock('node:change:position', { node })
    projectResponse.resolve({ id: 'B', name: 'B', db_filename: 'B.ltopo' })
    const error = await opening
    await flushPromises()
    expect(error).toBeInstanceOf(Error)
    expect(error?.message).toBe('late drag disk failure')
    expect(write).toHaveBeenCalledWith('A', ...(resource === 'device'
      ? [expect.arrayContaining([expect.objectContaining({ id: 'shared', canvas_x: 50, canvas_y: 60 })])]
      : ['shared', expect.objectContaining({ x: 50, y: 60 })]))
    expect(store.currentProject?.id).toBe('A')
    expect(store.loadingProject).toBe(false)
  })

  it('retains failed preferences for retry and writes only API-confirmed per-project cache', async () => {
    const { store, canvasRef, state } = await persistenceCanvas()
    vi.mocked(api.saveCanvasPrefs).mockRejectedValueOnce(new Error('prefs disk full'))
    state.prefs.canvasTheme = 'dark_tech'
    expect(localStorage.getItem(CANVAS_PREFS_STORAGE_KEY + ':A')).toBeNull()
    await expect(canvasRef.value.flushPendingSaves()).rejects.toThrow('prefs disk full')
    expect(store.savedCanvasPrefs).toEqual({ canvasTheme: 'pure_white' })
    expect(localStorage.getItem(CANVAS_PREFS_STORAGE_KEY + ':A')).toBeNull()
    expect(feLogger.error).toHaveBeenCalledWith('topology_canvas', expect.stringContaining('prefs disk full'))
    store.savedCanvasPrefs = { canvasTheme: 'eye_care' }
    await flushPromises()
    expect(state.prefs.canvasTheme).toBe('dark_tech')
    await canvasRef.value.flushPendingSaves()
    expect(api.saveCanvasPrefs).toHaveBeenCalledTimes(2)
    expect(store.savedCanvasPrefs?.canvasTheme).toBe('dark_tech')
    expect(JSON.parse(localStorage.getItem(CANVAS_PREFS_STORAGE_KEY + ':A')!).canvasTheme).toBe('dark_tech')
    expect(localStorage.getItem(CANVAS_PREFS_STORAGE_KEY)).toBeNull()
    await canvasRef.value.flushPendingSaves()
    expect(api.saveCanvasPrefs).toHaveBeenCalledTimes(2)
  })

  it('drains newer local preferences behind an in-flight save without replacing the pending UI with a remote update', async () => {
    const { store, canvasRef, state } = await persistenceCanvas()
    const first = deferred()
    const second = deferred()
    vi.mocked(api.saveCanvasPrefs).mockImplementationOnce(() => first.promise).mockImplementationOnce(() => second.promise)
    state.prefs.canvasTheme = 'dark_tech'
    const flush = canvasRef.value.flushPendingSaves()
    state.prefs.canvasTheme = 'eye_care'
    store.savedCanvasPrefs = null
    await flushPromises()
    expect(state.prefs.canvasTheme).toBe('eye_care')
    expect(api.saveCanvasPrefs).toHaveBeenCalledTimes(1)
    first.resolve({ saved: true })
    await flushPromises()
    expect(api.saveCanvasPrefs).toHaveBeenCalledTimes(2)
    expect(state.prefs.canvasTheme).toBe('eye_care')
    expect(JSON.parse(localStorage.getItem(CANVAS_PREFS_STORAGE_KEY + ':A')!).canvasTheme).toBe('dark_tech')
    second.resolve({ saved: true })
    await flush
    expect(store.savedCanvasPrefs).toMatchObject({ canvasTheme: 'eye_care' })
  })

  it('applies same-project canvas reload preferences and authoritative null defaults without saving old UI/cache back', async () => {
    localStorage.setItem(CANVAS_PREFS_STORAGE_KEY + ':A', JSON.stringify({ canvasTheme: 'dark_tech', nodeStyle: 'card' }))
    const { store, state, wrapper, canvasRef } = await persistenceCanvas()
    vi.mocked(api.getCanvasState).mockResolvedValueOnce({
      annotations: [makeAnnotation('shared')], viewport: null,
      prefs: { canvasTheme: 'dark_tech', aggregateLinksMode: true, nodeStyle: 'card' }
    })
    await store.reloadByScopes('A', ['canvas'])
    await flushPromises()
    expect(state.prefs.canvasTheme).toBe('dark_tech')
    expect(store.aggregateLinksMode).toBe(true)
    expect(wrapper.find('.canvas-wrapper').classes()).toContain('dark-stage')
    vi.mocked(api.getCanvasState).mockResolvedValueOnce({ annotations: [], viewport: null, prefs: null })
    await store.reloadByScopes('A', ['canvas'])
    await flushPromises()
    expect(state.prefs.canvasTheme).toBe(DEFAULT_CANVAS_PREFS.canvasTheme)
    expect(state.prefs.nodeStyle).toBe(DEFAULT_CANVAS_PREFS.nodeStyle)
    expect(store.aggregateLinksMode).toBe(false)
    await canvasRef.value.flushPendingSaves()
    expect(api.saveCanvasPrefs).not.toHaveBeenCalled()
  })

  it('changes preference ownership before old-project flush resolves and never stores B preferences under A', async () => {
    const { store, canvasRef, state } = await persistenceCanvas()
    const oldSave = deferred()
    vi.mocked(api.saveCanvasPrefs).mockImplementationOnce(() => oldSave.promise)
    state.prefs.canvasTheme = 'dark_tech'
    const flushingA = canvasRef.value.flushPendingSaves()
    showProject('B', { canvasTheme: 'pure_white' })
    await flushPromises()
    expect(state.prefs.canvasTheme).toBe('pure_white')
    state.prefs.canvasTheme = 'eye_care'
    oldSave.resolve({ saved: true })
    await flushingA
    await flushPromises()
    expect(store.currentProject?.id).toBe('B')
    expect(store.savedCanvasPrefs?.canvasTheme).toBe('pure_white')
    expect(state.prefs.canvasTheme).toBe('eye_care')
    expect(JSON.parse(localStorage.getItem(CANVAS_PREFS_STORAGE_KEY + ':A')!).canvasTheme).toBe('dark_tech')
    expect(localStorage.getItem(CANVAS_PREFS_STORAGE_KEY + ':B')).toBeNull()
    await canvasRef.value.flushPendingSaves()
    expect(api.saveCanvasPrefs).toHaveBeenLastCalledWith('B', expect.objectContaining({ canvasTheme: 'eye_care' }))
    expect(JSON.parse(localStorage.getItem(CANVAS_PREFS_STORAGE_KEY + ':B')!).canvasTheme).toBe('eye_care')
  })

  function invokeLayout(state: any, action: string) {
    state.layoutForm.name = 'new-layout'
    state.layoutModalMode = action === 'edit' ? 'edit' : 'create'
    state.editingLayoutId = 'A-layout'
    return action === 'switch' ? state.switchToCanvasLayout(layout('A-layout'))
      : action === 'overwrite' ? state.overwriteCanvasLayout(layout('A-layout')) : state.submitLayoutModal()
  }

  function expectBIntact(store: ReturnType<typeof useWorkspaceStore>, state: any) {
    expect(store.currentProject?.id).toBe('B')
    expect(store.devices[0].hostname).toBe('B')
    expect(store.annotations[0]).toMatchObject({ id: 'shared', x: 10, y: 20 })
    expect(store.savedCanvasPrefs).toEqual({ canvasTheme: 'eye_care' })
    expect(state.prefs.canvasTheme).toBe('eye_care')
    expect(store.canvasLayouts.map((x) => x.id)).toEqual(['B-layout'])
    expect(store.activeCanvasLayoutId).toBe('B-layout')
  }

  it.each(['create', 'edit', 'overwrite', 'switch'])('ignores an A layout %s response after switching to B', async (action) => {
    const { store, state } = await persistenceCanvas()
    const response = deferred()
    vi.mocked(api.saveCanvasLayout).mockImplementationOnce(() => response.promise)
    vi.mocked(api.updateCanvasLayout).mockImplementationOnce(() => response.promise)
    vi.mocked(api.applyCanvasLayout).mockImplementationOnce(() => response.promise)
    const operation = invokeLayout(state, action)
    await flushPromises()
    const called = action === 'switch' ? api.applyCanvasLayout : action === 'create' ? api.saveCanvasLayout : api.updateCanvasLayout
    expect(called).toHaveBeenCalledWith('A', expect.anything(), ...(action === 'edit' || action === 'overwrite' ? [expect.anything()] : []))
    showProject('B', { canvasTheme: 'eye_care' })
    await flushPromises()
    response.resolve(action === 'switch' ? { layout: layout('stale'), prefs: { canvasTheme: 'dark_tech' }, applied_devices: 1, skipped_devices: 0 } : layout('stale'))
    await operation
    expectBIntact(store, state)
    if (action === 'switch') expect(api.listDevices).not.toHaveBeenCalled()
  })

  it.each(['create', 'overwrite', 'switch'])('checks project ownership after flush before sending a layout %s request', async (action) => {
    const { store, state } = await persistenceCanvas()
    const response = deferred()
    vi.mocked(api.saveCanvasPrefs).mockImplementationOnce(() => response.promise)
    state.prefs.canvasTheme = 'dark_tech'
    const operation = invokeLayout(state, action)
    await flushPromises()
    showProject('B', { canvasTheme: 'eye_care' })
    await flushPromises()
    response.resolve({ saved: true })
    await operation
    expect(api.saveCanvasLayout).not.toHaveBeenCalled()
    expect(api.updateCanvasLayout).not.toHaveBeenCalled()
    expect(api.applyCanvasLayout).not.toHaveBeenCalled()
    expectBIntact(store, state)
  })

  it('ignores the A layout device/canvas fetches when B opens after apply succeeds', async () => {
    const { store, state } = await persistenceCanvas()
    const devices = deferred()
    const canvas = deferred()
    vi.mocked(api.applyCanvasLayout).mockResolvedValueOnce({ layout: layout('A-layout'), prefs: { canvasTheme: 'dark_tech' }, applied_devices: 1, skipped_devices: 0 })
    vi.mocked(api.listDevices).mockImplementationOnce(() => devices.promise)
    vi.mocked(api.getCanvasState).mockImplementationOnce(() => canvas.promise)
    const operation = invokeLayout(state, 'switch')
    await flushPromises()
    expect(api.listDevices).toHaveBeenCalledWith('A')
    showProject('B', { canvasTheme: 'eye_care' })
    await flushPromises()
    devices.resolve([makeDevice('shared', 'stale-A', 90, 90)])
    canvas.resolve({ annotations: [], prefs: null, layouts: [], viewport: null })
    await operation
    expectBIntact(store, state)
  })

  it('keeps a newer same-project canvas reload when a layout fetch returns late', async () => {
    const { store, state } = await persistenceCanvas()
    const devices = deferred()
    const canvas = deferred()
    vi.mocked(api.applyCanvasLayout).mockResolvedValueOnce({ layout: layout('A-layout'), prefs: null, applied_devices: 1, skipped_devices: 0 })
    vi.mocked(api.listDevices).mockImplementationOnce(() => devices.promise)
    vi.mocked(api.getCanvasState).mockImplementationOnce(() => canvas.promise).mockResolvedValueOnce({
      annotations: [makeAnnotation('remote', 70, 80)], prefs: { canvasTheme: 'eye_care' }, viewport: null, layouts: [layout('remote-layout')], active_layout_id: 'remote-layout'
    })
    const operation = invokeLayout(state, 'switch')
    await flushPromises()
    await store.reloadByScopes('A', ['canvas'])
    devices.resolve([makeDevice('shared', 'stale', 90, 90)])
    canvas.resolve({ annotations: [], prefs: null, layouts: [], viewport: null })
    await operation
    expect(store.devices[0].hostname).toBe('A')
    expect(store.annotations[0].id).toBe('remote')
    expect(store.activeCanvasLayoutId).toBe('remote-layout')
    expect(state.prefs.canvasTheme).toBe('eye_care')
  })

  it('keeps the newest layout save when an earlier same-project operation returns last', async () => {
    const { store, state } = await persistenceCanvas()
    const older = deferred()
    const newer = deferred()
    vi.mocked(api.saveCanvasLayout).mockImplementationOnce(() => older.promise)
    vi.mocked(api.updateCanvasLayout).mockImplementationOnce(() => newer.promise)
    const first = invokeLayout(state, 'create')
    await flushPromises()
    const second = invokeLayout(state, 'overwrite')
    await flushPromises()
    newer.resolve(layout('newer-layout'))
    await second
    older.resolve(layout('older-layout'))
    await first
    expect(store.activeCanvasLayoutId).toBe('newer-layout')
    expect(store.canvasLayouts.map((x) => x.id)).not.toContain('older-layout')
  })

  it.each(['device', 'annotation'])('isolates an old-project %s failure from B pending coordinates with the same object id', async (kind) => {
    const { store, state, canvasRef, graph } = await persistenceCanvas()
    const oldResponse = deferred()
    const newResponse = deferred()
    const apiWrite = kind === 'device' ? api.patchPositions : api.updateAnnotation
    vi.mocked(apiWrite).mockImplementationOnce(() => oldResponse.promise).mockImplementationOnce(() => newResponse.promise)
    move(graph, kind === 'device' ? 'shared' : 'ann_node_shared', 30, 40)
    const oldFlush = canvasRef.value.flushPositionsNow()
    await flushPromises()
    showProject('B', { canvasTheme: 'eye_care' })
    await flushPromises()
    state.setInteractionMode('select')
    move(graph, kind === 'device' ? 'shared' : 'ann_node_shared', 70, 80)
    const flushingB = canvasRef.value.flushPendingSaves()
    await flushPromises()
    oldResponse.reject(new Error('A-only failure'))
    await oldFlush
    await flushPromises()
    expect(graph.getCellById(kind === 'device' ? 'shared' : 'ann_node_shared').getPosition()).toEqual({ x: 70, y: 80 })
    expect(state.prefs.canvasTheme).toBe('eye_care')
    newResponse.resolve(kind === 'device' ? { updated: 1 } : makeAnnotation('shared', 70, 80))
    await expect(flushingB).resolves.toBeUndefined()
    expect(store.currentProject?.id).toBe('B')
    if (kind === 'device') expect(store.devices[0]).toMatchObject({ canvas_x: 70, canvas_y: 80 })
    else expect(store.annotations[0]).toMatchObject({ x: 70, y: 80 })
    expect(apiWrite).toHaveBeenCalledTimes(2)
    expect(vi.mocked(apiWrite).mock.calls.map((call) => call[0])).toEqual(['A', 'B'])
  })

  it('uses authoritative defaults for an initially null remote preference state even with old local cache', async () => {
    showProject('A', null)
    localStorage.setItem(CANVAS_PREFS_STORAGE_KEY, JSON.stringify({ canvasTheme: 'dark_tech' }))
    localStorage.setItem(CANVAS_PREFS_STORAGE_KEY + ':A', JSON.stringify({ nodeStyle: 'card', canvasTheme: 'eye_care' }))
    const { wrapper, canvasRef } = mountCanvas()
    await flushPromises()
    const state = (wrapper.findComponent(TopologyCanvas).vm as any).$.setupState
    expect(state.prefs.canvasTheme).toBe(DEFAULT_CANVAS_PREFS.canvasTheme)
    expect(state.prefs.nodeStyle).toBe(DEFAULT_CANVAS_PREFS.nodeStyle)
    await canvasRef.value.flushPendingSaves()
    expect(api.saveCanvasPrefs).not.toHaveBeenCalled()
  })

  it('preserves global style settings and fits panorama when switching to a layout with null preferences', async () => {
    const { store, state, graph } = await persistenceCanvas()
    vi.mocked(api.applyCanvasLayout).mockResolvedValueOnce({ layout: layout('A-layout'), prefs: null, viewport: { tx: 40, ty: 50, zoom: 2.1 }, applied_devices: 1, skipped_devices: 0 })
    vi.mocked(api.listDevices).mockResolvedValueOnce([makeDevice('shared', 'A', 90, 90)])
    vi.mocked(api.getCanvasState).mockResolvedValueOnce({ annotations: [], viewport: { tx: 40, ty: 50, zoom: 2.1 }, prefs: { canvasTheme: 'dark_tech' }, layouts: [layout('A-layout')] })
    await invokeLayout(state, 'switch')
    expect(state.prefs.canvasTheme).toBe('pure_white')
    expect(store.savedCanvasPrefs?.canvasTheme).toBe('pure_white')
    expect(graph.zoomToRect).toHaveBeenCalled()
    expect(graph.zoomTo).not.toHaveBeenCalledWith(2.1)
    expect(api.saveCanvasPrefs).not.toHaveBeenCalled()
  })

  it.each(['align', 'spacing', 'auto'])('serializes %s behind a drag and rolls its failure back to API-confirmed positions', async (action) => {
    const { store, state, canvasRef, graph } = await persistenceCanvas()
    store.devices.push(makeDevice('second', 'second', 300, 200), makeDevice('third', 'third', 700, 300))
    store.selectedDeviceIds = ['shared', 'second', 'third']
    await flushPromises()
    const dragResponse = deferred()
    const commandResponse = deferred()
    vi.mocked(api.patchPositions).mockImplementationOnce(() => dragResponse.promise).mockImplementationOnce(() => commandResponse.promise)
    move(graph, 'shared', 30, 40)
    const drag = canvasRef.value.flushPositionsNow()
    await flushPromises()
    const command = action === 'align' ? state.alignSelectedNodes('top') : action === 'spacing'
      ? (state.applySelectedSpacing('h'), canvasRef.value.flushPendingSaves()) : state.autoLayoutByTier()
    const completion = action === 'align' ? command : expect(command).rejects.toThrow('command disk failure')
    expect(api.patchPositions).toHaveBeenCalledTimes(1)
    expect(store.devices[1].canvas_x !== 300 || store.devices[1].canvas_y !== 200).toBe(true)
    dragResponse.resolve({ updated: 1 })
    await drag
    await flushPromises()
    expect(api.patchPositions).toHaveBeenCalledTimes(2)
    commandResponse.reject(new Error('command disk failure'))
    await completion
    expect(store.devices[0]).toMatchObject({ canvas_x: 30, canvas_y: 40 })
    expect(store.devices[1]).toMatchObject({ canvas_x: 300, canvas_y: 200 })
    expect(graph.getCellById('shared').getPosition()).toEqual({ x: 30, y: 40 })
    expect(graph.getCellById('second').getPosition()).toEqual({ x: 300, y: 200 })
    expect(api.saveCanvasPrefs).not.toHaveBeenCalled()
  })

  it('does not apply old auto-layout frame preferences or graph sync after B opens', async () => {
    const { store, state } = await persistenceCanvas()
    const response = deferred()
    vi.mocked(api.patchPositions).mockImplementationOnce(() => response.promise)
    const operation = state.autoLayoutByTier()
    await flushPromises()
    expect(api.patchPositions).toHaveBeenCalledWith('A', expect.any(Array))
    showProject('B', { canvasTheme: 'eye_care' })
    await flushPromises()
    response.resolve({ updated: 1 })
    await operation
    expectBIntact(store, state)
    expect(api.saveCanvasPrefs).not.toHaveBeenCalled()
  })

  it('skips redundant highlight attr writes and lazily mounts magnet ports only on node hover', async () => {
    showProject('A', null)
    mountCanvas()
    await flushPromises()

    const graph = mockGraphInstances[0]
    const node = graph.getCellById('shared')
    expect(node).toBeTruthy()
    expect(node.attr).not.toHaveBeenCalled()
    expect(node.setAttrs).not.toHaveBeenCalled()
    expect(node.cfg.ports.items).toEqual([])
    expect(node.getPorts()).toEqual([])

    graph.emitMock('node:mouseenter', { node })
    expect(node.setPropByPath).toHaveBeenCalledOnce()
    expect(node.setPropByPath).toHaveBeenLastCalledWith(['ports', 'items'], expect.any(Array), { rewrite: true })
    expect(node.getPorts().map((p: any) => p.id)).toEqual(['p_top', 'p_right', 'p_bottom', 'p_left'])
    expect(node.getPorts().every((port: any) => port.attrs.circle.opacity === 1)).toBe(true)

    graph.emitMock('node:mouseenter', { node })
    expect(node.setPropByPath).toHaveBeenCalledOnce()
    graph.emitMock('node:mouseleave', { node })
    expect(node.setPropByPath).toHaveBeenCalledTimes(2)
    expect(node.getPorts().every((port: any) => port.attrs.circle.opacity === 0)).toBe(true)
    graph.emitMock('node:mouseleave', { node })
    expect(node.setPropByPath).toHaveBeenCalledTimes(2)
    expect(node.portProp).not.toHaveBeenCalled()
  })

  it('defers large-graph initial build after first paint, stages edges, and avoids rebuild on WebSocket compensation', async () => {
    vi.useFakeTimers()
    try {
      const store = useWorkspaceStore()
      store.currentProject = { id: 'BIG', name: 'BIG', db_filename: 'big.ltopo' } as any
      store.devices = Array.from({ length: 30 }, (_, i) => makeDevice(`d_${i}`, `SW-${i}`, (i % 6) * 160, Math.floor(i / 6) * 140))
      store.links = Array.from({ length: 30 }, (_, i) => ({
        id: `l_${i}`,
        src_device_id: `d_${i}`,
        src_hostname: `SW-${i}`,
        src_port_name: 'GE1/0/1',
        src_port_rate: '10G',
        dst_device_id: `d_${(i + 1) % 30}`,
        dst_hostname: `SW-${(i + 1) % 30}`,
        dst_port_name: 'GE1/0/2',
        link_usage: 'uplink',
        link_group: '',
        space_type: 'same_room'
      } as any))

      const { wrapper } = mountCanvas()
      const graph = mockGraphInstances[0]
      await nextTick()

      // Before next paint: shell mounted immediately without running synchronous resetCells
      expect(graph.resetCells).not.toHaveBeenCalled()
      expect(wrapper.find('.canvas-building-pill').exists()).toBe(true)

      // Equivalent snapshot arriving before Stage 1 does not trigger a duplicate build
      store.devices = store.devices.map((d) => ({ ...d }))
      await flushPromises()
      expect(graph.resetCells).not.toHaveBeenCalled()

      // Advance Stage 1 (nodes built, edges deferred to Stage 2)
      await vi.advanceTimersByTimeAsync(32)
      await flushPromises()
      expect(graph.resetCells).toHaveBeenCalledTimes(1)
      expect(graph.addNode.mock.calls.filter(([config]: any[]) => config.data?.deviceId)).toHaveLength(30)
      expect(graph.addEdge).not.toHaveBeenCalled()
      expect(wrapper.find('.canvas-building-pill').exists()).toBe(false)

      // WebSocket compensation snapshot between Stage 1 and Stage 2 must not rebuild
      store.devices = store.devices.map((d) => ({ ...d }))
      store.links = store.links.map((l) => ({ ...l }))
      await flushPromises()
      expect(graph.resetCells).toHaveBeenCalledTimes(1)

      // Advance Stage 2 (edges built)
      await vi.advanceTimersByTimeAsync(32)
      await flushPromises()
      expect(graph.resetCells).toHaveBeenCalledTimes(1)
      expect(graph.addEdge).toHaveBeenCalledTimes(30)
    } finally {
      vi.useRealTimers()
    }
  })

  it('flushes deferred large-graph build synchronously for focusDevice and cancels cleanly on unmount', async () => {
    vi.useFakeTimers()
    try {
      const store = useWorkspaceStore()
      store.currentProject = { id: 'BIG2', name: 'BIG2', db_filename: 'big2.ltopo' } as any
      store.devices = Array.from({ length: 30 }, (_, i) => makeDevice(`d_${i}`, `SW-${i}`, i * 40, i * 20))
      store.links = Array.from({ length: 26 }, (_, i) => ({
        id: `l_${i}`,
        src_device_id: `d_${i}`,
        src_hostname: `SW-${i}`,
        src_port_name: 'GE1/0/1',
        src_port_rate: '10G',
        dst_device_id: `d_${i + 1}`,
        dst_hostname: `SW-${i + 1}`,
        dst_port_name: 'GE1/0/2',
        link_usage: 'uplink',
        link_group: '',
        space_type: 'same_room'
      } as any))

      const { wrapper, canvasRef } = mountCanvas()
      const graph = mockGraphInstances[0]
      expect(graph.resetCells).not.toHaveBeenCalled()

      canvasRef.value.focusDevice('d_5')
      expect(graph.resetCells).toHaveBeenCalledTimes(1)
      expect(graph.addNode.mock.calls.filter(([config]: any[]) => config.data?.deviceId)).toHaveLength(30)
      expect(graph.addEdge).toHaveBeenCalledTimes(26)
      expect(graph.centerCell).toHaveBeenCalledOnce()

      wrapper.unmount()

      // Remount and unmount immediately while Stage 1 is still pending -> no stray build fires
      mockGraphInstances.length = 0
      const second = mountCanvas()
      const graph2 = mockGraphInstances[0]
      expect(graph2.resetCells).not.toHaveBeenCalled()
      second.wrapper.unmount()
      await vi.advanceTimersByTimeAsync(100)
      expect(graph2.resetCells).not.toHaveBeenCalled()
    } finally {
      vi.useRealTimers()
    }
  })
})
